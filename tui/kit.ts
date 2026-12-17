// Dashboard parts for rex-tui, drawn in color and motion: a Board that lays
// out its parts by their natural heights, Rows, a Header, Stats with large
// digits, AreaCharts, Bars, Uptime ticks, a Heatmap, and filled buttons.
import { Button, type ComponentRenderContext, type ResolvedNode } from "@json-render/tui";
import {
  createCanvas,
  createSpring,
  createTransition,
  drawBox,
  drawCanvas,
  text,
  truncate,
  widthOf,
  type Canvas,
  type Frame,
  type Rect,
  type StyleInput,
} from "tui";
import { z } from "zod";

// ---- Color ----

type RGB = [number, number, number];

const parse = (hex: string): RGB => {
  const v = Number.parseInt(hex.slice(1), 16);
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255];
};
const hexOf = (c: RGB) => `#${c.map((v) => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, "0")).join("")}`;
const intOf = (c: RGB) => (Math.round(c[0]) << 16) | (Math.round(c[1]) << 8) | Math.round(c[2]);

const lin = (v: number) => ((v /= 255) <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
const gam = (x: number) => 255 * (x <= 0.0031308 ? 12.92 * x : 1.055 * Math.max(0, x) ** (1 / 2.4) - 0.055);

function lab([r, g, b]: RGB): RGB {
  const [R, G, B] = [lin(r), lin(g), lin(b)];
  const l = Math.cbrt(0.4122214708 * R + 0.5363325363 * G + 0.0514459929 * B);
  const m = Math.cbrt(0.2119034982 * R + 0.6806995451 * G + 0.1073969566 * B);
  const s = Math.cbrt(0.0883024619 * R + 0.2817188376 * G + 0.6299787005 * B);
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ];
}

