# iOSのネットワーク撮影・詳細調査（2026-12-21）

## 結論

iPhoneのネットワーク撮影は実現候補がある。現行OmniShotのUSB限定フィルターを外すだけでは対応できない。

最初の実証には、このMacに導入済みのApple公式 `devicectl` を推奨する。PNG取得コマンドの存在をローカルで確認した。Appleの無線開発接続と組み合わせ、USBを外して実際に撮れるかを次に確認する。無線での撮影成功・速度・対応iOS範囲は今回未確認。

ただし、Xcodeに依存するMac向けの経路なので、そのままWindowsを含む一般配布の標準方式にはできない。配布版の候補としては、go-iosの別接続経路と、ネットワーク撮影を案内しているpymobiledevice3を比較する。

## 調査範囲と証拠

- OmniShotの端末選択仕様、端末列挙、手動撮影、自動撮影のコードを読んだ。
- 同梱版と同じgo-ios `v1.3.2` の公開ソースを取得して読んだ。
- Apple、Flutter、pymobiledevice3の公開資料を確認した。pymobiledevice3は調査時点のmaster資料であり、特定の配布バージョンの動作保証ではない。
- このMacで `xcodebuild -version`、`xcrun devicectl --version`、スクリーンショット・録画コマンドのヘルプを実行した。
- 端末の設定変更、ペアリング、無線撮影、速度測定、追加ツールのインストールは行っていない。製品コード・仕様・依存関係は変更していない。

## 候補の比較

