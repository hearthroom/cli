---
title: 游戏卡
---

# 游戏卡

任何卡片都可以投稿为游戏，聊天页是传统还是沙箱都可以；是否进入游戏榜由审核员决定。沙箱卡还可以把规则写成程序：游戏状态由游戏核心保存，玩家的每一步都通过命令执行，模型调用只能提出命令，因此同一回合无论重放多少次，结果都相同。本页的命令可以搭建这套做法，也可以改用你自己的引擎。

## 创建游戏

```sh
hearthroom game init my-game --engine phaser
```

`game init` 会新建一个文件夹，里面是一个可以直接玩的小游戏。选 `--engine dom` 对应普通网页，`phaser` 对应 2D，`three` 对应 3D，`godot` 对应单线程 Godot 4 GDScript 网页导出游戏。文件夹包含：

- `card.json`：`game` 声明和素材托管方式；
- `rules.json`：把聊天页设为沙箱，并加上加载游戏的启动规则；
- `assets/game/definition.mjs`：游戏定义，包括初始状态、命令及各命令的规则；
- `assets/components/`：固定版本的游戏核心和引擎适配，版本记录在 `hearthroom.lock.json` 中；
- `assets/manifest.json`：素材清单，列出每个文件的大小和 SHA-256；
- `contexts/`：一个 context 和一个卡片工具，游戏可以通过它们调用模型；
- `AGENTS.md`：写给处理这张卡的 AI Agent 的说明。

然后修改游戏定义。每次在 `assets/` 下新增或修改文件后，运行 `hearthroom media manifest my-game`。

## 游戏声明

```json
"game": {
  "engine": "phaser",
  "tags": [19, 21],
  "promoImages": ["promo/1.webp", "promo/2.webp"]
}
```

- `engine` 可填 `dom`、`phaser`、`three`、`godot` 或 `none`，玩家看不到这个字段。
- `tags` 是游戏类型，`promoImages` 是宣传图，下文分别说明。

要把现有卡片投稿为游戏，在它的 `card.json` 中加上 `game` 声明再推送；没有使用引擎就写 `"engine": "none"`。聊天页为传统的卡片保持原有设置，不需要组件、卡片工具、context 或卡片变量。对于这类卡片，`game check` 和 `card push` 只检查声明、游戏类型和宣传图。

## 两种标签

游戏卡需要同时具备两种标签：

- **题材标签**：写在 `card.json` 的 `tags` 中，与所有公开角色卡使用同一套。至少一个必须来自平台列表：运行 `hearthroom tags --preset --lang <language>`，填写显示名称。
- **游戏类型**：写在 `game.tags` 中，填 1 到 20 个 Steam 标签 ID，按重要程度排序。列表直接采用 Steam 的标签目录，各语言名称也沿用 Steam 的译名；ID 取自 `https://store.steampowered.com/tagdata/populartags/english` 中的 `tagid` 值。不在列表中的 ID 会被 `game check` 拒绝。

玩过这张卡的玩家也可以给游戏类型投票，因此卡片页显示的游戏类型可能随时间变化。标记为成人内容的游戏类型，不会向未开启成人内容的访客显示。

## 组件

