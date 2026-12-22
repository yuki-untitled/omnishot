# OmniShotのパッケージ化

[UI移行仕様](../spec/web-ui-migration.md)に基づく、Go＋Wails＋TypeScript版の手順です。

## 準備

Go 1.26以降、Node.js 24（npm）、デスクトップ描画に必要なCコンパイラを用意します。MacはXcode Command Line Tools、Windows x64はMinGW-w64のGCCを使用し、`go` と `gcc` をPATHに通してください。ビルドは対象OSと対象CPUの環境で行います。利用者にはGo・GCC・Python・Node.jsのインストールは不要です。WindowsではWebView2 Runtimeが必要です。MacではOSのWKWebViewを使います。

リポジトリ直下で依存を取得します。

```sh
go mod tidy
```

通常ビルドと正式版に `bin` ディレクトリや外部接続ツールは不要です。旧経路を調べるための `-with-adb` 付き開発ビルドでは、`tool-dependencies.json` の固定版adbとWindows用のadb DLLを取得し、アーカイブのSHA-256を検証してから `bin/mac` または `bin/win` に配置します。`frontend`のTypeScriptをコンパイルし、HTML・CSS・JavaScriptと案内を実行ファイルへ埋め込みます。Pythonパッケージは含めません。最新版の検索は通常ビルドでは行いません。

