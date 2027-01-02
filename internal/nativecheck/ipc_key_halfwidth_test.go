//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #145：實際給 C 服務的設定只改指定鍵。前後都能打字，其他標點仍照原設定。
func TestIPCHostIndividualHalfwidth(t *testing.T) {
	zhuyinOnly(t, "個別標點改用半形")
	data := sessionData(t, sessiontest.Toneless)
	for _, tc := range []struct{ field, key, punct, want string }{
		{"halfwidth_backslash", `\`, "、", `你\——；，好`},
		{"halfwidth_underscore", "_", "——", "你、_；，好"},
		{"halfwidth_double_quote", `"`, "；", `你、——"，好`},
	} {
		t.Run(tc.field, func(t *testing.T) {
			root := hostDir(t)
			hostSettings(t, root, []byte(`{"toneless":true,"ctrl_punctuation":false,"`+tc.field+`":true}`))
			h := runHost(t, nativeHost(t), root, data)
			open := h.op("open")
			id := open.Session
			if got := h.keys(id, "s", "u", "3", `\`, "_", `"`, "<", "c", "l", "3", proto.KeyEnter).Commit; got != tc.want {
				t.Fatalf("只指定 %q，送出 %q，要 %q", tc.key, got, tc.want)
			}
			info := open.Info
			if info[tc.field] != "true" || info["toneless"] != "true" || info["ctrl_punctuation"] != "false" ||
				strings.Contains(info["idle_keys"], tc.key) || !strings.Contains(info["idle_keys_full_width"], tc.key) {
				t.Fatalf("啟用 %q 不應改變其他設定：%+v", tc.field, info)
			}
			if got := h.keys(id, tc.key); got.Handled || got.Commit != "" || got.Text() != "" {
				t.Fatalf("閒置時交還程式：%+v", got)
			}
			menu := h.keys(id, "s", "u", "3", tc.key, proto.KeyDown).Candidates
			if menu == nil || len(menu.Items) < 2 || menu.Items[0].Text != tc.key || menu.Items[1].Text != tc.punct {
				t.Fatalf("↓ 應能選回原標點：%+v", menu)
			}
			if got := h.keys(id, "2", proto.KeyEnter).Commit; got != "你"+tc.punct {
				t.Fatalf("選回後送出 %q", got)
			}
			h.op("drain")
			h.wait()
		})
	}
}

// #145：同時選指定鍵時仍遵守一般注音、倚天單引號和混打英文字串的按法。
func TestIPCHostIndividualHalfwidthLayouts(t *testing.T) {
	zhuyinOnly(t, "個別標點改用半形")
	data := englishBoundaryData(t)
	for _, tc := range []struct{ settings, keys, want string }{
		{`"mixed_input":true`, `C:\Users`, `C:\Users`},
		{`"mixed_input":true`, `user_name`, `user_name`},
		{`"toneless":true`, `su'cl\`, `你好\`},
		{`"keyboard_layout":"eten","toneless":true`, `nehz\`, `你好\`},
		{`"keyboard_layout":"eten"`, `ne3'`, "你ㄘ"},
		{`"keyboard_layout":"pinyin","toneless":true`, `nihao_`, "你好_"},
		{`"keyboard_layout":"xiaohe","toneless":true`, `nihc"`, `你好"`},
		{`"shift_symbol_halfwidth":true`, `su3"_\<`, `你"_\,`},
	} {
		root := hostDir(t)
		hostSettings(t, root, []byte(`{"halfwidth_backslash":true,"halfwidth_underscore":true,"halfwidth_double_quote":true,`+tc.settings+`}`))
		h := runHost(t, nativeHost(t), root, data)
		id := h.op("open").Session
		for _, r := range tc.keys {
			h.keys(id, string(r))
		}
		if got := h.keys(id, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%s：%q 送出 %q，要 %q", tc.settings, tc.keys, got, tc.want)
		}
		h.op("drain")
		h.wait()
	}
}
