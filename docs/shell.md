# Shell completion and manual page

The [package for Arch Linux](../README.md#install) has both in place already.

## Completion in your shell

`nvsql completion` prints a script that completes commands, options and the names of
your connections. You only need to do this once: the script asks nvsql what fits.

- **bash**, with the `bash-completion` package:

  ```sh
  mkdir -p ~/.local/share/bash-completion/completions
  nvsql completion bash > ~/.local/share/bash-completion/completions/nvsql
  ```

  Without that package, add `source <(nvsql completion bash)` to `~/.bashrc`.
- **zsh**: add this to `~/.zshrc`, after the line with `compinit`:

  ```sh
  source <(nvsql completion zsh)
  ```

- **fish**:

  ```sh
  mkdir -p ~/.config/fish/completions
  nvsql completion fish > ~/.config/fish/completions/nvsql.fish
  ```

## Manual page

`nvsql --man | man -l -` shows it. To read it with `man nvsql`:

```sh
mkdir -p ~/.local/share/man/man1
nvsql --man > ~/.local/share/man/man1/nvsql.1
```

This works if `~/.local/bin` is in your `PATH`. If you set `MANPATH` yourself, `man`
looks only there. Start it with a colon, as in `MANPATH=":$HOME/other/man"`, and it
looks in the usual folders too.

Write the page again after an update: unlike the completion script, it doesn't change
by itself.
