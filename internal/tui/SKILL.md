---
name: rex-tui
description: Opens a terminal UI that you write as a json-render spec, in a Rex pane beside yours, and reads and uses it with the rex-tui MCP tools. It has buttons, lists, forms, tables, charts and real pictures (image files, and HTML or SVG pages that it draws). Use it when the person asks for a TUI or asks you to show them something. Use it on your own when a picture or a control works better than text, such as a design question with layouts to compare, a diagram of how parts connect, screenshots that prove a UI change, approving a deploy, picking items or filling in values.
---

# Rex TUI

1. Run `REXSTACK tui prompt` once. It prints the components, their props, the actions and the spec format.
2. Write the spec to a file: JSON patches one a line, as the prompt shows, or one JSON object with `root`, `elements` and `state`.
3. Run `REXSTACK tui open FILE` in the background. It checks the spec first. If it prints problems, fix the file and run it again. Then it opens the TUI in a pane to the right of yours, and waits for it to close.
4. While the TUI is open, `snapshot` (rex-tui MCP) shows its screen, components and state. `act` focuses, types and presses. Use `act` only when the person asks you to use the TUI.
5. When the TUI closes, the command prints the outcome as JSON: `exitCode`, `result` and `state`. Continue from it.

Give each button that ends the TUI an `exit` action, with a `result` that says what the person chose. If the person closes the pane, the command prints no outcome and says so.

## Pictures

The `Image` component shows a PNG, JPEG, GIF or WebP file, or an HTML or SVG page that Chrome draws. Rex shows the picture itself, not characters.

Show pictures on your own only when a picture says more than text:

- A design question: two or three layouts, styles or flows. Draw each option as an HTML page.
- A diagram: how parts, data or steps connect. Draw it as SVG, or as HTML with inline SVG.
- Evidence: screenshots of a UI before and after a change, or of a visual test.

When text is enough, answer in text. When the person asks to see something, show it.

How to show them:

- Write each page next to the spec, and give `src` relative to the spec. Set `width` and `height` to the page's size in CSS pixels, such as 390 x 844 for a phone screen. Use `font-family: system-ui` and text of 16px or more, because the pane scales the page down. Load nothing from the network, except a script that draws a diagram.
- Put a Text label above each picture, such as "A  Sidebar". The pane is usually tall and narrow, so put the options one above the other in a vertical Stack. Use a horizontal Stack only for narrow pictures, such as phone screens.
- The person can't click in a picture. Give a Button with an `exit` action for each option, and an Input for another answer when one can help. For evidence, give Approve and Reject.
