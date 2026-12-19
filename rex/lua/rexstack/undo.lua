-- Agent Undo: what agents destroyed, and one key to bring it back.
local util = require("rexstack.util")

return function(plugin)
  local opts = plugin.options or {}
  local BIN = util.bin(plugin)
  rex.action{
    name = "rexstack_undo",
    title = "Agent Undo: Bring Files Back",
    description = "List the commands Agent Undo stopped, and bring back the files an agent deleted.",
    category = "rex-stack",
    keywords = "undo restore deleted files rm rf agent claude trash recover git reset clean copy safety guard",
    run = function(ctx)
      return util.side_pane(BIN, ctx, "undo", "after", 76, { BIN, "undo" })
    end,
  }
  rex.action{
    name = "rexstack_undo_setup",
    title = "Agent Undo: Watch Claude Code",
    description = "Add the hook that shows you what a Claude Code command would destroy before it runs.",
    category = "rex-stack",
    keywords = "undo setup hook claude safety guard rm rf protect",
    run = function()
      return { output = util.run{ BIN, "undo", "setup" } }
    end,
  }
  util.binder(opts)("u", "ctrl+alt+shift+u", "rexstack_undo")
end
