package eval_test

import (
	"os"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

func keyboardEvaluator(t *testing.T, pack string) *nativeinput.Evaluator {
	t.Helper()
	e, err := nativeinput.OpenEvaluator("", pack)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.Close(); err != nil {
			t.Error(err)
		}
	})
	return e
}

func TestKeyboardReplay(t *testing.T) {
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("以 make test-native 執行鍵盤回歸")
	}
	e := keyboardEvaluator(t, "../../testdata/toy")
	options := nativeinput.Options{Layout: "standard", Toneless: true, NineSegment: true, Abbreviation: true, MixedWithToneless: true}
	if err := e.FreshKeyboard(options); err != nil {
		t.Fatal(err)
	}
	var snap proto.Snapshot
	for _, g := range []string{"ㄎㄑㄟㄨ", "ㄆㄊㄛ", "ㄏㄒㄠㄩ", "ㄍㄐㄞㄧ", "ㄕㄙㄤㄥ"} {
		var err error
		snap, _, err = e.Timed(proto.Request{Type: proto.Symbol, Group: g})
		if err != nil {
			t.Fatal(err)
		}
	}
	if snap.Text() != "我想" || len(snap.NineSegments) != 2 {
		t.Fatalf("九宮格 %s %+v", snap.Text(), snap.NineSegments)
	}

	// 上一例仍在組字。新輸入框不能繼承它，空白鍵送出的字也須計入整句。
	for _, arm := range []string{"pinyin", "pinyin-toneless", "pinyin-toneless-sep"} {
		opts := nativeinput.Options{Layout: "pinyin", Toneless: arm != "pinyin", ZhuyinErrorHint: true}
		keys := pinyinArmKeys(arm, zhuyin.ParseReading("ㄨㄛˇ"))
		if got, times := typePinyinCase(t, e, opts, keys, nil); got != "我" || len(times) != len(keys)+1 {
			t.Fatalf("%s 得到 %q，共 %d 個請求", arm, got, len(times))
		}
	}
}
