//go:build darwin

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"syscall"
	"time"

	"github.com/0c-biggo/0c-ime/bridge/ipc"
	"github.com/0c-biggo/0c-ime/internal/autoupdate"
)

// prepareMacInstall checks every supported endpoint before draining any engine.
// A disconnected/stale socket is harmless; an inaccessible or unresponsive
// engine is unknown, and must not be mistaken for an idle engine.
//
// stranded（可為 nil）在引擎回報有組字時呼叫一次：組字是卡住、已經沒有回應的輸入法程式留下的（#393），它結束了那個
// 輸入法程式、引擎收掉組字時回 true，這裡再確認一次；否則照舊回報要先完成組字。
func prepareMacInstall(ctx context.Context, dialers []autoupdate.Dialer, stranded func(autoupdate.Dialer) bool) error {
	var writers []int
	for _, dial := range dialers {
		pid, err := macEngineIdle(dial)
		if errors.Is(err, errComposing) && stranded != nil && stranded(dial) {
			pid, err = macEngineIdle(dial)
		}
		if err != nil {
			return fmt.Errorf("%w：%v", autoupdate.ErrShellBusy, err)
		}
		if pid != 0 {
			writers = append(writers, pid)
		}
	}
	for _, dial := range dialers {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("%w：%v", autoupdate.ErrShellBusy, err)
		}
		if err := drainMacEngine(ctx, dial); err != nil {
			return fmt.Errorf("%w：%v", autoupdate.ErrShellBusy, err)
		}
	}
	// Older engines release the socket before their final save. Keep supporting
	// those installations by waiting for the observed writer to actually exit.
	for _, pid := range writers {
		if err := waitMacWriter(ctx, pid); err != nil {
			return fmt.Errorf("%w：%v", autoupdate.ErrShellBusy, err)
		}
	}
	return nil
}

func waitMacWriter(ctx context.Context, pid int) error {
	deadline := time.Now().Add(15 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		if err != nil && !errors.Is(err, syscall.EPERM) {
			return err
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("原引擎尚未完成存檔退出")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func drainMacEngine(ctx context.Context, dial autoupdate.Dialer) error {
	conn, err := dial(2 * time.Second)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil
		}
		return err
	}
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	err = ipc.WriteFrame(conn, ipc.Envelope{Op: ipc.OpDrain})
	var reply ipc.Reply
	if err == nil {
		err = ipc.ReadFrame(conn, &reply)
		if err == nil && !reply.OK {
			err = fmt.Errorf("交接未完成：%s", reply.Error)
		}
	}
	conn.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	// The engine keeps the endpoint until learning has been saved. A lost reply
	// alone is not proof of handoff; wait for release, with a bounded deadline.
	deadline := time.Now().Add(15 * time.Second)
	for {
		conn, err := dial(time.Second)
		if err != nil {
			if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
				return nil
			}
			return err
		}
		conn.Close()
		if time.Now().After(deadline) {
			return fmt.Errorf("引擎尚未完成存檔交接")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// errComposing：引擎回報有組字。
var errComposing = errors.New("請先完成組字，再完成更新")

// macEngine 是引擎 health 回報裡安裝前要看的部分。
type macEngine struct {
	PID       int
	Composing int
	Idle      time.Duration // 多久沒有收到按鍵
	IdleKnown bool
}

// macEngineStatus 問引擎一次 health；端點不存在或拒絕連線（沒有引擎）時 running 為 false。
func macEngineStatus(dial autoupdate.Dialer) (e macEngine, running bool, err error) {
	conn, err := dial(2 * time.Second)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return e, false, nil
		}
		return e, false, fmt.Errorf("無法確認引擎狀態：%w", err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return e, true, err
	}
	if err := ipc.WriteFrame(conn, ipc.Envelope{Op: ipc.OpHealth}); err != nil {
		return e, true, err
	}
	var reply ipc.Reply
	if err := ipc.ReadFrame(conn, &reply); err != nil {
		return e, true, err
	}
	if !reply.OK {
		return e, true, fmt.Errorf("無法確認引擎狀態：%s", reply.Error)
	}
	count, err := strconv.Atoi(reply.Info["composing"])
	if err != nil || count < 0 {
		return e, true, fmt.Errorf("引擎未回報有效組字狀態")
	}
	e.Composing = count
	if sec, err := strconv.Atoi(reply.Info["idle_seconds"]); err == nil && sec >= 0 {
		e.Idle, e.IdleKnown = time.Duration(sec)*time.Second, true
	}
	if pid, err := strconv.Atoi(reply.Info["pid"]); err == nil && pid > 0 && pid <= 2147483647 {
		e.PID = pid
	}
	return e, true, nil
}

// macEngineIdle 回傳沒有組字的引擎的寫入者 PID（沒有引擎時為 0）；有組字時回 errComposing。
func macEngineIdle(dial autoupdate.Dialer) (int, error) {
	e, running, err := macEngineStatus(dial)
	if err != nil || !running {
		return 0, err
	}
	if e.Composing != 0 {
		return 0, errComposing
	}
	if e.PID == 0 {
		return 0, fmt.Errorf("引擎未回報有效寫入者狀態")
	}
	return e.PID, nil
}
