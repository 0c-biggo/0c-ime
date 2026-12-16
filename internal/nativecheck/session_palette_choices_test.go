//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/emoji"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func TestPaletteStableSelectionAcrossRecentChangesAndPartialPage(t *testing.T) {
	s := paletteProbe(t)
	s.reading("ㄨㄛˇ")
	s.key("=")
	chosen := emoji.ID("😂")
	s.fixture("remember", "😂")
	if snap := s.send(proto.Request{Type: proto.Select, Index: chosen}); snap.Text() != "我😂" {
		t.Fatalf("open selection changed: %q", snap.Text())
	}
	if s.query("s\t0\t0,0,5") != "0" {
		t.Fatal("reopen session")
	}
	s.reading("ㄨㄛˇ")
	s.key("=")
	if snap := s.send(proto.Request{Type: proto.Select, Index: chosen}); snap.Text() != "我😂" {
		t.Fatalf("replay selection changed: %q", snap.Text())
	}
	x := paletteProbe(t)
	x.fixture("remember", "😅")
	x.key("=")
	x.fixture("short_page", "")
	if snap := x.key("6"); snap.Commit != "" || snap.Candidates == nil || len(x.store().EmojiRecent) != 1 {
		t.Fatal("empty grid slot selected a stable ID")
	}
}

func paletteProbe(t *testing.T) *touchProbe {
	t.Helper()
	// 僅顯示 Emoji、五欄排列。
	return openProbe(t, sessiontest.Basic, "s\t0\t262144,0,5")
}

func TestPaletteDirectSelectionAndEscapes(t *testing.T) {
	// 開啟標點模型並記錄呼叫次數。
	s := openProbe(t, sessiontest.Basic, "s\t0\t266240,0,5")
	composing := func() bool { return s.query("touch_probe\tcomposing\t") == "1" }
	if snap := s.key("="); snap.Candidates == nil || snap.Candidates.Columns != 5 || !composing() {
		t.Fatalf("palette: %+v", snap)
	}
	snap := s.key("1")
	if snap.Commit != "😀" || snap.Text() != "" || snap.Candidates != nil || !snap.PersonalChanged {
		t.Fatalf("selection: %+v", snap)
	}
	if s.query("calls\t\t") != "0" {
		t.Fatal("direct palette choice invoked punctuation")
	}
	if st := s.store(); len(st.EmojiRecent) != 1 || st.Total != 0 || len(st.English) != 0 {
		t.Fatal("palette order polluted word learning")
	}
	if snap := s.key(proto.KeyEnter); snap.Commit != "" {
		t.Fatal("duplicate commit")
	}
	s.key("=")
	if snap := s.key("="); snap.Commit != "=" || snap.Text() != "" || snap.Candidates != nil || composing() || len(s.store().EmojiRecent) != 1 {
		t.Fatalf("escape: %+v", snap)
	}
	s.key("=")
	if snap := s.key(proto.KeyEscape); snap.Commit != "" || snap.Candidates != nil || composing() {
		t.Fatalf("cancel: %+v", snap)
	}
	s.restart("s\t0\t524288")
	if snap := s.key("="); snap.Handled || snap.Candidates != nil {
		t.Fatal("disabled trigger captured input")
	}
	s.restart("s\t0\t262144,0,5")
	s.send(proto.Request{Type: proto.Mode, On: true})
	if snap := s.key("="); snap.Handled || snap.Candidates != nil {
		t.Fatal("English trigger captured input")
	}
}

func TestEmojiGraphemeEditingAndOffsets(t *testing.T) {
	for _, text := range []string{"👨‍👩‍👧‍👦", "👍🏽", "🇹🇼", "❤️", "1️⃣", "𠮷"} {
		t.Run(text, func(t *testing.T) {
			s := openProbe(t, sessiontest.Basic, "s\t0\t0")
			s.reading("ㄨㄛˇ")
			s.fixture("literal", text)
			after := s.observedSnapshot(t, "view")
			if text == "👨‍👩‍👧‍👦" && after.Cursor.UTF16 != 12 {
				t.Fatalf("UTF16=%d", after.Cursor.UTF16)
			}
			if snap := s.key(proto.KeyLeft); snap.Cursor.Rune != 1 {
				t.Fatalf("split cluster: %+v", snap.Cursor)
			}
			s.key(proto.KeyRight)
			if snap := s.key(proto.KeyBackspace); snap.Text() != "我" {
				t.Fatalf("backspace=%q", snap.Text())
			}
			s.fixture("literal", text)
			s.key(proto.KeyLeft)
			if snap := s.key(proto.KeyDelete); snap.Text() != "我" {
				t.Fatalf("delete=%q", snap.Text())
			}
		})
	}
}

