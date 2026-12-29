-- Tells nvsql which of h, j, k and l lead to another split, so that ctrl+w can
-- move on to the next pane at the edge.
local channel = vim.api.nvim_list_uis()[1].chan
local last

local function report()
  local here, directions = vim.fn.winnr(), {}
  for _, direction in ipairs({ 'h', 'j', 'k', 'l' }) do
    if vim.fn.winnr(direction) ~= here then
      table.insert(directions, direction)
    end
  end
  local now = table.concat(directions)
  if now ~= last then
    last = now
    vim.rpcnotify(channel, 'nvsql_splits', directions)
  end
end

-- Entering a window may redraw nothing, and rearranging windows (ctrl+w L)
-- fires no event at all, so watch for both.
vim.api.nvim_create_autocmd({ 'WinEnter', 'TabEnter' }, {
  group = vim.api.nvim_create_augroup('nvsql', {}),
  callback = report,
})
vim.api.nvim_set_decoration_provider(vim.api.nvim_create_namespace('nvsql'), {
  on_end = vim.schedule_wrap(report),
})
report()
