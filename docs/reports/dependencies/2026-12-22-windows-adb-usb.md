# WindowsでADBサーバーを介さないUSB撮影の調査（2026-12-22）

仕様: [WindowsでのUSB単発撮影](../../spec/capture-performance.md#windowsでのusb単発撮影)

## 結論

**実現できる見込み。実機では未確認。** Windows標準のWinUSBを呼び出せば、`adb.exe` と `AdbWinApi.dll`・`AdbWinUsbApi.dll` を使わずにADBの端末と通信できる構成になる。

## 一次資料で確認したこと

- Googleの[USBドライバー定義](https://android.googlesource.com/platform/development/+/refs/heads/main/host/windows/usb/android_winusb.inf)は、Windows標準の `WinUSB.sys` を割り当て、インターフェースGUID `{F72FE0D4-CBCB-407d-8814-9ED673D0DD6B}` を登録する。対象はGoogleのベンダーID（18D1）の端末。
- 現行のADB CLIはWindowsで[既定ではlibusbを使わず](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/client/transport_usb.cpp)、同じGUIDで端末を列挙する `AdbWinApi.dll` を使う。その[WinUSB向けの実装](https://android.googlesource.com/platform/development/+/refs/heads/main/host/windows/usb/winusb/adb_winusb_interface.cpp)は `WinUsb_Initialize` を呼ぶ。
- Google以外の端末は、[各メーカーのドライバー](https://developer.android.com/studio/run/oem-usb)が必要。

## 判断（推定を含む）

- 現行のADB CLIで撮影できるPCにはドライバーが入っているため、直接接続にしても追加の導入手順は増えない見込み。
- ただし、メーカー製ドライバーがWinUSBではなく独自方式の場合は、直接接続できない可能性がある。該当するドライバーがあるかは確認していない。

## 試作

`build/experiments/android-usb-direct/usb_windows.go`（Git除外対象）。認証と取得の手順はmacOSと共通。`usbadb-windows.exe`（x64）のビルドと静的検査に成功した。**Windowsでは一度も実行していない。**

## 実機で確認すること

USBデバッグを許可済みの端末を1台接続し、OmniShotやAndroid Studioを終了して `adb kill-server` を実行した後、コマンドプロンプトで次を実行する。`%USERPROFILE%\.android\adbkey` を署名に使う。

```bat
set OMNISHOT_TEST_USB_SCREENSHOT=1
usbadb-windows.exe -test.run TestLiveUSBScreenshot -test.v
set OMNISHOT_TEST_USB_SCREENSHOT=
set OMNISHOT_TEST_USB_RECAPTURE=1
usbadb-windows.exe -test.run TestLiveRecaptureAfterCancel -test.v
```

`adb start-server` を実行した後は、次が「使用中」の表示で成功することを確認する。

```bat
set OMNISHOT_TEST_USB_INUSE=1
usbadb-windows.exe -test.run TestLiveUSBInUse -test.v
```

あわせて、デバイスマネージャーに表示されるドライバー名と端末の機種を記録する。

## 未確認

- 上記の実機確認すべて。特に、サーバー使用中の判定（アクセス拒否になる想定）。
- メーカー製ドライバーごとの対応。
