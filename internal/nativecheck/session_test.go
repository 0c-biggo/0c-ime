//go:build nativecheck && !nativegolden

package nativecheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
)

type replay struct {
	t                  *testing.T
	m                  *personal.Model
	commands, expected []string
	files, dataDir     string
	documentWeight     *float64
	vocabKeys          bool
}

func (r *replay) add(command, expected string) {
	r.commands = append(r.commands, command)
	r.expected = append(r.expected, expected)
}

func (r *replay) save() {
	var b bytes.Buffer
	if err := r.m.Store.Save(&b); err != nil {
		r.t.Fatal(err)
	}
	r.add("w\t\t", strings.TrimSpace(b.String()))
}

func (r *replay) load() string {
	var b bytes.Buffer
	if err := r.m.Store.Save(&b); err != nil {
		r.t.Fatal(err)
	}
	file := filepath.Join(r.files, fmt.Sprint(len(r.commands)))
	if err := os.WriteFile(file, b.Bytes(), 0600); err != nil {
		r.t.Fatal(err)
	}
	r.add("J\t"+file+"\t0", "0")
	var err error
	r.m.Store, err = personal.LoadStore(&b)
	if err != nil {
		r.t.Fatal(err)
	}
	r.m.Gen++
	return file
}

func (r *replay) run() {
	t := r.t
	args := []string{"--data", r.dataDir}
	lines := decodeLines(t, args, r.commands)
	for i, want := range r.expected {
		got := lines[i+1]
		if strings.HasPrefix(r.commands[i], "savecustom\t") {
			checkCustomSave(t, i, got, want)
		} else if strings.HasPrefix(r.commands[i], "w\t") {
			stores := [2]map[string]any{}
			for j, data := range []string{got, want} {
				m, err := personal.LoadStore(strings.NewReader(data))
				if err != nil {
					t.Fatal(err)
				}
				b, err := json.Marshal(m)
				if err != nil {
					t.Fatal(err)
				}
				if err = json.Unmarshal(b, &stores[j]); err != nil {
					t.Fatal(err)
				}
			}
			for k, v := range stores[1] {
				if !compareValue(v, stores[0][k]) {
					t.Fatalf("第 %d 筆 %s C=%.500v Go=%.500v", i, k, stores[0][k], v)
				}
			}
		} else if got != want {
			t.Fatalf("第 %d 筆 %q C %q Go %q", i, r.commands[max(0, i-5):i+1], got, want)
		}
	}
	t.Logf("比對 %d 筆", len(r.expected))
}

func (r *replay) send(s *session.Session, a int, k string, on, private bool) {
	r.request(s, a, k, on, private, 0)
}

var escapeCommit = strings.NewReplacer("\r", `\r`, "\n", `\n`)

// 對應 session.h 的 zc_action。ZC_VIEW 是直接讀取快照，沒有 IPC 請求名稱。
var replayActions = [...]string{
	proto.Key, "", proto.Cancel, proto.Commit, proto.Toggle, proto.Mode, proto.CapsLock, proto.Pause,
	proto.UndoLearn, proto.Select, proto.Cursor, proto.Candidates, proto.Page, proto.Display, proto.Close,
	proto.Accept, proto.Symbol, proto.NineReading, proto.Backspace, proto.Fix, proto.Context, proto.Predict,
}

func (r *replay) request(s *session.Session, a int, k string, on, private bool, index int) {
	action := replayActions[a]
	var snap proto.Snapshot
	if a == 1 {
		snap = s.View()
	} else {
		snap = s.Handle(proto.Request{Type: action, Key: k, On: on, Private: private, Index: index, To: index, Length: index, Columns: index})
	}
	cmd, w := r.snapshot(s, snap)
	r.add(fmt.Sprintf("%s\t%d,%d,%d,%d\t%s", cmd, a, btoi(on), btoi(private), index, k), w)
}

func (r *replay) snapshot(s *session.Session, snap proto.Snapshot) (string, string) {
	var cl proto.CandidateList
	if snap.Candidates != nil {
		cl = *snap.Candidates
	}
	w := fmt.Sprintf("%d,%d,%d,%d,%d,%d,%d\t%s\t%s\t%s\t%d,%d,%d,%d,%d",
		btoi(snap.Handled), btoi(s.Composing()), btoi(snap.Mode == "english"), btoi(snap.CapsLock), btoi(snap.Bell), snap.Cursor.Rune, snap.Cursor.UTF16,
		snap.Text(), escapeCommit.Replace(snap.Commit), snap.Suggestion, cl.Page, cl.Pages, cl.Highlight, cl.Start, cl.Length)
	for _, item := range cl.Items {
		w += "\t" + item.Text
	}
	if snap.Candidates != nil {
		w += fmt.Sprintf("\tmenu=%d,%d,%s", cl.Columns, btoi(cl.StepKeys), cl.Title)
		if cl.Kind != "" {
			w += "\tkind=" + cl.Kind
		}
		for _, item := range cl.Items {
			w += fmt.Sprintf("\t%d,%1s,%s,%s", item.ID, item.Key, item.Label, item.Note)
		}
	}
	if h := snap.SuggestionEdit; h != nil {
		w += fmt.Sprintf("\tedit=%d,%d,%s", h.Start, h.Length, h.Text)
	}
	if h := snap.ReadingHint; h != nil {
		w += fmt.Sprintf("\treading=%d,%d,%s", h.Start, h.Length, h.Text)
	}
	cmd := "key"
	if r.vocabKeys {
		start, end, pos := -1, 0, 0
		for _, g := range snap.Preedit {
			if g.Style == proto.StyleMarked && start < 0 {
				start = pos
			}
			pos += len([]rune(g.Text))
			if g.Style == proto.StyleMarked {
				end = pos
			}
		}
		w += fmt.Sprintf("\tmark=%d,%d,%d,%d,%d", max(0, start), end, btoi(snap.VocabChanged), btoi(snap.Forgot), btoi(snap.PersonalChanged))
		for _, notice := range snap.Notices {
			w += "\t" + notice
		}
	}
	if s.Fuzzy.Enabled() || s.Toneless || s.Spatial.Weight > 0 {
		cmd = "keyread"
		pos := 0
		for _, seg := range snap.Preedit {
			end := pos + len([]rune(seg.Text))
			if seg.Style == proto.StyleCorrected {
				w += fmt.Sprintf("\tchange=%d,%d", pos, end)
			}
			pos = end
		}
	}
	if r.vocabKeys {
		cmd += "mark"
	}
	return cmd, w
}
