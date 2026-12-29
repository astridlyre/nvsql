-- Gives Neovim the colours of nvsql's theme. nvsql runs this with its channel
-- and the highlight groups of the theme.
local channel, groups = ...
local M = {}

local function report(palette)
  vim.rpcnotify(channel, 'nvsql_colors', palette)
end

function M.apply()
  -- Neovim's defaults have exact colours, which suit some terminals only. Drop
  -- those and keep the palette ones.
  for name, look in pairs(vim.api.nvim_get_hl(0, {})) do
    if look.fg or look.bg or look.sp then
      look.fg, look.bg, look.sp, look.default = nil, nil, nil, nil
      vim.api.nvim_set_hl(0, name, look)
    end
  end
  for name, look in pairs(groups) do
    if not pcall(vim.api.nvim_set_hl, 0, name, look) then
      look.dim = nil -- older versions can't draw this
      vim.api.nvim_set_hl(0, name, look)
    end
  end
  vim.g.colors_name = nil
  report(true)
  -- Any other colour scheme brings its own exact colours.
  vim.api.nvim_create_autocmd('ColorScheme', {
    group = vim.api.nvim_create_augroup('nvsql_theme', {}),
    callback = function() report(false) end,
  })
end

return M
