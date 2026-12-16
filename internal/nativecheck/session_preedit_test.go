//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

// 隨機操作（打字、亂按數字鍵、選字、移動游標、退格）之後，已輸入的音節一定顯示得出來：
// 解得出路徑時一個音節一個字；解不出時以注音原樣顯示。任何操作序列都不能讓組字區空白。
func TestPreeditNeverVanishes(t *testing.T) {
	syls := []string{"ㄨㄛˇ", "ㄒㄧㄤˇ", "ㄔ", "ㄐㄧㄥˇ", "ㄈㄥ", "ㄇㄚˊ", "ㄈㄢˊ"}
	keys := []string{proto.KeyBackspace, proto.KeyBackspace, proto.KeyLeft, proto.KeyRight, proto.KeyUp, proto.KeyDown,
		proto.KeyEnter, proto.KeyEscape, proto.KeyTab, " ", "1", "2", "3", "j", "u", "[", "]", "<", "`", ".", "^", "_"}
	seeds := int64(3000)
	if testing.Short() {
		seeds = 300
	}
	const setup = "s\t0\t0"
	s := openProbe(t, sessiontest.Basic, setup)
	for seed := range seeds {
		r := rand.New(rand.NewSource(seed))
		s.restart(setup)
		var trace []string
		for range 30 {
			var snap proto.Snapshot
			if r.Intn(8) == 0 {
				restore := r.Intn(2) == 0
				trace = append(trace, fmt.Sprintf("Toggle(restore=%v)", restore))
				snap = s.send(proto.Request{Type: proto.Toggle, Restore: restore})
			} else if r.Intn(3) == 0 {
				y := syls[r.Intn(len(syls))]
				trace = append(trace, y)
				snap = s.reading(y)
			} else {
				k := keys[r.Intn(len(keys))]
				trace = append(trace, k)
				snap = s.key(k)
			}
			if snap.Commit != "" {
				continue
			}
			want := len(s.Syls) + len([]rune(s.Pending))
			// C 的保底路徑仍含逐音節的原樣注音。只有保留原樣注音的位置能多顯示字元。
			for _, g := range s.Path {
				if g.End == g.Start+1 && g.Word == s.Syls[g.Start] {
					want += len([]rune(g.Word)) - 1
				}
			}
			// 解不出時可保留已顯示漢字，或顯示該音節的原樣注音；每個位置仍至少一字。
			if got := len([]rune(snap.Text())); got != want {
				t.Fatalf("seed %d：應顯示 %d 個字元，組字區卻是 %q\n操作：%q", seed, want, snap.Text(), trace)
			}
		}
	}
}
