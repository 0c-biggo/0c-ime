# 字根碼表

`cangjie3.tsv` 是倉頡三代碼表，由公開的 [0c-zigen](https://github.com/0c-biggo/0c-zigen) 產生後原樣複製過來，不要在這裡手改。每行是碼、Tab、這個碼的字。速成碼由程式取第一碼與最後一碼，不另外存檔。

更新：在 0c-zigen 重新產生 `tables/cangjie3.tsv`，複製過來後改 `source.json` 的版本與雜湊。

`go run ./cmd/0c-zigen -data <資料包>` 用資料包的詞庫與詞頻編出 `<資料包>/zigen`（`quick.bin`、`cangjie.bin`、`manifest.json`、`NOTICE.txt`）。它和 `english/` 一樣是獨立的子包，主字典的 `manifest.json` 不變，神經模型不必重新配對。`scripts/package_release.py` 的 `prepare_shipped_data` 在三個平台打包時以出貨字典編出。
