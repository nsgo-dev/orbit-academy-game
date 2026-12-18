<h1 align="center">星環學院 Orbit Academy</h1>

<p align="center">
  <a href="../../README.md">English</a> |
  <a href="README.zh-CN.md">简体中文</a> |
  <strong>繁體中文</strong> |
  <a href="README.ja.md">日本語</a>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml"><img alt="Pages" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml/badge.svg"></a>
  <a href="../../LICENSE"><img alt="程式碼：MIT" src="https://img.shields.io/badge/code-MIT-blue"></a>
  <a href="../../LICENSE-ASSETS.md"><img alt="素材：CC BY 4.0" src="https://img.shields.io/badge/assets-CC%20BY%204.0-lightgrey"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="官網" src="https://img.shields.io/badge/%E5%AE%98%E7%B6%B2-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="贊助" src="https://img.shields.io/badge/%E8%B4%8A%E5%8A%A9-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  一款以動漫魔法學院為舞台的俯視角競技場生存遊戲。法器自己環繞著你出擊，你在無盡的魔物潮裡走位和衝刺；撐過十分鐘，然後迎戰最終首領。
</p>

<p align="center">
  <img src="../../docs/screenshots/title-desktop.jpg" alt="標題畫面">
</p>

<p align="center">
  <img src="../../docs/screenshots/fight-desktop.jpg" alt="學院中庭裡的戰鬥" width="49%">
  <img src="../../docs/screenshots/final-desktop.jpg" alt="星蝕巨像登場" width="49%">
</p>

## 特色

- **環繞法器。** 五種法器圍著你轉，碰到什麼就打什麼；每種有八個等級，集齊催化物後還能進化。
- **掉落物與寶箱。** 符文碎片讓法器升級，寶箱讓你從新法器、升級、強化道具或被動道具中三選一。
- **三個章節。** 學院中庭、魔法森林和水晶遺跡各有自己的地圖、魔物和最終首領。
- **目標指引。** 箭頭帶你向外探索，點亮星輝祭壇、開啟封印寶庫、擊敗精英，為最終首領做準備。
- **學員對手。** 大約八名 AI 學員按同樣的規則在同一張地圖上遊蕩；法器相碰會拼刀，衝刺能破開防禦。
- **局外成長。** 每一局都能獲得星輝，用來購買永久強化，或解鎖另外四名可玩學員。
- **線上排行榜。** 每週榜和總榜為你的成績排名；離線時照常遊玩，成績之後再送出。

### 法器

| | 法器 | 戰鬥方式 |
| --- | --- | --- |
| <img src="../../resources/sprites/weapons/star.png" width="36" alt=""> | 星刃 | 小刀刃，軌道近、轉得快；開局法器 |
| <img src="../../resources/sprites/weapons/bubble.png" width="36" alt=""> | 奧術法球 | 大法球，軌道遠、轉得慢；傷害低，擊退強 |
| <img src="../../resources/sprites/weapons/yoyo.png" width="36" alt=""> | 迴旋輪 | 軌道半徑一收一放，掃過一整圈環帶 |
| <img src="../../resources/sprites/weapons/lolly.png" width="36" alt=""> | 魔導書 | 沉重的書本，中距離軌道；轉得慢、傷害高 |
| <img src="../../resources/sprites/weapons/zap.png" width="36" alt=""> | 雷晶 | 電擊最近的敵人，並連鎖到更多目標 |

## 遊玩

在瀏覽器裡直接玩：<https://orbit-academy.nsgo.games>，每次推送到 `main` 都會自動建置。桌面版和行動版用的是同一份程式碼，目前還沒有發布安裝包。

遊戲支援 16 種語言。首次啟動時跟隨系統或瀏覽器的語言，可以在「設定 → 語言」裡改選。

## 操作

| | 鍵盤 | 手把 | 觸控 | 滑鼠 |
| --- | --- | --- | --- | --- |
| 移動 | WASD 或方向鍵 | 左搖桿或十字鍵 | 螢幕左側的浮動搖桿 | 按住左鍵 |
| 衝刺 | 空白鍵或 Shift | 下方鍵 | 右下角的衝刺按鈕 | 右鍵 |
| 暫停 | Esc 或 P | Start | 右上角的暫停按鈕 | 右上角的暫停按鈕 |
| 選擇獎勵 | 1–3，或方向鍵加 Enter | 十字鍵、下方鍵 | 點卡片 | 點卡片 |
| 選單 | 方向鍵、Enter 或空白鍵、Backspace | 十字鍵、下方鍵、右方鍵 | 點按 | 點擊 |

## 開發

需要 Go 1.27（見 `go.mod`）。NSGo 和遊戲工具都是本模組的 Go 工具，複製儲存庫之後就能直接用 `go tool nsgo`。只有對應的目標平台才需要平台 SDK，例如 macOS 和 iOS 需要 Xcode，Android 需要 Android SDK。

```sh
go tool nsgo dev                      # run with hot reload on this desktop
go tool nsgo dev -target web          # or in the browser, or another target
go tool nsgo build -target web        # a web build in dist/
go tool nsgo check                    # vet
go tool nsgo test ./...               # the rules, the bots and the view, headless
go tool game check                    # screens, atlases and file references
```

程式碼結構見 [ARCHITECTURE.md](../../ARCHITECTURE.md)，設計約定見 [DESIGN.md](../../DESIGN.md)，測試會讓程式碼與它保持一致。工作約定見 [AGENTS.md](../../AGENTS.md)，排行榜伺服器的部署見 [docs/deploy-server.md](../../docs/deploy-server.md)。計畫和問題記錄在 [GitHub Issues](https://github.com/nsgo-dev/orbit-academy-game/issues)。

## 授權

程式碼採用 MIT 授權（[LICENSE](../../LICENSE)）。`resources/` 和 `assets/` 裡的美術、動畫、音樂和音效採用 CC BY 4.0（[LICENSE-ASSETS.md](../../LICENSE-ASSETS.md)）；它們由 AI 模型生成並經過後製，`resources/CREDITS.md` 記錄了每一項的製作方式。
