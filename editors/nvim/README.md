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

To follow the repository instead of a copy, add these two lines at the end of `init.lua`:

```lua
vim.opt.runtimepath:append("/path/to/whisker/editors/nvim")
vim.filetype.add({ extension = { wsk = "whisker" } })
```

The second line is there for plugin managers. lazy.nvim turns filetype detection on inside `require("lazy").setup(...)`, and Neovim reads the `ftdetect` directories only once, at that moment: a directory added afterwards has its `ftdetect/whisker.vim` skipped, and `:set filetype?` answers `filetype=`. Adding it before `setup` does not help either, because lazy.nvim resets the runtime path. `vim.filetype.add` names the filetype without `ftdetect`, and the syntax and ftplugin files are then found on the runtime path.

With lazy.nvim, the directory can instead be a local plugin, which needs neither line:

```lua
{ dir = "/path/to/whisker/editors/nvim", name = "whisker" }
```

## What to expect

- `let`, `return`, `for`, `break` and `continue` are shown as errors: they are reserved, and the compiler refuses them.
- The highlighting goes by the word, not by what it is bound to. After `print := 1`, `print` still has the color of a built-in function.
- The keywords and built-in names are written out in `syntax/whisker.vim`, from `pkg/dialect/whisker.go`. When the language gains a word, add it there too.
