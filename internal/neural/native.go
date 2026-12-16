package neural

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"time"

	"github.com/0c-biggo/0c-ime/internal/neural/bundle"
	"github.com/0c-biggo/0c-ime/internal/neural/qsel"
)

// 原生 worker（platforms/neural/qsel 的 0c-neural）：一個行程跑一個 model.qsel，stdin／stdout 二進位框架，
// 協定見 worker.c。宿主負責把請求變成模型輸入（prepare.go、punct_text.go）與解讀輸出；worker 只做推論，
// 不讀使用者文字以外的任何東西、不寫檔、不連網。

// ModelFile 是套件裡給原生 worker 的權重（由 model.onnx 轉出，見 internal/neural/qsel）。
const ModelFile = bundle.ModelFile

// 模型種類（qsel.h）
const (
	kindSelect = 0
	kindPunct  = 1
)

const (
	nativeProtocol = 1
	opScore        = 1
	opPunct        = 2
	replyLimit     = 4 << 20  // 補標點 1024 列 × 64 類 × 4 bytes 再多一點
	requestLimit   = 16 << 20 // 選字的遮罩是 L×L bytes
	statusInput    = 3        // QSEL_EINPUT：輸入不合法，worker 繼續服務
	// selectPrefixRows 是選字 worker 的前綴快取列數（qsel_set_prefix_cache）：連續按鍵的前文與讀音開頭相同，
	// 沿用上一次的 K／V。實測真實請求 160 列沿用 67% 的列、多佔約 5 MB。
	selectPrefixRows = 160
	startupTimeout   = 10 * time.Second
)

// qselHeader 是核對過的 model.qsel 檔頭。
type qselHeader struct {
	kind            uint32
	dataSHA, srcSHA string // 資料段、轉檔來源 model.onnx 的 SHA-256
}

// checkQsel 核對 model.qsel 是從 manifest 記的 model.onnx 轉出、資料段沒有損毀（整段算 SHA-256，跟以前
// 每次載入都算 model.onnx 的雜湊一樣）。檔頭本身的 CRC 與張量表由 worker 的 qsel_open 核對。
func checkQsel(path string, kind uint32, modelSHA string) (qselHeader, error) {
	h, err := qsel.Check(path, int(kind), modelSHA, true)
	if err != nil {
		return qselHeader{}, err
	}
	return qselHeader{kind: kind, dataSHA: h.DataSHA256, srcSHA: h.SourceSHA256}, nil
}

// nativeProc 是一個執行中的 0c-neural。
//
// 逾時只放棄這一次呼叫，不殺 worker：CPU 一時被別的程式占滿時，晚一點算完的回覆照序號丟掉，下一次呼叫照常
// 服務，不必等冷卻與重新啟動。worker 依序一次算一個請求：前面有一個放棄的還沒回時照送（多半快算完了），
// 已經有 maxLate 個沒回就不送、直接當逾時。放棄的請求超過 hungAfter 還沒回，就當成卡住，殺掉重啟。
// 連續 slowAfter 次逾時、中間沒有一次來得及，表示這台電腦跑不動，也停掉：不讓 worker 一直算注定丟掉的請求，
// 交給監督器的冷卻與每小時重啟上限。
type nativeProc struct {
	cmd     *exec.Cmd
	input   io.WriteCloser
	frames  chan []byte // 寫入 goroutine 依序寫到 stdin：放棄的請求可能還沒寫完，下一個框架不能交錯
	replies chan []byte // 讀取 goroutine 讀到的回覆框架；stdout 結束或框架不合法時關閉
	done    chan struct{}
	classes int
	avx2    bool
	seq     uint32
	late    []time.Time // 已放棄、回覆還沒讀到的請求各自送出的時間（依序）
	missed  int         // 連續逾時的次數
	dead    bool
}

const (
	maxLate   = 2 // 放棄、還沒回的請求最多幾個
	slowAfter = 8 // 連續逾時這麼多次就停掉 worker
)

var hungAfter = 2 * time.Second // 放棄的請求這麼久還沒回，就殺掉 worker（測試會縮短）

// nativeCommand 啟動 worker；Windows 不開主控台視窗。
func nativeCommand(exe, model string, threads, prefixRows int) *exec.Cmd {
	cmd := exec.Command(exe, "--model", model, "--threads", strconv.Itoa(threads), "--prefix-rows", strconv.Itoa(prefixRows))
	hideWindow(cmd)
	return cmd
}

