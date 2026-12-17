---
name: rex-tui
description: Opens a terminal UI that you write as a json-render spec, in a Rex pane beside yours, and reads and uses it with the rex-tui MCP tools. It has buttons, lists, forms, tables, charts, and real pictures in the person's colors - image files, HTML pages, SVG drawings and Mermaid diagrams. Use it when the person asks for a TUI or asks you to show them something. Use it on your own, without being asked, when a picture says more than text - when the person asks how a screen, a page or a part of a UI should look or be laid out (draw two or three options, and let them pick), when a diagram explains how parts or steps connect, or when screenshots prove a visual change. Also use it for choices and forms, such as approving a deploy, picking items or filling in values.
---

# Rex TUI

## Open a TUI

1. Run `REXSTACK tui prompt` once. It prints the components, their props, the actions and the spec format.
2. Write the spec to a file: JSON patches one a line, as the prompt shows, or one JSON object with `root`, `elements` and `state`.
3. Run `REXSTACK tui open FILE` in the background. It checks the spec and its pictures first. If it prints problems, fix them and run it again. Then it opens the TUI in a pane to the right of yours, and waits for it to close.
4. While the TUI is open, the person can still talk to you in your pane. `snapshot` (rex-tui MCP) shows the TUI's screen, components and state. `act` focuses, types and presses. Use `act` only when the person asks you to use the TUI.
5. When the TUI closes, the command prints the outcome as JSON: `exitCode`, `result` and `state`. Continue from it.

Give each button that ends the TUI an `exit` action, with a `result` that says what the person chose. If the person closes the pane, the command prints no outcome and says so.

## Pictures

Show pictures on your own only when a picture says more than text:

- A design question: two or three layouts, styles or flows. Draw each option as an HTML page, and show them in a `Gallery`.
- A diagram: how parts, data or steps connect. Write it in Mermaid, and show it in an `Image`.
- Evidence: screenshots of a UI before and after a change, or of a visual test, in a `Gallery`.

When text is enough, answer in text. When the person asks to see something, show it.

Start from an example. Copy its folder next to your work, and change it:

- `EXAMPLES/choose`: a design question. Two pages in a `Gallery`, a button for each, and a note field.
- `EXAMPLES/explain`: a Mermaid diagram with a short text, and a field for a question.
- `EXAMPLES/evidence`: before and after, with Approve and Reject.

A `Gallery` puts its pictures side by side or one above the other, whichever makes them larger in the pane. Use it for two or more pictures. The person can click a picture, or press z, to see it alone. They can't choose by a click on a picture, so give a button for each option.

### Pages

- Link the style sheet: `<link rel="stylesheet" href="REXCSS">`. It has the person's colors, and classes for common parts: the frames `.window` (with `.top` and `.url`) and `.phone` (with `.screen`), `.card`, `.btn` and `.btn.primary`, `.badge`, `.nav`, `.tabs`, tables, `.row`, `.col` and `.grid`. Its colors are variables: `--bg`, `--fg`, `--dim`, `--line`, `--panel`, `--raised`, `--accent`, `--green`, `--yellow`, `--red`, `--blue`, `--violet`, `--orange` and `--pink`. Read the sheet once for the rest.
- With the sheet, a page has no background of its own: its frame sits on the pane, and its empty edges are cut off. Put a screen in a `.window` or a `.phone`.
- Give each picture the page's size in CSS pixels, as `width` and `height`: 1024 x 640 for a desktop page, and 470 x 924 for a phone in its frame.
- The pane scales a page down. Use text of 16px or more, and few words.
- Load nothing from the network.
- Look at a page before the person does: `REXSTACK tui render FILE [WIDTH HEIGHT]` draws it as the pane will, and prints the path of a PNG. Read the PNG, and fix what looks wrong.

### Diagrams

Write the diagram in Mermaid, in a `.mmd` file. The pane draws it in the person's colors, without a background. Keep it to about 12 nodes. A diagram with a mistake shows Mermaid's message in its place, so render it first.

### Changes

While the TUI is open, edit a picture's file, and the pane draws it again within a second or two. So when the person asks in your pane for a change to a picture, edit its file. Do not open a new TUI.
