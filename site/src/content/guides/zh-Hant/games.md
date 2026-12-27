---
title: 遊戲卡
---

# 遊戲卡

任何卡片都可以投稿為遊戲，聊天頁是傳統或沙箱都可以；是否列入遊戲榜由審核員決定。沙箱卡還可以把規則寫成程式：遊戲狀態由遊戲核心保管，玩家的每一步都透過指令執行，模型呼叫只能提出指令，所以同一回合不論重播幾次，結果都一樣。本頁的指令可以建立這套做法，也可以改用你自己的引擎。

## 建立遊戲

```sh
hearthroom game init my-game --engine phaser
```

`game init` 會建立一個新資料夾，裡面是一個可以直接玩的小遊戲。選 `--engine dom` 做一般網頁，`phaser` 做 2D，`three` 做 3D，`godot` 做單執行緒 Godot 4 GDScript 網頁匯出遊戲。資料夾內容如下：

- `card.json`：`game` 宣告與素材託管方式；
- `rules.json`：把聊天頁設為沙箱，並加上載入遊戲的啟動規則；
- `assets/game/definition.mjs`：遊戲定義，包含初始狀態、指令與各指令的規則；
- `assets/components/`：固定版本的遊戲核心與引擎適配，版本記錄在 `hearthroom.lock.json`；
- `assets/manifest.json`：素材清單，列出每個檔案的大小與 SHA-256；
- `contexts/`：一個 context 和一個卡片工具，遊戲可以透過它們呼叫模型；
- `AGENTS.md`：給處理這張卡的 AI Agent 的說明。

接著修改遊戲定義。每次在 `assets/` 下新增或修改檔案後，執行 `hearthroom media manifest my-game`。

## 遊戲宣告

```json
"game": {
  "engine": "phaser",
  "tags": [19, 21],
  "promoImages": ["promo/1.webp", "promo/2.webp"]
}
```

- `engine` 可填 `dom`、`phaser`、`three`、`godot` 或 `none`，玩家看不到這個欄位。
- `tags` 是遊戲類型，`promoImages` 是宣傳圖，兩者都在下文說明。

要把現有的卡片投稿為遊戲，在它的 `card.json` 加上 `game` 宣告再推送；沒有使用引擎就寫 `"engine": "none"`。聊天頁為傳統的卡片維持原本的設定，不需要組件、卡片工具、context 或卡片變數。這類卡片，`game check` 與 `card push` 只檢查宣告、遊戲類型和宣傳圖。

## 兩種標籤

遊戲卡兩種標籤都要有：

- **題材標籤**：寫在 `card.json` 的 `tags`，和所有公開角色卡用的是同一套。至少一個要來自平台清單：執行 `hearthroom tags --preset --lang <language>`，填入顯示名稱。
- **遊戲類型**：寫在 `game.tags`，填 1 到 20 個 Steam 標籤 ID，依重要程度排序。清單就是 Steam 自己的標籤目錄，各語言名稱也沿用 Steam 的譯名；ID 是 `https://store.steampowered.com/tagdata/populartags/english` 裡的 `tagid` 值。不在清單裡的 ID，`game check` 會拒絕。

玩過這張卡的玩家也能為遊戲類型投票，所以卡片頁上顯示的遊戲類型可能會隨時間改變。標為成人內容的遊戲類型，不會顯示給沒有開啟成人內容的訪客。

## 組件

組件是可以重複使用的零件：5 個核心組件的穩定版（`game-core`、`engine-phaser`、`engine-three`、`engine-godot`、`multi-context-table`）位於 `official/*`，其餘功能組件（介面、輸入、AI 輔助、範本、音效特效，以及核心組件在同一條版本線上的迭代版）都位於 `community/*`。詳見[組件源](/zh-Hant/guides/sources/)。

```sh
hearthroom component search --source official
hearthroom component search --source community
hearthroom component add official/engine-three --dir my-game
hearthroom component add community/virtual-input --dir my-game
hearthroom component ls my-game
hearthroom component lock my-game
```

