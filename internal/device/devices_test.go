// 仕様: docs/spec/bugs/LOCAL-049_Windowsのadbが接続方法を出さずAndroid端末が一覧に出ない.md
package device

import "testing"

func TestADBUSBEntry(t *testing.T) {
	cases := []struct {
		name, serial string
		fields       []string
		want         bool
	}{
		{"Windows USB", "ZT322V4N35", []string{"model:moto_g24", "transport_id:1"}, true},
		{"Mac USB", "ZT322V4N35", []string{"usb:336592896", "model:moto_g24"}, true},
		{"Unauthorized USB", "ZT322V4N35", nil, true},
		{"Wi-Fi", "192.168.1.5:5555", nil, false},
		{"Wireless debugging", "adb-ZT322V4N35-test._adb-tls-connect._tcp", nil, false},
		{"Emulator", "emulator-5554", nil, false},
		{"Explicit USB takes priority", "192.168.1.5:5555", []string{"usb:1"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isADBUSBEntry(tc.serial, tc.fields); got != tc.want {
				t.Fatalf("USB = %v, want %v", got, tc.want)
			}
		})
	}
}
