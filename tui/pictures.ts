// The pictures of a TUI's Image components. Each one is drawn or decoded in
// the background, so the pane opens at once. When a picture's file changes,
// the pane draws it again. A click on a picture, or z, shows it alone in the
// pane.
import { readFileSync, statSync } from "node:fs";
import { basename, resolve } from "node:path";
import { createImage, drawImage, text, truncate, wrap, type Frame, type Image, type Key, type Rect } from "tui";

/** Draws or decodes a picture, and returns the path of its pixels. */
export type Load = (src: string, width: number, height: number) => Promise<string>;

interface Picture {
  readonly src: string;
  readonly width: number;
  readonly height: number;
  image?: Image;
  error?: string;
  drawing: boolean;
  // The file's time and size when it was last drawn.
  stamp: string;
}

export interface PictureOptions {
  /** The folder that src paths are relative to. */
  readonly base: string;
  /** The size of a cell in pixels. */
  readonly cell: readonly [number, number];
  readonly load: Load;
  /** Draws the pane again. */
  readonly redraw: () => void;
}

export function createPictures(options: PictureOptions) {
  const { base, cell, load, redraw } = options;
  const all = new Map<string, Picture>();
  // The labels that galleries give their pictures.
  const labels = new Map<Picture, string>();
  // The pictures in the last frame, in order, where a click finds them.
  let shown: { rect: Rect; picture: Picture }[] = [];
  let zoom: { picture: Picture; order: Picture[] } | undefined;

  function stampOf(src: string): string {
    try {
      const s = statSync(src);
      return `${s.mtimeMs}:${s.size}`;
    } catch {
      return "";
    }
  }

  function start(picture: Picture) {
    picture.drawing = true;
    const stamp = stampOf(picture.src);
    load(picture.src, picture.width, picture.height)
      .then(
        (path) => {
          const b = readFileSync(path);
          const pixels = new Uint8Array(b.buffer, b.byteOffset + 8, b.length - 8);
          picture.image = createImage(pixels, b.readUInt32LE(0), b.readUInt32LE(4));
          picture.error = undefined;
        },
        (e: unknown) => {
          picture.error = e instanceof Error ? e.message : String(e);
        },
      )
      .finally(() => {
        picture.drawing = false;
        picture.stamp = stamp;
        redraw();
      });
  }

  function pictureOf(props: Record<string, unknown>): Picture {
    const src = resolve(base, String(props.src));
    const width = Number(props.width ?? 0) || 0;
    const height = Number(props.height ?? 0) || 0;
    const key = `${src}\0${width}\0${height}`;
    let picture = all.get(key);
    if (!picture) {
      picture = { src, width, height, drawing: false, stamp: "" };
      all.set(key, picture);
      start(picture);
    }
    return picture;
  }

  // fit is the largest area in rect with a picture's shape, width x height,
  // at the top of rect, in the middle.
  function fit(rect: Rect, width: number, height: number): Rect {
    const [w, h] = cell;
    let columns = rect.columns;
    let rows = Math.round((columns * w * height) / (width * h));
    if (rows > rect.rows) {
      rows = rect.rows;
      columns = Math.round((rows * h * width) / (height * w));
    }
    columns = Math.max(1, Math.min(columns, rect.columns));
    return { x: rect.x + Math.floor((rect.columns - columns) / 2), y: rect.y, columns, rows: Math.max(1, rows) };
  }

  function say(frame: Frame, rect: Rect, message: string, error: boolean) {
    const style = error ? frame.theme.destructive : frame.theme.muted;
    wrap(message, Math.max(1, rect.columns))
      .slice(0, rect.rows)
      .forEach((line, i) => text(frame, rect.x, rect.y + i, line, style, rect));
  }

  // place draws a picture in rect, or what keeps it from showing.
  function place(frame: Frame, rect: Rect, picture: Picture) {
    if (picture.image) {
      const area = fit(rect, picture.image.width, picture.image.height);
      drawImage(frame, area, picture.image);
      shown.push({ rect: area, picture });
    } else if (picture.error) {
      say(frame, rect, `${basename(picture.src)}: ${picture.error}`, true);
    } else {
      say(frame, rect, `Drawing ${basename(picture.src)}…`, false);
    }
  }

  // shapeOf is a picture's width and height, or the size of its page until
  // it is drawn.
  function shapeOf(picture: Picture): [number, number] {
    if (picture.image) {
      return [picture.image.width, picture.image.height];
    }
    return [picture.width || 1280, picture.height || 800];
  }

  function show(picture: Picture | undefined) {
    zoom = picture ? { picture, order: shown.map((s) => s.picture) } : undefined;
    redraw();
  }

  return {
    /** Starts a frame. */
    begin() {
      if (!zoom) {
        shown = [];
      }
    },

    /** Draws an Image component's picture in rect, or what keeps it from showing. */
    draw(frame: Frame, rect: Rect, props: Record<string, unknown>) {
      if (rect.columns <= 0 || rect.rows <= 0) {
        return;
      }
      place(frame, rect, pictureOf(props));
    },

    /**
     * Draws a Gallery: its pictures, each under its label, in the number of
     * columns that makes the smallest picture largest.
     */
    gallery(frame: Frame, rect: Rect, props: Record<string, unknown>) {
      const items = (Array.isArray(props.items) ? props.items : []) as Record<string, unknown>[];
      if (items.length === 0 || rect.columns <= 0 || rect.rows <= 0) {
        return;
      }
      const pictures = items.map(pictureOf);
      const gap = [2, 1];
      const cells = (columns: number) => {
        const lines = Math.ceil(items.length / columns);
        return [
          Math.floor((rect.columns - gap[0] * (columns - 1)) / columns),
          Math.floor((rect.rows - gap[1] * (lines - 1)) / lines),
        ];
      };
      let best = 1;
      let most = -1;
      for (let columns = 1; columns <= items.length; columns++) {
        const [w, h] = cells(columns);
        if (w < 4 || h < 3) {
          continue;
        }
        const smallest = Math.min(
          ...pictures.map((p) => {
            const area = fit({ x: 0, y: 0, columns: w, rows: h - 1 }, ...shapeOf(p));
            return area.columns * cell[0] * area.rows * cell[1];
          }),
        );
        if (smallest > most) {
          best = columns;
          most = smallest;
        }
      }
      const [w, h] = cells(best);
      pictures.forEach((picture, i) => {
        const x = rect.x + (i % best) * (w + gap[0]);
        const y = rect.y + Math.floor(i / best) * (h + gap[1]);
        const area = { x, y: y + 1, columns: w, rows: Math.max(1, h - 1) };
        const label = typeof items[i]?.label === "string" ? String(items[i]?.label) : "";
        labels.set(picture, label);
        // The label starts where the picture does.
        const left = picture.image ? fit(area, picture.image.width, picture.image.height).x : x;
        text(frame, left, y, truncate(label, w - (left - x)), frame.theme.heading, rect);
        place(frame, area, picture);
      });
    },

    /** Draws the picture shown alone over the whole pane, if there is one. */
    zoomed(frame: Frame): boolean {
      if (!zoom) {
        return false;
      }
      const { columns, rows } = frame.rect;
      const { picture, order } = zoom;
      if (picture.image) {
        const area = fit({ x: 0, y: 0, columns, rows: Math.max(1, rows - 1) }, picture.image.width, picture.image.height);
        drawImage(frame, { ...area, y: Math.floor((rows - 1 - area.rows) / 2) }, picture.image);
      }
      const keys = order.length > 1 ? "esc back · ← → other pictures" : "esc back";
      text(frame, 1, rows - 1, labels.get(picture) || basename(picture.src), frame.theme.heading, frame.rect);
      text(frame, Math.max(1, columns - keys.length - 1), rows - 1, keys, frame.theme.muted, frame.rect);
      return true;
    },

    /** Takes clicks on pictures and the keys that show one alone. */
    key(key: Key): boolean {
      if (key.name === "mouse") {
        const mouse = key.mouse;
        if (!mouse || mouse.action !== "press" || mouse.button !== "left") {
          return false;
        }
        if (zoom) {
          show(undefined);
          return true;
        }
        const hit = shown.find(
          ({ rect }) => mouse.x >= rect.x && mouse.x < rect.x + rect.columns && mouse.y >= rect.y && mouse.y < rect.y + rect.rows,
        );
        if (hit) {
          show(hit.picture);
          return true;
        }
        return false;
      }
      const z = key.name === "char" && key.text === "z";
      if (zoom) {
        if (z || key.name === "escape") {
          show(undefined);
        } else if (key.name === "left" || key.name === "right") {
          const { picture, order } = zoom;
          const step = key.name === "left" ? -1 : 1;
          const next = order[(order.indexOf(picture) + step + order.length) % order.length];
          zoom = { picture: next ?? picture, order };
          redraw();
        }
        // The pane shows only the picture, so no other key may act.
        return true;
      }
      if (z && shown.length > 0) {
        show(shown[0]?.picture);
        return true;
      }
      return false;
    },

    /** Draws a picture again when its file changes, until the returned function runs. */
    watch(ms: number): () => void {
      const timer = setInterval(() => {
        for (const picture of all.values()) {
          if (!picture.drawing && picture.stamp !== stampOf(picture.src)) {
            start(picture);
          }
        }
      }, ms);
      timer.unref();
      return () => clearInterval(timer);
    },
  };
}
