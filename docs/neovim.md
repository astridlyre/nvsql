# Neovim

The query pane is a real Neovim. By default nvsql starts it with a small config
of its own and ignores yours, so that it works the same everywhere.

## Using your own config

Set this in `~/.config/nvsql/config.toml`:

```toml
[editor]
config = "~/.config/nvim/init.lua"
```

Your config then **replaces** the built-in one. nvsql adds only what it needs to
work: `Enter` runs a statement, each connection's queries are
saved for you, and a table's definition opens in a tab of its own, where `q`
closes it.
If you have a global mapping for `Enter`, `gK`, `gl`, `gs` or `g Enter` in normal or visual mode, nvsql's wins.
To keep yours, give nvsql other keys under `[keys]` in its config; `nvsql --example-keys` lists them.
Mappings for a single buffer win over nvsql's.

A separate, smaller config for nvsql often works best, because it starts faster
and needs no file trees or status lines. Or share one, and check for
`vim.g.nvsql`, which is set before your config runs:

```lua
if vim.g.nvsql then
  -- only inside nvsql
end
```

## What to add to it

Everything here is optional.

### Colours

Your own colour scheme works. To match the other panes and follow your
[theme](theme.md) instead, put this after anything that sets a colour
scheme:

```lua
if vim.g.nvsql then
  require('nvsql.theme').apply()
end
```

### Completion

nvsql offers tables, columns, functions and keywords through a language server
called `nvsql`, which runs inside Neovim and attaches to `sql` files. In your
own config:

- `ctrl+x ctrl+o` always opens the menu.
- `K` describes the table or column under the cursor, unless you mapped it to
  something else.
- Completion plugins that use language servers, such as blink.cmp, should pick
  it up by themselves.
- To have Neovim's own menu open while you type, as in the built-in config
  (needs Neovim 0.12):

```lua
if vim.g.nvsql then
  vim.o.autocomplete = true
  vim.o.complete = 'o'
  vim.o.completeopt = 'menuone,noinsert' -- selects the first one
  -- Without this, Enter accepts it too, instead of starting a new line.
  vim.keymap.set('i', '<CR>', function()
    return vim.fn.pumvisible() == 1 and '<C-x><C-z><CR>' or '<CR>'
  end, { expr = true })
end
```

This one is worth having anywhere you edit SQL. Without it, `ctrl+c` takes a
second to leave insert mode:

```lua
vim.g.omni_sql_no_default_maps = 1
```

Neovim highlights SQL by Oracle's rules unless you say otherwise:

```lua
vim.g.sql_type_default = 'mysql'
```

### Fewer distractions

nvsql has a status bar already. These hide Neovim's own, the `~` marks and the
welcome screen:

```lua
if vim.g.nvsql then
  vim.o.laststatus = 1
  vim.o.ruler = false   -- these two would leave too little room for messages,
  vim.o.showcmd = false -- and Neovim would keep asking you to press Enter
  vim.o.fillchars = 'eob: '
  vim.opt.shortmess:append('I')
end
```

If you use a status line plugin, such as lualine, don't load it when
`vim.g.nvsql` is set.

### Formatting

