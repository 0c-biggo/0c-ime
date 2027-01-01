package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/0c-biggo/0c-ime/core/proto"
	"github.com/0c-biggo/0c-ime/internal/enginedir"
	"github.com/0c-biggo/0c-ime/internal/installs"
)

func writeExe(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func writeManifest(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// 0c-update 找字典（以及字典旁的 pairing.lock）的規則要跟外殼啟動引擎的規則（installs.Layout.Server）一致：
// 官網版解除安裝會保留 ~/.local/share/zuin/data，之後改裝系統套件時，引擎用的是 /usr/share/0c/data。以前 0c-update
// 只要家目錄有字典就用它，models 拿舊字典算雜湊、讀不到（或讀錯）pairing.lock，回報 dictionary_mismatch 或反覆重新配對。
func TestActiveDataFollowsEngine(t *testing.T) {
	root := t.TempDir()
	l := installs.Layout{Home: filepath.Join(root, "home"), Libexec: filepath.Join(root, "usr/libexec/0c"),
		Data: filepath.Join(root, "usr/share/0c"), Bin: filepath.Join(root, "usr/bin")}
	base := filepath.Join(l.Home, ".local/share/zuin")
	personal := filepath.Join(base, "data")
	writeManifest(t, personal, `{"dictionary":"old"}`)
	writeManifest(t, l.SystemData(), `{"dictionary":"system"}`)

	check := func(server, data string) {
		t.Helper()
		if exe, dir := offlineEngineIn(l, base); exe != server || dir != data {
			t.Fatalf("離線引擎 %q 與字典 %q，預期 %q 與 %q", exe, dir, server, data)
		}
	}
	check("", personal)
	// 只有系統安裝（官網版已解除安裝，留下字典）：用系統的字典，與引擎相同
	writeExe(t, filepath.Join(l.Libexec, "0c-server"))
	if server, args := l.Server(); server != filepath.Join(l.Libexec, "0c-server") || len(args) != 2 || args[1] != l.SystemData() {
		t.Fatalf("引擎 %s %v", server, args)
	}
	check(filepath.Join(l.Libexec, "0c-server"), l.SystemData())
	// 官網安裝的引擎也在：官網安裝優先，用它的字典；核心更新後是版本目錄裡的配對字典（engine.json）
	writeExe(t, filepath.Join(l.Home, ".local/bin/0c-server"))
	check(filepath.Join(l.Home, ".local/bin/0c-server"), personal)
	version := filepath.Join(base, "versions", "0.2.3-c-abc")
	writeExe(t, filepath.Join(version, "0c-server"))
	writeManifest(t, filepath.Join(version, "data"), `{"dictionary":"core"}`)
	if err := enginedir.Write(base, enginedir.Current{Directory: "versions/0.2.3-c-abc", Version: "0.2.3"}); err != nil {
		t.Fatal(err)
	}
	check(filepath.Join(version, "0c-server"), filepath.Join(version, "data"))
	// 官網版解除安裝（引擎移除、engine.json 與版本目錄留著）：回到系統安裝的字典，不跟著殘留的指標走
	os.Remove(filepath.Join(l.Home, ".local/bin/0c-server"))
	check(filepath.Join(l.Libexec, "0c-server"), l.SystemData())
}

// dataPackDir（models、vocab 共用）照著用：官網版解除安裝後留下字典與 engine.json，引擎是系統安裝的。
func TestDataPackDirAfterPersonalUninstall(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	defer func(l, d, b string) { installs.LibexecDir, installs.DataDir, installs.BinDir = l, d, b }(installs.LibexecDir, installs.DataDir, installs.BinDir)
	installs.LibexecDir, installs.DataDir, installs.BinDir = filepath.Join(root, "usr/libexec/0c"), filepath.Join(root, "usr/share/0c"), filepath.Join(root, "usr/bin")
	base := filepath.Join(home, ".local/share/zuin")
	writeManifest(t, filepath.Join(base, "data"), `{"dictionary":"old"}`)
	version := filepath.Join(base, "versions", "0.2.2-c-abc")
	writeExe(t, filepath.Join(version, "0c-server"))
	writeManifest(t, filepath.Join(version, "data"), `{"dictionary":"core"}`)
	if err := enginedir.Write(base, enginedir.Current{Directory: "versions/0.2.2-c-abc", Version: "0.2.2"}); err != nil {
		t.Fatal(err)
	}
	system := filepath.Join(installs.DataDir, "data")
	writeManifest(t, system, `{"dictionary":"system"}`)
	writeExe(t, filepath.Join(installs.LibexecDir, "0c-server"))
	if got := dataPackDir(base); got != system {
		t.Fatalf("dataPackDir = %s，引擎用的是 %s", got, system)
	}
}

// 子行程可能已完成存檔才中斷。只有取得鎖前的忙碌狀態可以重試。
func TestVocabOfflineDoesNotReplayUncertainWrite(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	exe := filepath.Join(home, ".local/bin", enginedir.Executable())
	writeExe(t, exe)
	for _, end := range []string{"exit 1", "echo '{'", "echo '{\"vocab\":{}}'"} {
		const prefix = "#!/bin/sh\ncat >/dev/null\necho attempt >>\"$HOME/attempts\"\n"
		if err := os.WriteFile(exe, []byte(prefix+end+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		_, err := vocabDo(noEngine, basePath(), proto.VocabRequest{Op: "remove", Texts: []string{"kubectl"}})
		if err == nil {
			t.Fatalf("未回報失敗：%s", end)
		}
		path := filepath.Join(home, "attempts")
		if log, err := os.ReadFile(path); err != nil || string(log) != "attempt\n" {
			t.Fatalf("執行次數不符：%q %v", log, err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}
