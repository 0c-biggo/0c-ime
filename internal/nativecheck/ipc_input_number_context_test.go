//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestMixedMeasureAfterLiteralNumber(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"15 jo4", "15 位"},
		{"15 m06", "15 元"},
		{"18 ek4", "八個"}, // #162：18 接空白是八，接著打的字一起解碼
		{"15 ek4", "15 個"},
		{"15 su06", "15 年"},
		{"5m,4", "5月"}, // #162：單鍵的 5 接空白是之，要數字＋量詞不空格打，或先按 Enter
		{"10 2u03", "10 點"},
		{"ji3u.3 15 ek4", "我有 15 個"},
		{"ji3u.3 12 ek4", "我有 12 個"}, // 「中文＋空白」的數字留白寫法維持數字，量詞也要對
		{"2024 su06", "2024 年"},
		{"2024su06", "2024年"}, // 不空格也一樣
		{"hello 15 jo4", "hello 15 位"},
	} {
		s := openBox(t, sessiontest.NumberContext, ipcMixedInput)
		if snap := s.typeKeys(tc.keys); snap.Text() != tc.want {
			t.Errorf("%q 顯示 %q，要 %q", tc.keys, snap.Text(), tc.want)
		}
		if got := s.key(proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%q 提交 %q，要 %q", tc.keys, got, tc.want)
		}
	}
}

// 數字語境只影響數字後面的那一段；不是量詞的中文、非數字字面、數字鍵拼成的中文與原樣注音都不變。
func TestMixedNumberContextLeavesOtherTextAlone(t *testing.T) {
	for _, tc := range []struct{ keys, want string }{
		{"iPhone 15 cp3cl3", "iPhone 15 很好"},
		{"hello 5 c.4", "hello 之後"}, // #134／#162：5 接空白是之
		{"5 c.4", "之後"},
		{"15 ji3", "15 我"},
		{"hello jo4", "hello 為"}, // 英文後面不是數字：句首語境
		{"jo4", "為"},
		{"ji3 jo4", "我 為"},
		{"A4 jo4", "A4 為"}, // 字母開頭的型號（A4、mp3）不當數量
	} {
		s := openBox(t, sessiontest.NumberContext, ipcMixedInput)
		if snap := s.typeKeys(tc.keys); snap.Text() != tc.want {
			t.Errorf("%q 顯示 %q，要 %q", tc.keys, snap.Text(), tc.want)
		}
	}
}

// 一般模式（未開混打）：數字鍵盤在組字中插入的半形數字後面接量詞，同樣以數字當語境。
func TestKeypadNumberThenMeasure(t *testing.T) {
	s := openBox(t, sessiontest.NumberContext, 0)
	s.reading("ㄨㄛˇ")
	s.reading("ㄧㄡˇ")
	s.key("KP2")
	s.key("KP0")
	if snap := s.reading("ㄍㄜˋ"); snap.Text() != "我有20個" {
		t.Fatalf("數字鍵盤的 20 後面接 ㄍㄜˋ：%q", snap.Text())
	}
	// 關閉「空白鍵選字」時，數字後面可以先打一個空白。
	p := basicStyle()
	p.Behavior.SpaceSelects = false
	s = openStyledBox(t, sessiontest.NumberContext, 0, p)
	s.reading("ㄨㄛˇ")
	s.reading("ㄧㄡˇ")
	s.key("KP2")
	s.key("KP0")
	s.key(" ")
	if snap := s.reading("ㄨㄟˋ"); snap.Text() != "我有20 位" {
		t.Fatalf("數字＋空白後面接 ㄨㄟˋ：%q", snap.Text())
	}
}

// 候選視窗與畫面同一個語境：數字後面開 ㄨㄟˋ 的候選，第一個是「位」。
func TestNumberContextOrdersCandidates(t *testing.T) {
	s := openBox(t, sessiontest.NumberContext, ipcMixedInput)
	s.typeKeys("15 jo4")
	snap := s.key(proto.KeyDown)
	if snap.Candidates == nil || len(snap.Candidates.Items) == 0 || snap.Candidates.Items[0].Text != "位" {
		t.Fatalf("候選：%+v", snap.Candidates)
	}
}

// 數字語境只用在解碼，不寫進學習：提交「15 位」後，學到的左鄰不是任何中文數詞。
func TestNumberContextIsNotLearned(t *testing.T) {
	s := openBox(t, sessiontest.NumberContext, ipcMixedInput)
	s.typeKeys("15 jo4")
	s.key(proto.KeyEnter)
	s.engine.advance(s.engine.conn)
	var st struct{ Ctx map[string]float64 }
	if err := json.Unmarshal(dataRead(t, filepath.Dir(s.engine.user), "user.json"), &st); err != nil {
		t.Fatal(err)
	}
	for _, left := range sessiontest.NumberLefts {
		if st.Ctx[left] != 0 {
			t.Fatalf("學到以 %q 為左鄰的計數", left)
		}
	}
}
