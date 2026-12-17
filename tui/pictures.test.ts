// Run with: node --test tui/
import assert from "node:assert/strict";
import { mkdtempSync, utimesSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import type { Spec } from "@json-render/core";
import { createSession, renderSession, standardComponents, type ComponentRenderContext } from "@json-render/tui";
import { createTestApp } from "tui";
import { createPictures, type Load } from "./pictures.ts";

const tick = () => new Promise((done) => setTimeout(done, 30));

// open runs a spec as app.ts does, in a test terminal that draws pictures.
function open(elements: Spec["elements"], columns: number, rows: number) {
  const dir = mkdtempSync(join(tmpdir(), "pictures-test-"));
  const loads: string[] = [];
  // The pixels of a 160 x 100 picture, as rexstack tui pixels makes them.
  const pixels = join(dir, "pixels.rgba");
  const b = Buffer.alloc(8 + 160 * 100 * 4, 255);
  b.writeUInt32LE(160, 0);
  b.writeUInt32LE(100, 4);
  writeFileSync(pixels, b);
  const load: Load = async (src) => {
    loads.push(src);
    return pixels;
  };
  for (const name of ["a.png", "b.png"]) {
    writeFileSync(join(dir, name), "");
  }
  const session = createSession({ spec: { root: "main", elements, state: {} } as Spec });
  let app: ReturnType<typeof createTestApp> | undefined;
  const pictures = createPictures({
    base: dir,
    cell: [10, 20],
    load,
    redraw: () => {
      app?.frame.redraw();
      app?.settle();
    },
  });
  const components = {
    ...standardComponents,
    Image: (ctx: ComponentRenderContext) => pictures.draw(ctx.frame, ctx.rect, ctx.node.props),
    Gallery: (ctx: ComponentRenderContext) => pictures.gallery(ctx.frame, ctx.rect, ctx.node.props),
  };
  app = createTestApp({
    columns,
    rows,
    graphics: true,
    mouse: true,
    keys: (key) => pictures.key(key),
    view: (frame) => {
      pictures.begin();
      if (!pictures.zoomed(frame)) {
        renderSession(frame, session, components);
      }
    },
  });
  app.settle();
  return { app, dir, loads, pictures };
}

const gallery: Spec["elements"] = {
  main: {
    type: "Gallery",
    props: { items: [{ src: "a.png", label: "A side" }, { src: "b.png", label: "B side" }] },
    children: [],
  },
};

test("a picture shows once its pixels are ready", async () => {
  const { app } = open({ main: { type: "Image", props: { src: "a.png" }, children: [] } }, 60, 20);
  assert.ok(app.screen().join("\n").includes("Drawing a.png…"));
  await tick();
  assert.ok(!app.screen().join("\n").includes("Drawing"));
  assert.match(app.graphics(), /a=t,f=32,s=160,v=100/);
});

test("a gallery puts its pictures side by side in a wide pane", async () => {
  const { app } = open(gallery, 120, 20);
  await tick();
  const a = app.find("A side");
  const b = app.find("B side");
  assert.equal(a?.y, b?.y);
});

test("a gallery puts its pictures one above the other in a tall pane", async () => {
  const { app } = open(gallery, 40, 60);
  await tick();
  const a = app.find("A side");
  const b = app.find("B side");
  assert.equal(a?.x, b?.x);
  assert.ok((b?.y ?? 0) > (a?.y ?? 0));
});

test("a click shows a picture alone, and esc goes back", async () => {
  const { app } = open(gallery, 120, 20);
  await tick();
  const a = app.find("A side");
  assert.ok(a);
  app.click(a.x + 2, a.y + 3);
  assert.ok(app.screen().join("\n").includes("esc back"));
  assert.ok(app.screen().join("\n").includes("A side"));
  app.press("right");
  assert.ok(app.screen().join("\n").includes("B side"));
  app.press("escape");
  assert.ok(!app.screen().join("\n").includes("esc back"));
});

test("a picture is drawn again when its file changes", async () => {
  const { dir, loads, pictures } = open({ main: { type: "Image", props: { src: "a.png" }, children: [] } }, 60, 20);
  await tick();
  assert.equal(loads.length, 1);
  const stop = pictures.watch(10);
  const later = new Date(Date.now() + 5000);
  utimesSync(join(dir, "a.png"), later, later);
  await tick();
  stop();
  assert.equal(loads.length, 2);
});
