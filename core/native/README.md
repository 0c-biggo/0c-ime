# C17 輸入核心（#415）

目前支援大千、倚天 41 鍵、許氏、漢語拼音、小鶴雙拼與注音九宮格的組字和退格，以及二進位詞庫的精確和前綴查詢。統計解碼支援整句選字、句尾預測、候選排序與 Tab 補全查詢，可接上能讀寫 `user.json` 的個人模型。Linux 和 macOS 的套件已改用 C 引擎。

## 整句解碼範圍

解碼器使用 `lexicon.Compact` 的系統詞條、已晉升的個人片語及中文自訂詞。接上個人模型後，若單音節輕聲在系統詞庫沒有詞或詞頭，會依 [NeutralParticles](../lexicon/neutral.go) 的順序從其他聲調補入語氣詞。查詢、選字與學習使用補入的輕聲讀音，原始詞庫索引與筆數不變。支援前詞、詞頻與詞對機率內插、讀音權重、非詞疊字保護及搜尋寬度限制。

- `zc_decode_exact` 對應 Go 的 `decode.Decoder.Best(lat, nil, false)`，回傳完整詞的最佳路徑、切詞位置、修正旗標及整句對數分數。
- `zc_decode_prefix` 另依桌面預設規則，用尚未打完的長詞預測句尾。若尾段的 `partial` 為真，詞面只含已輸入音節對應的文字。
- `zc_expand` 產生單一位置的讀音。許氏同鍵的非預設讀音成本為 0.7。聲調選填可展開五聲，成本均為零。模糊音可分別開啟 ㄗ／ㄓ、ㄘ／ㄔ、ㄙ／ㄕ、ㄣ／ㄥ，每次換音成本為 1.2，只列出音節表內的近音。
- `zc_decode_lattice` 和 `zc_candidates_lattice` 接受多列 `zc_reading_row`，每列對應一個輸入位置。傳入的陣列須在呼叫期間保持有效。搜尋沿詞庫前綴展開，`max_cost` 限制每個詞的累計成本。相同詞面經多個讀音到達時取最高分，句尾預測也只計一次。`zc_segment.reading_index` 可查到實際選用的完整詞條，前綴只讀已輸入的部分。
- `zc_candidates_in_context` 依左右文排列指定音節區間的候選。評分會考慮包含候選的長詞，例如替「空氣」的「氣」選字時也計入「空氣」的分數。整句無解時可退回左側上下文評分。
- `zc_complete` 接受要補全的尾段音節與前詞，回傳完整詞與信心分數。傳入目前顯示的詞面可找出字面相符的最佳詞，可能與輸入等長。傳入 `NULL` 則從至少兩個音節找同音的較長詞。有左側音節時改用 `zc_complete_at` 傳入整句與尾段起點，讓補全能比對更正的左鄰。以結果的 `index` 呼叫 `zc_personal_reading` 可讀取系統詞、片語與自訂詞的完整讀音。

## 多輸入框與共用模式

[engine.h](engine.h) 管理同一份個人模型上的多個輸入框。宿主依序呼叫 `zc_engine_open`、`zc_engine_handle` 與 `zc_engine_close`。各次操作由宿主序列化，關閉的 ID 不能再用。`zc_engine_sessions` 可同時取得輸入框總數和正在組字或選字的數量。IPC 的連線歸屬仍須由宿主檢查。

- `start_english` 決定初始模式。開啟 `shared_mode` 時，用 `zc_engine_initial_english` 查詢目前共用模式。只有 `ZC_TOGGLE` 改變共用模式，其他欄位等下一次請求才跟上。Caps Lock 或外殼設成英文時保留該欄的暫時英文，解除後回到共用模式。
- 外殼確認誤觸 Shift 且中間沒有其他操作時，可在切回注音的 `ZC_TOGGLE` 設定 `restore=true`。尚未完成的注音和混打中顯示為注音的按鍵可繼續組音。前文確認與顯示欄數不影響還原，打過字、移動游標或重新設定模式則不還原。
- `zc_engine_set_output_simplified` 同時設定現有與之後開啟的輸入框。宿主仍負責寫入設定檔。[多輸入框測試](../../internal/nativecheck/ipc_simplified_test.go)檢查切換前後的組字和送出文字，[常駐服務測試](../../internal/nativecheck/ipc_host_test.go)另核對每次切換的設定檔。

## IPC 與存檔

在 Linux 或 macOS 執行 `make native-server` 會建置 [Unix 常駐服務](../../cmd/0c-server/native/main.c)，預設輸出到 `build/native/0c-server`，版本由 `NATIVE_VERSION` 指定，預設為 `dev`。Windows 依下方 MSVC 步驟建置 [Windows 常駐服務](../../cmd/0c-server/native/windows/main.c)。三平台對照分別執行常駐服務與可控制時間的 [C 測試程式](../../internal/nativecheck/testdata/ipc.c)。Linux 的套件、系統建置與 macOS App 使用同一個 `native-server` 目標。

- Linux 與 macOS 未指定 `-data` 時依 [版本指標](../../cmd/0c-server/native/redirect.c)讀取 `~/.local/share/zuin/engine.json`，執行指定版本的 `0c-server` 並傳入同一目錄的 `data`。指標無效、缺少必要檔案或執行失敗時沿用原程式。`ZC_ENGINE_REDIRECTED` 避免重複轉交。
- `-check-data -data 目錄` 只檢查資料包。Unix 測試指定隔離的 `HOME` 和 `XDG_RUNTIME_DIR`。Windows 使用獨立的 `LOCALAPPDATA`、`-user` 和測試管道名稱，避免接觸依登入者 SID 命名的預設管道。指定 `-socket` 後若要同時監聽舊端點，另傳 `-legacy-socket`。沒有連線時才計算 `-idle-exit`。
- Linux 未隨附選字模型時，[模型檢查](../../cmd/0c-server/native/remind.c)在背景讀取提醒時間與個人模型配對狀態。只有到期或已有權重但配對狀態改變時才啟動 `0c-update models remind`。啟動後需曾送出文字、經過一小時且沒有組字，才再次檢查。指定個人檔、socket、選字模型或非安裝位置的字典時不會呼叫更新器。
- [安裝變更偵測](../../cmd/0c-server/native/install_watch.c)的 `-install-watch` 預設為 `auto`。只在 Linux 的系統安裝啟用，依建置時的 `ZC_LIBEXEC` 或資料目錄旁的 `distribution.json` 判定，排除個人安裝。可用 `on` 或 `off` 明確指定。停手 `-install-watch-idle`（預設 30 秒）且沒有組字時，每隔 `-install-watch-interval`（預設 1 分鐘）檢查引擎、資料包清單、推論程式和兩種模型清單。檔案換過且連續兩次相同才在背景執行新版的 `-check-data`，核對成功、檔案未再變動且存檔成功才交接。暫時無法執行時最多嘗試 3 次，每次核對限時 2 分鐘。
- `apply_settings` 觸發交接。收到請求時仍在組字的輸入框可繼續輸入，結束後送完回覆並存檔退出。下一個程序由呼叫端啟動。

