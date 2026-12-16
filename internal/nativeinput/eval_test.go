package nativeinput

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func toyEvaluator(t *testing.T) *Evaluator {
	t.Helper()
	if os.Getenv("ZC_NATIVE_BIN") == "" {
		t.Skip("請以 make test-native 執行 C 評測輸入框測試")
	}
	e, err := OpenEvaluator("", "../../testdata/toy")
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

func TestFreshDoesNotShareLearning(t *testing.T) {
	e := toyEvaluator(t)
	if _, ok := e.DocumentWeight(); ok {
		t.Fatal("格式 1 沒有配對的前文權重")
	}
	for i := 0; i < 2; i++ {
		if err := e.Fresh(0.1); err != nil {
			t.Fatal(err)
		}
		if v, err := e.Total(); err != nil || v != 0 {
			t.Fatalf("第 %d 例起始學習 %g %v", i, v, err)
		}
		if s := e.Type(zhuyin.ParseReading("ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ")); s.Text() != "親子景" {
			t.Fatal(s.Text(), e.Err())
		}
		e.Do(proto.Request{Type: proto.Cursor, To: 2})
		e.Do(proto.Request{Type: proto.Candidates, Length: 1})
		e.Do(proto.Request{Type: proto.Select, Index: 3})
		if s := e.Do(proto.Request{Type: proto.Commit}); s.Commit != "親子丼" {
			t.Fatal(s.Commit, e.Err())
		}
		if v, err := e.Total(); err != nil || v <= 0 {
			t.Fatalf("手選提交後沒有學習 %g %v", v, err)
		}
		if s := e.Type(zhuyin.ParseReading("ㄑㄧㄣ ㄗˇ ㄐㄧㄥˇ")); s.Text() != "親子丼" {
			t.Fatal(s.Text(), e.Err())
		}
	}
}

// 超過神經模型的 32 音節及短字串暫存的 128 位元組。每段「風景」既可成詞又可拆字，
// 相同文字只能佔一席。驗證所有分段接得起來，長句結尾仍有不同候選。
func TestLongNBest(t *testing.T) {
	e := toyEvaluator(t)
	if err := e.Fresh(0); err != nil {
		t.Fatal(err)
	}
	ys := zhuyin.ParseReading(strings.Repeat("ㄈㄥ ㄐㄧㄥˇ ", 24))
	list, err := e.NBest(ys, 32)
	if err != nil || len(list) != 32 {
		t.Fatalf("取得 %d 筆 %v", len(list), err)
	}
	seen := make(map[string]bool)
	for i, h := range list {
		if seen[h.Text] || utf8.RuneCountInString(h.Text) != len(ys) || i > 0 && h.LogScore > list[i-1].LogScore {
			t.Fatalf("候選重複、截斷或順序錯誤 %d %+v", i, h)
		}
		seen[h.Text] = true
		at := 0
		for _, seg := range h.Segments {
			if seg.Start != at || seg.End-at != utf8.RuneCountInString(seg.Word) {
				t.Fatal(seg)
			}
			at = seg.End
		}
	}
	if !seen[strings.Repeat("風景", 24)] {
		t.Fatal("長句漏掉完整詞")
	}
}
