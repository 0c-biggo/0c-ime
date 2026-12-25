package main

import (
	"fmt"
	"io"

	"github.com/0c-biggo/0c-ime/internal/autoupdate"
	"github.com/0c-biggo/0c-ime/internal/product"
)

// modelStatus 只查詢已執行的引擎，不為了查看狀態啟動引擎或模型。
func modelStatus(dial autoupdate.Dialer) map[string]any {
	info, running, err := autoupdate.Health(dial)
	if err != nil {
		return map[string]any{"state": "unavailable"}
	}
	if !running {
		return map[string]any{"state": "not_running"}
	}
	state := map[string]any{"state": "running", "version": info["version"]}
	if product.Zigen {
		return withSimplified(state, info) // 沒有模型
	}
	for _, key := range []string{"selection_state", "punctuation_state"} {
		value := info[key]
		if value == "" {
			value = "unknown" // 舊引擎只有啟動配置，不能據此推論模型仍可用。
		}
		state[key] = value
	}
	for _, key := range []string{"selection_reason", "punctuation_reason", "selection_source", "punctuation_source"} {
		if info[key] != "" {
			state[key] = info[key]
		}
	}
	return withSimplified(state, info)
}

func withSimplified(state map[string]any, info map[string]string) map[string]any {
	// #169：引擎可以即時切換「輸出簡體字」時附上它目前的值；外殼的選單據此打勾（比設定檔新：剛從別處切換過）。
	// 舊引擎沒有這兩項，外殼看 settings.output_simplified。
	if info["output_simplified_live"] == "true" {
		state["output_simplified_live"] = true
		state["output_simplified"] = info["output_simplified"] == "true"
	}
	return state
}

func printModelStatus(w io.Writer, state map[string]any) {
	switch state["state"] {
	case "not_running":
		if product.Zigen {
			fmt.Fprintln(w, "引擎目前未執行。")
			return
		}
		fmt.Fprintln(w, "引擎目前未執行；模型運作狀態尚無法確認。")
	case "unavailable":
		if product.Zigen {
			fmt.Fprintln(w, "暫時無法查詢引擎的狀態。")
			return
		}
		fmt.Fprintln(w, "暫時無法查詢模型運作狀態。")
	default:
		if product.Zigen {
			fmt.Fprintf(w, "引擎 %s 執行中。\n", state["version"])
			return
		}
		fmt.Fprintf(w, "模型運作狀態（引擎 %s）：\n神經選字：%s\n補標點：%s\n",
			state["version"], modelStateLabel(state["selection_state"], "統計引擎")+reasonLabel(state["selection_reason"])+sourceLabel(state["selection_source"]),
			modelStateLabel(state["punctuation_state"], "原文提交")+reasonLabel(state["punctuation_reason"])+sourceLabel(state["punctuation_source"]))
	}
}

func modelStateLabel(value any, fallback string) string {
	switch value {
	case "ready":
		return "已就緒"
	case "loading":
		return "載入中，暫用" + fallback
	case "fallback":
		return "模型無法使用，已退回" + fallback
	case "disabled_by_setting":
		return "依設定關閉"
	case "not_installed":
		return "未附模型，使用" + fallback
	case "runtime_missing": // 找到模型，但安裝裡沒有推論程式 0c-neural（隨套件出貨，不見了只能重新安裝）
		return "缺少推論程式（請重新安裝" + product.Name + "），使用" + fallback
	case "closed":
		return "已停止，使用" + fallback
	default:
		return "未知（引擎未提供即時狀態）"
	}
}

// sourceLabel 說明模型從哪裡載入（#181）；安裝包內建的不另外註明。
func sourceLabel(value any) string {
	if value == "user" {
		return "（個人目錄的模型）"
	}
	return ""
}

// reasonLabel 說明模型退回的原因（引擎的 *_reason 代碼）；沒有原因時為空字串。
func reasonLabel(value any) string {
	switch value {
	case "missing_runtime":
		return "（缺少系統元件：Visual C++ 執行階段）"
	case "timeout":
		return "（模型載入逾時）"
	case "failed":
		return "（模型程式無法啟動）"
	}
	return ""
}
