# 字根碼表

- `cangjie3.tsv`：倉頡三代，由公開的 [0c-zigen](https://github.com/0c-biggo/0c-zigen) 產生後原樣複製過來，不要在這裡手改。每行是碼、Tab、這個碼的字。速成碼由程式取第一碼與最後一碼，不另外存檔。
- `cangjie5.tsv`：倉頡五代和三代不同的碼，只收三代碼表有的字，格式同上。使用者多半學三代，Windows 內建的倉頡預設也是三代，所以以三代為主，五代的碼也打得出來。同一個碼兩代都有字時，三代的排前面。速成仍照三代取碼。
- `array30.tsv`：行列 30 鍵大字集版。每行是碼、Tab、以空格分開的字，同碼的照原表順序。`!` 開頭的是簡碼，固定十格，`□` 是空格。

大易四碼和符號表由使用者在設定程式按「下載並加入」取得。`0c-zigen-update tables download dayi` 會核對來源和編譯結果，將 `dayi.bin` 寫入個人目錄的 `tables/`。更新來源時要一併更新 `cmd/0c-update/tables_dayi.go` 的下載位置與雜湊、`internal/zigen` 的 `DayiSHA256`。

更新倉頡：在 0c-zigen 重新產生 `tables/cangjie3.tsv`，複製過來。更新五代：下載倉頡五代補完計劃的 `Cangjie5.txt` 後執行 `go run ./cmd/0c-zigen -import-cangjie5 Cangjie5.txt`；三代換版本後也要重做一次。更新行列時下載 gontera/array30 的 `gcin/ar30-big.cin` 後執行

    go run ./cmd/0c-zigen -data <資料包> -import-array ar30-big.cin

行列和倉頡更新時都要改 `source.json` 的版本與雜湊。

`go run ./cmd/0c-zigen -data <資料包>` 用資料包的詞庫與詞頻編出 `<資料包>/zigen`（`quick.bin`、`cangjie.bin`、`array.bin`、`manifest.json`、`NOTICE.txt`）。它和 `english/` 一樣是獨立的子包，主字典的 `manifest.json` 不變，神經模型不必重新配對。`scripts/package_release.py` 的 `prepare_shipped_data` 在三個平台打包時以出貨字典編出。
