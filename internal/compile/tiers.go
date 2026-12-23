package compile

import (
	"math"

	"github.com/0c-biggo/0c-ime/core/lm"
)

// lowerRare 把罕見層的詞降到「沒有詞頻」的水準，並拿掉它在句首的機率，讓同音的一般詞排第一。
// 前面有字時的詞對照舊：前文支持的話仍會選到它。不標 Entry.Rare，那個旗標會讓候選永遠排在後面，
// 使用者選過幾次也升不上來。
func lowerRare(tiers map[string]string, uni map[string]float64, bi map[[2]string]float64) {
	if len(tiers) == 0 {
		return
	}
	floor := math.Inf(1)
	for w, p := range uni {
		if w != lm.BOS && p > 0 {
			floor = math.Min(floor, p)
		}
	}
	for w, tier := range tiers {
		if tier == TierRare && uni[w] > floor {
			uni[w] = floor
		}
		if tier == TierRare {
			delete(bi, [2]string{lm.BOS, w})
		}
	}
}