- [訊框介面](../../internal/nativeipc/ipc.h)使用四位元組小端序長度和最多 1 MiB 的 JSON。每條連線持有自己的輸入框 ID。宿主依序呼叫 `zc_ipc_buffer`、讀寫指定區段，再用 `zc_ipc_advance` 回報完成的位元組數。斷線時 `zc_ipc_disconnect` 只關閉這條連線的輸入框。
- [組字樣式](preedit.c)依詞界、游標、選取範圍和待定按鍵切段。`zc_snapshot.preedit_segments` 的 `bytes` 是該段在 UTF-8 組字字串中的位元組數，`unfinished` 區分未完成的組音與保底注音。回覆須在下次操作前完成序列化。
- [服務](../../internal/nativeipc/service.h)接收宿主提供的路徑、設定、單調時鐘和回呼。`zc_service_open` 先試連新舊端點、取得寫入者鎖或判定唯讀，再載入資料。`zc_engine_reset_personal` 清除各欄的學習、前文和撤銷紀錄，保留自訂詞和目前組字。清除前正在組字的內容提交時不再學習。
- `open`、`health` 回報 [`zc_engine_settings`](engine.h) 的輸入選項、閒置按鍵清單及載入時的資料包雜湊、英文詞表版本和詞數、前文權重。未附英文資料包時 `english_pack` 為 `prototype`。宿主另以 `zc_ipc_options.info` 提供版本和模型狀態。
- [Windows 具名管道](../../internal/nativeipc/pipes.h)使用同一個 I/O 完成埠處理新舊名稱。`zc_pipes_open` 依目前使用者 SID 設定權限，兩個名稱均須能建立第一個實例。`zc_pipes_step` 每次處理一個完成通知或逾時，檢查存檔與交接。交接失敗時保留監聽、寫入者鎖與記憶體內的修改。`zc_pipes_close` 取消並收完進行中的 I/O，再釋放連線。[Windows 程序](../../cmd/0c-server/native/windows/main.c)另透過控制事件通知主迴圈存檔，寫入設定使用與更新程式共用的 [settings-write.lock](../../cmd/0c-server/native/windows/settings.c)。
- [Unix 端點](../../internal/nativeipc/unix.h)由 `zc_unix_open` 同時監聽新舊名稱。宿主以 `zc_service_flush` 初始化學習時間，接著用 `zc_unix_step` 處理就緒的連線和到期存檔，傳入 Unix 秒數更新個人模型。交接會等組字結束、回覆送完才斷線存檔。寫入失敗時恢復服務，保留寫入者鎖和未存資料。結束時先 `zc_unix_close`，再 `zc_service_free`。
- Unix 執行 `make native-api`、Windows 執行下方的 `go build`，在同一目錄建置 Go 的 `0c-update`。只有 `api.json` 開啟本機 API 且詞庫可寫時，C 服務才啟動它的 [HTTP 與 MCP 監聽程序](../../cmd/0c-update/api_serve.go)。該程序驗證權杖，以繼承的 Unix socket 或 Windows 私有管道傳遞[詞庫請求](../../internal/nativeipc/api.c)，由 C 服務與逐鍵操作依序處理。私有連線採用四位元組小端序長度，最多 16 MiB，可容納附有復原批次的大型常用語回覆。公開 IPC 上限仍為 1 MiB。私有連線不阻止閒置退出，斷線後監聽程序一併結束。
- [一次性離線詞彙指令](../../cmd/0c-server/native/offline.c)使用 `0c-server -vocab-offline <user.json 路徑> [資料包目錄]`。只用第一個路徑定位同目錄的鎖與詞彙檔。標準輸入為單一 JSON 請求，標準輸出為含 `vocab` 的回覆。拿鎖前遇到競爭回傳退出碼 20，更新器可轉送，其餘錯誤不重送。此模式不開啟 IPC、模型與學習檔。[測試](../../cmd/0c-update/vocab_test.go)已納入 `make test-native`。
- [詞庫管理](../../internal/nativeipc/vocab.c)支援[現行指令](../proto/vocab.go)及[標音與排名](vocab_query.c)。`count` 是有效詞數，`stored` 是檔案內的總詞數，`total` 是分頁前符合查詢的詞數。[詞條修改](../../internal/nativeipc/vocab_edit.c)透過 `zc_engine_edit_custom` 檢查舊讀音與批次，成功後立即嘗試存檔。交接時會重試未寫入的資料。
- [學習管理](learned.h)可將片語轉成自訂詞，移除或停用學習。`zc_engine_learning` 回傳這次變更的復原編號，沒有異動時為 0。引擎在記憶體保留最近 20 批，超過 600 秒或清除學習後失效。這份紀錄與自訂詞檔內的 50 批復原紀錄分開。
- [排名與標音](vocab_query.h)在第一次查詢時才建索引。`zc_engine_rank` 使用與打字相同的整句解碼及候選置頂規則，整句輸出與候選第一名可能不同。用 `free` 釋放結果的 `output`。`zc_engine_annotate` 只查系統詞庫，字元借用傳入的字串，用 `zc_annotation_free` 釋放結果。

## 輸入樣式與全形

宿主把 [`inputstyle.Rules`](../inputstyle/style.go) 的 JSON 物件交給 [`zc_apply_style`](input_style.c)。版本 1 的規則須完整，候選每頁 8、9 或 10 項。驗證通過才更新 `zc_options.style` 和每頁筆數。未指定樣式時保留全零的 `style`。選字位置、欄數、Esc、空白與選字後的游標移動由宿主另設。

- `zc_style_keys` 產生外殼在注音模式且沒有組字時要接收的可見 ASCII 鍵。依各輸入框快照的 `full_width` 選用 `idle_keys_full_width` 或 `idle_keys`。切換中英文或提交都保留字寬。
- 連按 Tab、Shift＋Tab 或上鍵輪換候選時，沿用第一次打開的清單。新酷音的 Tab 保持字面不變，在句中切換游標處的詞界，在句尾循環可行的斷詞。搜尋上限為 64 種切法、2,048 個節點。
- [逐鍵及固定案例](../../internal/nativecheck/ipc_style_test.go)涵蓋五種預設樣式、自訂規則、無樣式及無效規則。[Unix 服務對照](../../internal/nativecheck/ipc_host_test.go)另從 [設定檔](../../internal/nativeipc/settings.c)載入樣式，核對指紋與按鍵行為。切換繁簡時透過 [共用設定鎖](../../cmd/0c-server/native/settings_unix.c)重讀、寫入暫存檔並替換原檔。

## 按鍵與組字

[session.h](session.h) 提供獨立於平台的組字狀態。每個輸入框呼叫一次 `zc_session_new`，共用個人模型與語言模型。依序把 `zc_request` 交給 `zc_handle`，用畢呼叫 `zc_session_free`。宿主須序列化共用模型的操作。每次互動前呼叫 `zc_personal_advance`，讓所有輸入框使用相同的時間。

