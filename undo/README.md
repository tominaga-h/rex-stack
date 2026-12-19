<h1 align="center">Agent Undo</h1>

<h3 align="center">A part of <a href="../README.md">rex-stack</a>, for Rex.</h3>

Before a coding agent runs a command that destroys files or work, a pane over the agent shows what it would destroy: how many files, how large, which ones have uncommitted changes, and a map of all of it. You decide. With "Keep a copy and allow", an instant copy is kept first, and one key brings the files back later.

```sh
rexd install tornikegomareli/rex-stack/undo
```

Then run "Agent Undo: Watch Claude Code" from the command palette once. Key for the list of copies: `ctrl+alt+shift+u`, or the leader and then `u`. Installing one part needs rexd 0.4.0 or later.

[rex-stack's README](../README.md#agent-undo) has everything this part does. `rexd install tornikegomareli/rex-stack` installs every part.
