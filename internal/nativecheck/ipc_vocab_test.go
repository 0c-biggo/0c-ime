//go:build (nativecheck || nativegolden) && (linux || darwin || windows)

package nativecheck

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
)

// 每筆指令都檢查回覆送到時的檔案。失敗或沒有變更的指令也必須保持原檔。
func (p *ipcProbe) vocabReplay() func(proto.VocabRequest) *proto.VocabResponse {
	p.Helper()
	path := filepath.Join(filepath.Dir(p.user), "vocab.json")
	read := func() []byte {
		b, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			p.Fatal(err)
		}
		return b
	}
	prev := read()
	count, edits := 0, 0
	run := p.compareWith(1, func(env ipc.Envelope, reply ipc.Reply) {
		if env.Vocab == nil {
			return
		}
		count++
		if !reply.OK || reply.Vocab == nil {
			p.Fatalf("指令失敗 %+v", reply)
		}
		raw := read()
		if reply.Vocab.Changed {
			edits++
			checkCustomSave(p.T, count, string(raw), p.want.vocab())
		} else if !bytes.Equal(prev, raw) {
			p.Fatalf("第 %d 筆 %s 未修改卻改寫原檔", count, env.Vocab.Op)
		}
		prev = raw
	})
	return func(q proto.VocabRequest) *proto.VocabResponse {
		p.Helper()
		if q.Op == "drain" {
			run(ipc.Envelope{Op: "drain"})
			if got, want := p.wait(), fmt.Sprintf("0 0 %d", edits); got != want {
				p.Fatalf("事件次數 %q want %q", got, want)
			}
			return nil
		}
		return run(ipc.Envelope{Op: "vocab", Vocab: &q}).Vocab
	}
}

func TestIPCVocabEdits(t *testing.T) {
	dir, _ := dataFixture(t)
	user := filepath.Join(t.TempDir(), "user.json")
	ask := startUserIPC(t, dir, 1, user).vocabReplay()
	first := vocab.Entry{Text: "　風警 ", Readings: []string{" ㄈㄥ　ㄐㄧㄥˇ ", "ㄈㄥ ㄐㄧㄥˇ"}}
	second := vocab.Entry{Text: "風警", Readings: []string{"ㄈㄥ ㄐㄧㄥˋ"}}
	add := proto.VocabRequest{Op: "add", Source: "assistant", Words: []vocab.Entry{first, second, {Text: "PC"}, {Text: "pc"}, {Text: "P2"}, {Text: "p-3"}, {Text: "p.4"}}}
	r := ask(add)
	if !r.OK || r.Version != 1 || r.Count != vocabCount(6) || r.Stored != 6 || r.Batch == nil || len(r.Batch.Changes) != 6 || r.Batch.Time != 1700000000 {
		t.Fatal(r)
	}
	ask(add)
	ask(proto.VocabRequest{Op: "list"})
	ask(proto.VocabRequest{Op: "batches"})
	ask(proto.VocabRequest{Op: "batches", Batch: 1})
	ask(proto.VocabRequest{Op: "batches", Batch: 999})
	req := proto.VocabRequest{Op: "readings", Text: " 風警", Expect: []string{"ㄈㄥ ㄐㄧㄥˇ", "ㄈㄥ ㄐㄧㄥˋ"}, Readings: second.Readings}
	ask(req)
	ask(req)
	ask(proto.VocabRequest{Op: "undo", Batch: 1})
	ask(proto.VocabRequest{Op: "undo", Batch: 2})
	ask(proto.VocabRequest{Op: "remove", Texts: []string{" PC", "PC", "風警"}})
	ask(proto.VocabRequest{Op: "drain"})

	t.Run("restart", func(t *testing.T) {
		ask := startUserIPC(t, dir, 1, user).vocabReplay()
		for _, id := range []uint64{4, 4, 5, 6, 999} {
			ask(proto.VocabRequest{Op: "undo", Batch: id})
		}
		ask(proto.VocabRequest{Op: "batches"})
		ask(proto.VocabRequest{Op: "batches", Batch: 4})
		ask(proto.VocabRequest{Op: "list"})
		ask(proto.VocabRequest{Op: "drain"})
	})
}

