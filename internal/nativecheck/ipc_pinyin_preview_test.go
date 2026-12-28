//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"slices"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// #156：無調全拼先在副本上收音。選取前保留原字母，候選與按 ↓ 相同。
func TestPinyinPreview(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"keyboard_layout":"pinyin","toneless":true`)
	if a := h.keys(id, "n"); a.Candidates != nil || a.Text() != "n" || a.Bell {
		t.Fatalf("聲母尚不能收音：%+v", a)
	}
	c := checkPreview(t, h.keys(id, "i"), "ni")
	if a := h.keys(id, proto.KeyDown); a.Text() != "你" || a.Candidates == nil || a.Candidates.Preview || !slices.Equal(c.Items, a.Candidates.Items) {
		t.Fatalf("預覽與 ↓ 選字應相同：%+v，%+v", c, a.Candidates)
	}
	h.keys(id, proto.KeyEscape, proto.KeyEscape)
	c = checkPreview(t, h.keys(id, "n", "i"), "ni")
	if len(c.Items) < 2 || c.Items[1].Text != "泥" {
		t.Fatalf("ni 應列出不同聲調：%+v", c)
	}
	req := proto.Request{Type: proto.Select, Index: c.Items[1].ID}
	if a := exchange(t, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &req}).Snapshot; a.Text() != "泥" || a.Commit != "" || a.Candidates != nil {
		t.Fatalf("選取才將 ni 換成泥：%+v", a)
	}
	checkPreview(t, h.keys(id, "h", "a", "o"), "泥hao")
	if a := h.keys(id, "3", proto.KeyEnter); a.Commit != "泥好" {
		t.Fatalf("續打時保留手選並能補聲調：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestPinyinPreviewEditing(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"keyboard_layout":"pinyin","toneless":true`)
	checkPreview(t, h.keys(id, "n", "i"), "ni")
	if a := h.keys(id, "q"); a.Candidates != nil || a.Text() != "niq" || a.Bell {
		t.Fatalf("拼不成音節時保留按鍵並收起舊候選：%+v", a)
	}
	checkPreview(t, h.keys(id, proto.KeyBackspace), "ni")
	if a := h.keys(id, proto.KeyEscape); a.Text() != "ni" || a.Candidates != nil {
		t.Fatalf("Esc 只關閉預覽：%+v", a)
	}
	checkPreview(t, h.keys(id, "h", "a", "o"), "nihao")
	if a := h.keys(id, " "); a.Commit != "你好" || a.Text() != "" || a.Candidates != nil {
		t.Fatalf("接著拼音再按空白送出：%+v", a)
	}
	checkPreview(t, h.keys(id, "n", "i"), "ni")
	if a := h.keys(id, proto.KeyEscape, proto.KeyEscape); a.Text() != "" || a.Commit != "" {
		t.Fatalf("再按 Esc 取消未收拼音：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestPinyinPreviewXiaohe(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"keyboard_layout":"xiaohe","toneless":true`)
	checkPreview(t, h.keys(id, "n", "i"), "你")
	checkPreview(t, h.keys(id, "2"), "泥")
	if a := h.keys(id, "h"); a.Candidates != nil || a.Text() != "泥h" {
		t.Fatalf("小鶴雙拼第一鍵不重開前一字候選：%+v", a)
	}
	checkPreview(t, h.keys(id, "c"), "泥好")
	if a := h.keys(id, " "); a.Commit != "泥好" {
		t.Fatalf("小鶴逐字收音後空白送出：%+v", a)
	}
	h.op("drain")
	h.wait()
}

func TestPinyinPreviewNeedsToneless(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"keyboard_layout":"pinyin"`)
	if a := h.keys(id, "n", "i"); a.Text() != "ni" || a.Candidates != nil {
		t.Fatalf("未開聲調選填時應等待聲調：%+v", a)
	}
	checkPreview(t, h.keys(id, "3"), "你")
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

// 一次收下的音節可超過試算副本原本預留的 16 格。
func TestPinyinPreviewLongInput(t *testing.T) {
	h, id := previewHost(t, sessiontest.Toneless, `,"keyboard_layout":"pinyin","toneless":true`)
	var a *proto.Snapshot
	for _, r := range strings.Repeat("ni", 20) {
		a = h.keys(id, string(r))
	}
	c := checkPreview(t, a, strings.Repeat("ni", 20))
	req := proto.Request{Type: proto.Select, Index: c.Items[0].ID}
	a = exchange(t, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &req}).Snapshot
	if a.Text() != strings.Repeat("你", 20) || a.Commit != "" || a.Candidates != nil {
		t.Fatalf("選取預覽後應收下完整拼音：%+v", a)
	}
	h.keys(id, proto.KeyEnter)
	h.op("drain")
	h.wait()
}

func TestPinyinPreviewRelated(t *testing.T) {
	h, id := previewHost(t, func() (*lexicon.Mem, *lm.Mem) {
		lex, sys := sessiontest.Pinyin()
		sys.SetBi("你好", "世界", .1)
		return lex, sys
	}, `,"keyboard_layout":"pinyin","toneless":true`)
	var a *proto.Snapshot
	for _, r := range "nihaoshijie" {
		a = h.keys(id, string(r))
	}
	c := checkPreview(t, a, "nihaoshijie")
	if got := candidateLabel(t, *a, "世界"); got != proto.CandidateRelated {
		t.Fatalf("應依試算的前文「你好」標記關聯，得到 %q", got)
	}
	if a := h.keys(id, proto.KeyPageDown, proto.KeyPageUp); a.Candidates == nil || !slices.Equal(c.Items, a.Candidates.Items) {
		t.Fatalf("翻頁後標示不應改變：%+v", a.Candidates)
	}
	if a := h.keys(id, proto.KeyDown); a.Candidates == nil || !slices.Equal(c.Items, a.Candidates.Items) {
		t.Fatalf("↓ 應保留候選和標示：%+v", a.Candidates)
	}
	h.keys(id, proto.KeyEscape, proto.KeyEnter)
	h.op("drain")
	h.wait()
}