| 経路 | 確認できたこと | 残る課題 | 用途の判断 |
|---|---|---|---|
| Apple devicectl | このMacにPNG取得コマンドあり。Appleはペアリング後の無線開発接続を案内 | 無線での取得成功、対応iOS、取得時間、Xcode依存 | Macで最初に実証する候補 |
| go-ios v1.3.2 | 外部RSD接続情報を受け取る撮影経路あり | 自動トンネルはNetworkを除外。端末列挙にも依存 | Go中心の配布構成を維持するための調査候補 |
| pymobiledevice3 | Wi-Fi接続とネットワーク経由のスクリーンショットの手順あり | 実機互換性、連続動作、Python依存、配布条件 | 比較用の検証候補 |
| idevicescreenshot | [マニュアル](https://github.com/libimobiledevice/libimobiledevice/blob/master/docs/idevicescreenshot.1)に `--network` オプションあり | 最近のiOSの開発サービスへの対応 | 今回は優先しない |

## Apple公式コマンド

ローカルで確認した環境:

```text
Xcode 27.3
Build version 27C47
devicectl 699.4
```

`xcrun devicectl device capture screenshot --help` は、次の形式を案内している。

```sh
xcrun devicectl device capture screenshot \
  --device <端末の識別子> \
  --destination /tmp/omnishot-wifi-test.png \
  --timeout 30
```

保存形式はPNG。端末の識別子にはUDIDやDNS名などを指定できる。ただしDNS名を指定できることだけで、無線撮影成功を証明したことにはならない。解像度・色・向きも実画像で確認する。

[Appleの無線開発接続資料](https://help.apple.com/xcode/mac/current/en.lproj/dev3e2f4ee6d.html)は、ペアリング後に同じネットワークの端末へBonjourまたはIPアドレスで接続する手順を案内する。[FlutterでもXcode 27のスクリーンショット取得にdevicectlを採用した変更](https://github.com/flutter/flutter/pull/189091)がマージされている。これらは候補選定の根拠であり、このMacと手元のiPhoneでの無線取得結果ではない。

このコマンドをGoから起動する構成なら、Pythonを製品に戻す必要はない。一方、利用者のMacに対応するXcode環境があることが前提になる。Xcode依存ツールをOmniShotへ単純に同梱できるとは仮定しない。

録画コマンドも存在するが、ヘルプで確認できる出力はMP4、コーデックはH.264またはHEVC。既存の静止判定へ渡せるリアルタイム画像APIがあるとまでは確認できていない。単発PNG取得と動的モードの置き換えは別に評価する。

## go-iosで詰まる場所

同梱版は `tool-dependencies.json` の `v1.3.2`。次の3段階を分ける必要がある。

1. **端末を見つける**: OmniShotの `internal/device/devices.go` はUSB接続のみを選択対象にする。[端末選択仕様](../../spec/device-selection.md)にも明記されている。
2. **撮影サービスに到達する接続を用意する**: go-iosの [tunnel_api.go](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/tunnel/tunnel_api.go) の `shouldSkipDevice` は `ConnectionType == "Network"` を除外する。現在の自動トンネル経路では無線端末を扱えない。
3. **画像を取得する**: [Instrumentsの撮影処理](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/instruments/screenshot.go)には画像取得機能があるが、接続できて初めて利用できる。

`ios tunnel start --address=<iPhoneのLANアドレス>` を渡せば無線用トンネルになる、とは言えない。[cmd_tunnel.go](https://github.com/danielpaulus/go-ios/blob/v1.3.2/cmd_tunnel.go) はトンネル開始時にこのアドレスを接続先として渡していない。

一方、[cli_device_resolution.go](https://github.com/danielpaulus/go-ios/blob/v1.3.2/cli_device_resolution.go)には `--address` と `--rsd-port` を使う経路がある。これは既に接続可能なRSDのアドレス・ポートを使うもので、iPhoneの通常のWi-Fiアドレスだけを指定する操作とは異なる。さらに、先に `ios.GetDevice`、その後も [GetDeviceWithAddress](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/utils.go) でusbmuxdの端末一覧を参照する。

したがって「外部で用意した到達可能なRSDをgo-iosに渡す」経路は検証候補だが、無線端末の列挙と既存エージェントの動作を含めた確認が必要。現行CLIだけでUSBなしの撮影に成功するとはまだ判断しない。

現在の `screenshot --stream --port=3333` は、PC側でMJPEGを配信する処理。これを指定してもiPhoneとPCの接続がWi-Fiに変わるわけではない。上流実装は取得したPNGをJPEG品質80へ変換するため、単発PNGと連続画像の画質も区別する。

## pymobiledevice3で確認できた別経路

[公式トンネルガイド](https://github.com/doronz88/pymobiledevice3/blob/master/docs/guides/ios17-tunnels.md)には、Wi-Fi接続の有効化、Wi-Fi用トンネル、ネットワーク経由の `developer dvt screenshot` が案内されている。単に「無線で端末を列挙できる」という説明より強い、撮影候補の根拠がある。

ただし、USB用の自動接続とWi-Fi用経路を混同しない。別プロセスのgo-iosから利用する場合、pymobiledevice3のプロセス内だけで使えるトンネルのアドレスを渡しても到達できない。共有する場合はOSから到達できる接続か、中継機構の確認が要る。

同ツールはPython製。OmniShotをGo中心で配布する現在の方針を維持し、まずは比較検証用の候補とする。製品へ採用する場合は依存関係とライセンスを別に確認する。今回インストールはしていない。

Windowsではホスト側のApple接続サービスも検証条件に含める。同じツール名・同じiOSでも、Macでの成功をWindowsへ一般化しない。

## 次の実機検証

最初はMacとiPhoneを同じLANに置き、既存の信頼・ペアリング状態を確認する。初期準備後はUSBを物理的に抜き、ネットワーク接続であることを確認してから取得する。USB接続中の成功だけで無線対応と判定しない。

1. devicectlで無線端末を検出できるか確認し、単発PNGを取得する。
2. USBとWi-Fiで同じ静止画面を各10回取得し、画像寸法・向き・表示内容、初回時間、2回目以降の中央値・最大値・失敗数を記録する。
3. 画面を切り替え、古い画像の再取得でないことを確認する。ロック、スリープ、Wi-Fi断、復帰後の再接続も試す。
4. 単発取得が成立した後に、繰り返し取得で既存の静止判定に必要な頻度を維持できるか測る。録画の存在だけで動的モード対応とはしない。
5. devicectlで取得できてもgo-iosで取得できない場合は、撮影自体ではなく接続処理の差として切り分ける。必要ならpymobiledevice3を独立した比較環境で試す。

無線化による高速化は未確認。端末内の取得時間は残り、接続の初期化時間やWi-Fiの遅延も加わる。採用判断は「ケーブルを外せること」と「速度・安定性」を別々に行う。

実装へ進む場合は、対応OS・iOS範囲、Xcode依存を許容するか、初回接続の導線、切断時の挙動、終了時のプロセス停止を仕様として合意してから変更する。
