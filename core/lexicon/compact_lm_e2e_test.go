package lexicon_test

import (
	"bytes"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 詞庫 v2 的預建詞 ID 與配對語言模型檔的 CRC：語言模型依桌面打包寫成 v3（EncodeDesktop）後，
// CRC 要取打包後的檔；詞庫 v1 與 v2 都讀得回來，v2 解回再寫 v1 與原 v1 相同。
func TestLexiconV2PairedWithDesktopLM(t *testing.T) {
	lx, err := lexicon.Build([]lexicon.Entry{
		{Surface: "你", Reading: []zhuyin.Syllable{"ㄋㄧˇ"}, PRW: 0.9},
		{Surface: "好", Reading: []zhuyin.Syllable{"ㄏㄠˇ"}, PRW: 0.8},
		{Surface: "你好", Reading: []zhuyin.Syllable{"ㄋㄧˇ", "ㄏㄠˇ"}, PRW: 0.7},
	})
	if err != nil {
		t.Fatal(err)
	}
	cm, err := lm.BuildCompact(
		map[string]float64{"你": 0.01, "好": 0.02, "你好": 0.005},
		map[[2]string]float64{{"你", "好"}: 0.3, {"好", "你"}: 0.1})
	if err != nil {
		t.Fatal(err)
	}
	desktop := cm.EncodeDesktop()
	if lm.FileCRC(desktop) == lm.FileCRC(cm.Encode()) {
		t.Fatal("桌面打包後的檔與 v2 的 CRC 應不同")
	}
	// 配對的是打包後的檔，不是 Encode 的 v2
	v2 := lx.EncodeLM(cm.ID, lm.FileCRC(desktop))
	if _, err := lm.DecodeCompact(desktop); err != nil {
		t.Fatal(err)
	}
	got, err := lexicon.Decode(v2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Encode(), lx.Encode()) {
		t.Fatal("v2 解回再寫 v1 應與原 v1 相同")
	}
	old, err := lexicon.Decode(lx.Encode())
	if err != nil || old.Len() != lx.Len() {
		t.Fatalf("v1 應可讀：%v", err)
	}
	if e := got.Exact([]zhuyin.Syllable{"ㄋㄧˇ", "ㄏㄠˇ"}); len(e) != 1 || e[0].Surface != "你好" {
		t.Fatalf("Exact=%v", e)
	}
}
