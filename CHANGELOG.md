# 版本變更

每個版本的「公開摘要」與 [官網更新紀錄](https://0c.biggo.com/updates/) 相同；「原始碼套件」記錄 Release 完整 tarball 的內容變化。

## 0.9.4（2026-12-21，public-beta）

### 公開摘要

- 縮小桌面版的神經選字模型，減少打字時的記憶體用量。選字時仍會參考相同長度的前文。

### 原始碼套件

- 桌面選字預設使用 qsel v3，仍可讀取 v2 模型。自動補標點維持 FP32 v2。感謝 irisgameparadise 貢獻精簡格式與推論實作。
- 修正 macOS 原生測試的中英切換鍵設定及 Unix socket 路徑長度。
- 原始碼另包含詞 ID 預建與字典映射頁釋放功能，官網套件未納入這兩項變更。

## 0.9.3（2026-12-20，public-beta）

### 公開摘要

- 降低桌面版載入字典和神經選字時的記憶體用量，保留原有模型和前文長度。
- 在「選字」頁面新增「顯示中文補全提示」，預設開啟。關閉後，打「我現」時不會再提示「在」，按 Tab 或 → 也不會補上這個字。自動選字、按 ↓ 開啟候選窗、改字建議和英文補字都不受影響。

### 原始碼套件

- 桌面引擎直接查詢唯讀映射的詞對資料，保留原始分數，並支援讀取舊版資料包。
- 神經選字重用推論暫存空間，只快取可供下一鍵重用的前綴。Windows 和 macOS 收到記憶體壓力通知時會釋放前綴快取。

## 0.9.2（2026-12-18，public-beta）

### 公開摘要

- 重新整理「中英切換」「選字」「鍵盤與符號」和「輸出設定」四個頁面。單按 Shift 的時限可以用滑桿調整，並在設定頁直接試按。
- 開啟中英混打時，打聲調前按錯注音，可以直接重按同類的注音修正。靈犀會參考前文判斷是否改字，也能從候選窗選回原本按下的英數鍵。感謝 cheng0810 貢獻這項功能。
- 漢語拼音和小鶴雙拼都能把候選窗的空白鍵設為「選取候選字」。按 ↓ 打開候選窗後，按空白鍵就能選取反白的字，繼續組句。預設仍是翻到下一頁。
- 漢語拼音和小鶴雙拼可以同時開啟「所有符號鍵打半形」和「不打聲調也能選字」。設定用 Shift 打半形符號時，按 Shift 加逗號、句點或單引號會打出小於號、大於號或半形雙引號。感謝 littlehsun 貢獻小鶴雙拼空白鍵選字與拼音標點修正。
- 直排候選窗改用 ← 和 → 翻頁，按 Tab 仍可展開多排候選字。
- Windows：修正使用英文字母選字時，直排候選字左右參差的問題。

### 原始碼套件

- 0c-cli 與桌面服務採用相同的拼音聲調選填規則，設定程式依鍵盤排列顯示標點寬度說明。
- Linux 發行版可用 NEURAL=0 略過 0c-neural 的建置與安裝。官方套件仍包含神經選字。

## 0.9.1（2026-12-17，public-beta）

### 公開摘要

- 設定程式的「選字」頁新增「→ 也接受改字建議」，預設關閉。開啟後，游標在句尾時，按 → 和按 Tab 一樣能接受「在做 → 再做」這類會改字的建議。感謝 KuwaLee 貢獻這項功能。
- 開啟中英混打時，單一大寫字母後面可以直接打「的」「到」等注音以數字鍵開頭的字。「我的衣服是L的」不再變成「我的衣服是L2k7」。
- 阿拉伯數字前後的選字會參考數字位數和前文。輸入門牌「216 巷」時，會優先選「巷」，「共 3 項」「第 2 項」仍優先選「項」。停在量詞時可打出「3 筆」「100 枚」，接著輸入比分時會改選「3 比 2」。
- 桌面輸入引擎改用 C，減少同音詞重複計算，改善輸入「會議室」「便利性」等詞時最後一鍵的延遲。下載和自動更新仍由 Go 處理。
- 支援 AVX2 和 FMA 的電腦在候選較多時，神經選字推論更快。這項最佳化由 irisgameparadise 貢獻。
- Windows：修正部分 WPF 程式的輸入欄位失去焦點後，組字底線仍留在畫面上的問題。
- Windows：修正應用程式已清空或替換組字後，離開輸入欄位時靈犀又把原文填回去的問題。
- Windows：如果電腦上已有其他帳號安裝的靈犀注音，安裝精靈會在變更檔案前用中文說明。安裝失敗時會保留開始功能表原有的「使用說明」和「解除安裝」捷徑。
- macOS：改在背景寫入診斷紀錄，減少打字時等待磁碟寫入的時間。
- Linux：新增 ARM64 套件，一行安裝和自動更新會依電腦架構選擇套件。
- Linux：修正 Ubuntu 22.04 內建的 Fcitx5 5.0.14 無法載入輸入法的問題。系統函式庫太舊時，安裝程式會列出缺少的版本。也修正了 32 位元系統從原始碼編譯時的整數溢位。

### 原始碼套件

- 數字前後的選字（#108）：`data/lm/number-context.tsv` 記錄阿拉伯整數前後的用字次數，分成位數、同位數的單字結尾、跨數字的左字。`0c-compile -number-context` 把它存進 `lm.bin` 的詞對區，C 引擎選字時查表。`0c-corpus -number-context` 可從語料重算。舊字典沒有這份統計時照舊用中文數詞的平均機率。
- 字典重建：`lm.bin` 增加上述統計，`lexicon.bin` 不變，字典 manifest 為 `9fe413b3…`。`data/dictionary.lock.json` 與 `models/pairing.lock.json` 一併更新，模型權重不變。
- `right-accepts-rewrite`（`settings.json` 的 `right_accepts_rewrite`，0c-ime PR #121，KuwaLee）：在 C 引擎重做 0.2.21 的同一個設定。`release/0.2` 分支已併回 `main`，保留原本的 commit。
- #120：C 引擎也切開單一大寫字母後面由數字鍵開始的注音（`L2k7` → L的），型號與代號照字面。
- `0c-neural` 的 AVX2 矩陣核心一次處理兩塊活化值（0c-ime PR #129，irisgameparadise），輸出逐位元相同。
- #124：打包、一行安裝與官網清單工具支援 linux-arm64。
- #117：Fcitx5 外殼的最低版本改為 5.0.14（Ubuntu 22.04）。`0c-update bundle check|install` 在系統太舊時列出缺少的 glibc 與 GLIBCXX 版本。
- Windows TSF（#119）：失焦時，若應用程式已清空或替換組字範圍，保留應用程式的內容。
- macOS：更新後查詢輸入來源失敗時由背景排程補查一次，查詢逾時不再觸發選單重啟。狀態摘要另附當下的輸入來源狀態。
- 修正 `scripts/build_release_data.py`：0.9.0 的建置來源漏了 `scripts/native_zhconv_table.py`，建置 C 引擎時會停在「No rule to make target」，無法重建字典。
- `internal/updatew` 的測試改成在 32 位元平台也能編譯。

## 0.2.21（2026-12-16，source-only）

這一版只發布原始碼，從 `release/0.2` 分支發出，是最後一個用 Go 語言寫輸入引擎的版本。官網下載與桌面更新維持 0.2.20，之後由 C 引擎的 0.9.1 接續。

### 公開摘要

- 設定程式「選字」頁多了「→ 也接受改字建議」（預設關閉）。打開後，游標在句尾時按 → 也能接受會改字的建議，例如「在做 → 再做」，跟 Tab 一樣。由 KuwaLee 貢獻。
- 開著中英混打時，單一個大寫字母後面可以直接接「的」「到」這類注音以數字鍵開頭的字：打「我的衣服是L的」不再變成「L2k7」。
- Linux：系統版本太舊、裝不了官網套件時（例如 Ubuntu 22.04），安裝程式會直接說明需要的版本，不再只列出一長串函式庫訊息。

### 原始碼套件

- `right-accepts-rewrite`（`settings.json` 的 `right_accepts_rewrite`）：0c-ime PR #121（KuwaLee）。另補注音拼字修正的測試。
- #120：`mixedAfterLetter` 也切開單一個大寫字母後面由數字鍵開始的注音（`L2k7` → L的、`M2l4` → M到）。後段要含字母、組成常用字（`mixedUnknownWordFloor`），型號與代號（`F104`、`C2d4`）照字面。
- #117：`0c-update bundle check|install` 從 `ldd -r` 的輸出找出缺少的最高 glibc 與 GLIBCXX 版本，寫進錯誤訊息。

## 0.9.0（2026-12-16，source-only）

這一版只發布原始碼，官網下載與桌面更新維持 0.2.20。

### 原始碼套件

- 桌面常駐引擎 `0c-server` 改用 C17（`core/native`、`internal/native*`、`cmd/0c-server/native`），包括組字、統計選字、個人學習、模型管理與 IPC；自動更新、下載與本機詞庫 API 的 HTTP／MCP 監聽仍由 Go 的 `0c-update` 處理，`0c-ibus`、`0c-mcp` 仍是 Go。`0c-cli` 與離線評測工具透過 `0c-server -stdio` 使用同一個 C 引擎（`make native-cli`）。
- 建置 `0c-server` 需要 C17 編譯器、`make`、`python3`、`awk` 與 `libssl-dev`（連結 libcrypto）。`make build PREFIX=/usr` 改以 `make native-server` 建置引擎。內附 yyjson 0.12.0（MIT，`core/native/third_party/yyjson`），已列入 `legal/copyright` 與 DFSG 檢查。`scripts/build_release_data.py` 的建置來源加上 `Makefile`，重建字典時可在同一份原始碼建出配對的 C 引擎。`platforms/neural/qsel/Makefile` 改為一併套用 `CPPFLAGS`、`LDFLAGS`，發行版的強化選項（例如 `_FORTIFY_SOURCE`、BIND_NOW）也用在 `0c-neural`。
- 修正同音詞評分快取碰撞造成的重複計算，改善「會議室」「便利性」等詞的末鍵延遲。
- 修正 i386 的 Go 編譯溢位、資料長度與索引檢查，C 服務啟用 64 位元檔案偏移量。
- Windows 修正 WPF 欄位失焦後殘留的組字底線。macOS 將診斷紀錄移到背景寫入，減少主執行緒等待。
- 字典、神經模型與配對清單沿用 0.2.18，字典 manifest 為 `ca4b67c2…`。

## 0.2.20（2026-12-15，public-beta）

### 公開摘要

- Windows：修好 LINE 電腦版打字時的黑框。從 0.2.17 起，在 LINE 的聊天框打字，游標前的字會一直被黑框框住，也看不到閃爍的游標，刪字、改字時不知道打到哪裡。更新後恢復成底線加閃爍游標。其他用 Qt 寫的程式是同樣的原因，也一起修好。
- 這是最後一個用 Go 語言寫輸入引擎的版本。0.2.19 已經把神經選字改用 C 語言，下一版起，統計選字引擎也會全部改用 C 語言。Go 之後只負責網路連線與自動更新服務。

### 原始碼套件

- Windows TSF（#416）：游標所在的字只在 Excel（`EXCEL.EXE`）標成 `TF_ATTR_TARGET_CONVERTED`，其他宿主回到 0.2.16 以前全標 `TF_ATTR_INPUT`，分段照舊（`displayattr::marks_target`）。Qt 5／6 程式（例如 LINE）不再把游標前的字畫成反白、看不到游標。
- 0.2.20 沒有單獨的 GitHub Release，內容併入 0.2.21 與 0.9.0。

## 0.2.19（2026-12-13，public-beta）

### 公開摘要

- 神經選字與自動補標點改用靈犀自製的推論程式，不再內附 Python 與 ONNX Runtime。沿用原本的模型，少數分數很接近的詞可能換了首選。安裝後少佔約 200 MB 磁碟空間。在支援 AVX2 的測試機上，選字平均快約四成。
- Linux（發行版套件）：神經模型不再需要系統的 python3、numpy、onnxruntime。之前下載過的模型在更新後第一次打字時會在本機轉換一次（約 1–2 秒，不重新下載）。
- 開著中英混打時，沒有正在組的字時，按 = + % $ # @ | 或星號會直接輸入符號，不再先帶底線留著，跟關掉混打時一樣（= 在 Emoji 選單關著時）。以前在 Chrome 的 Google 試算表打 =、+ 之後點別的儲存格，帶不出 A1、B2 這類位置，也不能用方向鍵選範圍。前面有還沒送出的字、或英文打到一半時，這些符號照舊留在組字區，可以按 ↓ 換成 ≠ ± × 等。公式裡的 - / 和括號在注音模式下仍會進組字區，打這類公式請先切成英文。
- 設定程式的「更新」頁會列出更新的內容：有新版時，列出從你目前的版本到新版之間每一版改了什麼；已經是最新版時，列出目前這一版的內容。每一版分成「所有系統」和你用的系統（Windows、macOS 或 Linux）兩組，別的系統的修正不會列出來，底下有官網完整更新紀錄的連結。內容在檢查更新時一併取得，沒有另外的定期連線。
- Linux：安裝、更新、回復與移除都由靈犀注音自己的更新程式完成，電腦上不必裝 Python。

### 原始碼套件

- 神經選字與補標點共用 C11 推論程式 `0c-neural`（`platforms/neural/qsel`）。x86-64 依 CPU 選用一般 C 或 AVX2＋FMA。Go 負責組裝輸入、補標點分窗與逾時處理。單次逾時會丟棄晚到的回覆，連續逾時或卡住時由監督器重啟。
- 模型 tarball 仍提供 `model.onnx`。`cmd/0c-qsel` 與 `0c-update models` 共用轉檔程式，核對計算圖後產生 `model.qsel`。系統安裝將 `0c-neural` 放在 `0c-server` 旁。完整套件另核對推論程式的原始碼雜湊與目標架構。
- Linux 安裝、更新、回復與移除移到 `0c-update bundle`（`internal/linuxinstall`）。保留 `install.py` 供舊版更新器呼叫，備份與收據格式相容。測試涵蓋跨版本回復與寫檔失敗。
- 設定程式透過 `0c-update notes -json` 取得依平台分組的更新內容（GitHub #113）。`internal/releasenotes` 處理清單解析、快取與篩選，更新判斷與下載仍使用已簽章的索引。
- 中英混打時，`core/session` 的待定按鍵與 `IdleKeys` 同步調整。未組字時把上述符號交給應用程式，組字中的同組符號選單維持原有操作。
- 字典、神經模型與配對清單沿用 0.2.18，字典 manifest 為 `ca4b67c2…`。

## 0.2.18（2026-12-10，public-beta）

### 公開摘要

- 沒開中英混打時，用聲調鍵打完一個字後馬上又按到聲調鍵，不論是同一個鍵、旁邊的鍵（例如打完「了」又按到 6），還是連按好幾下，都不會再多出數字。緊接著按空白照舊打出聲調符號。開著中英混打時照舊留下數字，因為「有3個」這類寫法的按鍵完全一樣。
- 設定程式「我的詞彙」可以直接匯入微軟注音「使用者造詞工具」匯出的檔案（使用者造詞、常用新詞），不用另存，詞照檔案裡的注音加入。以前會顯示「讀音的音節數不對」或「這不是文字檔」。微軟的捷徑鍵沒有對應的功能，不會帶過來。
- macOS：Chrome、Edge、Brave 這類用 Chromium 156–158 的瀏覽器，在網頁密碼欄有游標時切到別的 App，macOS 的「安全輸入」會一直開著，靈犀注音變灰、打字變成英文。這時跳出的提醒，第一步改成在那個瀏覽器視窗的網址列點一下或關掉那個分頁，不必結束整個瀏覽器；瀏覽器更新到 Chromium 159 以上的版本就不會再這樣。
- 在符號上按 ↓ 可以換的同組符號變多了，照微軟注音全形模式的清單補齊，順序也一樣：= 有 ＝ ≒ ≠ ≡ ≦ ≧，+ 有 ＋ ±，@ # $ % | 和星號也各有一組（星號有 × ※，$ 有 € ￥）。以前在這些符號上按 ↓ 只有它自己，≠、± 只能從符號選單打；用「微軟」標點操作的人開不了符號選單，等於打不出來。破折號（Shift＋-）的清單後面多了 … ‥，括號多了直排的 ︵ ︹ ︷ 等寫法，冒號多了 ︰；原本各項的號碼不變。開著中英混打時，單獨打一個 + 或 @ 再按 ↓ 也列得出同一份清單（以前只列它自己）。標點操作選「微軟」、用 Shift＋空白切到全形時，沒在打字的時候打 = + @ # $ % | 和星號會跟微軟注音一樣先留在組字區（有底線），可以按 ↓ 換同組符號，按 Enter 或接著打字才送出；以前是直接送出全形字元，換不了。

### 原始碼套件

- 聲調鍵（#321）：沒開中英混打時，`toneKeyDone` 對任何聲調鍵成立，不限同一個鍵；吞掉的聲調鍵再延續給下一個聲調鍵，所以 `cl34`、`a876`、`cl333` 都只剩字。緊接的空白打最後那個鍵的聲調符號，↓ 第二項仍是數字。中英混打與許氏鍵盤不變（`core/session/tone_mark.go`）。
- 符號的同組寫法（#406，GitHub #112）：`symbolGroups` 最前面新增 `= + @ # $ % * \ | < >` 十一組，照微軟注音全形模式的順序，全形在前、半形原字元在最後；括號、冒號、～、破折號、刪節號組只在尾端補缺的寫法，`bracketFamilies` 同步補直排與小寫括號，刪節號組改排在破折號組之後。「–」補進破折號組後本組仍是 ～ 組（`symbolHomeKept`）；`TestSymbolListsKeep0217ListsAsPrefix` 核對每個舊符號的清單仍以 0.2.17 的清單開頭。符號目錄（`core/symbols`）在「標點」與「數學單位」分頁尾端補新符號與半形 `= + @ # $ % * \ | < >`，後面分頁的候選 ID 因此位移（只影響舊錄製檔重播）。中英混打下單獨一個符號鍵按 ↓ 先照原樣收進組字區再列同組符號（`openMixedSymbol`）；字母、數字、注音鍵與兩鍵以上的待定按鍵照舊。標點操作是微軟時，全形模式下有同組寫法的符號鍵沒在組字也留在組字區（`fullWidthSymbolComposes`）；全形數字與字母、新酷音參考、數字鍵盤照舊。
- 設定程式「我的詞彙」匯入（#402）：`platforms/settings/ui/vocab-text.js` 新增 `decode`，依 BOM 讀 UTF-16；每個音節都是四格（聲母、介音、韻母、聲調）時全形空白當補位，拿掉一聲的 ˉ、前置的 ˙ 移到最後，略過行尾的捷徑鍵。自己的匯出格式不變；`vocab_text_test.js` 用微軟注音「使用者造詞工具」實際匯出的內容。
- macOS（#403，GitHub PR #111 外部 PR，tasict）：安全輸入卡住時，前景 App 是 Chrome／Edge／Brave／Chromium 且版本第一段在 156–158（`SecureInputWatch.chromiumLeak`），提醒的第一步改成點那個視窗的網址列或關掉分頁；版本每次從 Info.plist 讀。
- Windows 狀態摘要（#401，GitHub #109 後續）：tsf.log 裡 0.2.17 起外殼記的「組字中的按鍵交給程式」計成 `key_released_to_host`，「沒有 context 可以結束組字」計進 `edit_failed`（`cmd/0c-update/tsf_apps.go`），可以跟同一個程式的 `engine_unavailable` 對照。只加診斷，行為不變。
- 內附中文字典與神經模型都沿用 0.2.17：字典 manifest `ca4b67c2…`，`data/dictionary.lock.json` 與 `models/pairing.lock.json` 不變。

## 0.2.17（2026-12-04，public-beta）

### 公開摘要

- Windows：組字中靈犀的引擎一時沒有回應（例如剛更新完正在重新啟動、電腦很忙）時，按的鍵會直接交給程式。以前程式自己刪掉組字區的字之後，下一個按鍵又把刪掉的字整段放回來（例如「測試test」用 Backspace 刪光，再按 1 變成「測試test1」）。現在這時會先把畫面上的組字照原樣留下、結束組字，刪掉的字不會再跑回來。
- Windows：組字區交給程式的標記改成跟微軟新注音一樣：已組好的詞各自一段、還沒打完的注音一個符號一段，並標出目前要選字的那個字。用舊式輸入介面的程式（例如 Excel）現在也收得到「候選內容變了」的通知、讀得到目前這一頁的候選字；程式說候選窗要自己畫時，靈犀就不再另外畫一個。在這類程式裡，目前要選字的那個字會跟微軟新注音一樣反白；記事本等其他程式看到的組字與候選窗外觀不變。
- macOS、Windows：設定程式「選字」頁多了「候選字大小」，可選標準、大、特大（約 32 點）。候選字、選字鍵、附註、頁碼和提示一起放大，直排、多排、橫排都適用；原本的大小就是「標準」，沒有改設定的人看到的不變。Linux 的候選窗字型請在 Fcitx5 或 IBus 自己的設定裡調。
- Linux：KDE Plasma Wayland 上用 Chrome（以 Wayland 模式執行）時，在網址列打字、按 Enter 送出組字後，Chrome 補上的推薦網址不會再被刪掉，再按一次 Enter 就開推薦的網址（以前只會搜尋打的字）。
- macOS：系統的背景項目服務（「登入項目與延伸功能」背後的服務）卡住時，靈犀每天一次檢查自動更新排程會跟著卡住，打到一半的字整段從 App 消失、下一個鍵變成英文。現在這項檢查改在背景做，服務再慢也不會擋住打字。
- macOS：已經因為上面這個問題卡住的 0.2.16（打的字都變成英文），以前更新會一直停在「請先完成組字，再完成更新」，要登出才換得掉。現在自動更新與手動安裝會先確認舊的輸入法程式真的沒有回應，結束它之後照常裝上新版，不必登出；卡住當下沒送出的那幾個字無法保留。輸入法程式有回應時照舊等你打完字才更新。同一情況下解除安裝也不會再等好幾分鐘；自動更新排程沒能取消時會說明之後怎麼清掉。
- macOS：「中英切換」頁多了「切換中英時在游標旁提示」（預設開啟）。關掉後，單按 Shift 或開關 Caps Lock 時游標旁不再跳出「中」「英」，選單列的圖示照常。
- 開「不打聲調也能選字」時，只打一個字的注音、不打聲調，第一個字改照這個字平常出現的次數排，連它在詞裡出現的次數一起算：ㄙㄚ 是「薩」（0.2.16 是「卅」）、ㄇㄧㄣ 是「民」（原本候選第一個是「敏」）、ㄓㄠ 是「照」。組字區顯示的字和按 ↓ 看到的第一個候選現在一定是同一個字：學過「號碼」之後單打 ㄏㄠ，組字區是「號」，第一個候選也是「號」（以前是「好」）。接著打下一個字、前面已經有字時，字的排法不變；有打聲調時組字區的字也跟以前一樣（候選的第一個見下一點）。
- 只打一個字的注音時，按 ↓ 看到的第一個候選一定是組字區上的那個字，有打聲調時也一樣：ㄧˋ 的組字區是「一」，第一個候選也是「一」（以前是「億」，按 ↓ 再按 Enter 會把畫面上的「一」換成「億」）。其他候選的順序不變。一次打兩個字以上時不變。
- 只打一個字的注音時，組字區上的字一定在按 ↓ 的候選裡。以前有 5 個注音（ㄊㄨ 的「突」、ㄉㄧㄝ 的「跌」、ㄈㄥˇ 的「諷」、ㄋㄧㄢ 的「拈」、ㄍㄚˇ 的「嘎」）組字區顯示的字按 Enter 送得出去，候選裡卻找不到。現在這個字排在候選第一個（這 5 個字的這個讀音也補進了字典）。
- 只打 ㄋㄚˇ 現在是「哪」（以前是「那」）。ㄋㄚˇ 後面接「邊、隻、部、間、首、輛、會」這幾個字時也變成「哪邊」「哪隻」「哪部」「哪會」（以前是「那邊」「那隻」）。用 ㄋㄚˋ 打的「那邊」「那是」「那時候」都不變。
- 選字的學習現在分得出字詞是用哪一種讀音打出來的。常打「都市」的人，打 ㄉㄡ ㄕˋ 仍然是「都是」；以前單獨送出過幾次「都市」之後，ㄉㄡ ㄕˋ 會變成「都市」（「都市」也可以用「都」的常用音 ㄉㄡ 打出來，學到的次數被算到那個讀音上）。反過來，用少用的讀音打出來、照預設送出的字，現在不必先手選一次也學得到。同一個詞同樣常用的幾種打法（例如「不會」的 ㄅㄨˋ 與 ㄅㄨˊ）照舊共用同一份學習。以前學到的內容照舊有效，不必重新學。這一版會把學習紀錄的檔案升級成新格式；之後如果退回舊版，舊版照常可以打字，但暫時不會使用、也不會更動學習紀錄，回到新版就恢復。
- 設定程式的「問題排解」頁多了「複製信箱」按鈕，按一下就把回報信箱複製起來，貼到自己的信箱寫信。
- 注音模式按反引號鍵（數字 1 左邊、Esc 下面那個鍵）開符號選單之後，再按一次就打出半形的反引號，寫 Markdown 不必切英文（跟 = 選單再按一次 = 打出等號一樣）。沒有組字時直接送出，組字中就插在游標的位置。只有「靈犀注音」的標點習慣是這樣；選了微軟新注音、新酷音、小麥注音習慣的照舊。
- 組字區裡的括號、引號改選其中一半時，另一半跟著換：「（今天）」在「（」上按 ↓ 選「【」，後面的「）」自動變成「】」；改後半時前半也跟著換。有好幾層時換的是配對的那一層。另一半已經送出、或兩半本來就不成對時不動。

### 原始碼套件

- 單獨一個音節（#374、#377、#379、#381）：沒打聲調、沒有前文的單一音節，句首的單字改照含詞內的字頻評分（`personal.Model.CharUnigrams`，`core/personal/charfreq.go`；詞庫的選用擴充 `lexicon.BySurface`、語言模型的 `core/lm/baseline.go`）。字頻表整個行程共用、只建一次，`0c-server` 載入後在背景呼叫 `PrepareCharFrequency`；只打聲母的簡拼照舊用單字詞頻。候選把組字區上的字排第一個（`shownFirst`，條件是單獨一個音節 `loneSyllable`，有打聲調也算）；組字區上的字不在這個音節的單字候選裡時，到同一個音節的其他聲調找它的單字詞條，當成跨音候選排第一個（`core/session/shown_reachable.go` 的 `shownReachable`）。打了聲調的單一音節，組字區的字照 0.2.16 解碼。`core/session` 的三份快照基準（plain、pinyin、xiaohe）重新產生。
- 學習紀錄（#375）：學到的計數帶讀音的分級（`core/personal/readings.go`），`user.json` 是格式 8（`personal.StoreFormat`）。讀音權重等於這個詞最大權重的讀音是最高一級，同級共用計數；用較低一級的讀音打出來的次數另外記，不算到最高一級上。沒打聲調的位置上，跟主讀音或通行音只差聲調的讀音照最高一級算（`toneOfMajor`）。舊格式照常讀入、下一次存檔寫成格式 8；0.2.16 以前的版本讀到格式 8 只照常輸入，不讀入也不寫回。
- 讀音資料（#380、#381）：`data/lexicon/chars.tsv` 補 5 個單字讀音（突 ㄊㄨ、跌 ㄉㄧㄝ、諷 ㄈㄥˇ、拈 ㄋㄧㄢ、嘎 ㄍㄚˇ，attested、不繼承到詞）；`words.tsv` 裡另有 ㄋㄚˋ 主讀音的「那…」ㄋㄚˇ 讀音 43 筆降級（39 筆 attested，那期、那站、那課、那集 common）；`reachability.tsv` 加 7 筆。`data/README.md` 記下人工調低等級的作法。
- 內附字典因此重建：manifest `ca4b67c2…`，`lexicon.bin` 與 `report.txt` 改變，`lm.bin` 與 `NOTICE.txt` 不變。英文子包同時換成 0.2.15 起 `0c-english -frequency` 編出的詞頻包（格式 2），多一個 `english/bigram.bin`，`scripts/release_dictionary.py` 的字典 lock 接受這個檔。`data/dictionary.lock.json` 與 `models/pairing.lock.json` 同步更新；神經選字與補標點模型的權重不變，照新字典重新配對，要連同 `0c-ime-models-0.2.17.tar.xz` 一起換。
- 符號（#386、#387，GitHub #101、#106）：`symbolMenuKey` 在 `` ` `` 開的符號選單再按一次 `` ` `` 插入半形 `` ` ``（只在標點習慣是靈犀注音時）；`selectLiteral` 替換一個全形成對符號時，`followBracketPair` 把還在組字區、仍然配對的另一半換成同一族（`core/session/symbols.go`）。
- 設定：`candidate-size`「候選字大小」（#396，`settings.json` 的 `candidate_size`：`standard`／`large`／`extra-large`，`settings.CandidateSizeSetting`、`CandidateFontSize` 18／24／32）只有 macOS、Windows 列出，`0c-server` 在 health／open 回報 `candidate_size` 與 `candidate_font_size`，外殼照字級對 18 的比例放大整個候選窗。`mode-switch-hint`「切換中英時在游標旁提示」（#388，GitHub #107，`mode_switch_hint`，預設開，`settings.ModeSwitchHintSetting`）只有 macOS 列出，health／open 回報 `mode_switch_hint`。兩項都不屬於輸入習慣風格，`user.json` 不受影響。設定程式「問題排解」頁多「複製信箱」按鈕。
- `0c-update set … -apply`（#378）：引擎還在啟動（已讀完設定、尚未開始監聽）時不再回報引擎沒有執行，改成等它起來再套用；`internal/userlock` 新增只探測、不接手個人資料鎖的 `Held`。
- Windows TSF（#400，GitHub #109）：引擎沒有回應、按鍵要交給程式之前，先照畫面結束組字，程式自己刪掉的字不會被下一個鍵整段寫回（`engine_lost_host_tests`）。組字的子句與顯示屬性比照微軟注音經系統相容層給 IMM32 程式的樣子（#394）：詞各自一個子句、未完成的注音一個符號一個子句，目標字是 `TF_ATTR_TARGET_CONVERTED`（`displayattr.rs` 多四種屬性、`guids.rs` 四個 GUID）；每個執行緒都開 `ITfCandidateListUIElement`，IMM32 程式收得到 `IMN_CHANGECANDIDATE`，宿主回 pbShow=FALSE 時不畫候選窗。DLL 發現自己是更新時被改名的 `0c_tsf.dll.old-*` 就在 tsf.log 記一行（`replaced.rs`），狀態摘要的 `shell.tsf_log.apps[].old_dll` 標出還在用舊 DLL 的程式（#392）。候選字大小經 `UiMessage.font_size` 傳給 `0c-ui`。
- macOS：`UpdateAgentMonitor.check()` 改在背景讀 `SMAppService.status` 與補註冊，主執行緒不等系統的背景項目服務（#391）。安裝與更新交接前，以 App 內附的 `0c --probe-input-method`（`Sources/ShellProbe.swift`）確認輸入法程式有沒有回應；連續沒有回應才結束它再安裝（`cmd/0c-update/shell_stuck_darwin.go`、`shell_stuck_mac.go`），有回應時照舊等組字結束；解除安裝不等卡住的排程查詢，並說明排程沒能取消時怎麼清（#393）。候選窗照字級放大（`Sources/CandidateSize.swift`），放不下時縮小格子而不折行。
- Linux Fcitx5（#389，GitHub PR #102 外部 PR，Kuwa Lee）：網址欄位（`CapabilityFlag::Url`）且應用程式畫著組字時，先送一次空組字再送出，KDE Plasma Wayland 上 Chrome 網址列補上的推薦網址不會被刪。合併後 `panel.h` 補上這個作法的副作用與涵蓋不到的情形。

## 0.2.16（2026-11-28，public-beta）

### 公開摘要

- 鍵盤排列多了「小鶴雙拼」：每個字固定打兩鍵，nihc 就是「你好」（zh、ch、sh 分別按 v、i、u）。配上「不打聲調也能選字」時，每打完兩鍵字就出來，按空白送出；想替某個字指定聲調，在它後面緊接著打 1–5（ni3hc 的「你」是三聲）。這時沒有中英混打，英文用 Shift 切換。
- 英文模式自動補字：打中文打到一半、單按 Shift 切到英文時，前面還沒送出的中文留著，接著打的英文現在也會出補字候選。例如打「我想用」再切英文打「progr」，按 Tab 就是「我想用program」，再按 Enter 一起送出。以前要先把中文送出、組字區只剩英文才會補字。游標移回組字中間打英文也一樣會補；空白、標點、數字照樣留在組字裡，不會把前面的中文先送出。
- Windows：在 Qt 寫的程式（例如 qBittorrent）裡打字，靈犀注音不會再讓那個程式打開它的無障礙功能。打開之後程式會一直多做一套無障礙處理到關掉為止，比較慢，也可能讓這類程式偶爾閃退的情況變多。
- 設定程式的「中英文之間自動加空格」改名為「自動加空格」，變成三選一：關閉、中英文之間、中英文與數字之間。選「中英文與數字之間」時，中文字和數字相連的地方也補一個半形空格，例如打「這是第2版」送出「這是第 2 版」、「有50%的人」送出「有 50% 的人」。數字要在組字裡打才補得到：還沒打中文就先切到英文打的數字，輸入法看不到，所以從頭打「2026年11月25日」送出的是「2026年 11 月 25 日」。另外，「我的片語」的內容現在照原樣送出，裡面的英文和數字都不補空格。原本開著這一項的人照舊是「中英文之間」。
- 設定程式可以搜尋：左邊最上面多了搜尋框（Ctrl＋F，Mac 是 ⌘F），打「半形」「簡體」「Shift」這類的字就列出相關的設定和目前的值，按 Enter 或點一下就跳到那一項並標出來；反灰不能改的設定也找得到，會寫明原因。找不到時會建議其他說法，並附上官網設定說明的連結。
- 設定程式每一項的說明縮成一句話；多選一的項目（鍵盤排列、標點寬度等）只顯示目前選的那個選項的提示。每一項後面多了「說明」連結，開官網的設定說明頁看例子與細節；「輸入習慣」「更新」「我的詞彙」三頁的頁首也各有一個。
- 中英混打：打得快時，「查」「在」「才」「產」這類字的韻母鍵（8、9、0）比聲母鍵早一步按到，前面是中文時不再變成數字加另一個字（以前「檢查」會變成「檢8持」、「我在」變成「我9字」），現在照你要的字出來。「第9次」「上午8時」這類真的在打數字的寫法照舊。要打「9字頭」這種數字後面接「字」的寫法時，打完數字先按 Enter 再打後面的字。
- 打中文打到一半，單按 Shift 切到英文接著打，前面還沒送出的中文現在也能按 ↓ 回頭改字：例如打了「我想打一段自」再切英文打「test」，按 ← 移到「自」前面按 ↓，就能選「字」，選完繼續打英文。以前在英文模式按 ↓ 會讓游標跑出組字區，要先切回中文才能選。沒有在組字時，英文模式的 ↓ 照舊交給程式（終端機的上一個指令、清單往下捲）。
- 開「不打聲調也能選字」時，只打一個字的注音、不打聲調，第一個字改成最常用的那個：ㄏㄠ 是「好」（以前是「號」），ㄧ 是「一」（以前候選第一個是「以」）。接著打下一個字、或前面已經有字時，照舊依前後文選字；有打聲調的不變。
- Windows：候選窗程式（0c-ui.exe）在更新換版、登出等結束的時候會當掉，在事件檢視器留下一筆應用程式錯誤；已修正。這只發生在它結束的那一刻，不影響打字。
- 單獨送出過的字不會再跑到它另一個少用讀音的第一個：例如單獨回過「喔」之後，單打 ㄨ 一聲會變成「喔」（應該是「烏」），開「不打聲調也能選字」時單打 ㄨㄛ 會變成「喔」（應該是「我」）；單獨回過「哈」之後單打 ㄎㄚ 會變成「哈」（應該是「咖」）。現在這些讀音照沒學過時的順序排。你親手用那個讀音選過的字照舊記得。

### 原始碼套件

- 小鶴雙拼（#370，GitHub #95 的需求、#96 外部 PR，bill-yu-tw）：`keyboard_layout` 多一個值 `xiaohe`（`layout.Xiaohe`、`core/layout/shuangpin.go`），兩鍵換成拼音後走漢語拼音的同一條路，詞庫、選字與學習不變；`layout.PinyinFamily` 取代 `== layout.Pinyin`。合併後補上：逐字轉換後緊接著的 1–5 替剛收成的字標聲調（`Session.spTone`、`toneShuangpin`），`jv qv xv yv` 同 `ju qu xu yu`，設定的選項提示與搜尋關鍵字，`shuangpin_golden_test.go` 的快照。`settings.json` 結構不變，舊版讀到照標準排列、存檔保留原值。
- 自動加空格（#365，GitHub #91 外部 PR，Kuwa Lee）：`spaceCJK(text, latin, digits)` 在同一次送出的文字裡，漢字與半形數字相連處補一個半形空格。合併後改成一個三選一的設定：`cjk-latin-space` 的值是 `off`／`on`／`all`，名稱改「自動加空格」；獨立的 `cjk-digit-space` 開關沒發布過，已拿掉。`settings.json` 維持兩個布林，`cjk_digit_space` 只在 `cjk_latin_space` 為 true 時成立，舊版讀到 `all` 照 `on` 打字並保留新欄位。緊跟在半形數字後面的 % 算數字的一部分；「我的片語」照原樣送出。
- 英文模式自動補字（#372）：有保留的中文組字時，字母也開始一個英文字（`englishCompositionKey`，沿用中英混打把英文字暫存在游標處的做法）；快照的 `english_pending` 只在組字只有這個英文字時為真。`0c-cli` 新增 `-english-autocomplete`。
- 英文模式組字中的 ↓（#369，GitHub #94）：`core/session` 拿掉英文模式 ↓ 的特例，組字中一律開候選，沒有組字時照舊交還應用程式；Windows 外殼的 `composing_wants` 不再分英文模式，`OnTestKeyDown` 就吃下。
- 解碼（#373）：單字、讀音權重不超過 0.1、不是自動修正的詞條，機率不超過沒學過這個字時的量（`core/decode/personal_mass.go` 的 `minorReading`）；沒打聲調的位置上，跟同一個字的主讀音或通行音只差聲調的次要讀音不套用這個上限。親手用該讀音選過的字、自訂詞彙與多字詞照舊。
- 聲調選填（#360）：一段組字只有一個沒打聲調的音節、又沒有前文時，句首只照詞頻評分（`core/session/untoned_lone.go` 的 `loneScorer`、`personal.Model.UnigramProb`）。
- 中英混打（#364）：緊接中文的數字鍵韻母比字母鍵聲母早一鍵時，比較照位置組字與「數字＋字」兩種讀法在前後文裡的機率（`lateLetterInitial`、`mixedFollowScore`、`mixedNumberScore`、`mixedLateLetterRatio`）；`core/` 以外沒有改動。
- 設定契約與設定程式（#362、#363）：`description` 一律一句話、上限 40 個全形字；契約新增選填的 `value_hints`（`{值: 提示}`）、`help_url`（`https://0c.biggo.com/guide/settings/#<鍵名>`）與 `keywords`（搜尋用）。設定程式側邊欄多搜尋框與結果頁（純前端，不多呼叫後端），每一項後面有「說明」連結、F1 開同一個網址；Rust 的 `open_url` 放行清單加上 `https://0c.biggo.com/guide/`。`internal/settings/help_test.go` 裡核對設定說明文件的測試，在原始碼樹沒有該文件時略過。
- Windows：焦點視窗是 Qt 5／6 的視窗類別時，欄位政策不查 MSAA（#367，GitHub #97）；`candidate::release_theme()` 在候選窗銷毀與 0c-ui 訊息迴圈結束後釋放 Direct2D 物件（#371，GitHub #98）。
- 手機 App 用的核心（桌面外殼不送這些請求，行為不變）：`literal` 請求把組字尾端換成字面文字、退格還原（`proto.Literal`）；引擎選項 `EnglishContext`；英文詞頻字典的格式 3 與 `english.Map`、`MapBigrams`（在 mmap 的唯讀位元組上直接查，`0c-english` 的輸出不變）；候選標示 `proto.CandidateReading`，Private／Pause 等請求重算候選標示時補上鄰鍵修正的標示（#361）。
- 測試工具（#366）：設定程式畫面測試的 Xvfb 加 `-noreset`，找視窗遇到 BadWindow 重查、只找這次啟動的行程（`platforms/settings/test/smoke.sh` 的 `app_windows`），以實際條件等待取代固定的 sleep。
- 內附中文字典與神經模型都沿用 0.2.13：字典 manifest `f2fa260f…`，`data/dictionary.lock.json` 與 `models/pairing.lock.json` 不變。

## 0.2.15（2026-11-26，public-beta）

### 公開摘要

- Linux：中文模式的狀態圖示從綠底的「注」改成「中」，跟 Windows 一樣；英文模式照舊是「英」。開「輸出簡體字」時顯示「简」。按 Shift 切換時的提示照鍵盤排列寫「靈犀（注音）」或「靈犀（拼音）」，在設定程式換了排列，回到原本的視窗就會顯示新的字。
- 組字後面出現灰色的補全時，游標在最後按 → 也能收下補全，跟 Tab 一樣。只收往後補的字；會改掉已經打好的字的建議（同音替換、拼字修正）仍然只有 Tab 能接受。新酷音、小麥注音的輸入習慣裡 Tab 另有用途，→ 也照舊不收補全。
- macOS：別的程式把「安全輸入」開著沒放掉時，靈犀注音會變灰、打字變成英文。現在靈犀注音發現這種情形持續半分鐘以上，會在螢幕上方跳一個小視窗，說明開啟時在用的是哪個 App（只是線索，不一定是它），以及怎麼恢復：先結束那個 App 再開，再來是密碼管理程式或瀏覽器的自動填密碼擴充功能，最後是鎖定後用密碼解鎖或登出。恢復之後視窗會自己關掉；同一個 App 只提醒一次。密碼欄打字、終端機的安全鍵盤輸入這些正常使用不會跳。
- macOS：組字中從選單或 ⌃⇧F11 切換「輸出簡體字」，在部分 App 裡會讓靈犀注音當掉，已修正。
- 設定程式的「更新」頁可以直接選更新方式：自動更新（建議）、下載後詢問、手動更新。輸入法選單也改成這三個名稱。「手動更新」現在也會在背景檢查，有新版時通知你，但不會自己下載，按「立即下載」、再按「立即安裝」才更新。原本選「手動檢查」的人更新後會開始收到新版通知；不想收到可以用「暫停更新 7 天」。
- 設定裡「將 = 放在第一項」的說明改清楚：開或關都可以連按兩下 = 輸入一個 =；想單按 = 就打出等號，請關閉 Emoji 選單。
- macOS：靈犀注音會問一次能不能傳送通知（在你用靈犀打字、停手的時候，出現在右上角，不會打斷打字）。按「允許」後，有新版本等通知會以橫幅跳出，不再只安靜放進通知中心；按「不允許」也沒關係，輸入法選單與設定程式照常顯示有新版本。
- macOS：更新換上新版後，會自動確認「靈犀注音」在輸入法選單裡還選得到；選不到（變灰、不見）時會自動重新登記一次。
- macOS：更新時新舊版一次換好，輸入法選單裡的「靈犀注音」不會在交接的一瞬間不見。這要由 0.2.15 以後的更新程式安裝才有效：從 0.2.14 升到 0.2.15 這一次還是舊的做法。
- Windows：大部分輸入法更新改成在你沒在用電腦時自動裝好，不再每次跳出系統管理員確認視窗；只有少數要改輸入法登記資料的更新，才會請你按一次確認。從 0.2.14 以前升上 0.2.15 這一次仍要確認一次。
- macOS：第一次安裝時系統只會問一次「允許」（以前要連續允許兩次），按下後選單列就有靈犀注音。系統比較慢、詢問晚一點才跳出來時也一樣，按下「允許」就能用，不必登出再登入。
- macOS：安裝或更新時，桌面上剛好有別的程式的系統詢問沒人回答，安裝不再卡住；「靈犀注音設定」入口之後會自動補上。
- 可以用漢語拼音打繁體：設定程式「鍵盤與符號」的「鍵盤排列」選「漢語拼音」。用法同新酷音的漢語拼音鍵盤配置：拼音後面按 1–4 標四聲、5 標輕聲、空白是一聲（ni3hao3 是「你好」），ü 打 v，xi'an 的 ' 分開音節。聲調也可以不打，沒打的字依前後文決定；開了「不打聲調也能選字」時，空白會把拼音換成字並直接送出，跟一般拼音輸入法一樣；想先看字再送出，按 ↓ 或方向鍵。詞庫、選字與學習都跟注音一樣。數字只在剛打的拼音後面是聲調，候選窗開著時照舊是選字，其他時候照常打數字。漢語拼音時不提供中英混打，英文請用 Shift 切換。拼音打簡體之後另外做。
- 剛進一個欄位、還沒有前文時，選字改得比較保守，短詞像「一次」「一下」照實際讀音打也比較常直接選對。
- 用英數模式打數字、再切回注音打量詞時，選字會知道前面是數字：「3 隻貓」「5 箱商品」不再常被打成「之」「香」。只記得「前一個字是數字」這件事，不記數字本身，也不存檔；換欄位、點到別處或按 Esc 清掉組字後就不算。Windows 更新前就開著的程式要關掉重開才有這個行為；Windows Terminal 和命令提示字元裡還沒有。
- 自動更新更不容易卡住：從這一版之後的更新起，新版本由新版自己的安裝程式安裝，目前的版本只負責核對下載的檔案；新的更新程式也要先通過自我檢查才會接手背景更新，沒通過就繼續用原本的。Windows 按「立即安裝」時，系統管理員確認的是新版的程式；暫存檔改放在靈犀注音自己的資料夾，不放系統暫存資料夾。
- 中英混打：英文字後面直接打「比」「對」「賺」這類用 1、2、5 鍵開頭的字，不再把數字留在英文後面（以前 apple 接「比」會變成「apple1以」，Google 接「賺」變成「google5萬」），現在是「apple比」「google賺」。ps4、win10 這類型號照舊。要打「TB2」接「無人機」這種型號後面直接接中文時，打完型號先按 Enter。
- 英文模式的自動補字和拼字修正改用依實際使用頻率排序的英文字典：常用字更容易排第一（例如打 hel 先出 help），打錯字更常修對，不打撇號也能補成縮寫（dont 按 Tab 變 don't），台灣常用的英文縮寫（ETF、CPI、XD）不再被當成打錯字。整個字打完按 Tab 會改成常見寫法：iphone 變 iPhone、monday 變 Monday；打 DeepS 補成 DeepSeek，不會把你打的大寫吃掉。一般英文字不會再被改成大寫（us、line 照小寫）；常用的專有名詞與縮寫照常見寫法補（taiwan 變 Taiwan、netflix 變 Netflix、dram 變 DRAM）。中英混打的中英判斷照舊，不會把 Dan、A股、T恤 這類切錯。

### 原始碼套件

- 九宮格自動切字（手機 App 用的核心，`Session.NineSegment`、引擎 `NineSegment`，預設關；桌面外殼不送這些請求）：音節格改成有向圖（`input.Lattice.Width`，一個音節佔 1–3 顆鍵），`decode.Search` 逐鍵增量解碼，proto 新增 `nine_segments`、`nine_readings`；宣告 `TextAnyLength` 的評分器以文字評分挑九宮格拼法；觸控鍵盤的鄰鍵、重按與對調合併弧（#335，`core/session/merge.go`）；`platforms/neural/qsel` 重用與上次呼叫共同前綴的 key／value（#336）。沒開自動切字時 `TestPlainLatticeGolden` 的每個快照與之前相同。
- 漢語拼音鍵盤（#324）：`keyboard_layout` 多一個值 `pinyin`（`layout.Pinyin`、`core/session/pinyin.go`），`settings.json` 結構不變，舊版讀到照標準排列、存檔保留原值；設定程式「鍵盤排列」多「漢語拼音」。開「不打聲調也能選字」時，空白把待定的拼音換成字並送出。
- 英文詞頻資料包（#358）：新增 `data/english/frequency/`（Funmula Co., Limited 編製的英文詞頻與詞對統計），`0c-english -frequency` 編出格式 2（`words.bin`、`bigram.bin`、`manifest.json`、`NOTICE.txt`，82,559 詞），`data/english/display.tsv` 補常見寫法，`technical.tsv` 加月份、星期等 37 詞。`build_release_data.py` 與三平台打包器改出格式 2：資料包已有格式 2 就驗證後沿用，沒有或是格式 1 就從 `data/english` 編譯；`bigram.bin` 在安裝器裡是選填，桌面還不載入。混打用 `Dictionary.Mixed()` 判斷英文，只來自語料的三字母以內短詞不認（`CorpusOnly`）；英文字後面的 1、2、5 鍵交給它開頭的中文音節（#359）。
- 神經選字（#337）：桌面沒有前文時讀音 3 個音節以內融合權重 0.5（`rerank.Options.ShortContextlessWeight`）；游標前是阿拉伯數字時只送一個位元 `rerank.Request.DigitBefore`（Fcitx5、IBus、macOS、Windows 外殼在組字開始時讀，快捷鍵、失焦與重設後清掉），不送數字本身。
- 補全（GitHub #90，外部 PR，KuwaLee）：→ 在最後也能接受混打的英文補全。
- 補全（#338，GitHub #86，外部 PR，KuwaLee）：游標在組字最後、有往後補的補全（`sug.Replace` 為空）、不在英文模式、沒有混打暫存與注音拼字修正、候選與符號選單沒開時，→ 呼叫 Tab 用的同一個 `accept()`；同音替換、拼字修正與神經次佳提示仍只有 Tab。審查修正：只接受這個按鍵請求開始時畫面上的那個補全（`Handle` 記下 `keySug`／`keySyls`，還有未打完的注音或九宮格待定的鍵時不記），聲調選填時 → 不會先收完最後一個音節再接受畫面上沒出現過的補全；只在 Tab 本來就接受補全的輸入習慣走這條（`tabAcceptsCompletion`，新酷音 segment、小麥注音 cycle 不走）。
- Linux（#357）：Fcitx5 與 IBus 中文模式顯示「中」、輸出簡體字時顯示「简」，切換提示照 open 回覆的 `keyboard_layout` 寫「注音」或「拼音」；IBus 在聚焦帶來新的鍵盤排列時以 UpdateProperty 送出。
- macOS：組字中切換「輸出簡體字」改走請求佇列（#347）；安全輸入被別的程式卡住時提醒一次（#349，`SecureInputMonitor`）；通知權限詢問一次（#350）；交接後檢查輸入來源、選不到時重新登記（#351，`0c --inspect-input-source`）；以 `renamex_np(RENAME_SWAP)` 原子交換 0c.app（#354）；第一次安裝只送父項的要求、模式預設跟著啟用（#348），「允許」晚出現時背景接著啟用；設定入口登記加時限（#353）。
- 更新：更新方式三選一（#340，`0c-update mode <auto|ask|manual> -json`、`features.update_mode`，設定程式「更新」頁的下拉選單）；新版套件的 0c-update 自己安裝、舊版只核對（#292）；新更新器先通過 `0c-update selftest -json` 才換上穩定副本（#293）；索引的版本規則與只換更新器的資產（#295）；Windows 註冊不變的外殼更新免 UAC（#294，`ZcRegistrationSpec`，以行程內註冊取代 regsvr32）。
- 設定程式：「將 = 放在第一項」的說明改寫（#344），行為不變。
- 內附中文字典與神經模型都沿用 0.2.13：字典 manifest `f2fa260f…`，`data/dictionary.lock.json` 與 `models/pairing.lock.json` 不變；英文詞頻資料包在打包時由原始碼編譯。

## 0.2.14（2026-11-22，public-beta）

### 公開摘要

- 開著「中英混打」或「英文模式自動補字」時，在欄位裡單獨打一串英文就按 Enter、Tab 或點別處送出（例如登入畫面的帳號、密碼），不再學起來，之後也不會出現在補字候選裡。macOS 的 LINE 等程式的密碼欄沒有告訴輸入法這是密碼欄，以前每天登入打一次，幾天後打開頭幾個字就會看到整串密碼。同一個詞出現在句子裡（跟中文一起打，或英文模式打完按空白接著打）照常學。
- 學到的英文字不想再看到時（例如以前學到的密碼），在它出現的地方按 Shift＋Delete（Mac 也可以按 Shift＋⌫）就會忘記，之後也不會再自動學回來：英文模式的補字候選、中英混打打到一半出現的 Tab 提示都可以，跟中文候選的用法一樣。「我的詞」裡加的英文詞照樣可以這樣刪除，內建的英文字不受影響。
- Windows：更新時如果防毒軟體剛好在掃描新版的檔案、暫時擋住改名（錯誤訊息是 Access is denied），更新程式會稍等再試，最多 10 秒，不再整個放棄、下次又從頭下載。0.2.14 之後的更新才用得到；從 0.2.13 升到 0.2.14 這一次，還是由舊版的更新程式安裝。
- 設定程式「更新」頁：下載、核對、安裝進行中只顯示進度列那一句，不再在狀態框和提示裡重複同一句話；按「檢查更新」後的提示只說檢查完成，結果看頁面。

### 原始碼套件

- 英文學習（#328）：整段組字只有一串英文、沒有中文時，送出這次不呼叫 `LearnEnglish`；英文模式只有按空白送出的字算確認，Enter、Tab、標點與 `commit` 請求送出的不算，用 ↓ 明確選回原按鍵照常學（`Session.contextualEnglish`）。新增英文建議的反悔鍵（`core/session/english_forget.go`）：英文模式補字候選、混打 Tab 提示與混打 ↓ 候選裡學到的英文詞按 Shift＋Delete／Shift＋⌫ 時 `Model.Forget`（tombstone），「我的詞」的英文詞則 `VocabRemove`；其他情況照舊換回 Delete／Backspace。macOS、Fcitx5、IBus 外殼不用改；Windows 外殼原本在英文模式一律不送新鍵名，改成英文單字有補字候選時 Shift＋Delete／Shift＋Backspace 送 `ShiftDelete`／`ShiftBackspace`，並在 TestKeyDown 就吃下、不先送出單字（`State::vocab_keys`、`keys::undo_vk`、`Snapshot::english_suggesting`）。`user.json` 格式不變。
- Windows 更新（#329，GitHub #77）：新增 `internal/robustio`，只在 Windows 上對 ACCESS_DENIED、SHARING_VIOLATION、LOCK_VIOLATION 重試改名與刪除（10 ms 起倍增、最長 250 ms、累計最多 10 秒），套用到 `InstallWindows` 的 stage 與 `.broken-` 改名、回復時還原 `user.json`／`vocab.json`、`PrepareCore`、收據（`internal/atomicfile`）與 `engine.json`（`internal/enginedir`）。
- 設定程式（#330，GitHub #79）：更新頁有進行中的作業時隱藏狀態框，只留進度列；「檢查更新」的提示只說檢查完成。Go 契約不變。
- 手機 App 用的核心（桌面外殼不送這些請求，行為不變）：觸控鍵盤漏按一鍵的讀音（#335，`SpatialOptions.Missed`，預設 0）；`platforms/neural/qsel/`，在 mmap 的 4-bit 權重上以 C 推論選字模型、不經 onnxruntime（#336，桌面不用，桌面建置不編譯它）；`TestPlainLatticeGolden` 與 `make test-arm64`，在 arm64 對照 amd64 的解碼結果（#325）。
- 內附字典與神經模型都沿用 0.2.13：字典 manifest `f2fa260f…`，`models/pairing.lock.json` 不變。

## 0.2.13（2026-11-19，public-beta）

### 公開摘要

- 沒開中英混打時，用聲調鍵打完一個字後馬上又按同一個聲調鍵（例如 cl33），不再多出一個數字（「好3」），只留下「好」。緊接著按空白照舊打出聲調符號；連按第三下才是數字。開著中英混打時照舊留下數字，因為「有3個」這類寫法的按鍵完全一樣。
- Linux（GNOME、IBus）：平板或帳篷這類觸控模式下，畫面與影片不再每 5 秒卡一下。
- 新設定「單按 Shift 的時限」（中英切換頁，在中英切換鍵下面）：按下 Shift 到放開要在多久之內才算單按、切換中英，可選 0.2 到 0.6 秒，預設照舊 0.3 秒。按得比較慢、常切換不成功時調長；打字時常不小心切到英文時調短。
- 設定程式：選了內建輸入習慣後，直接改被它固定的項目，會自動複製一份成為你自己的輸入習慣（例如「靈犀注音（自訂）」）並改好，不必再多按「複製成自訂並開啟」；之後可在「輸入習慣」切回原本的風格。
- 打到一半的注音（例如只打了 ㄕ）遇到切換輸入法（Caps Lock 或選單切到 ABC）、點到別處（包括在 Edge、Chrome 的網頁裡點輸入框外的地方）、換到別的視窗，或開著「Caps Lock 開著時直接打英文」時按下 Caps Lock，不再把 ㄕ 當成文字留在文件裡，只送出已經組好的字，跟單按 Shift 切英文一樣。要故意打注音符號，照舊按 Enter 送出。Linux 的 IBus 例外：前面已經有組好的字時，點到別處或切換輸入法仍會連 ㄕ 一起送出（IBus 只能整段送出組字）；只有 ㄕ 時不會留下。Windows 的 Edge、Chrome 例外：用觸控或手寫筆點、網頁自己把游標移走，或在網頁裡按 Tab 時，仍會連 ㄕ 一起留下。
- 新設定「記住我選的字詞」（選字頁，預設開啟）：關閉後照常選字，神經選字、依前文選字和已經學到的都照常使用，只是不再記下新的選擇、英文單字和最近用過的符號，打字不會再改動個人學習檔。「我的詞彙」照常可以加詞；要清掉已經學到的，用「我的詞彙」→「靈犀學到的」的「清除學習紀錄」。
- 單打一個注音時，常用字不再被常見字的罕用讀音擠到後面：例如 ㄇㄧˋ 第一個是「密」而不是「日」，ㄉㄧˋ 是「第」「地」而不是「的」，ㄉㄞˋ 是「帶」而不是「大」，ㄕㄨㄟˋ 是「稅」而不是「說」。這些罕用讀音仍在候選裡；「目的」「大夫」「參與」這類詞照常打得出來。

### 原始碼套件

- 字典（#320）：0c-compile 新增 `-attested-mass`（出貨字典 `3e-06`，`internal/compile/attested.go`），高頻字的可考讀音改由詞庫裡的多字詞佐證決定排序，沒有佐證時給固定低分；主讀音、通行音、多字詞讀音不變。`data/lexicon/words.tsv` 另加「總銷」。內附字典依公開來源與 0c-ime-data 的 bigram 輸入重建：`lexicon.bin`、`lm.bin`（只多「總銷」一個 unigram）與 `report.txt` 改變，`NOTICE.txt` 與英文子包不變，manifest 改為 `f2fa260f…`。模型權重不換，`models/pairing.lock.json` 依新字典重新配對（select manifest `7236647c…`、punct `ec2248dc…`）。
- 0c-compile：新增 `-curated-bigram` 與人工 bigram 檔 `data/lm/curated-bigram.tsv`，`scripts/build_release_data.py --curated-bigram` 可傳入；預設不用，出貨字典沒有使用。讀 bigram 時改以詞 id 保存詞對、以堆積選出 `-bigram-max` 筆，重建出貨字典的記憶體高峰由 7 GB 以上降到 4 GiB 以內，產物逐位元組不變。`-attested-mass` 為 0 時不寫進 manifest，舊版字典資料（例如 0c-ime-data data-20261101）以 `-attested-mass=0` 重建時，產物與舊工具逐位元組相同。
- 送出組字（#322）：外殼替使用者結束組字（失焦、切換輸入法、Caps Lock）時改走 `Session.commitComposed`，未打完的注音不送出。快照分段新增 `proto.Segment.Unfinished`；Fcitx5 把這段標成 `DontCommit`，IBus 在只剩這段時以 `IBUS_ENGINE_PREEDIT_CLEAR` 清掉；Windows TSF 在宿主自己終止組字（`OnCompositionTerminated`）時改送 `commit` 並改寫組字範圍，Chromium 的視窗另在組字期間掛本執行緒的滑鼠 hook（`platforms/windows/tsf/src/click.rs`），在網頁收到點擊前先送出。
- 聲調鍵（#321）：沒開混打時，聲調鍵剛完成一個音節、緊接著又按同一個聲調鍵，第二下不留數字；緊接的空白照舊是聲調符號，第三下才是數字。
- 設定：新設定 `shift-tap-ms`（#319，GitHub #76；`settings.json` 的 `shift_tap_ms`，200 到 600 毫秒，預設 300），health／open 的 `shift_tap_ms` 改讀設定。新設定 `personal-learning`（#297；`settings.json` 的 `personal_learning`，缺欄位即開啟），關閉時 `Engine.NoLearning`／`Session.NoLearning` 不再學習、不重寫 `user.json`，`user.json` 格式不變。設定程式改被內建風格鎖住的項目時直接複製成自訂風格再套用（#318，GitHub #75）。
- IBus（#317，GitHub #73）：`refreshMenu` 記住上次送給同一個 engine 的屬性，內容相同不再重送，engine 銷毀時丟掉紀錄。前半已隨 PR #73 併入 main。
- 解碼（#305、#307）：候選評分的右側前後文改用整句解碼同一組詞弧，長段不打聲調時列詞長不再比解碼慢一個數量級，結果不變。尾端前綴快取上限可設定（`Engine.PrefixCacheKeys`，桌面維持 4096），排序依據的先驗改變時重建。
- 觸控鍵盤用的核心功能：注音簡拼、九宮格、撤銷學習、相鄰鍵容錯、補全與聯想詞（`core/session` 的 `ninekey.go`、`spatial.go`、`completion.go`、`predict.go` 等）。這些只回應觸控外殼送的請求，桌面外殼不送，桌面的選字結果不變。

## 0.2.12（2026-11-16，public-beta）

### 公開摘要

- 神經選字換成新模型：用更多文字重新訓練，模型大小與打字速度不變，全聲調打字時整句全對的比例提高約 0.5 個百分點。用系統套件安裝、自己下載過模型的使用者，設定程式「模型」頁會提示重新下載（約 131 MB），下載完成前照常使用舊模型。
- 新設定「打錯注音時提示」（選字頁，預設開啟）：按了聲調，這個注音卻沒有字（例如 ㄅㄩˊ）時，不收這個聲調，注音留著讓你改；Windows 和 Mac 會發出提示音，Linux 會把注音標示出來。開了模糊音時近音有字就照常打出。只有一個注音符號時（例如「ㄟ你在哪裡」的 ㄟ、ㄅ＋空白）照舊直接留下，不提示；要故意打 ㄏㄟˊ 這類注音，在同一個地方馬上再按一次同一個聲調就會留下。中英混打和不打聲調時不作用。
- 設定程式「我的詞彙」的「靈犀學到的」新增「清除學習紀錄」：按下並確認後，選字回到剛安裝時的樣子，不必結束輸入法；你加的詞與片語不受影響。
- 符號選單（數字 1 左邊的鍵）分成標點、括號引號、數學、箭頭、圖形、編號、注音幾頁，按 Tab／Shift＋Tab 換頁；用過的符號會出現在第一頁「最近」。組字中游標停在符號上按 ↑，會直接開在那個符號的分頁，選了就換掉。
- 「Shift＋符號打半形」改成「標點寬度」三選一：全形標點（預設）、Shift＋符號打半形、所有符號鍵打半形。選「所有符號鍵打半形」時，每個符號鍵都打鍵帽上的半形字元，Shift＋- 就是底線，全形標點改用 Ctrl＋符號或 ↓。
- 中英混打：在句首選過一次原樣注音（例如「之」換成 ㄓ）之後，每段開頭打 5 加空白都只出 ㄓ、也選不回「之」。現在句首本來就會出字的鍵不再記成習慣，已經記下的也不再套用，更新後直接回到「之」；在其他中文後面選過的注音照樣記得。
- 中英混打開著神經選字時，在候選裡把字換成注音或原按鍵，前面被神經選字改過的字（例如「窩」）不再變回原本的首選（「我」）。
- 組字中按 Backspace 改成從畫面上最後一個注音往前刪：不照聲母、介音、韻母的順序打時（例如 ㄨ ㄢ ㄓ，畫面是 ㄓㄨㄢ），第一下刪的是 ㄢ，不再是最後按的 ㄓ。照順序打的人沒有差別。
- 設定程式：中英混打開著時，「空白鍵選字」會顯示停用並說明原因（混打時空白一律是空格，選字按 ↓），並可直接跳到中英混打的設定。
- Windows：在 Notepad++、LINE 這類程式裡，組字中單按 Ctrl 或 Ctrl＋滾輪縮放不再把字送出；按 Ctrl＋S 這類快捷鍵時，組字會先進文件再執行快捷鍵，存檔存得到最後打的字。
- Windows：開始功能表的「靈犀注音設定」捷徑、自動更新與登入排程、通知按鈕都不再經過隱藏的主控台視窗啟動，避免被防毒或端點防護誤判成惡意程式；刪掉的捷徑不會再自己長回來，解除安裝後也不會留下排程。由舊版自動更新上來的，捷徑馬上改好，排程與通知按鈕在下一次更新後才換成新的方式。
- Windows：自動更新更可靠。更新程式保留上一版當備援，新版更新程式連續失敗時自動改用上一版，避免某一版出問題後就再也更新不了。
- Mac：用 Parsec 這類遠端桌面連進來時，單按 Shift 可以切換中英了（遠端單按 Caps Lock 也一樣）。
- Mac：在 Word、PowerPoint、Excel 與終端機裡，沒在打字時按數字 1 左邊的鍵開的符號表（或 = 開的 Emoji 選單），可以用方向鍵、Esc、Enter 操作，不再被 App 拿去移動游標。
- Linux：裝完立刻解除安裝不再失敗；錯誤訊息改成「解除安裝失敗」，不再寫成「安裝失敗」。

### 原始碼套件

- 選字模型（#281）：`models/models.lock.json` 的 select 改為 d512-cv2-20261111（Hugging Face `Funmula/0c-sequence-d512` revision `3533e34e`，`model.onnx` `4a80caf1…`，130,723,137 bytes）；結構同為 D512／8 層，`vocab.json` 不變，補標點不換。套件是 `zuin-sequence-runtime-v2`（manifest 的 `tone_policy`），`platforms/neural/runtime/sequence_runtime.py` 同時收 v1 與 v2，桌面的未知聲調維持關閉。內附字典沒換，manifest 仍是 `4e4c4cdf…`；`models/pairing.lock.json` 依新的 models.lock（`84f51950…`）重新配對，select 的 manifest 為 `abe80086…`，punct 照舊 `3b3d77b7…`。`models/equivalent.json` 拿掉 select 的舊對照。
- 模型下載（#306）：`0c-update models status -json` 的 `download_size` 改成這次實際要下載的位元組，另加 `total_size` 與 `downloads`；只換選字模型時，設定程式「模型」頁說明下載完成前照常使用目前的模型，進度與磁碟空間檢查只算要下載的檔案。
- 打錯注音時提示（#300，GitHub #68）：新設定 `zhuyin-error-hint`（預設開）。原本要原樣留下的音節，讀音本身沒有字、不是詞頭、接不上前面的字、也沒有近音時，不收聲調，注音停在暫存，快照帶 `bell`；只有一個符號的注音照舊原樣留下，在同一處再按同一個聲調也照舊留下。Windows 呼叫 `MessageBeep`、macOS 呼叫 `NSBeep`，Fcitx5 反白、IBus 以紅底標示停住的注音。
- 清除學習紀錄（#301）：新指令 `0c-update personal reset`。引擎在跑時以 IPC `reset_personal` 清空並立刻寫回 `user.json`（不重啟）；沒在跑時在寫入者鎖內刪檔；升級前的個人詞庫備份一併刪除，`vocab.json` 保留。設定程式依 `features.personal_reset` 在「我的詞彙」→「靈犀學到的」底下顯示卡片。
- 符號選單分頁（#290）：新增 `core/symbols`，每個符號只在一頁，Tab／Shift＋Tab 換頁，第一頁是最近用過的符號。**`user.json` 的 StoreFormat 升為 7**（`SymbolRecent`、`SymbolStats`）；0.2.11 以前讀到新格式時照常輸入、不讀入也不寫回。
- 標點寬度（#282）：`shift-symbol-halfwidth` 加第三個值 `all`（存成 `shift_symbol_halfwidth: true` 與 `all_symbols_halfwidth: true`，舊版讀成 on）：符號鍵打鍵帽上的半形字元，↓ 第二項是全形，Ctrl＋標點固定開。
- 中英混打（#296、#303）：原樣音節自己有字時，↓ 在各聲調後列出這個讀音的字；句首本來就出字的鍵（5␣ 之、t␣ 吃）選原樣注音時不再記成習慣，`user.json` 裡已有的這類紀錄在句首不套用。開神經選字時把字換成原樣注音或原按鍵，其他字照畫面保留，不再重新解碼。
- 注音（#309，GitHub #70）：`zhuyin.Composer.Backspace` 照畫面順序退（韻母 → 介音 → 聲母），不再照輸入順序；許氏鍵盤照舊。
- 設定程式（#288）：中英混打作用中時 `space-selects` 顯示停用（`disabled_by: mixed-input`），設定檔的值不動。
- Windows（#284、#289）：排程與 `zc-update:` 協定改由新的 GUI 啟動器 `cmd/0c-updatew` 執行，不再經過 `conhost --headless`；通知與開始功能表捷徑在程式內建立，不再用編碼過的 PowerShell；排程以 ITaskService 管理，定義相同時不重寫。更新時保留上一版 `bin\0c-update.prev.exe`，穩定副本連續三次失敗時啟動器改跑上一版；`0c-update` 預期中的暫時失敗回 75，並送出帶版本的 User-Agent。
- Windows（GitHub #66、PR #69）：IMM32 程式經相容層時，組字中單按 Ctrl 不送出；快捷鍵時先送出組字，再在文字之後重排按鍵。這部分已隨 PR #69 併入 main。
- macOS（#308，GitHub #71）：遠端桌面注入、鍵碼為 0 的修飾鍵改從旗標推回 Shift／Caps Lock。（#283）候選窗開著而沒有組字時放一個佔位的 marked text，讓 Office 與終端機把方向鍵、Esc、Enter 交給輸入法。
- Linux（#280）：解除安裝前等剛啟動的引擎就緒（最多 5 秒）；`install.py` 的錯誤訊息依動作區分。
- `scripts/source_release.py`：選字模型套件接受 `zuin-sequence-runtime-v2`，0.2.11 以前的 v1 套件照舊可驗證。
- `scripts/fetch_assets.py`：下載完成後先關閉暫存檔再搬到目的地，Windows 上不再出現 WinError 32。`platforms/neural/README.md` 與 `platforms/windows/README.md` 說明 Windows 的 `neural/` 要在 Linux 上以 `scripts/prepare_neural.py --platform windows-amd64` 準備。

## 0.2.11（2026-11-11，public-beta）

### 公開摘要

- 中英混打：打字快、按鍵順序顛倒而被組成中文的字（例如 i16 變成「博」、k27 變成「的」），在字上按 ↓，第二個就是原本打的按鍵，不必再翻好幾頁找。
- 中英混打：型號、代號後面直接接著打中文，會在型號後面切開，例如「PS5的」「HDR400的」「m2成」「DDR5都」，不再整串變成英數。win10、java8、i9 這類常見型號按空白會照原樣送出，不再變成「win班」；2k 按空白也照原樣，不會變成冷僻字。
- 打 ㄧㄡˇ 時，候選不再出現「那」。教育部辭典沒有這個讀音，「那」原本的讀音都照常能打。
- 設定程式：被內建輸入習慣固定住的開關，點下去會說明原因，並提供「複製成自訂並開啟」，不再按了沒反應。
- Windows：用 Shift＋空白切到全形後，@ # $ % + 等符號和數字鍵盤也會打出全形；英文全形模式按數字鍵盤不再一次出現好幾個數字。
- Linux：直接執行套件裡的 install.py 安裝時，也會建立「靈犀注音設定」選單項目和自動更新排程；KDE 第一次安裝後不必重新登入，就能在應用程式啟動器搜尋到設定程式並看到圖示。

### 原始碼套件

- 中英混打（`core/session/mixed.go`）：按鍵不照聲母、介音、韻母順序而照位置組出的字（i16 博、k27 的、u2/4 定、9j4 外），↓ 第二項改為原按鍵（`positionalKeysIn`，#274），第一候選不變；新增 `mixed_keys_first_page_test.go`。
- 中英混打英數型號（#249）：新增 `core/english/alnum.tsv`（141 筆，每筆有出處，由 `core/english/alnum.go` 以 go:embed 讀入，格式錯誤是測試失敗），取代程式裡的 `literalTokens`／`keysSecondTokens`。清單內的詞接空白照字面（win10、java8、i9），後面只接數字鍵且組成常用字時從詞後切開（`mixedAfterKnownAlnum`：DDR5都、Q3至少）；英文字母接數字後面緊接著打的注音從數字後面切開（`mixedAfterAlnum`：HDR400的、m2成、PS5賺），數字鍵開頭的字 ↓ 第二是原按鍵（`digitAfterAlnumKeys`）；字母與數字混打的按鍵按空白只組得出罕用字時照原按鍵送出（`rareAlnumSpace`：2k、32k）。新增 `mixed_alnum_known_test.go`、`mixed_alnum_split_test.go`。
- 資料（#223）：`data/lexicon/chars.tsv` 拿掉「那 ㄧㄡˇ」（只有 cns11643 收），記入 `rejected.tsv`。內附字典以 `scripts/build_release_data.py` 重建：`lexicon.bin`、`report.txt` 與 manifest 改變，`lm.bin`、`NOTICE.txt` 與英文子包不變；`data/dictionary.lock.json` 與 `models/pairing.lock.json` 改為 manifest `4e4c4cdf…`。模型權重、token 順序與推論設定不變，只重新配對新字典。
- 設定程式（#275）：被內建輸入習慣固定住的開關仍顯示停用但按得到，按下後在那一列說明原因並提供「複製成自訂並開啟」（`platforms/settings/ui/app.js`、`input-styles.js`）。
- Windows（#278）：沒組字時的按鍵預檢在全形時改看引擎 health 的 `idle_keys_full_width`（`Engine.IdleKeysFullWidth`），`@ # $ % * + = |` 交給引擎打全形；數字鍵盤在全形時交給引擎（`full_width_keypad`），半形照舊交還；英文全形修正數字鍵盤一鍵送出三次。舊引擎沒有這一項時照舊。新增 `core/engine/full_width_idle_test.go`。
- Linux（#276，GitHub #63）：直接執行 `install.py install` 時（不是由 0c-update 執行，沒有 `ZC_UPDATER`），裝完呼叫新的內部指令 `0c-update after-install`，跟一行安裝一樣建立自動更新排程、引擎服務與「靈犀注音設定」選單項目；裝到別的 `--home` 或設了 `ZC_NO_SCHEDULE` 時不做。建立設定程式選單項目時送 KIconLoader `iconChanged`，KDE 第一次安裝後啟動器就看得到圖示。`platforms/linux-fcitx5/test/desktop_test.py` 以 `ZC_NO_SCHEDULE` 安裝。

## 0.2.10（2026-11-07，public-beta）

### 公開摘要

- 中英混打：打字快、聲母比韻母晚一鍵時（「的」打成 k27、「這」k54、「不」j14、「到」l24），在句首、空白、標點後或剛送出一段之後也照按鍵位置組成中文，後面接著打的字也正常出中文，不再整串變成英數。少數型號簡寫（例如句首的 i16）可能先變成中文，要打原本的英數可以切換到英文模式。
- 中英混打：593（窄）、03（俺）、5.6（軸）這類用數字鍵打的常用字，不再因為學了很多別的字而變回數字。
- 新設定「中英文之間自動加空格」（鍵盤與符號頁，預設關閉）：送出時在中文字和英文字母相連的地方補一個半形空格，例如「今天用VS Code寫Python」送出「今天用 VS Code 寫 Python」。已有空格、標點和數字旁不補，只處理同一次送出的文字。
- 「標點操作」選微軟參考並開著「Shift＋符號打半形」時，Shift＋, . ' / 照舊打出半形的小於、大於、雙引號和問號，不再變成逗號、句點、分號和問號。
- Mac：ChatGPT 網頁的 ⌘K 搜尋框、Claude 桌面版的搜尋框這類一打字就把組字結束掉的欄位，不再打出一串注音符號；靈犀會自動改在候選視窗裡組字，打完才送進去。其他欄位照舊在文字框裡組字。
- Mac：設定程式匯出的狀態檔會記錄輸入法收到按鍵、睡眠喚醒的次數與時間，以及系統的「安全輸入」是否開著（不記打字內容），喚醒後打不出中文時比較好查。
- Linux（IBus）：在 VS Code 的終端機裡快速打字按 Enter 送出時，同一段字不再出現兩次。
- 設定程式：背景更新或切回視窗時，畫面不再跳回頁頂。

### 原始碼套件

- 新設定 `cjk-latin-space`（`settings.json` 的 `cjk_latin_space`，預設關閉，#58）：`core/session/cjk_latin_space.go` 在同一次送出的字串裡，漢字與 ASCII 字母相連處補一個半形空格；私密欄位不補，學習、前文與神經前文仍用原文。設定檔 schema 與個人詞庫格式不變。
- 中英混打（`core/session/mixed.go`）：新增 `lateDigitInitial`，兩鍵、數字鍵聲母晚一鍵、接聲調鍵而組成常用字時，不論前文都照位置組字；`reversedTone` 讓照字面留下的反序兩鍵接聲調之後，後面的注音照常切開組字。#55 的系統字典機率下限也用在 `lateDigitInitial`。新增 `mixed_late_initial_test.go`。
- 「Shift＋符號打半形」與微軟參考風格（#57）：微軟參考本來就打半形的 `"` `<` `>` `?` 不再被設定蓋過（`microsoftRawPunctuation`），`engine.IdleKeys` 不再看這個設定。
- macOS：新增 `platforms/macos/Sources/FloatingComposition.swift`，App 在組字中途自己結束組字的欄位改在候選面板組字，只送一個字時指定插在目前游標；`ShellStats.swift` 寫 `input-method-stats.json`（按鍵、啟用、睡眠喚醒與浮動次數，不含打字內容）。`0c-update status -json -diagnostics` 新增 `shell.input_method_stats` 與 `shell.secure_input`（`cmd/0c-update/input_method_stats.go`、`secure_input_mac.go`）。新增 `platforms/macos/Tests/Floating`。
- 設定程式（接 PR #53）：重建控制項後先還原捲動位置再還原焦點，WebKitGTK 與 WKWebView 點過單選後也不再跳回頁頂。`platforms/settings/test/scroll_position_test.py` 改在 Chromium 與 Playwright WebKit 都跑並加單選情境；新增 `platforms/settings/test/scroll.sh`，在 smoke 容器裡以真的 0c-settings 檢查（`--only scroll`）。
- 字典與配對模型沿用 0.2.5。

## 0.2.9（2026-11-05，public-beta）

### 公開摘要

- 我的詞彙可以匯出成文字檔，到另一台電腦的設定程式匯入，讀音和片語一起帶過去；匯入只會新增，不會刪掉或蓋掉原本的詞。
- 新設定「Shift＋符號打半形」（鍵盤與符號頁，預設關閉）：打開後注音模式的 Shift＋符號打半形，Shift＋, 是 ,、Shift＋. 是 .，? : ; ! ( ) 也都是半形；要全形時按 ↓，或用 Ctrl＋標點。沒有半形的『』……——改打按鍵上的 { } ^ 與底線。
- 中英混打：介音晚一鍵打的也照位置組字，20u4 是電、0u3 是演、9j4 是外、u2/4 是定；句首的 u1,6、u2,6 是別、跌。少數數字後面接英文的寫法可能先變成中文，在字上按 ↓ 就能換回原本的按鍵。
- 選字更快：開著神經選字時，每打一鍵的處理時間少了將近一半，長句子打起來更順。
- Windows：沒有安裝 Visual C++ 可轉散發套件的電腦也能安裝，不再在註冊那一步失敗。
- Windows：舊版的檔案被防毒軟體或其他程式改過時，更新不再一直失敗。這個問題在 0.2.8 以前的更新程式裡，所以這次如果自動更新仍失敗，請下載新版安裝程式重新安裝，個人資料會保留。
- Windows：電腦上只有靈犀注音一個中文輸入法時，部分較舊的程式新開視窗也能直接打中文。
- Windows：在較舊的程式的文字框裡，組字中按 Ctrl＋S、Ctrl＋A、Ctrl＋Home 等快捷鍵，會先送出組字再作用，存檔不會漏掉最後打的字；英文模式自動補字的空白和標點也不再跑到單字前面。
- Windows：「Caps Lock 英文字母：預設小寫」在沒有文字游標的程式視窗裡也照設定打小寫。
- Windows：設定程式匯出的狀態檔會列出最近在哪些程式裡用過輸入法（只有程式名稱），回報問題時比較好查。

### 原始碼套件

- 新設定 `shift-symbol-halfwidth`（`settings.json` 的 `shift_symbol_halfwidth`，預設關閉，#50）：注音模式的 Shift＋符號鍵打原本全形標點的半形版本，`idle_keys` 跟著調整；設定檔 schema 仍為 2，個人詞庫格式仍為 6。
- 設定程式「我的詞彙」新增匯出／匯入：`platforms/settings/ui/vocab-text.js` 處理文字檔格式（`[我加的詞]`、`[我的片語]`），Rust 的 `export_vocab` 寫到下載資料夾；匯入只新增，每 500 筆一批。
- 按鍵熱路徑效能（PR #51，Oliver Yu）：段級重排快取、`correctionIndex`、`massScale` 跨搜尋保留（上限 16,384 筆）、補全建議沿用。合併後補了段級快取的命中修正與同鍵手選蓋掉已存更正；`rerank_golden_test.go` 與 `testdata/transcripts/rerank-fuzz.golden.txt` 改成 `rerank_caches_test.go`，每個 seed 開關快取各跑一次比對。
- Windows：x64 的 `0c_tsf.dll` 與 `0c-ui.exe` 也以 `+crt-static` 建置（新增 `platforms/windows/.cargo/config.toml`，x64 與 i686 都是），`scripts/package_windows.py` 檢查 PE 匯入表，有可轉散發套件 DLL 就中止。
- Windows：TSF 啟用時把 `GUID_COMPARTMENT_KEYBOARD_OPENCLOSE` 設成開；IMM32 context 裡英文補字與空白、標點的先後，以及組字中 Ctrl 組合鍵先送出組字；`service::imm32_order_tests` 以假的相容層宿主測試。安裝時被取代的舊版有檔案不符收據不再擋安裝。
- `0c-update status -json -diagnostics` 新增 `shell.tsf_log`（`cmd/0c-update/tsf_apps.go`）：從 tsf.log 整理最近 7 天、最多 30 個程式的執行檔名稱與欄位判定次數。
- 字典與配對模型沿用 0.2.5。

## 0.2.8（2026-11-01，public-beta）

### 公開摘要

- Windows：更新裝好就完成，不必登出。按通知或選單的「立即安裝」後，新版馬上接手：之後開啟的程式直接使用新版，已經開著的照常能打字，重新開啟才換成新版。正在組字時會等你打完、閒置時才換。從 0.2.7 更新的這一次，最後一則通知還會寫「重新登入後生效」，那是舊版發的，不用理會；原本一直顯示「重新登入後生效」的人，更新到這一版後也會自己恢復。
- Windows：輸入指示器選單的「設定…」「我的詞彙…」開出來的視窗會到最前面，不再躲在目前的程式後面；更新後也不必先打一個字才開得出來。選單第一列的版本號，更新後會馬上顯示新版。
- Windows、Mac 選單與設定程式的「自動更新」改叫「更新方式：自動（建議）／下載後詢問／手動檢查」，原本的選擇不變。Windows 的說明也照實寫：只換引擎、字典或模型的更新會在背景完成，換輸入法本身的更新要確認系統管理員權限。
- Windows：Edge、Chrome、ChatGPT、Codex 等程式裡的英文模式自動補字恢復正常，按 Enter 不會直接把訊息送出。
- Windows：《二之國：交錯世界》切到中文後按第一個注音鍵就閃退的問題修好了。
- 中英混打：英文後面直接接注音會接上中文，OK嗎、ok嗎、GCP吧、Mac版安裝都打得出來；u2、ps4、3nm、4k、x86 這類寫法照原樣留下，70億的「億」會組成中文。少數英文加數字的型號可能先變成中文，在那個字上按 ↓ 就能換回原本的按鍵。
- 中英混打：要打「我ㄉ天」這種單獨的注音時，第一次會先出現「我2 天」；在 2 上按 ↓ 選 ㄉ，連後面的空白一起換掉，之後在同一個字後面就直接出 ㄉ。要換回來，在 ㄉ 上按 ↓ 選原本的按鍵。
- 選字：常選的詞在沒看過的前後文也會優先出現，例如每天打「程式」，不必在每個句子裡各選一次。不用設定。
- 英文模式自動補字：「我的詞彙」裡的英文詞排在最前面，大小寫不拘；許氏、倚天等鍵盤和沒開中英混打時也能學常用英文。補字預設關閉；打開後，打過的英文會被記下來學習，沒有標記為私密欄位的地方（例如終端機的密碼提示）打的字也可能留下一筆。
- Linux：家目錄裡的 .local 或 .config 是只有自己能改的目錄連結時，安裝與自動更新不再失敗。

### 原始碼套件

- Windows 外殼更新不必登出：完成條件改成收據與執行中引擎都是這一版（`ShellWithoutRelogin`），舊引擎還在時留在 `pending`（`engine_busy`、`waiting_idle`、`engine_handover_failed`），閒置時交接並核對。0.2.7 留下的 `needs_relogin` 由新版更新器清掉。
- 個人詞庫格式升到 6（`Confirmed`、`ZhuyinKeys`），設定檔 schema 仍為 2。舊檔開啟時由仍在的修正紀錄帶入；回復到舊版時，舊版讀不了新格式，照常輸入但不存檔，可用 `0c-update rollback -restore-user`。
- 新增 `0c-personal-sim`，量測學到的個人資料對之後文字的影響。
- 系統安裝：Fcitx5 建置帶入發行版的 `CPPFLAGS`、`LDFLAGS`；新增 `0c-update(1)`、`0c-mcp(1)` man page，`0c-update` 以相對連結放進 `BINDIR`；`make install` 不寫入建置目錄；main package 固定 `//go:debug default=go1.26`，讓 GOPATH 模式建置保留 `net/http` 的方法路由；沒有設定程式時不提醒下載模型；root 建置時略過只看擁有者的測試。
- `scripts/package_macos.py --arch amd64`、`scripts/prepare_neural.py --platform macos-amd64` 建置 Intel Mac 套件；onnxruntime 1.30.0 沒有 Intel Mac 版，Intel 版改用 1.23.2 與 CPython 3.13.15。
- 字典與配對模型沿用 0.2.5。

## 0.2.7（2026-10-28，public-beta）

### 公開摘要

- 中英混打：成對的括號跟著左括號用同一種寬度，打「網域名稱系統(DNS)」會得到「網域名稱系統（DNS）」，英文裡的「DNS(我)」則兩邊都是半形；猜錯時按 ↓ 可換成另一種寬度。
- 注音模式新增 Ctrl＋Shift＋; 打「：」、Ctrl＋Shift＋9 打「（」、Ctrl＋Shift＋0 打「）」，跟其他 Ctrl＋標點共用同一個設定。Windows 預設把 Ctrl＋Shift＋0 留給系統切換輸入法，這一鍵在 Windows 上打不出「）」。
- 輸入習慣：自訂風格改成逐條判斷能不能跟中英混打、英文補全、不打聲調並用，例如靈犀風格只把標點操作改成微軟參考時，中英混打仍可開啟；停用時會寫出是哪一條規則造成的。Shift＋英文字母新增「打小寫」。
- 英文模式自動補字：按 Enter 只送出那個單字，不會再多送一個 Enter，在終端機裡不會直接執行指令。
- 組字中按 J／K 換字，一次跳一個詞，開出來的範圍跟在該位置按 ↓ 一樣。
- 中英混打：照按鍵原樣留下的字（例如 u1,6）按 ↓，候選裡會有這組按鍵完整讀音的字（別、疊）。
- 開著模糊音時，打錯一個查不到字的音節，後面的字仍照常組成中文，不再整串留成注音。
- Mac：關掉 Caps Lock 後回到開啟前的中英模式（原本英文就回英文）；提示顯示的是實際的模式。
- Mac：全新帳號第一次用安裝檔安裝後，按了「允許」也沒加入「靈犀注音」的問題已修正。第一次安裝時系統會連續問兩次，兩次都按「允許」就能直接使用；當下沒按的話，重新登入後會再問一次。
- Windows：多排、橫排候選窗不再被「近音」說明撐寬，說明改成小字放在候選字下方。
- Windows：在沒有文字游標的繪圖畫布（例如 Photoshop）裡，英文模式的單鍵快捷鍵直接交給程式，不再跳出選字視窗；全螢幕遊戲時隱藏候選窗，避免遊戲被切出全螢幕。
- Linux：Linux Mint Cinnamon 等不是由 systemd 啟動 IBus 的 X11 桌面，安裝後也切得到靈犀注音；已經裝了 0.2.6 的使用者，自動更新後重新登入一次即可。
- Linux 系統安裝：新使用者也能在設定程式切換、複製輸入習慣。
- Mac：提供 Intel Mac 版（macOS 13 以上），一樣是簽章並經 Apple 公證的安裝檔，也能用一行安裝；神經選字在 Intel Mac 上同樣可用。

### 原始碼套件

- 引擎 open 回覆新增 `ctrl_punctuation_keys`（外殼只送列出的 Ctrl＋Shift 標點鍵）與 `caps_lock_request`（macOS 改由引擎處理 Caps Lock）；舊外殼與新引擎、新外殼與舊引擎都照舊相容。
- 輸入習慣的相容判斷改為逐條規則，`style-shift-letter` 新增 `lower`；設定檔 schema 仍為 2，個人詞庫格式仍為 5。
- `0c-cli` 新增 `-ctrl-punctuation`、`-candidate-cursor before|after`。
- `0c-ibus` 在非 systemd 啟動 IBus 的 X11 工作階段寫入 `~/.xsessionrc` 並登記 Cinnamon 輸入來源；套件管理員模式允許 `0c-update profile`。
- 字典與配對模型沿用 0.2.5。

## 0.2.6（2026-10-26，public-beta）

### 公開摘要

- 新增「輸入習慣」：可選靈犀、微軟新注音、新酷音、小麥注音與 macOS 預設的常用操作風格。內建風格固定，複製成自訂後可微調；升級前的設定保留為「我的原有設定」，仍可直接修改。參考風格目前限標準注音排列，不相容的功能會顯示停用原因。
- Windows：改完設定、或背景更新換版之後立刻打字，第一個字有時整個不見，接著的聲調鍵變成數字打進去（例如打「是」只剩「4」）。現在會等輸入法重新啟動好再把字送出，不會再不見；萬一輸入法沒能重新啟動，打的鍵也會照原樣打出來，不會憑空消失。
- Windows：在 PuTTY 裡單按 Shift 切換不了中英的問題修好了，左右 Shift 都能照常切換（依設定的中英切換鍵）。按著 Shift 打字母、用滑鼠點選時一樣不會切換。
- Mac：修正部分連續更新後，靈犀輸入來源變灰、打不出中文的問題；Caps Lock 開啟時，連線逾時後會重新同步中英狀態，避免恢復後的數字鍵誤進注音組字。
- 中英混打：修正緊接中文字輸入完整注音時，部分按鍵被誤當成英文或數字的問題，例如「摺疊化妝鏡」中的「疊」。
- Linux：安裝、更新或移除圖示後，通知 KDE 桌面更新圖示快取，減少圖示未即時刷新的情況。

### 原始碼套件

- 新增輸入習慣規則、固定風格與自訂副本，以及四平台按鍵與候選窗支援。設定檔 schema 2；個人詞庫格式仍為 5。
- 修正組字完成後套用設定的 IPC 交接，保留最後一次提交回覆。
- 字典與配對模型沿用 0.2.5。

## 0.2.5（2026-10-22，public-beta）

### 公開摘要

- 新增「許氏」鍵盤排列：在設定程式「鍵盤與符號」頁的「鍵盤排列」選擇。許氏只用字母鍵，同一個鍵在聲母或韻母的位置代表不同的注音，聲調是 d、f、j、s，一聲按空白，例如「今天」是 gen、tem 各接一個空白，「很好」是 hnf、hwf。, . ; 直接打出「，」「。」「；」，數字鍵照常打出數字。單打 a、e、l 再按聲調時預設是 ㄘ、ㄧ、ㄦ（次、一、二），要「欸」這類字時按 ↓ 從候選選，選過之後會記得。選許氏排列時暫不提供中英混打（設定畫面會反灰），夾英文時請單按 Shift 切到英文。
- 新設定「不打聲調也能選字」（設定程式「選字」頁，預設關閉，只在標準排列）：聲調可打可不打，ㄋㄧㄏㄠ 就是「你好」。沒打聲調的字依前後文決定，少打聲調時選字比較容易錯（例如買／賣、有／又），拿不定的字補上聲調就照聲調。要分開兩個字可以按 '（ㄒㄧ'ㄢ 是「西安」），開啟時組字中的 ' 不出頓號，頓號改按 \。沒打完的注音按空白仍是一聲，送出請按 Enter。開啟時中英混打停用，英文用 Shift 切換，「我的詞彙」裡的英文詞照樣認得。
- 設定程式：原本很長的「輸入設定」拆成左側的三頁：「中英切換」（中英切換鍵、開始時的中英模式、中英混打、英文自動補字等）、「選字」（神經選字、空白鍵選字、選字鍵、模糊音等）、「鍵盤與符號」（鍵盤排列、Ctrl＋標點、補標點、Emoji 選單）。每一項都直接列出來，不用展開。某一項因為另一頁的設定不能用時（例如選許氏排列時的中英混打），下面會寫要到哪一頁改，按一下就會過去。
- Windows：「中英切換鍵」預設改成左右 Shift，單按左 Shift 也會切換中英，跟多數 Windows 注音輸入法的習慣一樣。原本是右 Shift 的，更新後也一起改成左右 Shift；選了左 Shift 或不用 Shift 的照舊。不想讓左 Shift 切換，可以在設定程式「中英切換」頁的「中英切換鍵」改回「右 Shift」，改回之後不會再被改掉。按著 Shift 用滑鼠點選（延伸選取文字）、Shift 加方向鍵選取、Shift 加字母打大寫、按住 Shift 超過 0.3 秒都不會切換。
- Windows：用 Unreal Engine 製作的遊戲（例如 WARDOGS、《二之國：交錯世界》）聊天框打不出中文，按鍵直接變成英文，Shift 也切不了中英。現在可以照常打中文；這類遊戲的輸入框不會告訴輸入法它是不是密碼欄，所以在裡面打的字不會被學習。
- Windows：安裝時如果在權限確認視窗改用另一個系統管理員帳號，靈犀注音會裝在那個帳號裡，目前登入的人反而用不到。現在安裝程式一開始就會說明是哪兩個帳號、請你用自己的帳號確認系統管理員權限再安裝，不會再裝到別人的帳號。用自己的帳號確認時照常安裝。
- Mac：在終端機用 sudo installer 指令，或由公司的裝置管理工具以系統管理員身分安裝 .pkg 時，現在會裝在登入中的使用者帳號，跟雙擊安裝一樣。以前這樣安裝會讓輸入方式啟用不了、之後也無法更新；遇過的話，用新版的安裝檔以同樣的 sudo installer 指令再裝一次就會修好。
- Mac（macOS 15 以上）：自動更新在背景裝好新版後，選單與設定程式一直顯示「重新登入後生效」、要登出再登入才換成新版的問題修好了。從這一版起，裝好後新版會馬上接手，在你鎖定螢幕或離開電腦時換上，不必登出。還停在舊版、一直顯示「重新登入後生效」的人，自動更新到這一版後也會自己恢復。
- Linux KDE Plasma（Wayland）：更新靈犀注音之後，KWrite、Dolphin 這類原生 Wayland 程式打不了中文，要重新登入才恢復。現在更新後輸入法由桌面自己重新啟動，更新完可以直接繼續打字；「虛擬鍵盤」選 Fcitx 5 或 Fcitx 5 Wayland Launcher 都一樣，Plasma 5 與 6 都適用。從舊版更新到這一版時還會壞一次（由舊版的更新程式安裝），新版會在 15 分鐘內、沒在打字時自動修好，不必重新登入。修正由 mcc1 提供。
- 中英混打：小數、時間、千分位、範圍這類數字寫法照打的送出，不會再被組成中文，例如 3.4、3-4、6/23、3:00、03:00、04:10、53,082 不再變成「3嘔」「3二」「6等」「3：00」「俺：00」「案：10」「只,082」。03:00 這類開頭的「俺」「案」會先出現，打到冒號後面的數字時變回數字。2.4、2/3、5/4 這種自己就是一個字的按鍵（豆、等、正）照舊是中文，要數字時切英文打。
- 中英混打：英文字後面直接打數字（例如 hello13、hello824）照打的送出，不會再變成「hell北」「hello大」。
- 中英混打：英文字後面直接打的版本號、小數（例如 hello2.4、hello5.6）照打的送出，不會再變成「hello豆」「hello軸」。只用數字鍵和標點鍵打、卻只拼得出罕用字的按鍵（例如 1/3、5.3、86）也照打的送出，不會再變成「繃」「肘」「嗄」；2.4 豆、2/3 等、5/4 正這些常用字照舊。
- 中英混打：英文或數字後面直接按 Shift＋逗號、Shift＋句號，現在一樣打出「，」「。」，不會再變成半形的小於、大於符號（例如「我2026，我」「OK，」）。要半形的小於、大於符號時在「，」「。」上按 ↓，第二個就是。
- 中英混打：中文後面直接打的千分位、小數、日期（例如「我53,082」「毛利率54.88」「莫忘04/09」）照打的送出，不會再變成「我只,082」「毛利率至.88」「莫忘案/09」。
- 中英混打：打注音文更順。單打 ㄏ、ㄌ、ㄎ 這類自己組不成字的注音再按空白，會留下注音、不多一個空白，ㄏ 空白 ㄏ 空白就是「ㄏㄏ」；要英文字母時在那個注音上按 ↓，第二個就是。數字鍵上的 ㄅ ㄉ（1 2）和 a 的 ㄇ 照舊先是數字和英文，打完按 ↓ 選注音，接著打下一個字就行，例如「我」2 ↓ 選 ㄉ 再打「天」就是「我ㄉ天」。已經打成數字的 2、1、-、, 回頭按 ↓ 也能換成 ㄉ ㄅ ㄦ ㄝ。
- 中英混打：注音打錯一鍵、組不成字時（例如「標題」前一個字打錯），後面接著打的字不會再全部變成英文字母，打錯的那幾鍵照打的留下，後面照常是中文。修正由 mcc1 提供。

### 原始碼套件

- 內附字典、神經模型與配對資訊都和 0.2.3、0.2.4 相同。
- 收錄外部貢獻：KDE Plasma Wayland 更新後交由 KWin 重新啟動 Fcitx5（#21），以及中英混打打錯一鍵的注音不再把後面的字變成英文（#22），作者 mcc。
- Windows 測試：`leftshift-test.ps1` 與 `word-test.ps1` 改測左右 Shift 預設切換、Shift＋點選或 Shift＋方向鍵選取不切換；`settings-test.ps1` 跟著拆分後的設定頁調整。

## 0.2.4（2026-10-22，public-beta）

### 公開摘要

- 選字窗開著時，按 J 換成修改前一個字、按 K 換成修改後一個字，不必先關掉選字窗再用方向鍵移動。選字鍵設成 a 到 ; 時，J、K 照舊是選字。
- 新增「用快捷鍵切換簡體字」（設定 → 輸出設定，預設關閉）：打開後按 Ctrl＋Shift＋F11（Mac 是 ⌃⇧F11）就能切換輸出簡體字／繁體字，跟輸入法選單的「輸出簡體字」一樣馬上生效，正在打的字也照新的設定送出；Windows 工作列會在「中」與「简」之間切換。筆電的 F11 是音量等媒體鍵時要加按 Fn（Mac 是 fn）。沒打開時這個鍵照舊交給應用程式。
- 設定程式「我的詞彙 → 靈犀學到的」：每個詞除了「保留」，原本的「忘記」分成「移除」和「不再學」。「移除」只清掉這個詞學到的紀錄，之後照常打字、選字還會再學回來；「不再學」清掉紀錄，之後也不再自動學它。可以勾選多個詞（或全選）一次保留、移除或不再學，做錯了按底部提示的「復原」。有不再學的詞時，右上角多一個「不再學的詞」，可以看到所有不再學的詞，勾選後「恢復學習」，之後照常學回來。在「我加的詞」刪掉的詞不再算成不再學；以前的版本刪掉的自訂詞會列在「不再學的詞」，想讓它照常學回來就按「恢復學習」。
- 選字排列選「多排」、選字鍵選 1 2 3 4 q w e r a s 時，候選改成每排 4 個：第一排 1 2 3 4、第二排 q w e r、第三排 a s，跟手指在鍵盤上的位置一樣。Emoji 選單也一樣。選字鍵是 1 到 0 或 a 到 ; 時照舊每排 5 個。
- 中英混打：英文字後面直接打句點、逗號再按空白（例如「hello. 」「vs. 」），照打的送出，不會再變成「hello歐」「vs歐」，句點後面的空白也不會不見。
- 中英混打：緊接在中文後面、只用數字鍵加聲調打的字，注音順序打反也會出字，例如「大概這麼」後面打 824 是「大概這麼大」、「中英混」後面打 823 是「中英混打」。要數字時按 ↓ 選第二項的原按鍵。在句首、空白或英文後面打的數字照舊是數字。
- 中英混打：Shift＋, 和 Shift＋. 打出的「，」「。」按 ↓，第二項是半形的小於、大於符號，不必切英文也能打。
- 「讓 AI 幫你加詞」：AI 助手透過本機 API 加入、刪除的自訂詞與片語，現在會馬上存進自訂詞彙檔。以前只留在執行中的輸入法裡，輸入法重新啟動（例如自動更新換成新版）後就不見了；已經不見的詞沒辦法找回，請再請 AI 助手加一次。
- Mac：自動更新換上新版之後，按空白鍵或 ↓ 叫不出選字窗（打字有底線、字也送得出去）的問題已修正。
- Mac：曾經有一次更新沒有順利啟用輸入方式的電腦，之後每次更新都一直顯示「重新登入後生效」，現在會自己補做，不必再登出。
- Mac：背景裝好的新版，鎖定螢幕或螢幕關閉後幾秒內就換上，不必剛好碰到每 15 分鐘一次的檢查；回來解鎖就是新版。從 0.2.3 以前的版本更新上來的這一次，仍可能要鎖久一點（最多約 15 分鐘）。
- Windows：在 Excel 選好儲存格直接打字時，第一個注音會被提早送出（打「第一次」變成「2億一次」「ㄉ億一次」）的問題已修正。
- Windows：安裝或更新後，靈犀注音會自動加進這個帳號的鍵盤清單，可以用 Win＋空白鍵切換，也能在「進階鍵盤設定 → 覆寫預設輸入法」選到；預設輸入法不會被改動。每個帳號只加一次，自己移除後不會再被放回去。

### 原始碼套件

- 內附字典、神經模型與配對資訊都和 0.2.3 相同（`lexicon.bin`、`lm.bin`、英文子包、`manifest.json` 與模型權重不變）。
- 新增 `platforms/windows/test/excel-test.ps1`（`-Suite excel`，不在預設組）：以 COM 開空白活頁簿，驗證在還沒進入編輯的儲存格直接打字時第一個注音不會被提早送出。
- 發布 tag 後，Release 工作流程經 proxy.golang.org 取得該版本並要求 pkg.go.dev 收錄，`go get github.com/0c-biggo/0c-ime@<版本>` 可直接使用。

## 0.2.3（2026-10-21，public-beta）

### 公開摘要

- Mac：自動更新換成新版輸入法時，不會再讓正在打的字變成英文字母或漏掉。背景下載安裝好的新版，改在你離開電腦（螢幕鎖定、螢幕關閉或螢幕保護程式）時才換上，回來解鎖就能直接打字；在那之前照常用原本的版本打字，不必登出。自己按「立即安裝」或執行安裝程式時，裝好就換成新版，回到原本的 App 就能打字。
- 更新後只保留上一版供回復，不再每次更新都留下一整份舊版（每份約 0.5 GB）。以前累積下來的舊版，在更新到這一版時一次清掉；回復上一版照常可用。
- Linux：發行版（例如 Debian）可以把靈犀注音打包成系統套件，裝在 /usr、由套件管理員更新。這種安裝不會自己檢查或下載更新，設定程式的「更新」頁顯示「由系統套件管理員更新」，輸入法選單也沒有更新項目。同一個帳號另外用官網安裝時，以官網安裝為準，「問題排解」會顯示目前用的是哪一份。
- Linux：沒有附神經選字模型的系統套件，可以在設定程式按下載，從 Hugging Face 取得選字與補標點模型（約 260 MB），下載完不必重新登入就能用。沒有模型時會用桌面通知提醒幾次（最多 3 次，可以按「不再提醒」）。官網的安裝包照舊內建模型，改用 Hugging Face 上公開的同一份，設定程式「模型」頁可以看到來源與授權。
- 神經選字與補標點用的推論元件不再嘗試連線到外部的使用統計服務，也不再在個人目錄寫入它的資料；更新到這一版時，舊版留下、還沒送出的使用統計會一併刪掉。選字、補標點全部在本機執行。
- 中英切換鍵選「不用 Shift」時，「開始時的中英模式」固定為注音。Mac 與 Linux 沒有 Shift 就沒有鍵能從英文切回注音，以前同時選了英文會一直停在英文、打不出注音。設定程式把這一項反灰並寫明原因（Mac 預設不用 Shift，所以預設就是反灰的）；改回用 Shift 切換時，照你原本的選擇。Windows 可以按 Ctrl＋空白鍵切換，不受影響。
- 中英混打：在句首或空白後面打「歐」（句點鍵再按空白）會出中文，不再留成句點，「歐洲車」可以直接打出來；要打句點時按 Enter，打錯了也可以在字上按 ↓ 換回句點。數字後面的「3. 」這類編號照舊。

### 原始碼套件

- 原始碼 tarball 符合 DFSG，不再內附神經模型：已配對的模型改由同一個 Release 另附 `0c-ime-models-<版本>.tar.xz`，解壓到同一處即補上 `models/select/` 與 `models/punct/`。`make assets` 預設下載兩者，`make assets MODELS=0` 只取字典；0.2.2 以前內附模型的 tarball 照常可用。逐項檢查見 `legal/DFSG-free.md`。
- 內附字典的 `lexicon.bin`、`lm.bin` 與英文子包不變；自有來源的署名改為 Funmula Co., Limited，`manifest.json` 與 `NOTICE.txt` 跟著改變。模型權重不變，只更新配對資訊。
- 編譯字典用的四個詞對統計檔公開在 [0c-ime-data](https://github.com/0c-biggo/0c-ime-data)，可從公開內容重建出相同位元組的內附字典，步驟見 `PACKAGING.md`。
- 授權：寫明著作權人 Funmula Co., Limited，自有圖示與圖片採 CC BY-SA 4.0；`legal/copyright` 以 DEP-5 格式逐檔列出著作權人與授權。
- Go module path 改為 `github.com/0c-biggo/0c-ime`。
- `0c-cli` 一行只有 `:` 時打出冒號，不再當掉。
- Linux 系統安裝：`make build PREFIX=/usr` 與 `make install PREFIX=/usr DESTDIR=…` 把外殼、引擎、設定程式、字典與推論 worker 裝到系統目錄，由套件管理員更新；`DATA` 預設用 `make assets` 取得的 `assets/data`，不附模型時使用者可在設定程式下載。路徑與相依見 `platforms/linux-system/README.md`。
- `models/` 新增 Hugging Face 模型與字典的配對資料（`models/upstream` 與 `models/pairing.lock.json`），`scripts/hf_models.py` 取得、核對並配對公開模型；`prepare_neural.py` 改以 `--models` 指定模型目錄。

## 0.2.2（2026-10-20，public-beta）

### 公開摘要

- Windows、Linux：設定程式的「鍵盤」新增「Caps Lock 開著時直接打英文」（預設關閉）。打開後，開著 Caps Lock 就暫時切到英文：字母打大寫（按住 Shift 是小寫），數字和符號照鍵盤打半形，例如直接打出 ABC123；正在打的中文會先送出，關掉 Caps Lock 就回到注音，工作列與面板的「中／英」也跟著換。先用 Shift 切到英文時，Caps Lock 只改大小寫、不改中英；Caps Lock 開著時單按 Shift 一樣可以切回注音。不打開時跟 0.2.1 一樣，注音模式不管 Caps Lock，照打注音。Mac 本來就是開 Caps Lock 打大寫英文，沒有這個選項。
- 單字候選依「選了之後整句通不通」排序：打「空氣」再往下看單字，「氣」排在最前面；要改錯字時，正確的字也更常排在第一個。人名常用的「凃」「晗」「姸」「峯」「伃」「瀞」等字不再排到最後，打名字時多半在第一頁就找得到。
- 中英混打：用數字鍵打 57、107 這類數字不再變成中文（之、班），354 這種接在數字後面的也留數字。54、53 這類拼得出字的照舊出中文（至、只），要數字時按 ↓ 選第二項就換回原本的數字。
- 「輸出簡體字」可以從輸入法選單一鍵切換：Windows 工作列「中」的右鍵選單、Linux 面板的輸入法選單和 Mac 選單列的輸入法選單都多了可以打勾的「輸出簡體字」，點一下立刻生效，不必打開設定程式、也不用重新登入；正在打、還沒送出的字也照新的設定送出。開著時 Windows 工作列顯示「简」，Linux 顯示「注簡」，切換當下會提示「已切換為輸出簡體字／繁體字」。設定程式的開關跟選單同步，在設定程式改了也立刻生效。

### 原始碼套件

- 內附字典加入 18 個台灣人名用字的排序修正，`lexicon.bin` 改變，`lm.bin` 與英文子包不變；模型權重不變，只更新配對資訊。
- 新增 `cmd/0c-single-gate`：`scripts/build_release_data.py` 每次重建字典都檢查單字排序，出現不在 `data/curation/single-gate.tsv` 核可名單的字就停止。
- `0c-corpus` 預設 `-taiwan-only`，計數時跳過日文、簡體與粵語句子；`-taiwan-only=false` 逐位元組重現內附字典的計數。
- 完整 tarball 改名為 `0c-ime-<版本>.tar.xz`；`make assets` 可為 git clone 或 Release 的 Source code 壓縮檔下載同版本的字典與模型。

## 0.2.1（2026-10-20，public-beta）

### 公開摘要

- Mac：「中英切換鍵」預設改為「不用 Shift」，避免不熟悉快捷鍵的使用者誤按右 Shift 後無法輸入中文。想用 Shift 可到設定選右／左／左右 Shift；已儲存的選擇保留，從舊版升級的也保留原本的單按右 Shift。
- Mac：更新或重新安裝後不必再登出：安裝完成後，下一次切換到靈犀注音或開始打字就是新版。正在打字、選字時不會被打斷，停手之後才換。第一次安裝，或系統要你按「允許」的時候，仍可能要登出再登入一次。
- Windows：在英雄聯盟等全螢幕遊戲裡打字，打一個字遊戲就跳回桌面、要點別的視窗才切得回去的問題修好了。遊戲自己畫候選字時，靈犀不再另外跳出補全提示；遊戲以獨佔全螢幕執行、又沒有自己畫候選字時，靈犀的候選窗會先收起來（照常組字，只是看不到候選），想看到候選窗可以把遊戲改成無邊框視窗模式。更新後重新開啟遊戲（或登出再登入）即可。
- Windows：更新或重新安裝後，候選窗會自動換成新版，不必登出再登入；正在打字、選字時不會被打斷，停手之後才換。已經開著的程式仍要重新開啟，才會載入新版的輸入法。
- 設定程式新增「開始時的中英模式」，可以選注音（預設，跟以前一樣）或英文。選英文時，Windows 每個新開的程式、Mac 與 Linux 每次換到輸入框都從英文開始；「切換視窗後的中英模式」選全部共用時，登入後的第一個模式是英文，之後跟著你最後一次切換。
- 候選窗把詞和單字列在同一張清單：例如要改「事物」時，詞的候選（事物、事務、飾物…）後面接著列出游標那個字的單字（試、是、事…），往下或翻頁就找得到，不必先按 Tab。Tab 照舊直接換到其他長度的詞；只改一個字時的清單不變。
- 單字候選不再把日文漢字與簡化字排在常用的繁體字前面：打「空氣」「天氣」再往下看單字，以前「気」排在「氣」前面，「図」「売」「戦」「読」「国」也有同樣情形，現在都排在一般的字後面。不在常用字集裡的字都一樣往後排，包括「爲」「説」這類舊字形和「凃」「晗」這類人名用字；它們仍打得出來，選過一次之後就會排回單字的前面。
- 設定程式新增「輸出簡體字」（預設關閉）：打字、選字時照樣看到繁體，送出到應用程式時才轉成簡體字，「我的詞彙」和「我的片語」也一起轉，英文、數字、標點與 Emoji 不變。「著」「乾」「沈」「瞭」這類一字多音的字會依你打的注音選對寫法，例如「土著」「原著」不會變成「土着」「原着」，「下沈」會變成「下沉」。
- 中英混打：只用數字鍵就拼得成注音的一聲字（20 單、18 八、10 班、5 之），不論在句首或接在英文、數字後面，按空白都直接出中文，「八代」「單位」不會再變成「18 代」「20 位」；要打數字就按 Enter（2 0 Enter 打出 20），出字後按 ↓ 第二個候選也是原本的數字。打字時，這種數字下方會顯示按空白會變成的注音（打 20 時顯示 ㄉㄢ），數字本身也改用灰字或點線標示，事先看得出按空白會出中文、按 Enter 留數字。拼不成注音的數字（2026、100、12、iPhone 15）照舊是數字，也不顯示注音。以前打「我有 20 個」「5 個」是數字、空白、量詞，現在要在數字後先按 Enter 再打空白，或數字和量詞不空格直接打（20個、5個）。設定程式裡中英混打的說明也補上了這一點。
- Linux：在 VS Code 等程式裡按右 Shift 切到英文後，程式以為 Shift 一直按著、方向鍵變成選取的問題修好了。切換中英的 Shift 放開時，現在跟按下一樣會交給程式（Fcitx5 與 IBus 都是）。
- Windows：OneNote（2016 與 Microsoft 365）切到靈犀注音後，工作列顯示「中」卻只打得出英文、左右 Shift 也切不了的問題修好了；Word、Outlook 裡按 Ctrl＋空白鍵切不了中英的問題也一起修好。更新後重新開啟 OneNote、Word、Outlook 即可。
- 注音打錯、按了聲調才發現組不成字時（例如「ㄍㄨㄜˊ」），接著打正確的韻母就能直接改：打 ㄛ 會變回還沒按聲調的「ㄍㄨㄛ」，再按聲調就是「國」，不會再變成「ㄍㄨㄜˊㄛ」。
- 設定程式新增「選字鍵」：候選窗可以改用 1 2 3 4 q w e r a s 或 a s d f g h j k l ; 選字，預設照舊是 1 到 0。換成字母鍵時，候選窗上的鍵標跟著換，數字鍵也照樣能選。Windows 候選窗的第 10 個候選改標「0」（按 0 選），不再誤標成「10」。
- Windows 與 Mac：按 Tab 接受的補全提示（⇥ 那一行）改成跟候選字一樣大，不再是小小的灰字。
- Windows、Linux：Caps Lock 開著時打注音，字母會變成大寫英文、數字和標點卻還是注音（su3cl3 變成「SU」加上一串符號）的問題修好了。現在注音模式不管 Caps Lock，照常打出注音（su3cl3 → 你好），Shift＋字母仍是大寫；切到英文模式時才照 Caps Lock 打大寫。Mac 維持原本的做法（開 Caps Lock 就切到英文大寫）。
- 注音模式可以按 Ctrl＋, 打「，」、Ctrl＋. 打「。」，另有 Ctrl＋' 打「、」、Ctrl＋; 打「；」、Ctrl＋Shift＋/ 打「？」、Ctrl＋Shift＋1 打「！」（Mac 是 Control 鍵），沒在打字時也可以；英文模式不受影響。這幾個鍵在注音模式不再交給程式，要保留 VS Code 的 Ctrl＋, 開設定、Ctrl＋. 快速修正等快速鍵的人，可以在設定程式的「鍵盤」關掉「Ctrl＋標點打全形」。Linux 用 Fcitx5 時 Ctrl＋; 照舊是 Fcitx5 的剪貼簿，不打「；」。

### 原始碼套件

- 內附字典依新的罕用字排序重新編譯，`lexicon.bin` 改變，`lm.bin` 與英文子包不變；模型權重不變，只更新配對資訊。
- 「輸出簡體字」使用內附的 OpenCC 1.4.2 轉換字典，編在 `0c-server` 裡，不進詞庫與資料包。

## 0.2.0（2026-10-18，public-beta）

### 公開摘要

- 新功能「我的詞彙」：把常打錯的人名、公司與產品名稱、專業術語加進來，之後打它的注音就會排在前面；也能加 ls、kubectl 這類英文指令，中英混打時照英文原樣送出，不會變成注音或中文。
- 打字時就能加詞：組字中按 Shift＋← 或 Shift＋→ 選一段字，按 Enter 就連同你打的注音加進「我的詞彙」，Esc 取消。
- 候選窗多了反悔鍵：候選窗開著時按 Shift＋Delete（Mac 筆電按 Shift＋⌫），反白的是你自己加的詞就刪掉（設定程式裡可以復原），是靈犀自己學到的詞就不再推薦。
- 按 = 開的表情選單多一個「我的片語」分頁：常用的地址、簽名、客套話存起來，按 = 再按 Tab 切過去就能直接選用。
- 設定程式新增「我的詞彙」頁，輸入法選單也多一項「我的詞彙…」：新增時自動標上注音、破音字讓你確認，每個詞都看得到只打它的注音時排第幾；可以一次貼上多行、把靈犀學到的詞保留或忘記，最近的變更可以整批復原。
- 讓 AI 助手幫你加詞：「我的詞彙」頁最下方可以打開本機 API（預設關閉，只接受這台電腦上的連線），支援 MCP 的 AI 工具就能幫你整理、加入詞彙。打開後，你選用的 AI 服務會讀到你加的詞。
- 你加的詞存在獨立的檔案，更新、回復到舊版再升級回來都會保留。
- 輸入法引擎改為登入後常駐，設定程式和 AI 助手不必等你先打一個字才連得上。
- 中英混打開著時也能單獨打聲調符號：單按聲調鍵 3、4、6、7 照舊是數字，在數字上按 ↓，第二個候選就是 ˇ、ˋ、ˊ、˙。沒開混打時（含倚天 41 鍵的 3、4、2、1），還沒按空白就按 ↓ 也一樣。直接打數字、按空白或 Enter 的結果都不變；連打的數字（36、2024）不會多出聲調符號。
- 中英混打時句首打成數字的一聲字（18 八、20 單、10 班、58 渣）按了空白之後也能改回中文：在數字上按 ↓，第一個候選照舊是數字，第二個是注音（ㄅㄚ、ㄉㄢ…），選了就變回中文，要別的同音字再按一次 ↓。直接打數字、按空白或 Enter 的結果都不變；連在其他數字或英文旁的數字（318、3.18）不會多出注音。
- Windows：Minecraft Java 版等遊戲的聊天框切到靈犀注音後，工作列顯示「中」卻直接打出英文字母的問題修好了，現在可以正常組字、選字。更新後重新開啟遊戲（或登出再登入）即可。
- Mac：輸入法引擎在背景更新或重新啟動後，停在原本輸入框裡打的第一個字不再變成英數：例如句首打「之」不會變成「5 」，按 ↓ 也叫得出候選。
- 設定程式「問題排解」頁寫明怎麼回報：寫信到 code@biggo.vip，描述發生了什麼，並附上這裡匯出的狀態摘要；匯出完成時也會再提醒一次寄到哪裡。
- 詞頻改用 2025–2026 年的新聞與 PTT 重新統計：升息、輝達、偏鄉這類近年才常用的詞，以及股票板、網路用語，選字明顯更準；一般句子維持原本水準。
- 新收一千多個常用詞：場域、偏鄉、回溫、設籍、暖身、淬鍊，以及備審、加簽、學餐、課綱、藍眼淚等校園與地方用語。
- 照教育部的審訂音也打得出來：擂臺（ㄌㄟˊ ㄊㄞˊ）、簽署（ㄕㄨˋ）、混水摸魚（ㄏㄨㄣˋ）等 100 多個詞，原本的通行讀音照舊；「一模一樣」「一五一十」照實際念法（ㄧˋ ㄇㄛˊ ㄧˊ ㄧㄤˋ）也打得出來。
- 全國的學校（中庄國中、勤益科技大學）、醫院（高雄長庚紀念醫院）、村里（頂福里）與政府機關（法務部廉政署、田寮區公所）名稱打得出來。
- 上市、上櫃、興櫃公司的股票簡稱（國巨、世芯、力積電、藥華藥⋯⋯）打得出來，不會再變成「國劇」「是新」。路名、地名裡的「和」改唸 ㄏㄜˊ（中和路、三和），原本要打 ㄏㄢˋ 才出得來。
- 打得出一些以前打不出來的擴充字：𨑨迌、𦰡拔林與𧃽菜埔等地名路名、客語的𠊎、台語的𪜶與𤆬、元素名稱𨧀、𨭎，以及𰻞𰻞麵。部分字在 Linux 預設字型裡沒有字形，會顯示成方塊。

### 原始碼套件

- 首次公開原始碼：Go 核心、Linux／macOS／Windows 外殼、設定程式與詞庫工具。
- 完整原始碼 tarball 內附現成統計字典及兩個已配對模型，提供逐檔雜湊與離線驗證；不需要重建大型 bigram 統計或訓練模型。
- `0c_collect`、`0c_collect-ns`、`0c_collect-ss` 的詞頻與詞對統計採 CC-BY-SA-4.0，可散布並附來源授權聲明。

## 0.1.0-dev.64（2026-10-16，public-beta）

### 公開摘要

- Windows：修正新版 Microsoft Teams、新版 Outlook 這類用 WebView2 做的程式裡，打字時候選窗完全不出現、也不能用滑鼠選字的問題。Edge、Chrome 與 Electron 程式（例如 Claude 桌面版）在網頁忙碌時偶爾不出現候選窗的情況也一併修正：候選窗會先出現在輸入框附近，網頁排好版後再移到游標下方。
- macOS：支援系統設定「使用大寫鎖定鍵切換 ABC」（預設開啟）：短按 Caps Lock 在靈犀注音與 ABC 之間切換，按住才鎖定大寫並在靈犀注音裡打大寫英文；關掉這個系統選項時，Caps Lock 就是鎖定大寫。更新後若沒有生效，請登出再登入一次。
- 設定裡「中英混打（試用）」的說明改寫：不論開或關，都能單按 Shift 切換到英文模式打整段英文（原本的說明讓人以為開了混打就不能手動切換）。
- macOS：修正在 Chrome 等瀏覽器裡網頁忙碌時，單按 Shift 偶爾切換不過去、看起來卡在英文的問題；輸入法選單與 Shift 切換也不再每個按鍵等待系統查詢，避免輸入法一時沒有回應、選單只剩「…」。
- 設定新增「中英切換鍵」：可選單按右 Shift（預設）、左右 Shift 都可以、只用左 Shift，或不用 Shift 切換；按住 Shift 超過 0.3 秒、或 Shift 加字母打大寫，都不算切換。Windows 另外可以按 Ctrl＋空白鍵切換注音／英文。
- 設定新增「切換視窗後的中英模式」：照平台原本的做法（Windows 每個程式各自記住、Linux 每次回到注音），或所有程式都跟著最後一次的切換；macOS 預設跟著最後一次的切換，和系統的輸入方式一樣。
- 中文模式可以打斜線了：按 Shift＋/ 出現「？」後按 ↓，可換成全形「／」或半形「/」；符號選單（數字 1 左邊的鍵）也列出「／」。
- 單打「ㄟ」按空白改回留下注音符號「ㄟ」（0.1.0-dev.63 曾改成出現「欸」）；要打「欸」請打 ㄟˋ。
- 按 = 開的表情選單會記住上次選用的分頁：上次選了顏文字，下次按 = 就直接開在顏文字。只是按 Tab 過去看看再按 Esc 不算。Shift＋Tab 可以往回切換分頁。
- 選過的表情改成「常用的排前面」：天天用的會穩定留在前幾個，偶爾選一次的不會再把它們擠到後面；很久沒用的慢慢往後退。兩個用得差不多的表情不會每次互換位置，數字鍵比較好記。升級後先維持原本的順序。
- 詞庫收錄超過 8 個字的長詞：打完整注音就能打出「新阿姆斯特朗旋風噴射阿姆斯特朗砲」，打到「新阿姆斯特朗」時按 Tab 可一次補完。也修正打「天下沒有不」按 Tab 補全後，整段變回注音的問題。
- 打成語或長詞的前半段時，Tab 補全提示不會再因為以前用 ↓ 選字的方式而消失，例如「天下沒有不」會再提示「散的筵席」。
- 修正 0.1.0-dev.63 起部分疊字被換成怪字：「股股」「季季」「程程」「妮妮」「咬咬」「燈燈」等詞庫裡沒有的疊字，又能照常打出來，不再變成「季繼」「成城」「倪妮」這類組合或罕用詞；「嗯嗯」「試試」「罐罐」「色色」維持不變。

## 0.1.0-dev.63（2026-10-16，public-beta）

### 公開摘要

- macOS：開啟 Caps Lock 後直接打出大寫英文（和 Windows 一樣，Shift＋字母也是大寫），不必切到其他輸入法；開啟時會先送出正在組的字，關閉 Caps Lock 就回到注音。原本 Caps Lock 開啟時輸出的是小寫英文。
- 沒開中英混打時，單按聲調鍵 3、4、6、7 再按空白，會打出聲調符號 ˇ、ˋ、ˊ、˙（倚天 41 鍵是 3、4、2、1）。按聲調鍵時組字區先顯示數字，只有緊接著按空白才換成符號；接 Enter、注音或其他按鍵仍是數字，連打的數字（34、3467）再按空白是數字加空白。在聲調符號上按 ↓，第二個候選是原本的數字。沒有組字時單按這些鍵現在也會先留在組字區，要按 Enter 送出。中英混打的數字規則不變。
- 新增設定「選字後游標移到下一個字」（設定程式「輸入設定」，預設關閉）：打完一句回頭用 ↓ 改字時，選好字後游標會跳到剛選的詞後面，可以接著按 ↓ 改下一個字，不必再按 → 移過去；游標在句尾時不動。修改游標前方字詞（macOS 預設）時，選好後游標往後移一個字。
- 中英混打：在句子開頭，或接在空白、英文、數字後面，單按 5、8、9、0 一個鍵再按空白，會直接打出這個注音一聲的字（例如 5 是「之」、0 是「安」），不再留下數字加空白。接著打「個」「點」「年」這類量詞時會自動改回數字（5 個、8 點）；接著打英文或其他數字也會改回原本的按鍵。20、100、2024 這種兩位數以上的數字照舊是數字；要單一個數字時，在字上按 ↓，第二個候選就是原本的數字。
- 打「嗯嗯」（ㄣ ㄣ）直接出現「嗯嗯」，不再先出「恩恩」；先前選過「嗯」的人，打第二個 ㄣ 時前面的「嗯」也不會被換成「恩」。詞庫裡有的疊字詞也不再被兩個相同單字拼成的字（例如「是是」）蓋過。如果你習慣打「恩恩」，選一次之後就會照你的用法。
- 單打「ㄟ」按空白直接出現「欸」（例如「ㄟ你」打出「欸你」），句尾的 ㄟ（「不錯欸」「跆拳道社欸」）也是「欸」，不再變成「工」；要打注音符號 ㄟ 本身，按 ↓ 選「ㄟ」。「工口」照字面打 ㄍㄨㄥ ㄎㄡˇ。
- 詞庫補上「罐罐」「豬豬」等口語疊字：打 ㄍㄨㄢˋ ㄍㄨㄢˋ 出現「罐罐」、ㄓㄨ ㄓㄨ 出現「豬豬」，不再是「灌灌」「朱珠」。
- 詞庫補上「罐罐」「豬豬」「色色」「乾乾」「次次」「亮亮」「補補」等口語疊字：打 ㄍㄨㄢˋ ㄍㄨㄢˋ 出現「罐罐」、ㄓㄨ ㄓㄨ 出現「豬豬」、ㄙㄜˋ ㄙㄜˋ 出現「色色」，不再是「灌灌」「朱珠」「瑟瑟」。
- Windows：安裝程式出錯時，錯誤視窗的中文不再顯示成亂碼；安裝元件沒留下原因就結束（例如被防毒軟體中止）時，會寫出代碼與可能原因。安裝中途失敗而已經裝上部分元件時，「已安裝的應用程式」仍會列出靈犀注音，可以直接解除安裝或再次執行安裝程式。
- Linux（Fcitx5）：應用程式不在視窗裡顯示組字時，Tab 補全提示、候選標題與通知改顯示在組字下方的另一行，不再和正在打的字擠在同一行。

## 0.1.0-dev.62（2026-10-15，public-beta）

### 公開摘要

- 中英混打：在句子開頭、標點後面，或接在空白、英文、數字後面，打「當」「都」「周」「張」這類注音鍵是數字加 ; . / 的字再按空白，會直接變成中文，不再留下「2;」「2.」「5.」；「周杰倫」「張孝全」也能一次打出。小數、時間、分數（3.5、10:30、5/8）照舊是數字；要打「2. 」「5. 」這類條列編號時，按 ↓ 選原本的按鍵（「1. 」「10. 」不受影響）。
- 新增「倚天 41 鍵」鍵盤排列：在設定程式「輸入設定」最下方的「鍵盤排列」選擇（預設仍是標準排列）。倚天 41 鍵的 = 是 ㄦ、' 是 ㄘ，頓號改按 \，Shift＋, . 照舊打「，」「。」。選倚天 41 鍵時暫不提供 Emoji 選單與中英混打（設定畫面會反灰），切回標準排列就恢復原本的設定。
- 中英混打：英文後面不打空白、直接接著打注音，現在會在對的地方切開：「hello你好」不再變成「hellos已好」，「test你」不再是「tests以」，「api的」「app這」不再變成「api2呃」「app5呃」；不在英文字典裡的字（ok、gmail、iPhone、youtube）後面接三、四、二聲或輕聲的注音也會變成中文，例如「ok我」「gmail你好」「ok的」。完整的英文字後面接數字（zoom3、step3、hello4）不再被拆成中文。不在字典裡的字後面接一聲、或接「是」「嗎」「在」這類字時，仍要先打一個空白。
- 中文模式按 Shift＋6 直接打出刪節號「……」，Shift＋- 打出破折號「——」（標準排列與倚天 41 鍵都一樣）。在上面按 ↓ 可換成其他寫法：刪節號有「⋯⋯」「…」「⋯」「︿」，破折號有「—」「―」「─」「－」「＿」「←」「→」；最後一項是半形的 ^ 與底線，在中文模式需要半形時按 ↓ 選它，或切到英文模式。「……」「——」算一個符號，退格一次刪掉整個。符號選單（數字 1 左邊的鍵）也新增了這些符號與 ← → ↑ ↓ 箭頭。中英混打時，英文字之間的底線照舊是半形底線。
- Windows：沒在打字時按 \ 會打出頓號「、」、按 & 會打出全形「＆」，與其他平台一致（原本會直接打出半形）。
- Windows：32 位元的應用程式（例如 32 位元的 Office、HCL Notes 12）也能用靈犀注音打中文，不再只打出英文字母。更新後請登出再登入。
- Windows：輸入法元件固定放在 %LOCALAPPDATA%\Zuin\tsf 資料夾，之後更新路徑不再改變。用 ESET 等防毒軟體的例外清單放行靈犀注音時，加一次就好，不必每次更新後重加（完整路徑見[防毒軟體說明](https://0c.biggo.com/help/antivirus/)）。
- 個人學習資料不再只增不減：每天自動清掉已經淡出、不再影響選字的舊紀錄，資料量有上限；親手選過的字與讀音、學到的詞、更正與刪除紀錄都會保留。學習改成停下來不打字時才存檔（連續打字時最晚一分鐘存一次），大幅減少硬碟寫入；輸入法異常結束時，最多會少記得最後約一分鐘的學習。

## 0.1.0-dev.61（2026-10-15，public-beta）

### 公開摘要

- 修正待生效的更新還沒生效、又手動安裝了更新的版本後，設定程式仍顯示舊版「等待重新登入後生效」。
- Linux：先前在 KDE Plasma Wayland 看不到靈犀注音、或在 Fedora 整個 Fcitx5 無法輸入的使用者，這次會自動更新修好，登出再登入後按 Ctrl+Space 就能切換到靈犀注音，不必自己到 Fcitx5 設定把它加回輸入法清單。如果登出再登入後還是切換不到，請重新開機。
- Windows：修正新版檔案總管（Windows 11 23H2 起）的網址列與搜尋框打不出中文，以及舊版檔案總管搜尋框看不到候選字。
- macOS：修正在備忘錄從選單列切換不到靈犀注音、備忘錄當掉。從舊版更新的使用者，登出再登入後系統會詢問一次是否允許啟用靈犀注音，請按「允許」。
- Linux／Windows：游標在句尾時按 ↓ 可以選整個詞，不再只能改最後一個字；Tab 與上下鍵也能換成較長或較短的詞。
- macOS：在 Telegram 移動候選字或重複按同一個注音鍵時，組字不再多閃一下。Telegram 的「文字大小」不是預設的 13 時，打字中的注音與字每次改變仍會先以較小的字閃一下，這是 Telegram 輸入框本身的行為，其他輸入法也一樣；把文字大小改回 13 就不會閃。
- 打字時按 Home／End 會把游標移到還沒送出的那段字的最前面／最後面；按 ↑、PageUp、PageDown、Shift+Tab 或沒有補全可接受的 Tab 時，打到一半的字留著、游標不會跑到應用程式裡（macOS 原本按 Home／End 會直接送出還沒打完的字）。選字窗開著時 Home／End 跳到第一個／最後一個候選，Backspace／Delete 關閉選字窗、保留打好的字。沒在打字時這些鍵照常由應用程式處理。
- Linux、Windows：打字中按 Ctrl+Enter、Ctrl+V 等快捷鍵時，先送出打好的字再執行快捷鍵；原本聊天軟體會先送出訊息或先貼上，打好的字才跟在後面（macOS 原本就是這樣）。
- Windows：打字中按 F5、Insert 等按鍵不會再在部分程式（例如 WPF 程式）裡消失，會先送出打好的字再交給程式。
- 打查不到字的讀音時，按下的聲調不會再被丟掉：例如打「ㄏㄟ」再按二聲，會直接留下「ㄏㄟˊ」，可以退格修改、按 Enter 送出，按 ↓ 也能選帶聲調的注音；打「ㄅ」按空白後接著打「欠」會得到「ㄅ欠」，ㄅ 不會再被下一個注音蓋掉。不小心多按數字鍵組出沒有字的讀音時，也會照樣顯示出來，退格就能改。
- 新增設定「空白鍵選字」（預設開啟，行為不變）：關閉後，注音打完按空白會輸入空格，改用 ↓ 選字，方便在中文與英文之間打空格。注音打到一半時空白仍是一聲，選字窗開著時空白仍是換頁。
- 中英混打：在句子開頭，或接在空白、英文、數字後面，打「幫忙」「之後」「班上」「八個」這類第一個字的注音鍵全是數字或標點的詞，不會再變成「1; 忙」「5 後」。後面接的字組不成詞，或是「20 位」「10 點」這類數字加量詞時，照舊是數字；變成中文後按 ↓ 也能選回原本的數字。
- 數字後面接量詞或單位時不再變成常用的同音字：中英混打打「20 位」「20 元」「我有 20 個」原本會變成「20 為」「20 原」「我有 20 各」；一般注音模式在打字中用數字鍵盤輸入數字（「我有20個」）也一樣修正。

## 0.1.0-dev.60（2026-10-14，public-beta）

### 公開摘要

- 修正打「什麼」一直變成「甚麼」：選過的字不會再被換回去，沒有選過時預設也是「什麼」。
- 按 Shift 切換到英文時，會清掉還沒打完的注音，已組好的字保留；不小心按到時，立刻再按一次 Shift 就會放回。
- Windows：修正選用靈犀注音後，開啟 Outlook 等程式可能當掉。
- Windows：修正選字後同一段字被插入兩次。
- Windows：英雄聯盟遊戲內聊天等自己畫候選字的遊戲，現在可以打中文。
- Windows：精簡版 Windows 不必另外安裝 Visual C++，也能使用神經選字與補標點。
- Windows：修正無法解除安裝（「registration and receipt differ」），安裝或解除安裝失敗時對話框直接顯示原因；「已安裝的應用程式」顯示的版本會跟著自動更新。
- Linux：修正 Fedora 安裝後整個 Fcitx5 無法輸入，以及 KDE Plasma Wayland 看不到靈犀注音。新安裝即可使用；已經遇到的使用者，這次會先自動換新更新程式，下一次更新時自動修好，之後登出再登入即可。
- macOS：修正 App 內的檔案被改動過（例如防毒軟體動過）後，自動更新一直失敗。
- macOS：修正更新後已經重新開機或登出再登入，設定程式仍一直顯示「等待重新登入後生效」；系統真的還開著更新前留下的舊版輸入法時，會說明再登出登入一次就會改用新版。

## 0.1.0-dev.59（2026-10-14，public-beta）

### 公開摘要

- 修正數字鍵盤打出注音：數字鍵盤的數字、小數點與運算符號一律輸出半形字元，組字中會插在游標處，候選窗開著時也能用數字鍵盤選字。
- Esc 先清掉還沒打完的注音，再按一次才清除整段。設定新增「按 Esc 清除整段組字」，關閉後 Esc 不會清掉已經組好的字。
- 中英混打：注音打完後按空白鍵直接輸入空白，選字改按 ↓。數字或標點後面接注音（例如 2024 後面接中文、逗號後面接中文）也能正確組成中文，iPhone 15、5pm 這類數字與英文照原樣保留。
- macOS：修正更新後重新登入了仍一直顯示「重新登入後生效」，並避免系統開到舊版的輸入法副本。
- 設定程式「問題排解 → 匯出狀態摘要」在 macOS 會多記錄系統版本與正在執行的輸入法版本，回報問題時附上這個檔案即可。

## 0.1.0-dev.58（2026-10-14，public-beta）

### 公開摘要

- Linux：新增 IBus 版本，Ubuntu／GNOME 預設的 IBus 桌面可以直接使用，不必改用 Fcitx5；一行安裝會依桌面使用的輸入法框架自動設定。目前已知 Qt 程式切換視窗時會丟掉正在組的字，VS Code 的 snap 版打不出中文。
- Linux：修正 Ubuntu 24.04（Fcitx5 5.1.7）無法使用、Fcitx5 一載入就結束的問題。安裝前會先檢查是否與這台電腦的 Fcitx5 相容，不相容時直接說明原因。
- 設定新增「左 Shift 切換中英」，預設關閉；開啟後單按左 Shift 也像右 Shift 一樣切換注音／英文，Shift 加字母仍打大寫。
- 模糊音（ㄗ／ㄓ、ㄘ／ㄔ、ㄙ／ㄕ、ㄣ／ㄥ）改為預設開啟：選字時會一併列出附註「近音」的字，原音仍排在前面；不需要可以在設定關閉。之前開過又關掉的，這次也會變回開啟。
- 中英混打：小寫 i 加空白或加 7 會打出「喔」，後面接著打英文單字（例如 i am）時自動維持英文。˙ㄛ、˙ㄜ、˙ㄟ 等輕聲改為打出喔、呃、欸等語氣詞。
- Windows：修正 Chrome 無痕／訪客模式與 Firefox 私密視窗打不出中文。這些視窗現在可以正常輸入，但一樣不學習、不記錄。
- macOS：修正 Chrome、Arc、VS Code、Warp 等 App 裡候選窗固定在螢幕左下角；修正 Chrome、Claude 桌面版等 App 裡右 Shift 不切換；修正背景程式開著安全輸入時，靈犀在所有 App 都變成直接打英文。

## 0.1.0-dev.57（2026-10-13，public-beta）

### 公開摘要

- Windows：系統搜尋框裡的候選窗不再被搜尋面板蓋住，可以用數字鍵、方向鍵或空白選字。搜尋框裡暫時不能用滑鼠點選候選（Windows 不把搜尋面板上的點擊交給輸入法的視窗）。

## 0.1.0-dev.56（2026-10-13，public-beta）

### 公開摘要

- Windows：修正系統搜尋框等沙箱應用程式打不出中文。引擎改在登入時啟動並常駐，更改設定後立即以新設定重新啟動；更新後需要重新登入一次。搜尋框裡的候選窗目前會被搜尋面板蓋住，可照常打字與送出，之後修正。

## 0.1.0-dev.55（2026-10-13，public-beta）

### 公開摘要

- Windows 工作列的輸入法圖示改顯示 0c 標誌，不再顯示「繁體」；工作列開啟輔色（例如淺綠）時，「中／英」改依輔色亮度用黑字或白字，不再看不清楚。右鍵選單的「設定…」加上齒輪圖示。
- 修正 Linux 更新後、重新登入前，GNOME 狀態列的「注」變成黑底上幾乎看不見的暗灰字；更新時會通知桌面重新讀取圖示，不必重新登入。
- 自己用安裝套件裝好新版後，選單不再繼續顯示「立即安裝」同一版。
- 設定程式「更新」頁在 Linux 與 macOS 不再出現只適用於 Windows 的系統管理員確認提示。

## 0.1.0-dev.54（2026-10-12，public-beta）

### 公開摘要

- 四字以上的詞打錯一個注音符號時（例如「一年難近」），句尾會提示近音詞「一言難盡」，按 Tab 才套用，緊接著按退格或 Esc 可還原；Enter 仍提交原文，刻意的名稱如「泰平盛世」不會被改掉。
- 右 Shift 切換的英文模式加入拼字修正候選，按 Tab 補全或修正拼字，Esc／退格可撤銷；設定名稱改為「英文模式自動補字」，與中英混打各自開關，預設關閉。
- 修正 Linux 登入後黑畫面最長五分鐘：登入時只做本機工作，查詢、下載與外殼更新改由背景排程處理。
- Windows 更新通知綁定通知當時的版本，舊通知不會安裝後來的版本；「稍後 1 小時」會在一小時後再提醒。Linux 帶按鈕的更新通知確認送達才記錄，失敗會重試。
- 縮減 GNOME 狀態列「注／英」圖示多餘的左右留白，重新登入後生效；其他輸入法維持原樣。

## 0.1.0-dev.53（2026-10-10，public-beta）

### 公開摘要

- Linux 設定檔改用 ~/.local/share/0c/settings.json；新檔不存在時沿用舊 zuin 目錄的設定，下一次修改寫入新路徑並保留舊檔。
- 新增「英文自動補字」獨立開關，預設關閉。英文模式輸入至少兩個字母會顯示單字候選，可用 Tab 或點選接受、Esc 關閉；空白與 Enter 提交已輸入文字並保留 App 原本的動作。
- 修正接受英文補字後續打造成的學習來源遺失，以及網址／識別字前綴被誤學為完整單字；保留 Linux 導覽與換欄鍵、Mac 同步呈現回呼中的原按鍵動作。失效的新設定檔符號連結回報不可讀，不退回舊設定或取代連結。

## 0.1.0-dev.52（2026-10-10，public-beta）

### 公開摘要

- 修正手動改選字詞時，未選取的前後文字跟著改變的問題，例如只把「必檢」的「檢」改成「剪」，保留前面的「必」。後續實際輸入仍會依上下文選字。
- Linux 切換提示改為「靈犀 (英文)」／「靈犀 (注音)」。
- 自動補標點標示為 Beta，預設關閉；保留使用者已儲存的開關選擇。神經選字與前文設定維持原有預設，補標點模型仍隨套件內附，可自行開啟試用。

## 0.1.0-dev.51（2026-10-09，public-beta）

### 公開摘要

- 新增「修改字詞的位置」設定，可選游標前方或後方；macOS 未指定時預設前方，Linux／Windows 維持後方。前方模式在詞尾可重選整詞，候選內切換詞長時以游標為尾端向左延伸；改選後保留游標位置。
- 修正已正確顯示的「影片」在續打後被近音修正改成「飲片」的問題；同音組詞與手動選擇近音仍可使用。
- 多排候選上下跨頁保留欄位位置，候選窗顯示正在修改的字詞；Emoji 與顏文字選單可在頭尾循環選擇。
- 修正 macOS 等待引擎與提交回呼期間的按鍵順序，保留應用程式的換行、Tab、刪除與方向鍵操作。
- Linux 更新會移除舊單色圖示，讓 GNOME 狀態列載入帶綠底的彩色「注／英」圖示；重啟輸入法時保留已啟用的鍵位紀錄偏好。
- Windows Emoji 候選單欄顯示時也使用彩色字型，修正仍顯示黑白表情的路徑。

## 0.1.0-dev.50（2026-10-08，public-beta）

### 公開摘要

- Linux、macOS 與 Windows 的設定程式新增立即下載、立即安裝與背景下載加速；可查看實際下載百分比及檔案大小，下載後另顯示核對與安裝進度。
- 設定程式分開標示已安裝版本與目前執行的輸入引擎；需要重新登入時明確提示，不再把已安裝但尚未生效的版本說成有新版可下載。
- 手動檢查更新會短暫等待背景作業；更新仍在進行時顯示更新提示，避免誤報為另一個程序正在修改設定。

## 0.1.0-dev.49（2026-10-08，public-beta）

### 公開摘要

- 修正 Windows Word 2024 無法輸入中文，以及正常提交後新組字被取消的問題；保留唯讀文件與敏感欄位保護。
- Windows 空白欄位可直接按 = 開 Emoji 選單；候選窗支援亮／暗主題的彩色 Emoji。開始功能表可搜尋 0c 找到「靈犀注音設定（0c）」。
- macOS 安裝時若清單還找不到新輸入法，會延後重查兩次。安裝完成頁明確提示：輸入來源清單一直沒有出現靈犀注音時，請儲存工作、登出再登入後加入。

## 0.1.0-dev.48（2026-10-08，public-beta）

### 公開摘要

- Linux 安裝及升級會自動套用新的「注／英」圖示，關閉經典介面與 Kimpanel 的「優先使用文字圖示」，並修正 GNOME Kimpanel 仍被文字標籤遮住圖示的問題。保留其他介面設定；安裝失敗會還原，版本回復也會撤回這項變更。
- 設定頁將「將 = 放在第一項」縮排為 Emoji 的子選項；關閉 Emoji 時子選項停用，重新開啟後保留原值。兩項預設仍啟用，取消等號首項後可按 == 輸入一個等號。

## 0.1.0-dev.47（2026-10-08，public-beta）

### 公開摘要

- Emoji 選單預設開啟，可在設定關閉；新增「將 = 放在第一項」開關，預設開啟。取消首項等號後，按兩次 == 仍可輸入一個等號；先前明確關閉 Emoji 的設定會保留。
- 表情選單縮短提示，Tab 切換顏文字；模糊音設定改成一列總開關，一次開啟或關閉四組近音候選。
- 修正開啟中英混打後，ㄧㄣ等第一聲注音被英文前綴搶走的問題。中英混打仍預設關閉。
- Linux 新增官網綠色系的注／英狀態圖示，附單色版本以配合面板主題。保留使用者的 Fcitx 文字圖示偏好。

## 0.1.0-dev.46（2026-10-07，public-beta）

### 公開摘要

- 新增「中英混打（試用）」開關，預設關閉。開啟後可免切換混打，按 Tab 接受英文補全／拼字建議；附 82,015 詞英文資料包，個人英文經多次自行輸入與跨日確認才加入建議。
- 新增表情自選選單，預設關閉：注音模式按 = 開啟、Tab 切換顏文字、再按 = 輸入等號。選過的排前面，不使用中文轉表情。
- 新增多排候選選項，預設仍直排：macOS／Windows 可用兩排五欄，顏文字兩欄；Linux 目前保留原生直排。複合 Emoji 可整個移動與刪除。
- macOS 候選窗與中／英提示改為系統半透明外觀，候選加入「常用」「關聯」「個人常用」標籤；新增可供 Spotlight 搜尋的「靈犀注音設定（0c）」App 入口。
- 個人資料升至格式 4；退回舊版仍可輸入，但不讀入也不改寫較新格式的個人資料。新試用功能的三平台實際桌面驗收仍待完成。

## 0.1.0-dev.45（2026-10-07，public-beta）

### 公開摘要

- Linux：輸入法選單簡化。工作列選單只剩兩列：「⚙ 靈犀注音設定」直接開啟設定程式，下面一列是更新狀態，點一下檢查更新或完成已準備好的更新。更新模式、暫停、神經選字、補標點、依前文選字與模糊音都在設定程式裡。以前的子選單點了常常看不到結果，像是沒有反應。
- 修正更新後選單「設定…」沒有反應：自動更新由舊版更新器代為安裝，排程與選單使用的更新器副本因此停在舊版，不認得新版才有的功能。Linux 由新套件的安裝腳本換成新版；Windows 在重新登入後約兩分鐘由新版更新器補上，並建立開始功能表的「靈犀注音設定」。
- 修正 Linux 外殼更新偶爾回報「有多個 Fcitx5 工作階段」而沒有套用：補強 dev.44 的修正，涵蓋輸入法啟動引擎時產生的暫時行程。
- Linux 更新器改在使用者資料目錄解開套件，不再占用 /tmp。/tmp 是小容量或有配額的記憶體檔案系統時，更新不會再以 disk quota exceeded 失敗。
- 個人化：常見字（例如「在」）不再因為個人詞庫只有少量記錄而輸給罕見的同音字；手動改選和最近的更正相反時，不再以全強度覆蓋。
- 從 dev.44 或更早版本升級這一次仍由舊更新器執行：Linux 解壓縮仍會用到 /tmp，偶爾可能再遇到上述 Fcitx5 訊息，重試即可；Windows 的更新器副本在重新登入後才換新。

## 0.1.0-dev.44（2026-10-07，public-beta）

### 公開摘要

- 修正 Linux 外殼更新偶爾回報「有多個 Fcitx5 工作階段」而沒有套用的問題：更新器把輸入法剛啟動、尚未換成新程式的暫時子行程誤數成另一個 Fcitx5。真正有兩個桌面各跑一個 Fcitx5 時仍會停止，避免選錯桌面。
- 其餘內容與 0.1.0-dev.43 相同（設定程式、模糊音等），字典與神經模型沿用。
- 從 dev.43 升級時，當下仍由 dev.43 的更新器判斷，偶爾還是可能遇到上述訊息，再按一次更新即可；dev.44 起的更新不會再發生。

## 0.1.0-dev.43（2026-10-06，public-beta）

### 公開摘要

- 新增「靈犀注音設定」設定程式（Linux、macOS、Windows）：從輸入法選單最上方的「設定…」開啟（Windows 另有開始功能表項目），可調整選字方式（神經選字／統計引擎）、提交時補標點、依前文選字與模糊音，並查看更新狀態。
- 新增模糊音：ㄗ↔ㄓ、ㄘ↔ㄔ、ㄙ↔ㄕ、ㄣ↔ㄥ 不分時，開候選可以選到近音的字（附註「近音 …」），原音永遠可選。預設關閉，可在設定程式開啟，或用 0c-update 的 set 指令設定。另有實驗性的「自動修正」，只在上下文明顯支持近音時自動改字，品質仍在驗證中，建議先用「僅供選字」。
- macOS：修正引擎剛啟動時，選取文字後按刪除或 Enter，App 收到英文字 Backspace、Enter 的問題；中文狀態輸入 & 改為全形 ＆；亮色主題下候選窗的近音附註可以看見。
- Linux GNOME：修正組字中開選單重複提交、Fcitx 設定齒輪與 RDP 右 Shift 切換；更新進行中顯示狀態文字。
- 更新：Linux 外殼重啟後會在原程式恢復輸入來源，更新器能承受舊外殼提早關閉管線；macOS 更新生效的核對更嚴格，避免同一登入階段提早回報生效。完整更新驗收矩陣（各平台連續多次、長時間）尚未完成。
- 已知問題：Linux 外殼更新偶爾會回報「有多個 Fcitx5 工作階段」而沒有套用（已發布的 dev.42 也會），再按一次更新即可，沒有資料損壞；原因仍在查。

## 0.1.0-dev.42（2026-10-03，public-beta）

### 公開摘要

- 修正 Linux 閒置更新時輸入法重啟的問題，避免新版沒有載入、更新卡在回復階段。
- Linux 選單清楚標示「已啟用／已停用」及目前更新模式；GNOME 也能直接看出選項狀態。狀態列可點擊重查，操作結果會顯示在選單中。
- 更新尚未檢查或查詢失敗時，顯示實際狀態，不再誤報「已是最新」。
- 修正 macOS 在 TextEdit 移動視窗及 Safari 輸入時的候選窗定位；安全輸入開啟時停止向引擎送出按鍵與前文。
- Linux dev.41 的舊更新器仍有重啟問題，首次升級請用新版套件內的更新器完成一次；之後的排程使用修正後的更新器，不必登出。

## 0.1.0-dev.41（2026-10-03，public-beta）

### 公開摘要

- Linux 更新完整輸入法時可在閒置後自動完成，或從選單手動完成，不必登出桌面；更新期間會短暫重新載入輸入法。
- 更新前等待未完成的組字，完成後核對新版是否生效；檢查失敗時回復程式並保留個人學習。舊版首次升級仍使用原更新流程，升級到此版後才具備新的閒置更新保護。
- Linux 的更新與設定子選單改名為「靈犀注音設定」，與切換輸入法的「靈犀注音」區分。

## 0.1.0-dev.40（2026-10-03，public-beta）

### 公開摘要

- 輸入法選單顯示神經選字與補標點的實際運作狀態：載入中、已就緒、依設定關閉，或模型失效後退回統計選字／照原文送出。
- 修正模型啟動失敗或停止後，診斷資訊仍看似啟用的問題；查看狀態不會啟動模型，也不改動你的設定。
- Linux 選單分開顯示目前狀態與可執行操作，明確標示「啟用神經選字」「改用統計選字」；點擊後顯示操作結果，切換設定會通知是否已儲存、等待完成組字或尚待重新登入。

## 0.1.0-dev.39（2026-10-03，public-beta）

### 公開摘要

- 「他／她」「你／妳」不再依前後文自動改成「她」「妳」：預設一律是「他」「你」，只有你在同一個詞旁反覆手選「她」「妳」，或平常大多這樣寫，才會照你的習慣出字；在那個詞旁改回「他」就停止。
- 按 \ 鍵也會輸出頓號「、」。
- macOS 提供雙擊安裝的 .pkg：依畫面安裝即可，只裝到你的帳號，不需要系統管理員密碼，也不必開終端機。
- macOS「系統設定 → 一般 → 登入項目與延伸功能」的背景項目改顯示「靈犀注音」與 App 圖示。關閉它會停止自動更新，輸入法會提醒一次，也可以從輸入法選單重新開啟。
- 個人詞庫格式更新：之後若回復到舊版，仍可正常打字，但舊版不會讀寫個人詞庫。

## 0.1.0-dev.38（2026-10-02，public-beta）

### 公開摘要

- 三平台公開測試套件已上架；Windows 安裝程式、解除安裝程式及套件內元件由 FUNMULA PTE. LTD. 簽章，並補齊版本與發行者資訊。
- Windows 自動更新程式或排程被移除時會自動重建一次；一週內再次被移除則通知「自動更新已停止」，可從輸入法選單修復。
- 發布前 Windows Defender 掃描安裝程式、ZIP 及套件內 61 個 PE 檔案，未偵測到威脅；Windows 六組 68 項桌面驗收與 dev.37 → dev.38 EXE 升級、解除安裝及還原通過。
- Linux 平台與隔離桌面驗收通過；macOS 平台、UI 測試與 Apple 公證通過，從 dev.37 升級後在 TextEdit 實際組字與 Tab 補全正確。舊版 Mac 手動重裝說明仍適用。

## 0.1.0-dev.37（2026-10-01，public-beta）

### 公開摘要

- 三平台公開測試套件已上架；macOS 以 Developer ID 簽章並通過 Apple 公證，可直接下載或一行安裝。此版 Windows 尚未程式碼簽章；dev.38 起已簽章。
- macOS App 改名為 0c.app，資料搬到 Application Support/0c，原位置保留連結。dev.21 以前的舊版 App 無法自動更新，會停在原版本、不跳通知：請手動執行一次一行安裝，登出再登入，重新加入「靈犀注音」並允許；個人詞庫保留。
- macOS 單按右 Shift 切換注音／英文並保留組字；Caps Lock 開啟時先送出組字，再輸出小寫英文。選單列有「注／0c」圖示，候選窗與 Tab 補字提示放在輸入串正下方。
- 修正所有平台手選候選會改到前面文字的問題，例如「今天」選「天」後變成「金天」；改善 macOS 冷啟動按鍵處理與背景更新工具同步，並修正自動更新中途被中斷的一致性問題。
- Linux 平台與隔離桌面驗收、Windows 六組 68 項及 dev.21 → dev.37 EXE 升級／解除安裝／還原通過；macOS 平台與 UI 測試、公證、Gatekeeper 核對及 TextEdit 真實組字、Tab 補全與提交通過。跨應用程式與較舊系統仍有待驗收項目。

## 0.1.0-dev.21（2026-09-30，public-beta）

### 公開摘要

- Linux 回復時清理未被引擎指標引用的核心版本目錄；回復首次安裝時一併移除自動更新排程、穩定工具副本與更新狀態。
- macOS 的輸入方式名稱改為「靈犀注音」，並開放 Apple Silicon 一行安裝；ad-hoc 簽章、未公證，候選窗焦點與 TextEdit 實際補標點輸出仍待確認。
- Windows dev.20 → dev.21 EXE 更新、Linux 回復整合檢查通過；使用者筆電已背景更新到 dev.21。

## 0.1.0-dev.20（2026-09-30，public-beta）

### 公開摘要

- Windows／Linux 公開測試版開放下載；Linux 建議一行安裝，Windows 提供 EXE 安裝精靈。
- Linux 核心更新後，命令列的 0c-update 也會同步到新版；使用者自行修改過的工具不會被覆寫。
- 修正 Linux 完整安裝後再做核心更新時，回復會被引擎指標擋住的問題；回復時一併還原指標。
- Linux 隔離桌面 14 項、Windows 六組 68 項驗收通過；Windows dev.19 → dev.20 EXE 更新與 Linux 核心更新後回復通過。96 小時持續驗收仍在進行。

## 0.1.0-dev.19（2026-09-30，public-beta）

### 公開摘要

- 下載遇到中斷時會重試並接續下載，改善大檔案下載的間歇性失敗。
- 已在 Ubuntu 26.04 使用者筆電完成一行安裝，並經正式索引完成 dev.18 → dev.19 → dev.20 背景核心更新。

## 0.1.0-dev.18（2026-09-30，public-beta）

### 公開摘要

- 送出時補標點改用雙向 Transformer encoder；未曝光測試上 precision 0.896、recall 0.756。模型只插入標點，不改字。
- 預設自動保持最新：背景準備相容的核心更新，外殼更新或受阻時提醒。
- Windows 工作列右鍵選單與 Linux Fcitx5 選單提供版本、檢查更新、更新模式及暫停；Windows 通知附立即安裝與稍後按鈕。
- 提供一行安裝，先核對工具，再驗證簽署索引與完整套件。
