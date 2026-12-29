-- Runs statements with Enter, and keeps each connection's queries in a file
-- that is saved while the user types.
local channel = vim.api.nvim_list_uis()[1].chan
local group = vim.api.nvim_create_augroup('nvsql_queries', {})
local stamps = {} -- by buffer: the state of the file when we last touched it
local places = {} -- by path: where the cursor was when we closed the file
local queries -- the file of the current connection
local opening = false -- what we close ourselves doesn't count
local created -- the newest buffer, until it is entered
local replacements = {} -- by buffer: the one Neovim made to take its place

-- Cropped to one line, because Neovim stops for an Enter after a longer message.
-- Shown a moment later, because leaving insert mode clears that line.
local function warn(text)
  vim.schedule(function()
    while vim.fn.strdisplaywidth(text) > vim.v.echospace and text ~= '' do
      text = vim.fn.strcharpart(text, 0, vim.fn.strchars(text) - 1)
    end
    vim.notify(text, vim.log.levels.WARN)
  end)
end

-- What is wrong with a statement: underlined, with the message behind the line.
local mistakes = vim.api.nvim_create_namespace('nvsql')
local wrong -- the buffer with the mark, and the lines of the statement, if there is one

local function forget()
  if wrong then
    vim.diagnostic.reset(mistakes)
    wrong = nil
  end
end

local function contents(buffer)
  return table.concat(vim.api.nvim_buf_get_lines(buffer, 0, -1, true), '\n')
end

local function lines(text) return '\n' .. text .. '\n' end

