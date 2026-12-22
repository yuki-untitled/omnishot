# WindowsでADBサーバーを介さないUSB撮影の調査（2026-12-22）

仕様: [WindowsでのUSB単発撮影](../../spec/capture-performance.md#windowsでのusb単発撮影)

## 結論

**Windows x64の検証版に組み込み済み。先行版の実機確認ではAndroid端末を認識しなかった。** Windows標準のWinUSBを使うUSB直接接続を、OmniShotの端末一覧・許可・撮影に組み込んだ。起動済みのADBサーバーがある場合は、そのサーバーを使う。

## 一次資料で確認したこと

- Googleの[USBドライバー定義](https://android.googlesource.com/platform/development/+/refs/heads/main/host/windows/usb/android_winusb.inf)は、Windows標準の `WinUSB.sys` を割り当て、インターフェースGUID `{F72FE0D4-CBCB-407d-8814-9ED673D0DD6B}` を登録する。対象はGoogleのベンダーID（18D1）の端末。
- 現行のADB CLIはWindowsで[既定ではlibusbを使わず](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/client/transport_usb.cpp)、同じGUIDで端末を列挙する `AdbWinApi.dll` を使う。その[WinUSB向けの実装](https://android.googlesource.com/platform/development/+/refs/heads/main/host/windows/usb/winusb/adb_winusb_interface.cpp)は `WinUsb_Initialize` を呼ぶ。
- Google以外の端末は、[各メーカーのドライバー](https://developer.android.com/studio/run/oem-usb)が必要。

## 判断（推定を含む）

- 現行のADB CLIで撮影できるPCにはドライバーが入っているため、直接接続にしても追加の導入手順は増えない見込み。
- ただし、メーカー製ドライバーがWinUSBではなく独自方式の場合は、直接接続できない可能性がある。該当するドライバーがあるかは確認していない。

## 試作

`build/experiments/android-usb-direct/usb_windows.go`（Git除外対象）。認証と取得の手順はmacOSと共通。`usbadb-windows.exe`（x64）のビルドと静的検査に成功した。**Windowsでは一度も実行していない。**

## アプリへの組み込み後のビルド確認

- macOS上で `bin` のないソースからWindows x64のアプリをビルドし、`OmniShot-windows-x64-no-adb-portable.zip` を生成した。ZIPの整合性、exeのx64 GUI形式、アイコン・製品情報・マニフェストの埋め込みを確認した。
- 同じWindows x64向けの条件で、exeのサイズはADB同梱ありの28,151,296バイトから、非同梱の18,149,888バイトへ35.5%減った。非同梱ZIPは7,472,014バイト。exeに `adb.exe`、2つのadb DLL、adbの通知文書が含まれていないことを照合した。
- Windows上での検証版の生成、Android端末の認証、手動・動的・静的撮影とUSB抜き差しの成功は未確認。アプリの確認手順は [Windows x64のビルドガイド](../../guides/build.md#windows-x64) を参照。

## Windows実機の報告と対応（2026-12-23）

- ADB非同梱の先行版ではAndroid端末が一覧に出ず、端末側の許可ダイアログも表示されなかった。
- ADBサーバーへの接続を拒否された場合に、Windows固有の接続拒否を判定できず、USB直接接続に進まない不具合を修正した。先行版を試した時点でサーバーが起動していたかは未確認。修正候補で端末の認識と、セットアップ画面で許可を要求した際の動作を再確認する。

## 試作を単体で確認する場合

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

- 修正候補での端末認識、許可、撮影、USB抜き差しと、ADBサーバーが先に端末を使用している場合の判定。
- メーカー製ドライバーごとの対応。
