-- Runs statements with Enter, and keeps each connection's queries in a file
-- that is saved while the user types. Gets the keys for each action.
local keys = ...
local channel = vim.api.nvim_list_uis()[1].chan
local group = vim.api.nvim_create_augroup('nvsql_queries', {})
local stamps = {} -- by buffer: the state of the file when we last touched it
local files = {} -- by buffer: the file we were told to open. Neovim may call it something else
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

-- The queries that a request is from. Old ones that could not be closed are still those of
-- the connection before.
local function origin()
  return files[vim.api.nvim_get_current_buf()] or queries or ''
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

-- What came of statements that ran together, behind their last lines.
local outcomes = vim.api.nvim_create_namespace('nvsql_outcomes')
local noted = {} -- by buffer: a list of marks, each with what must not change

local function forget_outcomes()
  for buffer in pairs(noted) do
    if vim.api.nvim_buf_is_valid(buffer) then
      vim.api.nvim_buf_clear_namespace(buffer, outcomes, 0, -1)
    end
  end
  noted = {}
end

local function contents(buffer)
  return table.concat(vim.api.nvim_buf_get_lines(buffer, 0, -1, true), '\n')
end

local function lines(text) return '\n' .. text .. '\n' end

-- Returns a function that turns an offset into a row and a column, or nil if the
-- user has changed the statement in the meantime. Offsets count bytes: at is where
-- the statement starts in the buffer.
local function placing(buffer, at, statement)
  local text = vim.api.nvim_buf_is_loaded(buffer) and contents(buffer) or ''
  local rest = text:sub(at + #statement + 1, at + #statement + 1)
  local longer = (statement:sub(-1) .. rest):find('^[%w_$\128-\255][%w_$\128-\255]') -- its last word
  if text:sub(at + 1, at + #statement) ~= statement or longer then
    return nil
  end
  return function(offset)
    for row, line in ipairs(vim.api.nvim_buf_get_lines(buffer, 0, -1, true)) do
      if offset <= #line then
        return row - 1, offset
      end
      offset = offset - #line - 1
    end
  end
end

-- What a mark is about: the statement, and what is before it on its first line.
local function around(buffer, id)
  local row, column, details = unpack(vim.api.nvim_buf_get_extmark_by_id(buffer, outcomes, id, { details = true }))
  if not row then
    return nil
  end
  local ok, found = pcall(vim.api.nvim_buf_get_text, buffer, row, 0, details.end_row, details.end_col, {})
  return ok and column .. ':' .. table.concat(found, '\n') or nil
end

local function note(buffer, at, statement, text)
  local place = placing(buffer, at, statement)
  if not place then
    return
  end
  local row, column = place(at)
  local last_row, last_column = place(at + #statement)
  local id = vim.api.nvim_buf_set_extmark(buffer, outcomes, row, column, {
    end_row = last_row, end_col = last_column, end_right_gravity = true,
  })
  local shown = vim.api.nvim_buf_set_extmark(buffer, outcomes, last_row, last_column, {
    virt_text = { { ' ' .. text, 'Comment' } }, virt_text_pos = 'eol', hl_mode = 'combine',
  })
  noted[buffer] = noted[buffer] or {}
  table.insert(noted[buffer], { id = id, shown = shown, about = around(buffer, id) })
end

-- first and last are offsets in the statement. Without anything in between,
-- nothing is underlined.
local function mark(buffer, at, statement, first, last, message)
  forget()
  local place = placing(buffer, at, statement)
  if not place then
    return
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
    noted[event.buf] = noted[event.buf] and vim.tbl_filter(function(n)
      local same = around(event.buf, n.id) == n.about
      if not same then
        vim.api.nvim_buf_del_extmark(event.buf, outcomes, n.id)
        vim.api.nvim_buf_del_extmark(event.buf, outcomes, n.shown)
      end
      return same
    end, noted[event.buf])
  end,
})

-- Sets each key of an action. In windows of Neovim's own, such as the command-line
-- window, it is Vim's key.
local function map(mode, action, description, ours, act)
  for _, key in ipairs(keys[action] or {}) do
    vim.keymap.set(mode, key, function()
      if not ours() then return key end
      return act() or '<Ignore>' -- with nothing, Neovim waits for more and draws no changes
    end, { expr = true, desc = description })
  end
end

local function always() return true end
local function editing() return vim.bo.buftype == '' end

for _, kind in ipairs({
  { action = 'run statement', purpose = 'run', does = 'Run' },
  { action = 'measure statement', purpose = 'measure', does = 'Run and explain' },
  { action = 'explain statement', purpose = 'explain', does = 'Explain' },
}) do
  -- at is where the lines start in the buffer, or nil if they aren't in one piece.
  local function send(lines, cursor, selected, at)
    vim.schedule(function() -- what is about the last time
      forget()
      if kind.purpose == 'run' then
        forget_outcomes()
      end
    end)
    local buffer = at and vim.api.nvim_get_current_buf() or 0
    vim.rpcnotify(channel, 'nvsql_run', table.concat(lines, '\n'), cursor, selected, kind.purpose, buffer, at or 0, origin())
  end

  map('n', kind.action, kind.does .. ' the statement under the cursor', editing, function()
    local row, column = unpack(vim.api.nvim_win_get_cursor(0))
    send(vim.api.nvim_buf_get_lines(0, 0, -1, true), vim.api.nvim_buf_get_offset(0, row - 1) + column, false, 0)
  end)

  map('x', kind.action, kind.does .. ' the selection', always, function()
    local from, to, mode = vim.fn.getpos('v'), vim.fn.getpos('.'), vim.fn.mode()
    local first = (from[2] < to[2] or from[2] == to[2] and from[3] < to[3]) and from or to
    local start = vim.api.nvim_buf_get_offset(0, first[2] - 1)
    local at = ({ v = start + first[3] - 1, V = start })[mode] -- and none for a block
    send(vim.fn.getregion(from, to, { type = mode }), 0, true, at)
    return '<Esc>'
  end)
end

-- What Neovim says about a failure, without where in our code it was.
local function reason(problem)
  return (tostring(problem):gsub('^.*Vim%([^)]*%):', ''):gsub('%s+', ' '))
end

local function stamp(buffer)
  local file = vim.uv.fs_stat(vim.api.nvim_buf_get_name(buffer))
  return file and ('%d.%d:%d'):format(file.mtime.sec, file.mtime.nsec, file.size) or ''
end

-- Runs something that writes a file. If that fails, for example because the disk is
-- full, a backup brings back what was there, so there has to be one.
local function safely(write)
  local writebackup, backupskip = vim.o.writebackup, vim.o.backupskip
  vim.o.writebackup, vim.o.backupskip = true, ''
  local ok, problem = pcall(write)
  vim.o.writebackup, vim.o.backupskip = writebackup, backupskip
  return ok, problem
end

local function read_only(buffer)
  local name = vim.api.nvim_buf_get_name(buffer)
  return vim.bo[buffer].readonly or vim.uv.fs_stat(name) and not vim.uv.fs_access(name, 'W')
end

-- Only the user may read queries, and so what Neovim keeps to undo them: that file gets the
-- same permissions. A new file would let others read it.
local private = tonumber('600', 8)
local function protect(path)
  local file = vim.uv.fs_stat(path)
  if not file then
    local new = vim.uv.fs_open(path, 'a', private)
    if new then vim.uv.fs_close(new) end
  elseif bit.band(file.mode, tonumber('077', 8)) ~= 0 then
    vim.uv.fs_chmod(path, private)
  end
end

-- Returns whether nothing is left to save.
local function save(buffer)
  if not stamps[buffer] or not vim.bo[buffer].modified then
    return true
  end
  if stamp(buffer) ~= stamps[buffer] then
    warn('Not saved: file changed. :w! yours, :e! theirs')
    return false
  end
  if read_only(buffer) then
    warn('Not saved: the file is read-only. :w! saves')
    return false
  end
  local ok, problem = safely(function()
    protect(vim.api.nvim_buf_get_name(buffer))
    vim.api.nvim_buf_call(buffer, function() vim.cmd('silent noautocmd lockmarks write!') end)
  end)
  if not ok or vim.bo[buffer].modified then
    warn('Not saved: ' .. reason(problem))
    return false
  end
  stamps[buffer] = stamp(buffer)
  return true
end

vim.api.nvim_create_autocmd({ 'InsertLeave', 'TextChanged', 'CursorHoldI' }, {
  group = group,
  callback = function(event) save(event.buf) end,
})
-- Neovim can be told to end in the middle of a word, for example when the computer shuts
-- down. Then there is no time to save, so at most the last second is lost.
local saving = {} -- by buffer: whether it will be saved soon
vim.api.nvim_create_autocmd({ 'TextChangedI', 'TextChangedP' }, {
  group = group,
  callback = function(event)
    if not stamps[event.buf] or saving[event.buf] then
      return
    end
    saving[event.buf] = true
    vim.defer_fn(function()
      saving[event.buf] = nil
      if vim.api.nvim_buf_is_loaded(event.buf) then
        save(event.buf)
      end
    end, 1000)
  end,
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
  callback = function(event) stamps[event.buf], files[event.buf] = nil, nil end,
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
  protect(copy)
  local ok, result = pcall(vim.fn.writefile, lines, copy)
  if not ok or result ~= 0 then
    vim.fn.delete(copy) -- there may be half of it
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
      if save(buffer) or saveCopy(buffer) then
        vim.api.nvim_buf_delete(buffer, { force = true })
      end
    end
  end
end

-- Opens the file in the current window.
local function edit(path)
  local old = vim.api.nvim_get_current_buf()
  if stamps[old] then
    places[files[old]] = vim.api.nvim_win_get_cursor(0)
  end
  vim.cmd('silent keepalt hide noswapfile edit ' .. vim.fn.fnameescape(path))
  local buffer = vim.api.nvim_get_current_buf()
  if buffer ~= old and places[path] then
    pcall(vim.api.nvim_win_set_cursor, 0, places[path]) -- the file may be shorter now
  end
  stamps[buffer], files[buffer] = stamps[buffer] or stamp(buffer), path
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
    if files[buffer] == path or vim.api.nvim_buf_get_name(buffer) == path then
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
  if not ok then
    pcall(closeOld)
    warn('Not saved from here on: ' .. reason(problem))
  end
  opening = false
end

-- Whatever can't be asked about any more, because nvsql ends. Returns the names of the
-- files whose text could go nowhere.
local function keep()
  local lost = {}
  for buffer in pairs(vim.deepcopy(stamps)) do
    if vim.api.nvim_buf_is_loaded(buffer) and not save(buffer) then
      if saveCopy(buffer) then
        vim.bo[buffer].modified = false -- once is enough
      else
        table.insert(lost, vim.api.nvim_buf_get_name(buffer))
      end
    end
  end
  return lost
end

-- The screen goes first when nvsql is gone; by VimLeavePre the text would be too. If the
-- user quits with :qa!, it was their choice.
vim.api.nvim_create_autocmd('UILeave', {
  group = group,
  callback = function()
    if vim.v.exiting ~= 0 then
      keep()
    end
  end,
})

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

local function no_command_window() return vim.fn.getcmdwintype() == '' end

for action, list in pairs({ ['show history'] = 'history', ['show saved'] = 'saved queries' }) do
  map('n', action, 'Show the ' .. list, no_command_window, function() vim.rpcnotify(channel, 'nvsql_show', list) end)
end

-- Without a range it is the statement under the cursor, otherwise those lines.
vim.api.nvim_create_user_command('NvsqlSave', function(command)
  local selected = command.range > 0
  local row, column = unpack(vim.api.nvim_win_get_cursor(0))
  local first, last = selected and command.line1 - 1 or 0, selected and command.line2 or -1
  local lines = vim.api.nvim_buf_get_lines(0, first, last, true)
  local cursor = selected and 0 or vim.api.nvim_buf_get_offset(0, row - 1) + column
  vim.rpcnotify(channel, 'nvsql_save', table.concat(lines, '\n'), cursor, selected, command.args, origin())
end, { nargs = '*', range = true, desc = 'Save the statement under the cursor, or the selected lines' })

local function writable()
  return vim.bo.buftype == '' and vim.bo.modifiable and not vim.bo.readonly
end

-- Adds text below everything else, as one change, and puts the cursor on it.
local function put(path, adapter, text)
  if vim.fn.getcmdwintype() ~= '' then
    vim.cmd('quit') -- nothing else can be opened from there
  end
  if not writable() then
    for _, window in ipairs(vim.api.nvim_list_wins()) do
      if stamps[vim.api.nvim_win_get_buf(window)] then
        vim.api.nvim_set_current_win(window)
      end
    end
    if not writable() then
      vim.cmd('new') -- what is there stays in sight
      open(path, adapter)
    end
  end
  local buffer = vim.api.nvim_get_current_buf()
  local last = vim.api.nvim_buf_line_count(buffer)
  while last > 0 and vim.api.nvim_buf_get_lines(buffer, last - 1, last, true)[1]:find('^%s*$') do
    last = last - 1
  end
  local lines = vim.split((text:gsub('\n$', '')), '\n')
  if last > 0 then
    table.insert(lines, 1, '') -- apart from what is above
  end
  vim.api.nvim_buf_set_lines(buffer, last, -1, true, lines)
  vim.cmd("normal! m'") -- ctrl+o leads back
  vim.api.nvim_win_set_cursor(0, { last > 0 and last + 2 or 1, 0 })
  save(buffer)
end

package.loaded['nvsql'] = { open = open, mark = mark, note = note, put = put, keep = keep }