`vim.g.nvsql_adapter` is the kind of database that you are connected to, such as
`mysql`, `postgres` or `sqlite`. The built-in config uses it to format SQL on `gq`, with
[sql-formatter](https://github.com/sql-formatter-org/sql-formatter). Setting only
`formatprg` works too, but when the program fails, Neovim replaces your query with
the error message. `nvsql_format` in the config below prevents that.

### Colours for PostgreSQL

Vim has no colours for PostgreSQL's SQL, so nvsql brings some. They have to come after
Vim's own:

```lua
vim.cmd.syntax('enable')
vim.api.nvim_create_autocmd('Syntax', {
  pattern = 'sql',
  callback = function() require('nvsql.syntax').apply() end,
})
```

For other databases this changes nothing.

### Everything from the built-in config

To start from nvsql's config and add to it:

```lua
if vim.g.nvsql then
  require('nvsql.config')
end
```

## The built-in config

```lua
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

-- A file that comes from somebody else changes no options.
o.modeline = false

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

-- In normal mode they go to the next and the previous mistake in a statement. If
-- there is none, they are Vim's own keys here too.
for key, count in pairs({ ['<C-j>'] = 1, ['<C-k>'] = -1 }) do
  vim.keymap.set('n', key, function()
    if #vim.diagnostic.get(0) == 0 then return key end
    return ('<Cmd>lua vim.diagnostic.jump({ count = %d })<CR>'):format(count)
  end, { expr = true })
end

-- Vim's own SQL support: MySQL instead of Oracle, and no mappings that start
-- with ctrl+c, which would make it slow to leave insert mode.
vim.g.sql_type_default = 'mysql'
vim.g.omni_sql_no_default_maps = 1
-- Vim has no colours for PostgreSQL, so nvsql brings its own. Vim's have to be there
-- first, or they would replace them.
vim.cmd.syntax('enable')
vim.api.nvim_create_autocmd('Syntax', {
  pattern = 'sql',
  callback = function() require('nvsql.syntax').apply() end,
})

-- SQL habits: two spaces, and -- for comments.
o.expandtab = true
o.shiftwidth = 2
o.softtabstop = 2
o.autoindent = true
-- The settings of sql-formatter come from ~/.config/nvsql/sql-formatter.json, or
-- else from a .sql-formatter.json in this folder or above it. Only the language
-- is that of the connection, whatever they say.
local function formatter()
  local language = ({ mysql = 'mysql', postgres = 'postgresql', sqlite = 'sqlite' })[vim.g.nvsql_adapter]
  local command = 'sql-formatter -l ' .. (language or 'sql')
  local home = vim.env.XDG_CONFIG_HOME or ''
  local file = (home:find('^/') and home or vim.env.HOME .. '/.config') .. '/nvsql/sql-formatter.json'
  if vim.fn.filereadable(file) == 0 then
    file = vim.fs.find('.sql-formatter.json', { upward = true })[1]
  end
  if not file then
    return command
  end
  local ok, settings = pcall(function() return vim.json.decode(table.concat(vim.fn.readfile(file), '\n')) end)
  if not ok or type(settings) ~= 'table' then
    return command .. ' -c ' .. vim.fn.shellescape(file) -- it says what is wrong
  end
  settings.language = language or settings.language
  return command .. ' -c ' .. vim.fn.shellescape(vim.json.encode(settings))
end

vim.api.nvim_create_autocmd('FileType', {
  pattern = 'sql',
  callback = function()
    vim.bo.commentstring = '-- %s'
    if vim.fn.executable('sql-formatter') == 1 then
      vim.bo.formatprg = formatter()
      vim.bo.formatexpr = 'v:lua.nvsql_format()'
    end
  end,
})

-- gq formats with formatprg. By itself, Neovim would replace the text with the
-- error message when that fails.
function _G.nvsql_format()
  if vim.fn.mode():find('^[iR]') or not vim.bo.modifiable then
    return 1 -- leaves it to Neovim
  end
  local function refuse(reason)
    local message = 'Not formatted: ' .. reason
    vim.schedule(function() -- on one line, or Neovim asks for Enter
      while vim.fn.strdisplaywidth(message) > vim.v.echospace and message ~= '' do
        message = vim.fn.strcharpart(message, 0, vim.fn.strchars(message) - 1)
      end
      vim.notify(message, vim.log.levels.WARN)
    end)
    return 0
  end

  local first, last = vim.v.lnum - 1, vim.v.lnum - 1 + vim.v.count
  local lines = vim.api.nvim_buf_get_lines(0, first, last, true)
  for _, line in ipairs(lines) do -- sql-formatter would take // apart
    if line:lower():find('^%s*delimiter%s') or line:find('//%s*$') or line:find('%$%$%s*$') then
      return refuse('it has a delimiter of its own')
    end
  end
  local command = { vim.o.shell, vim.o.shellcmdflag, vim.bo.formatprg }
  local result
  local program = vim.system(command, { stdin = table.concat(lines, '\n'), text = true }, function(r) result = r end)
  -- Its own wait() can take twice as long, and then returns nothing.
  if not vim.wait(3000, function() return result ~= nil end, 20, true) then
    program:kill('sigkill')
    return refuse('it takes too long')
  end
  local text = vim.trim(result.stdout or '')
  if result.code ~= 0 or text == '' then
    return refuse((result.stderr or ''):match('Error: ([^\n]+)') or 'the formatter failed')
  end
  vim.api.nvim_buf_set_lines(0, first, last, true, vim.split(text, '\n'))
  return 0
end
```
