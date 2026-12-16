package main

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0c-biggo/0c-ime/internal/userlock"
)

// personalBase 建一個有學習資料、自訂詞彙與各平台升級前備份的個人資料目錄。
func personalBase(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(base, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("user.json", `{"Format":7,"Uni":{"秘密":3},"Total":3}`)
	write("user.json.tmp", `{"Format":7,"Uni":{"秘密":4}}`)
	write("vocab.json", `{"format":1,"words":[]}`)
	// Linux：install.py 的 0c-install-*、restore-user 另存的 0c-user-*、make upgrade 的 upgrade-*
	write("backups/0c-install-abcd1234/personal/user.json", "learning")
	write("backups/0c-install-abcd1234/personal/vocab.json", "vocab")
	write("backups/0c-install-abcd1234/home/.local/bin/0c-update", "program")
	write("backups/0c-user-efgh5678/personal/user.json", "learning")
	write("backups/upgrade-20261001-000000-x/personal/user.json", "learning")
	// Windows：每次安裝、升級、回復與移除的 backups\windows-*
	write("backups/windows-1234/user.json", "learning")
	write("backups/windows-1234/vocab.json", "vocab")
	write("backups/windows-1234/previous.json", "{}")
	write(".user-restore-999", "learning")
	return base
}

func checkPersonalCleared(t *testing.T, base string) {
	t.Helper()
	for _, rel := range []string{"user.json.tmp", "backups/0c-install-abcd1234/personal/user.json", "backups/0c-user-efgh5678/personal/user.json",
		"backups/upgrade-20261001-000000-x/personal/user.json", "backups/windows-1234/user.json", ".user-restore-999"} {
		if _, err := os.Lstat(filepath.Join(base, filepath.FromSlash(rel))); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s 沒有刪掉：%v", rel, err)
		}
	}
	for rel, want := range map[string]string{"vocab.json": `{"format":1,"words":[]}`, "backups/0c-install-abcd1234/personal/vocab.json": "vocab",
		"backups/windows-1234/vocab.json": "vocab", "backups/windows-1234/previous.json": "{}", "backups/0c-install-abcd1234/home/.local/bin/0c-update": "program"} {
		if b, err := os.ReadFile(filepath.Join(base, filepath.FromSlash(rel))); err != nil || string(b) != want {
			t.Errorf("%s 要保留：%q %v", rel, b, err)
		}
	}
}

func noEngineDial(time.Duration) (net.Conn, error) { return nil, errors.New("沒有引擎") }

// 引擎沒在跑：在寫入者鎖內刪掉 user.json（與中斷留下的 .tmp），升級前的個人詞庫備份一起刪；vocab.json 與其他備份檔保留。
func TestPersonalResetWithoutEngine(t *testing.T) {
	base := personalBase(t)
	res, err := resetPersonal(context.Background(), noEngineDial, base)
	if err != nil || !res.OK || res.Engine != "not_running" || res.BackupsRemoved != 4 || res.Schema != contractSchema {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(base, "user.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("user.json 沒有刪掉：%v", err)
	}
	checkPersonalCleared(t, base)
	// 再按一次也成功（沒有東西可刪）。
	if res, err := resetPersonal(context.Background(), noEngineDial, base); err != nil || res.BackupsRemoved != 0 {
		t.Fatalf("%+v %v", res, err)
	}
	// 從來沒有個人資料目錄。
	if _, err := resetPersonal(context.Background(), noEngineDial, filepath.Join(base, "missing")); err != nil {
		t.Fatal(err)
	}
}

// 有引擎拿著寫入者鎖（正在啟動、還沒開始服務）：不碰檔案，等它開始服務；一直等不到就回 busy，備份也不刪。
func TestPersonalResetWaitsForStartingEngine(t *testing.T) {
	base := personalBase(t)
	lock, err := userlock.TryLock(base)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	defer func(r int, w time.Duration) { personalResetRetry, personalResetWait = r, w }(personalResetRetry, personalResetWait)
	personalResetRetry, personalResetWait = 2, time.Millisecond
	_, err = resetPersonal(context.Background(), noEngineDial, base)
	if !errors.Is(err, errResetBusy) || classify(err).Code != codeBusy {
		t.Fatalf("%v %+v", err, classify(err))
	}
	if b, _ := os.ReadFile(filepath.Join(base, "user.json")); len(b) == 0 {
		t.Fatal("鎖被拿著時不能刪 user.json")
	}
	if _, err := os.Stat(filepath.Join(base, "backups/windows-1234/user.json")); err != nil {
		t.Fatal("學習紀錄沒清掉時不刪備份")
	}
}

// 這裡核對更新程式在 health 之後送出的指令與備份清理時機。
// TestPersonalResetNative 和 TestIPCService 另驗證 C 引擎即時清除、存檔與後續組字。
func TestPersonalResetThroughRunningEngine(t *testing.T) {
	base := personalBase(t)
	e := &fakeEngine{composing: "0", info: map[string]string{"personal_reset": "true"}}
	reset := make(chan struct{}, 1)
	e.reset = func() error {
		if _, err := os.Stat(filepath.Join(base, "backups/windows-1234/user.json")); err != nil {
			return err
		}
		select {
		case reset <- struct{}{}:
		default:
			return errors.New("重複清除")
		}
		return nil
	}
	res, err := resetPersonal(context.Background(), e.dial, base)
	if err != nil || res.Engine != "running" || res.BackupsRemoved != 4 || len(reset) != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	// 模擬服務只記錄指令，更新程式不能直接更動執行中服務的檔案。
	for _, name := range []string{"user.json", "user.json.tmp"} {
		b, err := os.ReadFile(filepath.Join(base, name))
		if err != nil || !bytes.Contains(b, []byte("秘密")) {
			t.Fatalf("%s %s %v", name, b, err)
		}
	}
}

func TestPersonalResetKeepsBackupsOnFailure(t *testing.T) {
	base := personalBase(t)
	e := &fakeEngine{composing: "0", info: map[string]string{"personal_reset": "true"}, reset: func() error { return errors.New("清除失敗") }}
	if _, err := resetPersonal(context.Background(), e.dial, base); err == nil || err.Error() != "清除失敗" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "backups/windows-1234/user.json")); err != nil {
		t.Fatal(err)
	}
}

// 認不得 reset_personal 的舊引擎：先請它交接退出（它會存檔），之後在鎖內刪檔。
func TestPersonalResetStopsOldEngineFirst(t *testing.T) {
	base := personalBase(t)
	e := &fakeEngine{composing: "0"}
	res, err := resetPersonal(context.Background(), e.dial, base)
	if err != nil || res.Engine != "stopped" || res.BackupsRemoved != 4 {
		t.Fatalf("%+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(base, "user.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("user.json 沒有刪掉：%v", err)
	}
	checkPersonalCleared(t, base)
}

func TestPersonalCommandUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"wipe"}, {"reset", "extra"}, {"reset", "-bogus"}} {
		var ue usageError
		if err := personalCommand(args); !errors.As(err, &ue) {
			t.Fatalf("%v：%v", args, err)
		}
	}
	if !packageModeCommands["personal"] {
		t.Fatal("系統套件安裝也要能清除學習紀錄")
	}
	if !featuresOf().PersonalReset {
		t.Fatal("settings -json 要回報 features.personal_reset")
	}
}
