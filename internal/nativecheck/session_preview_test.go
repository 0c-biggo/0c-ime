//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func (s *touchProbe) symbols(text string) proto.Snapshot {
	for _, r := range text {
		s.send(proto.Request{Type: proto.Symbol, Symbol: string(r)})
	}
	return s.last
}

func (s *touchProbe) observedSnapshot(t *testing.T, name string) proto.Snapshot {
	t.Helper()
	var reply struct{ Snapshot proto.Snapshot }
	if err := json.Unmarshal([]byte(s.state(name)), &reply); err != nil {
		t.Fatal(err)
	}
	return reply.Snapshot
}

func (s *touchProbe) preview(t *testing.T) *proto.CandidateList {
	return s.observedSnapshot(t, "preview").Candidates
}

func newPreviewBox(t *testing.T) *touchProbe {
	t.Helper()
	// 聲調選填與簡拼
	return openProbe(t, sessiontest.Toneless, "s\t0\t134217732")
}

// 九宮格的鍵還沒完成音節時按實體 Backspace：刪最後一顆鍵（同觸控的 backspace 請求），不先把那串鍵收成音節。
func TestNineKeyPhysicalBackspaceDropsOneKey(t *testing.T) {
	s := openProbe(t, sessiontest.Nine, "s\t0\t0")
	for _, k := range []int{7, 2} {
		s.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
	}
	s.key(proto.KeyBackspace)
	if s.state("nine") != "1" || len(s.Syls) != 0 {
		t.Fatalf("nine keys %s syls %v", s.state("nine"), s.Syls)
	}
	for _, k := range []int{2, 0} {
		s.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
	}
	if got := s.last.Text(); got != "你" {
		t.Fatalf("退格後接著打：%q", got)
	}
	s = openProbe(t, sessiontest.Nine, "s\t0\t0")
	for _, k := range []int{8, 4, 0, 7, 2} {
		s.send(proto.Request{Type: proto.Symbol, Group: groups[k]})
	}
	s.key(proto.KeyEscape)
	if s.state("nine") != "0" || len(s.Syls) != 1 {
		t.Fatalf("Esc 只清掉還沒完成的鍵：nine keys %s syls %v", s.state("nine"), s.Syls)
	}
}

func TestTonelessWithoutCoexistStillDisablesMixed(t *testing.T) {
	s := openProbe(t, sessiontest.Basic, "s\t0\t6")
	if s.state("mixed") != "0" {
		t.Fatal("沒開共存時聲調選填照舊停用混打")
	}
}

// 打字途中預覽候選（手機的候選列）不能改變組字狀態：每一鍵都預覽和完全不預覽，之後的畫面要逐鍵相同。
func TestPreviewPendingDoesNotChangeTyping(t *testing.T) {
	for _, text := range []string{"ㄋㄧㄏㄠ", "ㄋㄏ", "ㄨㄛㄇㄣ", "ㄒㄧㄢㄗㄞ", "ㄏㄨㄟˋㄧ", "ㄋㄧㄏㄠˇㄨㄇ"} {
		plain, previewed := newPreviewBox(t), newPreviewBox(t)
		for _, r := range text {
			req := proto.Request{Type: proto.Symbol, Symbol: string(r)}
			want, _ := json.Marshal(plain.send(req))
			got, _ := json.Marshal(previewed.send(req))
			previewed.preview(t)
			if string(want) != string(got) {
				t.Fatalf("%s 打到 %c：\n沒預覽 %s\n有預覽 %s", text, r, want, got)
			}
		}
		a, b := plain.send(proto.Request{Type: proto.Commit}), previewed.send(proto.Request{Type: proto.Commit})
		if a.Commit != b.Commit {
			t.Fatalf("%s 送出：沒預覽 %q，有預覽 %q", text, a.Commit, b.Commit)
		}
	}
}

// 預覽的候選和真的開啟候選相同，選字時 ID 才對得上。
func TestPreviewPendingMatchesCandidates(t *testing.T) {
	for _, text := range []string{"ㄋㄧㄏㄠ", "ㄋㄏ", "ㄨㄛㄇㄣ"} {
		s := newPreviewBox(t)
		s.symbols(text)
		preview := s.preview(t)
		if preview == nil || len(preview.Items) == 0 {
			t.Fatalf("%s 沒有預覽候選", text)
		}
		snap := s.send(proto.Request{Type: proto.Candidates})
		a, _ := json.Marshal(preview.Items)
		b, _ := json.Marshal(snap.Candidates.Items)
		if string(a) != string(b) {
			t.Fatalf("%s：預覽 %s，實際 %s", text, a, b)
		}
	}
}

func TestPreviewPendingNothingToFinish(t *testing.T) {
	s := newPreviewBox(t)
	if s.preview(t) != nil {
		t.Fatal("沒有組字時沒有預覽")
	}
	s.symbols("ㄋㄧˇ")
	if s.preview(t) != nil {
		t.Fatal("打完聲調就沒有未打完的注音")
	}
	if off := openProbe(t, sessiontest.Toneless, "s\t0\t0"); off.preview(t) != nil {
		t.Fatal("沒開聲調選填時沒有預覽")
	}
}

// C 的預覽在獨立的組字副本上完成待定音節。正式組字和下一次按鍵都不應被預覽改動。
func TestCompletionOnceThePendingSyllableFinishes(t *testing.T) {
	s := openProbe(t, sessiontest.Completion, "s\t0\t4")
	before := s.symbols("ㄋㄧˇㄧㄌㄨㄕㄨㄣ")
	if before.Suggestion != "" || s.state("suggestion") != "" {
		t.Fatal(before)
	}
	s.preview(t)
	if got := s.state("preview_completion"); got != "一路順風\t風" {
		t.Fatalf("預覽補全 %q", got)
	}
	after := s.observedSnapshot(t, "view")
	if !reflect.DeepEqual(after.Preedit, before.Preedit) || after.Cursor != before.Cursor || after.Suggestion != "" {
		t.Fatalf("預覽前後不同：%+v %+v", before, after)
	}
}

// 九宮格還有待定按鍵時，→ 不接受補全（原本顯示的補全已經不接在組字最後），免得待定的音節跑到補全詞後面（#338）。
func TestRightArrowDoesNotAcceptWhileNineKeysPend(t *testing.T) {
	s := openProbe(t, sessiontest.Completion, "s\t0\t0")
	if snap := s.symbols("ㄋㄧˇㄧˊㄌㄨˋㄕㄨㄣˋ"); snap.Suggestion == "" {
		t.Fatalf("應有補全建議：%+v", snap)
	}
	s.send(proto.Request{Type: proto.Symbol, Group: groups[7]})
	if s.state("nine") == "0" || s.state("suggestion") == "" {
		t.Fatalf("前提不成立：pending=%v sug=%v", s.state("nine"), s.state("suggestion"))
	}
	snap := s.key(proto.KeyRight) // → 先把待定的九宮格鍵收成音節（照舊），但不接受補全
	if []rune(snap.Text())[len([]rune(snap.Text()))-1] == '風' {
		t.Fatalf("→ 接受了補全：%+v", snap)
	}
	if s.state("suggested") != "0" {
		t.Fatal("→ 鎖了補全詞")
	}
}

// 同音替換預覽只有 Tab 能接受；→ 不改字。
func TestRightArrowDoesNotAcceptHomophoneRewrite(t *testing.T) {
	s := homophoneSession(t)
	typeXiaolong(s)
	s.key(proto.KeyTab)
	if snap := s.key(proto.KeyRight); snap.Text() != "小龍" {
		t.Fatalf("→ 接受了同音替換：%+v", snap)
	}
}
