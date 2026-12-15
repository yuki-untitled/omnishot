# 📱 OmniShot

OmniShot は、iOS および Android 端末の画面変化を検知し、自動でスクリーンショットをキャプチャ・保存するマルチプラットフォーム対応のデスクトップアプリケーションです。スマートフォンの操作マニュアル作成や、アプリのエビデンス自動採取に最適です。

## アプリ構成

OmniShotはGo＋Fyneで構築したデスクトップアプリです。画面を含めてGoで実装し、Python・WebView・ローカルWebサーバーは使用しません。adb・go-iosを同梱します。

Mac Apple SiliconとUSB接続のiPhoneでは撮影処理を確認済みです。Android実機・Windows・Intel Mac、および配布物による全項目の受入確認は未完了です。v2.0.0以降の配布ビルドはGoアプリです。Mac 2環境とWindows x64でCIの検査・テスト・パッケージ生成を確認しています。

- [開発手順](docs/guides/development.md)
- [ビルド・リリース手順](docs/guides/build.md)
- [同梱するadb・go-iosの更新と固定](docs/spec/bundled-tools.md)
- [移行範囲と確認状況](docs/spec/go-native-migration.md)

## ✨ 主な機能

* **クロスプラットフォーム対応:** Mac（Apple Silicon・Intel）および Windows 環境に対応（Intel の Mac と Windows は実機未確認）。配布版は [GitHub Releases](https://github.com/yuki-untitled/omnishot/releases) からダウンロードできます。
* **マルチOSキャプチャ:** 1つのアプリで iPhone (iOS) と Android 両方の画面キャプチャが可能。
* **2つの自動撮影モード:** 静的モード／動的モードで、画面の変化や静止を検知して自動撮影。
* **手動撮影:** 自動検知に加えて、任意のタイミングでシャッターを切ることも可能。
* **ギャラリー:** 撮影した画像の確認・整理（アプリ内に表示）。
* **撮影セッションのグルーピング:** 撮影の開始〜停止を1セッションとしてギャラリー上で区切り表示。セッション名の変更、セッション単位の全選択・削除、セッション単位の ZIP ダウンロード（ファイル名に連番）、セッション内のドラッグ＆ドロップでの並べ替えができる。
* **撮影情報の記録:** 画像ごとに撮影日時・端末名・OS・解像度・撮影の種類（自動／手動）を記録し、画像を開いたとき（プレビュー）に表示。
* **アップデート通知:** 起動時に新しい版が公開されていれば、画面上部で知らせる（更新は手動）。
* **表示名の編集:** ギャラリー上で任意の表示名に変更可能。終了まで保存される。

詳細な機能仕様は以下を参照してください。

* [docs/spec/screenshot-capture.md](docs/spec/screenshot-capture.md) — 自動スクリーンショットキャプチャ
* [docs/spec/device-selection.md](docs/spec/device-selection.md) — 撮影端末の選択
* [docs/spec/manual-capture.md](docs/spec/manual-capture.md) — 手動撮影
* [docs/spec/gallery.md](docs/spec/gallery.md) — ギャラリー・表示名編集
* [docs/spec/session-grouping.md](docs/spec/session-grouping.md) — 撮影セッションのグルーピング
* [docs/spec/capture-metadata.md](docs/spec/capture-metadata.md) — 撮影情報（メタデータ）
* [docs/spec/update-notification.md](docs/spec/update-notification.md) — アップデート通知
* [docs/spec/native-window.md](docs/spec/native-window.md) — ネイティブウィンドウ化
* [docs/spec/setup-guide.md](docs/spec/setup-guide.md) — 接続確認と準備の手順

## 📚 ドキュメント

* [docs/guides/development.md](docs/guides/development.md) — プロジェクト構造・開発環境での実行方法
* [docs/guides/build.md](docs/guides/build.md) — Mac / Windows 向けパッケージ化（ビルド）・リリース手順

## ⚖️ 免責事項 / ライセンス
本アプリケーションに含まれる `adb` および `go-ios` バイナリの著作権は、それぞれのオープンソースプロジェクトのライセンスに準拠します。
