-- Offers names from the database to Neovim's own completion, and describes them
-- on K, as a language server that lives inside Neovim. It passes every question
-- on to nvsql.
local channel = vim.api.nvim_list_uis()[1].chan
local pending, last = {}, 0
local asked = nil -- where the menu was last asked for
local filetypes = { 'sql', 'mysql' }

-- A statement rarely reaches further than this from the cursor.
local max_lines, max_bytes = 500, 100000

-- The language server protocol has fixed kinds, without tables.
local kinds = { column = 5, table = 7, view = 8, alias = 6, database = 9, schema = 9, ['function'] = 3, keyword = 14, procedure = 3, event = 23, join = 18, snippet = 15 }

-- Returns a function that passes on requests of one kind, or gives the empty
-- answer when there is too much text.
local function ask(event, nothing)
  return function(id, params, callback, done)
    local buffer = vim.uri_to_bufnr(params.textDocument.uri)
    local row, column = params.position.line, params.position.character
    local first = math.max(row - max_lines, 0)
    local lines = vim.api.nvim_buf_get_lines(buffer, first, row + max_lines, false)
    local cursor = column
    for i = 1, row - first do
      cursor = cursor + #lines[i] + 1
    end
    local before = (lines[row - first + 1] or ''):sub(1, column)
    if event == 'nvsql_complete' then
      asked = { buffer = buffer, row = row, before = before }
    end
    local text = table.concat(lines, '\n')
    if #text > max_bytes then
      callback(nil, nothing)
      return
    end
    pending[id] = { callback = callback, done = done, row = row, column = column, before = before }
    vim.rpcnotify(channel, event, id, text, cursor)
  end
end

-- Neovim shows only what starts with exactly the typed letters, capitals and all. But nvsql has chosen already, so what fits in another way gets the letters
-- themselves to go by. Plugins need the name.
local function filter_text(match, typed)
  if package.loaded['blink.cmp'] or package.loaded['cmp'] or vim.startswith(match, typed) then
    return match
  end
  return typed
end

local function answer(id, replace, suggestions)
  local question = pending[id]
  pending[id] = nil
  if not question then
    return
  end
  local typed = question.before:sub(question.column - replace + 1)
  local range = {
    start = { line = question.row, character = question.column - replace },
    ['end'] = { line = question.row, character = question.column },
  }
  local items = {}
  for i, s in ipairs(suggestions) do
    items[i] = {
      label = s.label,
      filterText = filter_text(s.match, typed),
      sortText = ('%05d'):format(i),
      textEdit = { newText = s.insert, range = range },
      kind = kinds[s.kind],
      insertTextFormat = s.kind == 'snippet' and 2 or 1,
      detail = s.detail ~= '' and s.detail or nil,
      data = s.kind,
    }
  end
  question.callback(nil, { isIncomplete = true, items = items })
end

-- Plain text, because names could contain what Markdown takes for markup.
local function describe(id, text)
  local question = pending[id]
  pending[id] = nil
  if question then
    question.callback(nil, text ~= '' and { contents = { kind = 'plaintext', value = text } } or nil)
  end
end

local function server()
  local closing = false
  local requests = {
    initialize = function(_, _, callback)
      callback(nil, {
        capabilities = { completionProvider = { triggerCharacters = { '.' } }, hoverProvider = true, positionEncoding = 'utf-8' },
        serverInfo = { name = 'nvsql' },
      })
    end,
    ['textDocument/completion'] = ask('nvsql_complete', { isIncomplete = true, items = {} }),
    ['textDocument/hover'] = ask('nvsql_hover', nil),
  }
  return {
    request = function(method, params, callback, done)
      last = last + 1
      local id = last
      done = done or function() end
      local handle = requests[method] or function(_, _, reply) reply(nil, vim.NIL) end
      handle(id, params, function(...)
        callback(...)
        done(id)
      end, done)
      return true, id
    end,
    notify = function(method, params)
      -- A late answer would disturb the menu of a newer question.
      if method == '$/cancelRequest' then
        local question = pending[params.id]
        pending[params.id] = nil
        if question then
          question.done(params.id)
        end
      end
      return true
    end,
    is_closing = function() return closing end,
    terminate = function() closing = true end,
  }
end

-- Waits until the other FileType handlers are done: Vim's own SQL plugin sets
-- 'omnifunc', and Neovim replaces that one but not one the user chose.
local function attach(buffer)
  vim.schedule(function()
    if vim.api.nvim_buf_is_valid(buffer) and vim.bo[buffer].buftype == '' then
      vim.lsp.start({ name = 'nvsql', cmd = server }, { bufnr = buffer })
    end
  end)
end

local group = vim.api.nvim_create_augroup('nvsql_complete', {})
vim.api.nvim_create_autocmd('LspAttach', {
  group = group,
  callback = function(event)
    local client = vim.lsp.get_client_by_id(event.data.client_id)
    if not client or client.name ~= 'nvsql' or not vim.lsp.completion then
      return
    end
    vim.lsp.completion.enable(true, client.id, event.buf, {
      -- 'autocomplete' opens the menu. This asks again while it is open, as other
      -- names may fit once there are more letters.
      autotrigger = vim.fn.exists('+autocomplete') == 1 and vim.o.autocomplete,
      -- Neovim inserts the word. By itself it would pick the text to filter by
      -- when that differs from the text to insert, and lose the quotes.
      convert = function(item)
        -- It replaces the word of a snippet by itself, once that is accepted.
        local word = item.data == 'snippet' and item.filterText or item.textEdit.newText
        return { word = word, abbr = item.label, kind = item.data, menu = item.detail or '' }
      end,
    })
  end,
})

-- Once a letter has closed the menu, because nothing in it starts that way, Neovim
-- 0.12 forgets to ask for the next ones. So we do, if nobody asked about the word.
local function ask_again()
  local row, column = unpack(vim.api.nvim_win_get_cursor(0))
  if not asked or asked.buffer ~= vim.api.nvim_get_current_buf() or asked.row ~= row - 1
    or not vim.startswith(vim.api.nvim_get_mode().mode, 'i') or vim.fn.pumvisible() == 1 then
    return
  end
  local before = vim.api.nvim_get_current_line():sub(1, column)
  if vim.startswith(before, asked.before) and before:sub(#asked.before + 1):find('^[%w_$]+$') then
    vim.lsp.completion.get()
  end
end

if vim.fn.has('nvim-0.13') == 0 and vim.fn.exists('+autocomplete') == 1 then
  vim.api.nvim_create_autocmd({ 'TextChangedI', 'TextChangedP' }, {
    group = group,
    callback = function(event)
      if vim.o.autocomplete and vim.tbl_contains(filetypes, vim.bo[event.buf].filetype) then
        vim.defer_fn(ask_again, 10) -- Neovim goes first
      end
    end,
  })
  vim.api.nvim_create_autocmd('CompleteDone', {
    group = group,
    callback = function()
      if vim.v.event.reason == 'accept' then
        asked = nil -- the word is finished, and nobody typed it
      end
    end,
  })
end

vim.api.nvim_create_autocmd('FileType', {
  group = group,
  pattern = filetypes,
  callback = function(event) attach(event.buf) end,
})
for _, buffer in ipairs(vim.api.nvim_list_bufs()) do
  if vim.tbl_contains(filetypes, vim.bo[buffer].filetype) then
    attach(buffer)
  end
end

package.loaded['nvsql'].answer, package.loaded['nvsql'].describe = answer, describe