アプリアイコンの元画像は、1024pxの画像を含むルートの `myicon.icns` です。絵柄を更新するときは、同じ元画像からアプリ内表示用の64px画像 `assets/icon.png` も更新してください。[アプリアイコン仕様](../spec/native-window.md#アプリアイコン)

## 同梱ツールの更新

[同梱ツールの仕様](../spec/bundled-tools.md)に従います。リポジトリ直下で以下を実行すると、公式の最新安定版adbを両OS分取得し、版・取得元・SHA-256・ファイル対応を `tool-dependencies.json` に記録します。iPhoneの接続に使うGoライブラリの版は `go.mod` で管理します。

```sh
go run ./cmd/tooldeps update
go run ./cmd/tooldeps sync -platform all
```

更新コマンドは候補を作る操作です。差分を確認し、Mac arm64・IntelとWindows x64で端末検出、iPhone／Androidの手動・自動撮影2モード、停止・終了を確認してから配布に採用してください。現在の候補はadb 37.0.3です。更新後の実機確認は未実施です。

取得物は `.cache/tooldeps/<SHA-256>.zip` に保存します。adb同梱の開発ビルドはキャッシュも毎回ハッシュ検証します。欠落時は記録したURLから取得し、不一致・通信失敗・必須ファイル欠落時は停止します。GoogleのWindows用37.0.3の版指定URLは取得できなかったため、公式の `latest` URLと固定ハッシュを記録しています。URLの内容が更新された後は一致するキャッシュを使うか、更新コマンドで新しい候補を選びます。ハッシュを自動で書き換えることはありません。再ビルドを継続する環境ではキャッシュを保管してください。

オフラインで準備する場合は、事前に対象OSのキャッシュをそろえて実行します。

```sh
go run ./cmd/tooldeps sync -platform all -offline
go run ./cmd/package -with-adb -offline-tools
```

`-offline-tools` はツール取得のみをオフラインにします。Goモジュール、npmキャッシュ、ビルド環境も事前に用意してください。

## Mac

```sh
go run ./cmd/package
```

`dist/OmniShot.app` が生成されます。Apple SiliconとIntelは別々のMacでビルドします。

[Android直接接続](../spec/android-direct-connection.md#配布物)を検証するときは、同じアプリを別の出力先 `dist/no-adb/OmniShot.app` に作成できます。

```sh
go run ./cmd/package -without-adb
```

リリース用の版を埋め込む場合:

```sh
go run ./cmd/package -version v3.0.0
go run ./cmd/dmg -app dist/no-adb/OmniShot.app -output dist/OmniShot-v3.0.0-mac-arm64.dmg
```

[DMG配布仕様](../spec/mac-distribution.md)に従い、署名済みのアプリから読み取り専用DMGを生成します。Intel版のファイル名は `mac-x64` としてください。DMGは680×440ポイントの専用レイアウトで開きます。左のOmniShot.appを中央の矢印に沿って右のApplicationsへドラッグします。背景に日本語の案内を表示し、128ポイントのアイコンと13ポイントのラベルを使用します。背景はRetina用に2倍の解像度で生成します。DMG内のOmniShotとマウントしたディスクには、元の絵柄の四隅を透過した角丸アイコンを使用します。生成元のアプリを変更せず、配布用コピーのアイコンを変更してアドホック署名・厳密な検証を行います。コピー後にDMGを取り出し、アプリケーションフォルダから起動します。

アプリ全体にアドホック署名を付け、厳密な署名検証が成功した場合だけ生成を成功とします。これはApple Developer証明書による署名・公証ではなく、ダウンロード後の初回起動許可を保証しません。[署名不整合の修正仕様](../spec/bugs/LOCAL-051_Mac配布アプリの署名検証が失敗する.md)を参照してください。

## Windows x64

[Windows配布仕様](../spec/windows-distribution.md)に従い、インストーラーとポータブルZIPを作ります。MinGW-w64の`windres`をPATHに通し、Inno Setup 6.3以降を用意してください。`ISCC.exe`はPATHまたは標準の`Program Files (x86)\Inno Setup 6`／`Program Files\Inno Setup 6`から検出します。GitHubのWindowsランナーでは事前導入されたものを使用します。

PowerShellで実行します。

```powershell
go run ./cmd/package
# 版を埋め込む場合
go run ./cmd/package -version v3.0.0
```

開発ビルドは `dist`、リリース用の版を指定した場合は `dist/no-adb` に生成され、ファイル名に版が加わります。

- `OmniShot-windows-x64-setup.exe`: 通常利用向け。ユーザー別にインストールし、スタートメニューに登録します。管理者権限は不要です。Windowsの「インストールされているアプリ」からアンインストールできます。
- `OmniShot-windows-x64-portable.zip`: すべて展開して`OmniShot.exe`から起動します。exe・go-iosライブラリのライセンス・案内を含みます。スタートメニューへの登録は行いません。

`dist/OmniShot.exe`はビルドの中間成果物で、単体では配布しません。GUI用としてリンクし、アプリと子ツールのコンソールを非表示にします。exeにはアイコン・製品情報・実行権限とDPIのマニフェストを埋め込みます。アイコンの元画像を変更した場合は、GoとNode.jsを使える環境で`node packaging/windows/icon.mjs`を実行し、角丸・透過付きのICOを再生成してください。リソース用の一時オブジェクトはビルド終了時に削除します。

両形式ともWebView2 Runtimeが必要です。自動インストールは行いません。インストーラーには案内を表示し、ZIPにはREADMEを同梱します。書き出したPNG／ZIPと、`%APPDATA%\OmniShot`の接続情報はアンインストールでも残ります。ポータブル版も接続情報にはAppDataを使用します。

ADB非同梱の検証版は次のコマンドで作成できます。ビルドには `windres` が必要です。`bin` とInno Setupは不要です。

```powershell
go run ./cmd/package -without-adb
```

`dist/no-adb/OmniShot-windows-x64-no-adb-portable.zip` を展開して `OmniShot.exe` を起動します。AndroidのUSB直接接続には、端末のUSBデバッグとWindows側のWinUSB対応ADBドライバーが必要です。先に端末一覧と手動撮影を確認し、自動撮影（動的・静的）、USBを差し直した直後の手動撮影の順で確認します。ADBサーバーが起動中の環境では、ログに「Androidの接続方法: ADBサーバー」と表示されます。

`-with-adb` 付き開発ビルドの出力先は `dist/bundled-adb` です。同梱ツール記録も同じ場所に生成します。手動ビルドCIと正式版CIはADB非同梱です。MacのDMGにはアプリ・Applicationsリンクと、非表示の背景・Finder表示設定が入ります。

## 移行前のFyne版のビルド確認（2026-12-15）

macOS arm64で `go vet ./...`、`go test ./...`、`go run ./cmd/package -offline-tools` が成功しました。生成物は `dist/OmniShot.app` です。リンク時に `ignoring duplicate libraries: '-lobjc'` の警告が出ますが、ビルドは成功しています。

画面は940×600と1280×860のソフトウェア描画で確認済みです。USB接続のiPhoneではGo撮影処理の手動・動的自動撮影を確認済みですが、実ウィンドウ上のホバー・ドラッグ操作、Android実機、Windows x64・Intel Macの実動作は未確認です。

同日の[3環境CI](https://github.com/yuki-untitled/omnishot/actions/runs/49491448589)では、Mac arm64・Intel、Windows x64の全環境で静的検査・テスト・パッケージ生成が成功しました。実動作の確認状況は上記と区別します。

## DMGの確認（2026-12-17）

公開済みv2.0.0 Apple Silicon版にアドホック署名を付け直したアプリから、`cmd/dmg` で `dist/OmniShot-v2.0.0-mac-arm64.dmg` を生成しました。DMGの整合性検証、読み取り専用マウント、Applicationsリンクの参照先、マウント内と別フォルダへのコピー後の厳密な署名検証、実行ファイルのSHA-256一致を確認しました。署名不正とアプリ欠落では生成が失敗しました。`go vet ./cmd/package ./cmd/dmg` も成功しました。

専用レイアウトへの変更後もDMG生成・マウント内およびコピー後の署名検証・実行ファイルのSHA-256一致を確認しました。配布物からFinder設定を読み出し、680×440のウィンドウ、128ポイントのアイコン、13ポイントのラベル、左(180, 226)・右(500, 226)の配置、画像背景、通常表示が2項目であることを確認しました。背景は1360×824ピクセル・144dpiのTIFFで、文字と矢印の画像を目視確認しました。Finder上の最終表示は未確認です。

レイアウトは固定版のGoライブラリ `github.com/leaanthony/dmg` によって保存し、ビルド時のFinder操作やAppleScriptを要求しません。日本語の背景描画にはビルドするMacのヒラギノ角ゴシックW3を使用します。フォントファイルは配布物に含めません。

角丸アイコンへの変更後にDMGを再生成し、四隅の透過と絵柄を画像で確認しました。DMG内のアプリアイコンとボリュームアイコンは同一です。配布用アプリと生成元アプリの厳密な署名検証が成功し、両方の実行ファイルから署名を除いたSHA-256が一致しました。`go vet ./cmd/dmg` も成功しました。

Finder上のドラッグ操作とIntel版のDMG生成は未確認です。既存アプリを使ったパッケージ検証であり、起動・撮影の再確認ではありません。このDMGへの変更はGitHubに未公開です。既知のmacOS最低バージョンの制約は[起動問題の調査](../spec/bugs/LOCAL-051_Mac配布アプリの署名検証が失敗する.md#追加の調査事項)を参照してください。

## 配布前の確認

各OSと端末の組み合わせによる確認状況は[移行仕様](../spec/go-native-migration.md#状態)を参照してください。ビルド成功だけでは、実機確認済みとは扱いません。Mac arm64・Mac Intel・Windows x64それぞれで、iPhone／Androidの検出、自動撮影2モード、手動撮影、画像整理、PNG／ZIP保存、終了処理を [移行仕様の受入基準](../spec/go-native-migration.md#受入基準) に沿って確認してください。

手動ビルドは [.github/workflows/native.yml](../../.github/workflows/native.yml) の `Build` を実行します。Apple Silicon・Intel用のDMGと、Windows x64用のインストーラー・ポータブルZIPを成果物として取得できます。接続ツールと同梱ツール記録は含まれません。GitHub Releasesへの公開はリリース手順で行います。

両CIは `actions/setup-go` で `go.mod` に指定したGo環境を用意します。ランナーのGo事前導入には依存しません。

## リリース手順

### v2.2.3の確認記録（2026-12-21）

撮影・画像整理の常設説明と余白の削除、選択枚数とZIP保存対象の明示、操作時に処理案内行が増減する問題の修正を対象とする。[リリースノート](../releases/v2.2.3.md)に変更点と未確認項目を記載した。macOSで`go test ./...`、`go vet -tags production ./...`、TypeScriptの型チェックが成功した。実ウィンドウでの高さの比較・読み上げ、配布物でのUSB撮影とWindows・Intel Macの実動作は未確認。

[リリースCI](https://github.com/yuki-untitled/omnishot/actions/runs/50754765838)は3環境の検査・テスト・配布物生成に成功した。下書きから取得した両DMGの整合性、Applicationsリンク、コピー後の厳密な署名、版2.2.3とCPU形式を確認した。実行ファイルの最低OSはApple Silicon版がmacOS 26.0、Intel版が15.0。Windows ZIPの整合性、x64アプリ・起動案内・同梱ツール記録の格納と添付記録との一致を確認した。確認用アプリが起動中のため、配布版の起動・終了試験は実施していない。

### v2.2.2の確認記録（2026-12-21）

撮影の詳細・完了の重複表示の削除と、Windowsのadb／go-iosの固定保存先への変更を対象とする。[リリースノート](../releases/v2.2.2.md)に変更点と未確認項目を記載した。macOSで`go test ./...`、`go vet -tags production ./...`、TypeScriptの型チェックとビルドが成功した。Windowsのファイアウォールの再表示解消と配布物でのUSB撮影は未確認。

[リリースCI](https://github.com/yuki-untitled/omnishot/actions/runs/50743348485)は3環境の検査・テスト・配布物生成に成功した。下書きから取得した両DMGの整合性、Applicationsリンク、コピー後の厳密な署名、版2.2.2とCPU形式を確認した。実行ファイルの最低OSはApple Silicon版がmacOS 26.0、Intel版が15.0。Windows ZIPの整合性、x64アプリ・起動案内・同梱ツール記録の格納と添付記録との一致を確認した。Apple Silicon版は5秒間の起動継続と終了シグナル後の終了コード0を確認した。実画面の操作・USB撮影、Intel Mac・Windowsの実動作は未確認。

### v2.2.1の確認記録（2026-12-21）

撮影の判定状態と直近の保存成功の分離表示、Windows用アイコンの角丸化を対象とする。[リリースノート](../releases/v2.2.1.md)に変更点と未確認項目を記載した。Windowsのadb／go-iosのネットワークアクセス許可の問題は未修正。[リリースCI](https://github.com/yuki-untitled/omnishot/actions/runs/50739945173)は3環境の検査・テスト・配布物生成に成功した。下書きから取得した両DMGの整合性、Applicationsリンク、コピー後の厳密な署名、版2.2.1とCPU形式を確認した。実行ファイルの最低OSはApple Silicon版がmacOS 26.0、Intel版が15.0。Windows ZIPの整合性、x64アプリ・起動案内・同梱ツール記録の格納と添付記録との一致を確認した。Apple Silicon版は5秒間の起動継続と終了シグナル後の終了コード0を確認した。実画面の操作・USB撮影、Intel Mac・Windowsの実動作は未確認。

### v2.2.0の確認記録（2026-12-21）

WindowsのインストーラーとポータブルZIP、画像削除の修正、Appleデバイスの導入案内、操作パネルとログの配置・折りたたみ、UIと内部構成の整理を対象とする。[リリースノート](../releases/v2.2.0.md)に配布形式と未確認項目を記載した。macOSで`go test ./...`、`go vet -tags production ./...`、TypeScriptの型チェックとビルド、ワークフローのYAML・WindowsマニフェストのXML・アイコン生成スクリプトの構文確認が成功した。USB実機テストは実行していない。[リリースCI](https://github.com/yuki-untitled/omnishot/actions/runs/50725377003)は3環境の検査・テスト・配布物生成に成功した。下書きから取得した両DMGの整合性、Applicationsリンク、コピー後の厳密な署名、版2.2.0とCPU形式を確認した。実行ファイルの最低OSはApple Silicon版がmacOS 26.0、Intel版が15.0。WindowsポータブルZIPの整合性、x64アプリ・起動案内・同梱ツール記録の格納と添付記録との一致を確認した。今回の配布物の起動・実画面操作・USB撮影と、Windowsの導入・更新・削除は未確認。

### v2.1.0の確認記録（2026-12-17）

[リリースCI](https://github.com/yuki-untitled/omnishot/actions/runs/50005385457)はMac arm64・Intel・Windows x64の検査、テスト、配布物生成に成功した。GitHubの下書きから取得したApple Silicon版DMGの整合性、Applicationsリンク、コピー後の厳密な署名、版2.1.0、arm64形式を確認した。実行ファイルの最低OSはmacOS 26.0。macOS 27.3で起動が継続し、終了シグナル後は終了コード0だった。実画面の操作、赤い閉じるボタン、Intel・Windowsの実動作は未確認。

公開直前の`TestLiveUSB`（手動・連続取得・動的撮影と停止の選択実行）は接続端末0台により開始条件で失敗した。過去の開発版の実機結果と区別する。scrcpyの縮小判定方式は製品へ採用していない。

### 実行順序

1. 未確認のOS・実機の組み合わせを確認し、`docs/releases/vX.Y.Z.md` に変更点と未確認項目を記載します。
2. リリース対象のコミットに `vX.Y.Z` タグを付けてPushします。
3. [.github/workflows/release.yml](../../.github/workflows/release.yml) がGoアプリをビルドし、タグと同じ版を埋め込みます。Mac arm64・IntelのDMG、Windows x64のインストーラーとポータブルZIPをGitHub Releasesの下書きに添付します。Windowsの単体exeは添付しません。
4. 下書きから配布物をダウンロードして起動・撮影・画像整理・終了を確認し、内容を確認して公開します。Apple Developer証明書による署名・公証は自動実行しません。

手動ビルドは `dev` とし、リリース作成・公開・タグ作成は行いません。

## 保存場所と版

画像・表示名・撮影情報は起動ごとの一時領域に置き、正常終了時に削除します。adb同梱の開発ビルドでは、Macの展開したツールも同じ扱いです。Windowsの同梱接続ツールは`%LOCALAPPDATA%\OmniShot\tools`に保持し、同じ同梱内容の再起動で実行パスを変えません。終了時はアプリが所有する接続を閉じます。書き出したPNG／ZIPは残ります。強制終了やクラッシュ時の一時領域の削除は保証しません。


版を指定しない開発ビルドは `dev` とし、更新確認を行いません。`-version vX.Y.Z` を指定したビルドではGitHub Releasesの新しい版を通知します。公開先は従来と同じGitHub Releasesです。

## TypeScript UIへの切替（2026-12-17）

`cmd/package`は`frontend`で`npm ci`と`npm run build`を行い、`production`タグ付きでGo実行ファイルを生成します。開発方法は[開発手順](development.md)を参照してください。旧Fyne版の実機・描画確認は新UIの確認結果には含めません。

実機確認用のクロスビルドなどで `go build` を直接実行する場合も、その直前に同じソースツリーの `frontend` で `npm run build` を実行してください。古い画面を埋め込むと、撮影が完了しても一覧の差分が反映されない場合があります。

macOS 27.3・Apple Siliconで新UIの`dist/OmniShot.app`と`dist/OmniShot-webui-preview-mac-arm64.dmg`を生成しました。アプリの署名検証、実行ファイルの起動継続、終了シグナル後の本体・専用WebKit・一時フォルダの消滅、DMGの整合性・読み取り専用マウント・Applicationsリンク・コピー後の署名を確認しました。Macのリンク不足は`UniformTypeIdentifiers`を追加して修正しました。

実ウィンドウの見た目と操作、赤い閉じるボタンは未確認です。USB実機テストは初回の端末検出0台で失敗し、iPhone接続後の再実行で手動撮影・動的自動撮影・停止が成功しました。DMGからコピーしたアプリの実行継続と終了シグナル後のadb・go-iosトンネルの消滅も確認しました。起動時のmacOSサンドボックス拡張警告について、画面・保存操作への影響確認を残します。待機時メモリの参考測定と残りの受入確認は[Web UI移行仕様](../spec/web-ui-migration.md#実装と確認の状態2026-12-17)に記録しています。新しいDMGは開発版の検証用で、リリース・公開していません。
