package main

import (
	"bytes"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/settings"
	"github.com/0c-biggo/0c-ime/internal/userlock"
)

// #378：引擎正在啟動（已經讀過設定檔、還沒開始監聽）時 set … -apply。連不上不等於沒有引擎：
// 引擎握著個人資料鎖，0c-update 要等它開始服務再請它交接，不能回 engine_not_running。

// startingEngine 模擬啟動中的引擎：握著個人資料鎖，第一次被連（失敗）之後才開始服務。
type startingEngine struct {
	fakeEngine
	once   sync.Once
	missed chan struct{}
}

func newStartingEngine() *startingEngine {
	e := &startingEngine{missed: make(chan struct{})}
	e.composing, e.gone = "0", true
	return e
}

func (e *startingEngine) dial(d time.Duration) (net.Conn, error) {
	c, err := e.fakeEngine.dial(d)
	if err != nil {
		e.once.Do(func() { close(e.missed) })
	}
	return c, err
}

func (e *startingEngine) serve() {
	e.mu.Lock()
	e.gone = false
	e.mu.Unlock()
}

func (e *startingEngine) stopped() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.gone
}

func shortStartWait(t *testing.T, wait time.Duration) {
	t.Helper()
	oldWait, oldPoll, oldDrain := applyStartWait, applyStartPoll, drainWait
	applyStartWait, applyStartPoll, drainWait = wait, 5*time.Millisecond, 300*time.Millisecond
	t.Cleanup(func() { applyStartWait, applyStartPoll, drainWait = oldWait, oldPoll, oldDrain })
}

func TestApplyWaitsForAnEngineThatIsStillStarting(t *testing.T) {
	shortStartWait(t, 5*time.Second)
	base := t.TempDir()
	lock, err := userlock.TryLock(base) // 引擎在載入資料包之前就取得
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	engine := newStartingEngine()
	go func() {
		<-engine.missed // 0c-update 已經寫好設定、連過一次連不上
		engine.serve()
	}()
	res, err := runSet(base, engine.dial, setOptions{pairs: [][2]string{{"punctuation", "on"}}, apply: true}, nop)
	if err != nil {
		t.Fatal(err)
	}
	if res.Apply.State != applyApplied {
		t.Fatalf("引擎啟動中：要等它開始服務再交接，回報 %+v", res.Apply)
	}
	if !engine.stopped() {
		t.Fatal("讀到舊設定的引擎沒有被請去交接，會一直用舊值")
	}
	if s, _ := settings.Load(filepath.Join(base, settings.FileName)); !s.Punctuation {
		t.Fatal("設定沒有儲存")
	}
}

// 啟動中的引擎一直沒有開始服務：照實回報尚未套用，文字不能說「下一個按鍵起生效」。
func TestApplyDoesNotClaimSuccessWhenTheStartingEngineNeverServes(t *testing.T) {
	shortStartWait(t, 150*time.Millisecond)
	base := t.TempDir()
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	start := time.Now()
	res, err := runSet(base, noEngine, setOptions{pairs: [][2]string{{"punctuation", "on"}}, apply: true}, nop)
	if err != nil || !res.OK {
		t.Fatalf("設定已儲存，套用結果另外回報：%+v %v", res, err)
	}
	if res.Apply.State != applyTimeout || res.Apply.Detail == "" {
		t.Fatalf("%+v", res.Apply)
	}
	if took := time.Since(start); took < applyStartWait || took > 5*time.Second {
		t.Fatalf("等了 %v", took)
	}
	var out bytes.Buffer
	var notices []string
	printSetText(&out, res, func(s string) { notices = append(notices, s) })
	if strings.Contains(out.String(), "下一個按鍵起生效") || strings.Contains(strings.Join(notices, ""), "下一個按鍵起生效") {
		t.Fatalf("沒確認套用卻說生效：%q %q", out.String(), notices)
	}
}

// 握著鎖的是正在收尾的前一個引擎（端點已關、還在存檔）或啟動失敗的引擎：它放開鎖之後就是真的沒有引擎，
// 之後啟動的引擎讀到的是新設定。
func TestApplyReportsNotRunningOnceTheLockHolderIsGone(t *testing.T) {
	shortStartWait(t, 5*time.Second)
	base := t.TempDir()
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	engine := newStartingEngine()
	go func() {
		<-engine.missed
		lock.Release()
	}()
	res, err := runSet(base, engine.dial, setOptions{pairs: [][2]string{{"punctuation", "on"}}, apply: true}, nop)
	if err != nil || res.Apply != (applyView{Requested: true, State: applyEngineStopped}) {
		t.Fatalf("%+v %v", res.Apply, err)
	}
}

// 沒有引擎（沒有人握著鎖）時照舊立刻回報，不等。
func TestApplyDoesNotWaitWhenNoEngineHoldsTheLock(t *testing.T) {
	shortStartWait(t, 5*time.Second)
	base := t.TempDir()
	stale, err := userlock.TryLock(base) // 引擎結束後鎖檔留著（Release 不刪檔）
	if err != nil {
		t.Fatal(err)
	}
	stale.Release()
	start := time.Now()
	res, err := runSet(base, noEngine, setOptions{pairs: [][2]string{{"punctuation", "on"}}, apply: true}, nop)
	if err != nil || res.Apply.State != applyEngineStopped {
		t.Fatalf("%+v %v", res.Apply, err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("沒有引擎時不該等：%v", took)
	}
}

// 切換輸入習慣、本機 API 開關與模型下載後的重新載入走同一個 applySettings。
func TestProfileApplyAlsoWaitsForAStartingEngine(t *testing.T) {
	shortStartWait(t, 5*time.Second)
	base := t.TempDir()
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	engine := newStartingEngine()
	go func() {
		<-engine.missed
		engine.serve()
	}()
	res, err := runProfile(base, engine.dial, profileOptions{action: "copy", id: "0c", name: "x", apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Apply.State != applyApplied || !engine.stopped() {
		t.Fatalf("%+v stopped=%v", res.Apply, engine.stopped())
	}
}
