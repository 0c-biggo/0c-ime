package session

import (
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
)

// #386：組字區裡改選成對符號的一半，另一半跟著換：「（今天）」在「（」上按 ↓ 選「【」，後面的「）」變「】」。
// 只換同一段組字區裡配對的那一個；巢狀照層數找；另一半已經不是原本的配對（手動改過、打錯）或找不到時不動。
// 改後半時前半也跟著換（對稱）。

// pairSession 打出 ks（一般注音模式），游標移到第 at 個字之後；↓ 開在游標前的字（CandidateBeforeCursor）。
func pairSession(t *testing.T, at int, ks ...string) *Session {
	t.Helper()
	s := newSession()
	s.CandidateBeforeCursor = true
	for _, k := range ks {
		if k == "我" {
			typeSyl(s, "ㄨㄛˇ")
		} else {
			key(s, k)
		}
	}
	key(s, proto.KeyHome)
	for range at {
		key(s, proto.KeyRight)
	}
	return s
}

func TestSymbolPairFollowsReplacement(t *testing.T) {
	for _, tc := range []struct {
		name string
		keys []string
		at   int // ↓ 開在第 at 個字（從 1 數）
		pick string
		want string
	}{
		{"改前半", []string{"(", "我", ")"}, 1, "【", "【我】"},
		{"改後半，前半跟著換", []string{"(", "我", ")"}, 3, "〉", "〈我〉"},
		{"引號", []string{"[", "我", "]"}, 1, "『", "『我』"},
		{"左右不同字形的引號", []string{"[", "我", "]"}, 1, "“", "“我”"},
		{"單引號", []string{"[", "我", "]"}, 1, "‘", "‘我’"},
		{"巢狀：外層", []string{"(", "(", "我", ")", "我", ")"}, 1, "【", "【（我）我】"},
		{"巢狀：內層", []string{"(", "(", "我", ")", "我", ")"}, 2, "【", "（【我】我）"},
		{"巢狀：從內層後半", []string{"(", "(", "我", ")", "我", ")"}, 4, "】", "（【我】我）"},
		{"巢狀：從外層後半", []string{"(", "(", "我", ")", "我", ")"}, 6, "】", "【（我）我】"},
		{"「『 同一族一起算層數", []string{"[", "{", "我", "}", "]"}, 1, "﹁", "﹁『我』﹂"},
		{"不同族的括號各自配對", []string{"[", "(", "我", ")", "]"}, 1, "『", "『（我）』"},
		{"前後不成對不動", []string{"(", "我"}, 1, "【", "【我〕"}, // 後半另從 ` 選單插入 〕，見下
		{"找不到後半不動", []string{"(", "我"}, 1, "【", "【我"},
		{"後半在前面不算", []string{"我", ")", "(", "我"}, 3, "【", "我）【我"},
		{"找不到前半不動", []string{"我", ")"}, 2, "】", "我】"},
		{"另一族的後半不算配對", []string{"[", "我", ")"}, 1, "『", "『我）"},
		{"選回原符號不動", []string{"(", "我", ")"}, 1, "（", "（我）"},
	} {
		s := pairSession(t, tc.at, tc.keys...)
		if tc.name == "前後不成對不動" {
			// 從 ` 選單插入 〕（插入不是替換，不配對），組字區成了「（我〕」，再回頭改前半。
			key(s, proto.KeyEnd)
			key(s, "`")
			for symbolTab(s) != "括號引號" {
				key(s, proto.KeyTab)
			}
			pickText(t, s, "〕")
			key(s, proto.KeyHome)
			key(s, proto.KeyRight)
		}
		if snap := key(s, proto.KeyDown); snap.Candidates == nil {
			t.Fatalf("%s：↓ 沒開候選", tc.name)
		}
		snap := pickText(t, s, tc.pick)
		if snap.Text() != tc.want || snap.Commit != "" {
			t.Errorf("%s：得 %q，要 %q", tc.name, snap.Text(), tc.want)
			continue
		}
		if snap.Cursor.Rune != tc.at {
			t.Errorf("%s：游標應停在換掉的符號後面（%d），得 %d", tc.name, tc.at, snap.Cursor.Rune)
		}
		if got := key(s, proto.KeyEnter).Commit; got != tc.want {
			t.Errorf("%s：送出 %q，要 %q", tc.name, got, tc.want)
		}
	}
}