-- Offsets count bytes: at is where the statement starts in the buffer, first and
-- last are in the statement. Without anything in between, nothing is underlined.
local function mark(buffer, at, statement, first, last, message)
  forget()
  local text = vim.api.nvim_buf_is_loaded(buffer) and contents(buffer) or ''
  local rest = text:sub(at + #statement + 1)
  local longer = (statement:sub(-1) .. rest:sub(1, 1)):find('^[%w_$\128-\255][%w_$\128-\255]') -- its last word
  if text:sub(at + 1, at + #statement) ~= statement or longer then
    return -- the user has changed it in the meantime
  end
  local function place(offset)
    for row, line in ipairs(vim.api.nvim_buf_get_lines(buffer, 0, -1, true)) do
      if offset <= #line then
        return row - 1, offset
      end
      offset = offset - #line - 1
    end
  end
  local row, column = place(at + first)
  local last_row, last_column = place(at + last)
  vim.diagnostic.config({
    virtual_text = { prefix = '', spacing = 1 }, underline = last > first, signs = false, update_in_insert = true,
  }, mistakes)
  local first_row, final_row = place(at), place(at + #statement)
  wrong = { buffer = buffer, lines = table.concat(vim.api.nvim_buf_get_lines(buffer, first_row, final_row + 1, true), '\n') }
  vim.diagnostic.set(mistakes, buffer, { {
    lnum = row, col = column, end_lnum = last_row, end_col = last_column,
    message = message, severity = vim.diagnostic.severity.ERROR, source = 'nvsql',
  } })
end

vim.api.nvim_create_autocmd({ 'TextChanged', 'TextChangedI', 'TextChangedP' }, {
  group = group,
  callback = function(event)
    if wrong and wrong.buffer == event.buf and not lines(contents(event.buf)):find(lines(wrong.lines), 1, true) then
      forget()
    end
  end,
})

for _, map in ipairs({
  { key = '<CR>', purpose = 'run', does = 'Run' },
  { key = 'g<CR>', purpose = 'measure', does = 'Run and explain' },
  { key = 'gK', purpose = 'explain', does = 'Explain' },
}) do
  -- at is where the lines start in the buffer, or nil if they aren't in one piece.
  local function send(lines, cursor, selected, at)
    vim.schedule(forget) -- what was wrong the last time
    local buffer = at and vim.api.nvim_get_current_buf() or 0
    vim.rpcnotify(channel, 'nvsql_run', table.concat(lines, '\n'), cursor, selected, map.purpose, buffer, at or 0)
  end

  vim.keymap.set('n', map.key, function()
    if vim.bo.buftype ~= '' then -- the command-line window, quickfix and so on
      return map.key
    end
    local row, column = unpack(vim.api.nvim_win_get_cursor(0))
    send(vim.api.nvim_buf_get_lines(0, 0, -1, true), vim.api.nvim_buf_get_offset(0, row - 1) + column, false, 0)
    return '<Ignore>' -- with nothing, Neovim waits for more and draws no changes
  end, { expr = true, desc = map.does .. ' the statement under the cursor' })

  vim.keymap.set('x', map.key, function()
    local from, to, mode = vim.fn.getpos('v'), vim.fn.getpos('.'), vim.fn.mode()
    local first = (from[2] < to[2] or from[2] == to[2] and from[3] < to[3]) and from or to
    local start = vim.api.nvim_buf_get_offset(0, first[2] - 1)
    local at = ({ v = start + first[3] - 1, V = start })[mode] -- and none for a block
    send(vim.fn.getregion(from, to, { type = mode }), 0, true, at)
    return '<Esc>'
  end, { expr = true, desc = map.does .. ' the selection' })
end

local function stamp(buffer)
  local file = vim.uv.fs_stat(vim.api.nvim_buf_get_name(buffer))
  return file and ('%d.%d:%d'):format(file.mtime.sec, file.mtime.nsec, file.size) or ''
end

local function save(buffer)
  if not stamps[buffer] or not vim.bo[buffer].modified then
    return
  end
  if stamp(buffer) ~= stamps[buffer] then
    warn('Not saved: file changed. :w! yours, :e! theirs')
    return
  end
  vim.api.nvim_buf_call(buffer, function()
    vim.cmd('silent! noautocmd lockmarks write!')
  end)
  if not vim.bo[buffer].modified then
    stamps[buffer] = stamp(buffer)
  end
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

-- Neovim would ask what to do about a file that changed elsewhere. We know: take
-- it, unless there is something to lose. In that case, save warns.
vim.api.nvim_create_autocmd('FileChangedShell', {
  group = group,
  callback = function(event)
    if stamps[event.buf] then
      vim.v.fcs_choice = vim.bo[event.buf].modified and '' or 'reload'
    end
  end,
})

-- What can't be saved, because the file has changed elsewhere, goes to a file of
-- its own next to it.
local function saveCopy(buffer)
  local copy = vim.api.nvim_buf_get_name(buffer):gsub('%.sql$', '') .. os.date('.unsaved-%Y%m%d-%H%M%S.sql')
  local lines = vim.api.nvim_buf_get_lines(buffer, 0, -1, true)
  if vim.fn.writefile(lines, copy) ~= 0 then
    return false
  end
  warn('Kept as ' .. vim.fs.basename(copy))
  return true
end

-- Closes the queries of the connection before. Left open, they would run on the
-- new one, and unsaved they would keep Neovim from quitting.
local function closeOld(current)
  for buffer in pairs(vim.deepcopy(stamps)) do
    if buffer ~= current and vim.api.nvim_buf_is_valid(buffer) then
      if vim.bo[buffer].modified and stamp(buffer) == stamps[buffer] then
        save(buffer)
      end
      if not vim.bo[buffer].modified or saveCopy(buffer) then
        vim.api.nvim_buf_delete(buffer, { force = true })
      end
    end
  end
end

-- Opens the file in the current window.
local function edit(path)
  local old = vim.api.nvim_get_current_buf()
  if stamps[old] then
    places[vim.api.nvim_buf_get_name(old)] = vim.api.nvim_win_get_cursor(0)
  end
  vim.cmd('silent keepalt hide noswapfile edit ' .. vim.fn.fnameescape(path))
  local buffer = vim.api.nvim_get_current_buf()
  if buffer ~= old and places[path] then
    pcall(vim.api.nvim_win_set_cursor, 0, places[path]) -- the file may be shorter now
  end
  stamps[buffer] = stamps[buffer] or stamp(buffer)
  if vim.bo[buffer].filetype == '' then
    vim.bo[buffer].filetype = 'sql'
  end
  return buffer
end

local function show(path)
  require('nvsql').close_definition() -- it is about the connection before
  vim.fn.mkdir(vim.fs.dirname(path), 'p', tonumber('700', 8))
  local old = vim.api.nvim_get_current_buf()
  local unnamed = vim.api.nvim_buf_get_name(old) == '' and vim.bo[old].buftype == ''
  local current
  for _, buffer in ipairs(vim.api.nvim_list_bufs()) do -- bufnr() would take the path for a pattern
    if vim.api.nvim_buf_get_name(buffer) == path then
      current = buffer
    end
  end
  for _, window in ipairs(vim.api.nvim_list_wins()) do
    local buffer = vim.api.nvim_win_get_buf(window)
    if stamps[buffer] and buffer ~= current and window ~= vim.api.nvim_get_current_win() then
      current = vim.api.nvim_win_call(window, function() return edit(path) end)
    end
  end
  if not unnamed and not stamps[old] then
    closeOld(current)
    return -- the user is busy with a file of their own
  end
  local typed = unnamed and vim.bo[old].modified and vim.api.nvim_buf_get_lines(old, 0, -1, true) or {}

  local buffer = edit(path)
  closeOld(buffer)

  if #typed > 0 then
    local empty = vim.api.nvim_buf_line_count(buffer) == 1 and vim.api.nvim_buf_get_lines(buffer, 0, 1, true)[1] == ''
    vim.api.nvim_buf_set_lines(buffer, empty and 0 or -1, -1, true, typed)
    vim.api.nvim_win_set_cursor(0, { vim.api.nvim_buf_line_count(buffer), #typed[#typed] }) -- typing goes on there
    save(buffer)
  end
  if unnamed and old ~= buffer and vim.api.nvim_buf_is_valid(old) then
    vim.api.nvim_buf_delete(old, { force = true })
  end
end

local function open(path, adapter)
  vim.g.nvsql_adapter = adapter or vim.g.nvsql_adapter -- for FileType autocommands
  queries, opening = path, true
  local ok, problem = pcall(show, path)
  opening = false
  if not ok then
    error(problem, 0)
  end
end

-- Closing the last buffer leaves an empty one without a name, which nobody saves.
-- Show the queries again instead, unless they are still in sight. Buffers the
-- user made are left alone. Fast typing may get into the replacement before we
-- do, and then moves along.
local function comeBack(replacement)
  local buffer = vim.api.nvim_get_current_buf()
  local nameless = vim.api.nvim_buf_get_name(buffer) == '' and vim.bo[buffer].buftype == ''
  local empty = not vim.bo[buffer].modified and vim.api.nvim_buf_line_count(buffer) == 1
    and vim.api.nvim_buf_get_lines(buffer, 0, 1, true)[1] == ''
  if not queries or not nameless or not (empty or buffer == replacement) then
    return
  end
  for _, window in ipairs(vim.api.nvim_list_wins()) do
    if stamps[vim.api.nvim_win_get_buf(window)] then
      return
    end
  end
  open(queries)
end

vim.api.nvim_create_autocmd({ 'BufDelete', 'BufWipeout' }, {
  group = group,
  callback = function(event)
    if opening then
      return
    end
    local replacement = replacements[event.buf]
    replacements[event.buf] = nil
    vim.schedule(function() comeBack(replacement) end) -- once it is gone
  end,
})
-- When the last buffer goes, Neovim makes the replacement, unloads the old one,
-- enters the replacement and only then deletes the old one.
vim.api.nvim_create_autocmd('BufNew', {
  group = group,
  callback = function(event) created = event.buf end,
})
vim.api.nvim_create_autocmd('BufUnload', {
  group = group,
  callback = function(event) replacements[event.buf] = created end,
})
vim.api.nvim_create_autocmd('BufEnter', {
  group = group,
  callback = function() created = nil end,
})

package.loaded['nvsql'] = { open = open, mark = mark }
