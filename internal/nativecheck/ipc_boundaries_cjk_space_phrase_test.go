//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #365：「我的片語」是使用者自己寫好的內容，自動加空格不改它；英文、數字都一樣（#273 原本整個送出字串一起補）。

var spacingPhrases = []string{"台北市信義路5段7號", "統編12345678", "我的Email是a@b.c", "ABC", "第2版", "有50%的人"}

// phraseSpaceSession：有「我的片語」的 session；latin、digits 是自動加空格的兩個開關。
func phraseSpaceSession(t *testing.T, latin, digits bool) *sessionBox {
	t.Helper()
	s := paletteSession(t, spacingFlags(latin, digits))
	addSpacingPhrases(t, s, spacingPhrases...)
	return s
}

func addSpacingPhrases(t *testing.T, s *sessionBox, phrases ...string) {
	t.Helper()
	if r := s.engine.vocab(proto.VocabRequest{Op: proto.VocabPhraseAdd, Texts: phrases}); !r.OK || !r.Changed {
		t.Fatalf("加入片語失敗：%+v", r)
	}
}

// 再用觸控的字面替換送出相同文字，確認上一段的片語不會阻止補空格。
func checkSpacingReset(t *testing.T, s *sessionBox, raw, want string) {
	t.Helper()
	if got := spaceLiteral(t, s, raw); got != want {
		t.Fatalf("片語狀態殘留，送出 %q，要 %q", got, want)
	}
}

// pickPhrase 開 = 選單、切到「我的片語」、選第 n 個（從 1 起）。
func pickPhrase(t *testing.T, s *sessionBox, n int) proto.Snapshot {
	t.Helper()
	if c := s.key("=").Candidates; c == nil || c.Kind != "phrases" {
		if snap := s.key(proto.KeyBackTab); snap.Candidates == nil || snap.Candidates.Kind != "phrases" {
			t.Fatalf("我的片語：%+v", snap.Candidates)
		}
	}
	return s.key(string(rune('0' + n)))
}

// 沒在組字時選片語：直接送出，內容跟片語一模一樣。三種設定都一樣。
func TestCJKSpaceLeavesPhrasesAsWritten(t *testing.T) {
	for _, mode := range []struct{ latin, digits bool }{{false, false}, {true, false}, {true, true}, {false, true}} {
		s := phraseSpaceSession(t, mode.latin, mode.digits)
		for i, phrase := range spacingPhrases {
			if snap := pickPhrase(t, s, i+1); snap.Commit != phrase {
				t.Errorf("latin=%v digits=%v：片語 %q 送出 %q", mode.latin, mode.digits, phrase, snap.Commit)
			}
			if i == 4 && mode.digits {
				checkSpacingReset(t, s, phrase, "第 2 版")
			}
			if i == 2 && mode.latin {
				checkSpacingReset(t, s, phrase, "我的 Email 是 a@b.c")
			}
		}
	}
}

// 組字中選片語：片語內部照原樣；片語跟前後的字相接的地方照一般規則補。
func TestCJKSpacePhraseBoundariesFollowTheRules(t *testing.T) {
	for _, tc := range []struct {
		phrase        int // spacingPhrases 的第幾個（從 1 起）
		latin, digits bool
		want          string
	}{
		{4, true, true, "我 ABC 想"}, // 「用」＋片語「ABC」→「用 ABC」
		{4, true, false, "我 ABC 想"},
		{4, false, false, "我ABC想"},
		{1, true, true, "我台北市信義路5段7號想"},     // 內部的數字不補；兩邊都是漢字，本來就不補
		{2, true, true, "我統編12345678 想"},    // 片語最後的數字跟後面的字之間是邊界，照補
		{2, true, false, "我統編12345678想"},    // 只補英文時數字旁不補
		{3, true, true, "我我的Email是a@b.c 想"}, // 內部的 Email 不補；最後的 c 跟後面的字之間照補
		{3, true, false, "我我的Email是a@b.c 想"},
		{6, true, true, "我有50%的人想"},
	} {
		s := phraseSpaceSession(t, tc.latin, tc.digits)
		s.reading("ㄨㄛˇ")
		if snap := pickPhrase(t, s, tc.phrase); snap.Commit != "" || snap.Text() != "我"+spacingPhrases[tc.phrase-1] {
			t.Fatalf("片語留在組字裡，照原樣顯示：%+v", snap)
		}
		s.reading("ㄒㄧㄤˇ")
		if snap := s.key(proto.KeyEnter); snap.Commit != tc.want {
			t.Errorf("片語 %q latin=%v digits=%v：送出 %q，要 %q", spacingPhrases[tc.phrase-1], tc.latin, tc.digits, snap.Commit, tc.want)
		}
	}
}