// launchNative 啟動 worker 並等它回報就緒：種類與檔頭雜湊要跟宿主核對過的 model.qsel 相同。
func launchNative(cmd *exec.Cmd, what string, h qselHeader) (*nativeProc, error) {
	input, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	// stdout 是協定；stderr 只在啟動失敗時有一行原因（不含使用者文字），就緒後丟棄。
	stderr := &startupStderr{}
	cmd.Stderr = stderr
	if err = cmd.Start(); err != nil {
		input.Close()
		output.Close()
		return nil, launchError(what, err)
	}
	p := &nativeProc{cmd: cmd, input: input, frames: make(chan []byte, maxLate), replies: make(chan []byte, maxLate),
		done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()
	go p.readReplies(bufio.NewReaderSize(output, 64<<10))
	go p.writeFrames()
	b, err := p.receive(time.NewTimer(startupTimeout))
	le := binary.LittleEndian
	if err == nil && (len(b) != 88 || string(b[:8]) != "0CNEURAL" || le.Uint32(b[8:]) != nativeProtocol || le.Uint32(b[12:]) != h.kind ||
		hex.EncodeToString(b[24:56]) != h.dataSHA || hex.EncodeToString(b[56:88]) != h.srcSHA) {
		err = errors.New("ready message does not match the model")
	}
	if err != nil {
		p.kill()
		awaitExit(p.done)
		return nil, startupError(what, err, stderr.finish())
	}
	stderr.finish()
	p.classes, p.avx2 = int(le.Uint32(b[16:])), le.Uint32(b[20:]) == 1
	return p, nil
}

func (p *nativeProc) readReplies(output *bufio.Reader) {
	defer close(p.replies)
	for {
		var n [4]byte
		if _, err := io.ReadFull(output, n[:]); err != nil {
			return
		}
		size := binary.LittleEndian.Uint32(n[:])
		if size > replyLimit {
			return
		}
		b := make([]byte, size)
		if _, err := io.ReadFull(output, b); err != nil {
			return
		}
		p.replies <- b
	}
}

func (p *nativeProc) writeFrames() {
	for f := range p.frames {
		if _, err := p.input.Write(f); err != nil {
			for range p.frames { // worker 已經不讀了；等 kill 關掉 channel
			}
			return
		}
	}
}

func (p *nativeProc) kill() {
	if !p.dead {
		p.dead = true
		close(p.frames)
		_ = p.input.Close()
		_ = p.cmd.Process.Kill()
	}
}

func (p *nativeProc) exited() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

var errNativeExited = errors.New("neural worker exited")

// receive 等下一個回覆框架，或計時器到期（ErrTimeout）。
func (p *nativeProc) receive(timer *time.Timer) ([]byte, error) {
	defer timer.Stop()
	select {
	case b, ok := <-p.replies:
		if !ok {
			return nil, errNativeExited
		}
		return b, nil
	case <-timer.C:
		return nil, ErrTimeout
	}
}

// lateReply 核對一個放棄的請求的回覆：回覆依序到，所以一定是最早放棄的那個（序號 next 減 len(late)），而且成功
// 或只是輸入不合法（其他狀態 worker 會結束）。不符時殺掉 worker。
func (p *nativeProc) lateReply(b []byte, next uint32) error {
	if len(p.late) == 0 || len(b) < 5 || binary.LittleEndian.Uint32(b) != next-uint32(len(p.late)) || b[4] != 0 && b[4] != statusInput {
		p.kill()
		return errors.New("neural reply identity mismatch")
	}
	p.late = p.late[1:]
	return nil
}

// dropLate 丟掉已經到的、放棄的請求的回覆。放棄的請求太久沒回時殺掉 worker 並回報逾時。
func (p *nativeProc) dropLate() error {
	for len(p.late) > 0 {
		select {
		case b, ok := <-p.replies:
			if !ok {
				p.kill()
				return errNativeExited
			}
			if err := p.lateReply(b, p.seq+1); err != nil {
				return err
			}
		default:
			if time.Since(p.late[0]) > hungAfter { // 最早放棄、還沒回的那個
				p.kill()
				return ErrTimeout
			}
			return nil
		}
	}
	return nil
}

// errNativeInput 是 worker 判定輸入不合法（QSEL_EINPUT）：照統計結果，worker 繼續服務。
var errNativeInput = errors.New("neural unsupported input")

// call 送一個請求並回傳成功時的內容（狀態之後的位元組）。逾時回 ErrTimeout，worker 繼續服務（見 nativeProc）；
// 協定錯誤、worker 結束或回報其他錯誤時殺掉 worker。
func (p *nativeProc) call(op byte, body []byte, timeout time.Duration) ([]byte, error) {
	if len(body)+5 > requestLimit {
		return nil, errNativeInput
	}
	if p.dead {
		return nil, ErrUnavailable
	}
	timer := time.NewTimer(timeout)
	if err := p.dropLate(); err != nil {
		timer.Stop()
		return nil, err
	}
	if len(p.late) >= maxLate {
		timer.Stop()
		return nil, p.timedOut()
	}
	p.seq++
	frame := make([]byte, 9+len(body))
	binary.LittleEndian.PutUint32(frame, uint32(5+len(body)))
	binary.LittleEndian.PutUint32(frame[4:], p.seq)
	frame[8] = op
	copy(frame[9:], body)
	sent := time.Now()
	p.frames <- frame // 送出時 late < maxLate，未寫完的框架不超過 maxLate 個，不會擋住
	for {
		b, err := p.receive(timer)
		if errors.Is(err, ErrTimeout) {
			p.late = append(p.late, sent)
			return nil, p.timedOut()
		}
		if err != nil {
			p.kill()
			return nil, err
		}
		if len(b) < 5 {
			p.kill()
			return nil, errors.New("neural reply identity mismatch")
		}
		if binary.LittleEndian.Uint32(b) != p.seq {
			if err := p.lateReply(b, p.seq); err != nil {
				return nil, err
			}
			timer = resetTimer(sent, timeout)
			continue
		}
		p.missed = 0
		switch b[4] {
		case 0:
			return b[5:], nil
		case statusInput:
			return nil, errNativeInput
		}
		p.kill()
		return nil, fmt.Errorf("neural worker failed (status %d)", b[4])
	}
}

// timedOut 記一次逾時；連續 slowAfter 次就停掉 worker。
func (p *nativeProc) timedOut() error {
	if p.missed++; p.missed >= slowAfter {
		p.kill()
	}
	return ErrTimeout
}

// resetTimer 給下一次 receive 一個倒數到 sent+timeout 的計時器（receive 會停掉用過的）。
func resetTimer(sent time.Time, timeout time.Duration) *time.Timer {
	return time.NewTimer(max(0, time.Until(sent.Add(timeout))))
}
