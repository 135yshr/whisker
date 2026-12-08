# リリースの仕組み

`whisker` コマンドのリリースは、`main` へのマージで自動的に出る。サイト（whisker.oreha.dev）のデプロイとは別の流れで、このファイルはサイトには載らない。

## 流れ

1. `main` に push されると **Auto Release**（`.github/workflows/auto-release.yml`）が動く。
2. semantic-release が前のタグからのコミットを gitmoji で読み、次の番号を決める（`.releaserc.json`）。
   - `:boom:` 💥 → major
   - `:sparkles:` ✨ / `:rocket:` 🚀 → minor
   - `:bug:` 🐛、`:memo:` 📝、`:recycle:` ♻️ などほとんどの gitmoji → patch
   - 該当するコミットがなければリリースしない
3. 番号が決まれば、`CHANGELOG.md` を更新した `:bookmark: release: vX.Y.Z` のコミットとタグを `main` に push する。
4. **GoReleaser**（`.github/workflows/goreleaser.yml`）がそのタグから:
   - `whisker` を linux / darwin（amd64・arm64）と windows（amd64）向けにビルドし、
     `whisker_X.Y.Z_<os>_<arch>.tar.gz`（windows は `.zip`）と `whisker_X.Y.Z_checksums.txt` を GitHub Release に載せる
   - Homebrew の cask `whisker` を 135yshr/homebrew-tap の `Casks/whisker.rb` に書く
   - macOS のバイナリを署名・公証する（設定されていれば。下の「macOS の署名と公証」）

サイトだけの変更（`content/`、`layouts/`、`static/`、`data/`、`archetypes/`、`hugo.toml`、`CNAME`）だけの push ではリリースは動かない。ただしそのコミットも次にリリースが動いたとき（`docs/` や README だけの 📝 の push でも動く）に数えられ、前のタグからの全コミットのうちいちばん大きい gitmoji が番号を決める。サイトだけの 💥 のあとに 🐛 をマージすると major になる。

## 最初のリリースの前に

番号は meow から分かれる前の続きにする。v0.62.2（meow のリリースに同梱された最後の Whisker）をこのリポジトリの基準のタグとして、リリースの仕組みを入れる PR をマージする**前に**打っておく。

```bash
git fetch origin main
git tag v0.62.2 7d8b5b69c42bf88ae5970a3661dea966d901850c
git push origin v0.62.2
```

このタグがないと、semantic-release は最初のリリースを v1.0.0 にし、その番号がタグ・GitHub Release・CHANGELOG・cask に残る。タグがあれば、次の ✨ で v0.63.0 が出る。

## 必要な GitHub Secrets

リポジトリの **Settings > Secrets and variables > Actions** に登録する。

| Secret 名 | 用途 | なければ |
|-----------|------|----------|
| `TAP_GITHUB_TOKEN` | 135yshr/homebrew-tap に cask を書く。そのリポジトリの Contents に書き込める fine-grained token | リリースが cask の段で失敗する |
| `MACOS_SIGN_P12` | Developer ID Application 証明書（.p12 の Base64） | 署名・公証をせずに出す |
| `MACOS_SIGN_PASSWORD` | .p12 のパスワード | 同上 |
| `MACOS_NOTARY_KEY` | App Store Connect API キー（.p8 の Base64） | 同上 |
| `MACOS_NOTARY_KEY_ID` | その Key ID | 同上 |
| `MACOS_NOTARY_ISSUER_ID` | その Issuer ID | 同上 |

`GITHUB_TOKEN` は Actions が用意する。semantic-release はこれで `main` にリリースのコミットとタグを push するので、`main` のブランチ保護が GitHub Actions からの push を拒むと失敗する。

meow と同じ証明書・API キー・tap 用トークンを使ってよい（meow の 135yshr/meow にも同じ名前で登録されている）。

semantic-release がタグを push したあとに失敗しても（たとえば自分用の記録 `refs/notes/semantic-release-vX.Y.Z` の push を拒まれても）、タグが GitHub にあれば GoReleaser は動く。ワークフローには warning が出る。タグまで届かずに失敗したときだけ、Auto Release は失敗になる。

## 手でリリースする

