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
