package fuzzy

import (
	"fmt"
	"strings"
)

// AutoChange 說明目前顯示的一處自動近音修正，供診斷與評測；不進快照、不進學習，也不影響行為。
type AutoChange struct {
	Start, End int      // 音節位置，半開區間
	Text       string   // 這一處顯示的字
	Typed      string   // 使用者打的讀音（空白分隔）
	Matched    string   // 詞庫實際走的讀音
	Rules      []string // 用到的配對代號，每個換音音節各列一次，聲母配對在前
	Cost       float64  // 通道成本（每次換音 SwapCost）
	Gain       float64  // 近音路徑分數減統計首選分數；Required 時為 0
	Threshold  float64  // 當時要求的門檻；Required 時為 0
	Required   bool     // 精確讀音讀不出來而一定換音，不經過門檻
}

// String 是一行診斷文字：顯示的字、位置、打的音與實際讀音、配對、成本，以及通過門檻的依據。
func (c AutoChange) String() string {
	why := fmt.Sprintf("領先 %.1f ≥ 門檻 %.1f", c.Gain, c.Threshold)
	if c.Required {
		why = "必須換音（精確讀音讀不出來）"
	}
	return fmt.Sprintf("%s [%d,%d) 打 %s → 讀 %s；%s；成本 %.1f；%s", c.Text, c.Start, c.End, c.Typed, c.Matched, strings.Join(c.Rules, "＋"), c.Cost, why)
}
