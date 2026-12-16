//go:build nativecheck && !nativegolden

package nativecheck

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/rerank"
	"github.com/0c-biggo/0c-ime/core/session"
	"github.com/0c-biggo/0c-ime/internal/neural"
)

type scoreProbe struct {
	t      *testing.T
	worker *neural.Worker
	calls  int
}

func (p *scoreProbe) Score(q rerank.Request) ([]float64, error) {
	scores, err := p.worker.Score(q)
	if err != nil {
		p.t.Fatal(err)
	}
	p.calls++
	return scores, nil
}

// 兩端分別啟動同一個 worker。兩邊各自核對套件、搜尋、編碼、評分與學習。
func TestRerankPackage(t *testing.T) {
	worker, dir := os.Getenv("ZUIN_TEST_NEURAL_WORKER"), os.Getenv("ZUIN_TEST_NEURAL_PACKAGE")
	if worker == "" || dir == "" {
		t.Skip("未指定選字套件")
	}
	r, _ := packReplay(t)
	dictionary := filepath.Join(os.Getenv("ZC_NATIVE_DATA"), "manifest.json")
	raw, err := os.ReadFile(dictionary)
	if err != nil {
		t.Fatal(err)
	}
	threads := neural.DefaultThreads()
	t.Setenv("ZC_TEST_THREADS", fmt.Sprint(threads))
	w, err := neural.Open(neural.Config{Worker: worker, Package: dir, DictionarySHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Threads: threads, Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	s := session.New(r.m)
	s.ZhuyinErrorHint = true
	if r.documentWeight != nil {
		s.Opt.DocumentContextWeight = *r.documentWeight
	}
	s.Rerank = w.Options()
	probe := &scoreProbe{t: t, worker: w}
	s.Rerank.Scorer = probe
	r.add("rankpack\t"+dir+"\t", "0")
	r.add("s\t0\t8192", "0")
	for _, reading := range []string{
		"ㄣ ㄣ", "ㄕㄜˊ ㄇㄜ˙", "ㄋㄧˇ ㄏㄠˇ ㄇㄚˇ", "ㄒㄧㄝˋ ㄒㄧㄝ˙ ㄋㄧˇ",
		"ㄊㄚ ㄇㄣ˙ ㄉㄡ ㄕˋ ㄨㄛˇ ㄉㄜ˙ ㄆㄥˊ ㄧㄡˇ",
		"ㄧㄣˊ ㄏㄤˊ ㄓㄤˋ ㄏㄨˋ", "ㄨㄛˇ ㄒㄧㄤˇ ㄔ ㄉㄡˋ ㄈㄨˇ",
		"ㄨㄛˇ ㄏㄣˇ ㄒㄧˇ ㄏㄨㄢ ㄊㄞˊ ㄨㄢ", "ㄊㄞˊ ㄅㄟˇ ㄕˋ ㄓㄥˋ ㄈㄨˇ",
	} {
		r.keys(s, standardKeys(reading), "Left", "Right", "Enter")
		r.save()
	}
	r.keys(s, standardKeys("ㄋㄧˇ ㄏㄠˇ"), "<", standardKeys("ㄨㄛˇ ㄏㄣˇ ㄏㄠˇ"), "Enter")
	r.save()
	x := &documentReplay{r, s}
	x.step(proto.Request{Type: proto.Context, ContextEnabled: true})
	for _, y := range []string{"ㄨㄛˇ ㄒㄧㄤˇ", "ㄔ ㄉㄡˋ ㄈㄨˇ", "ㄊㄞˊ ㄨㄢ", "ㄉㄜ˙"} {
		x.typeKeys(standardKeys(y)[1:])
		v := x.step(proto.Request{Type: proto.Key, Key: "Enter"})
		x.confirm(v.ContextID)
	}
	r.save()
	if probe.calls == 0 {
		t.Fatal("沒有送出神經評分")
	}
	r.add("calls\t\t", fmt.Sprint(probe.calls))
	t.Logf("模型評分 %d 次", probe.calls)
	r.run()
}
