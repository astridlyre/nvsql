-- Plays keys into the real nvsql, in a terminal inside Neovim, and prints the screens.
--
--     nvim --clean -l tools/drive.lua config.toml steps.lua
--
-- The steps are a Lua file that returns a list. Keys are sent as a terminal does: '\r' is
-- enter, '\27' is escape and '\23' is ctrl+w. A step with "show" prints the screen after
-- it, under that name; "wait" is how long it takes, 800 ms if left out.
--
--     return {
--       { keys = '\r' },
--       { keys = 'secret\r', show = 'connected', wait = 1500 },
--     }
--
-- It runs build/nvsql, or what NVSQL names, with folders of its own, so your queries and
-- history stay out of it. Use it only with a database for tests.
local config, steps = arg[1], arg[2]
if not steps then
  print('usage: nvim --clean -l tools/drive.lua config.toml steps.lua')
  os.exit(2)
end

local home = vim.fn.tempname()
vim.fn.mkdir(home .. '/config/nvsql', 'p')
assert(vim.uv.fs_copyfile(config, home .. '/config/nvsql/config.toml'))
local program = vim.fn.fnamemodify(os.getenv('NVSQL') or 'build/nvsql', ':p')

vim.o.columns, vim.o.lines = tonumber(os.getenv('COLUMNS')) or 110, tonumber(os.getenv('LINES')) or 30
vim.cmd('enew')
local job = vim.fn.jobstart({ program }, {
  term = true,
  width = vim.o.columns,
  height = vim.o.lines - 2,
  env = {
    XDG_CONFIG_HOME = home .. '/config',
    XDG_DATA_HOME = home .. '/data',
    XDG_STATE_HOME = home .. '/state',
  },
})
assert(job > 0, 'cannot run ' .. program)

local function show(name)
  print('== ' .. name)
  for _, line in ipairs(vim.api.nvim_buf_get_lines(0, 0, -1, false)) do
    if line:find('%S') then print((line:gsub('%s+$', ''))) end
  end
end

vim.wait(1000)
for _, step in ipairs(dofile(steps)) do
  vim.fn.chansend(job, step.keys)
  vim.wait(step.wait or 800)
  if step.show then show(step.show) end
end
vim.fn.jobstop(job)
vim.fn.jobwait({ job }, 3000)
vim.fn.delete(home, 'rf')
