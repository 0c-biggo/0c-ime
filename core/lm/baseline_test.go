package lm

import (
	"fmt"
	"testing"
)

// UniBaseline：沒有次數的詞共用同一個平滑值，取最多詞共用的那個；每個詞的值都不同（沒有平滑）時是 0。
func TestUniBaselineIsTheSharedSmoothingValue(t *testing.T) {
	uni := map[string]float64{"的": 0.04, "是": 0.01, "好": 0.002}
	for i := range 40 {
		uni[fmt.Sprintf("路名%d", i)] = 3.5e-8
	}
	c, err := BuildCompact(uni, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.UniBaseline(); got != float64(float32(3.5e-8)) {
		t.Fatalf("UniBaseline %g，應為 3.5e-8", got)
	}
	distinct := map[string]float64{}
	for i := range 40 {
		distinct[fmt.Sprintf("詞%d", i)] = 1e-6 * float64(i+1)
	}
	if c, err = BuildCompact(distinct, nil); err != nil {
		t.Fatal(err)
	}
	if got := c.UniBaseline(); got != 0 {
		t.Fatalf("沒有共用的值時 UniBaseline %g，應為 0", got)
	}
	if got := NewMem().UniBaseline(); got != Unseen {
		t.Fatalf("Mem 的 UniBaseline %g，應為 Unseen", got)
	}
}