`component add <id>[@version]` 會下載固定 commit 的組件，逐一用 SHA-256 核對檔案，複製到 `assets/components/`，把已驗證的 manifest 快取到 `.hearthroom/component-manifests/`，記錄在 `hearthroom.lock.json` 並自動更新 `assets/manifest.json`（加 `--no-manifest` 可略過）。沒有指定版本時，取用其他組件都適用的最新版。它依賴的官方源或社群源組件會一併安裝。`official/<name>` 與 `community/<name>` 是同一個組件，`official/*` 是穩定版，`community/*` 是最新版。一張卡只裝其中一份，其他組件不論要求哪一份，都會使用卡片裡已有的那份；版本太舊時，會在它原本的源裡升級到所有組件都適用的版本。想切換時，直接安裝另一份就會取代。新版本若改變玩家存檔的格式，指令會先停下，加上 `--accept-save-format` 才會繼續。加入之後，這些檔案就屬於這張卡，跟著卡片的託管方式走。

只有執行 `hearthroom component update` 時，版本才會變動，並一併刷新 manifest 快取與 `assets/manifest.json`。`component verify` 不需連網，依鎖定檔核對已安裝的檔案；`component remove <id>` 移除組件並同步更新 `assets/manifest.json`；`component restore` 可依鎖檔固定 commit（或離線搭配 `--source-dir`）補回缺少的組件檔與 manifest 快取。每個組件都附有一份 AI Agent 指南，檔名寫在它的 `component.json` 裡，說明該組件介面的細節。

組件在製作卡片時就加進卡片。組件的程式碼是卡片自身腳本的一部分，玩家遊玩時不會從組件源載入任何東西。

## 素材託管

遊戲檔案從哪裡提供，由 `card.json` 決定。一張卡只用一種託管方式；只要所有網址都取自素材清單（遊戲核心裡的 `game.assets.url(key)`），切換託管方式時就不必修改遊戲程式碼。

### 資源庫

```json
"hosting": { "assets": "library" }
```

`card push` 會把 `assets/` 上傳到你的資源庫，並使用資源庫的網址。這些檔案會計入你的資源庫儲存空間。

- 資源庫裡的檔案可以用 `import()` 匯入、用 `fetch` 取得，也能當作 WebGL 紋理。載入圖片時要設定 `crossOrigin = "anonymous"`，否則無法當作紋理使用。
- Web Worker 無法直接從資源庫網址啟動。請從 `blob:` URL 啟動 worker，再在 worker 裡用 `importScripts`、`import()` 或 `fetch` 載入資源庫的檔案。

### GitHub

```json
"hosting": { "assets": "github", "github": { "repo": "owner/repo", "ref": "main", "root": "assets" } }
```

檔案留在公開的 GitHub 倉庫裡。執行 `card push` 時，CLI 會把 `ref` 固定到一個 commit，確認素材清單裡的每個檔案都存在於該 commit、大小與 SHA-256 一致，再由平台為每個檔案簽章。不會上傳任何檔案，平台也不保留副本。要從一開始就採用這種方式，請執行 `game init --hosting github --repo owner/repo`。

- 檔案從卡片自己網址下的 `/gh/` 提供。透過 `<img>`、`<audio>` 或引擎圖片載入器載入的圖片與音訊，在玩家所在地區可行時，可能會直接向 GitHub 取得。腳本、`fetch` 與 XHR 請求、JSON、WASM、樣式表與字型則一律經由卡片自己的網址取得。
- 每個 JavaScript 入口檔都要打包成單一檔案。相對路徑的 `import` 陳述式，以及其他檔案裡的相對路徑（例如圖集，或樣式表 `url()` 裡的路徑），都無法解析。請改用素材清單的鍵載入各個檔案。
- 對 `raw.githubusercontent.com` 或其他主機的 `fetch` 會被沙箱擋下，請使用素材清單提供的網址。
- 僅支援公開倉庫和 Git 追蹤的檔案，每個檔案上限 100 MiB。不支援 Git LFS、Release 附件與私人倉庫。可接受的格式與資源庫相同。
- 公開倉庫任何人都能下載，世界書、顯示規則與提示詞不要放進去。GitHub 不允許色情內容，也可能限制或移除流量異常高的倉庫；倉庫不在了，遊戲的檔案也會跟著消失。

不論採用哪種託管方式，宣傳圖都會上傳到你的資源庫。

## 宣傳圖

`game.promoImages` 依顯示順序列出卡片資料夾中的 1 到 8 張圖片：PNG、JPEG 或 WebP，每張不超過 2 MiB，建議 16:9、長邊至少 1280 px。`card push` 會把它們上傳到你的資源庫。宣傳圖和卡片一起送審，遊戲標記確認後才會出現在卡片頁；在那之前只有你看得到。網站上的卡片編輯器可以調整宣傳圖的順序，但不能新增或移除。

