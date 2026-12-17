// Run with: node --test tui/
import assert from "node:assert/strict";
import { test } from "node:test";
import type { Spec } from "@json-render/core";
import { createSession, renderSession, standardComponents } from "@json-render/tui";
import { createTestApp } from "tui";
import { kit } from "./kit.ts";

// open draws a spec with the kit, in a test terminal.
function open(elements: Spec["elements"], columns: number, rows: number) {
  const session = createSession({ spec: { root: "board", elements, state: {} } as Spec });
  const app = createTestApp({
    columns,
    rows,
    view: (frame) => renderSession(frame, session, { ...standardComponents, ...kit }),
  });
  // Lets the springs and the draw-in come to rest.
  for (let i = 0; i < 40; i++) {
    app.advance(50);
  }
  app.settle();
  return app;
}

const stat = (label: string, value: number) => ({ type: "Stat", props: { label, value, format: "int" }, children: [] });

test("a board gives its parts the rows they need, and the chart the rest", () => {
  const app = open(
    {
      board: { type: "Board", props: {}, children: ["header", "stats", "chart"] },
      header: { type: "Header", props: { title: "vigil", live: false }, children: [] },
      stats: { type: "Row", props: {}, children: ["a", "b"] },
      a: stat("Checks", 42),
      b: stat("Slow", 7),
      chart: { type: "AreaChart", props: { title: "Latency", series: [{ values: [1, 3, 2, 5] }] }, children: [] },
    },
    80,
    30,
  );
  const header = app.find("vigil");
  const checks = app.find("Checks");
  const chart = app.find("Latency");
  assert.ok(header && checks && chart);
  // The header has 2 rows and a gap, the stats 6 rows and a gap.
  assert.equal(checks.y - header.y, 3);
  assert.equal(chart.y - checks.y, 7);
  // The chart fills the rest: its card's bottom edge is near the bottom of the screen.
  const bottom = app.screen().findLastIndex((line) => line.includes("╰"));
  assert.ok(bottom >= 26, `the chart ends at row ${bottom}`);
});

test("a row spreads its parts evenly over the lines it needs", () => {
  const elements: Spec["elements"] = {
    board: { type: "Board", props: {}, children: ["stats"] },
    stats: { type: "Row", props: {}, children: ["a", "b", "c", "d"] },
    a: stat("One", 1),
    b: stat("Two", 2),
    c: stat("Three", 3),
    d: stat("Four", 4),
  };
  const wide = open(elements, 100, 20);
  assert.equal(new Set(["One", "Two", "Three", "Four"].map((l) => wide.find(l)?.y)).size, 1);
  // 4 cards don't fit in 50 columns: they go in 2 + 2, not 3 + 1.
  const narrow = open(elements, 50, 20);
  const [one, two, three, four] = ["One", "Two", "Three", "Four"].map((l) => narrow.find(l));
  assert.ok(one && two && three && four);
  assert.equal(one.y, two.y);
  assert.equal(three.y, four.y);
  assert.ok(three.y > one.y);
});

test("a stat shows its value in large digits once it has counted up", () => {
  const app = open({ board: { type: "Board", props: {}, children: ["s"] }, s: stat("Checks", 42) }, 40, 10);
  const screen = app.screen().join("\n");
  // 4 is drawn "█ █", "▀▀█", "  ▀" in half blocks: its first row is in the screen.
  assert.match(screen, /█ █ ▀▀█/);
});
