//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/fuzzy"
	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 精確讀音沒有像樣的詞、近音版本是常見詞時自動改字；改的字以「已修正」樣式標示。
func TestFuzzyAutoFixesWhenTheExactReadingHasNoWord(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed)
	snap := fzType(s, typed)
	if snap.Text() != "吃飯" {
		t.Fatalf("顯示 %q，應自動改成吃飯", snap.Text())
	}
	corrected := fzStyled(snap, proto.StyleCorrected)
	if corrected == "" {
		t.Errorf("自動修正的字要標示：%+v", snap.Preedit)
	}
	// 控制組：同樣的詞庫只開「僅供選字」，顯示不變。
	sel := fuzzySession(t, fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Select), sessiontest.FuzzyFillers(typed)...)
	if got := fzType(sel, typed).Text(); got == "吃飯" {
		t.Errorf("僅供選字不得自動改字：%q", got)
	}
}

// 一處有把握、另一處沒把握時，只改前者（每處各自比較）。
func TestFuzzyAutoJudgesEachChangeOnItsOwn(t *testing.T) {
	typed := "ㄘ ㄈㄢˋ ㄧㄣ"
	extra := []fzWord{{"嬴", "ㄧㄥ", 1e-2}}
	s := autoSession(t, autoConfig(fuzzy.CCh, fuzzy.EnEng), typed, extra...)
	got := fzType(s, typed).Text()
	if got != "吃飯因" {
		t.Fatalf("顯示 %q：吃飯 有把握要改，ㄧㄣ 只是小幅領先不改", got)
	}
}

// 只對設為 auto 的配對自動修正；其他配對（select）仍只供選字。
func TestFuzzyAutoOnlyAppliesToAutoPairs(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	cfg := fuzzy.Config{}.With(fuzzy.CCh, fuzzy.Select).With(fuzzy.ZZh, fuzzy.Auto)
	s := autoSession(t, cfg, typed)
	if got := fzType(s, typed).Text(); got == "吃飯" {
		t.Fatalf("select 配對不得自動改字：%q", got)
	}
	// 但 select 的行為仍在：近音候選照常出現。
	if _, ok := fzFind(fzList(s, 0, 2), "吃飯"); !ok {
		t.Error("auto 模式的候選視窗仍須合併近音（含 select 配對）")
	}
}

// F31：手選原音推翻自動修正，推翻後鎖定，繼續輸入也不被改回。
func TestFuzzyAutoCanBeOverriddenByAnExactPick(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed)
	if fzType(s, typed).Text() != "吃飯" {
		t.Fatal("前提：先自動改成吃飯")
	}
	items := fzList(s, 0, 1)
	var exact string
	for _, it := range items {
		if it.Note == "" && it.Text != "" && zhuyin.Syllable("ㄘ").Legal() {
			exact = it.Text
			break
		}
	}
	if exact == "" {
		t.Fatalf("候選沒有原音字：%v", navTexts(items))
	}
	fzSelect(t, s, 0, 1, exact)
	if got := s.send(proto.Request{Type: proto.Key, Key: "z"}).Text(); strings.Contains(got, "吃") {
		t.Fatalf("手選原音後不得再被自動改回近音：%q", got)
	}
	snap := s.send(proto.Request{Type: proto.Commit})
	if strings.Contains(snap.Commit, "吃") {
		t.Fatalf("提交 %q", snap.Commit)
	}
}

// 刪除再輸入、關閉設定：自動修正只是顯示，不留下任何狀態。
func TestFuzzyAutoLeavesNoLockAndFollowsEditing(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed)
	fzType(s, typed)
	if fzStyled(s.last, proto.StyleLocked) != "" {
		t.Fatalf("自動修正不得建立鎖定：%v", s.last.Preedit)
	}
	s.send(proto.Request{Type: proto.Key, Key: "Backspace"})
	if got := s.last.Text(); got == "吃飯" || got == "吃" {
		t.Fatalf("刪掉音節後顯示應重新解碼：%q", got)
	}
	if got := fzType(s, "ㄈㄢˋ").Text(); got != "吃飯" {
		t.Fatalf("重新輸入後再次自動修正：%q", got)
	}
}

// 自動修正的字不進學習：不記讀音、單字手選、片語、詞頻，也不當作拒絕。
func TestFuzzyAutoIsNotLearned(t *testing.T) {
	const typed = "ㄨㄛˇ ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed)
	if got := fzType(s, typed).Text(); got != "我吃飯" {
		t.Fatalf("前提：顯示 %q", got)
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "我吃飯" {
		t.Fatalf("提交 %q", got)
	}
	st := fzLearning(t, s)
	for k := range st.Readings {
		if strings.Contains(k, "吃") {
			t.Errorf("不得記個人讀音：%q", k)
		}
	}
	for ph := range st.Phrases {
		if strings.Contains(ph, "吃") || strings.Contains(ph, "飯") {
			t.Errorf("不得晉升片語：%q", ph)
		}
	}
	if st.Uni["吃飯"] != 0 || st.Uses["吃飯"] != 0 {
		t.Errorf("不得計詞頻：%v %v", st.Uni["吃飯"], st.Uses["吃飯"])
	}
	if len(st.Rejects) != 0 {
		t.Errorf("不得記拒絕：%v", st.Rejects)
	}
}

// 使用者鎖定永遠優先：與鎖定相交的處不改。手選原音的「吃」（它在詞庫裡也有 ㄘ 的讀音）之後，
// 更長的近音詞「吃飯」雖然也以「吃」開頭、字面相同，仍不得以換音路徑取代使用者的選擇。
func TestFuzzyAutoDoesNotTouchWhatTheUserLocked(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed, fzWord{"吃", "ㄘ", 1e-6})
	if fzStyled(fzType(s, typed), proto.StyleCorrected) != "吃飯" {
		t.Fatal("前提：先自動修正")
	}
	fzSelect(t, s, 0, 1, "吃")
	if got := s.last.Text(); got != "吃飯" {
		t.Fatalf("顯示 %q", got)
	}
	if fzStyled(s.last, proto.StyleCorrected) != "" || fzStyled(s.last, proto.StyleLocked) != "吃" {
		t.Fatalf("鎖定的位置不得再走自動修正的換音路徑：%+v", s.last.Preedit)
	}
}

