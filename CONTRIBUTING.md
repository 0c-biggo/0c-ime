# 參與靈犀注音開發

## 回報問題

回報問題時，請提供可重現案例與環境資訊。

請提供：

- 產品版本／commit、作業系統、架構、Fcitx5 或其他平台外殼版本。
- 應用程式及桌面環境（例如 Wayland／X11）。
- 可公開的例句、逐鍵重現步驟、預期結果與實際結果。
- 能否在乾淨個人詞庫的隔離測試重現；不要直接刪除自己的詞庫。

請勿附上 `user.json`、私人輸入內容或未檢查的詳細 trace。診斷預設關閉，若需錄製，只使用可公開的測試句子與隔離的個人資料目錄，檢查內容後再附上。

## 修改程式

本 repo 保留公開產品程式、工具與文件；不放入內部紀錄、研究結果或訓練 checkpoint。保留既有平台 ID 與個人資料相容性，不把安裝或桌面重啟當作一般測試步驟。

先依 [README](README.md) 的「從原始碼建置」建置，開發時可用 `make test-fast` 重現輸入問題，提交前執行 README「參與貢獻」列出的檢查。Fcitx5 測試需要 Linux 與 C++ 建置工具；設定程式和各平台原生建置另依其 README 驗證，一般測試不修改日常桌面或個人詞庫。涉及資料、排序與學習時，另提供對應評測及退步分析。PR 說明具體行為變化、測試與剩餘限制。

自有程式採 AGPL-3.0-only，見 [授權說明](legal/README.md)。新增第三方程式或資料前，記錄來源、版本與條款，不直接複製授權不明的內容。外部貢獻不自動移轉著作權，也不自動授予閉源重授權權利；若要用於不同授權的版本，須另取得相應權利。

## 更新紀錄

公開摘要中，特定平台的項目以「Windows：」「macOS：」「Linux（IBus）：」等前綴開頭。跨平台項目可用「Windows、macOS：」，所有系統共用的項目直接寫內容。設定程式依前綴篩選。`make test-release` 會用 `0c-release notes-lint` 檢查前綴與長度。

## Repo 配置

格式由 `.editorconfig` 與 `.gitattributes` 維護：Go／Makefile 使用 Tab，Windows .cmd 使用 CRLF，其他文字檔使用 LF，PowerShell 腳本保留 UTF-8 BOM 以支援 Windows PowerShell 5.1；TSV 空末欄不能刪除。不要為格式一致批次重寫詞庫或測試資料。

本機產物與環境依 `.gitignore` 排除；`.env.example` 可存放無憑證的範例，私人詞庫與 trace 不進 Git。PR 與 issue 範本在 `.github/`。

提交前執行 `python3 scripts/check_public_tree.py`，並審查 diff 中是否含私人內容。
