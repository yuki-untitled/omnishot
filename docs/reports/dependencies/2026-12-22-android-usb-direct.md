# ADBサーバーを介さないUSB単発撮影の調査（2026-12-22）

仕様: [ADBサーバーを介さないUSB単発撮影](../../spec/capture-performance.md#adbサーバーを介さないusb単発撮影)

## 現在地

macOS向けの試作を `build/experiments/android-usb-direct/`（Git除外対象）に作成した。**ADBサーバーを停止した状態で、実機（moto g24、Android 14、720×1612）からPNGを取得できた。** 30回の連続実行を2度行い、60回すべて成功した。1回の所要時間は1.26〜1.29秒（中央値約1.27秒）、接続と認証は10〜15ミリ秒。

## 確認できたこと

- ADBサーバーの起動中は、端末のADB用USBインターフェース（クラス0xff、サブクラス0x42、プロトコル1）をサーバーが排他で使用する。試作は「他のプロセスが使用中」と判定し、奪わずに終了した。直接接続とADBサーバーは同時に使えない。
- 認証は、端末が出す20バイトのトークンに、許可済みの鍵で署名する方式。Go標準ライブラリで署名できる。
- 認証は既存の鍵（`~/.android/adbkey`）で通り、端末に許可の確認は出していない。
- 模擬接続で、認証の署名、鍵が拒否された場合に公開鍵を送らないこと、分割された応答の結合、拒否・切断・上限超過で画像を返さないことを確認した。
- USB通信はmacOS標準のIOKitを使い、追加の配布ファイルは必要ない。プロトコル部分はWindows向けの静的検査を通過した。USB通信部分のWindows版は未作成（WinUSBを使う想定）。

## 実機で起きた失敗と原因

最初の実装は、実行の間隔により成功が0〜5回/8回と不安定だった。

- 症状: 画像の受信途中で中断（`0xe00002eb`）し、次の接続が応答なし（`0xe00002ed`）になる。
- 原因: Goランタイムがスレッドの切り替えに使うシグナル（`SIGURG`）が、待機中のIOKitのUSB転送を中断していた。`GODEBUG=asyncpreemptoff=1` では12回中12回成功、通常の設定では12回中0回だった。
- 対処: USBの送受信の間だけ、そのスレッドで `SIGURG` を保留する。
- 付随する対処: 接続開始時に転送路の停止状態を解除し、前の接続が残したデータを読み飛ばす。

## 未実施

- 取得の途中でキャンセル・切断した直後の再接続。上記の失敗では、中断の次の接続が応答なしになったため、製品化の前に確認が必要。
- Windowsのドライバーと接続、抜き差し、自動撮影、鍵を新しく登録する手順。

## 製品化の前に決めること

- ADBサーバーを使う他のツール（Android Studioなど）が動いている場合の扱い。
- ADB CLIが作った鍵を使うか、OmniShot専用の鍵を作って端末で許可してもらうか。

## 参照

- [ADBプロトコル](https://android.googlesource.com/platform/packages/modules/adb/+/HEAD/docs/dev/protocol.md)
- [adb.h](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/adb.h)・[client/auth.cpp](https://android.googlesource.com/platform/packages/modules/adb/+/refs/heads/main/client/auth.cpp)
