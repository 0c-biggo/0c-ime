//go:build !windows

package main

import (
	"errors"
	"testing"
	"time"
)

func TestParseShellProbe(t *testing.T) {
	for out, want := range map[string]shellProbe{
		"responsive\n":           probeResponsive,
		"unresponsive\n":         probeUnresponsive,
		"none\n":                 probeNone,
		"":                       probeUnknown,
		"responsive-ish\n":       probeUnknown,
		"  unresponsive  \nxx\n": probeUnresponsive,
	} {
		if got := parseShellProbe(out); got != want {
			t.Fatalf("%q: got %v want %v", out, got, want)
		}
	}
}

func TestHelperProbesOnlyWhenBinaryKnowsTheFlag(t *testing.T) {
	// 更早的 0c 不認得的參數會當成輸入法程式啟動：執行檔裡沒有這個參數字串就不能拿來問。
	if helperProbes([]byte("\x00--update-agent\x00--update-notice\x00")) {
		t.Fatal("0.2.16 helper has no probe flag")
	}
	if !helperProbes([]byte("\x00--update-notice\x00--probe-input-method\x00")) {
		t.Fatal("new helper carries the flag")
	}
}

// fakeStuck 記錄卡住處理的每一步。
type fakeStuck struct {
	probes          []shellProbe // 依序回傳；用完後回最後一個
	asked           int
	slept           []time.Duration
	terms, kills    int
	exitOnTerm      bool
	exitOnKill      bool
	killErr         error
	alive           bool
	exitedWaits     []time.Duration
	terminatedFirst bool
}

func (f *fakeStuck) control() stuckControl {
	f.alive = true
	return stuckControl{
		probe: func() shellProbe {
			p := f.probes[min(f.asked, len(f.probes)-1)]
			f.asked++
			return p
		},
		term: func(uiProcess) error {
			f.terms++
			if f.kills == 0 {
				f.terminatedFirst = true
			}
			if f.exitOnTerm {
				f.alive = false
			}
			return nil
		},
		kill: func(uiProcess) error {
			f.kills++
			if f.killErr != nil {
				return f.killErr
			}
			if f.exitOnKill {
				f.alive = false
			}
			return nil
		},
		exited: func(_ uiProcess, wait time.Duration) bool {
			f.exitedWaits = append(f.exitedWaits, wait)
			return !f.alive
		},
		sleep: func(d time.Duration) { f.slept = append(f.slept, d) },
	}
}

var oneShell = []uiProcess{{PID: 42, Path: "/Users/u/Library/Input Methods/0c.app/Contents/MacOS/0c"}}

func TestRetireStuckShellNeedsEveryProbeUnresponsive(t *testing.T) {
	for name, probes := range map[string][]shellProbe{
		"responsive at once":           {probeResponsive},
		"one slow answer then fine":    {probeUnresponsive, probeResponsive},
		"answered on the last attempt": {probeUnresponsive, probeUnresponsive, probeResponsive},
		"not in the GUI session":       {probeNone},
		"helper failed":                {probeUnknown},
		"vanished while probing":       {probeUnresponsive, probeNone},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeStuck{probes: probes, exitOnTerm: true, exitOnKill: true}
			if _, ok := retireStuckShell(f.control(), oneShell); ok || f.terms != 0 || f.kills != 0 {
				t.Fatalf("a shell that answered (or could not be asked) must be left alone: ok=%v terms=%d kills=%d", ok, f.terms, f.kills)
			}
			if f.asked > probeAttempts {
				t.Fatalf("asked %d times", f.asked)
			}
		})
	}
}

func TestRetireStuckShellSpreadsProbesOverTime(t *testing.T) {
	f := &fakeStuck{probes: []shellProbe{probeUnresponsive}, exitOnTerm: true}
	if _, ok := retireStuckShell(f.control(), oneShell); !ok {
		t.Fatal("stuck shell must be retired")
	}
	if f.asked != probeAttempts || len(f.slept) != probeAttempts-1 {
		t.Fatalf("asked=%d slept=%v", f.asked, f.slept)
	}
	for _, d := range f.slept {
		if d != probeGap {
			t.Fatalf("probes must be spaced by %v: %v", probeGap, f.slept)
		}
	}
}

func TestRetireStuckShellTerminatesThenKills(t *testing.T) {
	t.Run("old shell exits on SIGTERM", func(t *testing.T) {
		f := &fakeStuck{probes: []shellProbe{probeUnresponsive}, exitOnTerm: true}
		p, ok := retireStuckShell(f.control(), oneShell)
		if !ok || p.PID != 42 || f.terms != 1 || f.kills != 0 {
			t.Fatalf("ok=%v p=%+v terms=%d kills=%d", ok, p, f.terms, f.kills)
		}
	})
	t.Run("main thread stuck ignores SIGTERM", func(t *testing.T) {
		f := &fakeStuck{probes: []shellProbe{probeUnresponsive}, exitOnKill: true}
		_, ok := retireStuckShell(f.control(), oneShell)
		if !ok || !f.terminatedFirst || f.kills != 1 {
			t.Fatalf("must escalate to SIGKILL after SIGTERM: ok=%v terms=%d kills=%d", ok, f.terms, f.kills)
		}
		if len(f.exitedWaits) != 2 || f.exitedWaits[0] != stuckTermWait || f.exitedWaits[1] != stuckKillWait {
			t.Fatalf("waits=%v", f.exitedWaits)
		}
	})
	t.Run("cannot kill", func(t *testing.T) {
		f := &fakeStuck{probes: []shellProbe{probeUnresponsive}, killErr: errors.New("EPERM")}
		if _, ok := retireStuckShell(f.control(), oneShell); ok {
			t.Fatal("a shell still running is not retired")
		}
	})
}

func TestRetireStuckShellOnlyWithASingleShell(t *testing.T) {
	// 兩份輸入法程式同時在跑時，問到的連線不一定是哪一份的：不猜，照舊等。
	two := append(append([]uiProcess{}, oneShell...), uiProcess{PID: 43, Path: oneShell[0].Path})
	for _, shells := range [][]uiProcess{nil, two} {
		f := &fakeStuck{probes: []shellProbe{probeUnresponsive}, exitOnTerm: true}
		if _, ok := retireStuckShell(f.control(), shells); ok || f.asked != 0 || f.terms != 0 {
			t.Fatalf("%d shells: ok=%v asked=%d terms=%d", len(shells), ok, f.asked, f.terms)
		}
	}
}

func TestCompositionStranded(t *testing.T) {
	for _, tc := range []struct {
		composing int
		idle      time.Duration
		known     bool
		want      bool
	}{
		{0, time.Hour, true, false},   // 沒有組字：本來就能安裝
		{1, time.Second, true, false}, // 剛按過鍵：使用者正在打字
		{1, strandedIdle - time.Second, true, false},
		{1, strandedIdle, true, true}, // 很久沒有按鍵進來：值得問輸入法程式一次
		{2, time.Hour, true, true},
		{1, time.Hour, false, false}, // 太舊的引擎不報閒置：不猜
	} {
		if got := compositionStranded(tc.composing, tc.idle, tc.known); got != tc.want {
			t.Fatalf("%+v: got %v", tc, got)
		}
	}
}
