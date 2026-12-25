package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/0c-biggo/0c-ime/internal/installs"
	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/godbus/dbus/v5"
)

// 各種輸入法的 Fcitx5 ID（登記檔名）與 IBus engine 名稱。
var fcitxIDs, ibusEngines = map[string]string{}, map[string]string{}

func init() {
	for _, m := range product.InputMethods {
		fcitxIDs[m.Kind], ibusEngines[m.Kind] = m.Fcitx, m.IBus
	}
}

const (
	noteReloginThenAdd = "剛安裝的輸入法要重新登入才認得，請登出再登入後再加入一次。"
	noteRelogin        = "已加入，登出再登入後就能使用。"
)

var errNoFramework = errors.New("系統沒有 Fcitx5 或 IBus，無法查詢輸入法清單")

func platformInputMethods() (map[string]bool, error) {
	switch inputFramework() {
	case frontendIBus:
		out, err := runIBusShell("sources")
		if err != nil {
			return nil, err
		}
		return kindsIn(ibusEngines, strings.Fields(out)), nil
	case "fcitx":
		names, err := fcitxInputMethods()
		return kindsIn(fcitxIDs, names), err
	}
	return nil, errNoFramework
}

func platformAddInputMethod(kind string) (string, error) {
	switch inputFramework() {
	case frontendIBus:
		return addIBusSource(ibusEngines[kind])
	case "fcitx":
		id := fcitxIDs[kind]
		if !fcitxRunning() {
			return "", addProfileItem(id, func(name string) bool { return name == id })
		}
		return addFcitxLive(id)
	}
	return "", errNoFramework
}

func kindsIn(ids map[string]string, names []string) map[string]bool {
	added := map[string]bool{}
	for kind, id := range ids {
		added[kind] = slices.Contains(names, id)
	}
	return added
}

// fcitxInputMethods 是 Fcitx5 目前群組的輸入法 ID：執行中問 Fcitx5，沒在執行時讀 profile（還沒有 profile 就是空的）。
func fcitxInputMethods() ([]string, error) {
	if !fcitxRunning() {
		b, err := os.ReadFile(fcitxProfilePath())
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		_, _, names := profileGroup(string(b))
		return names, nil
	}
	var names []string
	err := withFcitx(func(ctx context.Context, conn *dbus.Conn) error {
		_, _, items, err := currentGroup(ctx, conn)
		for _, item := range items {
			names = append(names, item.Name)
		}
		return err
	})
	return names, err
}

func withFcitx(do func(context.Context, *dbus.Conn) error) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("連不上 Fcitx5：%w", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = do(ctx, conn); err != nil {
		return fmt.Errorf("Fcitx5：%w", err)
	}
	return nil
}

// addFcitxLive 把輸入法加進執行中 Fcitx5 目前的群組（Fcitx5 自己存回 profile）。Fcitx5 會丟掉不認得的輸入法，
// 所以先確認它認得；剛更新、Fcitx5 還沒重新啟動時請它重讀一次，仍不認得或外殼還是舊的就請使用者重新登入。
func addFcitxLive(id string) (note string, err error) {
	err = withFcitx(func(ctx context.Context, conn *dbus.Conn) error {
		group, layout, items, err := currentGroup(ctx, conn)
		if err != nil {
			return err
		}
		has := func(item groupItem) bool { return item.Name == id }
		if slices.ContainsFunc(items, has) {
			return nil
		}
		known, err := fcitxKnows(ctx, conn, id)
		if err == nil && !known {
			if err = controller(ctx, conn, "Refresh").Err; err == nil {
				known, err = fcitxKnows(ctx, conn, id)
			}
		}
		if err != nil {
			return err
		}
		if !known || !currentShellLoaded() {
			note = noteReloginThenAdd
			return nil
		}
		if err = controller(ctx, conn, "SetInputMethodGroupInfo", group, layout, append(items, groupItem{Name: id})).Err; err != nil {
			return err
		}
		if _, _, items, err = currentGroup(ctx, conn); err == nil && !slices.ContainsFunc(items, has) {
			err = errors.New("沒有保留剛加入的輸入法")
		}
		return err
	})
	return note, err
}

// currentShellLoaded：執行中的 Fcitx5 載入的是目前安裝的外殼。舊外殼沒有倉頡與速成，加了只會打出注音。
// 系統安裝的外殼位置由發行版決定，看載入的那一份有沒有被套件管理員換掉。
func currentShellLoaded() bool {
	if !packageManaged() {
		return shellLoaded(fcitxShellLib)
	}
	pids, err := fcitxProcesses()
	if err != nil || len(pids) != 1 {
		return false
	}
	maps, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pids[0]), "maps"))
	return err == nil && regexp.MustCompile(`(?m)/lib`+product.ID+`\.so$`).Match(maps)
}

// fcitxKnows：執行中的 Fcitx5 認得這個輸入法。
func fcitxKnows(ctx context.Context, conn *dbus.Conn, id string) (bool, error) {
	var all []struct {
		ID, Name, Native, Icon, Label, Language string
		Configurable                            bool
	}
	err := controller(ctx, conn, "AvailableInputMethods").Store(&all)
	for _, im := range all {
		if im.ID == id {
			return true, nil
		}
	}
	return false, err
}

// addIBusSource 請 0c-ibus 加進目前桌面的輸入來源清單。桌面會略過執行中的 ibus-daemon 不認得的 engine
// （更新只換元件檔，不重新啟動 IBus），這時清單已經加好，重新登入後才出現。
func addIBusSource(engine string) (string, error) {
	if !packageManaged() && !ibusRegistered() {
		return "", errors.New(product.Name + "還沒有登錄到 IBus，請先執行 ~/.local/bin/" + product.ID + "-ibus register")
	}
	refreshIBusComponent() // 元件檔還沒跟上時，重新登入也不會出現
	out, err := runIBusShell("add-source", engine)
	if err != nil {
		return "", err
	}
	note := strings.TrimSpace(out)
	if !ibusKnows(engine) {
		if note == "" {
			return noteRelogin, nil
		}
		return "請先登出再登入，然後" + strings.TrimPrefix(note, "請"), nil
	}
	return note, nil
}

// ibusKnows：執行中的 ibus-daemon 認得這個 engine；連不上時當成不認得。
func ibusKnows(engine string) bool {
	for _, address := range ibusAddresses(os.Getenv("IBUS_ADDRESS")) {
		conn, err := dbus.Connect(address)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		var found []dbus.Variant
		err = conn.Object("org.freedesktop.IBus", "/org/freedesktop/IBus").CallWithContext(ctx, "org.freedesktop.IBus.GetEnginesByNames", 0, []string{engine}).Store(&found)
		cancel()
		conn.Close()
		if err == nil {
			return slices.ContainsFunc(found, func(v dbus.Variant) bool { return engineName(v) == engine })
		}
	}
	return false
}

// ibusShellProgram 是這份安裝的 0c-ibus：官網安裝在家目錄，系統安裝在 libexec。
func ibusShellProgram() string {
	if packageManaged() {
		return filepath.Join(installs.Default().Libexec, product.ID+"-ibus")
	}
	return homePath(ibusShellPath)
}

func runIBusShell(args ...string) (string, error) {
	out, err := exec.Command(ibusShellProgram(), args...).Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = errors.New(strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return "", fmt.Errorf("IBus：%w", err)
	}
	return string(out), nil
}
