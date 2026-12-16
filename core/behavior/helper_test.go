// Package behavior 提供跨模組的行為回歸，經由協定請求操作引擎。
package behavior

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

const toy = "../../testdata/toy/"

// user 透過相同的協定請求操作參考輸入框或 C 服務。
type user struct {
	tb testing.TB
	backend
	trace *bufio.Scanner
	keys  int
}

type extra struct {
	surface, reading string
	prw, uni         float64
}

type userFactory func(testing.TB, ...extra) *user

// 同一案例的輸入框依實際操作順序共用逐鍵紀錄。每行為舊引擎的 [請求, 快照]。
// 在逐鍵檢查之外，案例仍以候選選字，核對學習、提交文字與存檔內容。
func recordedUsers(t *testing.T) userFactory {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", t.Name()+".jsonl.gz"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	r, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	rows := bufio.NewScanner(r)
	t.Cleanup(func() {
		defer r.Close()
		if rows.Scan() {
			t.Errorf("有未執行的按鍵 %s", rows.Text())
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
	})
	return func(tb testing.TB, extras ...extra) *user {
		u := newUser(tb, extras...)
		u.trace = rows
		return u
	}
}

func (u *user) do(req proto.Request) proto.Snapshot {
	u.tb.Helper()
	snap := u.handle(req)
	if u.trace != nil {
		raw, err := json.Marshal([2]any{req, snap})
		if err != nil {
			u.tb.Fatal(err)
		}
		if !u.trace.Scan() {
			u.tb.Fatalf("沒有對應的逐鍵紀錄 %s %v", raw, u.trace.Err())
		}
		if !bytes.Equal(raw, u.trace.Bytes()) {
			u.tb.Fatalf("逐鍵結果 %s，預期 %s", raw, u.trace.Text())
		}
	}
	return snap
}

// typeSyl 以標準排列的實際按鍵打出一個音節。
func (u *user) typeSyl(syl string) proto.Snapshot {
	var snap proto.Snapshot
	for _, k := range layout.Standard.Keys(zhuyin.Syllable(syl)) {
		snap = u.do(proto.Request{Type: proto.Key, Key: string(k)})
		u.keys++
	}
	return snap
}

func (u *user) typeAll(reading string) proto.Snapshot {
	var snap proto.Snapshot
	for _, syl := range strings.Fields(reading) {
		snap = u.typeSyl(syl)
	}
	return snap
}

// show 打完後看自動轉換的結果，然後放棄（不學習）。
func (u *user) show(reading string) string {
	text := u.typeAll(reading).Text()
	u.do(proto.Request{Type: proto.Cancel})
	return text
}

// singles 回傳某位置的全部單字候選（跨頁）。
func (u *user) singles(pos int) []proto.CandidateItem {
	u.do(proto.Request{Type: proto.Cursor, To: pos})
	snap := u.do(proto.Request{Type: proto.Candidates, Length: 1})
	if snap.Candidates == nil {
		return nil
	}
	items := snap.Candidates.Items
	for pg := 1; pg < snap.Candidates.Pages; pg++ {
		items = append(items, u.do(proto.Request{Type: proto.Page, Index: pg}).Candidates.Items...)
	}
	return items
}

func texts(items []proto.CandidateItem) string {
	out := ""
	for _, it := range items {
		out += it.Text
	}
	return out
}

// fix 把組字區逐字手動修正成 want，回傳手動選字次數。
func (u *user) fix(snap proto.Snapshot, want string) int {
	u.tb.Helper()
	w, n := []rune(want), 0
	for snap.Text() != want {
		got := []rune(snap.Text())
		pos := 0
		for pos < len(w) && got[pos] == w[pos] {
			pos++
		}
		id := -1
		for _, it := range u.singles(pos) {
			if it.Text == string(w[pos]) {
				id = it.ID
			}
		}
		if id < 0 {
			u.tb.Fatalf("位置 %d 的候選沒有 %q", pos, string(w[pos]))
		}
		snap = u.do(proto.Request{Type: proto.Select, Index: id})
		n++
	}
	return n
}

// typeAndFix 模擬「打字 → 看自動轉換 → 逐字修正 → 提交」。回傳修正前的文字與手動次數。
func (u *user) typeAndFix(reading, want string) (before string, manual int) {
	u.tb.Helper()
	snap := u.typeAll(reading)
	before = snap.Text()
	manual = u.fix(snap, want)
	if got := u.do(proto.Request{Type: proto.Commit}).Commit; got != want {
		u.tb.Fatalf("提交 %q 應為 %q", got, want)
	}
	return
}

// 常用讀音
const (
	QZ   = "ㄑㄧㄣ ㄗˇ"
	J    = "ㄐㄧㄥˇ"
	D    = "ㄉㄨㄥˋ"
	QZJ  = QZ + " " + J
	WXC  = "ㄨㄛˇ ㄒㄧㄤˇ ㄔ"
	YG   = "ㄧㄣ ㄍㄞ"
	MPDF = "ㄇㄚˊ ㄆㄛˊ ㄉㄡˋ ㄈㄨˇ"
)
