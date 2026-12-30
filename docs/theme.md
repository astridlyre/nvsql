# Theme

nvsql comes with a light and a dark theme, and picks the one that suits your
terminal's background. If the terminal doesn't say what that is, you get the
dark one. To choose yourself, put one of these at the top of
`~/.config/nvsql/config.toml`:

| Setting | Colours |
|---|---|
| `theme = "auto"` | light or dark, like your terminal (the default) |
| `theme = "light"` | dark text on a warm light background |
| `theme = "dark"` | the same in dark |
| `theme = "terminal"` | your terminal's own palette |
| `theme = "theme.toml"` | your own file; a relative path starts from that folder |

In the built-in themes, colour always means something. Orange is the connection
your statements run on, and nothing else. Blue is what is selected. What has a touch
of green is only there for the moment: `q` closes it and leads back.

![nvsql in dark colours](images/main-dark.png)

![The same in light colours](images/main-light.png)

## Your own theme

The quickest start is `nvsql --example-theme > ~/.config/nvsql/theme.toml`, which
is the dark theme, or a copy of [light.toml](../internal/theme/light.toml). Whatever a file leaves out follows
your terminal's palette. For example, `~/.config/nvsql/theme.toml`:

```toml
# These two replace the colours of the terminal itself while nvsql runs.
foreground = "#cdd6f4"
background = "#1e1e2e"

accent = { fg = "#1e1e2e", bg = "#fab387", bold = true }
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

`panel`, `query` and `overlay` lie under a whole pane. The other roles go on top, so
one without a `bg` gets the background of its pane. Whatever you leave out has
the `background` of the theme.

You only need to name the ones you want to change. The defaults here are those of
`theme = "terminal"`.

| Role | Used for | Default |
|---|---|---|
| `accent` | the connection you are on, and nothing else | bold black on yellow |
| `selection` | the selected row, cell or text | reverse |
| `panel` | the sidebar and the results | plain text |
| `query` | the query pane | plain text |
| `overlay` | what `q` closes, such as what `i` shows about a table | plain text |
| `surface` | the bottom line, and the row the cursor is in | plain text |
| `line` | the lines between panes with the same background, and in Neovim | faint |
| `header` | headings, column names | bold |
| `muted` | quiet text: key hints, NULL, line numbers | faint |
| `search` | search matches | black on cyan |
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