func TestIPCVocabPhrases(t *testing.T) {
	dir, _ := dataFixture(t)
	ask := startIPC(t, dir, 1).vocabReplay()
	for _, q := range []proto.VocabRequest{
		{Op: "phrase-add", Texts: []string{"第一行\n第二行", "　空白保留　", strings.Repeat("🙂好", 11)}},
		{Op: "phrase-move", ID: 3, To: -1}, {Op: "phrase-move", ID: 3, To: 0}, {Op: "phrase-move", ID: 1, To: 99},
		{Op: "phrase-move", ID: 10}, {Op: "phrase-remove", IDs: []uint64{1, 4}},
		{Op: "batches"}, {Op: "batches", Batch: 2}, {Op: "undo", Batch: 2},
		{Op: "phrase-remove", IDs: []uint64{2, 1}}, {Op: "undo", Batch: 1},
		{Op: "phrase-add", Texts: []string{"不重用編號"}}, {Op: "undo", Batch: 4},
		{Op: "batches"}, {Op: "batches", Batch: 6}, {Op: "phrases"},
		{Op: "phrase-add", Texts: []string{"正常", "　 "}},
		{Op: "phrase-add", Texts: []string{strings.Repeat("字", 1001)}},
		{Op: "phrase-add", Texts: make([]string, 200)}, {Op: "drain"},
	} {
		ask(q)
	}
}

func TestIPCVocabRejected(t *testing.T) {
	dir, _ := dataFixture(t)
	ask := startIPC(t, dir, 1).vocabReplay()
	for _, req := range []proto.VocabRequest{
		{Op: "add"}, {Op: "add", Words: make([]vocab.Entry, 501)},
		{Op: "remove"}, {Op: "remove", Texts: []string{" 缺詞 "}},
		{Op: "readings", Text: " 不存在 "},
		{Op: "add", Words: []vocab.Entry{{Text: "五", Readings: []string{"ㄨ", "ㄨˊ", "ㄨˇ", "ㄨˋ"}}}},
		{Op: "add", Words: []vocab.Entry{{Text: "五", Readings: []string{"ㄨ˙"}}}},
		{Op: "readings", Text: "五", Readings: []string{"ㄨ", "ㄨˊ", "ㄨˇ", "ㄨˋ", "ㄨ˙"}},
		{Op: "readings", Text: "五", Readings: []string{"ㄅㄩ"}},
		{Op: "remove", Texts: []string{"五", "找不到"}},
	} {
		ask(req)
	}
	for _, bad := range []vocab.Entry{{}, {Text: "123"}, {Text: "x!"}, {Text: "你a"}, {Text: "🙂"}, {Text: strings.Repeat("x", 33)},
		{Text: strings.Repeat("你", 33)}, {Text: "你好"}, {Text: "你好", Readings: []string{"ㄏㄠˇ"}},
		{Text: "你", Readings: []string{" ㄅㄩ "}}, {Text: "abc", Readings: []string{"ㄚ"}}} {
		ask(proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "first"}, bad}})
	}
	if r := ask(proto.VocabRequest{Op: "list"}); r.Count != vocabCount(1) || r.Stored != 1 || r.Version != 1 || r.Words[0].Text != "五" {
		t.Fatal(r)
	}
	ask(proto.VocabRequest{Op: "drain"})
}