function rgbOfLab([L, a, b]: RGB): RGB {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [
    gam(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    gam(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    gam(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  ];
}

/** Blends a toward b by t, in OKLab, so the colors between two hues stay bright. */
function mix(a: RGB, b: RGB, t: number): RGB {
  const [x, y] = [lab(a), lab(b)];
  return rgbOfLab([x[0] + (y[0] - x[0]) * t, x[1] + (y[1] - x[1]) * t, x[2] + (y[2] - x[2]) * t]);
}

/** The color at t, from 0 to 1, on a gradient through stops. */
function along(stops: RGB[], t: number): RGB {
  const f = Math.max(0, Math.min(1, t)) * (stops.length - 1);
  const i = Math.min(Math.floor(f), stops.length - 2);
  return mix(stops[i] as RGB, stops[i + 1] as RGB, f - i);
}

// ---- Palette ----

const hues = ["accent", "green", "yellow", "red", "blue", "violet", "orange", "pink"] as const;
type Hue = (typeof hues)[number];
const ramps = ["aurora", "ocean", "sunset", "fire", "heat", "status"] as const;

let P: Record<string, RGB> = {};

/** Sets the colors, from the terminal's: rexstack tui terminal reads them. */
export function setColors(c: Record<string, string>) {
  const d: Record<string, string> = {
    bg: "#16181d", fg: "#d8dee9", dim: "#878b93", faint: "#60636b", line: "#393c42", panel: "#1f2126",
    raised: "#292c31", accent: "#44d6d6", green: "#66da85", yellow: "#fbc044", red: "#f66d67",
    blue: "#65a7fa", violet: "#b296ff", orange: "#fd923e", pink: "#f080b8",
  };
  P = Object.fromEntries(Object.keys(d).map((k) => [k, parse(c[k] ?? d[k] ?? "#888888")]));
}
setColors({});

const white: RGB = [255, 255, 255];

function hueOf(name: unknown, fallback: Hue = "accent"): RGB {
  return P[typeof name === "string" && (hues as readonly string[]).includes(name) ? name : fallback] as RGB;
}

/** A gradient by name, or one from dark to light of a hue. */
function rampOf(name: unknown, hue: RGB = P.accent as RGB): RGB[] {
  const p = P as Record<string, RGB>;
  switch (name) {
    case "aurora":
      return [p.violet, p.blue, p.accent, p.green] as RGB[];
    case "ocean":
      return [p.blue, p.accent, p.green] as RGB[];
    case "sunset":
      return [p.violet, p.pink, p.orange, p.yellow] as RGB[];
    case "fire":
      return [p.red, p.orange, p.yellow] as RGB[];
    case "heat":
      return [mix(p.bg as RGB, p.blue as RGB, 0.45), p.blue, p.violet, p.pink, p.orange, p.yellow] as RGB[];
    case "status":
      return [p.green, p.yellow, p.red] as RGB[];
  }
  return [mix(hue, p.bg as RGB, 0.55), hue, mix(hue, white, 0.3)];
}

const fg = (c: RGB, more: StyleInput = {}): StyleInput => ({ fg: hexOf(c), ...more });

// ---- Numbers ----

/** A value as its digits and a unit: "312" and "ms", "99.9" and "%". */
function formatted(value: number, format: unknown): [string, string] {
  const fixed = (v: number) => (Math.abs(v) >= 100 ? v.toFixed(0) : Math.abs(v) >= 10 ? v.toFixed(1) : v.toFixed(2));
  switch (format) {
    case "ms":
      return value >= 1000 ? [fixed(value / 1000), "s"] : [value.toFixed(0), "ms"];
    case "pct":
      return [value >= 0.9995 ? "100" : (value * 100).toFixed(value >= 0.99 ? 2 : 1), "%"];
    case "compact":
      return value >= 1e6 ? [fixed(value / 1e6), "M"] : value >= 1e3 ? [fixed(value / 1e3), "k"] : [fixed(value), ""];
    case "int":
      return [Math.round(value).toString(), ""];
  }
  return [Number.isInteger(value) ? value.toString() : fixed(value), ""];
}

const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : Number(v));
const list = <T>(v: unknown) => (Array.isArray(v) ? (v as T[]) : []);

// ---- Motion ----

const springs = new Map<string, ReturnType<typeof createSpring>>();
const sweeps = new Map<string, ReturnType<typeof createTransition>>();

/** A value that springs to its target: from 0 the first time, then from where it was. */
function moving(frame: Frame, key: string, target: number): number {
  let s = springs.get(key);
  if (!s) {
    s = createSpring(0, { stiffness: 70, damping: 18 });
    springs.set(key, s);
  }
  if (s.target !== target) {
    s.to(target);
  }
  return s.update(frame);
}

/** How far a part has drawn in, from 0 to 1, the first time it shows. */
function shown(frame: Frame, key: string): number {
  let t = sweeps.get(key);
  if (!t) {
    t = createTransition(0, { duration: 900 });
    t.to(1);
    sweeps.set(key, t);
  }
  return t.update(frame);
}

// ---- Big digits ----

// 3 by 5 pixels each; ".", ":" and "," are 1 pixel wide.
const glyphs: Record<string, string[]> = {
  "0": ["###", "#.#", "#.#", "#.#", "###"],
  "1": [".#.", "##.", ".#.", ".#.", "###"],
  "2": ["###", "..#", "###", "#..", "###"],
  "3": ["###", "..#", "###", "..#", "###"],
  "4": ["#.#", "#.#", "###", "..#", "..#"],
  "5": ["###", "#..", "###", "..#", "###"],
  "6": ["###", "#..", "###", "#.#", "###"],
  "7": ["###", "..#", "..#", "..#", "..#"],
  "8": ["###", "#.#", "###", "#.#", "###"],
  "9": ["###", "#.#", "###", "..#", "###"],
  ".": [".", ".", ".", ".", "#"],
  ":": [".", "#", ".", "#", "."],
  "-": ["...", "...", "###", "...", "..."],
  "%": ["#.#", "..#", ".#.", "#..", "#.#"],
  ",": [".", ".", ".", "#", "#"],
  "x": ["...", "#.#", ".#.", "#.#", "..."],
  "/": ["..#", "..#", ".#.", "#..", "#.."],
  " ": ["..", "..", "..", "..", ".."],
};

const bigWidth = (s: string) => [...s].reduce((w, ch) => w + (glyphs[ch]?.[0]?.length ?? 3) + 1, -1);

/** Draws digits 3 rows tall, in half blocks, colored along a gradient from left to right. */
function drawBig(frame: Frame, x: number, y: number, s: string, ramp: RGB[], clip: Rect) {
  const total = Math.max(1, bigWidth(s));
  let at = 0;
  for (const ch of s) {
    const g = glyphs[ch] ?? glyphs[" "] as string[];
    const w = g[0]?.length ?? 3;
    for (let col = 0; col < w; col++) {
      const style = fg(along(ramp, (at + col) / total), { bold: true });
      for (let row = 0; row < 3; row++) {
        const top = g[row * 2]?.[col] === "#";
        const bottom = g[row * 2 + 1]?.[col] === "#";
        const cell = top && bottom ? "█" : top ? "▀" : bottom ? "▄" : " ";
        if (cell !== " ") {
          text(frame, x + at + col, y + row, cell, style, clip);
        }
      }
    }
    at += w + 1;
  }
}

// ---- Cards ----

/** Draws a rounded card with its title in the top edge, and returns the rect inside. */
function card(frame: Frame, rect: Rect, title: unknown, accent?: RGB): Rect {
  const inner = drawBox(frame.cells, rect, { border: "rounded", style: frame.styles.style(fg(P.line as RGB)) });
  if (typeof title === "string" && title && rect.columns > 6) {
    const label = truncate(title, rect.columns - 7);
    text(frame, rect.x + 2, rect.y, " ● ", fg(accent ?? (P.accent as RGB)), rect);
    text(frame, rect.x + 5, rect.y, `${label} `, fg(P.fg as RGB, { bold: true }), rect);
  }
  return { x: inner.x + 1, y: inner.y, columns: Math.max(0, inner.columns - 2), rows: inner.rows };
}

// ---- Layout ----

/** The fewest columns a part looks right in: a Row wraps its parts to keep them this wide. */
function minColumns(node: ResolvedNode): number {
  switch (node.type) {
    case "Stat":
      return 14;
    case "AreaChart":
      return 30;
    case "Bars":
    case "Heatmap":
      return 26;
    case "Uptime":
      return 28;
  }
  return 24;
}

/** How a Row lays out its parts in columns: how many on a line, and how many lines. */
function rowShape(node: ResolvedNode, columns: number) {
  const gap = 1;
  const n = Math.max(1, node.children.length);
  const widest = Math.max(...node.children.map(minColumns), 1);
  const most = Math.max(1, Math.min(n, Math.floor((columns + gap) / (widest + gap))));
  // As many lines as needed, with the parts spread evenly over them: 4 in 2 + 2, not 3 + 1.
  const lines = Math.ceil(n / most);
  return { perLine: Math.ceil(n / lines), lines, gap };
}

/** How many rows a part needs in a Board, or -1 to share what is left. */
function rowsOf(node: ResolvedNode, columns: number): number {
  const p = node.props;
  if (typeof p.size === "number" && p.size > 0) {
    return p.size;
  }
  switch (node.type) {
    case "Header":
      return 2;
    case "Stat":
      return 6;
    case "Bars":
      return list(p.items).length + 2;
    case "Uptime":
      return list(p.items).length + 2;
    case "Heatmap":
      return list(p.rows).length + 3;
    case "Text":
      return Math.max(1, Math.ceil(widthOf(String(p.content ?? "")) / Math.max(1, columns)));
    case "Button":
      return 1;
    case "Input":
      return p.label ? 2 : 1;
    case "Row": {
      const { perLine, lines } = rowShape(node, columns);
      const each = node.children.map((c) => rowsOf(c, columns / perLine));
      return each.some((r) => r < 0) || each.length === 0 ? -1 : Math.max(...each) * lines + (lines - 1);
    }
    case "Stack": {
      if (p.direction !== "horizontal") {
        return -1;
      }
      const each = node.children.map((c) => rowsOf(c, columns / Math.max(1, node.children.length)));
      return each.some((r) => r < 0) || each.length === 0 ? -1 : Math.max(...each);
    }
  }
  return -1;
}

function board(ctx: ComponentRenderContext) {
  const { rect, node } = ctx;
  const gap = typeof node.props.gap === "number" ? node.props.gap : 1;
  const pad = 1;
  const area = { x: rect.x + pad * 2, y: rect.y + pad, columns: rect.columns - pad * 4, rows: rect.rows - pad * 2 };
  const kids = node.children;
  const want = kids.map((k) => rowsOf(k, area.columns));
  const fixed = want.filter((r) => r >= 0).reduce((a, b) => a + b, 0) + gap * Math.max(0, kids.length - 1);
  const flex = want.filter((r) => r < 0).length;
  // Charts get at least 8 rows; what is last on the board gives way.
  const share = flex > 0 ? Math.max(8, Math.floor((area.rows - fixed) / flex)) : 0;
  let y = area.y;
  kids.forEach((kid, i) => {
    const rows = Math.min((want[i] ?? -1) < 0 ? share : (want[i] as number), area.y + area.rows - y);
    if (rows > 0) {
      ctx.renderNode(kid, { x: area.x, y, columns: area.columns, rows });
    }
    y += rows + gap;
  });
}

function row(ctx: ComponentRenderContext) {
  const { rect, node } = ctx;
  const { perLine, lines, gap } = rowShape(node, rect.columns);
  const height = Math.floor((rect.rows - (lines - 1)) / lines);
  for (let line = 0; line < lines; line++) {
    const kids = node.children.slice(line * perLine, (line + 1) * perLine);
    const weights = kids.map((k) => (typeof k.props.weight === "number" && k.props.weight > 0 ? k.props.weight : 1));
    const total = weights.reduce((a, b) => a + b, 0);
    const space = rect.columns - gap * Math.max(0, kids.length - 1);
    const y = rect.y + line * (height + 1);
    let x = rect.x;
    kids.forEach((kid, i) => {
      const columns = i === kids.length - 1 ? rect.x + rect.columns - x : Math.floor((space * (weights[i] ?? 1)) / total);
      ctx.renderNode(kid, { x, y, columns, rows: height });
      x += columns + gap;
    });
  }
}

// ---- Parts ----

function header(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const ramp = rampOf(p.ramp ?? "aurora");
  const title = String(p.title ?? "");
  const t = frame.time / 1000;
  [...title].forEach((ch, i) => {
    text(frame, rect.x + i, rect.y, ch, fg(along(ramp, (i / Math.max(1, title.length - 1) + t * 0.15) % 1), { bold: true }), rect);
  });
  const clockWidth = p.live !== false ? 17 : 0;
  if (p.subtitle) {
    const room = rect.columns - widthOf(title) - 2 - clockWidth;
    text(frame, rect.x + widthOf(title) + 2, rect.y, truncate(String(p.subtitle), Math.max(0, room)), fg(P.dim as RGB), rect);
  }
  if (p.live !== false) {
    const clock = new Date().toTimeString().slice(0, 8);
    const pulse = 0.55 + 0.45 * Math.sin(t * 3);
    text(frame, rect.x + rect.columns - 15, rect.y, "●", fg(mix(P.bg as RGB, P.green as RGB, pulse)), rect);
    text(frame, rect.x + rect.columns - 13, rect.y, `live ${clock}`, fg(P.dim as RGB), rect);
  }
  // A thin line under the title that shimmers through the gradient.
  for (let x = 0; x < rect.columns; x++) {
    const f = x / Math.max(1, rect.columns - 1);
    const c = along(ramp, (f + t * 0.08) % 1);
    text(frame, rect.x + x, rect.y + 1, "━", fg(mix(P.bg as RGB, c, 0.35 + 0.65 * (1 - f * 0.6))), rect);
  }
}

function stat(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const hue = hueOf(p.color);
  const inner = card(frame, rect, p.label, hue);
  if (inner.rows < 4) {
    return;
  }
  const ramp = [mix(hue, white, 0.45), hue];
  // The digits start at the top of the card when it has only the rows it needs.
  const top = inner.rows >= 5 ? inner.y + 1 : inner.y;
  const target = typeof p.value === "number" ? p.value : Number.NaN;
  let digits: string;
  let unit: string;
  if (Number.isFinite(target)) {
    // It counts up in the unit and with the decimals of its target.
    const now = moving(frame, `${node.key}:value`, target);
    const [goal, goalUnit] = formatted(target, p.format);
    const decimals = goal.includes(".") ? (goal.split(".")[1]?.length ?? 0) : 0;
    const scale = goalUnit === "%" ? 100 : goalUnit === "s" || goalUnit === "k" ? 1e-3 : goalUnit === "M" ? 1e-6 : 1;
    digits = Math.abs(now - target) < 1e-9 ? goal : (now * scale).toFixed(decimals);
    unit = goalUnit;
  } else {
    [digits, unit] = [String(p.value ?? "—"), ""];
  }
  if (typeof p.unit === "string") {
    unit = p.unit;
  }
  // Fewer decimals, until the large digits fit: 28.3k becomes 28k.
  while (digits.includes(".") && bigWidth(digits) > inner.columns) {
    const [whole, part = ""] = digits.split(".");
    digits = part.length > 1 ? Number(digits).toFixed(part.length - 1) : String(Math.round(Number(digits)) || whole);
  }
  const big = [...digits].every((ch) => ch in glyphs) && bigWidth(digits) <= inner.columns;
  const beside = big && bigWidth(digits) + widthOf(unit) + 1 <= inner.columns;
  const last = inner.y + inner.rows - 1;
  let x = inner.x;
  if (big) {
    drawBig(frame, inner.x, top, digits, ramp, inner);
    if (beside) {
      text(frame, inner.x + bigWidth(digits) + 1, top + 2, unit, fg(P.dim as RGB), inner);
    } else if (unit) {
      // No room beside the digits: the unit starts the last row.
      text(frame, x, last, unit, fg(P.dim as RGB), inner);
      x += widthOf(unit) + 1;
    }
  } else {
    text(frame, inner.x, top + 1, `${digits}${unit}`, fg(hue, { bold: true }), inner);
  }
  const history = list<number>(p.history).map(num).filter(Number.isFinite);
  const delta = num(p.delta);
  if (Number.isFinite(delta) && delta !== 0) {
    const good = (delta > 0) === (p.good !== "down");
    const mark = `${delta > 0 ? "▲" : "▼"} ${p.deltaText ?? formatted(Math.abs(delta), p.format).join("")}`;
    text(frame, x, last, mark, fg(good ? (P.green as RGB) : (P.red as RGB), { bold: true }), inner);
    x += widthOf(mark) + 2;
  }
  if (history.length > 1 && x < inner.x + inner.columns - 4) {
    spark(frame, { x, y: last, columns: inner.x + inner.columns - x, rows: 1 }, history, rampOf(undefined, hue));
  }
}

const levels = [" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"];

/** A value at x of width columns, from values spread over them, linearly between two. */
function sample(values: number[], x: number, width: number): number {
  const f = (x / Math.max(1, width - 1)) * (values.length - 1);
  const i = Math.floor(f);
  const a = values[i] ?? 0;
  const b = values[Math.min(values.length - 1, i + 1)] ?? a;
  return a + (b - a) * (f - i);
}

/** A sparkline of bars, one row tall, colored by height: the newest values that fit. */
function spark(frame: Frame, rect: Rect, values: number[], ramp: RGB[]) {
  const shown = values.slice(-rect.columns);
  const min = Math.min(...shown);
  const span = Math.max(...shown) - min || 1;
  shown.forEach((v, i) => {
    const level = Math.max(1, Math.round(((v - min) / span) * 8));
    text(frame, rect.x + rect.columns - shown.length + i, rect.y, levels[level] as string, fg(along(ramp, level / 8)), rect);
  });
}

/**
 * Fills the area under values in solid blocks, with a top edge in eighths of a
 * cell: each row's color is along ramp by its height, darker toward the bottom.
 */
function fill(frame: Frame, rect: Rect, values: number[], min: number, max: number, ramp: RGB[], reveal: number) {
  const H = rect.rows;
  const span = max - min || 1;
  // More values than columns: each column is the mean of its values.
  if (values.length > rect.columns * 2) {
    const per = values.length / rect.columns;
    values = Array.from({ length: rect.columns }, (_, x) => {
      const part = values.slice(Math.floor(x * per), Math.max(Math.floor(x * per) + 1, Math.floor((x + 1) * per)));
      return part.reduce((a, b) => a + b, 0) / part.length;
    });
  }
  for (let x = 0; x < Math.floor(rect.columns * reveal); x++) {
    const h = Math.max(0, Math.min(H, ((sample(values, x, rect.columns) - min) / span) * H));
    const full = Math.floor(h);
    const color = (row: number) => {
      const f = (row + 0.5) / H;
      return mix(along(ramp, f), P.bg as RGB, 0.6 * (1 - f) ** 1.5);
    };
    for (let r = 0; r < full; r++) {
      text(frame, rect.x + x, rect.y + H - 1 - r, "█", fg(color(r)), rect);
    }
    const part = Math.round((h - full) * 8);
    if (part > 0 && full < H) {
      text(frame, rect.x + x, rect.y + H - 1 - full, levels[part] as string, fg(color(full)), rect);
    }
  }
}

/** Draws a series as a line of braille dots, in a hue. */
function lines(canvas: Canvas, values: number[], min: number, max: number, hue: RGB, reveal: number) {
  const W = canvas.width;
  const H = canvas.height;
  const span = max - min || 1;
  let before = -1;
  for (let x = 0; x < Math.floor(W * reveal); x++) {
    const top = H - 1 - Math.round(((sample(values, x, W) - min) / span) * (H - 1));
    canvas.line(Math.max(0, x - 1), before < 0 ? top : before, x, top, intOf(hue));
    before = top;
  }
}

function areaChart(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const series = list<Record<string, unknown>>(p.series)
    .map((s) => ({ name: String(s.name ?? ""), values: list<number>(s.values).map(num).filter(Number.isFinite), color: s.color }))
    .filter((s) => s.values.length > 0);
  const first = series[0];
  const latest = first ? formatted(first.values[first.values.length - 1] ?? 0, p.format).join("") : "";
  const legend = series.length > 1 ? series.reduce((w, s) => w + widthOf(s.name) + 4, 0) : 0;
  const room = rect.columns - 9 - widthOf(latest) - legend;
  const title = typeof p.title === "string" && widthOf(p.title) > room ? truncate(p.title, Math.max(4, room)) : p.title;
  const inner = card(frame, rect, title, first ? hueOf(first.color) : undefined);
  if (!first || inner.rows < 3 || inner.columns < 12) {
    return;
  }
  const all = series.flatMap((s) => s.values);
  const low = Math.min(...all);
  const high = Math.max(...all);
  // Some room under the lowest value, so that it still shows as an area.
  const min = Number.isFinite(num(p.min)) ? num(p.min) : low >= 0 ? Math.max(0, low - (high - low) * 0.25) : low;
  const max = Number.isFinite(num(p.max)) ? num(p.max) : high;
  // The newest value, and a legend for more than one series, in the title row.
  let right = rect.x + rect.columns - 3 - widthOf(latest);
  text(frame, right, rect.y, ` ${latest} `, fg(hueOf(first.color), { bold: true }), rect);
  if (series.length > 1) {
    for (const s of [...series].reverse()) {
      const label = `● ${s.name}`;
      right -= widthOf(label) + 2;
      text(frame, right, rect.y, label, fg(hueOf(s.color)), rect);
    }
  }
  const labels = [max, (max + min) / 2, min].map((v) => formatted(v, p.format).join(""));
  const axis = Math.max(...labels.map(widthOf)) + 1;
  const bottom = Array.isArray(p.labels) ? 1 : 0;
  const plot = { x: inner.x + axis, y: inner.y, columns: inner.columns - axis, rows: inner.rows - bottom };
  labels.forEach((l, i) => {
    const y = plot.y + Math.round((i / 2) * (plot.rows - 1));
    text(frame, plot.x - 1 - widthOf(l), y, l, fg(P.faint as RGB), inner);
  });
  // Faint guides at the labels' heights.
  for (const f of [0, 0.5, 1]) {
    const y = plot.y + Math.round(f * (plot.rows - 1));
    for (let x = 0; x < plot.columns; x += 2) {
      text(frame, plot.x + x, y, "┄", fg(P.line as RGB), inner);
    }
  }
  const reveal = shown(frame, `${node.key}:sweep`);
  if (series.length === 1) {
    fill(frame, plot, first.values, min, max, rampOf(p.ramp, hueOf(first.color)), reveal);
  } else {
    const canvas = createCanvas("braille");
    canvas.resize(plot.columns, plot.rows);
    series.forEach((s, i) => {
      const hue = hueOf(s.color, hues[i % hues.length]);
      lines(canvas, s.values, min, max, hue, reveal);
    });
    drawCanvas(frame, plot, canvas);
  }
  if (bottom) {
    const ls = list<string>(p.labels).map(String);
    const y = inner.y + inner.rows - 1;
    ls.forEach((l, i) => {
      const x = plot.x + Math.round((i / Math.max(1, ls.length - 1)) * (plot.columns - widthOf(l)));
      text(frame, x, y, l, fg(P.faint as RGB), inner);
    });
  }
}

const eighths = ["", "▏", "▎", "▍", "▌", "▋", "▊", "▉"];

function bars(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const items = list<Record<string, unknown>>(p.items).map((it) => ({ label: String(it.label ?? ""), value: num(it.value), color: it.color }));
  const inner = card(frame, rect, p.title, hueOf(p.color));
  const max = Number.isFinite(num(p.max)) ? num(p.max) : Math.max(0, ...items.map((i) => i.value).filter(Number.isFinite));
  const labelWidth = Math.min(Math.floor(inner.columns / 3), Math.max(0, ...items.map((i) => widthOf(i.label))));
  const values = items.map((i) => (Number.isFinite(i.value) ? formatted(i.value, p.format).join("") : "—"));
  const valueWidth = Math.max(0, ...values.map(widthOf));
  const track = inner.columns - labelWidth - valueWidth - 4;
  items.slice(0, inner.rows).forEach((it, i) => {
    const y = inner.y + i;
    text(frame, inner.x, y, truncate(it.label, labelWidth), fg(P.fg as RGB), inner);
    const v = moving(frame, `${node.key}:${i}`, Number.isFinite(it.value) && max > 0 ? it.value / max : 0);
    const cells = Math.max(0, v * track);
    const full = Math.floor(cells);
    const ramp = rampOf(p.ramp, hueOf(it.color ?? p.color));
    const x0 = inner.x + labelWidth + 2;
    for (let c = 0; c < track; c++) {
      const color = along(ramp, c / Math.max(1, track - 1));
      if (c < full) {
        text(frame, x0 + c, y, "█", fg(color), inner);
      } else if (c === full && cells - full > 0.06) {
        text(frame, x0 + c, y, eighths[Math.round((cells - full) * 7)] || "▏", fg(color), inner);
      } else if (c % 2 === 0) {
        text(frame, x0 + c, y, "·", fg(P.line as RGB), inner);
      }
    }
    const label = values[i] ?? "";
    text(frame, inner.x + inner.columns - widthOf(label), y, label, fg(P.fg as RGB, { bold: true }), inner);
  });
}

const stateColor = (s: unknown): RGB =>
  (s === "up" ? P.green : s === "slow" ? P.yellow : s === "down" ? P.red : P.line) as RGB;

function uptime(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const items = list<Record<string, unknown>>(p.items);
  const inner = card(frame, rect, p.title, P.green as RGB);
  const labelWidth = Math.min(Math.floor(inner.columns / 4), Math.max(0, ...items.map((i) => widthOf(String(i.label ?? "")))));
  items.slice(0, inner.rows).forEach((it, i) => {
    const y = inner.y + i;
    const states = list<string>(it.states);
    const down = states.filter((s) => s === "down").length;
    const share = states.length ? 1 - down / states.length : 1;
    const pct = formatted(share, "pct").join("");
    text(frame, inner.x, y, truncate(String(it.label ?? ""), labelWidth), fg(P.fg as RGB), inner);
    const room = inner.columns - labelWidth - 9;
    const shownStates = states.slice(-room);
    const reveal = shown(frame, `${node.key}:sweep`);
    shownStates.forEach((s, j) => {
      if (j / Math.max(1, shownStates.length) <= reveal) {
        text(frame, inner.x + labelWidth + 2 + (room - shownStates.length) + j, y, "▌", fg(stateColor(s)), inner);
      }
    });
    const color = share >= 0.999 ? P.green : share >= 0.99 ? P.yellow : P.red;
    text(frame, inner.x + inner.columns - widthOf(pct), y, pct, fg(color as RGB, { bold: true }), inner);
  });
}

function heatmap(ctx: ComponentRenderContext) {
  const { frame, rect, node } = ctx;
  const p = node.props;
  const rows = list<Record<string, unknown>>(p.rows);
  const inner = card(frame, rect, p.title, P.violet as RGB);
  const value = (v: unknown) => (v === null || v === undefined ? Number.NaN : num(v));
  const all = rows.flatMap((r) => list<number>(r.values).map(value)).filter(Number.isFinite);
  const min = Number.isFinite(num(p.min)) ? num(p.min) : Math.min(...all);
  const max = Number.isFinite(num(p.max)) ? num(p.max) : Math.max(...all);
  const ramp = rampOf(p.ramp ?? "heat");
  const labelWidth = Math.min(Math.floor(inner.columns / 4), Math.max(0, ...rows.map((r) => widthOf(String(r.label ?? "")))));
  const room = Math.floor((inner.columns - labelWidth - 2) / 2);
  const reveal = shown(frame, `${node.key}:sweep`);
  rows.slice(0, inner.rows - 1).forEach((r, i) => {
    const y = inner.y + i;
    text(frame, inner.x, y, truncate(String(r.label ?? ""), labelWidth), fg(P.fg as RGB), inner);
    const values = list<number>(r.values).map(value).slice(-room);
    values.forEach((v, j) => {
      if (j / Math.max(1, values.length) > reveal) {
        return;
      }
      const x = inner.x + labelWidth + 2 + j * 2;
      if (Number.isFinite(v)) {
        text(frame, x, y, "■", fg(along(ramp, (v - min) / (max - min || 1))), inner);
      } else {
        text(frame, x, y, "·", fg(P.line as RGB), inner);
      }
    });
  });
  // The scale, from low to high.
  const y = inner.y + inner.rows - 1;
  const lo = formatted(min, p.format).join("");
  const hi = formatted(max, p.format).join("");
  const x0 = inner.x + labelWidth + 2;
  const scale = Math.max(3, Math.min(12, inner.x + inner.columns - x0 - widthOf(lo) - widthOf(hi) - 2));
  text(frame, x0, y, lo, fg(P.faint as RGB), inner);
  for (let k = 0; k < scale; k++) {
    text(frame, x0 + widthOf(lo) + 1 + k, y, "▬", fg(along(ramp, k / Math.max(1, scale - 1))), inner);
  }
  text(frame, x0 + widthOf(lo) + scale + 2, y, hi, fg(P.faint as RGB), inner);
}

/** A button drawn as a filled pill, with the focus, keys and clicks of json-render's. */
function button(ctx: ComponentRenderContext) {
  const p = ctx.node.props;
  const disabled = p.disabled === true;
  const label = ` ${String(p.label ?? "")} `;
  Button.Root(
    ctx.frame,
    {
      id: ctx.node.id,
      label: String(p.label ?? ""),
      agent: p.agent === "secret" || p.agent === "hidden" ? p.agent : undefined,
      tone: typeof p.tone === "string" ? p.tone : undefined,
      disabled,
      onPress: () => ctx.emit("press"),
    },
    (root) =>
      Button.Face(root, ctx.rect, (part) => {
        const tone = p.tone === "success" ? P.green : p.tone === "destructive" ? P.red : p.tone === "primary" ? P.accent : P.fg;
        const style: StyleInput = disabled
          ? { fg: hexOf(P.faint as RGB), bg: hexOf(P.panel as RGB) }
          : part.focused
            ? { fg: hexOf(P.bg as RGB), bg: hexOf(tone as RGB), bold: true }
            : { fg: hexOf(tone as RGB), bg: hexOf(P.raised as RGB), bold: true };
        text(ctx.frame, ctx.rect.x, ctx.rect.y, label, style, ctx.rect);
      }),
  );
}

/** The renderers, by component name. */
export const kit = {
  Board: board,
  Row: row,
  Header: header,
  Stat: stat,
  AreaChart: areaChart,
  Bars: bars,
  Uptime: uptime,
  Heatmap: heatmap,
  Button: button,
};

/** Whether a spec has parts that move all the time, so the pane draws them on a timer. */
export const live = (types: string[]) => types.includes("Header");

const hue = z.enum(hues).optional();
const ramp = z.enum(ramps).optional();
const format = z.enum(["ms", "pct", "compact", "int"]).optional();

/** The components' definitions, for the catalog. */
export const kitDefinitions = {
  Board: {
    props: z.object({ gap: z.number().optional() }),
    slots: ["default"],
    events: [],
    description:
      "The root of a dashboard. It stacks its children from the top: each part gets the rows it needs (Header, Stat, Bars, Uptime, Heatmap, Text, Input, Button, and Rows of them), and AreaCharts, Images and Galleries share the rest.",
    example: {},
  },
  Row: {
    props: z.object({ weight: z.number().optional() }),
    slots: ["default"],
    events: [],
    description: "Puts its children side by side, in equal widths, or by each child's weight prop. Use it for a row of Stats, or two charts.",
    example: {},
  },
  Header: {
    props: z.object({ title: z.string(), subtitle: z.string().optional(), ramp, live: z.boolean().optional() }),
    slots: [],
    events: [],
    description: "A title in a moving gradient, a subtitle, a live clock, and a shimmering line under them. Put one at the top of a Board.",
    example: { title: "vigil", subtitle: "7 sites · last hour" },
  },
  Stat: {
    props: z.object({
      label: z.string(),
      value: z.union([z.number(), z.string()]),
      format,
      unit: z.string().optional(),
      color: hue,
      delta: z.number().optional(),
      deltaText: z.string().optional(),
      good: z.enum(["up", "down"]).optional(),
      history: z.array(z.number()).optional(),
      weight: z.number().optional(),
    }),
    slots: [],
    events: [],
    description:
      "A number in large digits that count up, in a card: a label, the value with its unit, a change (delta, with good saying which way is good), and a sparkline of its history. format: ms, pct (a share from 0 to 1), compact (12.3k) or int.",
    example: { label: "Uptime", value: 0.9993, format: "pct", color: "green", history: [1, 1, 0.98, 1] },
  },
  AreaChart: {
    props: z.object({
      title: z.string().optional(),
      series: z.array(z.object({ name: z.string().optional(), values: z.array(z.number()), color: hue })),
      min: z.number().optional(),
      max: z.number().optional(),
      format,
      ramp,
      labels: z.array(z.string()).optional(),
      weight: z.number().optional(),
    }),
    slots: [],
    events: [],
    description:
      "A chart in a card that draws itself in from the left. One series is an area filled with a gradient by height; more series are lines, with a legend. labels go under the chart, spread evenly, such as [\"60 min ago\", \"now\"].",
    example: { title: "Response time", series: [{ values: [120, 140, 95, 180], color: "accent" }], format: "ms" },
  },
  Bars: {
    props: z.object({
      title: z.string().optional(),
      items: z.array(z.object({ label: z.string(), value: z.number(), color: hue })),
      max: z.number().optional(),
      format,
      color: hue,
      ramp,
      weight: z.number().optional(),
    }),
    slots: [],
    events: [],
    description: "Horizontal bars in a card, filled with a gradient, that grow into place, with a label and a value on each row.",
    example: { title: "p95 by site", items: [{ label: "github", value: 540 }], format: "ms" },
  },
  Uptime: {
    props: z.object({
      title: z.string().optional(),
      items: z.array(z.object({ label: z.string(), states: z.array(z.enum(["up", "slow", "down", "none"])) })),
      weight: z.number().optional(),
    }),
    slots: [],
    events: [],
    description: "A status page's ticks in a card: one row an item, one tick a check, green up, yellow slow, red down, and the share of checks that were not down.",
    example: { title: "Last hour", items: [{ label: "github", states: ["up", "up", "slow", "down", "up"] }] },
  },
  Heatmap: {
    props: z.object({
      title: z.string().optional(),
      rows: z.array(z.object({ label: z.string(), values: z.array(z.number().nullable()) })),
      min: z.number().optional(),
      max: z.number().optional(),
      format,
      ramp,
      weight: z.number().optional(),
    }),
    slots: [],
    events: [],
    description: "A grid of colored squares in a card, one row an item, one square a value, with its scale. Good for values by hour or by day.",
    example: { title: "Latency by minute", rows: [{ label: "npm", values: [120, 133, 98] }], format: "ms" },
  },
};
