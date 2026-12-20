//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"testing"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 關閉提示後，任何接受路徑都不能補上沒看到的字。既有的組字先沿用原設定。
func TestChineseCompletionApply(t *testing.T) {
	root, data := hostDir(t), sessionData(t, sessiontest.Completion)
	hostSettings(t, root, []byte(`{"selection":"statistical"}`))
	h := runHost(t, nativeHost(t), root, data)
	id := h.op("open").Session
	keys := []string{"s", "u", "3", "u", "6", "x", "j", "4", "g", "j", "p", "4"} // 你一路順
	if r := h.keys(id, keys...); r.Text() != "你一路順" || r.Suggestion != "風" {
		t.Fatal(r)
	}
	hostSettings(t, root, []byte(`{"selection":"statistical","chinese_completion":false}`))
	if r := h.op("apply_settings"); !r.OK || r.Info["chinese_completion"] != "true" || r.Info["draining"] != "true" {
		t.Fatal(r)
	}
	if r := h.keys(id, "Tab", "Enter"); r.Commit != "你一路順風" {
		t.Fatal(r)
	}
	h.wait()

	h = runHost(t, nativeHost(t), root, data)
	if got := h.op("health").Info["chinese_completion"]; got != "false" {
		t.Fatalf("chinese_completion = %q", got)
	}
	id = h.op("open").Session
	check := func(r *proto.Snapshot) {
		t.Helper()
		if r == nil || r.Text() != "你一路順" || r.Suggestion != "" || r.SuggestionEdit != nil || r.Commit != "" {
			t.Fatalf("關閉後仍有補全或改動組字：%+v", r)
		}
	}
	check(h.keys(id, keys...))
	for _, key := range []string{"Right", "Tab", "Tab"} {
		check(h.keys(id, key))
	}
	for _, req := range []proto.Request{{Type: proto.Accept}, {Type: proto.Complete, Word: "一路順風"}} {
		r := exchange(t, h.c, ipc.Envelope{Op: "handle", Session: id, Req: &req})
		check(r.Snapshot)
		if r.Snapshot.Handled {
			t.Fatalf("不應接受 %s", req.Type)
		}
	}
	if r := h.keys(id, "Down"); r.Candidates == nil {
		t.Fatalf("仍應能開啟候選窗：%+v", r)
	}
	h.keys(id, "Escape", "Enter")
	h.op("drain")
	h.wait()
}

func TestChineseCompletionOffKeepsRewrite(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"selection":"statistical","chinese_completion":false}`))
	h := runHost(t, nativeHost(t), root, sessionData(t, homophoneWords))
	id := h.op("open").Session
	if r := h.keys(id, "v", "u", "l", "3", "x", "j", "/", "6", "Tab"); r.Text() != "小龍" || r.Suggestion != "小龍 → 小籠包" {
		t.Fatalf("仍應可預覽同音改字：%+v", r)
	}
	if r := h.keys(id, "Tab", "Enter"); r.Commit != "小籠包" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}

func TestChineseCompletionOffKeepsEnglishAutocomplete(t *testing.T) {
	root := hostDir(t)
	hostSettings(t, root, []byte(`{"selection":"statistical","chinese_completion":false,"english_autocomplete":true,"start_mode":"english","toggle_key":"right"}`))
	lex, sys := sessiontest.Basic()
	h := runHost(t, nativeHost(t), root, mixedData(t, lex, sys, autocompleteWords()))
	id := h.op("open").Session
	if r := h.keys(id, "h", "e", "l"); r.Candidates == nil || len(r.Candidates.Items) == 0 || r.Candidates.Items[0].Text != "hello" {
		t.Fatalf("英文模式仍應提供補字候選：%+v", r)
	}
	if r := h.keys(id, "Tab", "Enter"); r.Commit != "hello" {
		t.Fatal(r)
	}
	h.op("drain")
	h.wait()
}
