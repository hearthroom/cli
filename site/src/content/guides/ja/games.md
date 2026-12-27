---
title: ゲームカード
---

# ゲームカード

チャットページが従来でもサンドボックスでも、どのカードもゲームとして投稿できます。「ゲーム」の一覧に掲載するかどうかは審査員が判断します。サンドボックスのカードでは、ルールをコードで持たせることもできます。状態はゲームコアが保持し、すべての操作はコマンドを通して処理されます。モデルの呼び出しにできるのはコマンドの提案だけなので、同じターンは何度リプレイしても同じ展開になります。このページのコマンドでその仕組みを用意できます。独自のエンジンを使ってもかまいません。

## ゲームの作成

```sh
hearthroom game init my-game --engine phaser
```

`game init` は、小さな遊べるゲームが入った新しいフォルダを作成します。プレーンな Web ページなら `--engine dom`、2D なら `phaser`、3D なら `three`、シングルスレッドの Godot 4 GDScript Web 出力なら `godot` を選びます。フォルダの中身は次のとおりです。

- `card.json`：`game` 宣言とアセットのホスティング設定
- `rules.json`：サンドボックスのページモードと、ゲームを読み込む起動ルール
- `assets/game/definition.mjs`：ゲーム定義。初期状態、コマンドとそのルールを記述します
- `assets/components/`：バージョンを固定したゲームコアとエンジンアダプター。バージョンは `hearthroom.lock.json` に記録されます
- `assets/manifest.json`：アセットの一覧。各ファイルのサイズと SHA-256 を含みます
- `contexts/`：ゲームからモデルを呼び出すための context とカードツール
- `AGENTS.md`：このカードを扱う AI エージェント向けのメモ

ゲーム定義を編集し、`assets/` 以下のファイルを追加または変更したときは、そのたびに `hearthroom media manifest my-game` を実行します。

## ゲーム宣言

```json
"game": {
  "engine": "phaser",
  "tags": [19, 21],
  "promoImages": ["promo/1.webp", "promo/2.webp"]
}
```

- `engine` には `dom`、`phaser`、`three`、`godot`、`none` のいずれかを書きます。プレイヤーには表示されません。
- `tags` はゲームジャンル、`promoImages` はプロモ画像です。どちらも後述します。

既存のカードをゲームとして投稿するには、その `card.json` に `game` 宣言を加えて push します。エンジンを使っていない場合は `"engine": "none"` と書きます。チャットページが従来のカードはそのままのモードで投稿でき、コンポーネント、カードツール、context、カード変数は必要ありません。このようなカードでは、`game check` と `card push` が検査するのはゲーム宣言、ジャンル、プロモ画像だけです。

## 2 種類のタグ

ゲームカードには両方が必要です。

- **題材**：`card.json` の `tags` に書きます。すべての公開カードで使うものと同じです。1 つ以上はプラットフォームの一覧から選ぶ必要があります。`hearthroom tags --preset --lang <language>` を実行し、表示名を書いてください。
- **ゲームジャンル**：`game.tags` に、Steam のタグ ID を重要な順に 1〜20 個書きます。一覧は Steam 自身のタグカタログで、各言語の名称も Steam のものです。ID は `https://store.steampowered.com/tagdata/populartags/english` の `tagid` の値です。一覧にない ID は `game check` で拒否されます。

カードを遊んだプレイヤーもジャンルに投票できるため、カードページに表示されるジャンルは時間とともに変わることがあります。成人向けに指定されたジャンルは、成人向けコンテンツをオンにしていない訪問者には表示されません。

## コンポーネント

