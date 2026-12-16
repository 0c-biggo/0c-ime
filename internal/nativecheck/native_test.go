//go:build nativecheck

// C 在獨立執行檔裡跑。Go 只用來產生測資與答案，不需要 cgo。
package nativecheck

import (
	"bytes"
	"fmt"
	"math/rand"
	"os/exec"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

func check(t *testing.T, cmd *exec.Cmd, input, want *bytes.Buffer) {
	t.Helper()
	cmd.Stdin = input
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	got, err := cmd.Output()
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("%v\n%s", err, stderr.Bytes())
	}
	if bytes.Equal(got, want.Bytes()) {
		return
	}
	actual := bytes.NewBuffer(got)
	for i := 1; actual.Len() > 0 || want.Len() > 0; i++ {
		line, _ := actual.ReadString('\n')
		expected, _ := want.ReadString('\n')
		if line != expected {
			t.Fatalf("第 %d 筆 C %q，Go %q", i, line, expected)
		}
	}
}

func TestCompose(t *testing.T) {
	for index, l := range []layout.Layout{layout.Standard, layout.ETen, layout.Hsu} {
		t.Run(l.Name(), func(t *testing.T) {
			var keys, want bytes.Buffer
			count := 0
			replay := func(seq string) {
				keys.WriteByte('\n')
				keys.WriteByte(byte(index))
				keys.WriteString(seq)
				var c zhuyin.Composer
				for _, k := range seq {
					count++
					var sym rune
					var done zhuyin.Syllable
					var punct string
					status := 0
					if k == '\b' {
						c = l.Backspace(c)
					} else {
						next, s, ok := l.Press(c, k)
						sym = s
						punct, _ = l.Punct(k)
						if ok && zhuyin.ClassOf(s) != zhuyin.Tone {
							status, c = 1, next
						} else if ok && !c.Empty() {
							done, _ = next.Add(s)
							status = 2
						}
					}
					fmt.Fprintf(&want, "%d %d %s %s %s", status, sym, c.String(), done, punct)
					for _, alt := range l.Readings(done) {
						fmt.Fprint(&want, " ", alt)
					}
					want.WriteByte('\n')
					if status == 2 {
						c.Reset()
					}
				}
			}
			for _, s := range zhuyin.Inventory() {
				for tone := 1; tone <= 5; tone++ {
					replay(l.Keys(s.WithTone(tone)))
				}
			}
			for k := 32; k < 127; k++ {
				replay(string(rune(k)))
			}
			replay("su3cl3\bu/1\b\b\b")
			replay("ge\beejgen \bce\bk \bjex\b \bcen kxjen jn dgshnfbkj ")
			replay(strings.Repeat("b", 1024) + strings.Repeat("\b", 1025))
			rng := rand.New(rand.NewSource(415))
			for range 500 {
				var seq strings.Builder
				for range 100 {
					const alphabet = "abcdefghijklmnopqrstuvwxyz1234567890 \b\b\b\b,./;'=-[?! "
					seq.WriteByte(alphabet[rng.Intn(len(alphabet))])
				}
				replay(seq.String())
			}
			check(t, driver(t, "compose"), &keys, &want)
			t.Logf("%d 次按鍵", count)
		})
	}
}

func TestLegal(t *testing.T) {
	var in, want bytes.Buffer
	for _, initial := range " ㄅㄆㄇㄈㄉㄊㄋㄌㄍㄎㄏㄐㄑㄒㄓㄔㄕㄖㄗㄘㄙ" {
		for _, medial := range " ㄧㄨㄩ" {
			for _, final := range " ㄚㄛㄜㄝㄞㄟㄠㄡㄢㄣㄤㄥㄦ" {
				base := strings.ReplaceAll(string([]rune{initial, medial, final}), " ", "")
				if base == "" {
					continue
				}
				for tone := 1; tone <= 5; tone++ {
					s := zhuyin.Syllable(base).WithTone(tone)
					fmt.Fprintln(&in, s)
					fmt.Fprintln(&want, btoi(s.Legal()))
				}
			}
		}
	}
	check(t, driver(t, "compose", "legal"), &in, &want)
}
