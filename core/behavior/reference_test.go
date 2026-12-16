//go:build !nativegolden

package behavior

import (
	"os"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/personal"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 參考組保留記憶體詞庫和非出貨參數掃描，單一輸入框直接操作 session。
type backend struct {
	model   *personal.Model
	session *session.Session
}

func newUser(tb testing.TB, extras ...extra) *user {
	tb.Helper()
	return referenceUser(personal.DefaultParams(), false)(tb, extras...)
}

func referenceUser(p personal.Params, memory bool) userFactory {
	return func(tb testing.TB, extras ...extra) *user {
		tb.Helper()
		lf, err := os.Open(toy + "lexicon.tsv")
		if err != nil {
			tb.Fatal(err)
		}
		defer lf.Close()
		lex, err := lexicon.Load(lf)
		if err != nil {
			tb.Fatal(err)
		}
		mf, err := os.Open(toy + "lm.tsv")
		if err != nil {
			tb.Fatal(err)
		}
		defer mf.Close()
		sys, err := lm.Load(mf)
		if err != nil {
			tb.Fatal(err)
		}
		for _, x := range extras {
			lex.Add(lexicon.Entry{Surface: x.surface, Reading: zhuyin.ParseReading(x.reading), PRW: x.prw})
			sys.SetUni(x.surface, x.uni)
		}
		var m *personal.Model
		if memory {
			m = personal.NewModel(lex, sys)
		} else {
			// 預設走與正式資料包相同的路徑：建成緊湊格式、編碼、再解碼
			var es []lexicon.Entry
			lex.Walk(func(x lexicon.Entry) { es = append(es, x) })
			built, err := lexicon.Build(es)
			if err != nil {
				tb.Fatal(err)
			}
			clex, err := lexicon.Decode(built.Encode())
			if err != nil {
				tb.Fatal(err)
			}
			lmb, err := lm.BuildCompact(sys.Entries())
			if err != nil {
				tb.Fatal(err)
			}
			clm, err := lm.DecodeCompact(lmb.Encode())
			if err != nil {
				tb.Fatal(err)
			}
			m = personal.NewModel(clex, clm)
		}
		m.P = p
		return &user{tb: tb, backend: backend{model: m, session: session.New(m)}}
	}
}

func (u *user) handle(r proto.Request) proto.Snapshot { return u.session.Handle(r) }

func (u *user) store() *personal.Store { return u.model.Store }

func (u *user) prob(left, word string) float64 { return u.model.Prob(left, word) }

func (u *user) disableSuggestions() { u.session.Opt.Suggest.MinConf = 2 }

func (u *user) withoutPrefix(reading, _ string) []string {
	u.session.Opt.PrefixAware = false
	return u.prefixes(reading)
}

func (u *user) advance(now int64) { u.model.AdvanceTime(now) }

func (u *user) copyFrom(other *user) { u.model.Store = other.model.Store.Clone() }

func (u *user) prune() personal.PruneStats { return u.model.Prune() }

// TestParamSweep：Q1–Q6 是結構性成立，還是只在某組參數下成立？
// 固定的參數掃描格點；κ_uni ≥ 3e3 時必須全數通過。
func TestParamSweep(t *testing.T) {
	if testing.Short() {
		t.Skip("參數掃描較慢")
	}
	combos, clean := 0, 0
	for _, kb := range []float64{0.3, 1, 3, 10} {
		for _, ku := range []float64{1000, 3000, 10000, 100000} {
			for _, wp := range []float64{0, 0.1, 0.25, 0.5, 1} {
				p := personal.DefaultParams()
				p.KappaBi, p.KappaUni, p.WPassive = kb, ku, wp
				combos++
				bad := 0
				for _, c := range qSuite(t, referenceUser(p, false)) {
					if !c.ok {
						bad++
						if ku >= 3000 {
							t.Errorf("κ_bi=%g κ_uni=%g 被動=%g：%s %s", kb, ku, wp, c.name, c.detail)
						}
					}
				}
				if bad == 0 {
					clean++
				}
			}
		}
	}
	t.Logf("%d/%d 組參數全數通過", clean, combos)
}

// 以參考實作再跑一次 Q 套件：兩種資料格式的行為必須相同。
func TestReferenceImplementation(t *testing.T) {
	for _, c := range qSuite(t, referenceUser(personal.DefaultParams(), true)) {
		if !c.ok {
			t.Errorf("參考實作：%s  %s", c.name, c.detail)
		}
	}
}