// 兩則片語相連：各自內部照原樣，兩則之間是邊界。片語開在組字最前面時，它跟後面打的字之間也是邊界。
func TestCJKSpaceBetweenTwoPhrases(t *testing.T) {
	s := phraseSpaceSession(t, true, true)
	s.reading("ㄨㄛˇ")
	pickPhrase(t, s, 4) // ABC
	pickPhrase(t, s, 2) // 統編12345678
	if snap := s.key(proto.KeyEnter); snap.Commit != "我 ABC 統編12345678" {
		t.Fatalf("兩則片語：%q", snap.Commit)
	}
}

// 同樣的字自己打（不是從片語選的）照一般規則補；片語送出之後，下一段手打的同樣文字也照補。
func TestCJKSpaceOnlyProtectsPickedPhrases(t *testing.T) {
	typed := func(s *sessionBox) string {
		s.reading("ㄨㄛˇ")
		s.send(proto.Request{Type: proto.Toggle})
		s.typeKeys("2")
		s.send(proto.Request{Type: proto.Toggle})
		s.reading("ㄒㄧㄤˇ")
		return s.key(proto.KeyEnter).Commit
	}
	s := phraseSpaceSession(t, true, true)
	if got := typed(s); got != "我 2 想" {
		t.Fatalf("手打：%q", got)
	}
	if snap := pickPhrase(t, s, 5); snap.Commit != "第2版" {
		t.Fatalf("片語：%q", snap.Commit)
	}
	if got := typed(s); got != "我 2 想" {
		t.Fatalf("片語送出後再手打：%q", got)
	}
	// 選了片語又按 Esc 取消整段組字：之後不再記得那則片語。
	s.reading("ㄨㄛˇ")
	pickPhrase(t, s, 5)
	s.key(proto.KeyEscape)
	if s.composing() {
		t.Fatal("取消後仍在組字")
	}
	checkSpacingReset(t, s, "第2版", "第 2 版")
}

// 選進來之後又改過的片語不再是原樣：照一般規則補。
func TestCJKSpaceEditedPhraseIsOrdinaryText(t *testing.T) {
	s := phraseSpaceSession(t, true, true)
	s.reading("ㄨㄛˇ")
	pickPhrase(t, s, 1)
	s.key(proto.KeyBackspace) // 刪掉「號」
	if snap := s.key(proto.KeyEnter); snap.Commit != "我台北市信義路 5 段 7" {
		t.Fatalf("改過的片語：%q", snap.Commit)
	}
}

// 含換行的片語連同前面的組字直接送出：片語內部（含換行前後）照原樣，跟前面組字之間照補。
func TestCJKSpacePhraseWithNewline(t *testing.T) {
	s := paletteSession(t, ipcLatinSpace|ipcDigitSpace)
	addSpacingPhrases(t, s, "TEL:02電話\n第2行")
	s.reading("ㄨㄛˇ")
	if snap := pickPhrase(t, s, 1); snap.Commit != "我 TEL:02電話\n第2行" {
		t.Fatalf("含換行的片語：%q", snap.Commit)
	}
}

// 輸出簡體字：送出的是轉換後的片語，一樣不補。
func TestCJKSpacePhraseWithSimplifiedOutput(t *testing.T) {
	s := simplifiedSpaceBox(t, ipcLatinSpace|ipcDigitSpace)
	addSpacingPhrases(t, s, "統編12345678號ABC樓")
	const want = "统编12345678号ABC楼"
	if snap := pickPhrase(t, s, 1); snap.Commit != want {
		t.Fatalf("直接送出：%q，要 %q", snap.Commit, want)
	}
	s.reading("ㄐㄧˋ ㄏㄨㄚˋ")
	pickPhrase(t, s, 1)
	s.reading("ㄐㄧˋ ㄏㄨㄚˋ")
	if snap := s.key(proto.KeyEnter); snap.Commit != "计划"+want+"计划" {
		t.Fatalf("組字中：%q", snap.Commit)
	}
}

// 私人欄位本來就不補；片語照原樣。
func TestCJKSpacePhraseInPrivateField(t *testing.T) {
	s := phraseSpaceSession(t, true, true)
	s.send(proto.Request{Type: proto.Key, Key: "j", Private: true})
	s.send(proto.Request{Type: proto.Key, Key: "i", Private: true})
	s.send(proto.Request{Type: proto.Key, Key: "3", Private: true})
	s.send(proto.Request{Type: proto.Toggle, Private: true})
	s.send(proto.Request{Type: proto.Key, Key: "2", Private: true})
	if got := s.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter, Private: true}).Commit; got != "我2" {
		t.Fatalf("私人欄位：%q", got)
	}
}

// 「我的詞彙」裡一般的自訂詞（不是片語）照一般規則補。
func TestCJKSpaceStillSpacesCustomWords(t *testing.T) {
	s := spaceSession(t, ipcLatinSpace|ipcDigitSpace)
	addEnglishVocab(t, s, "kubectl")
	s.typeKeys("ji3kubectlsu3")
	if got := s.key(proto.KeyEnter).Commit; got != "我 kubectl 你" {
		t.Fatalf("自訂的英文詞：%q", got)
	}
}
