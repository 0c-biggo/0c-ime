//go:build linux

package linuxinstall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// txEntry 是 transaction.json 的一項。before／after 是 nil 表示「當時不存在」；has 記錄欄位是否出現
// （舊版 install.py 以 entry["before"] 讀取，缺欄位就失敗）。
type txEntry struct {
	before, after           *string
	hasBefore, hasAfter     bool
	preference              any
	kimpanelSpacing, isTree any
}

func (e txEntry) Before() (*string, error) {
	if !e.hasBefore {
		return nil, fmt.Errorf("備份檔案清單缺少 before")
	}
	return e.before, nil
}

func (e txEntry) After() (*string, error) {
	if !e.hasAfter {
		return nil, fmt.Errorf("備份檔案清單缺少 after")
	}
	return e.after, nil
}

// readTransaction 依檔案裡的順序讀出 transaction.json。
func readTransaction(path string) ([]string, map[string]txEntry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return nil, nil, fmt.Errorf("transaction.json 格式不符")
	}
	var order []string
	entries := map[string]txEntry{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, _ := tok.(string)
		var fields map[string]json.RawMessage
		if err = dec.Decode(&fields); err != nil {
			return nil, nil, fmt.Errorf("transaction.json：%v", err)
		}
		var e txEntry
		str := func(name string) (*string, bool, error) {
			v, ok := fields[name]
			if !ok {
				return nil, false, nil
			}
			if string(v) == "null" {
				return nil, true, nil
			}
			var s string
			if err := json.Unmarshal(v, &s); err != nil {
				return nil, true, fmt.Errorf("transaction.json 的 %s：%v", key, err)
			}
			return &s, true, nil
		}
		if e.before, e.hasBefore, err = str("before"); err != nil {
			return nil, nil, err
		}
		if e.after, e.hasAfter, err = str("after"); err != nil {
			return nil, nil, err
		}
		anyField := func(name string) any {
			var v any
			if raw, ok := fields[name]; ok {
				json.Unmarshal(raw, &v)
			}
			return v
		}
		e.preference, e.kimpanelSpacing, e.isTree = anyField("preference"), anyField("kimpanel_spacing"), anyField("tree")
		if _, dup := entries[key]; !dup {
			order = append(order, key)
		}
		entries[key] = e
	}
	return order, entries, nil
}

func hashOf(path string) (string, error) {
	p, err := regular(path)
	if err != nil {
		return "", err
	}
	return digest(p)
}