组件是可复用的部件：5 个核心组件的稳定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`）位于 `official/*`，其余功能组件（界面、输入、AI 辅助、模板、音效特效，以及核心组件在同一条版本线上的迭代版）都位于 `community/*`。详见[组件源](/zh-Hans/guides/sources/)。

```sh
hearthroom component search --source official
hearthroom component search --source community
hearthroom component add official/engine-three --dir my-game
hearthroom component add community/virtual-input --dir my-game
hearthroom component ls my-game
hearthroom component lock my-game
```

`component add <id>[@version]` 会下载固定 commit 的组件，逐个用 SHA-256 校验文件，复制到 `assets/components/`，将已校验的 manifest 缓存到 `.hearthroom/component-manifests/`，记录到 `hearthroom.lock.json` 并自动更新 `assets/manifest.json`（加 `--no-manifest` 可跳过）。不指定版本时，使用其他组件都适用的最新版本。它依赖的官方源或社区源组件会一起安装。`official/<name>` 与 `community/<name>` 是同一个组件，`official/*` 是稳定版，`community/*` 是最新版。一张卡只装其中一份，其他组件不管要求哪一份，都会使用卡片里已有的那份；版本太旧时，会在它原来的源里升级到所有组件都适用的版本。想切换时，直接安装另一份就会替换。新版本如果改变玩家存档的格式，命令会先停下，加上 `--accept-save-format` 才会继续。加入后，这些文件就归这张卡所有，随卡片的托管方式一起处理。

只有运行 `hearthroom component update` 时，版本才会变化，并一并刷新 manifest 缓存和 `assets/manifest.json`。`component verify` 无需联网，按锁定文件校验已安装的文件；`component remove <id>` 移除组件并同步更新 `assets/manifest.json`；`component restore` 可按锁定文件的固定 commit（或离线搭配 `--source-dir`）补回缺失的组件文件和 manifest 缓存。每个组件都附带一份 AI Agent 指南，文件名写在它的 `component.json` 中，说明该组件接口的细节。

组件在制作卡片时就已加入。组件代码作为卡片自身脚本的一部分运行，玩家游玩时不会从组件源加载任何内容。

## 素材托管

游戏文件从哪里提供，由 `card.json` 决定。一张卡只使用一种托管方式；只要所有地址都取自素材清单（游戏核心中的 `game.assets.url(key)`），切换托管方式时就无需修改游戏代码。

### 资源库

```json
"hosting": { "assets": "library" }
```

`card push` 会把 `assets/` 上传到你的资源库，并使用资源库的地址。这些文件会占用你的资源库存储空间。

- 资源库中的文件可以用 `import()` 导入、用 `fetch` 获取，也可以作为 WebGL 纹理使用。加载图片时需设置 `crossOrigin = "anonymous"`，否则无法用作纹理。
- Web Worker 不能直接从资源库地址启动。请从 `blob:` URL 启动 worker，再在 worker 中用 `importScripts`、`import()` 或 `fetch` 加载资源库中的文件。

### GitHub

```json
"hosting": { "assets": "github", "github": { "repo": "owner/repo", "ref": "main", "root": "assets" } }
```

文件保留在公开的 GitHub 仓库中。运行 `card push` 时，CLI 会把 `ref` 固定到某个 commit，检查素材清单中的每个文件都存在于该 commit 且大小和 SHA-256 一致，再由平台为每个文件签名。不会上传任何文件，平台也不保留副本。如果想从一开始就采用这种方式，运行 `game init --hosting github --repo owner/repo`。

- 文件通过卡片自身地址下的 `/gh/` 提供。由 `<img>`、`<audio>` 或引擎的图片加载器加载的图片和音频，在玩家所在地区可用时，可能会直接从 GitHub 获取。脚本、`fetch` 和 XHR 请求、JSON、WASM、样式表和字体则始终通过卡片自身的地址获取。
- 每个 JavaScript 入口文件都要打包成单个文件。相对路径的 `import` 语句，以及其他文件中的相对路径（例如图集，或样式表 `url()` 中的路径），都无法解析。请改为按素材清单的键加载各个文件。
- 向 `raw.githubusercontent.com` 或其他主机发起的 `fetch` 会被沙箱拦截，请使用素材清单中的地址。
- 仅支持公开仓库和受 Git 跟踪的文件，单个文件不超过 100 MiB。不支持 Git LFS、Release 附件和私有仓库。支持的格式与资源库相同。
- 公开仓库任何人都可以下载，不要把世界书、显示规则和提示词放进去。GitHub 不允许色情内容，也可能限制或删除流量异常高的仓库；仓库没了，游戏的文件也就没了。

无论采用哪种托管方式，宣传图都会上传到你的资源库。

## 宣传图

`game.promoImages` 按显示顺序列出卡片文件夹中的 1 到 8 张图片：PNG、JPEG 或 WebP，每张不超过 2 MiB，建议 16:9、长边至少 1280 px。`card push` 会把它们上传到你的资源库。宣传图随卡片一起送审，游戏标记确认后才会显示在卡片页上；在此之前只有你自己能看到。网站上的卡片编辑器可以调整宣传图顺序，但不能添加或删除。

省略 `promoImages` 会保留已保存的宣传图。要撤回游戏投稿，设置 `"game": null` 再推送。之后重新投稿时，省略 `promoImages` 会按原有顺序沿用已保存的图片，提供新的列表则会替换为新图。

## 检查与重放

```sh
hearthroom game check my-game
hearthroom game test my-game --log commands.json --replies tool-calls.json
hearthroom game preview my-game
```

`game check` 会逐条列出问题，并注明所在文件和问题代码，检查范围包括：游戏声明和游戏类型、组件所需的能力、锁定文件和文件哈希、素材清单、宣传图、沙箱无法访问的主机、GitHub 托管下的相对导入、以字面值传给 `sdk.save.set` 且超出单个键 64 KiB 上限的值，以及世界模式卡片上属于主聊天的卡片工具步骤（这类卡请改用 context 步骤）。如果从 Git 克隆后缺少 `.hearthroom/component-manifests/`，`game check` 会按 `hearthroom.lock.json` 的固定 commit 自动补齐缓存（加 `--offline` 可禁用联网，或加 `--source-dir` 从本地组件仓补齐）。`card push` 本身会拦下声明与游戏类型、锁定文件、素材清单和宣传图的问题（加 `--refresh-manifest` 可在推送前自动重算 `assets/manifest.json`）；其余项目只有 `game check` 会检查，推送前先运行一次。

`game test` 需要 Node.js。它不经过浏览器，直接按游戏定义重放命令日志和录制的模型工具调用，并输出最终状态的哈希。同一份日志和回复，在 Node、Phaser 和 Three.js 中得到的哈希相同。命令日志可以是命令数组，也可以是包含字符串 `seed` 和 `commands` 数组的对象；每条命令包含 `name`、`args`，`source` 可选。录制的工具调用包含 `name`、`args` 和 `valid: true`。

`game preview` 用内置的合成 SDK 在本地离线运行全页游戏（AI 调用走本地假响应，不花点数），在 `preview/game-shots/` 输出手机（`390x844`，模拟触控）和桌面（`1440x900`）截图及 `report.json`，并列出控制台错误、未捕获异常和素材请求失败；加上 `--serve` 会保留可交互的本地网址，加上 `--players N`（`2..32`，可配 `--open`）则启用内置本地多人房间模拟器（不可与 `--check` 同时使用）。

### 找到第一个不同的步骤

在 `assets/game/definition.mjs` 用 `export default` 导出游戏定义。改规则前运行第一行，改完运行第二行。两次都用同一份合成操作记录，输出文件名要选没用过的。

```sh
hearthroom game test my-game --log commands.json --trace before.json
hearthroom game test my-game --log commands.json --trace after.json
hearthroom game compare before.json after.json
```

记录按步骤列出命令名、事件名和改动的字段路径。如果每一步的 `score` 都是数字，想看分数差多少，两次测试都加 `--trace-value /score`。名称、字段键和数据都只用可公开的内容。`game compare` 只读本地文件，不执行卡片、不调用 AI。交给 AI 助手读时可加 `--json`。

## 发布

```sh
hearthroom card push my-game --create
hearthroom card rate my-game
hearthroom card submit my-game
```

普通推送会放到一张私人试玩卡上，可以马上试玩。`--create` 会把它保留为你自己的卡，提交审核需要这张卡。`--to <roleId>` 可直接覆盖你已有的卡片；原号更新已公开的卡时，请在 `card.json` 更换新的 `media.folder` 以免覆盖公开旧版正在读取的素材，不需要旧对话设置时写 `"contexts": []` 清空，要替换旧宣传图则在 `game.promoImages` 中提供至少一张新图。`card submit` 会提交最后一次推送的版本。

游戏标记与卡片一起审核。审核员实际玩过后，判断这张卡是不是游戏。没有确认游戏标记的卡片，仍按常规规则审核与发布，只是不会进入游戏榜。每个新版本都要重新确认；确认之前，公开版本保留原有的标记。

## 搭配 AI Agent 使用

[Hearthroom skills](https://github.com/hearthroom/skills) 中包含一个游戏卡 skill，供 Claude Code、Codex 等 AI Agent 使用。把这一页、卡片文件夹中的 `AGENTS.md`，以及所用每个组件的 AI Agent 指南交给它。这里的每个命令都支持 `--json`。
