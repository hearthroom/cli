---
title: コンポーネントのソース
---

# コンポーネントのソース

ソースは、ゲームのコンポーネントを収めた公開 GitHub リポジトリです。[「コンポーネント」ページ](https://sukisuki.ai/components)はソースごとにコンポーネントを並べ、`hearthroom component` はソースからインストールします。

| ソース | 対象と管理 | 表示される範囲 |
| --- | --- | --- |
| 公式ソース（`official/*`） | 5 つのコアコンポーネントの安定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`）。Hearthroom チームがコミュニティソースの検証済みリリースから手動で昇格 | 全員。コンポーネント一覧に最初から表示されます |
| コミュニティソース（`community/*`） | すべてのコンポーネントのメイン開発ソース（UI、入力、AI 補助、テンプレート、演出・音効、および同じ SemVer ライン上の 5 コア開発版）。コミュニティメンテナーが審査・マージし、自動でタグ付け・登録 | 全員。コンポーネント一覧に最初から表示されます |
| その他のソース | リポジトリの所有者が管理するコンポーネント | そのソースを追加したアカウント |

受け入れるものの基準は各ソースが定め、README とコントリビューションの案内に記しています。コンポーネント一覧には、各コンポーネントがどのソースのものかが表示されます。

## ソースの追加

[「コンポーネント」ページ](https://sukisuki.ai/components)を開き、「ソースを追加」を選んで、リポジトリを `owner/repo` の形式か GitHub のアドレスで入力します。ソースによってはサイト上のソースページへのリンクを共有しています。そのリンクを開いて「このソースを追加」を選んでも追加できます。コマンドラインでは次のようにします。

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`source add` には、ソースページへのリンクも指定できます。ソースの一覧はアカウントに保存されるので、サイトで追加したソースはすぐに CLI でも使え、その逆も同じです。1 つのアカウントで追加できるソースは 20 個までです。ソースの名前は `official`、`community`、`gh` 以外で、ソースの一覧にある他のソースと重ならないものに限ります。ソースを外しても、カードにすでに入っているコンポーネントのファイルはそのまま残ります。

サインインしていれば、まだ追加していないソースのページも開いて、コンポーネントを閲覧できます。そこからインストールするには、そのソースを自分のソースの一覧に追加する必要があります。

<a id="create"></a>

## ソースの作成

1. 公開 GitHub リポジトリを作成し、ルートに `hearthroom-source.json` を置きます。

   ```json
   {
     "protocol": 1,
     "name": "my-parts",
     "title": { "zh-Hant": "我的組件", "en": "My components" },
     "owner": "your-author-name",
     "contact": "https://github.com/owner/repo/issues",
     "license": "MIT",
     "components": ["components/door"]
   }
   ```

   `name` はソースの短い名前で、小文字の英字、数字、ハイフンからなる 2–32 文字です。`license` は、コンポーネントが独自のライセンスを指定していない場合に適用される SPDX ID です。`components` には各コンポーネントのフォルダを 200 個まで列挙します。

2. 各コンポーネントのフォルダに `component.json` を置きます。`id` は `<source name>/<component name>` です。そのほか、セマンティックバージョニングに従った `version`、`kind`（`core`、`engine-adapter`、`ui`、`library`、`template`、`asset-pack` のいずれか。カードのスクリプトから呼び出す、画面を持たない機能は `library`）、`engine`（`phaser`、`three`、`godot`、`dom`、`none` のいずれか）、少なくとも `zh-Hant` と `en` で書いた `title` と `summary`、`rating`、`entry` ファイル、`requires` と `provides` のリスト、AI エージェント向けの `agentGuide` ファイルを記述します。すべての項目は[コンポーネントのスキーマ](https://github.com/hearthroom/components/blob/main/contracts/schemas/component.schema.json)にあり、`authors`、`cover`、`saveVersion` も必須です。

3. ソースページ用の `README.md` をルートに、コンポーネントページ用の `README.md` を各コンポーネントのフォルダに書きます。`README.zh-Hant.md`、`README.zh-Hans.md`、`README.en.md`、`README.ja.md`、`README.ko.md` はその言語の訪問者に表示され、該当するものがなければ `README.md` が使われます。各ファイルは 64 KiB までです。サイトが表示するのは Markdown のみで、埋め込まれた HTML はテキストとして扱われます。相対リンクと相対パスの画像は、同じコミットの GitHub のアドレスに置き換えられます。ルートの README には、そのソースが何を受け入れ、どのように貢献できるかを書いてください。

4. リポジトリのルートで `hearthroom component pack` を実行します。各 `component.json` の `files` にすべてのファイルのサイズと SHA-256 を書き込み、ソースのインデックス `hearthroom-index.json` を生成し、サイト上のソースページへのリンクを出力します。リンクは `https://sukisuki.ai/components/sources/gh/owner/repo` のような形式です。更新された `component.json` とインデックスをコミットしてください。

5. リリースごとに `<component name>@<version>` の形式でタグを付けます。たとえば `door@1.0.0` です。インストール時に解決されるのはデフォルトブランチではなくタグなので、インデックスに載っていてもタグのないバージョンはまだインストールできません。

6. ソースページのリンクか、`component source add` のコマンドを共有します。

`hearthroom component pack --check` は、ファイルとインデックスを書き込まずに検査するので、CI のジョブに向いています。自分で運用するソースについては、サイトがデフォルトブランチのインデックスを読み、約 10 分ごとに更新します。

ソース内のコンポーネントは、同じリポジトリのコンポーネントと、公式ソースまたはコミュニティソースで公開されたコンポーネントに依存できます。他の人のソースへの依存は自動ではインストールされないため、カードの作者が `component add` で追加します。

<a id="submit"></a>

## コミュニティソースと公式ソースへの提出

新しいコンポーネントや日々の更新は**コミュニティソース**（`hearthroom/components-community`）へ提出します。始める前に [AI 向け提出ガイド（`AGENTS.md`）](https://github.com/hearthroom/components-community/blob/main/AGENTS.md) と[コントリビューション案内（`CONTRIBUTING.md`）](https://github.com/hearthroom/components-community/blob/main/CONTRIBUTING.md) を読んでください。**公式ソース**（`hearthroom/components`）は 5 つのコアコンポーネントの安定版のみを保持し、検証済みコミュニティタグから手動で昇格します。

| | 公式ソース（`official/*`） | コミュニティソース（`community/*`） |
| --- | --- | --- |
| リポジトリ | [hearthroom/components](https://github.com/hearthroom/components) | [hearthroom/components-community](https://github.com/hearthroom/components-community) |
| 対象 | 5 つのコアコンポーネント安定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`） | すべてのコンポーネントと日々の開発（5 コアの同一 SemVer 開発版を含む） |
| ライセンス | MIT。同梱のアセットはそれぞれのライセンスを明記します | MIT、Apache-2.0、BSD-2-Clause、BSD-3-Clause のいずれか |
| 審査と公開 | チームがコミュニティの検証済みコアタグを手動昇格 | コミュニティメンテナーが承認・マージすると自動で `<name>@<version>` タグ作成とカタログ登録を実行 |
| 保守 | Hearthroom チーム | コンポーネントの作者とコミュニティメンテナー |

1. [hearthroom/components-community](https://github.com/hearthroom/components-community) をフォークし、`components/` の下にコンポーネントのフォルダを追加して、`hearthroom-source.json` に登録します。
2. リポジトリのルートで `hearthroom component submit --to community components/<name>` を実行します。リポジトリの CI と同じ検査が行われ、次の手順とプルリクエストを作成するためのアドレスが表示されます。
3. 更新された `component.json` と `hearthroom-index.json` をコミットし、プルリクエストを作成します。

CI が通りコミュニティメンテナーが承認・マージすると、ワークフローが自動で `<name>@<version>` タグを付けてコンポーネント一覧へ公開します。新しいバージョンは毎回新しいプルリクエストで提出します。同じバージョン番号を別の内容で使い直すことはできません。バージョンが取り下げられても、そのファイルをすでに含んでいるカードではファイルがそのまま残ります。