省略 `promoImages` 就會保留已儲存的宣傳圖。要撤回遊戲投稿，設定 `"game": null` 再推送。之後重新投稿時，省略 `promoImages` 會依原本順序沿用已儲存的圖片，附上新的清單則會換成新圖。

## 檢查與重播

```sh
hearthroom game check my-game
hearthroom game test my-game --log commands.json --replies tool-calls.json
hearthroom game preview my-game
```

`game check` 會逐一列出問題，並註明所在檔案和問題代碼，檢查範圍包括：遊戲宣告與遊戲類型、組件需要的能力、鎖定檔與檔案雜湊、素材清單、宣傳圖、沙箱無法連線的主機、GitHub 託管下的相對匯入、以字面值傳給 `sdk.save.set` 且超過單一鍵 64 KiB 上限的值，以及世界模式卡片上屬於主聊天的卡片工具步驟（這種卡請改用 context 步驟）。如果從 Git 複製後缺少 `.hearthroom/component-manifests/`，`game check` 會依 `hearthroom.lock.json` 的固定 commit 自動補齊快取（加 `--offline` 可停用連網，或加 `--source-dir` 改從本機組件倉補齊）。`card push` 本身會擋下宣告與遊戲類型、鎖定檔、素材清單與宣傳圖的問題（加 `--refresh-manifest` 可在推送前自動重算 `assets/manifest.json`）；其餘項目只有 `game check` 會查，推送前先跑一次。

`game test` 需要 Node.js。它不經過瀏覽器，直接依遊戲定義重播指令紀錄與錄下的模型工具呼叫，並輸出最終狀態的雜湊。同一份紀錄與回覆，在 Node、Phaser 和 Three.js 裡得到的雜湊都相同。指令紀錄可以是指令陣列，也可以是包含字串 `seed` 和 `commands` 陣列的物件；每個指令有 `name`、`args`，`source` 則可省略。錄下的工具呼叫包含 `name`、`args` 與 `valid: true`。

`game preview` 用內建的合成 SDK 在本機離線跑起全頁遊戲（AI 呼叫走本機假回應，不花點數），在 `preview/game-shots/` 產出手機（`390x844`，模擬觸控）與桌機（`1440x900`）截圖及 `report.json`，並列出 console 錯誤、未捕捉例外與素材請求失敗；加上 `--serve` 會保留可互動的本機網址，加上 `--players N`（`2..32`，可搭 `--open`）則啟用內建本機多人房間模擬器（不可與 `--check` 併用）。

### 找出第一個不同的步驟

在 `assets/game/definition.mjs` 用 `export default` 匯出遊戲定義。改規則前跑第一行，改完跑第二行。兩次都用同一份合成操作紀錄，輸出檔名要選還沒用過的。

```sh
hearthroom game test my-game --log commands.json --trace before.json
hearthroom game test my-game --log commands.json --trace after.json
hearthroom game compare before.json after.json
```

紀錄按步序列出指令名、事件名和改動的欄位路徑。如果每一步的 `score` 都是數字，想看分數差多少，兩次測試都加 `--trace-value /score`。名稱、欄位鍵和資料都只用可公開的內容。`game compare` 只讀本機檔案，不執行卡片、不呼叫 AI。交給 AI 助手讀時可加 `--json`。

## 發布

```sh
hearthroom card push my-game --create
hearthroom card rate my-game
hearthroom card submit my-game
```

一般推送會放到一張私人試玩卡，馬上就能玩。`--create` 會把它保留成你自己的卡，送審需要這張卡。`--to <roleId>` 可直接寫回既有的自有卡片；原號更新已公開的卡時，請在 `card.json` 改用新的 `media.folder` 以免覆蓋公開舊版正在讀的素材，不需要舊對話設定時寫 `"contexts": []` 清空，要替換舊宣傳圖則在 `game.promoImages` 放入至少一張新圖。`card submit` 會送出最後一次推送的版本。

遊戲標記和卡片一起審核。審核員實際玩過後，判斷這張卡是不是遊戲。沒有確認遊戲標記的卡片，仍依一般規則審核與發布，只是不會列入遊戲榜。每個新版本都要重新確認；確認之前，公開版本保留原本的標記。

## 搭配 AI Agent 使用

[Hearthroom skills](https://github.com/hearthroom/skills) 裡有一個遊戲卡 skill，供 Claude Code、Codex 等 AI Agent 使用。把這一頁、卡片資料夾裡的 `AGENTS.md`，以及用到的每個組件的 AI Agent 指南交給它。這裡的每個指令都支援 `--json`。
