# whisker.oreha.dev

The website of the [Whisker programming language](https://whisker.oreha.dev/): a plain-spoken language on the [Meow](https://meow.oreha.dev/) compiler. Whisker itself lives in [135yshr/meow](https://github.com/135yshr/meow).

The site is built with [Hugo](https://gohugo.io/), its layouts adapted from meow's website. Two parts come from the meow repository at build time:

- `content/doc/{spec,reference,stdlib}.md`, from `docs/whisker`, by `scripts/sync-docs.sh`;
- `static/playground/whisker.wasm`, the playground's interpreter, built from `cmd/playground` by `scripts/build-wasm.sh`.

Neither is committed. The deploy workflow regenerates them on every push, once a day and on demand, from the meow release named in `meow-version`.

## Run it locally

You need Hugo extended 0.155 or later, Go 1.27 or later, and Node.js.

```sh
git clone --depth 1 --branch "$(cat meow-version)" https://github.com/135yshr/meow .meow
scripts/sync-docs.sh .meow
scripts/build-wasm.sh .meow
hugo server
```

## Examples

The programs on the home page and in the Playground's menu are the files in `examples/`. Each `.wsk` has a `.out` file holding what it prints, and `node scripts/check-examples.js` runs them all in the playground's WebAssembly and compares. To change an example, change both files.

The Playground menu is `data/playground.yaml`; the home page FAQ is `data/faq.yaml`.

## Deploy

`.github/workflows/deploy.yml` builds the site and publishes it with GitHub Pages to `whisker.oreha.dev`. Run it from the Actions tab with a `meow_ref` to build from another branch, tag or commit of meow.

## Moving to a new meow release

The site is built from the meow release named in `meow-version`, so a change to the language on meow's `main` does not break the site. To take up a new release:

1. In one pull request, set `meow-version` to the new tag, such as `v0.44.0`, and change the examples, their `.out` files and the guides to match.
2. To check the pull request against a meow branch or commit that is not released yet, add this line to the pull request's description:

   ```text
   meow-ref: claude/some-branch
   ```

   Only the check uses it, and it warns while the line is there. Once meow is released, set `meow-version` to the release and remove the line before merging.
