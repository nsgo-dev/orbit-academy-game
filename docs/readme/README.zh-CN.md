<h1 align="center">星环学院 Orbit Academy</h1>

<p align="center">
  <a href="../../README.md">English</a> |
  <strong>简体中文</strong> |
  <a href="README.zh-TW.md">繁體中文</a> |
  <a href="README.ja.md">日本語</a>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml"><img alt="Pages" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml/badge.svg"></a>
  <a href="../../LICENSE"><img alt="代码：MIT" src="https://img.shields.io/badge/code-MIT-blue"></a>
  <a href="../../LICENSE-ASSETS.md"><img alt="素材：CC BY 4.0" src="https://img.shields.io/badge/assets-CC%20BY%204.0-lightgrey"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="官网" src="https://img.shields.io/badge/%E5%AE%98%E7%BD%91-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="赞助" src="https://img.shields.io/badge/%E8%B5%9E%E5%8A%A9-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  一款以二次元魔法学院为舞台的俯视角竞技场生存游戏。法器自己环绕着你出击，你在无尽的魔物潮里走位和冲刺；坚持十分钟，然后迎战最终首领。
</p>

<p align="center">
  <img src="../../docs/screenshots/title-desktop.jpg" alt="标题画面">
</p>

<p align="center">
  <img src="../../docs/screenshots/fight-desktop.jpg" alt="学院中庭里的战斗" width="49%">
  <img src="../../docs/screenshots/final-desktop.jpg" alt="星蚀巨像登场" width="49%">
</p>

## 特色

- **环绕法器。** 五种法器围着你转，碰到什么就打什么；每种有八个等级，集齐催化物后还能进化。
- **掉落与宝箱。** 符文碎片让法器升级，宝箱让你从新法器、升级、强化道具或被动道具中三选一。
- **三个章节。** 学院中庭、魔法森林和水晶遗迹各有自己的地图、魔物和最终首领。
- **目标指引。** 箭头带你向外探索，激活星辉祭坛、开启封印宝库、击败精英，为最终首领做准备。
- **学员对手。** 大约八名 AI 学员按同样的规则在同一张地图上游荡；法器相碰会拼刀，冲刺能破开防御。
- **局外成长。** 每一局都能获得星辉，用来购买永久强化，或解锁另外四名可玩学员。
- **在线排行榜。** 每周榜和总榜为你的成绩排名；离线时照常游玩，成绩之后再提交。

### 法器

| | 法器 | 打法 |
| --- | --- | --- |
| <img src="../../resources/sprites/weapons/star.png" width="36" alt=""> | 星刃 | 小刀刃，轨道近、转得快；开局法器 |
| <img src="../../resources/sprites/weapons/bubble.png" width="36" alt=""> | 奥术法球 | 大法球，轨道远、转得慢；伤害低，击退强 |
| <img src="../../resources/sprites/weapons/yoyo.png" width="36" alt=""> | 回旋轮 | 轨道半径一收一放，扫过一整圈环带 |
| <img src="../../resources/sprites/weapons/lolly.png" width="36" alt=""> | 魔导书 | 沉重的书本，中距离轨道；转得慢、伤害高 |
| <img src="../../resources/sprites/weapons/zap.png" width="36" alt=""> | 雷晶 | 电击最近的敌人，并连锁到更多目标 |

## 游玩

在浏览器里直接玩：<https://orbit-academy.nsgo.games>，每次推送到 `main` 都会自动构建。桌面端和移动端用的是同一份代码，目前还没有发布安装包。

游戏支持 16 种语言。首次启动时跟随系统或浏览器的语言，可以在“设置 → 语言”里改选。

## 操作

| | 键盘 | 手柄 | 触屏 | 鼠标 |
| --- | --- | --- | --- | --- |
| 移动 | WASD 或方向键 | 左摇杆或十字键 | 屏幕左侧的浮动摇杆 | 按住左键 |
| 冲刺 | 空格或 Shift | 下方键 | 右下角的冲刺按钮 | 右键 |
| 暂停 | Esc 或 P | Start | 右上角的暂停按钮 | 右上角的暂停按钮 |
| 选择奖励 | 1–3，或方向键加回车 | 十字键、下方键 | 点卡片 | 点卡片 |
| 菜单 | 方向键、回车或空格、退格 | 十字键、下方键、右方键 | 点按 | 点击 |

## 开发

需要 Go 1.27（见 `go.mod`）。NSGo 和游戏工具都是本模块的 Go 工具，克隆之后就能直接用 `go tool nsgo`。只有对应的目标平台才需要平台 SDK，比如 macOS 和 iOS 需要 Xcode，Android 需要 Android SDK。

```sh
go tool nsgo dev                      # run with hot reload on this desktop
go tool nsgo dev -target web          # or in the browser, or another target
go tool nsgo build -target web        # a web build in dist/
go tool nsgo check                    # vet
go tool nsgo test ./...               # the rules, the bots and the view, headless
go tool game check                    # screens, atlases and file references
```

代码结构见 [ARCHITECTURE.md](../../ARCHITECTURE.md)，设计约定见 [DESIGN.md](../../DESIGN.md)，测试会让代码与它保持一致。工作约定见 [AGENTS.md](../../AGENTS.md)，排行榜服务器的部署见 [docs/deploy-server.md](../../docs/deploy-server.md)。计划和问题记录在 [GitHub Issues](https://github.com/nsgo-dev/orbit-academy-game/issues)。

## 许可证

代码采用 MIT 许可证（[LICENSE](../../LICENSE)）。`resources/` 和 `assets/` 里的美术、动画、音乐和音效采用 CC BY 4.0（[LICENSE-ASSETS.md](../../LICENSE-ASSETS.md)）；它们由 AI 模型生成并经过后期处理，`resources/CREDITS.md` 记录了每一项的制作方式。