func TestIPCVocabConcurrent(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 1)
	a, b := p.dial(p.current), p.dial(p.legacy)
	add := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "好", Readings: []string{"ㄏㄠˇ"}}}}
	if r := exchange(t, a, ipc.Envelope{Op: "vocab", Vocab: &add}); r.Vocab == nil || !r.Vocab.Changed {
		t.Fatal(r)
	}
	// Go 的 omitempty 會省略空陣列，直接送 JSON 確認空的舊讀音仍要檢查。
	raw := json.RawMessage(`{"op":"vocab","vocab":{"op":"readings","text":"好","readings":["ㄏㄠˋ"],"expect":[]}}`)
	if err := ipc.WriteFrame(b, raw); err != nil {
		t.Fatal(err)
	}
	var reply ipc.Reply
	if err := ipc.ReadFrame(b, &reply); err != nil {
		t.Fatal(err)
	}
	if r := reply.Vocab; r == nil || r.OK || r.Error == nil || r.Error.Code != "conflict" || r.Version != 1 {
		t.Fatal(r)
	}
	id := p.call(a, "open").Session
	p.typeAt(a, id, "cl3")
	req := proto.VocabRequest{Op: "readings", Text: "好", Readings: []string{"ㄏㄠˋ"}, Expect: []string{"ㄏㄠˇ"}}
	if r := exchange(t, b, ipc.Envelope{Op: "vocab", Vocab: &req}); r.Vocab == nil || !r.Vocab.Changed {
		t.Fatal(r)
	}
	req.Readings = []string{"ㄏㄠ"}
	if r := exchange(t, a, ipc.Envelope{Op: "vocab", Vocab: &req}).Vocab; r == nil || r.OK || r.Error == nil || r.Error.Code != "conflict" || r.Version != 2 {
		t.Fatal(r)
	}
	if v := p.typeAt(a, id, "\n"); v.Commit != "好" {
		t.Fatal(v)
	}
	p.call(b, "drain")
	p.wait()
}

func TestIPCVocabInvalidFrame(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 1)
	c := p.dial(p.legacy)
	for _, bad := range []string{`"ids":[-1]`, `"expect":true`, `"words":[{"word":"ok"},{"word":3}]`, `"to":"a"`, `"readings":[1]`, `"texts":"abc"`} {
		other := p.dial(p.current)
		other.SetDeadline(time.Now().Add(3 * time.Second))
		if err := ipc.WriteFrame(other, json.RawMessage(`{"op":"vocab","vocab":{"op":"add",`+bad+`}}`)); err != nil {
			t.Fatal(err)
		}
		var r ipc.Reply
		if err := ipc.ReadFrame(other, &r); !errors.Is(err, io.EOF) {
			t.Fatalf("%s %v %+v", bad, err, r)
		}
		other.Close()
	}
	if r := exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: "status"}}); r.Vocab == nil || r.Vocab.Version != 0 {
		t.Fatal(r)
	}
	p.call(c, "drain")
	p.wait()
}

