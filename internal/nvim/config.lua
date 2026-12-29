-- nvsql's own Neovim config. It is used unless editor.config is set.
local o = vim.o

-- Fit in with the panes around it.
o.laststatus = 1 -- a status line only when there are several windows
o.ruler = false -- without one, these two take room from messages, and even
o.showcmd = false -- short ones would then stop at "Press ENTER"
o.fillchars = 'eob: ' -- no ~ below the text
vim.opt.shortmess:append('I') -- no welcome screen
require('nvsql.theme').apply()

-- Long queries stay readable.
o.linebreak = true
o.breakindent = true
o.scrolloff = 2

-- Undo reaches back to earlier sessions.
o.undofile = true

-- Search ignores case, unless you type a capital.
o.ignorecase = true
o.smartcase = true

-- Names from the database pop up as you type, with the first one selected.
-- ctrl+y accepts it, ctrl+n and ctrl+p choose another.
if vim.fn.exists('+autocomplete') == 1 then
  o.autocomplete = true
end
o.complete = 'o'
o.completeopt = 'menuone,noinsert'
o.pumheight = 10

-- Brackets and quotes come in pairs. Typing the closing one goes over it,
-- backspace removes both, and Enter between brackets opens a line.
local closing = { ['('] = ')', ['['] = ']', ['{'] = '}', ["'"] = "'", ['"'] = '"', ['`'] = '`' }

-- Returns what is left and right of the cursor, and the quote of the string
-- that it is in.
local function around()
  local line, column = vim.api.nvim_get_current_line(), vim.fn.col('.')
  local quote, escaped = nil, false
  for char in line:sub(1, column - 1):gmatch('.') do
    if escaped then
      escaped = false
    elseif quote then
      escaped = char == '\\'
      if char == quote then quote = nil end
    elseif closing[char] == char then
      quote = char
    end
  end
  return line:sub(column - 1, column - 1), line:sub(column, column), quote
end

local function replacing() return vim.fn.mode():sub(1, 1) == 'R' end
local function is_word(char) return char:find('[%w_\128-\255]') ~= nil end

for open, close in pairs(closing) do
  local both = open .. close .. '<C-g>U<Left>' -- ctrl+g U keeps undo and . in one piece
  vim.keymap.set('i', open, function()
    if replacing() then return open end
    local left, right, quote = around()
    if quote == open and right == open then return '<C-g>U<Right>' end
    local plain = quote or is_word(right) or open == close and (is_word(left) or right == open)
    return plain and open or both
  end, { expr = true })
  if open ~= close then
    vim.keymap.set('i', close, function()
      local _, right, quote = around()
      return right == close and not quote and '<C-g>U<Right>' or close
    end, { expr = true })
  end
end

vim.keymap.set('i', '<BS>', function()
  local left, right = around()
  return right ~= '' and closing[left] == right and not replacing() and '<BS><Del>' or '<BS>'
end, { expr = true })

-- Enter just starts a new line: ctrl+x ctrl+z closes the menu and keeps the text.
vim.keymap.set('i', '<CR>', function()
  local left, right = around()
  local between = right ~= '' and left ~= right and closing[left] == right
  return (vim.fn.pumvisible() == 1 and '<C-x><C-z>' or '') .. '<CR>' .. (between and '<C-o>O' or '')
end, { expr = true })

-- ctrl+j and ctrl+k go to the next and the previous field of a snippet, as Tab
-- and shift+Tab do. Without a snippet they are Vim's own keys.
for key, direction in pairs({ ['<C-j>'] = 1, ['<C-k>'] = -1 }) do
  vim.keymap.set({ 'i', 's' }, key, function()
    if not vim.snippet.active() then return key end
    if not vim.snippet.active({ direction = direction }) then return '' end
    return ('<Cmd>lua vim.snippet.jump(%d)<CR>'):format(direction)
  end, { expr = true })
end

-- Vim's own SQL support: MySQL instead of Oracle, and no mappings that start
-- with ctrl+c, which would make it slow to leave insert mode.
vim.g.sql_type_default = 'mysql'
vim.g.omni_sql_no_default_maps = 1

-- SQL habits: two spaces, and -- for comments.
o.expandtab = true
o.shiftwidth = 2
o.softtabstop = 2
o.autoindent = true
vim.api.nvim_create_autocmd('FileType', {
  pattern = 'sql',
  callback = function() vim.bo.commentstring = '-- %s' end,
})
