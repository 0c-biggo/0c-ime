//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/0c-biggo/0c-ime/core/layout"
	"github.com/0c-biggo/0c-ime/core/lexicon"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/zhuyin"
	"github.com/0c-biggo/0c-ime/internal/sessiontest"
)

func layoutPair(t *testing.T, setup string) (*touchProbe, *touchProbe, []lexicon.Entry) {
	t.Helper()
	_, sys, words := sessiontest.GoldenSession()
	data, _ := engineTestPack(t, words, sys)
	return openDataProbe(t, data, "s\t0\t0"), openDataProbe(t, data, setup), words
}

// #324：漢語拼音打聲調時，每打完一個音節的快照（組字、游標、候選、補全）都跟用注音打同一個讀音完全相同，
// 送出的文字也相同。拼音只是另一種按鍵，選字全交給同一個引擎。詞庫同 plainSessionGolden 的亂數詞庫。
func TestPinyinMatchesZhuyin(t *testing.T) {
	zs, ps, words := layoutPair(t, "s\t3\t0")
	rng := rand.New(rand.NewSource(324))
	compared := 0
	for range 200 {
		var reading []zhuyin.Syllable
		for range 1 + rng.Intn(3) {
			reading = append(reading, words[rng.Intn(len(words))].Reading...)
		}
		typable := true
		for _, y := range reading {
			typable = typable && layout.Pinyin.Keys(y) != ""
		}
		if !typable {
			continue
		}
		for _, y := range reading {
			var zsnap, psnap proto.Snapshot
			for _, k := range layout.Standard.Keys(y) {
				zsnap = zs.send(proto.Request{Type: proto.Key, Key: string(k)})
			}
			for _, k := range layout.Pinyin.Keys(y) {
				psnap = ps.send(proto.Request{Type: proto.Key, Key: string(k)})
			}
			zsnap.Revision, psnap.Revision = 0, 0
			if !reflect.DeepEqual(zsnap, psnap) {
				t.Fatalf("%v 打到 %s：注音 %+v\n拼音 %+v", reading, y, zsnap, psnap)
			}
			compared++
		}
		if rng.Intn(3) == 0 { // 開候選選第二個，兩邊一樣
			zsnap := zs.send(proto.Request{Type: proto.Key, Key: proto.KeyDown})
			psnap := ps.send(proto.Request{Type: proto.Key, Key: proto.KeyDown})
			if zsnap.Candidates != nil && len(zsnap.Candidates.Items) > 1 {
				zsnap = zs.send(proto.Request{Type: proto.Key, Key: "2"})
				psnap = ps.send(proto.Request{Type: proto.Key, Key: "2"})
			}
			if zsnap.Text() != psnap.Text() {
				t.Fatalf("%v 選字後：注音 %q、拼音 %q", reading, zsnap.Text(), psnap.Text())
			}
		}
		z := zs.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter}).Commit
		p := ps.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter}).Commit
		if z != p || z == "" {
			t.Fatalf("%v 送出：注音 %q、拼音 %q", reading, z, p)
		}
	}
	if compared < 300 {
		t.Fatalf("只比較了 %d 個音節", compared)
	}
}

// 小鶴雙拼打聲調時，每打完一個音節的快照都跟用注音打同一個讀音完全相同，送出的文字也相同：
// 雙拼只是另一種按鍵，選字全交給同一個引擎（同 TestPinyinMatchesZhuyin）。
func TestXiaoheMatchesZhuyin(t *testing.T) {
	zs, xs, words := layoutPair(t, "s\t4\t0")
	rng := rand.New(rand.NewSource(2026))
	compared := 0
	for range 200 {
		var reading []zhuyin.Syllable
		for range 1 + rng.Intn(3) {
			reading = append(reading, words[rng.Intn(len(words))].Reading...)
		}
		typable := true
		for _, y := range reading {
			k := layout.Xiaohe.Keys(y)
			if len(k) < 2 {
				typable = false
				break
			}
			pair, _ := layout.Xiaohe.Pair(k[:2])
			b, _ := zhuyin.PinyinSyllable(pair[0])
			typable = typable && b == y.Base() // 跳過 lo、lüan 這種兩鍵預設是別的音節的讀音
		}
		if !typable {
			continue
		}
		for _, y := range reading {
			var zsnap, xsnap proto.Snapshot
			for _, k := range layout.Standard.Keys(y) {
				zsnap = zs.send(proto.Request{Type: proto.Key, Key: string(k)})
			}
			for _, k := range layout.Xiaohe.Keys(y) {
				xsnap = xs.send(proto.Request{Type: proto.Key, Key: string(k)})
			}
			zsnap.Revision, xsnap.Revision = 0, 0
			if !reflect.DeepEqual(zsnap, xsnap) {
				t.Fatalf("%v 打到 %s：注音 %+v\n雙拼 %+v", reading, y, zsnap, xsnap)
			}
			compared++
		}
		z := zs.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter}).Commit
		x := xs.send(proto.Request{Type: proto.Key, Key: proto.KeyEnter}).Commit
		if z != x || z == "" {
			t.Fatalf("%v 送出：注音 %q、雙拼 %q", reading, z, x)
		}
	}
	if compared < 300 {
		t.Fatalf("只比較了 %d 個音節", compared)
	}
}