func TestIPCLearning(t *testing.T) {
	dir, _ := dataFixture(t)
	root := t.TempDir()
	user := filepath.Join(root, "user.json")
	dataWrite(t, root, "user.json", []byte(`{
        "Format":8,"Time":1699999200,
        "PhraseOrder":["風警","你好"],"Phrases":{"你好":"ㄋㄧˇ ㄏㄠˇ","風警":"ㄈㄥ ㄐㄧㄥˇ"},
        "PhraseSeen":{"你好":3,"風警":4},"Picked":{"ㄏㄠˇ":["好","郝"]},
        "Tombstones":{"PCloud":true,"pcloud":true,"放棄":true},
        "Readings":{"你好\tㄋㄧˇ ㄏㄠˇ":true,"風警\tㄈㄥ ㄐㄧㄥˋ":true,"風景\tㄈㄥ ㄐㄧㄥˇ":true,"好\tㄏㄠˇ":true,"放棄\tㄈㄤˋ ㄑㄧˋ":true},
        "Uni":{"風警":4,"你好":3,"風景":1},"Total":8,
        "Bi":{"風景\t你好":3,"風警\t好":2},"Ctx":{"風景":3,"風警":2}
    }`))
	p := startUserIPC(t, dir, 1, user)
	changes := 0
	run := p.compareWith(1, func(env ipc.Envelope, reply ipc.Reply) {
		if env.Vocab == nil || !reply.Vocab.Changed || !proto.LearningOp(env.Vocab.Op) {
			return
		}
		changes++
		p.checkStore(env.Vocab.Op)
	})
	ask := func(op string, undo uint64, words ...string) *proto.VocabResponse {
		t.Helper()
		return run(ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: op, Texts: words, Undo: undo}}).Vocab
	}
	if r := ask("learned", 0); len(r.Learned) != 4 || r.Learned[0].Text != "風警" || r.Learned[0].Uses != 4 || r.ForgottenCount != 2 {
		t.Fatal(r)
	}
	ask("forgotten", 0)
	ask("keep", 0, "你好", "不存在")
	ask("keep", 0, "風警", "你好")
	ask("list", 0)
	ask("learned", 0)
	ask("unlearn", 0, " ", "　")
	ask("unlearn", 0, "沒有記錄")
	u := ask("forget", 0, " 風 ", "好", "好", "MyToken", "　")
	if !u.Changed || u.Undo == 0 || u.ForgottenCount != 5 {
		t.Fatal(u)
	}
	ask("forgotten", 0)
	ask("learned", 0)
	ask("forget", 0, "風", "好")
	r := ask("relearn", 0, "mytoken", "PCLOUD", "放棄")
	ask("forgotten", 0)
	ask("learned-undo", r.Undo)
	ask("learned-undo", r.Undo)
	ask("learned-undo", u.Undo)
	ask("learned", 0)
	u = ask("unlearn", 0, "風警", "你好")
	ask("learned", 0)
	ask("learned-undo", u.Undo)
	ask("relearn", 0, "pCloud")
	ask("forgotten", 0)
	// 大量詞共用前綴、大小寫別名和重複值，恢復時只移除完全匹配的詞。
	var mixed, even []string
	for i := 0; i < 1000; i++ {
		word := fmt.Sprintf("Project%d", i)
		mixed = append(mixed, word, word)
		if i%2 == 0 {
			even = append(even, strings.ToLower(word))
		}
	}
	before := ask("forgotten", 0).ForgottenCount
	block := ask("forget", 0, mixed...)
	if got := ask("forgotten", 0).ForgottenCount; got != before+1000 {
		t.Fatal(got)
	}
	allow := ask("relearn", 0, even...)
	if got := ask("forgotten", 0).ForgottenCount; got != before+500 {
		t.Fatal(got)
	}
	ask("learned-undo", allow.Undo)
	ask("learned-undo", block.Undo)
	if got := ask("forgotten", 0).ForgottenCount; got != before {
		t.Fatal(got)
	}
	run(ipc.Envelope{Op: "drain"})
	if got, want := p.wait(), fmt.Sprintf("%d %d 1", changes, changes); got != want {
		t.Fatalf("事件 %q want %q", got, want)
	}
	t.Run("restart", func(t *testing.T) {
		p := startUserIPC(t, dir, 1, user)
		run = p.compare(1)
		ask("learned", 0)
		ask("forgotten", 0)
		ask("learned-undo", 1)
		run(ipc.Envelope{Op: "drain"})
		p.wait()
	})
}

func TestIPCLearningHistory(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 2048)
	c := p.dial(p.current)
	ask := func(op string, id uint64, words ...string) *proto.VocabResponse {
		t.Helper()
		return exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: op, Texts: words, Undo: id}}).Vocab
	}
	for i := 1; i <= 21; i++ {
		if r := ask("forget", 0, fmt.Sprintf("詞%d", i)); r.Undo != uint64(i) {
			t.Fatal(r)
		}
	}
	if ask("learned-undo", 1).OK || !ask("learned-undo", 2).Changed {
		t.Fatal("只保留最近二十批")
	}
	p.advance(c)
	if !ask("learned-undo", 3).Changed {
		t.Fatal("剛好十分鐘仍可復原")
	}
	id := p.call(c, "open").Session
	p.typeAt(c, id, "ji3\n")
	p.advance(c)
	if ask("learned-undo", 4).OK {
		t.Fatal("超過十分鐘")
	}
	next := ask("forget", 0, "重設").Undo
	if !p.call(c, "reset_personal").OK || ask("learned-undo", next).OK || ask("forgotten", 0).ForgottenCount != 0 {
		t.Fatal("清除後仍可復原")
	}
	if ask("forget", 0, "後續").Undo <= next {
		t.Fatal("重用舊復原編號")
	}
	p.call(c, "drain")
	p.wait()
}