func TestPalettePlatformLayoutAndLiteralReselection(t *testing.T) {
	s := paletteProbe(t)
	s.send(proto.Request{Type: proto.Display, Columns: 1})
	s.key("=")
	if s.last.Candidates.Columns != 0 {
		t.Fatal("native display ignored")
	}
	s.key(proto.KeyDown)
	if s.last.Candidates.Highlight != 1 {
		t.Fatal("native navigation mismatch")
	}
	s.key(proto.KeyEscape)
	s.reading("ㄨㄛˇ")
	s.fixture("literal", "👨‍👩‍👧‍👦")
	s.send(proto.Request{Type: proto.Cursor, To: 4})
	if s.last.Cursor.Rune != 1 {
		t.Fatal("cursor inside family cluster")
	}
	s.key(proto.KeyDown)
	if snap := s.key("1"); snap.Text() != "我👨‍👩‍👧‍👦" {
		t.Fatalf("reselection split emoji: %q", snap.Text())
	}
}

// 「我的片語」分頁只在 0.2.0 開關打開、而且有片語時出現；三頁循環。長片語截斷顯示、插入完整內容；
// 含換行的片語直接提交。
func TestPalettePhrasesTab(t *testing.T) {
	s := paletteProbe(t)
	v := vocab.New()
	if _, err := v.Add([]vocab.Entry{{Text: "世傑", Readings: []string{"ㄕˋ ㄐㄧㄝˊ"}}}, vocab.SourceManual, 0); err != nil {
		t.Fatal(err)
	}
	long := "台北市信義區市府路一號，靈犀注音客服團隊收，謝謝您的來信"
	if _, err := v.AddPhrases([]string{"——", long, "第一行\n第二行"}, vocab.SourceManual, 0); err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	if err := v.Save(&data); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dataWrite(t, dir, "vocab.json", data.Bytes())
	if s.query("custom\t"+filepath.Join(dir, "vocab.json")+"\t") != "0" {
		t.Fatal("load phrases")
	}
	s.key("=")
	if snap := s.key(proto.KeyBackTab); snap.Candidates.Kind != "kaomoji" {
		t.Fatalf("開關關閉：只有兩頁：%q", snap.Candidates.Kind)
	}
	s.key(proto.KeyEscape)

	s.fixture("vocab_keys", "1")
	s.key("=")
	snap := s.key(proto.KeyBackTab)
	if snap.Candidates.Kind != "phrases" || snap.Candidates.Title != "Tab → Emoji" || snap.Candidates.Columns != 0 {
		t.Fatalf("三頁循環，Shift＋Tab 從 Emoji 到我的片語：%+v", snap.Candidates)
	}
	items := snap.Candidates.Items
	if len(items) != 3 || items[0].Text != "——" || items[1].Text == long || len([]rune(items[1].Text)) != 24 || []rune(items[1].Text)[23] != '…' || items[2].Text != "第一行⏎第二行" || items[0].ID != (2<<20)+1 {
		t.Fatalf("片語顯示：%+v", items)
	}
	s.key(proto.KeyEscape)
	s.reading("ㄨㄛˇ")
	s.key("=") // 還沒選過：開在 Emoji
	s.key(proto.KeyBackTab)
	if snap := s.key("2"); snap.Text() != "我"+long || s.store().PaletteTab != "phrases" {
		t.Fatalf("插入完整片語：%q %q", snap.Text(), s.store().PaletteTab)
	}
	if len(s.store().EmojiRecent) != 0 {
		t.Fatal("片語不進表情排序")
	}
	s.key(proto.KeyEnter)
	s.reading("ㄨㄛˇ")
	s.key("=") // 上次選片語：開在我的片語
	if snap := s.key("3"); snap.Commit != "我第一行\n第二行" {
		t.Fatalf("含換行的片語連同組字直接提交：%+v", snap)
	}
	// 片語刪光或開關關掉：記住的分頁不存在時開 Emoji。
	s.fixture("vocab_keys", "0")
	if snap := s.key("="); snap.Candidates.Kind != "emoji" {
		t.Fatalf("%q", snap.Candidates.Kind)
	}
}
