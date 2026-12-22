# OmniShot 作業引き継ぎ — 2026-12-22

## 目的と現在地

OmniShotの撮影を軽量化し、USBの切断・再接続時にも安定して動かす。利用者は、iOSとAndroidの外部依存を軽くできた段階でv3.0.0の公開を希望している。直近の優先はAndroid。ADBをOmniShotの撮影用途に絞り、将来的に同梱の実行ファイルも外せるか検討している。同じLAN上での撮影は別の検証課題として残っている。

| 対象 | 実機で確認済み | 製品化に向けて残る範囲 |
| --- | --- | --- |
| Android | macOSとUSB接続のAndroid 14で、端末一覧・選択端末のOS情報・停止中の手動PNG撮影をGo標準ライブラリで直接要求。起動済みのローカルADBサーバーを使い、操作ごとの `adb` 起動なしで10/10回保存。端末未接続と開始前のキャンセルでは保存なし。画像受信中のキャンセルは模擬接続で確認。Windows x64ビルド成功。 | この試作経路での自動撮影、USB抜き差し、Windows実機。サーバーの起動、USB接続、認証、再接続は既存ADBが担当しているので、現状は `adb` 本体の同梱が必要。 |
| iOS | macOSとUSB接続の信頼済みiPhone（iOS 27.3.1）で、go-ios v1.3.2のGoライブラリを使い、撮影ごとにトンネルを開閉。共有エージェントの参照先を無効にし、撮影用CLIを置かず、停止中の手動PNG撮影10/10回成功。エラー、撮影要求中のキャンセル、直後の再撮影も確認。Windows x64ビルド成功。 | この試作経路での抜き差し直後の初回撮影、端末再起動後の初回準備、接続確立中のキャンセル、Windows実機、自動撮影。go-iosライブラリは試作に組み込んでいる。 |

iOSのUSB再検出から1.24秒で保存した実績は、**既存の共有エージェント**のトンネル登録を待つ別経路での結果。AndroidのUSB抜き差しも、前の画像取得専用試作で確認した結果。上表の新しい両経路にそのまま適用しない。

## 作業場所と再現方法

- 作業ディレクトリは `/Users/tome/projects/github/omnishot`。先に `git status --short` を確認する。安定化作業の未コミット差分が仕様、Go、フロントエンドに複数ある。[検証記録](../stability/2026-12-22-stability-network-audit.md) も引き継ぎ作成時点では未追跡。既存の変更を戻さず、差分を確認してから編集する。
- Android試作は `build/experiments/android-manual-usb/`。通信処理は `direct.go`、模擬試験は `direct_test.go`、実機試験は `live_test.go`。既存の製品コードに対して `overlay.json` を使う。通常のAndroid経路は従来どおり。
- iOS試作は `build/experiments/ios-manual-usb/`。通信処理は `direct.go`、実機試験は `bench_test.go`、SSDや別マシンへの再配置時は `overlay.json` の絶対パスを更新する。iOS用の依存は `probe.mod` と `probe.sum` に分離してある。
- 両方の試作ディレクトリはGitの除外対象。同じ作業ディレクトリではそのまま使える。別チェックアウトや別マシンで引き継ぐ場合は、Goソース・オーバーレイ・iOS用モジュール定義を別途移す。テストバイナリや端末情報を含みうるログは移管に不要。

リポジトリルートからの再実行例。Androidは稼働中のローカルADBサーバーとUSBデバッグ許可済みの端末1台、iOSは信頼済みで開発者モード設定済みのUSB端末を使う。実機テストには撮影環境からローカルサービスへのアクセスが必要。

```sh
android_probe="$PWD/build/experiments/android-manual-usb"
go test -overlay="$android_probe/overlay.json" ./internal/device -run '^TestAndroidDirectCancelsPartialImage$'
OMNISHOT_TEST_ANDROID_DIRECT=1 go test -overlay="$android_probe/overlay.json" ./internal/capture -run '^TestAndroidDirectManualUSB$' -count=1 -v

ios_probe="$PWD/build/experiments/ios-manual-usb"
OMNISHOT_TEST_OWN_TUNNEL=1 go test -mod=mod -modfile="$ios_probe/probe.mod" -overlay="$ios_probe/overlay.json" ./internal/capture -run '^TestIOSManualWithOwnedTunnel$' -count=1 -v
```

## 次に進める順序

1. **Androidの自動撮影を直接接続で検証する。** 既定のgzip、無圧縮、PNGへの切り替えと既存の2並列取得を維持し、初回フレーム、到着間隔、停止、実際のUSB抜き差し後の復旧を現行CLIと比較する。現在のAndroid試作は端末一覧・OS情報・手動PNGの3用途に限定されている。
2. **AndroidでADBサーバーを介さないUSB単発撮影の成立を調べる。** まず、許可済み端末からPNGを1枚取得するところまで。USBの検出、既存の認証手順との互換性、macOSとWindowsでのデバイス接続、既存ADBとの共存条件を確認する。共有ADBサーバーを操作する試験や実際の抜き差しは、利用者とタイミングを合わせる。
3. **iOSのプロセス内トンネルを再接続と自動撮影で確認する。** USB再検出後の最初の1枚が共有エージェント・CLIに頼らず保存できることを確認する。その後、連続取得とWindows実機を検証し、go-iosモジュールが要求するGoのバージョンと現行ビルド要件を照合する。
4. **採用判断後に配布構成を更新する。** macOS・Windowsで端末選択、手動撮影、自動撮影、切断復旧を確認し、使わなくなった配布ファイルとその取得設定を整理する。両OSの実機確認と依存軽量化の範囲がそろった時点でv3.0.0の公開を判断する。

## 参照と運用

- [安定化・撮影検証の記録](../stability/2026-12-22-stability-network-audit.md)
- [撮影性能の仕様](../../spec/capture-performance.md)
- [自動撮影の仕様](../../spec/screenshot-capture.md)・[手動撮影の仕様](../../spec/manual-capture.md)・[端末選択の仕様](../../spec/device-selection.md)
- [WindowsのiOS依存の記録](../dependencies/2026-12-21-windows-ios-dependencies.md)・[ビルドガイド](../../guides/build.md)
- 仕様を読んでからコードを編集し、変更時は対応する仕様を更新してコードに仕様へのリンクを残す。仕様が曖昧な場合は先に利用者へ確認する。日本語で進め、コミット・push・PR作成・公開は明示依頼がある場合に行う。
