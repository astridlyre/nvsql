-- Shows a definition in a tab of its own, and reports whether that is the
-- current one. Gets the keys for each action.
local keys = ...
local channel = vim.api.nvim_list_uis()[1].chan
local group = vim.api.nvim_create_augroup('nvsql_definition', {})
local buffer -- wiped out once no window shows it
local reading = false
local replacing = false -- we close it, not the user

local function report()
  local now = buffer ~= nil and vim.api.nvim_get_current_buf() == buffer
  if now ~= reading then
    reading = now
    vim.rpcnotify(channel, 'nvsql_reading', now)
  end
end

vim.api.nvim_create_autocmd({ 'BufEnter', 'WinEnter' }, { group = group, callback = report })

local function close()
  if buffer and vim.api.nvim_buf_is_valid(buffer) then
    replacing = true
    vim.api.nvim_buf_delete(buffer, { force = true }) -- its windows go too, but never the last one
    replacing = false
  end
  buffer = nil
  report()
end

local function show(name, text)
  close()
  buffer = vim.api.nvim_create_buf(false, true)
  vim.cmd('tab sbuffer ' .. buffer)
  vim.api.nvim_buf_set_lines(buffer, 0, -1, true, vim.split(text, '\n'))
  pcall(vim.api.nvim_buf_set_name, buffer, name) -- fails if there is a file with that name
  vim.bo[buffer].bufhidden = 'wipe'
  vim.bo[buffer].filetype = 'sql'
  vim.bo[buffer].modifiable = false
  local tab, asked = vim.api.nvim_get_current_tabpage(), false
  for _, key in ipairs(keys['close definition'] or {}) do
    vim.keymap.set('n', key, function()
      asked = true
      vim.cmd('bwipeout')
    end, { buffer = buffer, nowait = true, desc = 'Close the definition' })
  end
  vim.api.nvim_create_autocmd('BufWipeout', {
    group = group,
    buffer = buffer,
    callback = function()
      if replacing then
        return
      end
      vim.schedule(function() -- once we know whether the tab goes as well
        if asked or not vim.api.nvim_tabpage_is_valid(tab) then
          vim.rpcnotify(channel, 'nvsql_closed')
        end
      end)
    end,
  })
  report()
end

local M = package.loaded['nvsql']
M.show, M.close_definition = show, close
