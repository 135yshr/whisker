# Whisker in Neovim

Syntax highlighting for `.wsk` files. No plugin is needed: Neovim reads the three files from its configuration directory. They are plain Vim script, so Vim reads them too (from `~/.vim`).

| File | What it does |
|---|---|
| `ftdetect/whisker.vim` | makes a `.wsk` file the `whisker` filetype |
| `syntax/whisker.vim` | the colors: keywords, types, built-in functions, literals, comments |
| `ftplugin/whisker.vim` | `//` as the comment string, and two-space indentation, as `whisker fmt` writes it |

## Install by copying

From the root of this repository:

```bash
mkdir -p ~/.config/nvim
```

```bash
cp -R editors/nvim/ftdetect editors/nvim/syntax editors/nvim/ftplugin ~/.config/nvim/
```

Without a clone, fetch the three files:

```bash
for f in ftdetect syntax ftplugin; do curl -fsSL --create-dirs -o ~/.config/nvim/$f/whisker.vim https://raw.githubusercontent.com/135yshr/whisker/main/editors/nvim/$f/whisker.vim; done
```

Open a `.wsk` file, and `:set filetype?` answers `filetype=whisker`.

## Install from a clone

To follow the repository instead of a copy, add the directory to the runtime path in `init.lua`:

```lua
vim.opt.runtimepath:append("/path/to/whisker/editors/nvim")
```

## What to expect

- `let`, `return`, `for`, `break` and `continue` are shown as errors: they are reserved, and the compiler refuses them.
- The highlighting goes by the word, not by what it is bound to. After `print := 1`, `print` still has the color of a built-in function.
- The keywords and built-in names are written out in `syntax/whisker.vim`, from `pkg/dialect/whisker.go`. When the language gains a word, add it there too.