// ↑ 開的完整符號選單換成另一族的開括號：後半一樣跟著換成新的配對。
func TestSymbolPairFollowsSymbolMenu(t *testing.T) {
	s := pairSession(t, 1, "[", "我", "]")
	if snap := key(s, proto.KeyUp); snap.Candidates == nil || symbolTab(s) == "" {
		t.Fatal("↑ 應開符號選單")
	}
	if snap := pickText(t, s, "（"); snap.Text() != "（我）" {
		t.Fatalf("「 換成（：%q", snap.Text())
	}
	// 換成不是括號的符號：另一半不動。
	s = pairSession(t, 1, "(", "我", ")")
	key(s, proto.KeyUp)
	for symbolTab(s) != "標點" {
		key(s, proto.KeyTab)
	}
	if snap := pickText(t, s, "，"); snap.Text() != "，我）" {
		t.Fatalf("（ 換成，：%q", snap.Text())
	}
}

// Esc 取消不換；另一半換過之後 ↓ 照樣是它自己那一組。
func TestSymbolPairEscapeAndFollowUp(t *testing.T) {
	s := pairSession(t, 1, "(", "我", ")")
	key(s, proto.KeyDown)
	if snap := key(s, proto.KeyEscape); snap.Text() != "（我）" {
		t.Fatalf("Esc：%q", snap.Text())
	}
	key(s, proto.KeyDown)
	pickText(t, s, "《")
	key(s, proto.KeyEnd)
	snap := key(s, proto.KeyDown)
	if snap.Candidates == nil || snap.Candidates.Items[0].Text != "》" || snap.Candidates.Items[1].Text != "）" {
		t.Fatalf("換過的後半 ↓：%+v", snap.Candidates)
	}
	if s.model.Store.Total != 0 {
		t.Fatal("換符號不學詞")
	}
}

// 中英混打：全形括號照樣跟著換；跟著換的後半不留原本的半形（↓ 第二項，#232），以免列出不相干的 )。
// 只換一邊寬度（↓ 第二項的半形）不動另一半，見 TestMixedPairedClosingBracketDownOffersOtherWidth。
func TestSymbolPairMixedWidth(t *testing.T) {
	s := mixedSession()
	s.CandidateBeforeCursor = true
	mixedType(s, "ji3(DNS)")
	if got := s.snapshot().Text(); got != "我（DNS）" {
		t.Fatalf("前提：%q", got)
	}
	key(s, proto.KeyHome)
	key(s, proto.KeyRight)
	key(s, proto.KeyRight)
	key(s, proto.KeyDown)
	if snap := pickText(t, s, "【"); snap.Text() != "我【DNS】" {
		t.Fatalf("混打：%q", snap.Text())
	}
	key(s, proto.KeyEnd)
	snap := key(s, proto.KeyDown)
	for _, item := range snap.Candidates.Items {
		if item.Text == ")" {
			t.Fatalf("】 的 ↓ 不該有 )：%+v", snap.Candidates.Items)
		}
	}
}

// 神經選字開著時，換括號不重選中間已顯示的字（同 #303 的 keepLiteralEdit），兩半都換成新的。
func TestSymbolPairKeepsShownText(t *testing.T) {
	calls := 0
	s := neuralSession(&calls)
	s.CandidateBeforeCursor = true
	key(s, "(")
	typeSyl(s, "ㄈㄥ")
	typeSyl(s, "ㄐㄧㄥˇ")
	key(s, ")")
	before := []rune(s.snapshot().Text())
	if len(before) != 4 {
		t.Fatalf("前提：%q", string(before))
	}
	key(s, proto.KeyHome)
	key(s, proto.KeyRight)
	key(s, proto.KeyDown)
	want := "【" + string(before[1:3]) + "】"
	if snap := pickText(t, s, "【"); snap.Text() != want {
		t.Fatalf("得 %q，要 %q", snap.Text(), want)
	}
	if got := key(s, proto.KeyEnter).Commit; got != want {
		t.Fatalf("送出 %q，要 %q", got, want)
	}
}
