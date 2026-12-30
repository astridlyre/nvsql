-- Runs before Neovim reads any config, so that a config can use it.
local config, theme, groups, colours = ...
local channel -- to nvsql, which started us and listens on stdio
for _, info in ipairs(vim.api.nvim_list_chans()) do
  if info.stream == 'stdio' then
    channel = info.id
  end
end

vim.g.nvsql = true
package.preload['nvsql.config'] = assert(loadstring(config, '@nvsql/config.lua'))
package.preload['nvsql.theme'] = function()
  return assert(loadstring(theme, '@nvsql/theme.lua'))(channel, groups)
end

-- Colours the buffer for the kind of database we are connected to, if Vim has no file for
-- it. Call it on the event Syntax.
package.preload['nvsql.syntax'] = function()
  return {
    apply = function()
      local own = colours[vim.g.nvsql_adapter]
      if own then
        vim.api.nvim_exec2(own, {})
      end
    end,
  }
end
