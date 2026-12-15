# OmniShotの開発

[移行仕様](../spec/go-native-migration.md) に従い、Go＋FyneでGUIと処理を実装します。Python実装と旧Web画面は撤去し、Goアプリのみを保守します。

## 構成

| 場所 | 役割 |
| --- | --- |
| `cmd/omnishot` | 起動・終了、一時領域の管理 |
| `internal/ui` | メイン画面、ギャラリー、プレビュー、接続確認、使い方 |
| `internal/capture` | 自動／手動撮影、画像比較、撮影判定 |
| `internal/device` | USB端末検出、adb・go-iosの実行、画面受信 |
| `internal/library` | PNG・撮影情報、セッション、順序、ZIP |
| `internal/update` | リリースの確認 |
| `tools*.go`、`bin` | OS別の外部ツール埋め込みと展開 |
| `assets` | アプリ用アイコン |
| `cmd/package` | Macの.appとWindowsの.exeの生成 |
| `cmd/tooldeps`、`internal/tooldeps` | 同梱ツールの更新候補作成・固定版の取得とハッシュ検証 |
| `tool-dependencies.json` | 同梱ツールの版・取得元・SHA-256 |

## 起動

対象はMacとWindowsです。GoとCコンパイラの準備は [ビルド手順](build.md#準備) を参照してください。

```sh
go mod tidy
go run ./cmd/tooldeps sync
go run ./cmd/omnishot
```

Fyneのウィンドウを開きます。画面用のHTTPサーバーやWebViewは起動しません。iOS自動撮影時だけgo-iosの画面ストリーム（localhost:3333）を使用します。他のプロセスが3333番ポートを使用中の場合はエラーを表示します。

`go run ./cmd/omnishot` は配置済みの `bin` を埋め込みます。版を更新した後は `sync` を実行してください。配布用の `cmd/package` は固定版の準備を自動実行します。更新コマンドとオフライン利用は[ビルド手順](build.md#同梱ツールの更新)を参照してください。

## 確認

```sh
gofmt -l assets cmd internal tools*.go
go vet ./...
```

撮影判定を変更した場合は、端末を使わない画像列の回帰確認を実行できます。

```sh
go test ./internal/capture
```

比較基準・静止回数・重複フレーム・撮影直後の変化・画像サイズ変更・モード切替・再接続時の判定状態・撮影中の設定反映・静的モードの待機と停止を確認します。USB通信やGUIの動作確認は別途必要です。

画面を変更した場合は、端末や実ウィンドウを使わない表示確認を実行できます。

```sh
go test ./internal/ui -run TestGalleryStatesAndLayout
# 任意の出力先へ描画画像も保存する場合
OMNISHOT_UI_SNAPSHOTS=/tmp/omnishot-ui go test ./internal/ui -run TestGalleryStatesAndLayout -count=1
```

940×600と1280×860の配置、一覧の描画、選択・絞り込み・空状態、一括操作の有効無効を確認します。描画画像はFyneのソフトウェア描画であり、OS上の実ウィンドウの操作確認とは区別します。

USB実機を使う撮影経路の確認は、端末を1台だけ接続して明示的に実行します。

```sh
OMNISHOT_LIVE_USB=1 go test ./internal/capture -run '^TestLiveUSB$' -v -count=1
```

この確認は実機の画面を撮影し、保存済みのiOS接続設定を利用します。端末のロックを解除し、開発者モードと接続の信頼を許可した状態で、動的モードの確認中は20秒間、画面を静止させてください。停止中の手動撮影、PNGと撮影情報、連続フレームの受信、動的モードの自動保存、撮影中の手動追加、停止を確認します。画像と展開した実行ファイルはテスト用の一時領域に保存し、終了時に削除します。環境変数を指定しない通常のテストではスキップします。静的モードの実画面変化や実ウィンドウの操作は、この確認には含みません。

実機の確認項目は [移行仕様の受入基準](../spec/go-native-migration.md#受入基準) を参照してください。端末を使わない回帰確認は `go test ./...` で実行します。実機確認は環境変数を指定した場合のみ行います。
