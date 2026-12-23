package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/lm"
)

func withTiers(t *testing.T, tiers string) string {
	t.Helper()
	dir := copyFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "lexicon", "tiers.tsv"), []byte(tiers), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestTierListIsChecked(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"風景\trare\t\n", "依據"},
		{"風景\tseasonal\t測試\n", "不認得"},
		{"沒收的詞\trare\t測試\n", "words.tsv"},
		{"風景\trare\t一\n風景\trare\t二\n", "重複"},
	} {
		_, errs, err := Load(withTiers(t, c.line))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, e := range errs {
			found = found || strings.Contains(e.Msg, c.want)
		}
		if !found {
			t.Errorf("%q 應回報含「%s」的錯誤，得到 %v", c.line, c.want, errs)
		}
	}
}

// 罕見層只降詞頻與句首機率：有前文的詞對照舊，也不標 Rare（那會讓候選永遠排在後面，學習也升不上來）。
func TestRareTierLowersOnlyStandaloneProbability(t *testing.T) {
	uni := map[string]float64{"常": .5, "罕": .3, "無": .001, lm.BOS: 1e-12}
	bi := map[[2]string]float64{{lm.BOS, "罕"}: .2, {lm.BOS, "常"}: .4, {"常", "罕"}: .1}
	lowerRare(map[string]string{"罕": TierRare}, uni, bi)
	if uni["罕"] != .001 || uni["常"] != .5 || uni[lm.BOS] != 1e-12 {
		t.Errorf("unigram 不對：%v", uni)
	}
	if _, ok := bi[[2]string{lm.BOS, "罕"}]; ok || len(bi) != 2 {
		t.Errorf("只該拿掉句首的詞對：%v", bi)
	}
	d, errs, err := Load(withTiers(t, "風景\trare\t測試\n"))
	if err != nil || len(errs) > 0 {
		t.Fatal(err, errs)
	}
	res := Build(d, DefaultOptions())
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	for _, w := range d.Words {
		if w.Word == "風景" {
			for _, e := range res.Lexicon.Exact(w.Reading) {
				if e.Surface == "風景" && e.Rare {
					t.Error("罕見層不該標 Rare")
				}
			}
		}
	}
}
