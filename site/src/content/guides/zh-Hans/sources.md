---
title: 组件源
---

# 组件源

源是存放游戏组件的公开 GitHub 仓库。[组件页](https://sukisuki.ai/components)按源列出组件，`hearthroom component` 也从源安装组件。

| 源 | 定位与维护方 | 可见范围 |
| --- | --- | --- |
| 官方源（`official/*`） | 5 个核心组件的稳定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`），由 Hearthroom 团队从社区源已验证版本手动升格 | 所有人，默认显示在目录中 |
| 社区源（`community/*`） | 所有组件的主迭代源（界面、输入、AI 辅助、模板、音效特效，以及 5 核心在同一条版本线上的迭代版）；由社区管理员审核合并并自动打标上架 | 所有人，默认显示在目录中 |
| 其他源 | 仓库所有者自行维护的组件 | 已添加该源的账号 |

每个源在自己的 README 和贡献说明中规定收录规则。目录会标明每个组件来自哪个源。

## 添加源

打开[组件页](https://sukisuki.ai/components)，选择“新增源”，然后输入 `owner/repo` 格式的仓库名或 GitHub 地址。源也可以分享它在网站上的页面链接，打开后选择“添加这个源”即可。通过命令行操作：

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`source add` 也接受源页面的链接。源列表保存在你的账号中，因此在网站上添加的源，CLI 可以立即使用，反之亦然。每个账号最多添加 20 个源。源的名称不能是 `official`、`community` 或 `gh`，也不能与列表中已有的名称重复。移除源不会影响卡片中已有的组件文件。

登录后，可以打开尚未添加的源页面，浏览其中的组件；如果要从这个源安装组件，需要先把它添加到列表中。

<a id="create"></a>

## 创建源

1. 创建一个公开的 GitHub 仓库，在根目录放置 `hearthroom-source.json`：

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

   `name` 是源的简称，由 2–32 个小写字母、数字或连字符组成。`license` 是组件未单独声明许可证时适用的 SPDX ID。`components` 列出每个组件文件夹，最多 200 个。

2. 每个组件文件夹都要有一个 `component.json`。其中 `id` 为 `<source name>/<component name>`，此外还包括：语义化版本 `version`、类别 `kind`（`core`、`engine-adapter`、`ui`、`library`、`template` 或 `asset-pack`；供卡片程序调用、没有自己界面的功能用 `library`）、引擎 `engine`（`phaser`、`three`、`godot`、`dom` 或 `none`）、至少包含 `zh-Hant` 和 `en` 的 `title` 与 `summary`、分级 `rating`、入口文件 `entry`、`requires` 和 `provides` 列表，以及供 AI Agent 阅读的 `agentGuide` 文件。全部字段见[组件 schema](https://github.com/hearthroom/components/blob/main/contracts/schemas/component.schema.json)，其中必填的还有 `authors`、`cover` 和 `saveVersion`。

3. 在根目录编写 `README.md` 作为源页面，每个组件文件夹中也各写一份作为组件页面。`README.zh-Hant.md`、`README.zh-Hans.md`、`README.en.md`、`README.ja.md` 和 `README.ko.md` 会按访客的语言显示，没有对应语言时使用 `README.md`。每个文件不超过 64 KiB。网站只显示 Markdown，内嵌的 HTML 按纯文本处理，相对链接和图片会转换成同一 commit 下的 GitHub 地址。请在根目录的 README 中说明这个源收录哪些内容、如何参与贡献。

4. 在仓库根目录运行 `hearthroom component pack`。它会把每个文件的大小和 SHA-256 写入各个 `component.json` 的 `files`，生成源索引 `hearthroom-index.json`，并输出该源在网站上的页面链接，例如 `https://sukisuki.ai/components/sources/gh/owner/repo`。把更新后的各个 `component.json` 和索引一起 commit。

5. 每次发布都打上 `<component name>@<version>` 标签，例如 `door@1.0.0`。安装时解析的是标签，而不是默认分支；索引中已列出但还没有对应标签的版本，暂时无法安装。

6. 分享源页面链接或 `component source add` 命令。

`hearthroom component pack --check` 只检查文件和索引、不写入，适合在 CI 任务中运行。对于自己维护的源，网站会读取默认分支上的索引，大约每 10 分钟刷新一次。

源中的组件可以依赖同一仓库中的组件，以及官方源或社区源中已发布的组件。依赖他人源中的组件不会自动安装，需要卡片作者自行用 `component add` 添加。

<a id="submit"></a>

## 提交到社区源或官方源

新组件与日常迭代一律提交到**社区源**（`hearthroom/components-community`）。动手前请先阅读社区源的 [AI 投稿指南（`AGENTS.md`）](https://github.com/hearthroom/components-community/blob/main/AGENTS.md) 与[贡献说明（`CONTRIBUTING.md`）](https://github.com/hearthroom/components-community/blob/main/CONTRIBUTING.md)。**官方源**（`hearthroom/components`）仅保留 5 个核心组件的稳定版，由团队从社区源已验证的 tag 手动升格。

| | 官方源（`official/*`） | 社区源（`community/*`） |
| --- | --- | --- |
| 代码库 | [hearthroom/components](https://github.com/hearthroom/components) | [hearthroom/components-community](https://github.com/hearthroom/components-community) |
| 收录范围 | 5 个核心组件稳定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`） | 所有组件与日常高速迭代（含 5 核心同版本线的迭代版） |
| 许可证 | MIT；附带的素材各自注明许可证 | MIT、Apache-2.0、BSD-2-Clause 或 BSD-3-Clause |
| 审核与上架 | 团队从社区源已验证的核心版本手动升格 | 社区管理员审核批准 PR；合并后自动打 `<name>@<version>` 标签并索引上架 |
| 维护 | Hearthroom 团队 | 组件作者与社区管理员 |

1. Fork [hearthroom/components-community](https://github.com/hearthroom/components-community)，把你的组件文件夹添加到 `components/` 下，并在 `hearthroom-source.json` 中列出。
2. 在仓库根目录运行 `hearthroom component submit --to community components/<name>`。它会执行与仓库 CI 相同的检查，并输出后续步骤和创建 Pull Request 的地址。
3. commit 更新后的 `component.json` 和 `hearthroom-index.json`，然后创建 Pull Request。

CI 通过且社区管理员批准合并后，工作流会自动打上 `<name>@<version>` 标签并上架到目录中。每个新版本都需要新的 Pull Request；同一个版本号不能用于不同的内容。某个版本撤回后，已经包含其文件的卡片会保留这些文件。
