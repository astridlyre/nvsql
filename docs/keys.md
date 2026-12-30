# Keys

The line at the bottom shows what is useful now, and `ctrl+w ?` shows every key.
The most useful ones:

| Where             | Key                          | Does                                                 |
| ----------------- | ---------------------------- | ---------------------------------------------------- |
| Everywhere        | `ctrl+w` and `h` `j` `k` `l` | go to another pane                                   |
|                   | `g l`                        | list what you ran; `enter` puts it in the query pane |
|                   | `g s`                        | list the queries you saved with `:NvsqlSave`         |
|                   | `ctrl+w p`                   | go back to the pane before                           |
| Query             | `enter`                      | run the statement under the cursor, or the selection |
|                   | `g K`                        | show the plan of that statement, without running it  |
|                   | `g enter`                    | run it, and show the plan with what really happened  |
|                   | `ctrl+c`                     | cancel the running query or plan                     |
| Sidebar           | `enter`                      | connect, or open and close                           |
|                   | `p`                          | show a table's first rows; `esc` goes back           |
|                   | `i`                          | show its indexes, relations and triggers             |
|                   | `I`                          | the same, and go there                               |
|                   | `s`                          | show how something was created; `q` closes it        |
|                   | `-`                          | choose another connection; `esc` goes back           |
|                   | `X`                          | disconnect                                           |
|                   | `ctrl+l`                     | load the names again, or connect again               |
|                   | `ctrl+c`                     | stop connecting                                      |
| Sidebar, results  | `/` or `?`                   | search down or up; `n` goes on, `N` the other way    |
| History, saved    | `f`                          | show only what fits; `esc` shows all again           |
| Results           | `enter`                      | show the whole row; `h` and `l` go to the next ones  |
|                   | `g d`                        | go to the row that a foreign key refers to           |
|                   | `esc`, `q` or `ctrl+o`       | go back one step                                     |
|                   | `y c`                        | copy the value                                       |
|                   | `y j` `y v` `y m`            | copy the row as JSON, CSV or a Markdown table        |
|                   | `y J` `y V` `y M`            | the same for all rows; CSV gets the column names     |
|                   | `e j` `e v`                  | export all rows as JSON or CSV                       |
| Outside the query | `ctrl+q`                     | quit                                                 |

Neovim's own keys work in the query pane, so `:qa` quits as well. If Neovim hangs, nvsql
says so after two seconds. Then `ctrl+q` works there too, and quits without it.

## Your own keys

The keys of nvsql can be others. `nvsql --example-keys` prints them all, for you to copy
what you want to change into the config file:

```toml
[keys]
"run statement" = ["enter", "f5"]
"copy value" = "Y"
"disconnect" = "ctrl+x"
"back" = ["esc", "backspace"]
```

An action gets these keys instead of all it had. If two actions would share a key, or
one key would hide a longer one, nvsql says so and doesn't start. `ctrl+w`, `ctrl+c`,
`:` and the keys in prompts and questions always stay the same. The hints and
`ctrl+w ?` show your keys.

What works in the query pane can't have Vim's own keys, or you could no longer edit.
Free are, for example, `f5`, `alt+x`, and any key after `space`, `,` or `\`. Keys for
Neovim itself belong in [your Neovim config](neovim.md).
