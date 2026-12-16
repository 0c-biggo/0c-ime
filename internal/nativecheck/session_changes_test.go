//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 直接查詢命令列工具使用的 C 服務診斷。測試詞庫和輸入沿用自動近音案例。
type changeSession struct {
	t     *testing.T
	input *nativeinput.Input
}

func changeBox(t *testing.T, cfg fuzzy.Config, typed string, extra ...fzWord) changeSession {
	t.Helper()
	lex, sys := sessiontest.FuzzyLexicon(append(sessiontest.FuzzyFillers(typed), extra...)...)
	opts := nativeinput.Options{Replay: true, Layout: "standard"}
	opts.SetFuzzy(cfg)
	in, err := nativeinput.Open("", mixedData(t, lex, sys, nil), "", opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := in.Close(); err != nil {
			t.Error(err)
		}
	})
	s := changeSession{t, in}
	for _, y := range zhuyin.ParseReading(typed) {
		for _, k := range layout.Standard.Keys(y) {
			s.send(proto.Request{Type: proto.Key, Key: string(k)})
		}
	}
	return s
}
func (s changeSession) send(r proto.Request) proto.Snapshot {
	s.t.Helper()
	v, err := s.input.Do(r)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}
func (s changeSession) changes() []fuzzy.AutoChange {
	s.t.Helper()
	v, err := s.input.AutoChanges()
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

// 診斷：每一處自動修正都說明打的音、實際讀音、用到的配對、通道成本與當時的領先分數和門檻。
func TestAutoChangesExplainEachCorrection(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := changeBox(t, autoConfig(fuzzy.CCh), typed)

	got := s.changes()
	if len(got) != 1 {
		t.Fatalf("應有一處：%+v", got)
	}
	c := got[0]
	if c.Start != 0 || c.End != 2 || c.Text != "吃飯" || c.Typed != "ㄘ ㄈㄢˋ" || c.Matched != "ㄔ ㄈㄢˋ" ||
		!slices.Equal(c.Rules, []string{"c-ch"}) || c.Cost != fuzzy.SwapCost || c.Required {
		t.Fatalf("內容不對：%+v", c)
	}
	if want := fuzzy.DefaultAutoPolicy().Threshold(2, 1); c.Threshold != want || c.Gain < c.Threshold {
		t.Fatalf("領先 %g 應不低於門檻 %g（預期門檻 %g）", c.Gain, c.Threshold, want)
	}
	// 回傳的是複本；提交後清空。
	got[0].Text = "改"
	if s.changes()[0].Text != "吃飯" {
		t.Fatal("AutoChanges 必須回傳複本")
	}
	s.send(proto.Request{Type: proto.Commit})
	if s.changes() != nil {
		t.Fatalf("提交後不應殘留：%+v", s.changes())
	}
}

// 必須換音的音節（精確讀音讀不出來）：記錄為 Required，不看門檻。
func TestAutoChangesMarkRequiredSwaps(t *testing.T) {
	const typed = "ㄨㄛˇ ㄕㄨㄥˋ ㄒㄧㄣˋ"
	s := changeBox(t, autoConfig(fuzzy.SSh), typed, fzWord{"送", "ㄙㄨㄥˋ", 5e-4})

	var at *fuzzy.AutoChange
	for _, c := range s.changes() {
		if c.Start <= 1 && 1 < c.End {
			at = &c
		}
	}
	if at == nil || !strings.Contains(at.Typed, "ㄕㄨㄥˋ") || !strings.Contains(at.Matched, "ㄙㄨㄥˋ") || !slices.Equal(at.Rules, []string{"s-sh"}) {
		t.Fatalf("應記錄 ㄕㄨㄥˋ→ㄙㄨㄥˋ（s-sh）：%+v", s.changes())
	}
	if at.Required && (at.Gain != 0 || at.Threshold != 0) {
		t.Fatalf("必須換音不經過門檻：%+v", at)
	}
}

// 沒有自動修正時沒有紀錄：選字模式、原音首選、鎖定之後。
func TestAutoChangesEmptyWhenNothingChanged(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	sel := changeBox(t, fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Select), typed)

	if sel.changes() != nil {
		t.Fatalf("僅供選字不得有紀錄：%+v", sel.changes())
	}
	s := changeBox(t, autoConfig(fuzzy.CCh), typed, fzWord{"吃", "ㄘ", 1e-6})

	s.send(proto.Request{Type: proto.Cursor, To: 0})
	v := s.send(proto.Request{Type: proto.Candidates, Length: 1})
	if v.Candidates == nil {
		t.Fatal(v)
	}
	item, ok := fzFind(v.Candidates.Items, "吃")
	if !ok {
		t.Fatal(v.Candidates)
	}
	if got := s.send(proto.Request{Type: proto.Select, Index: item.ID}); !strings.HasPrefix(got.Text(), "吃") {
		t.Fatal(got)
	}
	if s.changes() != nil {
		t.Fatalf("鎖定後不得有自動修正紀錄：%+v", s.changes())
	}
}
