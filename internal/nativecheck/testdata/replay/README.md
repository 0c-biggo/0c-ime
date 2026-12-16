# C 引擎固定回歸

`make test-native-golden` 建置 C 服務、解碼、IPC 與推論測試程式，使用 `nativegolden` 標籤執行。這批測試透過 Go 傳遞輸入及核對結果，沒有連入 Go 選字引擎。`make test-native` 也會執行同一批案例，另以 Go 參考實作對照自備的資料包。

## 逐鍵案例

[測試入口](../../fixed_cases_test.go)與[基本案例](../../fixed_test.go)指定測資檔名和指令數。每份 `.json.gz` 解壓後是以測試名稱分組的 JSON 物件。每組可包含多次獨立啟動，依序重播各次的 `steps`。每筆先列出交給 [decode](../decode.c) 的指令，再列出當時 Go 版產生的預期回覆。可以用下列方式查看案例。

```sh
cd internal/nativecheck/testdata/replay
gzip -dc typing.json.gz | jq '.TestTyping[0] | {case, steps: .steps[:3]}'
```

- `case` 是原測試的子案例名稱。多次啟動可能共用相同子案例名稱。
- `files` 是該次使用的測試詞典、語言模型及其他輸入檔，檔案內容以 Base64 儲存。重播時將指令內的 `$DIR/` 換成專用暫存目錄。未附自訂詞典時使用[共用小詞庫](../../fixture_test.go)，`pack` 決定是否讀取整個資料包目錄。
- `w` 比較個人檔的 JSON 內容，允許省略空的排序紀錄及小於 1e-9 的浮點差異。`savecustom` 用格式 1 讀回並重存後比對詞庫。其他指令逐字比對。

## IPC 案例

[IPC.json.gz](IPC.json.gz) 以完整測試名稱索引。輸入由 Go 測試逐步送出，`flags` 指定啟動設定，`frames` 是移除執行時間、程序編號及閒置秒數後的回覆。`users` 和 `vocab` 分別保留每次要求核對的個人資料與詞庫。額外回覆、遺漏回覆或未核對完的檔案都會讓測試失敗。

這些預期結果是在相同的字典、初始資料與操作下，先核對 Go 和 C 的結果後，從 Go 版保存下來的。行為改變時應逐筆確認受影響的結果，避免直接用待測 C 程式覆寫預期值。

## 解碼、個人資料與詞庫

- [decode.json.gz](decode.json.gz) 的 `header` 是詞與詞對數，`steps` 有 11,566 筆操作。[解碼比對](../../decode_fixed_test.go)逐項核對分段、前綴、補全、候選順序與旗標。分數容許 1e-9 相對誤差，amd64 的量化詞對機率須完全相同。
- [queries.json.gz](queries.json.gz) 使用逐鍵案例的格式，含多讀音、N-best、傳統及加權英文詞典查詢，以及新增自訂詞、片語和重載後的存檔。英文查詢使用固定的個人檔。使用完整目錄的案例將額外輸入檔放在測試目錄內。
- [user.json.gz](user.json.gz) 的 `files` 包含格式 5、格式 8、較新格式和損毀檔案。`steps` 的 102 筆操作中有 44 筆完整存檔。`extra` 指向須保留未知欄位的檔案。[相容測試](../../user_json_test.go)也檢查不能覆寫的檔案、暫存檔清理、檔案權限及超過 2^53 的更正序號。[handoff.json](handoff.json) 是舊版 Go 寫入者交給 C 的初始個人檔。

`user.json.gz` 的步驟 37 至 42（從 0 起算）先學習聯想詞「詞」，再經過 30 天衰減並復原。原先加的 0.25 只剩 0.125，復原後總詞頻應為 2.875。步驟 42 至 75 的 17 份預期存檔已用 Go 重播並核對 `Total = Σ Uni`。後續另載入的 `user-76.json` 與 `user-78.json` 保留舊檔原有的總數，驗證讀寫時不擅自改值。

## 個人詞庫清理

[prune_user.json.gz](prune_user.json.gz) 是原 Go 測試 `pruneFixture` 產生的一份格式 8 的 `user.json`。模擬第 20,000 至 20,059 天，每天提交五次「我想吃」和二十組只出現一次的詞對，每十天手選「親子丼」的「丼」。另含手選「警」、忘記「景」、代名詞、英文與符號紀錄。

[清理回歸](../../learning_prune_test.go)只用這份檔案作為起始資料。清理前後的機率由 C 引擎在測試中計算。

## 神經推論

[選字與補標點](../../port_test.go)讀取 [neural.json.gz](neural.json.gz) 的 17 組選字及 19 組補標點案例。`args` 是 [C 測試程式](../neural.c)的參數，`vocab` 是測試字表。`replies` 和 `want` 以 Base64 保存小端序位元組，分別是模擬程序回覆和預期輸出。固定回覆時逐位元組核對送出的張量、合併後的分數與首選，或各窗口的字元編號與提交文字。

[neural_0219.json.gz](neural_0219.json.gz) 包含 6 組選字與 9 組補標點案例。以模型清單雜湊配對後從套件載入字表。`$WORKER`、`$SELECT`、`$PUNCT` 對應 `ZUIN_TEST_NEURAL_WORKER`、`ZUIN_TEST_NEURAL_PACKAGE`、`ZUIN_TEST_PUNCT_PACKAGE`。直接啟動推論程序時以模型和來源雜湊驗證握手。跨平台的選字分數誤差採 [QSEL 對照](../../../../platforms/neural/qsel/qsel_parity.py)的 `max(1e-4, 1e-6 × |參考值|)`，每對候選的分數順序與首選須完全相同。

另用 `ZUIN_NEURAL_FIXTURES` 指定 models 的 `sequence-prepare-v2/fixtures.json`，可直接核對 [Python 產生的張量](../../port_fixtures_test.go)。模型和外部測資由測試環境提供。

## 0.2.19 完整資料包

指定 `ZC_NATIVE_DATA` 時，[回歸測試](../../package_fixed_test.go)比對[清單雜湊](../ipc_models_0219.json)後選用對應測資。資料包及模型由測試環境提供。重播只在暫存目錄寫入個人檔與詞庫。

- [decode_0219.json.gz](decode_0219.json.gz) 用中文詞典核對 25,431 筆解碼、查詢及學習指令。
- [pack_0219.json.gz](pack_0219.json.gz) 是 17 組共 14,002 筆操作，含 204 筆神經重排測試。完整重播需要中英文詞典。神經重排另需 `ZUIN_TEST_NEURAL_WORKER` 和 `ZUIN_TEST_NEURAL_PACKAGE`，將 `$SELECT` 換成核對過的選字套件目錄，另驗證 40 次評分。
- [IPC_0219.json.gz](IPC_0219.json.gz) 使用 IPC 案例的格式，核對 485 個回覆、5 份個人檔及 2 份詞庫。使用其他資料包時，`make test-native` 會保留 Go 即時對照。

`nativegolden` 排除 Go 選字引擎，`nativecheck` 加入其他測試程式。沒有指定資料包時，`make test-native` 對這個目錄同時使用兩個標籤。指定資料包時改用 `nativecheck`，保留完整資料包的 Go／C 對照。單獨執行 `make test-native-golden` 可驗證不連入 Go 選字引擎的回歸。
