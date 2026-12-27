package main

import (
	"errors"
	"io"
	"strings"

	"github.com/0c-biggo/0c-ime/internal/product"
	"github.com/0c-biggo/0c-ime/internal/tables"
)

// 靈犀字根的各種輸入法（#433）：安裝後只登記，不加進使用者的輸入法清單。這裡讓設定程式與命令列查詢、加入、移除。

type inputMethod struct {
	Kind  string `json:"kind"` // 與引擎 open 的 kind 相同（internal/product）
	Name  string `json:"name"`
	Added bool   `json:"added"` // 已在這個帳號的輸入法清單
}

var inputMethodNames = func() []inputMethod {
	var out []inputMethod
	for _, m := range product.InputMethods {
		out = append(out, inputMethod{Kind: m.Kind, Name: m.Name})
	}
	return out
}()

// 各平台在 input_methods_<os>.go 實作：
//   - platformInputMethods 回傳已加入的種類；查不到清單時回傳錯誤（不要猜）。
//   - platformAddInputMethod 加入一種，已加入時不變動、不報錯。note 是使用者還要做的一步（沒有就空字串），
//     例如 macOS 的「請在跳出的詢問按「允許」」。
//   - platformRemoveInputMethod 移除一種，已經不在清單時不變動、不報錯。只移出清單，不取消登記。note 同上，
//     例如 macOS 的「請在系統設定選它，再按「−」」。

// newSince098：0.9.8 的輸入法程式不認得的種類，選了會打成倉頡。更新後它可能還在執行，加入這些種類時要處理。
func newSince098(kind string) bool {
	switch kind {
	case "array", "dayi", "lingmi", "table":
		return true
	}
	return false
}

// 測試替換用。
var (
	listInputMethodsFn  = platformInputMethods
	addInputMethodFn    = platformAddInputMethod
	removeInputMethodFn = platformRemoveInputMethod
)

func listInputMethods() ([]inputMethod, error) {
	added, err := listInputMethodsFn()
	if err != nil {
		return nil, err
	}
	out := append([]inputMethod(nil), inputMethodNames...)
	for i := range out {
		out[i].Added = added[out[i].Kind]
	}
	return out, nil
}

// inputMethodsDoc 是成功時的輸出；失敗同其他契約命令，回 {"ok":false,"error":{…}} 並以非零結束碼離開。
type inputMethodsDoc struct {
	Schema       int           `json:"schema"`
	OK           bool          `json:"ok"`
	InputMethods []inputMethod `json:"input_methods"`
	Note         string        `json:"note"`
}

// inputMethodsCommand 是 0c-update input-methods [add|remove <kind>]，輸出一律是 JSON（docs/settings-contract.md）。
func inputMethodsCommand(args []string, w io.Writer) error {
	var note string
	if len(args) > 0 {
		if len(args) != 2 || (args[0] != "add" && args[0] != "remove") || !knownInputMethod(args[1]) {
			var kinds []string
			for _, m := range inputMethodNames {
				kinds = append(kinds, m.Kind)
			}
			return failJSON(w, usageError("用法："+product.ID+"-update input-methods [add|remove "+strings.Join(kinds, "|")+"]"))
		}
		var err error
		if args[0] == "remove" {
			note, err = removeInputMethodFn(args[1])
		} else if args[1] == "dayi" && dayiDownloadEnabled() && dayiStatus(basePath()).State != tables.StateReady {
			return failJSON(w, errors.New("請先執行 0c-zigen-update tables download dayi 下載並加入大易。"))
		} else {
			note, err = addInputMethodFn(args[1])
		}
		if err != nil {
			return failJSON(w, err)
		}
	}
	list, err := listInputMethods()
	if err != nil {
		return failJSON(w, err)
	}
	return emitJSON(w, inputMethodsDoc{Schema: contractSchema, OK: true, InputMethods: list, Note: note})
}

func knownInputMethod(kind string) bool {
	for _, m := range inputMethodNames {
		if m.Kind == kind {
			return true
		}
	}
	return false
}
