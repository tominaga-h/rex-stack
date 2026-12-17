// Draws a json-render spec as a TUI in a Rex pane, and lets the agent that
// opened it read and use it over MCP. rexstack tui runs it.
//
//   node app.ts check SPEC          prints the problems in a spec, or its pictures
//   node app.ts show NAME SPEC OUT  draws a spec, and writes the outcome to OUT
//   node app.ts mcp NAME            the MCP server for the TUI named NAME
//   node app.ts prompt              how to write a spec
import { execFile, execFileSync } from "node:child_process";
import { readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { defineCatalog, formatSpecIssues, validateSpec, type Spec } from "@json-render/core";
import {
  createSession,
  renderSession,
  standardComponents,
  type ComponentRenderContext,
} from "@json-render/tui";
import { schema, standardComponentDefinitions } from "@json-render/tui/server";
import { runApp, type Theme } from "tui";
import { agentServer } from "tui/agent";
import { z } from "zod";
import { kit, kitDefinitions, live, setColors } from "./kit.ts";
import { createPictures, type Load } from "./pictures.ts";

const catalog = defineCatalog(schema, {
  components: {
    ...standardComponentDefinitions,
    Image: {
      props: z.object({
        src: z.string(),
        width: z.number().optional(),
        height: z.number().optional(),
        size: z.number().optional(),
      }),
      slots: [],
      events: [],
      description:
        "Show a picture: a PNG, JPEG, GIF or WebP file; an HTML page, drawn in a browser width x height CSS pixels (default 1280 x 800); an SVG drawing; or a Mermaid diagram (.mmd). src is a path, absolute or relative to the spec's folder. The picture keeps its shape, at the top left of the space it gets. size fixes its rows, or its columns in a horizontal Stack. A click on it, or z, shows it alone in the pane. When its file changes, the pane draws it again.",
      example: { src: "layout-a.html", width: 1280, height: 800 },
    },
    Gallery: {
      props: z.object({
        items: z.array(
          z.object({
            src: z.string(),
            label: z.string().optional(),
            width: z.number().optional(),
            height: z.number().optional(),
          }),
        ),
        size: z.number().optional(),
      }),
      slots: [],
      events: [],
      description:
        "Show pictures side by side or in a grid, each under its label: options to choose from, or a before and an after. Each item is a picture, as for Image. The gallery picks the columns that make the pictures largest in the pane, so it fits a wide pane and a tall one. A click on a picture, or z, shows it alone in the pane.",
      example: { items: [{ src: "a.html", label: "A · Sidebar" }, { src: "b.html", label: "B · Top tabs" }] },
    },
    ...kitDefinitions,
  },
  actions: {},
});

const rexstack = process.env.REXSTACK ?? "rexstack";

// A command whose output, JSON, goes into the TUI's state at a path, again
// and again: the live data of a dashboard.
interface Source {
  command: string;
  state: string;
  every: number; // seconds
}

// The sources of the spec last loaded. json-render does not know them, so
// load takes them out of the spec.
let sources: Source[] = [];
let sourceProblems: string[] = [];

function takeSources(spec: Record<string, unknown>) {
  const raw = spec.sources;
  delete spec.sources;
  sources = [];
  sourceProblems = [];
  if (raw === undefined) {
    return;
  }
  if (!Array.isArray(raw)) {
    sourceProblems.push("sources: a list of { command, state, every }");
    return;
  }
  raw.forEach((s, i) => {
    if (!s || typeof s.command !== "string" || typeof s.state !== "string" || !s.state.startsWith("/")) {
      sourceProblems.push(`sources.${i}: needs a command, and a state path that starts with /`);
      return;
    }
    sources.push({ command: s.command, state: s.state, every: Math.max(1, Number(s.every) || 5) });
  });
}

// load reads a spec: one JSON object, or JSON patches one a line, as the
// prompt asks for.
async function load(path: string): Promise<Spec | null> {
  const text = readFileSync(path, "utf8");
  try {
    const spec = JSON.parse(text);
    if (spec && typeof spec === "object" && "root" in spec) {
      takeSources(spec);
      return spec;
    }
  } catch {
    // Not one object, so patches.
  }
  const session = createSession();
  await session.consumeStream(
    (async function* () {
      yield text.endsWith("\n") ? text : `${text}\n`;
    })(),
  );
  return session.spec;
}

// run runs a source's command in the spec's folder, and returns its JSON.
function run(source: Source, dir: string): Promise<unknown> {
  return new Promise((done, fail) => {
    execFile("/bin/sh", ["-c", source.command], { cwd: dir, timeout: 30_000, maxBuffer: 16 << 20 }, (error, stdout, stderr) => {
      if (error) {
        fail(new Error(String(stderr).trim() || error.message));
        return;
      }
      try {
        done(JSON.parse(String(stdout)));
      } catch {
        fail(new Error(`it printed no JSON: ${String(stdout).slice(0, 80)}`));
      }
    });
  });
}

function problems(spec: Spec | null): string[] {
  if (!spec) {
    return ["the file has no spec: no JSON object with a root, and no patches"];
  }
  if (sourceProblems.length > 0) {
    return sourceProblems;
  }
  const found = catalog.validate(spec);
  if (!found.success) {
    return found.error?.issues.map((i) => `${i.path.join(".")}: ${i.message}`) ?? ["not a valid spec"];
  }
  const issues = validateSpec(spec);
  return issues.valid ? [] : [formatSpecIssues(issues.issues)];
}

// picturesOf returns a spec's pictures: their paths and sizes. A src from
// state is known only when the TUI runs.
function picturesOf(spec: Spec, base: string) {
  return Object.values(spec.elements)
    .flatMap((e) => (e.type === "Image" ? [e.props] : e.type === "Gallery" && Array.isArray(e.props?.items) ? e.props.items : []))
    .filter((p) => typeof p?.src === "string")
    .map((p) => ({
      src: resolve(base, String(p.src)),
      width: Number(p.width ?? 0) || 0,
      height: Number(p.height ?? 0) || 0,
    }));
}

// pixels has rexstack draw or decode a picture.
const pixels: Load = (src, width, height) =>
  new Promise((done, fail) => {
    execFile(rexstack, ["tui", "pixels", src, String(width), String(height)], (error, stdout, stderr) => {
      if (error) {
        fail(new Error(String(stderr).trim().replace(/^rexstack: /, "") || error.message));
      } else {
        done(String(stdout).trim());
      }
    });
  });

interface Terminal {
  cell: [number, number];
  colors: Record<string, string>;
}

// terminal asks rexstack for the terminal's cell size and colors. It reads
// the terminal's answers, so it runs before the TUI reads any input.
function terminal(): Terminal {
  try {
    const t = JSON.parse(
      execFileSync(rexstack, ["tui", "terminal"], { encoding: "utf8", stdio: ["ignore", "pipe", "ignore"], timeout: 5000 }),
    ) as Terminal;
    if (!(t.cell[0] > 0 && t.cell[1] > 0)) {
      t.cell = [1, 2];
    }
    return t;
  } catch {
    // 1 x 2 is near most fonts.
    return { cell: [1, 2], colors: {} };
  }
}

// themeOf draws the TUI in the colors that its pages have. With no colors, it
// keeps the terminal's own palette.
function themeOf(c: Record<string, string>): Theme | undefined {
  if (!c.accent) {
    return undefined;
  }
  return {
    primary: { fg: c.accent, bold: true },
    success: { fg: c.green, bold: true },
    destructive: { fg: c.red, bold: true },
    muted: { fg: c.dim },
    highlight: { fg: c.bg, bg: c.accent, bold: true },
    selected: { fg: c.accent, bold: true },
    code: { fg: c.orange },
    link: { fg: c.blue, underline: true },
    heading: { fg: c.fg, bold: true },
    border: { fg: c.line },
    match: { fg: c.bg, bg: c.yellow },
  };
}

const [command, ...args] = process.argv.slice(2);

if (command === "check") {
  const spec = await load(args[0]);
  const found = problems(spec);
  // Each source runs once, so that a command that fails shows here.
  const dir = dirname(resolve(args[0]));
  for (const [i, source] of sources.entries()) {
    await run(source, dir).catch((e: Error) => found.push(`sources.${i} (${source.command}): ${e.message}`));
  }
  if (found.length > 0 || !spec) {
    process.stderr.write(`${found.join("\n")}\n`);
    process.exit(1);
  }
  // A dashboard needs room, as pictures do.
  const wide = Object.values(spec.elements).some((e) => e.type === "Board");
  process.stdout.write(`${JSON.stringify({ pictures: picturesOf(spec, dirname(resolve(args[0]))), wide })}\n`);
} else if (command === "show") {
  const [name, path, out] = args;
  const { cell, colors } = terminal();
  setColors(colors);
  const dir = dirname(resolve(path));
  let app: ReturnType<typeof runApp> | undefined;
  const pictures = createPictures({ base: dir, cell, load: pixels, redraw: () => app?.redraw() });
  const components = {
    ...standardComponents,
    ...kit,
    Image: (ctx: ComponentRenderContext) => pictures.draw(ctx.frame, ctx.rect, ctx.node.props),
    Gallery: (ctx: ComponentRenderContext) => pictures.gallery(ctx.frame, ctx.rect, ctx.node.props),
  };

  // The spec runs in a session, with its sources and timers. When the spec's
  // file changes, a new session takes its place, so the agent can change an
  // open TUI. Parts keep their motion: numbers move from where they were.
  let session = createSession({ spec: null });
  let stop = () => {};
  const start = (spec: Spec | null) => {
    stop();
    const next = createSession({ spec });
    const unsubscribe = next.subscribe(() => (next.status.phase === "closed" ? app?.stop() : app?.redraw()));
    // Live data: each source's JSON goes into the state, now and on its interval.
    const timers = sources.map((source) => {
      const pull = () => run(source, dir).then((v) => next.setValue(source.state, v), () => {});
      pull();
      return setInterval(pull, source.every * 1000);
    });
    // Parts that move all the time are drawn twenty times a second.
    if (live(Object.values(spec?.elements ?? {}).map((e) => e.type))) {
      timers.push(setInterval(() => app?.redraw(), 50));
    }
    session = next;
    stop = () => {
      unsubscribe();
      for (const t of timers) {
        clearInterval(t);
      }
    };
    app?.redraw();
  };
  start(await load(path));

  app = runApp({
    mouse: true,
    theme: themeOf(colors),
    agent: agentServer({ name, allow: () => true }),
    keys: (key) => pictures.key(key),
    view: (frame) => {
      pictures.begin();
      if (!pictures.zoomed(frame)) {
        renderSession(frame, session, components);
      }
    },
  });
  if (session.status.phase === "closed") {
    app.stop();
  }
  const unwatch = pictures.watch(500);
  let stamp = statSync(path).mtimeMs;
  const reload = setInterval(async () => {
    const now = (() => {
      try {
        return statSync(path).mtimeMs;
      } catch {
        return stamp;
      }
    })();
    if (now === stamp) {
      return;
    }
    stamp = now;
    // A spec with problems leaves the TUI as it is.
    const spec = await load(path).catch(() => null);
    if (spec && problems(spec).length === 0) {
      start(spec);
    }
  }, 700);
  reload.unref();
  const exitCode = await app.done();
  stop();
  unwatch();
  clearInterval(reload);
  const outcome = session.outcome ?? { exitCode, result: undefined, state: session.state };
  writeFileSync(out, JSON.stringify(outcome));
  process.exit(outcome.exitCode);
} else if (command === "mcp") {
  // tui/agent serves MCP when the first argument is "mcp".
  agentServer({ name: args[0], allow: () => true }).serve();
} else if (command === "prompt") {
  process.stdout.write(`${catalog.prompt()}\n`);
} else {
  process.stderr.write("usage: app.ts check SPEC | show NAME SPEC OUT | mcp NAME | prompt\n");
  process.exit(2);
}
