//go:build zigen && (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 靈犀注音專屬的設定留在設定檔裡，靈犀字根不套用，也不回報成已開啟。
func TestZigenIgnoresZhuyinSettings(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"selection":"statistical","toneless":true,"auto_candidates":true,"caps_lock_off_on_zhuyin":true,
		"halfwidth_backslash":true,"halfwidth_underscore":true,"halfwidth_double_quote":true}`))
	h := runHost(t, nativeHost(t), root, sessionData(t, sessiontest.Toneless))
	info := h.op("health").Info
	if info["auto_candidates"] != "false" {
		t.Fatalf("auto_candidates = %q", info["auto_candidates"])
	}
	for _, key := range zhuyinInfo {
		if v, ok := info[key]; ok {
			t.Fatalf("不應回報 %s：%q", key, v)
		}
	}
	id := h.op("open").Session
	if a := h.keys(id, "s", "u", "3"); a.Text() != "你" || a.Candidates != nil {
		t.Fatalf("打字時不應預覽候選：%+v", a)
	}
	if got := h.keys(id, `\`, "_", `"`, proto.KeyEnter).Commit; got != "你、——；" {
		t.Fatalf("標點應維持全形，送出 %q", got)
	}
}

// 固定回覆只核對預設值，這裡確認狀態跟著設定走。
func TestZigenReportsDayiAddress(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"selection":"statistical","dayi_address":true}`))
	h := runHost(t, nativeHost(t), root, sessionData(t, sessiontest.Basic))
	if got := h.op("health").Info["dayi_address"]; got != "true" {
		t.Fatalf("dayi_address = %q", got)
	}
}
