-- Runs statements with Enter, and keeps each connection's queries in a file
-- that is saved while the user types.
local channel = vim.api.nvim_list_uis()[1].chan
local group = vim.api.nvim_create_augroup('nvsql_queries', {})
local stamps = {} -- by buffer: the state of the file when we last touched it

local function run(text, cursor, selected)
  vim.rpcnotify(channel, 'nvsql_run', text, cursor, selected)
end

vim.keymap.set('n', '<CR>', function()
  if vim.bo.buftype ~= '' then -- the command-line window, quickfix and so on
    return '<CR>'
  end
  local row, column = unpack(vim.api.nvim_win_get_cursor(0))
  local lines = vim.api.nvim_buf_get_lines(0, 0, -1, true)
  run(table.concat(lines, '\n'), vim.api.nvim_buf_get_offset(0, row - 1) + column, false)
  return ''
end, { expr = true, desc = 'Run the statement under the cursor' })

vim.keymap.set('x', '<CR>', function()
  local lines = vim.fn.getregion(vim.fn.getpos('v'), vim.fn.getpos('.'), { type = vim.fn.mode() })
  run(table.concat(lines, '\n'), 0, true)
  return '<Esc>'
end, { expr = true, desc = 'Run the selection' })

local function stamp(buffer)
  local file = vim.uv.fs_stat(vim.api.nvim_buf_get_name(buffer))
  return file and ('%d.%d:%d'):format(file.mtime.sec, file.mtime.nsec, file.size) or ''
end

local function save(buffer)
  if not stamps[buffer] or not vim.bo[buffer].modified then
    return
  end
  if stamp(buffer) ~= stamps[buffer] then
    vim.notify('Not saved: the file has changed. :w! keeps yours, :e! takes the other.', vim.log.levels.WARN)
    return
  end
  vim.api.nvim_buf_call(buffer, function()
    vim.cmd('silent! noautocmd lockmarks write!')
  end)
  stamps[buffer] = stamp(buffer)
end

vim.api.nvim_create_autocmd({ 'InsertLeave', 'TextChanged', 'CursorHoldI' }, {
  group = group,
  callback = function(event) save(event.buf) end,
})
vim.api.nvim_create_autocmd({ 'BufWritePost', 'BufReadPost' }, {
  group = group,
  callback = function(event)
    if stamps[event.buf] then
      stamps[event.buf] = stamp(event.buf)
    end
  end,
})
vim.api.nvim_create_autocmd('BufWipeout', {
  group = group,
  callback = function(event) stamps[event.buf] = nil end,
})

local function open(path)
  require('nvsql').close_definition() -- it is about the connection before
  local old = vim.api.nvim_get_current_buf()
  local unnamed = vim.api.nvim_buf_get_name(old) == '' and vim.bo[old].buftype == ''
  if not unnamed and not stamps[old] then
    return -- the user is busy with a file of their own
  end
  local typed = unnamed and vim.bo[old].modified and vim.api.nvim_buf_get_lines(old, 0, -1, true) or {}

  vim.fn.mkdir(vim.fs.dirname(path), 'p', tonumber('700', 8))
  vim.cmd('silent keepalt hide noswapfile edit ' .. vim.fn.fnameescape(path))
  local buffer = vim.api.nvim_get_current_buf()
  stamps[buffer] = stamp(buffer)
  if vim.bo[buffer].filetype == '' then
    vim.bo[buffer].filetype = 'sql'
  end

  if #typed > 0 then
    local empty = vim.api.nvim_buf_line_count(buffer) == 1 and vim.api.nvim_buf_get_lines(buffer, 0, 1, true)[1] == ''
    vim.api.nvim_buf_set_lines(buffer, empty and 0 or -1, -1, true, typed)
    save(buffer)
  end
  if unnamed and old ~= buffer and vim.api.nvim_buf_is_valid(old) then
    vim.api.nvim_buf_delete(old, { force = true })
  end
end

package.loaded['nvsql'] = { open = open }