// knownPaths 是回復時接受的路徑：所有版本的安裝工具可能寫進交易的檔案。
func knownPaths() map[string]bool {
	known := map[string]bool{receiptPath: true, neuralDir: true, kimpanelIndicator: true, kimpanelRecord: true}
	if addonEnv != "" {
		known[addonEnv] = true
	}
	for _, p := range payload {
		known[p.dst] = true
	}
	for _, p := range optional {
		known[p.dst] = true
	}
	for _, l := range legacy {
		known[l] = true
	}
	for _, c := range uiConfigs {
		known[c] = true
	}
	return known
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

type restoreTarget struct {
	relative, dst, saved string
	config               bool
	content              []byte // config 為 true 時放回的內容；nil 表示刪除
}

// Rollback 依備份 backup 的交易紀錄回復安裝前的程式與配對字典。目前的檔案與備份都先核對：安裝後被改過的檔案、
// 雜湊不符的備份一律拒絕，什麼都不動。回復途中失敗時放回這次回復前的狀態。restoreUser 時另外還原該次安裝前保存的
// 個人詞庫，回傳被取代的詞庫另存的目錄。
func Rollback(home, backup string, restoreUser bool) (string, error) {
	home = realpath(home)
	backup = realpath(backup)
	backups, err := backupsPath(home)
	if err != nil {
		return "", err
	}
	if filepath.Dir(backup) != backups {
		return "", fmt.Errorf("回復目錄必須位於此使用者的套件備份目錄")
	}
	if restoreUser {
		if _, err := regular(filepath.Join(backup, savedUser)); err != nil {
			return "", err
		}
	}
	txPath, err := regular(filepath.Join(backup, "transaction.json"))
	if err != nil {
		return "", err
	}
	order, transaction, err := readTransaction(txPath)
	if err != nil {
		return "", err
	}
	known := knownPaths()
	required := []string{receiptPath}
	for _, p := range payload {
		required = append(required, p.dst)
	}
	for _, r := range required {
		if _, ok := transaction[r]; !ok {
			return "", fmt.Errorf("備份檔案清單不完整或含未知路徑")
		}
	}
	for _, k := range order {
		if !known[k] {
			return "", fmt.Errorf("備份檔案清單不完整或含未知路徑")
		}
	}
	tree, hasTree := transaction[neuralDir]
	neuralDst, neuralSaved := "", filepath.Join(backup, neuralDir)
	if hasTree {
		order = withoutItem(order, neuralDir)
		after, err := tree.After()
		if err != nil {
			return "", err
		}
		before, err := tree.Before()
		if err != nil {
			return "", err
		}
		if neuralDst, err = treeDestination(home, neuralDir); err != nil {
			return "", err
		}
		current := ""
		if isDir(neuralDst) {
			if current, err = treeDigest(neuralDst); err != nil {
				return "", err
			}
		}
		if !isDir(neuralDst) || after == nil || current != *after {
			return "", fmt.Errorf("安裝後檔案已變更，拒絕覆蓋：%s", neuralDir)
		}
		if before != nil {
			saved := ""
			if isDir(neuralSaved) {
				if saved, err = treeDigest(neuralSaved); err != nil {
					return "", err
				}
			}
			if !isDir(neuralSaved) || saved != *before {
				return "", fmt.Errorf("備份雜湊不符：%s", neuralDir)
			}
		}
	}
	var targets []restoreTarget
	for _, relative := range order {
		entry := transaction[relative]
		dst, err := destination(home, relative)
		if err != nil {
			return "", err
		}
		before, err := entry.Before()
		if err != nil {
			return "", err
		}
		after, err := entry.After()
		if err != nil {
			return "", err
		}
		switch {
		case relative == kimpanelIndicator:
			if entry.kimpanelSpacing != true || before == nil {
				return "", fmt.Errorf("備份含不支援的 Kimpanel 修改")
			}
			saved, err := destination(backup, relative, false)
			if err != nil {
				return "", err
			}
			if h, err := hashOf(saved); err != nil {
				return "", err
			} else if h != *before {
				return "", fmt.Errorf("備份雜湊不符：%s", relative)
			}
			replacement, err := regular(filepath.Join(backup, "new-indicator.js"))
			if err != nil {
				return "", err
			}
			if h, err := digest(replacement); err != nil {
				return "", err
			} else if after == nil || h != *after {
				return "", fmt.Errorf("備份雜湊不符：%s 修正內容", relative)
			}
			beforeBytes, err := os.ReadFile(saved)
			if err != nil {
				return "", err
			}
			var current []byte
			if exists(dst) {
				p, err := regular(dst)
				if err != nil {
					return "", err
				}
				if current, err = os.ReadFile(p); err != nil {
					return "", err
				}
			}
			var restored []byte
			if current != nil && after != nil && digestBytes(current) == *after {
				restored = beforeBytes
			} else {
				replacementBytes, err := os.ReadFile(replacement)
				if err != nil {
					return "", err
				}
				if restored, err = restoreKimpanelBlock(current, beforeBytes, replacementBytes); err != nil {
					return "", err
				}
			}
			targets = append(targets, restoreTarget{relative, dst, saved, true, restored})
			continue
		case contains(uiConfigs, relative):
			if entry.preference != "PreferTextIcon" {
				return "", fmt.Errorf("備份含不支援的介面設定")
			}
			saved, err := destination(backup, relative, false)
			if err != nil {
				return "", err
			}
			var beforeBytes []byte
			if before != nil {
				p, err := regular(saved)
				if err != nil {
					return "", err
				}
				if beforeBytes, err = os.ReadFile(p); err != nil {
					return "", err
				}
				if digestBytes(beforeBytes) != *before {
					return "", fmt.Errorf("備份雜湊不符：%s", relative)
				}
			}
			var content []byte
			if exists(dst) {
				p, err := regular(dst)
				if err != nil {
					return "", err
				}
				if content, err = os.ReadFile(p); err != nil {
					return "", err
				}
			}
			var restored []byte
			currentPref, hasPref := "", false
			if content != nil {
				text, err := decodeUTF8(content, dst)
				if err != nil {
					return "", err
				}
				currentPref, hasPref = textIconPreference(text)
			}
			switch {
			case content != nil && after != nil && digestBytes(content) == *after:
				restored = beforeBytes
			case content != nil && hasPref && strings.ToLower(currentPref) == "false":
				// Fcitx 可重存整份設定；只撤回本次偏好，保留使用者後來調整的其他項目。
				var value *string
				if beforeBytes != nil {
					text, err := decodeUTF8(beforeBytes, saved)
					if err != nil {
						return "", err
					}
					if v, ok := textIconPreference(text); ok {
						value = &v
					}
				}
				restored = []byte(withTextIconPreference(string(content), value))
			default:
				restored = content // 使用者已改偏好或移除設定，保留其選擇。
			}
			targets = append(targets, restoreTarget{relative, dst, saved, true, restored})
			continue
		}
		if after == nil {
			// 完整安裝移除的引擎指標，會在之後的核心更新（0c-update auto）重新寫入；回復完整安裝時一併改回安裝前的狀態
			// （刪除或放回舊指標），讓引擎回到該次安裝的程式與字典。
			if relative == pointerPath && exists(dst) {
				if _, err := regular(dst); err != nil {
					return "", err
				}
			} else if exists(dst) {
				return "", fmt.Errorf("安裝後已移除的舊檔又出現，拒絕覆蓋：%s", relative)
			}
		} else if h, err := hashOf(dst); err != nil {
			return "", err
		} else if h != *after {
			return "", fmt.Errorf("安裝後檔案已變更，拒絕覆蓋：%s", relative)
		}
		saved, err := destination(backup, relative, false)
		if err != nil {
			return "", err
		}
		if before != nil {
			if h, err := hashOf(saved); err != nil {
				return "", err
			} else if h != *before {
				return "", fmt.Errorf("備份雜湊不符：%s", relative)
			}
		}
		targets = append(targets, restoreTarget{relative: relative, dst: dst, saved: saved})
	}

	// 回復失敗時放回這次操作前的狀態。
	temp, err := mkdtemp(filepath.Dir(backup), "0c-rollback-")
	if err != nil {
		return "", err
	}
	defer removeTree(temp)
	for _, t := range targets {
		if exists(t.dst) {
			if err := atomicCopy(t.dst, filepath.Join(temp, t.relative)); err != nil {
				return "", err
			}
		}
	}
	var applied []restoreTarget
	movedCurrent := false
	err = func() error {
		for _, t := range targets {
			switch {
			case t.config:
				if t.content == nil {
					if err := os.Remove(t.dst); err != nil && !os.IsNotExist(err) {
						return err
					}
				} else {
					replacement := filepath.Join(temp, "restored-"+filepath.Base(t.dst))
					if err := os.WriteFile(replacement, t.content, 0o666); err != nil {
						return err
					}
					if exists(t.dst) {
						if err := copyMode(t.dst, replacement); err != nil {
							return err
						}
					}
					if err := atomicCopy(replacement, t.dst); err != nil {
						return err
					}
				}
			case transaction[t.relative].before == nil:
				if err := os.Remove(t.dst); err != nil && !os.IsNotExist(err) {
					return err
				}
			default:
				if err := atomicCopy(t.saved, t.dst); err != nil {
					return err
				}
			}
			applied = append(applied, t)
		}
		if hasTree {
			// 目錄改名留在同一個檔案系統；目前的目錄保留到成功為止。
			if err := rename(neuralDst, filepath.Join(temp, "neural")); err != nil {
				return err
			}
			movedCurrent = true
			if tree.before != nil {
				if err := rename(neuralSaved, neuralDst); err != nil {
					return err
				}
			}
		}
		return nil
	}()
	if err != nil {
		if movedCurrent {
			if exists(neuralDst) {
				os.Rename(neuralDst, neuralSaved)
			}
			os.Rename(filepath.Join(temp, "neural"), neuralDst)
		}
		for i := len(applied) - 1; i >= 0; i-- {
			t := applied[i]
			if current := filepath.Join(temp, t.relative); exists(current) {
				atomicCopy(current, t.dst)
			} else {
				os.Remove(t.dst)
			}
		}
		return "", err
	}
	if ibusOrphaned(home) {
		if _, err := ibusUnregister(home); err != nil {
			return "", err
		}
	}
	if restoreUser {
		return RestoreUserStore(home, backup)
	}
	return "", nil
}

func withoutItem(list []string, item string) []string {
	out := list[:0:0]
	for _, x := range list {
		if x != item {
			out = append(out, x)
		}
	}
	return out
}

// RestoreUserStore 還原備份裡的個人詞庫（與自訂詞彙）；被取代的詞庫另存一份，還原本身也能撤回。回傳另存的目錄。
func RestoreUserStore(home, backup string) (string, error) {
	home = realpath(home)
	backup = realpath(backup)
	backups, err := backupsPath(home)
	if err != nil {
		return "", err
	}
	if filepath.Dir(backup) != backups {
		return "", fmt.Errorf("還原來源必須位於此使用者的套件備份目錄")
	}
	if _, err := regular(filepath.Join(backup, savedUser)); err != nil {
		return "", err
	}
	restoreVocab := exists(filepath.Join(backup, savedVocab))
	if restoreVocab {
		if _, err := regular(filepath.Join(backup, savedVocab)); err != nil {
			return "", err
		}
	}
	user, err := destination(home, userStore)
	if err != nil {
		return "", err
	}
	vocab, err := destination(home, vocabStore)
	if err != nil {
		return "", err
	}
	kept, err := mkdtemp(filepath.Dir(backup), "0c-user-")
	if err != nil {
		return "", err
	}
	for _, s := range []struct{ src, saved string }{{user, savedUser}, {vocab, savedVocab}} {
		if exists(s.src) {
			if err := mkdirMode(filepath.Join(kept, filepath.Dir(s.saved)), 0o700); err != nil {
				return "", err
			}
			if err := copyFile(s.src, filepath.Join(kept, s.saved)); err != nil {
				return "", err
			}
		}
	}
	if err := atomicCopy(filepath.Join(backup, savedUser), user); err != nil {
		return "", err
	}
	// 備份裡沒有自訂詞彙（升級前還沒加詞）時保留目前的檔案：刪掉等於丟掉使用者親手加的詞，而舊版本來就不讀它。
	if restoreVocab {
		if err := atomicCopy(filepath.Join(backup, savedVocab), vocab); err != nil {
			return "", err
		}
	}
	return kept, nil
}

// orderedObject 依檔案裡的順序讀出 JSON 物件的頂層欄位；值保留原文。
func orderedObject(path string) (ordered, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, fmt.Errorf("%s 不是 JSON 物件", path)
	}
	var out ordered
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, err
		}
		replaced := false
		for i := range out {
			if out[i].k == key {
				out[i].v, replaced = value, true
			}
		}
		if !replaced {
			out = append(out, kv{key, value})
		}
	}
	return out, nil
}

