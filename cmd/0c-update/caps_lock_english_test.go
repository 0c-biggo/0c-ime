package main

import (
	"runtime"
	"testing"

	"github.com/0c-biggo/0c-ime/internal/settings"
)

// #173：「Caps Lock 開著時直接打英文」經 settings --json 給設定程式；引擎載入的值不同時標示待套用，舊引擎沒回報時不猜。
func TestCapsLockEnglishContractReportsPendingAndUnknownRuntime(t *testing.T) {
	if !settings.CapsLockEnglishSetting(runtime.GOOS) {
		t.Skip("macOS 沒有這一項")
	}
	base := t.TempDir()
	writeSettings(t, base, `{"caps_lock_english":true}`)
	for _, tc := range []struct{ runtime, want string }{{"false", "off"}, {"true", "on"}, {"", ""}} {
		v, ok := runningValues(map[string]string{"caps_lock_english": tc.runtime})["caps-lock-english"]
		if v != tc.want || ok != (tc.runtime != "") {
			t.Fatalf("runtime %q: %q %v", tc.runtime, v, ok)
		}
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"caps_lock_english": tc.runtime}, true))
		it := item(t, doc, "caps-lock-english")
		if it.Value != "on" || it.Pending != (tc.runtime == "false") || doc.PendingRestart != it.Pending || (it.Running != nil) != ok {
			t.Fatalf("pending contract: %+v", it)
		}
	}
	if o, err := parseSetArgs([]string{"caps-lock-english", "on", "-apply", "-json"}); err != nil || len(o.pairs) != 1 || !o.apply {
		t.Fatalf("%+v %v", o, err)
	}
}

func TestCapsLockOffOnZhuyinContract(t *testing.T) {
	base := t.TempDir()
	writeSettings(t, base, `{"caps_lock_off_on_zhuyin":true}`)
	for _, runtime := range []string{"false", "true", ""} {
		doc := buildSettingsDoc(base, modelStatusDial(map[string]string{"caps_lock_off_on_zhuyin": runtime}, true))
		it := item(t, doc, "caps-lock-off-on-zhuyin")
		if it.Value != "on" || it.Pending != (runtime == "false") || (it.Running != nil) != (runtime != "") {
			t.Fatalf("引擎回報 %q，待套用狀態不符：%+v", runtime, it)
		}
	}
}

func TestCapsLockOffOnZhuyinUnavailableOnWayland(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("只在 Linux 區別桌面類型")
	}
	base := t.TempDir()
	writeSettings(t, base, `{"caps_lock_off_on_zhuyin":true}`)
	for _, backend := range []string{"wayland", "x11"} {
		t.Setenv("XDG_SESSION_TYPE", backend)
		t.Setenv("DISPLAY", ":99")
		t.Setenv("WAYLAND_DISPLAY", "")
		t.Setenv("WAYLAND_SOCKET", "")
		it := item(t, buildSettingsDoc(base, modelStatusDial(nil, false)), "caps-lock-off-on-zhuyin")
		if it.Disabled != (backend == "wayland") || it.Value != "on" {
			t.Fatalf("%s 可用性或保存的偏好不符：%+v", backend, it)
		}
	}
}