Actions の **Release a Tag**（`.github/workflows/release-tag.yml`）を実行すると、すでにあるタグの GitHub Release と cask を出せる。自動リリースが途中で失敗したタグを出し直すのに使う。`notarize` のチェックを外すと、最初から公証なしで出す。設定（`.goreleaser.yaml`）はワークフローを実行したブランチのものを使う。

cask は実行したタグの版で上書きされる。最新より古いタグを出し直すと `brew install whisker` が古い版を入れるようになるので、古いタグを出し直したあとは最新のタグをもう一度出して cask を戻す。

## macOS の署名と公証

Homebrew で入れた `whisker` が Gatekeeper に止められないよう、Apple Developer ID で署名し公証する。

### 公証に失敗してもリリースは出る

公証は Apple Developer アカウントの状態に左右される（契約が切れると、すべての申請が `403 FORBIDDEN.REQUIRED_AGREEMENTS_MISSING_OR_EXPIRED` で拒否される）。そのため `goreleaser.yml` は、まず何も公開しないリリース（`--skip=publish`）で署名・公証だけを試す。GoReleaser は署名・公証をビルドの一部として行い、`--skip=publish` が省くのは GitHub Release と cask だけなので、ここで公証できるかが分かる。

- 公証できたら、署名・公証つきで本番のリリースをする。この本番が失敗したとき（GitHub Release や tap へのアップロードの失敗、公証の一時的な失敗）は、ワークフローを失敗にする。公証なしのリリースには切り替えない。公証済みのアーカイブが未署名のものに置き換わらないようにするため。**Release a Tag** で出し直す
- 公証できなかったら、`SKIP_NOTARIZE=1` で公証なしのリリースをする

公証は試しのリリースと本番とで 2 回行われるので、そのぶん時間がかかる。公証なしでリリースしたとき:

- GitHub Release・アーカイブ・cask は出る
- macOS のバイナリは未署名。cask はインストール時に `com.apple.quarantine` 属性を外すので、`brew install` したものはそのまま動く。アーカイブを直接ダウンロードした場合は `xattr -d com.apple.quarantine ./whisker` が必要
- ワークフローに `macOS binaries not notarized` の warning が出る

公証を戻すには、[Apple Developer の Agreements](https://developer.apple.com/account) で期限切れ・未署名の契約に同意する。次のリリースから自動で公証つきに戻る。

### 証明書と API キーを作る

meow と同じものを使うなら、この節は要らない。

1. **Developer ID Application 証明書**
   1. Keychain Access.app の「証明書アシスタント > 認証局に証明書を要求...」で CSR をディスクに保存する
   2. [Apple Developer - Certificates](https://developer.apple.com/account/resources/certificates/list) で **Developer ID Application** を選び、CSR をアップロードして `.cer` をダウンロードし、ダブルクリックで Keychain に入れる
   3. Keychain Access.app で「Developer ID Application: 名前 (TEAM_ID)」を **個人情報交換 (.p12)** として書き出す。設定したパスワードが `MACOS_SIGN_PASSWORD`
   4. `base64 -i /path/to/certificate.p12 | pbcopy` の結果が `MACOS_SIGN_P12`
2. **App Store Connect API キー**
   1. [App Store Connect - Keys](https://appstoreconnect.apple.com/access/integrations/api) の「Team Keys」で、アクセス **Developer** のキーを作る
   2. 一覧の Key ID が `MACOS_NOTARY_KEY_ID`、ページ上部の Issuer ID が `MACOS_NOTARY_ISSUER_ID`
   3. `.p8` は 1 回しかダウンロードできない。`base64 -i /path/to/AuthKey_XXXXXXXXXX.p8 | pbcopy` の結果が `MACOS_NOTARY_KEY`

### 確かめる

```bash
brew update && brew upgrade whisker
whisker version
codesign -dv --verbose=4 "$(which whisker)"
```

`Developer ID Application: ...` が表示されれば署名されている。

### うまくいかないとき

- notarize がスキップされる: Secrets の名前のタイポ（`MACOS_SIGN_P12` など）を確かめる
- "certificate is not valid": Installer ではなく Developer ID **Application** 証明書か、失効していないかを確かめる
- "authentication failed": API キーの権限が Developer 以上か、Key ID / Issuer ID が正しいか、Base64 に改行が入っていないかを確かめる
