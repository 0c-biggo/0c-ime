//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"encoding/json"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func previewHost(t *testing.T, words sessionWords, options string) (*ipcHost, uint64) {
	t.Helper()
	zhuyinOnly(t, "打字時預覽候選")
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"selection":"statistical","auto_candidates":true`+options+`}`))
	h := runHost(t, nativeHost(t), root, sessionData(t, words))
	if got := h.op("health").Info["auto_candidates"]; got != "true" {
		t.Fatalf("auto_candidates = %q", got)
	}
	return h, h.op("open").Session
}

func previewSelect(t *testing.T, h *ipcHost, id uint64, item proto.CandidateItem) *proto.Snapshot {
	t.Helper()
	return exchange(t, h.c, ipc.Envelope{Op: ipc.OpHandle, Session: id, Req: &proto.Request{Type: proto.Select, Index: item.ID}}).Snapshot
}

func checkPreview(t *testing.T, a *proto.Snapshot, text string) *proto.CandidateList {
	t.Helper()
	c := a.Candidates
	if a.Text() != text || !a.Handled || a.Commit != "" || c == nil || !c.Preview || c.AutoListed || c.StepKeys ||
		c.Highlight != -1 || c.Title != "Shift＋數字選字 · Esc 收起" || len(c.Items) == 0 || c.Items[0].Key != "1" {
		t.Fatalf("%q 應預覽可用 Shift＋數字選的候選：%+v，%+v", text, a, c)
	}
	return c
}

// #156：讓候選跟著組字更新，Shift＋數字選完仍能繼續組句。
func TestAutoCandidates(t *testing.T) {
	h, id := previewHost(t, sessiontest.Basic, `,"selection_keys":"asdfghjkl;"`)
	c := checkPreview(t, h.keys(id, "r", "u", "/", "3"), "景")
	if len(c.Items) < 2 || c.Items[1].Text != "井" || c.Items[1].Key != "2" {
		t.Fatalf("預覽固定標數字：%+v", c)
	}
	if a := previewSelect(t, h, id, c.Items[1]); a.Text() != "井" || a.Candidates != nil || a.Commit != "" {
		t.Fatalf("Shift＋2 應收起候選並繼續組句：%+v", a)
	}
	checkPreview(t, h.keys(id, "j", "i", "3"), "井我")
	if a := h.keys(id, proto.KeyEnter); a.Commit != "井我" || a.Candidates != nil {
		t.Fatalf("續打後整句送出：%+v", a)
	}
	checkPreview(t, h.keys(id, "r", "u", "/", "3"), "井")
	if c := h.keys(id, proto.KeyDown).Candidates; c == nil || c.Preview || c.Highlight != 0 || c.Items[0].Key != "a" {
		t.Fatalf("↓ 切一般選字，恢復自訂選字鍵：%+v", c)
	}
	if a := h.keys(id, "a"); a.Candidates != nil || a.Text() == "" || a.Commit != "" {
		t.Fatalf("一般選字後應收起：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesPunctuation(t *testing.T) {
	h, id := previewHost(t, sessiontest.Basic, "")
	checkPreview(t, h.keys(id, "j", "i", "3"), "我")
	if a := h.keys(id, "1"); a.Text() != "我ㄅ" || a.Candidates != nil {
		t.Fatalf("沒按 Shift 的數字仍打注音：%+v", a)
	}
	checkPreview(t, h.keys(id, proto.KeyBackspace), "我")
	if a := h.keys(id, proto.KeyEscape); a.Candidates != nil || a.Text() != "我" || a.Commit != "" {
		t.Fatalf("Esc 只收起預覽：%+v", a)
	}
	if a := h.keys(id, "!"); a.Text() != "我！" || a.Candidates != nil {
		t.Fatalf("Esc 後 Shift＋1 應恢復標點：%+v", a)
	}
	if c := h.keys(id, proto.KeyDown).Candidates; c == nil || c.Preview {
		t.Fatalf("仍能按 ↓ 選其他標點：%+v", c)
	}
	h.keys(id, proto.KeyEscape, proto.KeyEnter)
	checkPreview(t, h.keys(id, "j", "i", "3"), "我")
	if a := h.keys(id, "$"); a.Text() != "我$" || a.Candidates != nil {
		t.Fatalf("沒有第四個候選時 Shift＋4 照原樣打符號：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesPage(t *testing.T) {
	h, id := previewHost(t, sessiontest.Many, "")
	first := checkPreview(t, h.keys(id, "g", "4"), "是")
	if first.Page != 0 || first.Pages != 2 || len(first.Items) != 10 || first.Items[9].Key != "0" {
		t.Fatalf("第一頁：%+v", first)
	}
	next := checkPreview(t, h.keys(id, proto.KeyPageDown), "是")
	if next.Page != 1 || next.Items[0].ID != len(first.Items) {
		t.Fatalf("第二頁：%+v", next)
	}
	if c := checkPreview(t, h.keys(id, proto.KeyPageUp), "是"); c.Page != 0 {
		t.Fatalf("翻回第一頁：%+v", c)
	}
	if a := previewSelect(t, h, id, first.Items[9]); a.Candidates != nil || a.Text() != first.Items[9].Text {
		t.Fatalf("Shift＋0 選第十項：%+v", a)
	}
	h.keys(id, proto.KeyEscape, "g", "4", proto.KeyPageDown)
	if a := previewSelect(t, h, id, next.Items[0]); a.Candidates != nil || a.Text() != next.Items[0].Text {
		t.Fatalf("Shift＋1 選第二頁第一項：%+v", a)
	}
	h.keys(id, proto.KeyEscape, "g", "4")
	do := func(kind string, index int) *proto.Snapshot {
		return exchange(t, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &proto.Request{Type: kind, Index: index}}).Snapshot
	}
	page := checkPreview(t, do(proto.Page, 1), "是")
	if a := do(proto.Select, page.Items[0].ID); a.Text() != page.Items[0].Text || a.Commit != "" || a.Candidates != nil {
		t.Fatalf("滑鼠翻頁、點選：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesToneless(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"toneless":true`)
	if a := h.keys(id, "s"); a.Candidates != nil || a.Text() != "ㄋ" {
		t.Fatalf("尚未成音：%+v", a)
	}
	checkPreview(t, h.keys(id, "u"), "ㄋㄧ")
	checkPreview(t, h.keys(id, "3"), "你")
	if a := h.keys(id, "c"); a.Text() != "你ㄏ" || a.Candidates != nil {
		t.Fatalf("續打時應收起上一個字的候選：%+v", a)
	}
	checkPreview(t, h.keys(id, "l"), "你ㄏㄠ")
	if a := h.keys(id, proto.KeyBackspace); a.Text() != "你ㄏ" || a.Candidates != nil {
		t.Fatalf("Backspace 應退一個注音：%+v", a)
	}
	h.keys(id, proto.KeyEscape, proto.KeyEscape)
	c := checkPreview(t, h.keys(id, "s", "u"), "ㄋㄧ")
	if len(c.Items) < 2 || c.Items[1].Text != "泥" {
		t.Fatalf("未按聲調時預覽所有聲調：%+v", c)
	}
	if a := previewSelect(t, h, id, c.Items[1]); a.Text() != "泥" || a.Candidates != nil || a.Commit != "" {
		t.Fatalf("Shift＋2 確認沒打聲調的音節：%+v", a)
	}
	if a := h.keys(id, "c", "l", "3", proto.KeyEnter); a.Commit != "泥好" {
		t.Fatalf("續打時保留手選：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesCompletion(t *testing.T) {
	h, id := previewHost(t, sessiontest.Completion, "")
	a := h.keys(id, "s", "u", "3", "u", "6", "x", "j", "4", "g", "j", "p", "4")
	checkPreview(t, a, "你一路順")
	if a.Suggestion != "風" {
		t.Fatalf("預覽時應保留補全提示：%+v", a)
	}
	if a := h.keys(id, proto.KeyTab, proto.KeyEnter); a.Commit != "你一路順風" {
		t.Fatalf("Tab 照常補全：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesDefaultOff(t *testing.T) {
	h := runHost(t, nativeHost(t), hostDir(t), sessionData(t, sessiontest.Basic))
	if got := h.op("health").Info["auto_candidates"]; got != "false" {
		t.Fatalf("預設關閉，auto_candidates = %q", got)
	}
	id := h.op("open").Session
	if a := h.keys(id, "r", "u", "/", "3"); a.Candidates != nil || a.Text() != "景" {
		t.Fatalf("預設不主動顯示候選：%+v", a)
	}
	if a := h.keys(id, "!", proto.KeyEnter); a.Commit != "景！" {
		t.Fatalf("Shift＋1 照常輸入標點：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesTabCycle(t *testing.T) {
	zhuyinOnly(t, "打字時預覽候選")
	var cfg map[string]any
	if err := json.Unmarshal(profileData(t, "mcbopomofo"), &cfg); err != nil {
		t.Fatal(err)
	}
	cfg["auto_candidates"] = true
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	root := hostDir(t)
	hostSettings(t, root, raw)
	h := runHost(t, nativeHost(t), root, sessionData(t, sessiontest.Basic))
	id := h.op("open").Session
	checkPreview(t, h.keys(id, "r", "u", "/", "3"), "景")
	if a := h.keys(id, proto.KeyTab); a.Text() != "井" || a.Candidates != nil {
		t.Fatalf("Tab 仍換下一字：%+v", a)
	}
	if a := h.keys(id, proto.KeyBackTab); a.Text() != "景" || a.Candidates != nil {
		t.Fatalf("Shift＋Tab 仍換上一字：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

func TestAutoCandidatesLiteralSymbols(t *testing.T) {
	h, id := previewHost(t, sessiontest.Basic, "")
	checkPreview(t, h.keys(id, "r", "u", "/", "3"), "景")
	if a := h.keys(id, "!"); a.Text() != "景！" || a.Candidates != nil {
		t.Errorf("收到驚嘆號應照常打標點：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}
