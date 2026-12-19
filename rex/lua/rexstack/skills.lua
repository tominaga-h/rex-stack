-- Skills: search and read the skills of the agent in a pane, and put the ones
-- you pick into its prompt.
local util = require("rexstack.util")

return function(plugin)
  local opts = plugin.options or {}
  local BIN = util.bin(plugin)
  rex.action{
    name = "rexstack_skills",
    title = "Skills: Pick Skills for the Agent",
    description = "Search the skills of the agent in this pane, read them, and put the ones you pick into its prompt.",
    category = "rex-stack",
    keywords = "skills skill slash command claude codex pi pick search prompt SKILL.md",
    run = function(ctx)
      return util.side_pane(BIN, ctx, "skills", "after", 84, { BIN, "skills", ctx.block_id })
    end,
  }
  util.binder(opts)("/", "ctrl+alt+shift+s", "rexstack_skills")
end
