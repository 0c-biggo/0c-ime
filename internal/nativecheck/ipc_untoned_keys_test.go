//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
)

// 實體注音鍵也能單獨啟用簡拼。手機共存模式另將實體鍵交給混打。
const (
	ipcAbbreviation = 1 << 22
	ipcCoexist      = 1 << 12
)

func toneOption(enabled bool) int {
	if enabled {
		return ipcToneOptional
	}
	return 0
}

// 只送實際打的符號，不補聲調。「ㄋㄧㄏㄠ」為 sucl，空白是一聲。
func bareKeys(text string) string {
	var keys strings.Builder
	for _, r := range text {
		if r == ' ' {
			keys.WriteByte(' ')
		} else {
			keys.WriteString(layout.Standard.Keys(zhuyin.Syllable(string(r)))[:1])
		}
	}
	return keys.String()
}

func (s *sessionBox) bare(text string) proto.Snapshot {
	s.engine.Helper()
	return s.typeKeys(bareKeys(text))
}

// 手機預覽不經桌面 IPC，直接用 decode 的 session 和 preview 指令。flags 採 decode 的位元，換行表示 Enter。
func previewPending(t *testing.T, data string, flags int, keys string) []string {
	t.Helper()
	p := &learningProbe{t: t, dir: data}
	p.add(fmt.Sprintf("s\t0\t%d", flags))
	for _, k := range keys {
		if k == '\n' {
			p.key(proto.KeyEnter)
		} else {
			p.key(string(k))
		}
	}
	id := p.add("preview\t\t")
	p.run()
	fields := strings.Split(p.replies[id], "\t")
	if fields[0] != strconv.Itoa(len(fields)-1) {
		t.Fatalf("預覽候選數不符 %q", fields)
	}
	var words []string
	for _, item := range fields[1:] {
		_, word, ok := strings.Cut(item, ",")
		if !ok || word == "" {
			t.Fatalf("預覽候選格式錯誤 %q", item)
		}
		words = append(words, word)
	}
	return words
}
