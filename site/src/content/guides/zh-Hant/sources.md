---
title: 組件源
---

# 組件源

源是存放遊戲組件的公開 GitHub 倉庫。遊戲專區的組件目錄依源分類列出組件，`hearthroom component` 也從源安裝組件。

| 源 | 維護方 | 可見範圍 |
| --- | --- | --- |
| 官方源 | Hearthroom 團隊 | 所有人，預設顯示在目錄中 |
| 社群源 | 各組件的作者；由團隊合併 | 所有人，預設顯示在目錄中 |
| 其他源 | 倉庫擁有者 | 已加入這個源的帳號 |

每個源在自己的 README 和貢獻說明裡訂定收錄規則。目錄會標示每個組件來自哪個源。

## 新增源

在遊戲專區打開組件目錄，選擇「新增源」，再輸入 `owner/repo` 形式的倉庫名稱或 GitHub 網址。源也可以分享它在網站上的頁面連結，打開後選擇「加入這個源」即可。在指令列操作：

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`source add` 也接受源頁面的連結。源清單儲存在你的帳號裡，所以在網站上加入的源，CLI 馬上就能使用，反過來也一樣。每個帳號最多可加入 20 個源。源的名稱不能是 `official`、`community` 或 `gh`，也不能和清單裡已有的名稱相同。移除源不會動到卡片裡已有的組件檔案。

登入後，可以打開尚未加入的源頁面，瀏覽其中的組件；要從這個源安裝組件，需要先把它加入清單。

<a id="create"></a>

## 建立源

1. 建立一個公開的 GitHub 倉庫，在根目錄放一份 `hearthroom-source.json`：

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

   `name` 是源的簡稱，由 2–32 個小寫英文字母、數字或連字號組成。`license` 是組件沒有自行指定授權時套用的 SPDX ID。`components` 列出每個組件資料夾，最多 200 個。

2. 每個組件資料夾都要有一份 `component.json`。其中的 `id` 是 `<source name>/<component name>`，另外還有：語意化版本 `version`、類別 `kind`（`core`、`engine-adapter`、`ui`、`library`、`template` 或 `asset-pack`；給卡片程式呼叫、沒有自己畫面的功能用 `library`）、引擎 `engine`（`phaser`、`three`、`godot`、`dom` 或 `none`）、至少包含 `zh-Hant` 和 `en` 的 `title` 與 `summary`、分級 `rating`、入口檔 `entry`、`requires` 與 `provides` 清單，以及給 AI Agent 看的 `agentGuide` 檔案。完整欄位請見[組件 schema](https://github.com/hearthroom/components/blob/main/contracts/schemas/component.schema.json)，其中必填的還有 `authors`、`cover` 與 `saveVersion`。

3. 在根目錄寫一份 `README.md` 作為源頁面，每個組件資料夾也各寫一份作為組件頁面。`README.zh-Hant.md`、`README.zh-Hans.md`、`README.en.md`、`README.ja.md` 和 `README.ko.md` 會依訪客的語言顯示，沒有對應語言時改用 `README.md`。每個檔案上限 64 KiB。網站只顯示 Markdown，內嵌的 HTML 會當成純文字，相對連結與圖片會轉成同一個 commit 的 GitHub 網址。請在根目錄的 README 寫明這個源收錄什麼、要怎麼貢獻。

4. 在倉庫根目錄執行 `hearthroom component pack`。它會把每個檔案的大小與 SHA-256 寫進各 `component.json` 的 `files`，產生源索引 `hearthroom-index.json`，並輸出這個源在網站上的頁面連結，例如 `https://sukisuki.ai/games/components/sources/gh/owner/repo`。把更新後的各個 `component.json` 和索引一起 commit。

5. 每次發布都打上 `<component name>@<version>` 標籤，例如 `door@1.0.0`。安裝時解析的是標籤，不是預設分支；索引裡列出、但還沒有對應標籤的版本，暫時無法安裝。

6. 分享源頁面的連結，或 `component source add` 指令。

`hearthroom component pack --check` 只檢查檔案與索引、不寫入，適合放在 CI 工作裡執行。自行維護的源，網站會讀取預設分支上的索引，大約每 10 分鐘更新一次。

源裡的組件可以依賴同一個倉庫裡的組件，以及官方源或社群源已發布的組件。依賴別人的源裡的組件時，不會自動安裝，需要卡片作者自己用 `component add` 加入。

<a id="submit"></a>

## 提交到官方源或社群源

兩個源都接受 Pull Request。各倉庫的貢獻說明寫有各自的要求，開始之前請先讀過。

| | 官方源 | 社群源 |
| --- | --- | --- |
| 程式碼庫 | [hearthroom/components](https://github.com/hearthroom/components) | [hearthroom/components-community](https://github.com/hearthroom/components-community) |
| 授權 | MIT；內附素材各自標明授權 | MIT、Apache-2.0、BSD-2-Clause 或 BSD-3-Clause |
| 審查 | 團隊審查設計、相容性、測試與文件 | 維護者檢查分級、網路使用、授權與署名、目錄圖片，並確認沒有取用別人卡片的內容 |
| 維護 | 團隊 | 組件作者 |

1. Fork 倉庫，把你的組件資料夾加到 `components/` 底下，並在 `hearthroom-source.json` 裡列出。
2. 在倉庫根目錄執行 `hearthroom component submit --to official components/<name>`，或改用 `--to community`。它會執行與倉庫 CI 相同的檢查，並輸出後續步驟和開啟 Pull Request 的網址。
3. commit 更新後的 `component.json` 和 `hearthroom-index.json`，再開啟 Pull Request。

合併之後，維護者會為該版本打上標籤，組件隨即出現在目錄中。每個新版本都要開一個新的 Pull Request；同一個版本號不能用於不同的內容。某個版本撤回後，已經包含其檔案的卡片仍會保留這些檔案。
