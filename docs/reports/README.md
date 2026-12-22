# 調査・計測レポート

ファイル名は `YYYY-MM-DD-内容.md`。テーマ別のフォルダに置き、追加・移動したらこの一覧も更新する。仕様（何を実現するか）は [docs/spec/](../spec/) を参照。

## 撮影の性能計測・改善 — `performance/`

| 日付 | 内容 |
| --- | --- |
| 2026-12-22 | [保存と画面反映の性能計測](performance/2026-12-22-save-and-display.md) |
| 2026-12-17 | [USB動的撮影の性能計測](performance/2026-12-17-capture-performance.md) |
| 2026-12-17 | [最適化後のUSB動的撮影計測](performance/2026-12-17-capture-performance-optimized.md) |
| 2026-12-17 | [Xperiaの描画解像度と保存完了時間](performance/2026-12-17-android-xperia-resolution.md) |
| 2026-12-17 | [Xperiaホーム画面の可逆圧縮比較](performance/2026-12-17-android-xperia-home-compression.md) |
| 2026-12-17 | [XperiaとMotorolaのUSB動的撮影比較](performance/2026-12-17-android-xperia-comparison.md) |
| 2026-12-17 | [XperiaのUSB・取得内訳・可逆圧縮](performance/2026-12-17-android-xperia-breakdown.md) |
| 2026-12-17 | [Xperia・縮小映像判定と元解像度保存の試験](performance/2026-12-17-android-scrcpy-hybrid.md)（[数値データ](performance/2026-12-17-android-scrcpy-hybrid.json)） |
| 2026-12-17 | [Android動的撮影の改善候補調査](performance/2026-12-17-android-improvement-audit.md) |
| 2026-12-17 | [Androidの1並列・2並列取得の比較](performance/2026-12-17-android-concurrency.md) |
| 2026-12-17 | [Androidの可逆圧縮・2並列取得の比較](performance/2026-12-17-android-compressed-concurrency.md) |
| 2026-12-17 | [Android可逆圧縮の保存完了時間と採用判断](performance/2026-12-17-android-compressed-capture.md) |
| 2026-12-17 | [Android取得時間の内訳と連続取得の調査](performance/2026-12-17-android-breakdown.md) |

## 外部依存の軽量化（ADB・go-ios） — `dependencies/`

| 日付 | 内容 |
| --- | --- |
| 2026-12-22 | [WindowsでADBサーバーを介さないUSB撮影の調査](dependencies/2026-12-22-windows-adb-usb.md) |
| 2026-12-22 | [ADBサーバーを介さないUSB単発撮影の調査](dependencies/2026-12-22-android-usb-direct.md) |
| 2026-12-22 | [AndroidのADBクライアントを直接呼び出す実験](dependencies/2026-12-22-android-adb-client.md) |
| 2026-12-22 | [iOSの撮影APIを直接呼び出す実験](dependencies/2026-12-22-ios-direct-capture.md) |
| 2026-12-22 | [AndroidのUSB直接接続による自動撮影の検証](dependencies/2026-12-22-android-direct-auto.md) |
| 2026-12-21 | [WindowsのiPhone接続依存の調査](dependencies/2026-12-21-windows-ios-dependencies.md) |

## 同じLAN内・無線での撮影 — `network/`

| 日付 | 内容 |
| --- | --- |
| 2026-12-21 | [ネットワーク経由の画面撮影の調査](network/2026-12-21-network-capture.md) |
| 2026-12-21 | [iOSのネットワーク撮影・詳細調査](network/2026-12-21-ios-network-capture.md) |

## 安定性の監査 — `stability/`

| 日付 | 内容 |
| --- | --- |
| 2026-12-22 | [安定性・性能と同一LAN撮影の現状監査](stability/2026-12-22-stability-network-audit.md) |

## 作業の引き継ぎ — `handoff/`

| 日付 | 内容 |
| --- | --- |
| 2026-12-22 | [OmniShot 作業引き継ぎ](handoff/2026-12-22-claude-code-handoff.md) |
