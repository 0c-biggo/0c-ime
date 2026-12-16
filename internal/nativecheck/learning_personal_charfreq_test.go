//go:build nativecheck || nativegolden

package nativecheck

import (
	"fmt"
	"math"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/lm"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// #374：同一個字讀不同音時分開計算。重複的輕聲與本調只取最大權重一次。
func TestCharUnigramsCountOccurrencesInsideWords(t *testing.T) {
	var entries []lexicon.Entry
	sys := lm.NewMem()
	for _, e := range []struct {
		w, r string
		uni  float64
		prw  float64
	}{
		{"卅", "ㄙㄚˋ", 5e-5, 1}, {"薩", "ㄙㄚˋ", 3e-5, 1}, {"披薩", "ㄆㄧ ㄙㄚˋ", 2e-5, 1}, {"菩薩", "ㄆㄨˊ ㄙㄚˋ", 1e-5, 1},
		{"撒", "ㄙㄚˇ", 1e-5, 1}, {"撒", "ㄙㄚ", 1e-5, 0.5}, {"撒嬌", "ㄙㄚ ㄐㄧㄠ", 4e-6, 1},
		{"西", "ㄒㄧ", 1e-4, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ˙", 4e-5, 1}, {"東西", "ㄉㄨㄥ ㄒㄧ", 4e-5, 0.5},
		{"著", "ㄓㄜ˙", 1e-3, 1}, {"著", "ㄓㄠˊ", 1e-3, 0.1}, {"看著", "ㄎㄢˋ ㄓㄜ˙", 9e-4, 1}, {"睡著", "ㄕㄨㄟˋ ㄓㄠˊ", 3e-5, 1},
		{"灑", "ㄙㄚˇ", 0, 1}, {"薩路", "ㄙㄚˋ ㄌㄨˋ", 0, 1}, // 只有平滑值，不算進字頻
		{"撤", "ㄔㄜˋ", 1e-5, 1},
	} {
		entries = append(entries, lexicon.Entry{Surface: e.w, Reading: zhuyin.ParseReading(e.r), PRW: e.prw})
		sys.SetUni(e.w, max(lm.Unseen, e.uni))
	}

	// 資料包以眾數辨認平滑值，讓它比重複的 1e-5 多。
	sys.SetUni("未登錄", lm.Unseen)
	sys.SetUni("未觀察", lm.Unseen)
	p := learningPack(t, entries, sys)
	query := func(key, bases string) int { return p.add(fmt.Sprintf("charuni\t%d\t%s", p.entry(key), bases)) }
	// 詞頻與讀音權重在資料包裡以 float32 儲存。
	f := func(x float64) float64 { return float64(float32(x)) }
	u := f(lm.Unseen)
	cases := []struct {
		key, bases string
		want       float64
	}{
		{"卅", "ㄙㄚ", f(5e-5)},
		{"薩", "ㄙㄚ", f(3e-5) + f(2e-5) + f(1e-5) - 2*u},
		{"撒\tㄙㄚˇ", "ㄙㄚ", f(1e-5) + f(4e-6) - u},
		{"灑", "ㄙㄚ", u},
		{"西", "ㄒㄧ", f(1e-4) + f(4e-5) - u},
		{"著\tㄓㄠˊ", "ㄓㄠ", f(1e-3) + (f(3e-5)-u)/f(0.1)},
		{"著\tㄓㄜ˙", "ㄓㄜ", f(1e-3) + f(9e-4) - u},
		{"著\tㄓㄜ˙", "ㄓㄠ ㄓㄜ", f(1e-3) + f(9e-4) - u},
		// 沒有適用的單字讀音時，沿用單字或多字詞原來的詞頻。
		{"薩", "", f(3e-5)},
		{"披薩", "ㄙㄚ", f(2e-5)},
		{"撤", "ㄙㄚ", f(1e-5)},
	}
	var ids []int
	for _, c := range cases {
		ids = append(ids, query(c.key, c.bases))
	}
	dir := t.TempDir()
	dataWrite(t, dir, "edit.json", []byte(`{"op":0,"source":"manual","time":31,"items":[{"word":"灑","readings":["ㄙㄚˇ"]}]}`))
	p.add("edit\t" + filepath.Join(dir, "edit.json") + "\t")
	custom := query("灑", "ㄙㄚ")
	p.run()
	for i, c := range cases {
		for _, got := range p.numbers(ids[i], 2) {
			if math.Abs(got-c.want) > 1e-12 {
				t.Errorf("%s 讀 %s 的字頻為 %g，應為 %g", c.key, c.bases, got, c.want)
			}
		}
	}
	// 同一張預建表由兩個輸入框共用，只有加詞的一方套用自訂詞下限。
	if v := p.numbers(custom, 2); v[0] <= u || v[1] != u {
		t.Fatalf("灑：加詞後 %g，另一個輸入框 %g", v[0], v[1])
	}
}
