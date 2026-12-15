# OmniShotのパッケージ化

[移行仕様](../spec/go-native-migration.md) に基づく、WebViewを使用しないGo＋Fyne版の手順です。開発・配布ともGoアプリのみを対象とします。

## 準備

Go 1.24以降と、Fyneのデスクトップ描画に必要なCコンパイラを用意します。MacはXcode Command Line Tools、Windows x64はMinGW-w64のGCCを使用し、`go` と `gcc` をPATHに通してください。ビルドは対象OSと対象CPUの環境で行います。Go版の利用者にはGo・GCC・Pythonのインストールは不要です。

リポジトリ直下で依存を取得します。

```sh
go mod tidy
```

パッケージ化時に `tool-dependencies.json` の固定版adb・go-ios・DLLを取得し、アーカイブのSHA-256を検証してから `bin/mac` または `bin/win` に配置し、アプリアイコンとともに埋め込みます。`templates`・Web用CSS/JS・Pythonパッケージは含めません。最新版の検索は通常ビルドでは行いません。

## 同梱ツールの更新

[同梱ツールの仕様](../spec/bundled-tools.md)に従います。リポジトリ直下で以下を実行すると、公式の最新安定版adbと最新正式リリースのgo-iosを両OS分取得し、版・取得元・SHA-256・ファイル対応を `tool-dependencies.json` に記録します。wintunは0.14.1に固定しています。

```sh
go run ./cmd/tooldeps update
go run ./cmd/tooldeps sync -platform all
```

更新コマンドは候補を作る操作です。差分を確認し、Mac arm64・IntelとWindows x64で端末検出、iPhone／Androidの手動・自動撮影2モード、停止・終了を確認してから配布に採用してください。現在の候補はadb 37.0.3、go-ios v1.3.2、wintun 0.14.1で、更新後の実機確認は未実施です。

取得物は `.cache/tooldeps/<SHA-256>.zip` に保存します。通常ビルドはキャッシュも毎回ハッシュ検証します。欠落時は記録したURLから取得し、不一致・通信失敗・必須ファイル欠落時は停止します。GoogleのWindows用37.0.3の版指定URLは取得できなかったため、公式の `latest` URLと固定ハッシュを記録しています。URLの内容が更新された後は一致するキャッシュを使うか、更新コマンドで新しい候補を選びます。ハッシュを自動で書き換えることはありません。再ビルドを継続する環境ではキャッシュを保管してください。

オフラインで準備する場合は、事前に対象OSのキャッシュをそろえて実行します。

```sh
go run ./cmd/tooldeps sync -platform all -offline
go run ./cmd/package -offline-tools
```

`-offline-tools` はツール取得のみをオフラインにします。Goモジュールとビルド環境も事前に用意してください。

## Mac

```sh
go run ./cmd/package
```

`dist/OmniShot.app` が生成されます。Apple SiliconとIntelは別々のMacでビルドします。

リリース用の版を埋め込む場合:

```sh
go run ./cmd/package -version v1.0.0
ditto -c -k --keepParent dist/OmniShot.app OmniShot-mac.zip
```

Appleの署名・公証はこの手順に含まれません。

## Windows x64

PowerShellで実行します。

```powershell
go run ./cmd/package
# 版を埋め込む場合
go run ./cmd/package -version v1.0.0
```

`dist/OmniShot.exe` が生成されます。GUI用としてリンクし、アプリと子ツールのコンソールを非表示にします。ウィンドウには既存のアイコンを表示しますが、exeファイル自体のアイコンリソースはまだ付与していません。

両OSとも `dist/tool-dependencies.json` を生成します。配布・保管時はアプリとこの記録をセットにしてください。MacのZIP作成コマンドはアプリのみを格納するため、記録は別添します。CIでは記録も成果物に添付します。

## 今回のビルド確認（2026-12-15）

macOS arm64で `go vet ./...`、`go test ./...`、`go run ./cmd/package -offline-tools` が成功しました。生成物は `dist/OmniShot.app` です。リンク時に `ignoring duplicate libraries: '-lobjc'` の警告が出ますが、ビルドは成功しています。

画面は940×600と1280×860のソフトウェア描画で確認済みです。USB接続のiPhoneではGo撮影処理の手動・動的自動撮影を確認済みですが、実ウィンドウ上のホバー・ドラッグ操作、Android実機、Windows x64・Intel Macの実動作は未確認です。

同日の[3環境CI](https://github.com/yuki-untitled/omnishot/actions/runs/49491448589)では、Mac arm64・Intel、Windows x64の全環境で静的検査・テスト・パッケージ生成が成功しました。実動作の確認状況は上記と区別します。

## 配布前の確認

各OSと端末の組み合わせによる確認状況は[移行仕様](../spec/go-native-migration.md#状態)を参照してください。ビルド成功だけでは、実機確認済みとは扱いません。Mac arm64・Mac Intel・Windows x64それぞれで、iPhone／Androidの検出、自動撮影2モード、手動撮影、画像整理、PNG／ZIP保存、終了処理を [移行仕様の受入基準](../spec/go-native-migration.md#受入基準) に沿って確認してください。

手動ビルドは [.github/workflows/native.yml](../../.github/workflows/native.yml) の `Build` を実行します。3環境のアプリと同梱ツールの記録を成果物に添付し、公開は行いません。

両CIは `actions/setup-go` で `go.mod` に指定したGo環境を用意します。ランナーのGo事前導入には依存しません。

## リリース手順

1. 未確認のOS・実機の組み合わせを確認し、`docs/releases/vX.Y.Z.md` に変更点と未確認項目を記載します。
2. リリース対象のコミットに `vX.Y.Z` タグを付けてPushします。
3. [.github/workflows/release.yml](../../.github/workflows/release.yml) がGoアプリをビルドし、タグと同じ版を埋め込みます。Mac arm64・IntelのZIP、Windows x64のexe、各ビルドの同梱ツール記録をGitHub Releasesの下書きに添付します。
4. 下書きから配布物をダウンロードして起動・撮影・画像整理・終了を確認し、内容を確認して公開します。署名・公証は自動実行しません。

手動ビルドは `dev` とし、リリース作成・公開・タグ作成は行いません。

## 保存場所と版

画像・表示名・撮影情報・展開したツールは起動ごとの一時領域に置き、正常終了時に削除します。書き出したPNG／ZIPは残ります。強制終了やクラッシュ時の一時領域の削除は保証しません。

go-iosの識別情報はMacでは `~/Library/Application Support/OmniShot`、Windowsでは `%APPDATA%\OmniShot` に保存し、終了時に削除しません。

版を指定しない開発ビルドは `dev` とし、更新確認を行いません。`-version vX.Y.Z` を指定したビルドではGitHub Releasesの新しい版を通知します。公開先は従来と同じGitHub Releasesです。
