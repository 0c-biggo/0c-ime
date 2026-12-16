// Package neuraltest 提供 Go 和 C 推論宿主測試共用的模型檔與 worker 協定。
package neuraltest

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"io"
	"math"
	"os"
	"strconv"
	"time"
)

const (
	nativeProtocol = 1
	replyLimit     = 4 << 20
	statusInput    = 3
	opPunct        = 2
	charOffset     = 8
	tokenSEP       = 2
)

// RunWorker 在測試子程序中模擬 worker.c 的二進位協定。
func RunWorker() {
	mode := os.Getenv("ZUIN_TEST_NATIVE_CHILD")
	if mode == "" {
		return
	}
	switch mode {
	case "silent_exit":
		os.Exit(1)
	case "failed_open":
		os.Stderr.WriteString("0c-neural: open: not a qsel model this runtime knows\n")
		os.Exit(1)
	case "hold_ready":
		for {
			if _, err := os.Stat(os.Args[2]); os.IsNotExist(err) {
				break
			} else if err != nil {
				os.Exit(2)
			}
			time.Sleep(time.Millisecond)
		}
	case "slow_ready":
		time.Sleep(time.Hour)
	}
	le := binary.LittleEndian
	out := bufio.NewWriter(os.Stdout)
	frame := func(parts ...[]byte) {
		n := 0
		for _, p := range parts {
			n += len(p)
		}
		binary.Write(out, le, uint32(n))
		for _, p := range parts {
			out.Write(p)
		}
		out.Flush()
	}
	ready := make([]byte, 88)
	copy(ready, "0CNEURAL")
	kind, _ := strconv.Atoi(os.Getenv("ZUIN_TEST_NATIVE_KIND"))
	classes, _ := strconv.Atoi(os.Getenv("ZUIN_TEST_NATIVE_CLASSES"))
	le.PutUint32(ready[8:], nativeProtocol)
	le.PutUint32(ready[12:], uint32(kind))
	le.PutUint32(ready[16:], uint32(classes))
	d, _ := hex.DecodeString(os.Getenv("ZUIN_TEST_NATIVE_DATA"))
	s, _ := hex.DecodeString(os.Getenv("ZUIN_TEST_NATIVE_SRC"))
	copy(ready[24:], d)
	copy(ready[56:], s)
	if mode == "bad_ready" {
		ready[60] ^= 1
	}
	frame(ready)
	if mode == "exit_ready" {
		os.Exit(0)
	}
	if mode == "slow_read" {
		time.Sleep(150 * time.Millisecond) // 父端寫到管線填滿後，才讀第一個請求
	}
	in := bufio.NewReader(os.Stdin)
	for {
		var n uint32
		if binary.Read(in, le, &n) != nil {
			os.Exit(0)
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(in, b); err != nil {
			os.Exit(0)
		}
		seq, op, body := le.Uint32(b), b[4], b[5:]
		switch mode {
		case "slow_read":
			if len(body) != 1<<20 || body[len(body)-1] != byte(seq) {
				os.Exit(4)
			}
		case "timeout":
			time.Sleep(time.Second)
		case "slow_all": // 每個請求都要 500 ms
			time.Sleep(500 * time.Millisecond)
		case "slow_first": // 只有第一個請求慢（CPU 一時被占滿），之後正常
			if seq == 1 {
				time.Sleep(150 * time.Millisecond)
			}
		case "crash":
			os.Exit(3)
		case "wrong_id":
			seq++
		case "oversize":
			binary.Write(out, le, uint32(replyLimit+1))
			out.Flush()
			continue
		}
		head := make([]byte, 5)
		le.PutUint32(head, seq)
		if mode == "einput" {
			head[4] = statusInput
			frame(head)
			continue
		}
		if op == opPunct {
			L := int(le.Uint32(body))
			res := make([]byte, 8+4*L*classes)
			le.PutUint32(res, uint32(L))
			le.PutUint32(res[4:], uint32(classes))
			for i := range L {
				p := make([]float32, classes)
				p[0] = 1
				if id := int64(le.Uint64(body[4+8*i:])); id >= charOffset && (id-charOffset)%2 == 1 { // 字表裡第奇數個字之後補「，」
					p[0], p[1] = 0.1, 0.9
				}
				for k, v := range p {
					le.PutUint32(res[8+4*(i*classes+k):], math.Float32bits(v))
				}
			}
			frame(head, res)
			continue
		}
		L, R := int(le.Uint64(body)), int(le.Uint64(body[16:]))
		if mode == "wrong_count" {
			R++
		}
		res := make([]byte, 4+4*R)
		le.PutUint32(res, uint32(R))
		for row := range R {
			v := float32(row % 2 * 20) // 第二個候選高分
			if mode == "context" {     // 回報收到的前文字數（[BOS] 與 [SEP] 之間）；第二個候選是前文是否為固定的 "1"
				ids := body[32:]
				ctx := 0
				for i := 1; i < L && le.Uint64(ids[8*i:]) != tokenSEP; i++ {
					ctx++
				}
				v = float32(ctx)
				if row%2 == 1 {
					v = 0
					if ctx == 1 && int64(le.Uint64(ids[8:])) == charOffset+12 { // 假字表第 13 項 == "1"
						v = 1
					}
				}
			}
			if mode == "nan" {
				v = float32(math.NaN())
			}
			le.PutUint32(res[4+4*row:], math.Float32bits(v))
		}
		if mode == "split_reply" && seq == 1 {
			binary.Write(out, le, uint32(len(head)+len(res)))
			out.Write(head[:2])
			out.Flush()
			time.Sleep(150 * time.Millisecond)
			out.Write(head[2:])
			out.Write(res)
			out.Flush()
			continue
		}
		frame(head, res)
	}
}