// lock 是安裝工具之間的互斥鎖（與舊版 install.py、make upgrade 共用 upgrade.lock）。
func lock(home string) (func(), error) {
	path, err := destination(home, lockPath)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o666)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if err == syscall.EWOULDBLOCK {
			return nil, fmt.Errorf("另一個升級工具正在執行")
		}
		return nil, err
	}
	return func() { f.Close() }, nil
}

// Uninstall 只移除這個安裝工具裝的、雜湊與收據相同的程式檔案；字典、個人資料與備份保留。回傳本機改過而保留的檔案。
func Uninstall(home string) ([]string, error) {
	receipt, err := destination(home, receiptPath)
	if err != nil {
		return nil, err
	}
	installed, err := readReceipt(receipt)
	if err != nil {
		return nil, err
	}
	files, _ := installed["files"].(map[string]any)
	spacingSrc, err := destination(home, optionalDst(kimpanelSpacing))
	if err != nil {
		return nil, err
	}
	snippet, owned, err := ownedKimpanelSnippet(home, installed)
	if err != nil {
		return nil, err
	}
	if owned {
		indicator, err := destination(home, kimpanelIndicator)
		if err != nil {
			return nil, err
		}
		block := snippetBlock(snippet)
		var content []byte
		if isFile(indicator) {
			if content, err = os.ReadFile(indicator); err != nil {
				return nil, err
			}
		}
		text, err := decodeUTF8(content, indicator)
		if err != nil {
			return nil, err
		}
		if b, ok := kimpanelBlock(text); ok && b == block {
			temp, err := mkdtemp(filepath.Dir(indicator), "0c-panel-")
			if err != nil {
				return nil, err
			}
			source := filepath.Join(temp, "indicator.js")
			err = func() error {
				if err := os.WriteFile(source, bytes.Replace(content, []byte(block), nil, 1), 0o666); err != nil {
					return err
				}
				if err := copyMode(indicator, source); err != nil {
					return err
				}
				return atomicCopy(source, indicator)
			}()
			removeTree(temp)
			if err != nil {
				return nil, err
			}
		}
		// make upgrade 經由共用紀錄擁有這些檔案，不改寫套件收據。
		if err := os.Remove(spacingSrc); err != nil {
			return nil, err
		}
		record, err := destination(home, kimpanelRecord)
		if err != nil {
			return nil, err
		}
		if err := os.Remove(record); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	if _, err := ibusUnregister(home); err != nil {
		return nil, err
	}
	// addonEnv：0.1.0-dev.59 以前的收據記有它；新版安裝不再寫入。
	allowed := map[string]bool{}
	if addonEnv != "" {
		allowed[addonEnv] = true
	}
	for _, p := range append(append([]pair{}, payload...), optional...) {
		if !strings.HasPrefix(p.src, "data/") {
			allowed[p.dst] = true
		}
	}
	names := make([]string, 0, len(allowed))
	for k := range allowed {
		names = append(names, k)
	}
	sortStrings(names)
	var removable, retained []string
	for _, relative := range names {
		path, err := destination(home, relative)
		if err != nil {
			return nil, err
		}
		if !exists(path) {
			continue
		}
		d, err := digest(path)
		if err != nil {
			return nil, err
		}
		if want, ok := files[relative].(string); ok && want == d {
			removable = append(removable, path)
		} else {
			retained = append(retained, relative)
		}
	}
	for _, path := range removable {
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	entry, err := destination(home, desktopEntry)
	if err != nil {
		return nil, err
	}
	if exists(entry) {
		text, err := readReplace(entry)
		if err != nil {
			return nil, err
		}
		if strings.Contains(text, desktopMarker) {
			if err := os.Remove(entry); err != nil {
				return nil, err
			}
			icon, err := destination(home, desktopIcon) // 圖示是同一個動作建立的
			if err != nil {
				return nil, err
			}
			if err := os.Remove(icon); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	neural, err := treeDestination(home, neuralDir)
	if err != nil {
		return nil, err
	}
	if want, ok := files[neuralDir]; ok && isDir(neural) {
		d, err := treeDigest(neural)
		if err != nil {
			return nil, err
		}
		if w, _ := want.(string); w == d {
			if err := removeTree(neural); err != nil {
				return nil, err
			}
		} else {
			retained = append(retained, neuralDir)
		}
	}
	// 照原本的欄位順序寫回（Python 的 dict 保留順序），只把 active 改成 false。
	fields, err := orderedObject(receipt)
	if err != nil {
		return nil, err
	}
	found := false
	for i := range fields {
		if fields[i].k == "active" {
			fields[i].v, found = false, true
		}
	}
	if !found {
		fields = append(fields, kv{"active", false})
	}
	body, err := pyJSON(fields)
	if err != nil {
		return nil, err
	}
	temp, err := mkdtemp(filepath.Dir(receipt), "0c-receipt-")
	if err != nil {
		return nil, err
	}
	defer removeTree(temp)
	replacement := filepath.Join(temp, "receipt.json")
	if err := os.WriteFile(replacement, body, 0o666); err != nil {
		return nil, err
	}
	if err := atomicCopy(replacement, receipt); err != nil {
		return nil, err
	}
	return retained, nil
}
