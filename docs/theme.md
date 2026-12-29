# Theme

Without a theme, nvsql uses the colours of your terminal, in Neovim too. If you
change your terminal's theme, nvsql changes with it.

To choose your own colours, write a theme file and name it at the top of
`~/.config/nvsql/config.toml`. A relative path starts from that folder.

```
theme = "theme.toml"
```

For example, `~/.config/nvsql/theme.toml`:

```toml
# These two replace the colours of the terminal itself while nvsql runs.
foreground = "#cdd6f4"
background = "#1e1e2e"

accent = "#89b4fa"
selection = { bg = "#45475a", bold = true }
keyword = { fg = "#cba6f7", bold = true }
string = "#a6e3a1"
number = 208
comment = "bright_black"
```

## Colours

- `"#rrggbb"` or `"#rgb"`: an exact colour.
- `0` to `255`: a number in your terminal's palette.
- A name: `black`, `red`, `green`, `yellow`, `blue`, `magenta`, `cyan`, `white`,
  or the same with `bright_` in front. These come from the palette as well.

`foreground` and `background` must be exact colours.

A colour alone changes the text colour and keeps the rest of the default look. A
table replaces the whole look. It can have `fg`, `bg`, `bold`, `italic`,
`underline`, `reverse` and `faint`.

## Roles

You only need to name the ones you want to change.

| Role | Used for | Default |
|---|---|---|
| `accent` | the focused pane, headings | cyan |
| `muted` | other borders, key hints, NULL, line numbers | faint |
| `header` | column names in the results | bold |
| `selection` | the selected row, cell or text | reverse |
| `search` | search matches | black on yellow |
| `popup` | completion menus | white on black |
| `notice` | messages that need attention | yellow |
| `error` | errors | red |
| `comment` | SQL comments | italic faint |
| `keyword` | SQL keywords | magenta |
| `string` | SQL texts | green |
| `number` | SQL numbers and constants | yellow |
| `type` | SQL types | cyan |
| `function` | SQL functions | blue |
| `operator` | operators and names | plain text |

The SQL colours, and most of the others, apply to the built-in Neovim config.
Your own config keeps its own colours unless you
[ask for these](neovim.md#colours).
