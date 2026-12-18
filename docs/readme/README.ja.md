<h1 align="center">星環学院 Orbit Academy</h1>

<p align="center">
  <a href="../../README.md">English</a> |
  <a href="README.zh-CN.md">简体中文</a> |
  <a href="README.zh-TW.md">繁體中文</a> |
  <strong>日本語</strong>
</p>

<p align="center">
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml"><img alt="Pages" src="https://github.com/nsgo-dev/orbit-academy-game/actions/workflows/pages.yml/badge.svg"></a>
  <a href="../../LICENSE"><img alt="コード：MIT" src="https://img.shields.io/badge/code-MIT-blue"></a>
  <a href="../../LICENSE-ASSETS.md"><img alt="素材：CC BY 4.0" src="https://img.shields.io/badge/assets-CC%20BY%204.0-lightgrey"></a>
</p>

<p align="center">
  <a href="https://nsgo.dev"><img alt="公式サイト" src="https://img.shields.io/badge/%E5%85%AC%E5%BC%8F%E3%82%B5%E3%82%A4%E3%83%88-nsgo.dev-0969da"></a>
  <a href="https://nsgo.dev/sponsors/"><img alt="スポンサー" src="https://img.shields.io/badge/%E3%82%B9%E3%83%9D%E3%83%B3%E3%82%B5%E3%83%BC-nsgo.dev-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  アニメ風の魔法学院を舞台にした見下ろし型のアリーナサバイバルゲームです。武器は自分の周りを勝手に回って戦い、あなたは果てしない魔物の群れの中を歩いてダッシュします。10 分生き延びたら、最終ボスに挑みます。
</p>

<p align="center">
  <img src="../../docs/screenshots/title-desktop.jpg" alt="タイトル画面">
</p>

<p align="center">
  <img src="../../docs/screenshots/fight-desktop.jpg" alt="学院の中庭での戦い" width="49%">
  <img src="../../docs/screenshots/final-desktop.jpg" alt="星蝕の巨像が現れる" width="49%">
</p>

## 特徴

- **周回する武器。** 5 種類の武器があなたの周りを回り、触れたものを攻撃します。各武器は 8 レベルあり、触媒がそろうと進化します。
- **アイテムと宝箱。** ルーンの欠片で武器がレベルアップし、宝箱では新しい武器、レベル、強化、パッシブから 1 つを選べます。
- **3 つの章。** 学院の中庭、魔法の森、水晶の遺跡には、それぞれ独自のマップ、魔物、最終ボスがあります。
- **目標。** 矢印に従って外へ進み、星輝の祭壇を灯し、封印の宝庫を開け、エリートを倒して最終ボスに備えます。
- **ライバルの学生。** 約 8 人の AI 学生が同じルールで同じマップを動き回ります。武器同士はぶつかり合い、ダッシュでガードを破れます。
- **周回をまたぐ成長。** どのプレイでも星輝が手に入り、永続強化や 4 人の追加キャラクターの解放に使えます。
- **オンラインランキング。** 週間と全期間のランキングに記録が載ります。オフラインでも遊べ、記録は後で送信されます。

### 武器

| | 武器 | 戦い方 |
| --- | --- | --- |
| <img src="../../resources/sprites/weapons/star.png" width="36" alt=""> | 星刃 | 近くを速く回る小さな刃。最初の武器 |
| <img src="../../resources/sprites/weapons/bubble.png" width="36" alt=""> | 奥術法球 | 遠くをゆっくり回る大きな球。ダメージは低いがノックバックが強い |
| <img src="../../resources/sprites/weapons/yoyo.png" width="36" alt=""> | 回旋輪 | 軌道が伸び縮みし、輪状の帯を一掃する |
| <img src="../../resources/sprites/weapons/lolly.png" width="36" alt=""> | 魔導書 | 中距離を回る重い本。遅いが高ダメージ |
| <img src="../../resources/sprites/weapons/zap.png" width="36" alt=""> | 雷晶 | 最も近い敵に電撃を放ち、さらに連鎖する |

## プレイ

ブラウザで <https://orbit-academy.nsgo.games> からすぐに遊べます。`main` へのプッシュごとにビルドされます。デスクトップ版とモバイル版も同じコードから作られますが、まだパッケージは公開していません。

ゲームは 16 言語に対応しています。初回起動時はシステムまたはブラウザの言語に従い、「設定 → 言語」で変更できます。

## 操作

| | キーボード | ゲームコントローラー | タッチ | マウス |
| --- | --- | --- | --- | --- |
| 移動 | WASD または矢印キー | 左スティックまたは十字キー | 画面左側のフローティングジョイスティック | 左ボタンを押し続ける |
| ダッシュ | Space または Shift | 下ボタン | 右下のダッシュボタン | 右ボタン |
| 一時停止 | Esc または P | Start | 右上の一時停止ボタン | 右上の一時停止ボタン |
| 報酬を選ぶ | 1–3、または矢印キーと Enter | 十字キー、下ボタン | カードをタップ | カードをクリック |
| メニュー | 矢印キー、Enter または Space、Backspace | 十字キー、下ボタン、右ボタン | タップ | クリック |

## 開発

Go 1.27 が必要です（`go.mod` を参照）。NSGo とゲームツールはこのモジュールの Go ツールなので、クローン直後から `go tool nsgo` を使えます。プラットフォーム SDK は対象ごとに必要で、macOS と iOS には Xcode、Android には Android SDK が要ります。

```sh
go tool nsgo dev                      # run with hot reload on this desktop
go tool nsgo dev -target web          # or in the browser, or another target
go tool nsgo build -target web        # a web build in dist/
go tool nsgo check                    # vet
go tool nsgo test ./...               # the rules, the bots and the view, headless
go tool game check                    # screens, atlases and file references
```

コードの構成は [ARCHITECTURE.md](../../ARCHITECTURE.md)、設計の取り決めは [DESIGN.md](../../DESIGN.md) にあり、テストがコードとの一致を保ちます。作業ルールは [AGENTS.md](../../AGENTS.md)、ランキングサーバーのデプロイは [docs/deploy-server.md](../../docs/deploy-server.md) を参照してください。計画と不具合は [GitHub Issues](https://github.com/nsgo-dev/orbit-academy-game/issues) で管理しています。

## ライセンス

コードは MIT ライセンスです（[LICENSE](../../LICENSE)）。`resources/` と `assets/` の画像、アニメーション、音楽、効果音は CC BY 4.0 です（[LICENSE-ASSETS.md](../../LICENSE-ASSETS.md)）。これらは AI モデルで生成して後処理したもので、`resources/CREDITS.md` にそれぞれの作り方を記録しています。
