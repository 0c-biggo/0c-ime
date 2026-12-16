//go:build nativegolden

package behavior

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/nativeinput"
)

// 以 C 輸入框走與 CLI 相同的協定。每位模擬使用者使用獨立的程序及個人資料。
type backend struct {
	input *nativeinput.Evaluator
}

func newUser(tb testing.TB, extras ...extra) *user {
	tb.Helper()
	dir := toy
	if len(extras) != 0 {
		dir = tb.TempDir()
		for _, name := range []string{"lexicon.tsv", "lm.tsv"} {
			data, err := os.ReadFile(filepath.Join(toy, name))
			if err != nil {
				tb.Fatal(err)
			}
			seen := make(map[string]bool)
			for _, x := range extras {
				if name == "lexicon.tsv" {
					data = fmt.Appendf(data, "\n%s\t%s\t%g\n", x.surface, x.reading, x.prw)
				} else if !seen[x.surface] {
					data = fmt.Appendf(data, "\n%s\t%g\n", x.surface, x.uni)
					seen[x.surface] = true
				}
			}
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				tb.Fatal(err)
			}
		}
	}
	e, err := nativeinput.OpenEvaluator("", dir)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		if err := e.Close(); err != nil {
			tb.Error(err)
		}
	})
	return &user{tb: tb, backend: backend{input: e}}
}

func (u *user) handle(r proto.Request) proto.Snapshot {
	u.tb.Helper()
	snap := u.input.Do(r)
	if err := u.input.Err(); err != nil {
		u.tb.Fatal(err)
	}
	return snap
}

type saved struct {
	Time                 int64
	Uni                  map[string]float64
	Phrases              map[string]string
	Readings, Tombstones map[string]bool
}

func (u *user) store() saved {
	raw, err := u.input.Store()
	if err != nil {
		u.tb.Fatal(err)
	}
	var s saved
	if err := json.Unmarshal(raw, &s); err != nil {
		u.tb.Fatal(err)
	}
	return s
}

func (u *user) prob(left, word string) float64 {
	p, err := u.input.Probability(left, word)
	if err != nil {
		u.tb.Fatal(err)
	}
	return p
}

func (u *user) disableSuggestions() {
	opt := u.input.DefaultOptions()
	opt.Suggest.MinConf = 2
	if err := u.input.Tune(opt, .7, nil, false); err != nil {
		u.tb.Fatal(err)
	}
}

// 對照組逐音節取同一份詞庫只允許完整詞的解碼結果。實驗組照常逐鍵輸入。
func (u *user) withoutPrefix(reading, target string) []string {
	ys := zhuyin.ParseReading(reading)
	var shown []string
	for i := range ys {
		r, err := u.input.Diagnose(ys[:i+1], 0, 1, target, true)
		if err != nil {
			u.tb.Fatal(err)
		}
		var path struct{ Segments []nativeinput.Segment }
		if err := json.Unmarshal(r.WithoutPrefix, &path); err != nil {
			u.tb.Fatal(err)
		}
		var text strings.Builder
		for _, g := range path.Segments {
			text.WriteString(g.Word)
		}
		shown = append(shown, text.String())
	}
	return shown
}

func (u *user) advance(now int64) {
	if err := u.input.Advance(now); err != nil {
		u.tb.Fatal(err)
	}
}

func (u *user) copyFrom(other *user) {
	raw, err := other.input.Store()
	if err != nil {
		u.tb.Fatal(err)
	}
	if _, err = u.input.Restore(raw, -1); err != nil {
		u.tb.Fatal(err)
	}
}

func (u *user) prune() nativeinput.PruneStats {
	st, err := u.input.Prune(nativeinput.PrunePolicy{Share: -1, Margin: -1, Evidence: -1, MaxPairs: -1, MaxEvidence: -1})
	if err != nil {
		u.tb.Fatal(err)
	}
	return st
}