コンポーネントは再利用できる部品です。5 つのコアコンポーネントの安定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`）は `official/*` にあり、UI・入力・AI 補助・テンプレート・演出などの機能コンポーネント（および同じ SemVer ライン上のコア開発版）は `community/*` にあります。詳しくは[コンポーネントのソース](/ja/guides/sources/)を参照してください。

```sh
hearthroom component search --source official
hearthroom component search --source community
hearthroom component add official/engine-three --dir my-game
hearthroom component add community/virtual-input --dir my-game
hearthroom component ls my-game
hearthroom component lock my-game
```

`component add <id>[@version]` は、固定したコミットのコンポーネントをダウンロードし、すべてのファイルを SHA-256 で照合したうえで `assets/components/` にコピーし、検証済みマニフェストを `.hearthroom/component-manifests/` にキャッシュし、`hearthroom.lock.json` に記録して `assets/manifest.json` を自動更新します（`--no-manifest` で省略可）。バージョンを省略すると、ほかのコンポーネントにも合う最新版が入ります。公式ソースまたはコミュニティソースのコンポーネントへの依存も一緒にインストールされます。`official/<name>` と `community/<name>` は同じコンポーネントで、`official/*` が安定版、`community/*` が最新版です。カードに入るのはどちらか一方だけで、ほかのコンポーネントがどちらを必要としていても、カードにあるほうが使われます。古すぎる場合は、同じソースの中で、すべてのコンポーネントに合うバージョンへ上がります。切り替えるときは、もう一方を追加すると置き換わります。新しいバージョンでプレイヤーのセーブ形式が変わる場合、コマンドはいったん停止し、`--accept-save-format` を付けると続行します。追加したファイルはカードの一部になり、カードのホスティングに従って配信されます。

バージョンが変わるのは `hearthroom component update` を実行したときだけで、キャッシュと `assets/manifest.json` も同時に更新されます。`component verify` はオンラインにアクセスせずにインストール済みのファイルをロックと照合し、`component remove <id>` はコンポーネントを取り除いて `assets/manifest.json` を更新し、`component restore` はロックの固定コミット（オフライン時は `--source-dir`）から不足しているコンポーネントやマニフェストキャッシュを復元します。各コンポーネントにはインターフェースの詳細を記したエージェントガイドがあり、そのファイルは `component.json` で指定されています。

コンポーネントはカードを組み立てる時点で追加されます。そのコードはカード自身のスクリプトの一部として実行され、プレイ中にコンポーネントのソースから何かを読み込むことはありません。

## アセットのホスティング

ゲームのファイルをどこから配信するかは `card.json` で選びます。1 枚のカードで使うホスティングは 1 種類です。すべてのアドレスをアセットマニフェストから取得していれば（ゲームコアでは `game.assets.url(key)`）、ホスティングを切り替えてもゲームのコードを変える必要はありません。

### 素材（ライブラリ）

```json
"hosting": { "assets": "library" }
```

`card push` は `assets/` を素材にアップロードし、そのアドレスを使います。ファイルは素材の保存容量に含まれます。

- 素材のファイルは `import()` で読み込むことも、`fetch` で取得することも、WebGL テクスチャとして使うこともできます。画像は `crossOrigin = "anonymous"` を指定して読み込んでください。指定しないとテクスチャとして使えません。
- 素材のアドレスから Web Worker を直接起動することはできません。`blob:` URL からワーカーを起動し、その中で `importScripts`、`import()` または `fetch` を使って素材のファイルを読み込みます。

### GitHub

```json
"hosting": { "assets": "github", "github": { "repo": "owner/repo", "ref": "main", "root": "assets" } }
```

ファイルは公開 GitHub リポジトリに置いたままにします。`card push` の際、CLI は `ref` をコミットに固定し、アセットマニフェストの各ファイルがそのコミットに同じサイズと SHA-256 で存在することを確認します。各ファイルにはプラットフォームが署名します。アップロードは行われず、プラットフォームはコピーを持ちません。この方式で始めるには `game init --hosting github --repo owner/repo` を使います。

- ファイルはカード自身のアドレスの `/gh/` 以下から配信されます。`<img>`、`<audio>`、エンジンの画像ローダーで読み込む画像と音声は、プレイヤーの地域で利用できる場合、GitHub から直接取得されることがあります。スクリプト、`fetch` と XHR のリクエスト、JSON、WASM、スタイル、フォントは、常にカード自身のアドレスを経由して取得されます。
- JavaScript のエントリーは、それぞれ 1 ファイルにバンドルしてください。相対パスの `import` 文も、アトラスやスタイルシートの `url()` など他のファイル内の相対パスも解決されません。各ファイルはマニフェストのキーで読み込みます。
- `raw.githubusercontent.com` やその他のホストへの `fetch` は、サンドボックスによってブロックされます。マニフェストのアドレスを使ってください。
- 対象は公開リポジトリの、Git で管理されているファイルのみで、1 ファイル 100 MiB までです。Git LFS、リリースの添付ファイル、非公開リポジトリには対応していません。使えるファイル形式は素材と同じです。
- 公開リポジトリは誰でもダウンロードできます。世界設定、表示ルール、プロンプトはリポジトリに置かないでください。GitHub は性的なコンテンツを認めておらず、トラフィックが極端に多いリポジトリを制限または削除することがあります。リポジトリがなくなれば、ゲームのファイルもなくなります。

プロモ画像は、どちらのホスティングでも素材にアップロードされます。

## プロモ画像

`game.promoImages` には、カードフォルダ内の画像を表示順に 1〜8 枚指定します。形式は PNG、JPEG、WebP で、1 枚 2 MiB まで、16:9 で長辺 1280 px 以上を推奨します。`card push` がこれらを素材にアップロードします。プロモ画像はカードと一緒に審査され、ゲームのマークが確認されるとカードページに表示されます。それまでは作者にしか見えません。サイトのカードエディタでは並べ替えはできますが、追加と削除はできません。

`promoImages` を省略すると、保存済みのプロモ画像がそのまま使われます。ゲームとしての投稿を取り下げるには、`"game": null` にして push します。再投稿するときに `promoImages` を省略すると保存済みの画像が同じ順番で使われ、新しいリストを書くとその画像に置き換わります。

## 検査とリプレイ

```sh
hearthroom game check my-game
hearthroom game test my-game --log commands.json --replies tool-calls.json
hearthroom game preview my-game
```

`game check` は、問題ごとにファイルとコードを添えて報告します。検査の対象は、ゲーム宣言とジャンル、コンポーネントが必要とする機能、ロックとファイルのハッシュ、アセットマニフェスト、プロモ画像、サンドボックスから到達できないホスト、GitHub ホスティングでの相対 import、`sdk.save.set` にリテラルで渡した値のうちキーごとの上限 64 KiB を超えるもの、そしてワールドモードのカードでメインチャットに置いたカードツールのステップ（ワールドモードのカードでは context のステップを使います）です。リポジトリのクローン直後などで `.hearthroom/component-manifests/` がない場合、`game check` は `hearthroom.lock.json` の固定コミットから自動で補完します（`--offline` で通信を無効化、ローカルソースからは `--source-dir` を指定）。`card push` 自体が止めるのは、ゲーム宣言とジャンル、ロック、アセットマニフェスト、プロモ画像の問題です（`--refresh-manifest` を付けると push 前に `assets/manifest.json` を自動更新します）。それ以外は `game check` だけが検査するので、push の前に実行してください。

`game test` には Node.js が必要です。ブラウザを使わずに、コマンドログと記録済みのモデルのツール呼び出しをゲーム定義に対してリプレイし、最終状態のハッシュを出力します。ログと応答が同じなら、Node、Phaser、Three.js のどれでも同じハッシュになります。ログはコマンドの配列か、文字列の `seed` と `commands` 配列を持つオブジェクトです。各コマンドには `name`、`args` と、省略可能な `source` があります。記録済みのツール呼び出しには `name`、`args`、`valid: true` があります。

`game preview` は内蔵の合成 SDK でフルページゲームをローカルオフライン実行し（AI 呼び出しはローカルモック応答でクレジット消費なし）、`preview/game-shots/` にスマートフォン（`390x844`・タッチ擬似）とデスクトップ（`1440x900`）のスクリーンショットおよび `report.json` を出力し、コンソールエラー・未処理例外・アセット取得エラーを一覧表示します。`--serve` を付けると対話できるローカル URL を開いたまま保ち、`--players N`（`2..32`、`--open` 併用可）を付けると内蔵のローカルマルチプレイルームシミュレーターで複数人動作を確認できます（`--check` とは併用不可）。

### 最初に違いが出た手順を探す

`assets/game/definition.mjs` でゲーム定義を `export default` します。ルールの変更前に 1 行目、変更後に 2 行目を実行します。同じテスト用の架空の入力を使い、出力先には未使用のファイル名を指定してください。

```sh
hearthroom game test my-game --log commands.json --trace before.json
hearthroom game test my-game --log commands.json --trace after.json
hearthroom game compare before.json after.json
```

コマンド名、イベント名、変更された項目のパスが手順ごとに記録されます。毎回 `score` が数値なら、両方のテストに `--trace-value /score` を付けると点数も比較できます。名前、キー、データは公開できるものだけを使ってください。`game compare` はローカルファイルだけを読み、カードの実行や AI の呼び出しは行いません。AI アシスタントには `--json` の出力を渡せます。

## 公開

```sh
hearthroom card push my-game --create
hearthroom card rate my-game
hearthroom card submit my-game
```

オプションなしで push すると、すぐに遊べる非公開の試用カードに置かれます。`--create` を付けると、それが自分のカードとして残ります。審査に出すにはこれが必要です。`--to <roleId>` で既存の自分のカードを上書き更新できます。公開中のカードを更新する際は、公開版が参照するファイルを上書きしないよう `card.json` で新しい `media.folder` を指定し、不要な旧 contexts を消すには `"contexts": []` を書き、プロモ画像を差し替えるには `game.promoImages` に 1 枚以上指定してください。`card submit` は最後に push したバージョンを送ります。

ゲームのマークはカードと並行して審査されます。審査員は実際に遊んで、ゲームかどうかを判断します。ゲームのマークが確認されなかったカードも、通常のルールで審査と公開が行われます。「ゲーム」の一覧に載らないだけです。新しいバージョンはそのたびにあらためて確認され、それが済むまでは公開中のバージョンがマークを保ちます。

## AI エージェントとの連携

[Hearthroom のスキル](https://github.com/hearthroom/skills)には、Claude Code や Codex などのエージェント向けに、ゲームカード用のスキルがあります。エージェントには、このページ、カードフォルダ内の `AGENTS.md`、使う各コンポーネントのエージェントガイドを渡してください。このページのコマンドはすべて `--json` に対応しています。
