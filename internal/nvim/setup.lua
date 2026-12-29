-- Runs before Neovim reads any config, so that a config can use it.
local config, theme, groups = ...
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
