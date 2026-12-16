//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 重排與調整前文權重是輸入執行緒直接呼叫的 API，透過 decode.c 的 session 指令測試。
// 它的小字表偏好「巴耷抹」。首次評分逾時，下次重排才回傳分數。
func asyncProbe(t *testing.T, scorer bool) (*learningProbe, int) {
	t.Helper()
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for i, reading := range []string{"ㄅㄚ", "ㄉㄚ", "ㄇㄚ"} {
		for j, pair := range []string{"八搭媽", "巴耷抹"} {
			word := string([]rune(pair)[i])
			entries = append(entries, lexicon.Entry{Surface: word, Reading: zhuyin.ParseReading(reading), PRW: 1})
			sys.SetUni(word, []float64{.01, .001}[j])
		}
	}
	p := learningPack(t, entries, sys)
	flags := 0
	if scorer {
		flags = 8192 | 16384
	}
	p.add(fmt.Sprintf("s\t0\t%d", flags))
	return p, probeReading(p, "ㄅㄚ ㄉㄚ")
}

func probeReading(p *learningProbe, reading string) int {
	var step int
	for _, k := range standardKeys(reading)[1:] {
		step = p.key(string(k))
	}
	return step
}

const (
	probeRescore = "rescore\t\t"
	probeCalls   = "calls\t\t"
	probeView    = "k\t1,0,0,0\t"
)

func TestRescoreWithoutScorerIsNoop(t *testing.T) {
	p, before := asyncProbe(t, false)
	rescore := p.add(probeRescore)
	view := p.add(probeView)
	p.run()
	p.preedit(before, "八搭")
	p.want(rescore, "0")
	p.preedit(view, "八搭")
}

func TestRescoreAdoptsAsyncScores(t *testing.T) {
	p, before := asyncProbe(t, true)
	pending := p.add(probeCalls)
	rescore := p.add(probeRescore)
	ready := p.add(probeCalls)
	view := p.add(probeView)
	p.add(probeRescore)
	again := p.add(probeView)
	p.run()
	p.preedit(before, "八搭")
	p.want(pending, "1")
	p.want(rescore, "1")
	p.want(ready, "2")
	p.preedit(view, "巴耷")
	p.want(again, p.replies[view]) // 包含游標位置
}

func TestRescoreKeepsOpenCandidates(t *testing.T) {
	p, _ := asyncProbe(t, true)
	open := p.add("k\t11,0,0,0,1\t")
	before := p.add(probeCalls)
	rescore := p.add(probeRescore)
	view := p.add(probeView)
	after := p.add(probeCalls)
	p.run()
	p.want(rescore, "0")
	p.want(after, p.replies[before])
	for _, i := range []int{open, view} {
		fields := strings.Split(p.replies[i], "\t")
		if len(fields) < 6 || fields[1] != "八搭" {
			t.Fatalf("重排前後應保留候選與組字 %q", fields)
		}
	}
}

func TestRescoreDoesNotAdoptLaterLearning(t *testing.T) {
	p, before := asyncProbe(t, true)
	p.submit("", "媽", learnPassive) // 其他欄位提交
	rescore := p.add(probeRescore)
	view := p.add(probeView)
	next := probeReading(p, "ㄇㄚ")
	p.run()
	p.preedit(before, "八搭")
	p.want(rescore, "0")
	p.preedit(view, "八搭")
	if got := p.displayed(next); !strings.HasPrefix(got, "巴耷") {
		t.Fatalf("下次改音節應照常採用評分：%q", got)
	}
}

func TestDocumentWeightChangeRefreshesUnchangedReading(t *testing.T) {
	p := &learningProbe{t: t, dir: sessionData(t, documentWords)}
	p.add("s\t0\t0")
	p.add("kdoc\t20,0,0,0,1,0\t")
	probeReading(p, "ㄈㄥ")
	// 第一個 session 自 1 起算請求編號。宣告支援、注音鍵和 Enter 各佔一次。
	id := len(standardKeys("ㄈㄥ")[1:]) + 2
	commit := p.add("kdoc\t0,0,0,0,0,0\tEnter")
	p.add(fmt.Sprintf("kdoc\t20,1,0,0,0,%d\t", id))
	before := probeReading(p, "ㄐㄧㄥˇ")
	p.add("weight\t0\t")
	after := p.add("k\t10,0,0,1\t")
	p.run()
	if !strings.HasPrefix(p.replies[commit], fmt.Sprintf("%d,%d\t", id, id)) {
		t.Fatalf("前文代號 %q", p.replies[commit])
	}
	p.preedit(before, "景")
	p.preedit(after, "井")
}

// Go 專屬的 ExplainBest 斷言另留在 document_context_test.go。
func TestDocumentContextFeedsCompletion(t *testing.T) {
	for _, confirm := range []bool{false, true} {
		s := openBox(t, func() (*lexicon.Mem, *lm.Mem) {
			lex, sys := documentWords()
			for _, x := range []struct {
				w, r string
				p    float64
			}{
				{"景色", "ㄐㄧㄥˇ ㄙㄜˋ", .001}, {"景點", "ㄐㄧㄥˇ ㄉㄧㄢˇ", .01},
			} {
				lex.Add(lexicon.Entry{Surface: x.w, Reading: zhuyin.ParseReading(x.r), PRW: 1})
				sys.SetUni(x.w, x.p)
			}
			sys.SetBi("風", "景色", .9)
			sys.SetBi("風", "景", .1)
			sys.SetUni("景", .002)
			sys.SetUni("井", .0001)
			return lex, sys
		}, 0)
		s.send(proto.Request{Type: proto.Context, ContextEnabled: true})
		id := contextCommit(s)
		want := "點"
		if confirm {
			s.send(proto.Request{Type: proto.Context, On: true, ContextID: id})
			want = "色"
		}
		if got := s.reading("ㄐㄧㄥˇ"); got.Suggestion != want {
			t.Fatalf("已確認 %v，組字 %q 補全 %q，應為 %q", confirm, got.Text(), got.Suggestion, want)
		}
	}
}
