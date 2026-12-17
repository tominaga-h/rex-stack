// Draws a json-render spec as a TUI in a Rex pane, and lets the agent that
// opened it read and use it over MCP. rexstack tui runs it.
//
//   node app.ts check SPEC          prints the problems in a spec
//   node app.ts show NAME SPEC OUT  draws a spec, and writes the outcome to OUT
//   node app.ts mcp NAME            the MCP server for the TUI named NAME
//   node app.ts prompt              how to write a spec
import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { defineCatalog, formatSpecIssues, validateSpec, type Spec } from "@json-render/core";
import { createSession, runTui, standardComponents, type ComponentRenderContext } from "@json-render/tui";
import { schema, standardComponentDefinitions } from "@json-render/tui/server";
import { createImage, drawImage, type Image } from "tui";
import { agentServer } from "tui/agent";
import { z } from "zod";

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
        "Show a picture: a PNG, JPEG, GIF or WebP file, or an HTML or SVG page drawn in a browser width x height CSS pixels (default 1280 x 800). src is a path, absolute or relative to the spec's folder. The picture keeps its shape in the space it gets. size fixes its rows, or its columns in a horizontal Stack. The person can't click in it.",
      example: { src: "layout-a.html", width: 1280, height: 800 },
    },
  },
  actions: {},
});

// The folder of the spec, which src paths are relative to.
let base = process.cwd();
const pictures = new Map<string, Image>();
// The size of a cell in pixels, so that a picture takes only the rows its
// shape needs. Rex reports it, and 1 x 2 is near most fonts.
let cell = [1, 2];

// picture returns the pixels of an Image's src. rexstack tui pixels draws or
// decodes it, and keeps the pixels in a file.
function picture(props: Record<string, unknown>): Image {
  const src = resolve(base, String(props.src));
  const size = [Number(props.width ?? 0), Number(props.height ?? 0)].map(String);
  const key = [src, ...size].join("\0");
  let found = pictures.get(key);
  if (!found) {
    const path = execFileSync(process.env.REXSTACK ?? "rexstack", ["tui", "pixels", src, ...size], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "pipe"],
    }).trim();
    const b = readFileSync(path);
    found = createImage(new Uint8Array(b.buffer, b.byteOffset + 8, b.length - 8), b.readUInt32LE(0), b.readUInt32LE(4));
    pictures.set(key, found);
  }
  return found;
}

function messageOf(e: unknown): string {
  const stderr = (e as { stderr?: string }).stderr?.trim();
  return stderr ? stderr.replace(/^rexstack: /, "") : String(e);
}

const components = {
  ...standardComponents,
  Image: (ctx: ComponentRenderContext) => {
    try {
      const image = picture(ctx.node.props);
      // At the top of its space, so that a label above it stays beside it.
      const rows = Math.round((ctx.rect.columns * cell[0] * image.height) / (image.width * cell[1]));
      drawImage(ctx.frame, { ...ctx.rect, rows: Math.max(1, Math.min(ctx.rect.rows, rows)) }, image);
    } catch (e) {
      standardComponents.Text({ ...ctx, node: { ...ctx.node, type: "Text", props: { content: messageOf(e) } } });
    }
  },
};

// load reads a spec: one JSON object, or JSON patches one a line, as the
// prompt asks for.
async function load(path: string): Promise<Spec | null> {
  const text = readFileSync(path, "utf8");
  try {
    const spec = JSON.parse(text);
    if (spec && typeof spec === "object" && "root" in spec) {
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

function problems(spec: Spec | null): string[] {
  if (!spec) {
    return ["the file has no spec: no JSON object with a root, and no patches"];
  }
  const found = catalog.validate(spec);
  if (!found.success) {
    return found.error?.issues.map((i) => `${i.path.join(".")}: ${i.message}`) ?? ["not a valid spec"];
  }
  const issues = validateSpec(spec);
  if (!issues.valid) {
    return [formatSpecIssues(issues.issues)];
  }
  // Draws each picture now, so that a missing file shows here, and the pane
  // finds the pixels ready.
  const missing: string[] = [];
  for (const [id, element] of Object.entries(spec.elements)) {
    if (element.type === "Image" && typeof element.props?.src === "string") {
      try {
        picture(element.props);
      } catch (e) {
        missing.push(`elements.${id}.props.src: ${messageOf(e)}`);
      }
    }
  }
  return missing;
}

const [command, ...args] = process.argv.slice(2);

if (command === "check" || command === "show") {
  base = dirname(resolve(command === "check" ? args[0] : args[1]));
}

if (command === "check") {
  const found = problems(await load(args[0]));
  if (found.length > 0) {
    process.stderr.write(`${found.join("\n")}\n`);
    process.exit(1);
  }
} else if (command === "show") {
  const [name, path, out] = args;
  try {
    const [w, h] = execFileSync(process.env.REXSTACK ?? "rexstack", ["tui", "cell"], {
      encoding: "utf8",
      stdio: ["ignore", "pipe", "ignore"],
    })
      .trim()
      .split(" ")
      .map(Number);
    if (w > 0 && h > 0) {
      cell = [w, h];
    }
  } catch {
    // Keeps 1 x 2.
  }
  const app = runTui({
    spec: await load(path),
    mouse: true,
    components,
    agent: agentServer({ name, allow: () => true }),
  });
  const outcome = await app.done();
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