// 精確讀音讀不出來的音節（ㄕㄨㄥˋ 不在音節表）：僅供選字時整段只能顯示原樣注音；
// auto 模式換成近音讀音，整段才有字；其他沒把握的處仍維持原音。
func TestFuzzyAutoReadsAnUnreadableSyllable(t *testing.T) {
	const typed = "ㄨㄛˇ ㄕㄨㄥˋ ㄒㄧㄣˋ"
	single := fzWord{"送", "ㄙㄨㄥˋ", 5e-4} // 真實詞庫每個合法音節都有單字
	s := autoSession(t, autoConfig(fuzzy.SSh), typed, single)
	snap := fzType(s, typed)
	if snap.Text() != "我送信" {
		t.Fatalf("顯示 %q，應把不在音節表的 ㄕㄨㄥˋ 讀成 ㄙㄨㄥˋ", snap.Text())
	}
	corrected := fzStyled(snap, proto.StyleCorrected)
	if corrected != "送信" {
		t.Errorf("自動修正的字要標示：%+v", snap.Preedit)
	}
	if got := s.send(proto.Request{Type: proto.Commit}).Commit; got != "我送信" {
		t.Fatalf("提交 %q", got)
	}
	sel := fuzzySession(t, fuzzy.Config{}.With(fuzzy.SSh, fuzzy.Select), sessiontest.FuzzyFillers(typed)...)
	if got := fzType(sel, typed).Text(); got == "我送信" {
		t.Fatalf("僅供選字不得自動改字：%q", got)
	}
}

// 無法讀出的音節一定換音，但同一段其他位置照常看門檻：ㄧㄣ 只是小幅領先，維持原音。
func TestFuzzyAutoRequiredSwapDoesNotLowerTheBarElsewhere(t *testing.T) {
	const typed = "ㄕㄨㄥˋ ㄒㄧㄣˋ ㄧㄣ"
	extra := []fzWord{{"嬴", "ㄧㄥ", 1e-2}, {"送", "ㄙㄨㄥˋ", 5e-4}}
	cfg := fuzzy.Config{}.With(fuzzy.SSh, fuzzy.Auto).With(fuzzy.EnEng, fuzzy.Auto)
	s := autoSession(t, cfg, typed, extra...)
	if got := fzType(s, typed).Text(); got != "送信因" {
		t.Fatalf("顯示 %q", got)
	}
}

// F36：敏感欄位與暫停學習。auto 只是顯示，什麼都不學；提交的文字等於畫面上的文字。
func TestFuzzyAutoInSensitiveFieldsAndPausedLearning(t *testing.T) {
	const typed = "ㄨㄛˇ ㄘ ㄈㄢˋ"
	for _, mode := range []string{"private", "paused"} {
		s := autoSession(t, autoConfig(fuzzy.CCh), typed)
		req := func(r proto.Request) proto.Snapshot {
			r.Private = mode == "private"
			return s.send(r)
		}
		if mode == "paused" {
			req(proto.Request{Type: proto.Pause, On: true})
		}
		var snap proto.Snapshot
		for _, y := range strings.Fields(typed) {
			for _, k := range layout.Standard.Keys(zhuyin.Syllable(y)) {
				snap = req(proto.Request{Type: proto.Key, Key: string(k)})
			}
		}
		if snap.Text() != "我吃飯" {
			t.Fatalf("%s：顯示 %q", mode, snap.Text())
		}
		if got := req(proto.Request{Type: proto.Commit}).Commit; got != "我吃飯" {
			t.Fatalf("%s：提交 %q，應等於畫面上的文字", mode, got)
		}
		st := fzLearning(t, s)
		if len(st.Readings) != 0 || len(st.Phrases) != 0 || len(st.Picked) != 0 || len(st.Uni) != 0 || len(st.Uses) != 0 {
			t.Errorf("%s：不得學習任何東西：%+v", mode, st)
		}
	}
}

// F36：標點、英數等字面符號是解碼邊界，近音修正不跨過它，也不把兩側併成一個詞。
func TestFuzzyAutoDoesNotCrossLiterals(t *testing.T) {
	const typed = "ㄘ ㄈㄢˋ"
	s := autoSession(t, autoConfig(fuzzy.CCh), typed)
	fzType(s, "ㄘ")
	fzLiteral(s, "1")
	snap := fzType(s, "ㄈㄢˋ")
	if strings.Count(snap.Text(), "1") != 1 {
		t.Fatalf("字面符號要留在畫面上：%q（preedit=%v）", snap.Text(), snap.Preedit)
	}
	if strings.Contains(snap.Text(), "吃飯") {
		t.Fatalf("不得跨過字面符號把兩側併成一個詞：%q", snap.Text())
	}
	// 同一段（不被字面符號隔開）照常自動修正，字面符號之前的一段不受影響。
	s2 := autoSession(t, autoConfig(fuzzy.CCh), typed)
	fzType(s2, "ㄨㄛˇ")
	fzLiteral(s2, "1")
	got := fzType(s2, typed).Text()
	if !strings.Contains(got, "吃飯") || !strings.HasPrefix(got, "我1") {
		t.Fatalf("字面符號後的整段仍應自動修正：%q", got)
	}
}