func TestIPCVocabLimits(t *testing.T) {
	dir, _ := dataFixture(t)
	for _, n := range []int{9999, 10001} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			root := t.TempDir()
			words := make([]vocab.Word, n)
			for i := range words {
				words[i] = vocab.Word{Text: fmt.Sprintf("word%d", i)}
			}
			raw, err := json.Marshal(map[string]any{"format": 1, "words": words})
			if err != nil {
				t.Fatal(err)
			}
			dataWrite(t, root, "vocab.json", raw)
			ask := startUserIPC(t, dir, 1, filepath.Join(root, "user.json")).vocabReplay()
			ask(proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "abc"}, {Text: "abc"}, {Text: "def"}}})
			single := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "abc"}}}
			res := ask(single)
			if n == 9999 {
				if !res.Changed || res.Count != vocabCount(10000) || res.Stored != 10000 {
					t.Fatal(res)
				}
			} else {
				if res.Changed || res.Error == nil || res.Error.Code != vocab.CodeOverLimit {
					t.Fatal(res)
				}
				ask(proto.VocabRequest{Op: "remove", Texts: []string{"word0"}})
				page := ask(proto.VocabRequest{Op: "list", Offset: 9999})
				if page.Count != vocabCount(10000) || page.Stored != 10000 || len(page.Words) != 1 || page.Words[0].Text != "word10000" {
					t.Fatal(page)
				}
				ask(single)
				ask(proto.VocabRequest{Op: "remove", Texts: []string{"word1"}})
				if r := ask(single); !r.Changed || r.Count != vocabCount(10000) || r.Stored != 10000 {
					t.Fatal(r)
				}
			}
			ask(proto.VocabRequest{Op: "drain"})
		})
	}
}

