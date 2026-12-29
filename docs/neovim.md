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
work: `Enter` runs a statement, and each connection's queries are saved for you.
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

Your own colour scheme works. To match the other panes instead, and follow your
terminal or your [theme](theme.md), put this after anything that sets a colour
scheme:

```lua
if vim.g.nvsql then
  require('nvsql.theme').apply()
end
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

-- Search ignores case, unless you type a capital.
o.ignorecase = true
o.smartcase = true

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
