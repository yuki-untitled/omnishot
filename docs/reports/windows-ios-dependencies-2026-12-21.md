# WindowsのiPhone接続依存の調査

調査日: 2026-12-21。資料と現行コードの調査であり、Windows実機では未検証。アプリ・インストーラーは変更していない。

## 結論

iTunesの音楽管理機能をOmniShotが使うわけではない。現行のUSB接続には、WindowsからiPhoneへアクセスするUSBドライバーと、usbmuxプロトコルを提供する接続サービスが必要になる。Apple Mobile Device Supportがこの依存に相当する。

iTunes本体を不要にする候補は、Apple公式の「Appleデバイス」アプリの導入である。go-iosの協力者も、このアプリからWindowsのusbmuxサービスを得られると説明している。OmniShotで検出から撮影まで通ることは別途実機で確認する。

## 現行コードとの関係

- `internal/device/plist.go`は、Windowsでは`127.0.0.1:27015`へ接続してUSB端末一覧を問い合わせる。
- 同梱しているgo-ios v1.3.2も、Windowsの既定のusbmux接続先に同じポートを使用する。
- このため、AppleのDLLを実行ファイルの隣へコピーするだけでは、ドライバーの導入や接続サービスの提供を代替できない。
- 同梱しているwintunは別のトンネル用途の依存であり、AppleのUSB接続サービスの代替ではない。

## 配布方法の比較

| 方法 | 判断 |
| --- | --- |
| AppleのDLL・MSIをOmniShotへ同梱 | 技術面ではドライバー・サービスの導入も必要。確認したiTunesの通常ライセンスは再配布を禁止しており、この条件を根拠に同梱可能とは判断できない。別途の配布許諾は未確認。 |
| Apple公式の「Appleデバイス」へ案内 | 第一候補。Apple自身の配布経路から利用者が導入し、OmniShotが接続状態を再確認する。 |
| OSSのusbmuxサービスを同梱 | 検証候補。USBドライバーの問題も解決する必要があり、バイナリの追加だけでは完了しない。 |

Appleの通常ライセンスについて確認したのは、公開されているiTunes for Windowsの契約の第2節・第3節である。「Appleデバイス」など、すべての配布形態の個別条件を確認したという意味ではない。

OSSの例としてnetmuxdはWindows対応を記載している。ただし、Appleドライバーを使用する方式には既存サービスとの競合があり、別のUSBバックエンドにはドライバー変更と管理者権限が必要とされる。現在の「管理者権限不要のOmniShotインストーラー」にそのまま追加できる方式とは判断していない。既存のAppleソフトへの影響も含め、独立した検証が必要。

## 次の確認

1. iTunes未導入のWindowsで、Apple公式の「Appleデバイス」だけを導入する。
2. 接続サービス・USB端末の検出、信頼確認、開発者モードの案内を確認する。
3. go-iosによる必要な準備、手動撮影、自動撮影、停止と終了を確認する。
4. 成功後、セットアップ案内の「iTunes必須」という記載を見直す。接続サービスがない場合と、停止中・未信頼・ケーブル未接続の場合を区別する案内を検討する。

## 参照資料

- [Apple公式: Windows用のAppleデバイスなどのダウンロード](https://support.apple.com/ja-jp/118290)
- [Apple公式: Apple Mobile Device Service](https://support.apple.com/ja-jp/102347)
- [go-ios: Windowsの接続サービスについての説明](https://github.com/danielpaulus/go-ios/issues/481)
- [go-ios: Windowsの接続とトンネルの依存](https://github.com/danielpaulus/go-ios/issues/469)
- [go-ios v1.3.2のusbmux接続先](https://github.com/danielpaulus/go-ios/blob/v1.3.2/ios/usbmuxconnection.go)
- [Apple公式: iTunes for Windowsライセンス、第2・第3節](https://www.apple.com/legal/sla/docs/iTunesWindows.pdf)
- [netmuxdのWindows対応とUSBバックエンド](https://github.com/jkcoxson/netmuxd/blob/master/README.md)
