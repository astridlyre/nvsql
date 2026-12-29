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
If you have a global mapping for `Enter` in normal or visual mode, nvsql's wins.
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
-- Enter just starts a new line: ctrl+x ctrl+z closes the menu and keeps the text.
vim.keymap.set('i', '<CR>', function()
  return vim.fn.pumvisible() == 1 and '<C-x><C-z><CR>' or '<CR>'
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
```