func TestIPCVocabQuery(t *testing.T) {
	for _, which := range []string{"fixture", "pack"} {
		t.Run(which, func(t *testing.T) {
			dir, _ := dataFixture(t)
			if which == "pack" {
				dir = os.Getenv("ZC_NATIVE_DATA")
				if dir == "" {
					t.Skip("未指定完整資料包")
				}
			}
			p := startIPC(t, dir, 1)
			ask := p.vocabReplay()
			words := []string{" 風景　", "都市", "喔", "喔🙂", "她們", "吉他", "𠀀星", "pCloud", "123", "  ", "", "空氣你好", "星空", "長長長長長長長長長", "你好", "好"}
			if which == "pack" {
				words = append(words, "銀行", "行", "還", "覺", "音樂", "快樂", "樂", "曾小明", "曾經", "明", "了", "重新", "重點", "長大", "長度", "高雄市", "行動電話", "臺灣", "靈犀注音", "英文ABC", "ㄅ")
				for _, ch := range "曾行樂長還會更明覺聽說為好語得的了假著教差系重數調種朝處給要與難空都分上沒只地和看中大不發" {
					words = append(words, string(ch))
				}
			}
			a := ask(proto.VocabRequest{Op: "annotate", Texts: words}).Annotations
			if len(a) != len(words) || !a[7].English || !a[3].Unknown || a[3].Reading != "" || a[9].Text != "" {
				t.Fatal(a)
			}
			if which == "fixture" && (!a[1].Exists || a[1].Reading != "ㄉㄨ ㄕˋ" || a[1].Chars[0].Ambiguous) {
				t.Fatal(a[1])
			}
			ask(proto.VocabRequest{Op: "rank"})
			list := []vocab.Entry{
				{Text: "PC"}, {Text: "風警", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ", "ㄈㄥ ㄐㄧㄥˋ"}},
				{Text: "風景", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ"}}, {Text: "鳳景", Readings: []string{"ㄈㄥ ㄐㄧㄥˇ"}},
				{Text: "牠", Readings: []string{"ㄊㄚ"}}, {Text: "它", Readings: []string{"ㄊㄚ"}},
				{Text: strings.Repeat("好", 32), Readings: []string{strings.Repeat("ㄏㄠˇ ", 32)}},
			}
			ask(proto.VocabRequest{Op: "add", Words: list})
			if rank := ask(proto.VocabRequest{Op: "rank"}); len(rank.Ranks) != 7 {
				t.Fatal(rank)
			}
			ask(proto.VocabRequest{Op: "rank", Texts: []string{"不存在", " 風警", "風景"}, Limit: 1})
			ask(proto.VocabRequest{Op: "rank", Texts: []string{"它", "牠", "它", "PC", "鳳景"}, Limit: 600})
			ask(proto.VocabRequest{Op: "remove", Texts: []string{"風景", "它"}})
			ask(proto.VocabRequest{Op: "rank"})
			ask(proto.VocabRequest{Op: "annotate", Texts: words})
			ask(proto.VocabRequest{Op: "drain"})
		})
	}
}

func TestIPCVocabRankSplit(t *testing.T) {
	dir, _ := dataFixture(t)
	root := t.TempDir()
	dataWrite(t, root, "user.json", []byte(`{"Format":8,"Time":1699999200,"Uni":{"他":100,"好":100},"Total":200,
    "Ctx":{"<s>":100,"他":100},"Bi":{"<s>\t他":100,"他\t好":100},"Readings":{"牠郝\tㄊㄚ ㄏㄠˇ":true}}`))
	dataWrite(t, root, "vocab.json", []byte(`{"format":1,"words":[{"word":"牠郝","readings":["ㄊㄚ ㄏㄠˇ"]}]}`))
	p := startUserIPC(t, dir, 1, filepath.Join(root, "user.json"))
	ask := p.vocabReplay()
	ranks := ask(proto.VocabRequest{Op: "rank"}).Ranks
	if len(ranks) != 1 || ranks[0].First || ranks[0].Index != 1 || ranks[0].Ahead != "他好" || !ranks[0].Learned {
		t.Fatal(ranks)
	}
	ask(proto.VocabRequest{Op: "drain"})
}

func TestIPCVocabHistory(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 1)
	ask := p.vocabReplay()
	for i := 1; i <= 51; i++ {
		ask(proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: fmt.Sprintf("item%d", i)}}})
	}
	ask(proto.VocabRequest{Op: "undo", Batch: 1})
	ask(proto.VocabRequest{Op: "batches", Batch: 1})
	batches := ask(proto.VocabRequest{Op: "batches"}).Batches
	if len(batches) != 50 || batches[0].ID != 51 || batches[49].ID != 2 {
		t.Fatal(batches)
	}
	ask(proto.VocabRequest{Op: "undo", Batch: 2})
	ask(proto.VocabRequest{Op: "drain"})
}

func TestIPCVocabRetry(t *testing.T) {
	dir, _ := dataFixture(t)
	p := startIPC(t, dir, 0)
	root := filepath.Dir(p.user)
	dataWrite(t, root, "vocab.json", []byte("external"))
	c := p.dial(p.current)
	q := proto.VocabRequest{Op: "add", Words: []vocab.Entry{{Text: "PC"}}}
	if r := exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &q}).Vocab; r == nil || !r.Changed {
		t.Fatal(r)
	}
	p.call(c, "drain")
	if _, err := c.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatal(err)
	}
	c = p.dial(p.legacy)
	if v := exchange(t, c, ipc.Envelope{Op: "vocab", Vocab: &proto.VocabRequest{Op: "status"}}).Vocab; v == nil || v.Count != vocabCount(1) || v.Stored != 1 {
		t.Fatal(v)
	}
	if string(dataRead(t, root, "vocab.json")) != "external" {
		t.Fatal("覆寫外部檔案")
	}
	if err := os.Remove(filepath.Join(root, "vocab.json")); err != nil {
		t.Fatal(err)
	}
	p.call(c, "drain")
	if events := p.wait(); events != "0 0 1" {
		t.Fatal(events)
	}
	v, err := vocab.Load(bytes.NewReader(dataRead(t, root, "vocab.json")))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := v.Lookup("PC"); !ok || v.Version() != 1 {
		t.Fatal("交接重試未保存詞庫")
	}
}
