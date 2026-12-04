package lm

// UniBaseline 回傳「沒有觀察到次數的詞」的 unigram：編譯時每個詞都加上同一份平滑值，沒有次數的詞因此全都是同一個數字
// （出貨字典 23.8 萬個詞裡約 10.7 萬個）。取最多詞共用的那個值；它佔不到全部詞的 5% 時視為沒有平滑（0）。
// 給「含詞內的字頻」扣掉這一份用（personal.Model.CharUnigrams，#374）。只算一次，之後重用。
func (c *Compact) UniBaseline() float64 {
	c.baselineOnce.Do(func() {
		count := map[float32]int{}
		for _, p := range c.uni {
			count[p]++
		}
		var mode float32
		for p, n := range count {
			if n > count[mode] || n == count[mode] && p < mode {
				mode = p
			}
		}
		if count[mode]*20 >= len(c.uni) && count[mode] > 1 {
			c.baseline = float64(mode)
		}
	})
	return c.baseline
}

// UniBaseline 同 Compact 的版本：Mem 沒有平滑，沒登錄的詞是 Unseen。
func (m *Mem) UniBaseline() float64 { return Unseen }
