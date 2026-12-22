# ネットワーク経由の画面撮影の調査（2026-12-21）

## 結論

同じLAN内でのAndroid撮影は、既存のadbを利用する有力な対応候補。iPhoneにも無線開発接続は存在するが、同梱go-iosの自動接続経路には制約があり、OmniShotへの対応を約束できる段階ではない。インターネット越しの遠隔撮影は、LAN接続と分けて検討する。

今回は公開資料とソースの調査のみ。端末のペアリング・設定変更・無線撮影・速度計測は行っていない。製品コード・仕様・同梱ツールは変更していない。

| 条件 | 調査結果 | 未確認事項 |
|---|---|---|
| Android 11以降、同じWi-Fi | ワイヤレスadbが公式対応。撮影処理を再利用できる見込み | 実機の接続、画質、速度、連続動作 |
| Android 10以前、同じWi-Fi | 初回USB接続後にTCP/IP接続する公式手順あり | 機種別動作、接続維持、採用範囲 |
| iPhone＋Mac、同じLAN | Appleの無線開発接続あり。ただしgo-ios撮影の動作保証にはならない | USBなしのgo-ios接続と撮影、iOS別互換性 |
| iPhone＋Windows、同じLAN | go-iosの既知の不具合報告あり。現行同梱版での成否は未確認 | Windows実機でのトンネルと撮影 |
| インターネット越し | 端末の近くのPCで撮影し画像を中継する構成などは検討可能 | 認証・接続方式・ホスト常駐・遅延を含む別設計 |

## Android

[Android公式adb資料](https://developer.android.com/tools/adb#connect-to-a-device-over-wi-fi)は、Android 11以降のスマートフォンで、同じ無線ネットワーク上のPCとペアリングコードまたはQRコードを使う接続を案内している。コード方式なら初回USBなしで接続できる。

公式資料では、接続後はUSBと同様にadbを使用でき、スクリーンショットを標準出力へ取得する `adb exec-out screencap -p` も案内されている。したがって、無線化のために端末内の撮影アプリを新たに開発する必要はない見込み。

OmniShotの同梱adbは `37.0.3`（`tool-dependencies.json`）。既存の呼び出しは対象を `-s <識別子>` で指定している。

- 手動撮影: `internal/device/stream.go` の `Single` がPNGを取得する。
- 自動撮影: 同ファイルでraw screencapの可逆圧縮転送を優先する。
- ネットワーク転送先をadbの対象として選べれば、画像取得・展開・比較・保存の多くを再利用できる構造。ただし実機での再利用成功は未検証。

現在は `internal/device/devices.go` の `isADBUSBEntry` がIPアドレス・ポートやmDNS形式の識別子を除外する。[端末選択仕様](../../spec/device-selection.md)でもUSB限定が明記されており、現行リリースのままでは無線端末を選択できない。

対応する場合は、単にフィルターを外すだけでなく、ペアリングの導線、接続方法の表示、USBとWi-Fiの同一端末の扱い、IP・ポート変更、切断時の案内を定める。mDNSで見つからない環境向けの接続先入力も検討対象。ペアリング用ポートと撮影に使う接続用ポートを同一と仮定しない。

Android 10以前は、[公式の初回USB接続方式](https://developer.android.com/tools/adb#wireless)がある。新規対応の初期対象はAndroid 11以降のペアリング方式が扱いやすいと判断する。

## iPhone

追補: [iOSのネットワーク撮影・詳細調査](2026-12-21-ios-network-capture.md)。このMacでApple公式devicectlのPNG取得コマンドを確認し、Macでの実証候補に追加した。無線実機撮影はまだ行っていない。

[Appleの無線接続資料](https://help.apple.com/xcode/mac/current/en.lproj/dev3e2f4ee6d.html)では、Xcodeとペアリングした端末をネットワーク経由で利用できる。これはXcodeの開発接続についての資料で、go-iosのスクリーンショットが同じ条件で成功する証拠ではない。

OmniShotはgo-ios `v1.3.2` を同梱している。そのタグの公開ソースを取得し、次を確認した。

- [トンネル管理](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/tunnel/tunnel_api.go)の `shouldSkipDevice` は、usbmuxdが `ConnectionType=Network` と報告した端末を明示的に除外する。現在利用している自動トンネル経路に、ネットワーク端末をそのまま渡してもトンネルは作られない。
- [端末取得](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/utils.go)の `GetDeviceWithAddress` は、アドレスを指定した場合でも最初にusbmuxdの端末一覧を取得し、端末の存在を確認する。IPアドレスだけ指定すれば検出を省略できる構造ではない。
- [撮影サービス](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/instruments/screenshot.go)はInstrumentsを使用する。[接続処理](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/instruments/helper.go)ではiOS 17以降について有効なトンネルが必要と案内する。
- 同梱版ソースには別のネットワーク到達経路を対象にした実機テストも存在する。ただしテストの存在は成功実績・OmniShotでの対応を意味しない。

この制約は「iPhoneの無線撮影全般が不可能」という意味ではない。現在の自動接続経路では対応できないため、別経路での発見・接続から実証する必要があるという意味。

OmniShot側にも `IOSDevices` のUSB限定フィルターがあり、撮影失敗時の復旧は現在のgo-iosトンネルエージェントを前提としている。

[Windowsでの無線トンネル失敗報告 #779](https://github.com/danielpaulus/go-ios/issues/779)には、iOS 26.3・go-ios v1.2.0で接続停止やUSB切断時の失敗が報告されている。現行同梱v1.3.2への再現性は確認しておらず、Windows全般で不可能とは断定しない。

## 画質・速度・安定性

Androidで同じscreencapデータをadb経由で運ぶ場合、ネットワーク化そのものによる解像度低下や非可逆圧縮は不要。既存の可逆圧縮転送を維持する方針を検証できる。

速度向上は未確定。Wi-Fiで変わるのは通信経路で、端末側の画面取得・圧縮時間は残る。[Xperiaの取得内訳](../performance/2026-12-17-android-xperia-breakdown.md)でも端末側の取得待ちがあり、転送量削減後のUSBと比べて無線が速くなるとは言えない。Wi-Fiの混雑・電波・アクセスポイントの端末間通信制限にも影響される。

動的モードでは平均取得時間に加えて、配信間隔のばらつき、取得エラー、切断後に古い画像を保存しないことを確認する。無線接続の追加後も、アプリ終了でOmniShotが起動した撮影処理が終了する要件を維持する。

## 推奨する検証順序

1. Android 11以降の1台で、ペアリング済みadbからUSBなしの単発撮影を実証する。まず製品UIには組み込まない。
2. 同じ端末・画面・解像度でUSBとWi-Fiを交互に測る。手動PNG、自動撮影用の可逆圧縮転送、静止判定から保存までを分けて測り、中央値・p95・エラー数を記録する。
3. 切断・再接続・Wi-Fi切替・USBとの同時接続・アプリ終了を検証する。仕様を合意してからAndroid用UIを実装する。
4. iPhoneは独立した実現性検証として、USBを外した状態の端末検出→トンネル→単発撮影をMacで実証する。成功後に連続撮影とWindowsを検証する。

最初の製品対応候補は「同じLAN内のAndroid 11以降」。iPhoneとインターネット越しは、Androidと同時に対応可能とは案内しない。