- `ZC_KEY` 接受可見 ASCII、空白和 [proto](../proto/proto.go) 的具名鍵。支援逐鍵組音、退格、游標移動、插入與刪除、標點、候選翻頁與數字選字、手選鎖定、一般 Tab 補全、連按聲調及可選的錯音提示。一般中文候選開啟時，Esc、退格與 Delete 先關閉候選。Enter 確認反白項目，再一次 Enter 送出組字。
- `zc_snapshot` 回傳是否處理、組字、未完成讀音、Unicode 字元與 UTF-16 游標、候選頁、提示與本次提交文字。字串在下一次操作前讀完。宿主即使收到 `handled=false` 也要先處理非空的 `commit`，例如英文單字完成時仍須把空白交給應用程式。
- Enter 依畫面送出，失焦用 `ZC_COMMIT` 只送出已組好的文字。`ZC_CANCEL` 取消整段，`ZC_UNDO_LEARN` 撤銷最近一次中文提交的學習。私密輸入在整次組字期間禁止學習。可用 `ZC_PAUSE` 暫停，`ZC_MODE`、`ZC_TOGGLE` 與 `ZC_CAPS_LOCK` 控制中英文模式。
- 大千排列可用 `mixed_input` 開啟[中英混打](mixed.c)。按鍵暫存到聲調或文字邊界，再依中文詞庫、英文字典和 [英數詞表](../english/alnum.tsv) 切分。例如 `hellosu3` 組成「hello你」，`GT1030` 會把先前的「版」還原成數字。↓ 可選回原按鍵。快照用 `reading_hint` 和 `suggestion_edit` 提供數字讀音與英文替換範圍，位置以 Unicode 字元計算。
- 混打時移動游標可保留未完成的注音，移回後可繼續組音。原樣注音可用 ↓ 改調或選回原鍵。只有詞頭的讀音先照原樣顯示，後續音節可成詞時再一起解碼。在詞中插入英數會保留兩側的字，刪除分隔文字後重新解碼。
- 混打的阿拉伯整數會參考[語料統計](../../data/README.md)選字。單獨一個音節後接數字時參考數字前常見的字。數字後的首字、候選與補全按位數查表，前面還有漢字時也參考跨數字的搭配，例如「路 3 巷」「共 3 項」。前文只有數字且位數統計支持首選時，單字神經重排沿用缺少前文的短句權重上限。舊資料包與未收錄的搭配仍以中文數詞的平均機率估計。
- 中文數字也能用上面這份統計。例如「路」和「巷」隔著數字都常接「號」，「路」也常接「巷」，因此可辨認「中山路三巷」。[解碼前](adapt.c)先看數詞兩邊的完整讀音，依左方詞或連續編號逐字計分，讓「三巷五弄」能和「三項舞弄」競爭。沒有搭配時，單打「三項」「舞弄」照舊。見[門牌與量詞回歸](../../internal/nativecheck/ipc_number_corpus_test.go)。
- 許氏同鍵的兩個讀音會一起參與解碼。以測試詞庫為例，`aj` 單打顯示「次」，後接「你好」時改為「欸你好」。手選「欸」會鎖定並學習 ㄟˋ。
- 用 `fuzzy_select` 和 `fuzzy_auto` 指定可手選和可自動換音的配對。兩者都接受 [zhuyin.h](zhuyin.h) 的位元遮罩，預設關閉。自動修正也提供手選。候選中的同字優先歸原音，近音最多評分 60 個不同詞面，第一頁為近音預留至多三格。`notes` 回傳近音讀音，`corrected` 回傳組字區的自動修正範圍。
- 四至八字的整詞選單另列聲調相同、整詞只增刪或替換一個注音符號的詞，不需開啟模糊音。從實際輸入展開，排除錯音修正詞條，取最多 32 個詞面。與原音、模糊音重複時保留較早列出的項目，兩類近音共用第一頁的預留格。
- [句尾近音提示](phonetic.c)以系統詞頻和前文比較原詞與單一符號改動後的詞。排除完整的原音詞、罕用目標詞和會改動手選內容的詞。Enter 提交原文，Tab 才接受，緊接著按退格或 Escape 會還原原文和手選鎖定。私密輸入和暫停學習時不顯示。
- [模糊音自動修正](fuzzy.c)先處理原音無法解碼的音節，再逐段比較原音和近音。扣掉換音成本後，近音須領先 6 分，單音節再加 3 分，每多換一個位置再加 1 分。神經重排先處理原音，近音與統計首選比較，未修正的區段保留重排結果。離線評測可用 `zc_auto_policy` 指定各項門檻及神經改選後的額外門檻（預設 0）。手選鎖定不會被自動修改。只改選修正詞的一部分時，保留其他片段的顯示字、讀音與修正標記。跨音手選與自動換音的區段都不學習。推翻詞庫標記的錯音修正時，拒絕次數記在原本修正詞條的讀音上，包含省調輸入。
- 大千排列開啟 `toneless` 後，`sucl` 可直接組成「你好」。空白指定一聲，組字中的 `'` 可切開音節，例如 `vu'0` 輸入「西安」。聲調選填預設會停用中英混打。手機可另開啟 [mixed_with_toneless](#觸控候選列)。含省調的同一起訖位置在整句搜尋時最多保留 64 個詞條，手選鎖定和原音選單不受此限制。送出時用可還原的詞庫讀音學習。
- 單獨一個省調音節會參考[含詞內用量的字頻](charfreq.c)。宿主可在載入詞庫和語言模型後呼叫 `zc_charfreq_new`，透過 `zc_options.chars` 共用唯讀字頻表，所有輸入框結束後呼叫 `zc_charfreq_free`。省略此選項時，開啟聲調選填的輸入框各自建表及釋放。
- `selection_keys` 設定選字鍵，`candidate_page_size` 選擇 8、9 或 10 項，`candidate_columns` 設定欄數，`candidate_before_cursor` 優先從游標前選字。可用 Tab 切換詞長、方向鍵跨頁與跨詞長、j／k 移到相鄰詞。選字鍵優先。宿主可用 `ZC_CANDIDATES`、`ZC_PAGE`、`ZC_DISPLAY`、`ZC_SELECT` 和 `ZC_CLOSE` 操作選單。
- 組字尾端可用 Tab 預覽同音改寫，例如「小龍 → 小籠包」。預覽時 `suggestion_edit` 回傳替換範圍。再次 Tab 或 `ZC_ACCEPT` 接受，直接 Enter 送出原文。`style.tab` 不是預設時，Tab 用來斷詞或換字，中文補全與改字提示改用句尾的 → 接受，快照的 `suggestion_right` 為真，外殼把提示列的按鍵標示換成「→」。混打的英文補字仍用 Tab。用 → 回到句尾後，接著的 → 不接受提示，按過別的鍵才恢復。
- `ZC_PINYIN` 使用[漢語拼音](pinyin.c)。按 1～5 指定末音聲調，空白預設為一聲，開啟 `toneless` 後空白送出整段。輸入 `xian` 保留一個音節，`xi'an` 強制切開。像 `fangan` 這樣有多種切法的字串會和游標左側的中文一起解碼。按聲調或空白時無法完成的拼音會留在組字區，按 Enter 則照字面送出無法切分的字串。
- `ZC_XIAOHE` 使用小鶴雙拼，每兩鍵預覽一個拼音，例如 `nihc` 顯示 `ni hao`。開啟 `toneless` 後第二鍵立即轉換，緊接的數字可補聲調，退格會留下第一鍵。兩種排列都使用拼音顯示候選讀音。[逐鍵對照](../../internal/nativecheck/pinyin_test.go)涵蓋全部鍵盤拼法、無效鍵對與固定快照。修改 Go 鍵盤表後，在專案根目錄執行 `go run scripts/native_pinyin_table.go > core/native/pinyin_table.h` 更新內附表。
- `zc_options.kind` 選擇輸入法種類，與注音排列無關。`ZC_KIND_QUICK`（速成）和 `ZC_KIND_CANGJIE`（倉頡）在各平台是另外兩個輸入法，不是注音的鍵盤排列。
  - 詞庫：資料包的 `zigen/` 子目錄放 `quick.bin` 和 `cangjie.bin`，有自己的清單，由 [cmd/0c-zigen](../../cmd/0c-zigen/main.go) 產生，格式與 `lexicon.bin` 相同，讀音欄放[字根碼](roots.h)。第一次開啟該種類的輸入框時才載入和驗證，缺少或損壞時只有該種類不能用。倉頡只有單字，`PRW` 欄放相對字頻，用來排候選。
  - 開啟：`open` 請求加 `"kind":"quick"` 或 `"cangjie"`，同一個引擎可同時有各種輸入框。外殼要看到回覆的 `info.input_kind` 相同才能收字，舊引擎會忽略 `kind` 並開成注音。中英共用模式和簡體輸出不分種類。
  - 速成：滿兩碼收成一個字，一碼的字按空白收。收字後列出候選，按數字選定，不選就由整句決定。候選不只一頁時按空白翻頁。查詞、整句解碼、手選和回頭改字與注音共用。
  - 倉頡：一次送一個字。碼有對應的字時馬上列出，空白送反白的字，數字選字。兩碼以上會在後面附上猜測，並標出正確的碼。沒有字的碼按空白才列出猜測。猜測依前文排序，同碼字不受影響，匯入的碼表也一樣，見[打字規格](../../docs/zigen-tables.md#打字)。忘記的字根可以打 `*`，字送出後在 `notices` 提示它的字根。標點會先送前一個字，再直接送出。
  - 程式：[zigen.c](zigen.c) 是共用部分與速成，[cangjie.c](cangjie.c) 是倉頡。新增只適用注音的選項時，要在 `zc_root_options` 關掉。靈犀字根的六種輸入法共用自訂詞和常用詞紀錄，只用於中文補全。各種碼表仍獨立解碼，不能標示加詞，也不使用神經選字。

## 注音九宮格

[九宮格](nine.c)預設用聲調鍵分音節。外殼送 `ZC_SYMBOL`，把同一顆鍵上的注音放進 `group`。例如依序按「ㄇㄋㄜㄝ」「ㄍㄐㄞㄧ」「ˊˇˋ˙」，最後一鍵表示省調，第一個音節可能是「你」或「米」。只送一個聲調就指定該聲，空白送 `ˉ`。長按選定單一注音時讓 `group` 留空，把符號放在 `key`。接不上目前音節的鍵回傳 `handled=false`，不增加退格次數。

- `snapshot.nine` 列出待定鍵的拼法，完成後列出游標前一個多音音節的讀音與目前選項。讀音依系統詞庫的單音節機率排序，同分依鍵組順序。最多保留 12 個拼法，省調時展開五聲。所有拼法都算原音，依前後文選字。
- `zc_reading_at` 與 `zc_nine_at` 可查任意位置。用 `ZC_NINE_READING` 的 `index` 和 `key` 固定讀音，待定的鍵仍可往後接。用 `ZC_BACKSPACE` 刪除一顆待定鍵，完成音節後則刪除整個音節。
- `zc_preview_pending` 查詢完成待定音節後的候選，保留原組字。用 `ZC_FIX` 的 `index`、`length` 和 `key` 直接點選詞，詞面不符合時保留原輸入並回報提示。
- [逐鍵對照](../../internal/nativecheck/nine_test.go)包含「你好」和「米粉」的上下文切換、讀音與學習紀錄。

### 九宮格自動切字

建立 session 時設定 `zc_options.nine_segment=true`，就能連續輸入鍵組。[自動切字](nine_segment.c)會依上下文重切音節。以測試詞庫為例，按 `8 2 3` 顯示「先」，再按 `9` 改切成「西安市」。按下聲調鍵會保留切點，退格時先解除聲調，再逐鍵刪除。按 Escape 只清除尚未固定的九宮格音節，有開啟候選時先關閉候選。

- `snapshot.nine_segments` 包含 `nine_count` 個音節。每個音節記錄組字位置 `at`、第一顆鍵的位置 `key`、鍵數 `keys`、顯示讀音，以及有無按過聲調鍵、固定讀音和未完成的開頭。鍵的位置只計入九宮格的注音鍵。陣列由 session 保管，有效期限和快照字串相同。
- `snapshot.nine` 提供第一個尚未固定音節的拼法，先列目前的鍵數，再列其他可用鍵數。外殼可用 `ZC_NINE_READING` 傳入第 i 項的 `readings[i]` 和 `keys[i]` 作為 `key` 和 `length`。若 `pending` 為真，選擇開頭後還能繼續打。
- 候選與 `ZC_FIX` 只在指定音節範圍內重新切字。選取後固定該詞用到的鍵與讀音。例如選「西安」可以把原本「先」的一個音節拆成兩個。無法組成該詞時，保留原本的鍵和切點。

## 觸控鄰鍵容錯

外殼以 `ZC_SYMBOL` 送出單個注音，在 `key` 放入按中的符號，`neighbors` 和 `near_count` 提供鄰鍵及其相對成本。呼叫結束後外殼即可釋放陣列及字串。設定 `zc_options.spatial.weight` 大於零才會啟用[觸控修正](spatial.c)。

- `max_cost` 限制加權前的成本，預設 8。替換成本為 `weight × cost + penalty`。候選中的觸控修正以 `corrected` 標示。
- `missed`、`swap`、`repeat`、`rejoin` 分別設定漏按、相鄰鍵對調、多按一次、替換鄰鍵後重新組音的成本。各項設為零時關閉。大千聲調選填另可開啟 `abbreviation`，讓單一聲母或介音代表完整音節。
- [重新組音](merge.c)會比較末尾五個原始音節內的切法。用 `zc_typed_at` 取得合併前的一到三個音節。例如「ㄋㄧˇㄠㄏˇ」可以顯示「你好」，按退格只刪除最後輸入的「ㄏˇ」。見[逐鍵對照](../../internal/nativecheck/spatial_test.go)。

## 觸控候選列

[觸控請求](../../internal/nativecheck/ipc_touch_test.go)沿用桌面輸入框。IPC 的 `word` 對應 `zc_request.key`。

- `complete`（`ZC_ACCEPT_COMPLETION`）先嘗試完成末音，重新計算補全。只有整個詞與請求相同才補上後半段並鎖定，過時或同音改寫的建議回傳 `handled=false`。
- `literal`（`ZC_LITERAL`）將結尾的 `length` 個已輸入音節和待定注音換成指定文字，最多 48 個 UTF-8 位元組。合併的音節照合併前的數量計，不能從中切開。[尾端復原](literal_tail.c)保留最近 16 次替換。游標在句尾且該段文字仍在原處時，退格會還原音節、未完成的注音與鄰鍵資訊。送出或取消時清除紀錄。
- `commit`（`ZC_COMMIT`）帶有指定整句時，若與畫面不同，引擎會限定每個位置的文字重新找斷詞，沿用一般提交的學習規則。使用者主動選回另一句時加上 `on=true`，整句會比照接受提示鎖成手選，下次直接出現。已有手選、候選開啟或無法對齊時，回傳 `handled=false` 並保留組字。省略文字時仍按失焦規則提交。
- 手機可同時啟用 `toneless`、`mixed_input` 和 `mixed_with_toneless`。以 `ZC_SYMBOL` 輸入的注音可省調，接著以 `ZC_KEY` 輸入字母會先完成注音再走混打。Backspace 和 Escape 直接編輯未完成的注音。

## 文件前文與聯想詞

- 每個輸入框分別以 `ZC_CONTEXT`、`context_enabled=true`、`on=false` 宣告支援前文確認。提交快照帶有非零 `context_id` 時，外殼確認送出的文字仍緊鄰游標左側，才在同一輸入框開始下一次組字前送 `ZC_CONTEXT`、`on=true` 和該次的 `context_id`。換欄位或無法確認時送 `on=false` 清除。私密輸入、暫停、確認碼錯誤或重複確認都會清除前文。`document_context_off` 可停用確認。
- 統計選字和補全只在組字開頭使用確認過的末詞。`zc_options.document_weight` 控制末詞與句首機率的混合，宿主可傳入桌面預設值 0.1。值為零或超出 (0, 1] 時停用這項評分。用 `zc_set_document_weight` 更新現有輸入框。
- 沒有組字或開啟中的選單時，`ZC_PREDICT` 最多列出八個[聯想詞](predict.c)。有已確認的末詞時合併系統與個人詞對，否則列出句首詞並標示 `kind="start"`。下一次互動用 `ZC_SELECT` 的 `index` 傳回候選 ID。私密輸入、暫停與英文模式不列出聯想詞。見[逐鍵對照與固定快照](../../internal/nativecheck/predict_test.go)。

## 送出時轉簡體與加空格

`zc_options.output_simplified` 預設關閉。可用 `zc_set_output_simplified` 在組字中切換，快照的 `output_simplified` 回報目前設定。組字、候選、文件前文和學習使用繁體。送出時先補標點，再依字典和「著、乾、瞭、沈」的讀音轉簡體，最後補空格。要單獨轉換 UTF-8 文字可呼叫 [zc_tw2s](zhconv.h)，回傳的字串由呼叫者 `free`。見[字典和逐鍵對照](../../internal/nativecheck/simplified_test.go)。

`zc_options.cjk_latin_space`、`cjk_digit_space` 分別控制漢字與半形英文字母、數字之間的空格，預設都關閉。數字後的半形百分號視為數字的一部分，例如「有50%的人」送出為「有 50% 的人」。[輸出處理](output.c)只檢查同次送出的文字，保留組字畫面和學習用的原文。私密欄位不加空格。「我的片語」內部不加空格，轉簡體後也適用，與前後文字的交界仍依設定處理。見[逐鍵對照](../../internal/nativecheck/output_test.go)。

## Emoji、符號與注音文

- 預設按等號開啟 Emoji 選單，第一項是等號。`disable_emoji` 可停用捷徑，`hide_equals` 只隱藏第一項的等號。倚天排列的等號仍打注音，大易的等號打符號，後面再按 Tab 才開此選單，按 Shift＋Tab 開符號選單。私密欄位不開啟此選單。Tab 和 Shift＋Tab 在 Emoji、顏文字與「我的片語」間切換。片語需要開啟 `vocab_keys` 且詞庫內有片語。
- 反引號開啟[符號選單](palette.c)，再按一次打出反引號。Shift＋'（核心收到的字元是 `"`）也開同一個選單，全鍵面通用，第一頁「常用」以原始定義的「；」打頭、後面是方向鍵符號，不列「最近」；反引號照舊從「最近」或「標點」開。`symbol_menu_key` 選呼叫鍵（`ZC_SYMBOL_MENU_BOTH` 預設、`ZC_SYMBOL_MENU_SHIFT_APOSTROPHE`、`ZC_SYMBOL_MENU_BACKTICK`），被關掉的入口照原行為。微軟標點習慣、半形設定、全形模式與英文模式下 Shift＋' 不開選單。分類可用 `symbols.txt` 自訂：宿主以 `symbol_file` 回呼提供內容（與設定檔同層，格式見 palette.c），開選單時呼叫，改檔下次開表生效；不存在、空白或格式壞掉時用內建目錄。游標在符號上時按 ↑ 會開啟該符號所在的分類，選取後替換原符號。↓ 列出同組寫法。`shift_symbol_halfwidth` 和 `all_symbols_halfwidth` 控制符號鍵打半形，`ctrl_punct` 允許 Ctrl＋標點鍵打全形。
- 宿主顯示 `zc_snapshot.items`、`kind` 和 `columns`，選取時以 `ids[i]` 作為 `ZC_SELECT` 的 `index`。最近使用順序會改變位置，不能從頁碼推算 ID。片語標籤只顯示前 24 字以內的摘要，選取時插入完整內容。含換行的片語會連同組字直接提交。
- Emoji 和顏文字共用 64 項紀錄，符號另存 10 項。選取分數每 14 天減半，超過前一項的 1.5 倍才往前移。宿主透過 `zc_personal_advance` 提供秒數，選單紀錄有變更時 `personal_changed` 為真。私密欄位隱藏最近使用的符號。暫停學習仍可查看順序，兩者皆不更新紀錄。
- 組字中可直接輸入單一可列印字元，例如混打英文後接漢字或 Emoji。判斷依 Go 的 `unicode.IsPrint`，更新 Unicode 版本時在專案根目錄執行 `go run scripts/native_print_table.go > core/native/print_table.h` 重建[字元表](print_table.h)。
- 組字內移動、刪除與重選以[完整字素](grapheme.c)為單位，游標仍同時回報 Unicode 字元和 UTF-16 位置。緊接著按退格可移除整個剛插入的顏文字。Unicode 屬性表已內附，升級 Go 參考實作的字素版本時可在專案根目錄執行 `python3 scripts/native_grapheme_table.py` 重建。見[逐鍵對照及固定快照](../../internal/nativecheck/palette_test.go)。
- 大千混打時，選「我2 」的「2」改成「ㄉ」，提交後會記住「我」後面單打 2 接空白的偏好。改回原鍵或漢字後提交可清除偏好。句首原本能出字的單鍵維持原來行為。見[注音文學習](zhuyin_keys.c)與[前字、神經重排和反悔測試](../../internal/nativecheck/zhuyin_keys_test.go)。

## 神經選字與補標點

[neural.h](neural.h) 只處理宿主提供的模型字表、輸入與分數。`zc_vocab_new` 讀取各套件的 `vocab.json`，可在建立索引後釋放原始位元組。所有使用者結束後呼叫 `zc_vocab_free`。

- `zc_nbest_lattice` 依整句文字去重，回傳分數、切詞、非詞疊字及弱前綴標記。每個前詞保留 1 到 16 條路徑，組字重排取前八名。續打時另鎖住先前的顯示文字搜尋延伸詞，句尾可依模型設定擴充輕聲候選。
- `zc_score_sequence` 接受 2 至 16 個不同的整句候選。音字模式接受 2 至 32 個音節，文字模式預設用於有前文的單音節。九宮格有多種拼法時，讀音模型只能在統計首選的拼法內換字。宿主明確設定 `text_any_length` 後，可用整句文字評分跨拼法選字。依套件設定處理輕聲與未知聲調。桌面目前仍讓省調輸入走統計解碼。回呼接收 `qsel_score_packed` 的小端序資料，所有分支通過檢查後才寫入分數。失敗時保留統計首選。
- `zc_decide` 將統計對數分數加上加權後的神經分數，超過首選的差距必須大於門檻才換字。除首選外可排除受保護的候選。另回傳次佳候選、與次佳的差距 `gap`，以及領先統計首選的分數 `gain`。
- 把 `zc_rerank_options` 借給 `zc_options.rerank` 即可在組字時逐段評分。只在統計首選等於原顯示時才重排。個人更正、手選詞和代名詞習慣仍有效。無補全時，與次佳的差距小於 `hint_gap` 就提示次佳候選，可用 Tab 接受。模型換了字、領先統計首選又不到 `hint_gap` 的 1.5 倍時，改為提示原句。`context_runes` 控制前文長度，隨附模型取已確認的文件前文和組字內前面各段的末 64 字。開啟 `digit_context` 後，外殼在沒有組字時可用 `digit_known=true` 和 `digit_before` 告知游標前是否為半形數字，無須傳回實際數字。
- 每次組字只快取成功的分數。宿主可在背景完成評分後，在輸入執行緒呼叫 `zc_rescore` 再以 `ZC_VIEW` 讀取畫面。開著候選、有手選、暫停、私密或其他輸入框已更新個人模型時，不接受遲到的結果。
- 自動補標點（Beta）預設關閉。啟用時把 `zc_punctuator` 借給 `zc_options.punct`。提交後只在兩個漢字之間插入標點，學習依原文。私密、暫停、英文或超過 256 字時不評分。任一窗口失敗、分數無效或插入位置不合規都送出原文。
- [套件載入](../../internal/nativeneural/package.h)另連結 `package.c`、`digest.c` 與 `internal/nativedata/files.c`。選字使用 `zc_package_open_digest(dir, zc_data_digest(data))`，依載入時的字典配對，避免檔案更換後配到不同版本。只有字典清單路徑時亦可使用 `zc_package_open(dir, dictionary_manifest)`。補標點傳 `NULL`。載入時驗證套件欄位、字表、選字字典配對及 qsel 的種類、來源和完整資料段雜湊，失敗回傳 `NULL`。用 `zc_package_worker` 取得啟動參數，複製 `zc_package_select` 或 `zc_package_punct` 回傳的設定再填入評分回呼。設定借用套件的字表，所有輸入框和程序結束後才呼叫 `zc_package_free`。
- [Unix 常駐服務](../../cmd/0c-server/native/models.c)優先取資料包旁 `neural/` 的套件，其次取個人資料目錄 `models/<字典雜湊>/`，各自尋找 `select` 和 `punct`。推論程序依序找 `neural/0c-neural` 與引擎同目錄的 `0c-neural`。`-neural-package`、`-punct-package` 和 `-neural-worker` 可分別指定路徑。選字預設限時 100 毫秒，補標點預設 150 毫秒，由 `zc_punctuator.begin` 在第一個窗口開始前設定整段共用的時限。
- 常駐程序使用 `zc_package_prepare` 驗證清單及字表，背景啟動時再驗證模型資料段和握手。就緒前使用統計選字、原文提交。`health` 和 `open` 分開回報啟動設定、即時狀態和失敗代碼。選字和補標點可各自退回。
- [推論宿主](../../internal/nativeneural/worker.h)連結上述套件載入檔案、`worker.c` 和對應平台的 `process_posix.c` 或 `process_windows.c`。路徑一律傳入 UTF-8，Windows 端轉為 UTF-16。每個模型各用一個 `zc_worker`。在輸入執行緒外用 `zc_worker_open` 啟動 `0c-neural`，傳入已驗證的模型雜湊。以 handle 為 `host`，依模型指定 `zc_worker_score` 或 `zc_worker_punct`。一次評分開始前呼叫 `zc_worker_begin` 設定毫秒時限，補標點的多個窗口共用時限。程序異常時回退，最後呼叫 `zc_worker_close` 回收。
- [背景啟動](../../internal/nativeneural/supervisor.h)另連結 `supervisor.c`。Linux 和 macOS 使用 pthread，Windows 使用 `_beginthreadex`。用 `zc_supervisor_new` 啟動，每次請求由 `zc_supervisor_begin` 取得已設時限的 worker，回傳 `NULL` 時照統計結果或原文送出。一般失敗冷卻 3 秒，缺執行檔等 10 分鐘，每小時最多重啟 30 次。最後由 `zc_supervisor_free` 回收背景執行緒與程序，借出的 worker 不另行關閉。

## 個人打字學習

以 [zc_personal_new](personal.h) 建立空白模型，用 `zc_decoder_set_personal` 接到同一份詞庫的解碼器。多個輸入框可以共用模型，宿主須確保更新期間沒有其他讀寫。每次互動開始時呼叫 `zc_personal_advance` 傳入 Unix 秒。計數按整點衰減，時鐘倒退時不回推。

- 確定提交後，將整條路徑的 `entry.index` 和來源依序交給 `zc_personal_learn`。一般提交與手選的詞頻權重都是 0.25，接受補全為 0.5。手選與補全另會記住選用的讀音。只有明確手選多字詞才會建立跨日偏好。
- 宿主將未完成的前綴、經模糊音到達的詞等不學習的區段標成 `ZC_SKIP`。這些區段不計次，下一個詞從句首重新計算。若相鄰的手選需要參考近音，可在 `zc_commit.context` 提供整句的已解析讀音，`context_len` 設為音節數，沒有讀音的格子留空。一般提交之間不相連，點選聯想詞時另呼叫 `zc_personal_follow`。
- 整句解碼與候選排序依讀音分配計數。遇到完整長詞時限制短詞的同音候選總機率，避免短詞越用越常拆開長詞。Tab 補全的信心使用系統先驗與近期、長期使用證據，長期證據每日增量有上限。`zc_personal_usage` 可查詢詞頻、詞對與使用證據。
- 手選或接受補全時，和緊鄰的左詞合成最多四字的暫定片語。合格的組合第二次出現時，即使是一般提交，也會晉升。已在系統詞庫或自訂詞庫的詞不重複加入。以後相鄰分段合成這個片語時，按片語計次。
- 用 `zc_personal_commit` 的 `selected` 傳入被長詞包住的手選區間。手選更正依讀音及左右鄰音節生效，跨分詞逐字比對，保留最近的 2048 筆。組字期間的手選暫時蓋過同一讀音和左右鄰音的舊更正。若手選的詞已停止學習，該次手選只遮住舊更正，不加分。用 `rejected` 傳入被推翻的自動修正，重疊區段不學習。相同詞面與讀音被拒絕兩次之後，解碼、候選與補全會略過這筆修正。
- `zc_personal_remove` 清除指定詞及其相關片語、詞對與偏好。傳入 `forget=true` 也會阻止被動重學，直到明確手選或呼叫 `zc_personal_relearn`。提交、聯想、移除與重新學習可要求回傳 `zc_undo`。用 `zc_personal_restore` 逐項還原一次，最後呼叫 `zc_undo_free`。若復原前已有計數被清理、移除或衰減，總詞頻和前文計數只扣掉各詞及詞對仍有的量。重設或成功重載後，先前的撤銷紀錄失效。
- `zc_personal_reset` 清除模型內容。釋放前先解除所有解碼器的連結或釋放解碼器，再呼叫 `zc_personal_free`，最後關閉詞庫。

## 英文與代名詞

- 宿主把解封後的 `english/words.bin` 交給 [zc_english_open](english.h)，將回傳的詞典設為 `zc_options.dictionary`。支援桌面 `0cEN` 格式 1、2。多個輸入框可共用一份索引，最後一個輸入框釋放後呼叫 `zc_english_free`，再釋放原始位元組。詞典為 `NULL` 時仍可查詢個人詞。
- `zc_english_prefix` 與 `zc_english_correct` 最多回傳 32 筆。混打使用同一份詞典並隱藏僅來自語料的短詞。詞頻字典的修正排序考慮相鄰鍵、字母交換、重複字母、縮寫撇號及詞頻。個人詞依有效使用量合併，保留大小寫並去重。
- `zc_personal_english` 接收提交後的最終詞和來源，每次提交最多 64 個不同的有效詞，同一詞每天最多確認兩次。系統輔助輸入只更新既有使用量。一般詞至少三次、跨兩天，可疑拼法至少八次、跨四天，實際判斷採衰減後的次數。保留最多 1024 筆，用 `zc_english_lookup` 取得是否達門檻和顯示拼法。組字提交時會呼叫 `zc_english_suspicious` 判斷是否接近常用字。直接提交學習事件的宿主要自行傳入該旗標。
- 選用 `english_autocomplete` 時，英文模式從第二個字母起列出建議（直排最多六筆；多排、橫排跟著每頁候選數，只有一頁）。上下鍵移動（多排或橫排時也用左右鍵逐項移動，第一項的左鍵和最後一項的右鍵仍交給程式），Tab 接受，退格可還原接受前的拼法，Esc 收起建議。Enter 依畫面提交。單獨輸入的英文詞以空白結束時才建立觀察。混打在游標編輯後逐字判斷來源，排除網址、路徑和缺少輸入來源的片段。
- 代名詞在中文提交時更新。鄰近六音節內的多字詞可當線索。明確選取變體至少兩次且占比達三分之二，或整體至少五次且占比達八成，才可預設變體。最近一次在同一線索旁手選中性字會否決變體。每組保留 256 個線索。`zc_pronoun_variant` 可直接查詢。組字顯示尊重手選位置和「吉他」這類固定詞。

## 自訂詞庫

[custom.h](custom.h) 的 `zc_custom_load` 讀取自訂詞庫 `vocab.json`（格式 1），與模型目錄內同名的字表分開。載入成功後可釋放原始位元組。讀到較新格式或欄位型別錯誤時不建立詞庫，宿主不得用空白詞庫覆寫原檔。用 `zc_custom_save` 取得 JSON。服務存檔用 `zc_custom_save_snapshot`，將空的詞條、批次與讀音清單寫成陣列，與 Go 服務的詞庫快照一致。兩種結果均由呼叫端用 `free` 釋放。

- 沿用 [Go 自訂詞庫上限](../vocab/vocab.go)，中文和英文自訂詞合計一萬筆。查詢依檔案順序採用前一萬個有效且不重複的詞面。新增時以檔案中的詞條總數計算剩餘空位，同一詞增加讀音不另占名額。每個漢字詞最多 32 字和 4 組不同讀音。以 `zc_custom_find` 指定讀音前綴和完整詞長，依詞長遞增查詢即可取得與 Go 相同的順序。存檔保留未被索引的詞、片語和修改批次。
- 呼叫 `zc_personal_set_custom` 讓共用個人模型的輸入框使用同一份自訂詞庫。重載或清除 `user.json` 會保留連結。解除連結或釋放個人模型後再呼叫 `zc_custom_free`。換詞庫後須重新查詢解碼結果與索引。組字中的補全和已開啟的選單會保留原本顯示的詞面及讀音。
- 中文自訂詞與系統詞或個人片語同詞同音時只列一次。系統詞的讀音權重提高到 1，錯音修正不會排除自訂詞的正確讀音。單詞機率至少為同字數系統詞的第 90 百分位。這一級沒有高於未登錄機率的值時，依序採用較短詞的下限，最後用 `1e-6`。
- 一般候選和混打聲調鍵選單都保留第一名。從第三名起，與所打讀音相符的自訂詞和曾手選的單字依序移到第二名。一般候選以實際讀音標示「我的詞彙」。輸入至少兩個音節可跨詞補全，神經重排也保護相符的自訂詞。見[中文自訂詞對照與固定快照](../../internal/nativecheck/custom_chinese_test.go)。
- 如果選單開著時另一個輸入框刪除了整個候選詞，選取後仍依原詞面記錄手選，私密輸入不學習。接受補全時使用畫面上建議的讀音。如果重載後已經沒有可解碼的路徑，會跟 Go 一樣顯示原樣注音。
- 英文模式補全先列出自訂詞，前綴比對不分大小寫，候選保留原拼法。混打比對區分大小寫，打到 `ipv6` 的 `6` 時保留原鍵。聲調選填時，遇到空白、Enter 或標點才把最長的相符按鍵還原成英文。見[存檔與逐鍵對照](../../internal/nativecheck/custom_test.go)。
- 用 `zc_custom_edit` 新增、刪除、改讀音、管理片語或復原批次。原詞庫可傳 `NULL`，只有成功且內容改變才回傳新詞庫。呼叫端分別管理新舊詞庫的生命週期。單次最多 500 筆，保留最近 50 批。新增時依檔案內的詞條總數檢查容量上限，包含未被索引的詞。
- 共用個人模型時改用 `zc_personal_edit_custom`，可直接從空白詞庫開始。新增漢字詞讀音會清除該詞的遺忘標記，並依既有選字紀錄處理衝突。刪除漢字詞會移除相關學習，英文自訂詞不影響英文學習。同步失敗時保留原詞庫和學習紀錄。見[批次修改與復原測試](../../internal/nativecheck/custom_edit_test.go)。
- 個人模型持有修改後的詞庫。用 `zc_personal_custom` 借用現行版本供查詢或存檔，成功修改、換詞庫或釋放模型後需重新取得。宿主傳入 `zc_personal_set_custom` 的原始詞庫仍由宿主釋放。
- 開啟 `zc_options.vocab_keys` 後，Shift＋左右鍵在組字中選取 2～32 字，Enter 加詞或設為優先，Esc 取消。省調位置採用解碼選出的讀音。用 `zc_personal_advance` 傳入目前時間，組字修改批次以秒記錄。候選中按 Shift＋Delete 或 Shift＋Backspace 可刪除自訂詞或要求不再推薦學過的詞。見[逐鍵對照與固定快照](../../internal/nativecheck/custom_keys_test.go)。
- `zc_snapshot.marked` 與 `notices` 回報選取範圍及提示。宿主依 `vocab_changed` 取得更新後的詞庫，並留意同步修改的學習資料。反悔時 `forgot` 和 `personal_changed` 標示已移除學習紀錄。

## 個人資料讀寫

- [核心 API](personal.h) 的 `zc_personal_load`、`zc_personal_save` 只處理 JSON 位元組。存檔沿用 Go 的格式 8，詞面和讀音跨詞庫保存。寫入時依鍵排序各詞表，片語和選字清單保留使用者的順序。讀取未標版本或格式 6 以前的資料時，由更正紀錄推回多字詞手選證據。載入失敗保留原模型，損毀或較新格式會禁止寫回，直到成功載入。存檔緩衝區由呼叫者用 `free` 釋放。
- [檔案介面](../../internal/nativeuser/user_file.h)由宿主另外連結。用 `zc_user_open` 載入個人檔，檔案不存在時建立空模型。用同一份 `zc_writer` 呼叫 `zc_user_open_vocab`，載入同目錄的自訂詞庫。兩個檔案各有自己的控制代碼。格式較新或損毀時，該檔不提供寫入用的控制代碼。
- `zc_user_save` 只寫指定檔案的目前狀態。自訂詞庫有修改時立即寫回，未建立過的詞庫不會產生空檔。兩種檔案都先同步同目錄的暫存檔，確認原檔未變，再取代原檔。POSIX 使用 `rename` 後嘗試同步目錄，Windows 使用 UTF-16 路徑、`FlushFileBuffers` 和 `MoveFileExW`。若偵測到原檔已變動，拒絕取代，交由宿主重載。
- `zc_user_flush` 存檔前呼叫 `zc_personal_prune`。每個 UTC 日最多清理一次，重載後重新計算。計數依系統先驗及個人使用量判斷，詞對超過上限時優先移除不影響同音候選排序的項目。片語、手選讀音、拒絕及遺忘紀錄受保護。其他宿主可以自行呼叫相同介面，透過 `zc_prune_stats` 取得各項刪除筆數。清理日期與撤銷資料都不寫入檔案。
- 讀取舊版選單紀錄時會清除重複和目錄外的項目，只有順序的舊檔依原順序建立初始分數。注音文偏好、選單排序和最後使用的分頁沿用格式 8。

### 寫入者鎖與交接

1. 建立個人資料目錄後，載入字典前呼叫 [zc_writer_claim](../../internal/nativeuser/writer.h)，傳入個人檔的 UTF-8 路徑。以 `engine.lock` 協調同目錄的寫入者。Linux 和 macOS 使用 `flock`，Windows 用 `LockFileEx` 鎖定與 Go 相同的範圍。
2. 鎖被占用時，`serving` 回呼可檢查新舊 IPC 端點。若已有引擎服務，收到 `ZC_WRITER_YIELD` 就結束啟動。否則每 50 毫秒重試，宿主可傳入現行預設的 5000 毫秒等待上限。`ZC_WRITER_ERROR` 表示無法建立寫入者，兩者都不回傳控制代碼。
3. 取得鎖時回傳 `ZC_WRITER_HELD`。逾時的 `ZC_WRITER_BUSY` 仍可讀檔輸入，但兩種檔案都無法寫回。若系統無法提供檔案鎖，`ZC_WRITER_UNAVAILABLE` 沿用 Go 規則允許存檔，此時沒有跨程序互斥保障。宿主以 `zc_writer_writable` 判斷能否接受詞庫修改。
4. 交接前先寫完兩個檔案，分別呼叫 `zc_user_close`，再用 `zc_writer_release` 釋放鎖。關閉自訂詞庫檔時會解除仍由檔案持有的初始詞庫連結。個人模型和寫入者都須存活到關檔為止。鎖檔留在原地，記錄的 PID 僅供診斷。

### 自動存檔排程

[存檔排程](../../internal/nativeuser/save_schedule.h)由宿主序列化操作，每個寫入者持有一份零初始化的 `zc_save_schedule`。時間使用同一單調時鐘的奈秒值。

- 個人學習或自訂詞修改後呼叫 `zc_save_changed`。[IPC 服務](../../internal/nativeipc/ipc.c)在 `undo_learn` 成功後也會重新排程，沒有可復原的紀錄時略過。以 `unlearn` 或 `forget` 明確刪除學習時傳入 `urgent=true`，下一次檢查就存。
- 宿主每秒以目前時間與末次按鍵時間呼叫 `zc_save_due`。有未存的變更時，最後一次按鍵和變更都已過 10 秒，或最早未存的變更已過 60 秒，就可以存檔。
- 宿主到期時呼叫 `zc_user_flush_pending`，交接或結束時直接呼叫。它只在有變更時清理並寫檔，失敗時保留原排程。若自行分開處理快照和寫檔，使用 `zc_save_take` 取走標記，失敗時用 `zc_save_restore` 合併寫入期間的新變更。
- [排程回歸](../../internal/nativecheck/testdata/save_schedule.c)直接核對已與 Go 服務比對的 628 次判斷。[每日清理測試](../../internal/nativecheck/fixed_cases_test.go)重讀實際寫出的個人資料。

## 桌面資料包

[`zc_data_open`](../../internal/nativedata/data.h) 讀取已編譯的資料包目錄，路徑使用 UTF-8。可傳入 `const char **failed` 取得失敗檔名。宿主持有資料包，讓各輸入框共用唯讀的詞庫、語言模型及英文詞典。所有借用者結束後呼叫 `zc_data_close`。

- `lexicon.bin`、`lm.bin` 及 `english/words.bin` 以唯讀方式映射，映射失敗或遇到舊版 `0cDATA` 時改用記憶體副本。兩條路徑都驗證明文 SHA-256 和核心格式。Linux 驗證後以 `MADV_DONTNEED` 移除已掃過的唯讀頁，保留檔案快取。資料包使用期間不可截斷或覆寫原檔，更新時須以新檔替換。資料包格式 1 的文件前文權重為 0.1，格式 2 使用 `runtime` 指定的值，含明確停用的 0。
- 英文目錄不存在或為空時使用內建詞表。若更新 Go 的 `english.Prototype()`，以 `go run scripts/native_english_prototype.go > internal/nativedata/prototype.h` 同步。英文套件不完整時載入失敗。與 Go 桌面一致，格式 2 會檢查 `bigram.bin` 的清單欄位，桌面不讀取該檔案。
- 舊版 `0cDATA` 的 AES 解密，Linux 用內附實作、不依賴 OpenSSL（各發行版的 `libcrypto` soname 不同，#455），macOS 使用 CommonCrypto，Windows 連結 `bcrypt.lib`。單獨建置 `native-core` 不需這些宿主依賴。

## 建置和驗證

在專案根目錄執行。單獨建置靜態函式庫使用 Make、C17 編譯器、ar、awk 與 Python 3。建置時用 [Python 標準函式庫](../../scripts/native_zhconv_table.py)將五份繁簡字典編成唯讀表，執行時不需 Python。JSON 編解碼使用隨原始碼附入的 [yyjson 0.12.0](https://github.com/ibireme/yyjson/tree/0.12.0/src)。Linux 上連結解碼器時在靜態庫後加上 `-lm`。

```sh
make native-core       # build/native/lib0c-core.a
make native-cli        # build/native/ 下的 0c-server、CLI 與離線評測工具
make test-native-regression  # 自訂詞容量、遞補、存檔及 Linux 模型檢查排程，不載入 Go 參考實作
make test-native-golden  # 固定逐鍵指令與預期回覆，無須 Go 選字引擎
make test-native       # 固定回歸與 Go／C 對照，獨立的 C 程式連結靜態函式庫
make test-native-asan  # 同一組對照，啟用 ASan 和 UBSan
```

[0c-server -stdio](../../cmd/0c-server/native/stdio.c) 供 [CLI 和評測工具](../../internal/nativeinput/input.go) 啟動獨立輸入框。第一行是輸入設定，之後逐行交換 JSON，沿用桌面的請求解析和快照編碼。`zc_visit_auto` 從顯示路徑取得近音修正的原音、實際讀音和當時的分數，不重新解碼。`selected` 區分主動換音與原音無法解碼的必要修正，即使門檻設為 0 也能分辨。

[鍵盤評測](../../internal/nativeinput/keyboard.go)可在 `fresh` 提供 `keyboard` 設定，每句重設輸入框與個人模型，同一資料包共用單字頻率表。`simulate` 也可指定 `keyboard`，從個人檔恢復學習紀錄與模擬時間。離線評測的 `probability` 可查詢加入個人計數後的詞對機率。確認設定後，逐鍵回覆的 `engine_ns` 只計 `zc_handle` 處理時間，不含 JSON 編解碼及管道往返。

[前文評測](../../internal/nativeinput/eval.go)可在同一個行程內保留系統詞庫、清空個人模型與輸入框，再逐鍵提交前文。`zc_session_nbest` 用已確認的前文、當次學習及後段讀音取得候選。[`zc_visit_nbest`](nbest.c) 依序回呼每條路徑，離線評測可查超過 32 個音節的輸入，`-stdio` 最多取 32 筆。神經重排仍透過 `zc_nbest_lattice` 使用固定大小的輸出，最多 32 個音節、16 筆候選。

[前文診斷](../../cmd/0c-server/native/diagnose.c)用 `zc_decode_constrained` 指定詞面。較長的完整詞仍可包含這段文字，未完成的長詞前綴只能從指定區段之後開始。`zc_explain_segment` 使用相同的前綴詞池，按完整詞去重後列出各詞對顯示文字的分數貢獻。診斷限空白個人模型和確定讀音。

[逐音節評測](../../cmd/0c-incremental-cases/main.go)在重排前複製整段候選、斷詞和統計分數，不載入神經模型。延伸先前顯示的詞時保留整詞邊界。詞對查詢和列舉共用[量化機率表](lm_prob.h)，避免平台捨入差異改變同分候選順序。

[個人學習模擬](../../cmd/0c-personal-sim/main.go)透過評測專用匿名管道交換存檔內容和模擬時間。讀音習慣的加分上限是模型參數，預設 3.5，不寫入個人資料。只有離線評測允許讀取跨多個 1 MiB 緩衝區的個人資料，桌面 IPC 訊框大小維持原值。

[逐鍵評測](../../cmd/0c-eval/main.go)的 `zc_tuning` 只套用在獨立的評測輸入框。未指定時保留桌面預設。搜尋寬度為 0 時不限前詞數，延伸權重為 0 時不打折。內插權重 `-mu` 隨個人模型重設與重載保留，不寫入存檔。`zc_session_compare` 用獨立解碼器比較一般首選與鎖住各參考詞的完整路徑，後者分數較高時記為搜尋錯誤。

[個人化評測](../../cmd/0c-personal-eval/main.go)載入存檔時保留原有的時鐘狀態，依序推進時間、清理，再讓每個行程從同一份存檔評測。後接詞多樣性的先驗權重預設 1，設成 0 時只保留固定的先驗強度。參數不寫進 `user.json`。

[召回評測](../../cmd/0c-server/native/recall.c)使用獨立的空白個人模型。`zc_recall_nbest` 計算展開組合數、保留的前段路徑數與被剪掉的前詞狀態數。正常搜尋在每個位置保留 8 個有詞對的前詞，句尾前綴只看分數最高的 4 個狀態。解除剪枝時取消這兩項限制，仍保留每個讀音的前 64 個系統詞。

`zc_audit_target` 另行限制目標文字，按前詞字面排序以固定同分路徑。詞面能否分段、讀音是否可達、是否有保留在詞池內的路徑分開回報。讀音可達性會查未裁切的長詞前綴。一般搜尋和解除剪枝的搜尋都不接收目標文字。

測試預設使用 `testdata/toy` 和合成的邊界案例。[逐鍵重播](../../internal/nativecheck/transcript_test.go)將測試用 TSV 編成二進位資料包，經由 C 服務讀取 [CLI 舊紀錄](../../testdata/transcripts/)，按協定輸出 JSONL 並逐位元組比對。要加測編譯後的完整資料包，把 `ZC_NATIVE_DATA` 設成含 `manifest.json`、`lexicon.bin`、`lm.bin` 的目錄絕對路徑。兩種對照都已納入 `make test-release`。

`make test-native-golden` 執行[固定重播](../../internal/nativecheck/testdata/replay/)、[服務與輸入框測試](../../internal/nativecheck/ipc_engine_test.go)、[組字與提交](../../internal/nativecheck/ipc_session_test.go)、[閒置按鍵](../../internal/nativecheck/idle_test.go)、[詞庫管理](../../internal/nativecheck/ipc_personal_test.go)、[簡繁輸出](../../internal/nativecheck/ipc_simplified_test.go)、[跨模組回歸](../behavior/native_test.go)及[英文詞庫測試](../../internal/datapack/english_test.go)，不連入 Go 選字引擎。指定 0.2.19 的 `ZC_NATIVE_DATA` 時，依中英文詞典清單的 SHA-256 選用[完整資料包回歸](../../internal/nativecheck/package_fixed_test.go)。另指定下方的選字套件與推論程序，可驗證重排和評分次數。其他版本請用 `make test-native` 讓 Go 和 C 以相同資料包對照。未指定資料包時，`make test-native` 的 `internal/nativecheck` 也會排除 Go 選字引擎。

[個人學習回歸](../../internal/nativecheck/learning_test.go)透過 [decode 驅動程式](../../internal/nativecheck/testdata/decode.c)操作 C 引擎，可單獨檢查學習復原期限、[英文識別字](../../internal/nativecheck/learning_english_test.go)、[注音文習慣](../../internal/nativecheck/learning_zhuyin_test.go)、[中英混打](../../internal/nativecheck/learning_mixed_test.go)和[選單使用紀錄](../../internal/nativecheck/learning_palette_test.go)。建置後可執行下列指令。

```sh
ZC_NATIVE_BIN="$PWD/build/native" go test -tags nativegolden -count=1 \
    -run '^Test(VocabLearnedUndo|Undo|Unlearn|Relearn|ZhuyinKeys|ZhuyinHabit|English|Emoji|SymbolRecent)' ./internal/nativecheck
```

[選字與補標點](../../internal/nativecheck/port_test.go)以固定輸入核對張量、分數及提交文字。[推論程序測試](../../internal/nativecheck/port_worker_test.go)另驗證錯誤回覆、逾時與重啟。指定 0.2.19 套件時，`make test-native-golden` 也會啟動隨附程序。`make test-native` 另以 Go 即時對照[選字](../../internal/neural/port_seq_test.go)與[補標點](../../internal/neural/port_test.go)。若同層有 models repo，另讀取 `data/fixtures/sequence-prepare-v2/fixtures.json`，也可用 `ZUIN_NEURAL_FIXTURES` 指定檔案。以 Linux 或 macOS 出貨套件驗證實際推論時，將 `neural` 設為解開後的絕對路徑。

```sh
export ZUIN_TEST_NEURAL_WORKER="$neural/0c-neural"
export ZUIN_TEST_NEURAL_PACKAGE="$neural/select"
export ZUIN_TEST_PUNCT_PACKAGE="$neural/punct"
make test-native
```

同時指定 `ZC_NATIVE_DATA` 和選字套件時，[逐鍵測試](../../internal/nativecheck/rerank_pack_test.go)會讓 Go 與 C 各自載入套件並啟動推論程序，比對評分次數、逐鍵畫面、提交與個人資料。再指定補標點套件時，Linux、macOS 和 Windows 另跑[實際常駐程序的模型回歸](../../internal/nativecheck/ipc_models_test.go)。資料包和兩種模型的清單雜湊皆符合 0.2.19 時核對 88 個按鍵的完整快照。其他套件檢查七種啟動情境、基本逐鍵快照、提交與補標點，可設 `ZC_NATIVE_REFERENCE` 指定參考服務執行檔做完整逐鍵對照。

Windows 套件以 [MSVC 腳本](../../scripts/build_native_windows.cmd)建置 x64 的 C 服務。僅建置服務時執行 `.\scripts\build_native_windows.cmd 輸出目錄`。下方測試另建置重播工具。需要測試更新交接時，在執行測試前把 `$env:ZC_NATIVE_E2E_BIN` 指向 `--e2etest` 套件內的 `0c-server.exe`，用 `$env:ZC_NATIVE_E2E_VERSION` 指定預期回報的版本。

Windows x64 以 Visual Studio 2022 的 C++ 工具組建置 `0c-server.exe`、`decode.exe`、`neural.exe`、`ipc.exe` 和 `save_schedule.exe`。預設用 `python` 執行 Python 3。建置機沒有 Python 時，可在相同版本的原始碼中執行 `python3 scripts/native_zhconv_table.py tw.inc`，將產物傳到建置機，把其路徑作為 `build_windows.cmd` 的第二個參數。在新的 PowerShell 工作階段中，把 `$bundle` 設為解開後含 `data` 與 `neural` 的套件根目錄絕對路徑。

```powershell
$out = Join-Path $env:TEMP ([guid]::NewGuid().ToString())
try {
    & .\internal\nativecheck\build_windows.cmd $out
    if ($LASTEXITCODE) { throw 'C 建置失敗' }
    go build -o "$out\0c-update.exe" ./cmd/0c-update
    if ($LASTEXITCODE) { throw '詞庫 API 建置失敗' }
    $env:ZC_NATIVE_BIN = $out
    $env:ZC_NATIVE_DATA = "$bundle\data"
    $env:ZUIN_TEST_NEURAL_WORKER = "$bundle\neural\0c-neural.exe"
    $env:ZUIN_TEST_NEURAL_PACKAGE = "$bundle\neural\select"
    $env:ZUIN_TEST_PUNCT_PACKAGE = "$bundle\neural\punct"
    & "$out\save_schedule.exe"
    if ($LASTEXITCODE) { throw '存檔排程回歸失敗' }
    go test -tags nativegolden -count=1 -v -run '^TestPort' ./internal/nativecheck
    if ($LASTEXITCODE) { throw '推論獨立回歸失敗' }
    go test -tags nativecheck -count=1 -v -run '^TestPort' ./internal/neural
    if ($LASTEXITCODE) { throw '推論對照失敗' }
    go test -tags nativecheck -count=1 -v -run '^Test(IPC|Engine|Data|Decode|English|Package0219|MixedPack|PalettePack|Rerank|PunctCommit|NBest|Lattice|Document|Predict|TW2S|Simplified|Writer|UserJSON|HabitsPrune)' ./internal/nativecheck
    if ($LASTEXITCODE) { throw '組字或存檔對照失敗' }
} finally {
    if (Test-Path -LiteralPath $out) { Remove-Item -LiteralPath $out -Recurse -Force }
}
```

[資料包測試](../../internal/nativecheck/data_test.go)和完整資料包的逐鍵重播讓 Go 與 C 各自從同一目錄載入。三平台驗收另含錯誤回退與固定資料包。底層詞庫查詢仍共用 Go 編碼的位元組，將每個不同讀音轉成大千按鍵，在 C 端重新組音，逐一比對精確查詢與首音節前綴查詢的詞條順序、詞面、讀音、權重位元、修正與罕用旗標。

解碼測試涵蓋同分、前詞、無解、長詞、連續同音節及固定亂數種子的詞條組合。分別開啟和關閉句尾預測，核對整句文字、分段與旗標。候選逐項核對順序、分數、罕用與修正旗標，兩種補全查詢都比對詞面、讀音和信心分數。單讀音的機率和分數使用與 Go 跨架構檢查相同的相對誤差上限 `1e-9`。[多讀音對照](../../internal/nativecheck/lattice_test.go)另比對展開順序、換音成本、整句路徑、前綴與首字候選，分數取到小數點後七位。

[多讀音逐鍵對照](../../internal/nativecheck/typing_test.go)核對修正範圍、近音附註、候選翻頁、原音改選、補全與提交。另比對省調後重打、撤銷學習、拒絕兩次後重載、私密輸入與暫停學習的個人資料。

[學習對照](../../internal/nativecheck/personal_test.go) 從空白模型重播相同的提交與時間，核對 Go 的 `personal.Model` 計數、使用證據及學習後的解碼結果。測試包含「都市／都是」的讀音區隔、同日重複、跨日改選與重設，不使用桌面的個人資料。

[固定回歸](../../internal/nativecheck/fixed_test.go)重播移除前記錄的 Go 組字文字、游標、按鍵是否處理、模式、候選、提示與提交。[逐鍵與 IPC 測資](../../internal/nativecheck/testdata/replay/)包含 Go 引擎的預期結果及重播所需的測試資料。個人資料比較容許空欄位省略及浮點尾數差異。另用固定亂數種子交錯編輯和重載。[習慣與清理測試](../../internal/nativecheck/fixed_cases_test.go) 涵蓋英文跨日門檻、來源、容量、代名詞線索與改選，以及預設和縮小上限後的清理結果。

[進階組字回歸](../../internal/nativecheck/fixed_cases_test.go) 核對跨詞長、多欄翻頁、自訂鍵、標示、句中改選、同句更正、標點及同音改寫。改寫另有獨立於 Go Session 的預覽與提交快照。

[英文與混打對照](../../internal/nativecheck/english_test.go) 比對前綴、修正、權重、可疑拼法、建議替換範圍、讀音提示與提交後的個人資料。另測試截斷及損壞的詞典，並保留固定預期值的原按鍵還原案例。指定 `ZC_NATIVE_DATA` 可用完整中英文詞庫重播。[組字編輯對照](../../internal/nativecheck/fixed_cases_test.go)另涵蓋原樣注音、詞頭接續、插入與刪除英數，以及許氏選字與學習。

[存檔對照](../../internal/nativecheck/user_json_test.go) 使用 Go 先前寫出的舊版與現版資料，讓 C 交錯學習、撤銷、存檔及重載。核對 44 份完整快照，保留大於 2^53 的更正序號精度，也檢查新版、損毀和遭替換的檔案未被覆寫。

在已安裝交叉編譯器、QEMU 與 arm64 版 OpenSSL 開發檔（含靜態函式庫）的 Linux amd64 主機，可讓 Go 參考答案在本機計算，C 程式在模擬 arm64 上執行。

```sh
CC=aarch64-linux-gnu-gcc AR=aarch64-linux-gnu-ar LDFLAGS=-static \
  ZC_NATIVE_EXEC=qemu-aarch64-static make test-native
```

## 狀態與資料生命週期

- 每個輸入框各自持有一個零初始化的 `zc_composer`。依序呼叫 [zc_press](zhuyin.h)，用 `zc_pending` 取得畫面上的注音，退格呼叫 `zc_backspace`。完成音節時先檢查 `step.done`，接受後才 `zc_reset`。拒絕時保留原狀，可繼續修正。許氏會另外保留退格歷史，配置失敗回傳 `ZC_NO_MEMORY` 並保持原狀。輸入框結束時呼叫 `zc_destroy`。
- 宿主提供唯讀的 ZUINLEX v1 位元組給 [zc_lex_open](lexicon.h)。可以讓多個輸入框共用同一份詞庫。將已接受的音節陣列傳給 `zc_lex_find`，以 `zc_lex_entry` 走訪回傳的半開區間。詞面使用指標和位元組長度，沒有結尾 NUL。所有讀取結束後先 `zc_lex_close`，再由宿主釋放資料包。
- 宿主以 [zc_lm_open](lm.h) 載入唯讀的 ZUINLM v2 或 v3。v3 只有後詞 ID 欄位改成小端序連續 18 bits，每四筆佔九個位元組，最後一個位元組多出的高位補零。查詢直接讀三個位元組再移位取值，機率表和索引不變。每個輸入框以 [zc_decoder_new](decode.h) 建立可重用的搜尋空間。路徑與候選清單借用這份空間，需在下一次解碼或查候選前讀完。個人片語的詞面和索引也會隨模型更新失效。`zc_complete` 保留原路徑，可直接傳入路徑中的前詞與尾段。先釋放解碼器，再關閉共用的語言模型與詞庫，最後釋放資料包。
