package datapack_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/datapack"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func TestPackRuntimeCalibration(t *testing.T) {
	dir := t.TempDir()
	lex, err := lexicon.Build([]lexicon.Entry{
		{Surface: "甲", Reading: zhuyin.ParseReading("ㄐㄧㄚˇ"), PRW: 1},
		{Surface: "乙", Reading: zhuyin.ParseReading("ㄧˇ"), PRW: 1},
		{Surface: "已", Reading: zhuyin.ParseReading("ㄧˇ"), PRW: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	sys, err := lm.BuildCompact(map[string]float64{"<s>": 0.01, "甲": 0.1, "乙": 0.01, "已": 0.1},
		map[[2]string]float64{{"<s>", "已"}: 0.3, {"甲", "乙"}: 0.8})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]any{}
	for name, data := range map[string][]byte{"lexicon.bin": lex.Encode(), "lm.bin": sys.Encode()} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		files[name] = map[string]string{"sha256": fmt.Sprintf("%x", sha256.Sum256(data))}
	}
	for _, tc := range []struct {
		name, config string
		want         float64
		bad          bool
	}{
		{"legacy", "", .1, false}, {"null", "null", .1, false},
		{"calibrated", `{"version":1,"document_context_weight":0.075}`, .075, false},
		{"strong", `{"version":1,"document_context_weight":0.9}`, .9, false},
		{"disabled", `{"version":1,"document_context_weight":0}`, 0, false},
		{"missing", `{"version":1}`, 0, true},
		{"negative", `{"version":1,"document_context_weight":-0.1}`, 0, true},
		{"large", `{"version":1,"document_context_weight":1.1}`, 0, true},
		{"string", `{"version":1,"document_context_weight":"0.1"}`, 0, true},
		{"null-weight", `{"version":1,"document_context_weight":null}`, 0, true},
		{"future-version", `{"version":2,"document_context_weight":0.1}`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]any{"format": 1, "files": files}
			if tc.config != "" {
				m["runtime"] = json.RawMessage(tc.config)
				if tc.config != "null" {
					m["format"] = 2
				}
			}
			data, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			eng, err := datapack.Open(dir)
			if tc.bad {
				if err == nil {
					t.Fatal("invalid calibration accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			weight := 0.1
			if eng.DocumentContextWeight != nil {
				weight = *eng.DocumentContextWeight
			}
			if weight != tc.want {
				t.Fatalf("資料包權重 %g，預期 %g", weight, tc.want)
			}
			if os.Getenv("ZC_NATIVE_BIN") == "" {
				return
			}
			e := openKeyboard(t, dir)
			if got, ok := e.DocumentWeight(); ok != (eng.DocumentContextWeight != nil) || ok && got != tc.want {
				t.Fatalf("C 資料包權重 %g，明確指定 %v", got, ok)
			}
			// 在同一行程先用資料包權重，再指定不同的權重，最後重開預設鍵盤。
			// 較高的前文權重才會讓「甲」後的「乙」勝過句首偏好的「已」。
			check := func(want string) {
				t.Helper()
				e.Do(proto.Request{Type: proto.Context, ContextEnabled: true})
				e.Type(zhuyin.ParseReading("ㄐㄧㄚˇ"))
				v := e.Do(proto.Request{Type: proto.Commit})
				if v.Commit != "甲" || v.ContextID == 0 {
					t.Fatalf("未產生可確認的前文 %+v %v", v, e.Err())
				}
				e.Do(proto.Request{Type: proto.Context, On: true, ContextID: v.ContextID})
				if got := e.Type(zhuyin.ParseReading("ㄧˇ")).Text(); got != want || e.Err() != nil {
					t.Fatalf("得到 %q，預期 %q %v", got, want, e.Err())
				}
			}
			normal, override, w := "已", "乙", 0.9
			if tc.want == 0.9 {
				normal, override, w = "乙", "已", 0
			}
			check(normal)
			if err := e.Fresh(w); err != nil {
				t.Fatal(err)
			}
			check(override)
			if err := e.FreshKeyboard(nativeinput.Options{Layout: "standard"}); err != nil {
				t.Fatal(err)
			}
			check(normal)
		})
	}
	// 舊 reader 必須拒絕格式 2，而非忽略 runtime 後使用錯誤權重。
	for _, text := range []string{
		`{"format":1,"runtime":{"version":1,"document_context_weight":0.05}}`,
		`{"format":2}`, `{"format":3}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := datapack.Open(dir); err == nil {
			t.Fatal("ambiguous runtime/format combination accepted")
		}
	}
}
