package main

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/core/vocab"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/vocabapi"
)

// 只在使用者開啟本機 API 時由 C 引擎啟動。沿用公開 HTTP、MCP 與權杖處理，
// 不載入詞庫。私有連線只傳詞彙指令與狀態，父程序關閉連線時一併停止監聽。
type apiLink struct {
	mu      sync.Mutex
	out     io.Writer
	replies chan apiReply
	done    chan struct{}
}

type apiReply struct {
	OK       bool                 `json:"ok"`
	Invalid  bool                 `json:"invalid"`
	Draining bool                 `json:"draining"`
	NotSaved bool                 `json:"not_saved"`
	Vocab    *proto.VocabResponse `json:"vocab"`
}

// 只適用於父子程序之間。HTTP 請求仍限 1 MiB，片語回覆還可能包含整份批次。
const apiFrameMax = 16 << 20

func (p *apiLink) read(in io.Reader) {
	defer close(p.done)
	for {
		var head [4]byte
		if _, err := io.ReadFull(in, head[:]); err != nil {
			return
		}
		n := binary.LittleEndian.Uint32(head[:])
		if n == 0 || n > apiFrameMax {
			return
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(in, b); err != nil {
			return
		}
		var reply apiReply
		if json.Unmarshal(b, &reply) != nil || !reply.OK {
			return
		}
		p.replies <- reply
	}
}

// 將一問一答序列化。失聯後不重送，避免把已經寫入的修改執行兩次。
func (p *apiLink) exchange(request any) apiReply {
	b, err := json.Marshal(request)
	if err != nil || len(b) > apiFrameMax {
		return apiReply{}
	}
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(len(b)))
	if _, err = p.out.Write(head[:]); err != nil {
		return apiReply{}
	}
	if _, err = p.out.Write(b); err != nil {
		return apiReply{}
	}
	select {
	case r := <-p.replies:
		return r
	case <-p.done:
		return apiReply{}
	}
}

func (p *apiLink) available() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.exchange(map[string]int64{"api_last_used": time.Now().Unix()})
	if !r.OK || r.Draining {
		return "引擎正在交接，請稍後再試"
	}
	return ""
}

func (p *apiLink) Vocab(req proto.VocabRequest) proto.VocabResponse {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.exchange(map[string]proto.VocabRequest{"vocab": req})
	if r.NotSaved {
		return proto.VocabResponse{Error: &vocab.Error{Code: vocabapi.CodeNotSaved, Item: -1, Msg: "修改已經生效，但自訂詞彙檔沒有寫進去，輸入法引擎交接或結束前會再試一次"}}
	}
	if r.Invalid {
		return proto.VocabResponse{Error: &vocab.Error{Code: "bad_request", Item: -1, Msg: "詞彙指令格式不正確"}}
	}
	if r.Vocab == nil {
		return proto.VocabResponse{Error: &vocab.Error{Code: "unavailable", Item: -1, Msg: "引擎正在交接，請稍後再試"}}
	}
	return *r.Vocab
}

func serveAPI(dir, version string, in io.Reader, out io.Writer) {
	link := &apiLink{out: out, replies: make(chan apiReply), done: make(chan struct{})}
	go link.read(in)
	api := &vocabapi.Server{Doer: link, Dir: dir, Version: version, Unavailable: link.available}
	// 接受第一個 HTTP 請求前，先向引擎回報實際監聽結果。
	link.mu.Lock()
	stop, info := api.Start(log.New(os.Stderr, product.ID+"-update: ", 0))
	defer stop()
	state := info()
	ack := link.exchange(state)
	link.mu.Unlock()
	if ack.OK && state["api_state"] == "listening" {
		<-link.done
	}
}
