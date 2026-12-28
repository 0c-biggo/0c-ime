# 靈犀注音（0c）macOS 輸入法

Swift／InputMethodKit 外殼，使用 App 內附的 C17 `0c-server`，沿用 `bridge/ipc` 的 Unix socket 協定。需要 macOS 13 以上、Xcode Command Line Tools（或 Xcode）與 Go 1.26 以上。完整套件目前只提供 Apple Silicon（arm64）。

神經模型需要配對系統字典，runtime 需求見 [模型說明](../../models/README.md)。

## 建置

在此目錄執行：

```sh
make test
make DATA_DIR=/絕對路徑/資料包
```

資料包需含 `manifest.json`、`lexicon.bin`、`lm.bin` 與來源授權檔；引擎載入時會驗證 manifest 和雜湊。既有 Linux 資料包可以共用，App 會重新建置 macOS 引擎。新聞候選請使用完整配對資料，見桌面資料包說明。預設 `DATA_DIR` 是專案的 `build/data`，資料不存在時建置會失敗，不會偷偷使用測試詞庫。

剛 clone、沒有 bigram 資料時，可以先編譯 Git 內的基礎詞庫：

```sh
make data-basic
make DATA_DIR="$(pwd)/../../build/macos-basic-data"
```

此包沒有 bigram，也不是新聞校準版，選詞品質不能套用專案首頁的評測數字。`data-basic` 寫入獨立目錄，不覆蓋 `build/data`。

產物是 `build/0c.app`，含外殼、引擎和資料；加上 `NEURAL_DIR=<scripts/prepare_neural.py --platform macos-arm64 的輸出>` 會內附神經模型。開發建置使用本機 ad-hoc 簽章，不需要 Apple 開發者帳號；發行套件改用 Developer ID 簽章並經 Apple 公證（見下）。

### 完整套件

在 Apple Silicon 的 macOS 上（Intel 版把 `macos-arm64` 換成 `macos-amd64`、打包加 `--arch amd64`）：

```sh
python3 scripts/prepare_neural.py --platform macos-arm64 --models <Hugging Face 原檔目錄> \
  --dictionary <配對字典> --out build/neural-macos-arm64      # 在 Apple Silicon 上建置，Intel 版使用 --platform macos-amd64
python3 scripts/package_macos.py --preview --version 0.1.0-dev.17 \
  --data <配對字典> --neural build/neural-macos-arm64 --release-docs <安裝包文件目錄>
```

輸出 `build/release/0c-<版本>-macos-arm64-preview.tar.gz` 與 `.sha256`，內含 `0c.app`、`0c-update`、說明文件、`release.json` 與 `SHA256SUMS`；打包時以套件內的 `0c-update verify` 核對。需要 Python 3.10 以上執行打包腳本（系統內建 3.9 不支援），一般使用者安裝時不需要 Python。

**簽章與公證：** 加上 `--sign-identity <Developer ID Application 憑證> --keychain <鑰匙圈> --notary-profile <notarytool 設定名稱>` 時，腳本以 Developer ID＋hardened runtime 由內而外重簽 App 內每個 Mach-O（含 0c-neural，不需 entitlement）與 `0c-update`，一起送 Apple 公證，通過後把票據 staple 到 App 並以 Gatekeeper 核對，最後才計算雜湊。公開包（非 `--preview`）必須簽章並公證。

**設定程式：** `make app SETTINGS_APP=<目錄>/0c-settings.app` 把 `scripts/build_settings_macos.py` 建好的 App 放進 `0c.app/Contents/Helpers/0c-settings.app`（打包腳本的 `--settings` 會處理；沒有它時 App 不含設定程式，選單的「設定…」會說明沒有附設定程式）。它是輸入法 App 的一部分：安裝收據逐檔列出、安裝與回復一起換，`0c-update open-settings` 啟動前依收據核對。

**「我的詞彙…」（#125）：** 輸入法選單每 15 秒讀一次 `0c-update status -json`，`features.vocab` 為 true（0.2.0 起一律為 true）時在「設定…」下面加「我的詞彙…」，執行 `0c-update open-settings vocab`；和「設定…」一樣更新進行中也能按。設定程式宣告 `LSMultipleInstancesProhibited`，已經開著時 `open` 只把視窗帶到前面、參數到不了既有的行程，所以 `open-settings` 在 `open` 之後另送 Darwin 通知 `user.uid.<uid>.com.biggo.0c.settings.page.<頁面>`（`/usr/bin/notifyutil -p`），設定程式以 `notify_register_file_descriptor` 收到就切頁（`platforms/settings/src/navigate_mac.rs`）。選單動作的 sender 是 infoDictionary，改了選單接線一定要在真的輸入法裡點一次（`make test-update-ui` 只用人工選單）。

**「輸出簡體字」（#169）：** 輸入法選單在「我的詞彙…」下面加一項可以打勾的「輸出簡體字」。引擎在 open／health 回報 `output_simplified_live=true` 時勾選照引擎目前的值（open 回覆、每 5 秒的 health、每個快照的 `output_simplified`），點了在這個欄位的 session 送 `output_simplified` 請求：組字不動，之後送出的字（包括已經在組字區的）照新設定，引擎寫 `settings.json`，不重啟；游標旁的小提示（切換中／英用的同一個面板）顯示「已切換為輸出簡體字／繁體字」1.6 秒。舊引擎，或引擎還在啟動時，退回 `0c-update set output-simplified on|off -apply -notify`，勾選照 0c-update 回報的 `settings.output_simplified`；兩者都不知道時（0.2.1 以前的 0c-update、引擎沒有回報）不顯示。選單列的圖示不變：圖示來自 Info.plist 輸入模式的 `tsInputModeMenuIconFileKey`，IMKit 沒有在執行時換圖示的公開介面，要標出簡體只能另外宣告一個輸入模式（會在系統的輸入來源清單多一項，要使用者另外加入），這版不做，靠選單的勾選與切換提示。設定「用快捷鍵切換簡體字」（#192，預設關閉）開著時，⌃⇧F11（鍵碼 103，只按 Control 與 Shift，沒有 ⌘／⌥；F 鍵事件本來就帶 `.function`，鍵盤 F 鍵預設是媒體鍵時要加按 fn）走選單同一個動作（`simplifiedMenuAction`；請求與畫出跟按鍵一樣在 `queued.perform` 裡，App 回報不出 `markedRange` 時組字要重送，不在裡面會踩到 `RequestQueue.present` 的 precondition 當掉，#347），組字不動、游標旁提示 1.6 秒、選單打勾跟著變。要不要攔看 open／health 的 `simplified_hotkey`（快取同 `ctrl_punctuation`：open 的回覆與切回 App 時的背景 health），設定關閉或舊引擎時照一般快捷鍵先送出組字再交給 App。單按 F11 是系統的「顯示桌面」，加了 ⌃⇧ 系統不攔，.12 實測輸入法收得到。

**設定啟動器：** 含設定程式的 App 另內附 `Contents/Helpers/0c-settings-launcher.app`。更新器把核對過的副本放到 `~/Applications/靈犀注音設定（0c）.app`（顯示「靈犀注音設定（0c）」），供 Spotlight 搜尋「0c」或「靈犀注音」；它只呼叫穩定更新器的 `open-settings` 後結束，不另佔 Dock。實際設定程式不搬家。安裝、背景更新、開設定及回復維護入口，移除或回復到沒有啟動器的版本時清除；只維護自己建立的 App。入口內容相同不重寫，副本保持原簽章與公證票據，另以 `LSRegisterURL` 登記。直接 `make install` 的開發者複製流程不建立收據或 Applications 入口，產品安裝請用 `0c-update install`。

啟動器的原生行為測試：`make test-settings-launcher`。已簽署產物的複製與簽章驗證：`ZC_TEST_SETTINGS_LAUNCHER=<內附啟動器.app> go test -v ./internal/settingsapp -run TestMacLauncherCopyPreservesNativeSignature`；加 `ZC_TEST_SETTINGS_LAUNCHER_NOTARIZED=1` 同時驗 staple 與 Gatekeeper。它們不安裝日常輸入法、不呼叫背景排程。

**選單列圖示：** `Icon/make_icon.swift` 產生 `Icon/0c.tiff`（22×16 pt 範本圖，鏤空「注」與「0c」），改圖後執行 `make icon`。

## 安裝與啟用

一般使用者用 `.pkg` 安裝檔：雙擊後依畫面安裝，只裝到目前使用者帳號、不需要系統管理員密碼。pkg 由 `scripts/package_macos_pkg.py` 從完整套件產生：不直接放檔案，而是把整個套件放在安裝腳本目錄，由 postinstall 以使用者身分執行套件內的 `0c-update install -bundle`，因此核對、備份、排程與輸入來源啟用都與下面的指令相同；輸出記在 `/var/log/install.log`。

用 `sudo installer -pkg … -target /`、MDM 或 Homebrew Cask 安裝時，postinstall 以 root 執行（雙擊或 `-target CurrentUserHomeDirectory` 才是使用者身分）。0.2.5 起 `0c-update` 以 root 執行時會改以使用者的身分重新執行同一個命令（`launchctl asuser` ＋ `sudo -u`，家目錄取自帳號資料庫、不信 `HOME`）：直接 `sudo 0c-update` 是下指令的人，安裝程式與 MDM 是螢幕前登入的使用者；沒有人登入、或 `HOME` 是另一個帳號的家目錄時不安裝、不碰任何家目錄。降權前先結束以 root 執行的靈犀注音程序，並把靈犀注音自己的路徑（`0c.app`、`Application Support/0c`、`Caches/0c`、排程 plist，含舊的 Zuin 名稱）中屬於 root 的項目改回使用者（不跟隨連結、不改有多個硬連結的檔案），所以 0.2.4 以前用 sudo 裝壞的帳號，再用 sudo 裝一次新版就會修好。一般帳號改不動 root 的目錄，使用者身分執行 install／apply／rollback／uninstall 時遇到這種檔案會直接說明要執行的 `sudo installer` 指令（#198）。

用終端機時，完整套件解開後執行（不需要 sudo）：

```sh
shasum -a 256 -c 0c-<版本>-macos-arm64-preview.tar.gz.sha256
tar -xzf 0c-<版本>-macos-arm64-preview.tar.gz && cd 0c-<版本>-macos-arm64-preview
./0c-update install -bundle . -channel internal-preview
```

`0c-update` 先以包內引擎載入配對字典，再逐檔核對 App 雜湊，暫存於 `~/Library/Application Support/0c`，才把 `~/Library/Input Methods/0c.app` 換成新版；原有的 App（含 0.1.0-dev.21 以前的 `Zuin.app`）移入同目錄的 `backups/`。原有的 App 確認是自己的安裝、但有檔案被改動或缺少（例如重新簽章過、防毒軟體動過）時照常更新並列出不符的檔案，不是靈犀注音的 App 或是連結時才拒絕。從 Zuin 名稱的舊版升級時，個人資料目錄 `Application Support/Zuin` 改名為 `0c` 並在原位置留下連結。安裝後請仍在執行的舊引擎在沒有組字時存檔退出，下一個按鍵由新版啟動。公證過的套件不受 Gatekeeper 阻擋；未公證的預覽包由 `0c-update` 核對雜湊後移除隔離標記。

輸入法 bundle ID（頂層輸入來源 ID）是 `com.biggo.inputmethod.0c`，實際選取的是它宣告的輸入模式 `com.biggo.inputmethod.0c.Bopomofo`（#87；dev.59 以前沒有宣告模式，系統當成不分模式的輸入法）。安裝器會登記 App 並啟用輸入來源；登記成功但清單還找不到時，等待 0.5 秒、再等待 1.5 秒，各重查一次。第三方輸入來源的啟用要經使用者在「系統設定」的詢問按「允許」，而且一個詢問只對應一個來源：父項與模式同時送出時按「允許」不會生效，父項還沒啟用時模式的「允許」也不生效（#238，macOS 26.6.2 全新帳號實測）。0.2.15 起模式預設啟用（`tsInputModeDefaultStateKey` 為 true，見下段），安裝器只送父項的要求：使用者按一次「允許」，系統就把父項與模式一起寫進啟用清單，選單列馬上有靈犀注音（#348 後續；參考小麥注音只啟用頂層來源。鼠鬚管只啟用主要模式的做法在 .13 Intel macOS 15.8.2 實測行不通：只送模式的要求，按了「允許」什麼都沒寫進清單）。回讀在新的子行程做（TIS 在行程內快取狀態，每秒一次）；父項的要求只送一次（詢問開著時重送會被忽略，回答後重送會再問一次），最多等 60 秒；父項啟用後最多再等 5 秒讓模式出現在清單裡。全部啟用後等 3 秒再回讀，被系統重新掃描蓋掉的再補一次。整個流程最多約 166 秒就結束，0c-update 另以 3 分鐘為上限。目前選的是靈犀注音的舊來源時改選模式，使用者正在用別的輸入法時不切換。沒在時限內啟用（還沒按或按了「不允許」）、登記或啟用失敗時保留原因，留待登入後補做；要求送出後即使工具已結束，之後按「允許」照樣生效。所以父項的「允許」晚於 60 秒才出現時（#348），同一個登入工作階段裡由背景排程接手查詢，按下後清掉記號，不必重新登入。

模式的預設狀態：0.2.14 以前是未啟用（`tsInputModeDefaultStateKey` 為 false），第一次安裝要依序允許兩次；0.2.15 起是啟用（#348 後續），只問一次。代價是 TIS 的 `kTISPropertyInputSourceIsEnabled` 對模式一直回報已啟用，連父項還沒被允許時也是，所以「已啟用」改看系統真正的啟用清單 `com.apple.inputsources` 的 `AppleEnabledThirdPartyInputSources`（父項是 `InputSourceKind` 為 `Keyboard Input Method` 那筆，模式是 `Input Mode` 等於模式 ID 那筆）：`--activate-input-source`、`--query-input-source`／`--confirm-input-source` 的 `enabled` 與 `--inspect-input-source` 的 `enabled` 都要 TIS 顯示已啟用而且在清單裡，`--inspect-input-source` 另回報 `listed`。清單取 `com.apple.inputsources` 與 `com.apple.HIToolbox` 的 `AppleEnabledInputSources` 合併（較舊的 macOS 第三方輸入法記在後者）；全新帳號第一次允許第三方輸入法之前前者整個不存在，這時要當成「不在清單」，不能退回 TIS（驗收時補做因此誤判完成、把記號清掉），兩份都讀不到時（例如關機那一刻 cfprefsd 正在結束）照 TIS，但預設啟用的模式要父項也已啟用才算。清單裡只有父項的安裝（從沒有模式的 dev.60 以前升級，或 0.2.14 以前父項晚按、模式的詢問被拒絕）換上 0.2.15 後系統只把模式「視為」已啟用：送模式的要求照樣會問，但按了「允許」也不寫進清單；重送父項的要求、先 `TISDisableInputSource` 再啟用（從 LaunchAgent、用 `open` 開的 App 呼叫都一樣）也都沒用，重新登入後選單列沒有靈犀注音（#87 當初改回 false 的原因，.13 macOS 15.8.2 重現）。只有使用者在系統設定把「靈犀注音」移除（清單變空）後再加入才會恢復。所以：新版安裝程式換掉 App 之前，若舊 App（0.2.7–0.2.14）只有父項在清單裡，先以舊 App 的 `0c` 送出模式的要求（模式預設未啟用時這樣有效，會問一次）；已經換上新 App 才遇到的（0.2.14 以前的背景更新器自己安裝），`--activate-input-source` 不送沒有用的模式要求，結束碼 2 並說明請使用者到系統設定移除再加入。（0.2.14 以前從 dev.60 以前升級時，系統詢問一次模式；由背景自動更新安裝時按「允許」後選單裡靈犀注音那一列名稱和圖示空白、打不出中文，要登出再登入一次才恢復，#130。）**第一次安裝**若仍找不到，請登出再登入，再到「系統設定 → 鍵盤 → 文字輸入 → 編輯 → ＋ → 繁體中文」加入「靈犀注音」並允許。之後的更新不必重新加入；簽章身分（Team ID）改變時系統會撤銷原本的核准，安裝程式會主動觸發詢問並說明，請按「允許」。更新、回復與解除安裝後，0c-update 在引擎沒有組字、使用者停手時以 SIGTERM 結束舊的輸入法程序，再以 `open -g` 啟動新的 App，不必登出（#170）。不加 `-j`：隱藏啟動的 App 整個是隱藏狀態，候選窗排好版也不會上螢幕，空白鍵、↓ 叫不出選字窗（#194，0.2.3 的更新器如此啟動）；App 啟動完成與每次顯示候選窗前都會解除隱藏（不搶前景），舊更新器以 `-j` 啟動新版也照常顯示。結束舊程序後，已經連著它的 App 要等焦點改變（切換 App、解鎖、螢幕喚醒）才連上新版，在那之前按的第一個鍵會以英文字母交給 App（沒有先啟動新版時整批按鍵都會漏掉，#178），所以只有使用者自己安裝時立即交接；背景自動安裝與排程只在這個帳號的螢幕鎖定、螢幕保護程式、螢幕關閉或切換到別的使用者時（`ioreg` 的 IOConsoleUsers：`CGSSessionScreenIsLocked`、`kCGSSessionOnConsoleKey`）交接，使用中停手多久都不交接，舊程序搭新版引擎照常能打字。排程每 15 分鐘才喚起一次，鎖一下就解開的話碰不到喚起的那一刻（#195），所以 App 在螢幕鎖定、螢幕保護程式啟動、螢幕關閉或切換使用者時，若自己的執行檔已被更新換掉，就以 `launchctl kickstart gui/<uid>/com.biggo.0c.update` 請排程立即執行一次（`Sources/Handover.swift`，等 3 秒讓系統先標成已鎖定，同一段離開只叫一次），交接條件照舊由 0c-update 判斷。新版 App 收到 SIGTERM 時若有組字或剛按過鍵，會等到閒下來才結束。例外是已經沒有回應的輸入法程式（#393，0.2.16 在系統背景項目服務卡住時主執行緒停在 `SMAppService.status`，#391）：它收不到按鍵（App 直接收到英文字母）、留在引擎裡的組字收不掉，處理 SIGTERM 的也是主佇列，原本的條件永遠等不到。0c-update 以 App 內附的 `0c --probe-input-method`（`Sources/ShellProbe.swift`）向 App 送按鍵用的 IMK 連線（`InputMethodConnectionName`）要根物件，3 秒沒回算一次沒有回應；隔 3 秒連續 3 次都沒有回應、而且這個帳號只有這一個輸入法程式時，才先送 SIGTERM、3 秒後 SIGKILL。安裝前檢查只在引擎有組字、而且 15 秒以上沒收到按鍵時才去問；交接（安裝後、排程、解除安裝）不必等使用者離開。有一次回應、問不到（`0c` 太舊，執行檔裡沒有這個參數字串；找不到連線名稱）都照舊等。上面要重新登入的情況（輸入來源還沒登記好、簽章身分改變要按「允許」）不結束舊程序，留到重新登入；是否要重新登入只看安裝時記下的 `update/relogin-required`（跨過登入邊界就清掉），還沒啟用成功的輸入來源（`update/input-source`）由之後的排程補做，不會讓之後的每次更新都要求重新登入（#195）；沒啟用成功時每執行一次啟用就再跳一次系統詢問（按了「不允許」也一樣），所以同一個登入工作階段只試一次（安裝、回復當下那次算這個工作階段的；沒有紀錄的舊記號立即試），跨過登入邊界再試，連續 3 個登入工作階段失敗就停止，記進更新紀錄（`input_source_retry_stopped`）與狀態摘要（`input_source_pending`），紀錄在 `update/input-source-retry.json`。

沙箱程式各有一份輸入來源清單（#422）：Word、LINE、備忘錄這類程式讀的是 `$(getconf DARWIN_USER_CACHE_DIR)<bundle ID>/com.apple.IntlDataCache.le*`，向系統登記輸入法不會更新它們。系統只比對輸入法資料夾等處的時間，不看清單的內容，所以安裝前開過的程式查不到新的輸入法，關掉重開也一樣；重新開機通常會好，但有其他輸入法的使用者回報重開機後仍然如此。這時按 Control＋空白或地球鍵切過去，**那個程式會閃退**：切換提示框（TextInputUIMacHelper 的 `_selectCurrentInputSource`）在程式自己的行程裡用 ID 查輸入來源，查到 NULL 也照樣 `CFRelease`。從選單列切換不經過提示框，只是切不過去。第一次安裝與從設定程式加入一種時清掉全部；更新時只清內容缺少這一版任何一種輸入法的（`renewInputSourceCaches`）。已經開著的程式要重新開啟。當機紀錄裡沒有輸入法的程式碼，認這兩行：`CFRelease() called with NULL`、`-[TUINSCursorUIController _selectCurrentInputSource]`。

背景項目接管保留新舊 App 的完整簽章（#213）。0.2.5 曾把備份裡的 LaunchAgent plist 改名，以阻止舊外殼把 SMAppService 登記拉回備份（#205），但這會破壞 App 的資源封印；更新器現在只還原既有的 `.inactive`，不再改動完整 App。舊選單每 15 秒執行目前安裝位置更新器的 `status`；需要交接時，由既有的單次 `schedule adopt` 在使用者離開、沒有組字且停手後請舊外殼退場，再以新版 App 接管排程並喚起一次。使用者關閉背景執行或移除排程時不重新啟用；安裝、回復交易尚未結束或仍需重新登入時繼續等待。已完成的安裝以 App 執行檔與收據身分記在 App 外的 `update/agent-shell`，同版重裝或回復也會重新判斷，正常的選單輪詢不反覆掃描程序。這個交接只處理已安裝的版本，不會下載或接受待安裝更新。

```sh
./0c-update rollback     # 換回上一個 App（含原型）；目前的 App 移入備份，可再次 rollback 撤回
./0c-update uninstall    # App 移入備份；個人詞庫、設定與備份保留。固定路徑的 0c-update 一併移除，要用安裝包或備份裡的那一支 rollback
./0c-update settings     # 神經選字、補標點、前文設定；set 切換
```

開發時仍可用 `make install DATA_DIR=...` 做首次安裝（已有 `0c.app` 或 `Zuin.app` 時會停止）。

## 行為與儲存位置

- 標準、倚天 41 鍵或許氏注音排列，以及漢語拼音（#324）（核心依 `keyboard-layout` 設定解讀，外殼把按鍵原樣交給核心）；啟用時要求 US 鍵盤配置。組字、游標、退格、標點、候選分頁／反白、數字選字、Enter／Esc 與 Tab 補全沿用核心。
- 候選面板支援滑鼠點選。補全顯示在面板中，接受前不放進應用程式的組字區；同音替換先顯示「原詞 → 新詞」。
- 候選面板與中／英提示採系統半透明毛玻璃、圓角及陰影，跟隨 macOS 亮／暗外觀；開啟「減少透明度」時改為實色背景，候選文字不降低透明度。右側顯示「常用」「關聯」或「個人常用」：依系統詞頻、相鄰詞的機率提升與有時間衰減的個人使用證據判定，非依排名或反白決定；無足夠證據時不標示，近音候選優先保留讀音附註。標籤不改變排序、翻頁或選字 ID。
- Home／End（鍵碼 115／119，筆電是 Fn＋←／→）、PageUp／PageDown（116／121）與 Shift+Tab（送 `BackTab`）交給核心：組字中 Home／End 移到組字區頭尾，↑、PageUp／PageDown、Shift+Tab 與沒有補全的 Tab 吃掉不動作；候選窗開著時 Home／End 到第一個／最後一個候選，Backspace／Delete 同 Esc 關窗；沒在組字時交還應用程式（#106）。Command＋←／→ 是 App 的快捷鍵，照下一條處理。
- 組字中加詞與候選窗反悔鍵（#123，0.2.0）：引擎在 open 回覆的 info 回報 `vocab_keys=true` 時，只按著 Shift（沒有 Command／Control／Option）的 ←／→ 送 `ShiftLeft`／`ShiftRight`、⌫ 送 `ShiftBackspace`、Fn＋⌫（鍵碼 117）送 `ShiftDelete`；舊引擎（或自訂詞彙不能修改、引擎沒回報）時照舊忽略 Shift，Shift＋←／→ 與 ←／→ 相同（組字中不會選到 App 的文字）。組字中 Shift＋←／→ 從游標標出範圍，Enter 把標出的字連同打的注音加入詞庫，Esc 取消標示，按其他鍵取消後照常處理。標示範圍用粗底線，App 當成「目前的文節」畫：文字編輯是亮的強調色底線（其他段變暗）、Safari 是深色粗底線、Chrome 是淡藍底色；底線顏色與背景色這幾個 App 都不採用，所以不帶。Mac 筆電沒有獨立的 Delete 鍵，所以候選窗的反悔鍵是 Shift＋⌫：反白的候選是自訂詞就刪除（設定程式可復原），是學到的詞就不再推薦；候選窗沒開時 Shift＋⌫ 就是 ⌫。核心的提示（「已加入詞庫：…」、反悔鍵的結果）畫在候選面板最上面，候選窗開著時也看得到；只有提示時面板停留約 3 秒或到下一個按鍵。
- Control＋標點（#168）：注音模式按 ⌃, ⌃. ⌃' ⌃; 與 ⌃⇧/ ⌃⇧1（只按著 Control，可加 Shift；依鍵碼判斷，輸入法啟用時鍵盤固定是美式排列）送 `Ctrl+,` 等鍵名，核心打全形的 ，。、；？！ 插進組字區，沒在組字時也一樣。引擎在 open／health 回報 `ctrl_punctuation=true`（設定「Ctrl＋標點打全形」，預設開）才送；英文模式、Caps Lock 開著、設定關閉或舊引擎時照下一條交還 App。引擎冷啟動時同其他按鍵排隊，重送後引擎沒處理就補送那個全形字。
- 打錯注音時提示（#300）：快照的 `bell` 為 true（按了聲調但讀音沒有字，引擎擋下聲調）時 `render` 呼叫 `NSSound.beep()`（NSBeep，照系統的提示音設定），並 NSLog `0c: bell`。舊引擎缺欄位。
- 候選窗開著但沒有組字（沒在打字時按 ` 開的符號選單、= 開的 Emoji 選單，#283）：App 裡放一個帶底線的半形空白當佔位組字，游標在它前面。Office（Word、PowerPoint、Excel）與終端機一類的 App 沒有組字時，方向鍵、Esc 不經過輸入法、直接移動游標或叫出上一個指令，選單只剩空白鍵翻頁；有佔位後這些鍵照常交給核心。選了符號佔位換成真正的組字；關閉、送出、點到別處、切走輸入法或引擎斷線時拿掉，不會在文件裡留下空白（威注音也是放同樣的佔位）。浮動組字的欄位照舊不放組字。2026-11-12 在 .12 終端機實測改前 ↓ 無效、↑ 叫出上一個指令，改後 ↑↓←→、Esc、選字都正常；.12 沒有 Office，Office 未實測。
- Command／Control／Option 快捷鍵及無法處理的按鍵，先結束既有組字，再交還應用程式。macOS 的「中英切換鍵」預設為「不用 Shift」，使用系統的輸入來源切換，避免誤觸後留在英文模式；想用 Shift 可在設定中選右／左／左右 Shift。已儲存的 `toggle_key` 與舊版 `left_shift=true` 選擇保留，缺少設定時採新預設。啟用後單按指定的 Shift 切換注音／英文（按住超過 0.3 秒才放開不算單按，時限取核心 health 的 `shift_tap_ms`）：保留已組好的字，英數與空白插入游標處，Enter 一次提交；切到英文時清掉未打完的注音（例如 ㄋㄧ 還沒按聲調），沒按其他鍵就立刻再按一次切回時放回；切換時游標下方短暫顯示「中」或「英」（設定「切換中英時在游標旁提示」`mode-switch-hint` 關閉時不顯示，外殼看 health／open 的 `mode_switch_hint`，舊引擎沒有這一項時照舊顯示，#388）。哪一側 Shift 切換看設定「中英切換」（`toggle-key`：右／左右／左／不用 Shift（macOS 預設），#117），外殼依 health 的 `right_shift`、`left_shift` 決定，沒開的一側照舊交給系統；舊核心沒有 `right_shift` 時右 Shift 照舊切換、左 Shift 看 `left_shift`。Shift＋字母仍是大寫，系統沒有預設用到單按 Shift。Caps Lock 開啟時先送出組字並顯示「英」，之後字母輸出大寫英文，Shift＋字母也是大寫（同 macOS 系統的大寫鎖定）；關閉後回到注音並顯示「中」（#84）。Info.plist 宣告 `TICapsLockLanguageSwitchCapable`（#67），系統的「使用大寫鎖定鍵切換 ABC 及目前輸入方式」（預設開，NSGlobalDomain `TISRomanSwitchState`）因此作用在靈犀：短按由系統切換靈犀與 ABC（組字由 deactivateServer 送出），按住才開啟大寫鎖定並照上述輸出大寫；關掉該選項時 Caps Lock 就是大寫鎖定。dev.63 以前沒有宣告這個鍵，#84 誤以為該選項對第三方輸入法無效。Windows 與 Linux 不這樣做：注音模式不理 Caps Lock、照打注音，英文模式才打大寫（#168，同常見注音輸入法）。改 Info.plist 後系統要重新登記，可能要重新登入才生效（新的輸入法程序會讀到新的 Info.plist，但系統對輸入來源屬性的快取見上面 #130 的說明）。切到別的欄位或 App 時的模式由核心的 `mode-memory` 決定：macOS 預設 shared，跟著最後一次 Shift 切換（#115）；native 則每次切到新的輸入欄位或重新選用輸入法時回到開始時的模式。「開始時的中英模式」（`start-mode`：注音預設／英文，#160）由核心決定：每個新 session 從它開始（IMK 每次 activateServer 都重開 session），shared 時是引擎啟動（登入）後第一個共用的模式；外殼不必另外處理。
- 候選字大小（#396，設定 `candidate-size`）：引擎 health／open 的 `candidate_font_size`（標準 18、大 24、特大 32）存在 `CandidateSize.fontSize`（`Sources/CandidateSize.swift`，open、切回 App 與每 5 秒的背景 health 更新），`CandidatePanel` 每次顯示時照它對 18 的比例放大字級、留白、格寬與列高，標題、頁碼、附註、標籤、補全、讀音提示、提示、浮動組字與游標旁的「中」「英」一起放大；舊引擎沒有這一項時是 18。面板比螢幕的可用範圍還大時縮小字級重排（每級 2 點，最小到 18；`CandidatePanel.search` 從上一次縮到的字級開始、照比例估下一級，每個快照通常只排一次）。多排、橫排以選字鍵＋候選不折行的寬度判斷（`CandidateRow.singleLineWidth`），放大的字級先縮小、不在格子裡折行；面板放進視窗後才量，會折行的提示、標題、頁尾才照實際寬度算高度。標準字級只有一級，照舊排一次、不量。游標上下都放不下時放在空間較大的一邊（`CandidatePanel.origin`）。`make test-ui` 檢查三個字級的直排、多排、橫排不重疊、不截斷、留在螢幕內，給輸出目錄時存 `size-<點>-<排列>.png`。
- 候選與提示的位置優先用 `firstRect`，高度不足 1 點時改用 `attributes(forCharacterIndex:lineHeightRectangle:)` 的行矩形：Chrome、Arc、VS Code 等 Chromium／Electron App 與 Warp 的 `firstRect` 是約 1e-314 的未初始化值，直接採用會把候選窗固定在主螢幕左下角（#67）。Chromium／Electron 把每個 flagsChanged 交給輸入法兩次，右 Shift 的重複按下不取消單按（#71）。
- 安全輸入：系統的 `IsSecureEventInputEnabled` 是全系統狀態，回報的 PID 也只是前景 App。密碼欄位系統本來就切到 ABC，不會把按鍵交給輸入法；只有客戶端是終端機（Terminal、iTerm2、Ghostty，見 `SecureInputPolicy`）且安全輸入開著時才放行，不送模型、不學習。放行時選單列仍是靈犀、打出來卻是英文，所以每次切過來的第一個被放行的鍵在游標旁顯示「安全輸入開啟中，暫時只能打英文」3 秒，放掉後第一個事件就收掉；快捷鍵不提示。使用者自己在該終端機開著「安全鍵盤輸入」（讀它的設定，`SecureInputPolicy.entryKeys`）時不提示。這個設定只決定要不要提示，不能拿來決定要不要放行：設定關著時終端機在密碼提示也可能自己開安全輸入，和別的程式開的分不出來。提示的次數與最近時間記在 `input-method-stats.json` 的 `secure_input.notices`、`last_notice_at`；不逐鍵計數，這時打的可能是密碼，次數會洩漏長度。背景 App 留著安全輸入時，一般 App 照常輸入（#71）。前景 App 開了安全輸入後退到背景卻沒關，系統本身會把該 App 的輸入來源鎖在 ABC，這不是輸入法能處理的。
- 安全輸入被背景程式卡住時提醒（#349，`Sources/SecureInputWatch.swift` 判斷與文字、`Sources/SecureInputMonitor.swift` 讀狀態與面板）：外殼每 30 秒看一次 `IsSecureEventInputEnabled`，開著時讀 IORegistry `IOConsoleUsers` 裡這個使用者的 `kCGSSessionSecureInputPID`（開啟當下的前景 App，不一定是持有者）。前景 App 就是這個 PID（密碼欄）或前景是終端機（安全鍵盤輸入）時是正常使用；這個 PID 不在前景、同一個 PID 撐過 25 秒還開著才算卡住，之後只要它不在前景就提醒。SecurityAgent 不算，睡眠、鎖定、螢幕保護、切換使用者期間不判斷（睡眠、螢幕保護、切換使用者看通知；鎖定與是否在主控台每次直接問 `CGSessionCopyCurrentDictionary`）。同一個 PID 只提醒一次。提醒是螢幕上方置中、不啟用 App 也不拿鍵盤焦點的小視窗（不用系統通知：要授權，provisional 只進通知中心；右上角會被通知橫幅蓋住），把那個 PID 的 App 當線索寫成「開啟時在用的是 X」，第一步建議結束 X 再開（瀏覽器另提停用自動填密碼擴充功能），再來是密碼管理程式、鎖定後用密碼解鎖、登出；loginwindow、SecurityAgent、對不到 App 時不點名，只列步驟（負責人 2026-11-24）。放掉後視窗自己關掉。輸入法替別人關不掉安全輸入（每個程式只能放掉自己那一份），所以不呼叫 `DisableSecureEventInput`。卡住次數、提醒次數與最近卡住／放掉的時間記在 `input-method-stats.json` 的 `secure_input`（不記是哪個程式），匯出狀態附在 `shell.input_method_stats.secure_input`。2026-11-24 在 .15（macOS 26.7.3）以背景程式呼叫 `EnableSecureEventInput` 不放實測：前景是被記錄的 App 時不提醒、切到 Finder 約 50 秒後提醒一次、放掉 20 秒內視窗關閉；Safari 密碼欄聚焦 90 秒不提醒；同一個 PID 再卡住只記次數不再跳。
- 浮動組字（#84，`Sources/FloatingComposition.swift`）：有些欄位在每次 input 事件把輸入框 blur／focus 或換掉元件（chatgpt.com 的 ⌘K 搜尋框、Claude 桌面版的搜尋框），Chrome 隨即結束組字並把注音留成文字，IMK 約 10 ms 內呼叫 `commitComposition`。`setMarkedText` 後 0.25 秒內、不是輸入法自己送出的結束組字，就當成 App 結束的：這段組字不送出，改畫在候選面板最上面一列（含游標），App 留下的那段文字（殘字）在送出或取消時，游標仍緊接在它後面才一起換掉（Chrome 讀不到游標前的文字，改以結束當下 `markedRange` 回報的位置核對）。同一個欄位連續兩次（中間沒有組字撐到下一個按鍵），之後的組字一開始就畫在面板、App 裡不放組字。Chrome 換輸入框時 IMK 不會 activate／deactivate，以組字開頭的游標行（`attributes(forCharacterIndex:0)`，只在 App 裡還有組字時查得到，每段組字開頭查一次）與游標是否接在上次送出的文字後面認欄位，對不上就回到一般組字重試。不依 App 種類一律浮動（負責人 2026-11-06：VS Code、Slack 等 Electron App 的一般欄位 inline 正常，不改變觀感）；Claude 桌面版等 Electron App 裡會結束組字的欄位照同一套偵測救回。浮動時 App 裡不放組字（威注音放佔位空白，在這種欄位一樣會被結束、留成多餘的空白），所以網頁會收到原本的 keydown（Enter 是 keyCode 229、`isComposing` 為 false），這是這類欄位的已知限制；0.2.9 在這類欄位本來也沒有組字。
- 診斷計數（#266，`Sources/ShellStats.swift`）：啟用／停用次數、`handle` 收到的 keyDown 次數（不含安全輸入放行的按鍵）、最後一次啟用與按鍵、最近一次睡眠與喚醒（`NSWorkspace` 通知）的時間、喚醒後的啟用與按鍵次數、浮動組字次數與用在哪些 App（只有 bundle ID），寫在 `~/Library/Application Support/0c/input-method-stats.json`（有變化後最多每 5 秒寫一次，睡眠、喚醒、浮動組字時立即寫）。`0c-update status -json -diagnostics`（設定程式的匯出狀態）附在 `shell.input_method_stats`。不記按鍵、文字或欄位內容。主執行緒停頓（#391）：按鍵（`handle`）、選單、選單動作、`activateServer`／`deactivateServer`、`commitComposition`、引擎冷啟動的重送計時器與安全輸入檢查在主執行緒上做了 0.3 秒以上時，記在 `main_thread_stalls`（次數、最長幾毫秒、各來源次數、最近一次的時間與來源；來源只是這幾個固定名稱）；主執行緒卡住時系統把按鍵原樣交給 App、組字從 App 消失。只量得到這幾個入口裡的停頓，卡住的那段結束後才記得到。
- 每個 InputMethodKit controller 有獨立 session，失焦／切換輸入法提交組字並關閉連線。維持 InputMethodKit 的預設滑鼠行為，點到組字區外時提交。
- 引擎第一次輸入時自動啟動，所有連線結束後閒置約 300 秒退出（神經模型重新載入約數秒，期間以統計引擎服務）。IPC 每次交易上限 1 秒，訊框上限 1 MiB。
- 前文：提交後下一段組字前，以 `selectedRange`／`attributedSubstring` 核對游標（無選取）前正是剛提交的文字，才請引擎採用；讀到的文字只比對、不送出。`ZUIN_DOCUMENT_CONTEXT=0` 讓外殼完全不追蹤，使用者設定用 `0c-update set document-context off`。
- 引擎斷線時，保留已顯示的組字為一般文字並放行當前按鍵；下一鍵開新 session。第一版沒有 Fcitx5 的組字重播，避免對回應遺失的提交自動重試。

| 內容 | 路徑 |
|---|---|
| 程式與系統字典 | `~/Library/Input Methods/0c.app/Contents/` |
| 個人學習 | `~/Library/Application Support/0c/user.json`（舊位置 `Zuin` 為指向它的連結） |
| 設定、安裝收據與備份 | `~/Library/Application Support/0c/settings.json`、`install-receipt.json`、`backups/` |
| 設定程式 | `0c.app/Contents/Helpers/0c-settings.app`（選單「設定…」→ `0c-update open-settings`；`features.vocab` 為 true 時下面多「我的詞彙…」→ `open-settings vocab`） |
| 設定入口 | `~/Applications/靈犀注音設定（0c）.app` → `~/Library/Application Support/0c/bin/0c-update open-settings`；內附來源 `0c.app/Contents/Helpers/0c-settings-launcher.app` |
| AI 工具用的轉接（#126） | `0c.app/Contents/MacOS/0c-mcp`（只支援 stdio 的 AI 工具設定填這個路徑；`make app MCP=<執行檔>` 內附，`scripts/package_macos.py` 自動建置） |
| IPC socket | `~/Library/Caches/0c/engine.sock` |
| 自動更新排程 | `0c.app/Contents/Library/LaunchAgents/com.biggo.0c.update.plist`，執行 `0c.app/Contents/MacOS/0c-update auto`；以 SMAppService 註冊（`0c --update-agent register\|unregister\|status\|open-settings`），系統設定的背景項目顯示「靈犀注音」 |

個人詞庫不包在 App 裡，重建 App 不會覆蓋；引擎定期存檔及正常退出時存檔。本版未加入操作 trace 或完整桌面管理程式；設定與更新可從輸入法選單操作，完整更新驗收見 ime#13。密碼欄位是否由 macOS 正確切換回系統鍵盤，仍列在人工驗收項目。

### 靈犀字根（倉頡、速成、行列、大易、靈米與自訂碼表）

靈犀字根是另一個 App（`0c-zigen.app`），用同一份原始碼建置，可以和靈犀注音裝在同一台、同一個帳號（[docs/zigen-product.md](../../docs/zigen-product.md)）。靈犀注音只有注音一種輸入模式，App 與安裝檔裡沒有這幾種的模式、圖示與詞庫。

```sh
make PRODUCT=zigen DATA_DIR=/絕對路徑/資料包   # 輸出 build/zigen/0c-zigen.app，資料包要有 zigen/
make test-zigen                                # 輸入規則、輸入來源、更新選單
```

安裝檔用 `scripts/package_macos.py --product zigen`，兩個架構各建一次；不附模型與 `0c-mcp`。`scripts/package_macos_pkg.py` 依套件裡的 `release.json` 決定是哪一套，不必再指定。

會互相認錯的名稱都在 `Sources/Product.swift`（Swift）與 `internal/product`（Go），兩邊由 `internal/product/macos_test.go` 核對，連同 Makefile、兩份 `Info.plist` 與排程的 plist。靈犀字根自己的 plist 與系統顯示的名稱在 `zigen/`，其他檔案共用；新增 Info.plist 的項目時兩份都要改，測試會比對。

靈犀倉頡、靈犀速成、靈犀行列、靈犀大易、靈米、靈犀自訂碼表是同一個 App 的六個輸入模式（`Sources/InputKind.swift`）。系統以 `setValue(_:forTag:client:)` 通知目前的模式：每次切過來在 `activateServer` 之後，彼此互換時也會；換種類時先送出組字，下一個按鍵開新的 session。外殼行程重新啟動（更新、當掉）後，留在同一個輸入框的 App 以為輸入法還啟用著：系統不再呼叫 `activateServer`，也不通知模式，第一個按鍵直接進到新的控制器（macOS 27.2.1 實測）。所以控制器沒準備過時由第一個按鍵補做（`InputController.prepare`，也包括固定美式排列，靈犀注音走同一條路）；目前的模式一律讀 `InputKind.current`，收到第一次通知之前它用 `TISCopyCurrentKeyboardInputSource` 問系統，問到的不是這個 App 的模式時不改。引擎不支援或資料包缺少詞庫時，按鍵原樣交給 App，游標旁提示一次「靈犀倉頡無法使用」、選單第一行也寫著；引擎換好後下一個按鍵就恢復。靈米與自訂碼表還沒匯入碼表時也是這樣，提示改成 `internal/product` 的 `NoTable` 那一句（[docs/zigen-tables.md](../../docs/zigen-tables.md)），每次切過來提示一次；匯入後下一個按鍵就能打。

候選窗的選字鍵標籤照引擎給的畫（`Snapshot.candidateKey`）：空字串是現在按不到，不畫也不補位置數字；`␣` 是空白鍵。反白是 -1 時沒有反白的候選，滑鼠照樣點得到。沒在打字時哪些鍵要處理也由引擎決定：可見的 ASCII 與空白都送，引擎不處理的交還 App（大易的 `'` `[` 打標點、行列的數字交還）。

首次安裝只向系統登記，不替使用者啟用任何一種，也不跳詢問（`InputSourcePlan.awaitingChoice`）。六個模式的 `tsInputModeDefaultStateKey` 都是 false。macOS 27.2.1 實測：

- 只登記就會出現在「系統設定 → 鍵盤 → 輸入方式 → ＋ → 繁體中文」，名稱與圖示正確，不必登出，也不必先啟用其中一個。從這裡加入不會再跳「允許」，只加入選的那一種。
- 更新與回復不改使用者加入了哪些，也不再詢問。從只有倉頡、速成的 0.9.8 更新上來，啟用清單前後完全相同，新增的留給使用者自己加入（實測時新增的是靈米與自訂碼表，行列、大易的宣告方式相同）。
- 使用者全部移除後，系統的清單仍留著最後一種的紀錄，但沒有父項；這不算加入，更新時不能再請系統啟用（`InputSourcePlan`）。

用 .pkg 第一次安裝時，安裝完自動打開「靈犀字根設定」，讓使用者加入要用的輸入法（`scripts/package_macos_pkg.py` 的 `POSTINSTALL_ZIGEN`）。更新、`installer` 指令（帶 `COMMAND_LINE_INSTALL`）與沒有圖形桌面時不開；打不開不影響安裝結果。

`0c-zigen-update input-methods` 列出有沒有加入（看系統的啟用清單），`add <種類>` 加入一種，`remove <種類>` 移出清單，設定程式用的也是它；種類是 `cangjie`、`quick`、`array`、`dayi`、`lingmi`、`table`。系統的詢問寫的是呼叫的程式，所以由 App 自己呼叫 TIS（`0c-zigen --input-methods <App>`、`--add-input-method <App> <種類>`、`--remove-input-method <App> <種類>`），更新器只解析結果。加入在 macOS 27.2.1 實測：

- 沒開「系統設定」時跳出「要允許『靈犀字根』啟用『靈犀速成』嗎？」。最多等 20 秒，沒按到就回報請按「允許」，之後才按照樣生效。
- 第一次加入會問兩次：先是「啟用『靈犀字根』」（父項），允許後才能問選的那一種。一個詢問只對應一個來源，沒有辦法合成一次；從「系統設定」加入則不問。
- 「系統設定」開著時不跳詢問，也不回報錯誤，只把它叫到最前面。使用者自己開著時不送要求，請使用者先關閉再加入一次。詢問本身也會打開「系統設定」並留著，所以每次按完「允許」由 App 請它結束，第二個詢問與接著加入的另一種才問得出來（`InputMethodAddition.run`；`NSRunningApplication.terminate` 不必授權）。
- 選單的系統程式（`TextInputMenuAgent`）不會重讀更新前載入的清單，更新才多出來的輸入法在選單裡是一列空白。加入前重啟它一次；使用者自己從「系統設定」加入的，由更新後的輸入來源檢查重啟一次（`input-source-check.json` 的 `methods`）。
- 同一次登入裡移除 App 再重裝，選單要登出再登入才會列回來，重啟選單程式沒有用；這時 TIS 已回報啟用，由程式切換也打得出字。靈犀注音 0.9.7 也一樣，是系統的行為。

移除通常要使用者自己按。macOS 27.2.1 實測：

- 系統的啟用清單只有「系統設定」與有「完整磁碟取用權限」的程式改得動。一般程式（包括設定程式）呼叫 `TISDisableInputSource` 會得到成功，選單裡那一種也不見了，但清單沒有變，「系統設定」裡還在。所以改不動時不呼叫，改為打開「系統設定」的輸入方式清單，輸出要選哪一種、按「−」，設定程式寫在那一列下面（`InputMethodRemoval`）。使用者按完，設定程式重查就顯示未加入。
- 從 ssh 執行時改得動（系統給遠端登入完整磁碟取用權限），會直接移除，選單立刻更新，也不跳詢問。**在 ssh 裡測移除得到的結果不代表一般使用者**；要用 LaunchAgent 或設定程式發起。
- 改得動時先看是不是正在用這一種，是就先換成 ABC，再停用那個模式，其他的留著。只剩一種時停用模式沒有作用，要停用父項。
- 移除後再加入，每一種照樣問一次「允許」，不必重啟選單程式就會出現。全部移除過的話，允許父項時最後移除的那一種會跟著回來：加入的就是它時只問一次，加入別種時問兩次，而且清單裡會多出它。

`Tests/Zigen/desktop.swift` 是真機探針，在測試帳號登入的桌面執行：兩套都裝好時檢查三種輸入法各自打得出字與互相切換；只剩一套時在後面加上要驗的模式，例如 `desktop 報告.txt Cangjie Quick`。

## 驗證

在 macOS 執行 `go test ./...` 時，請把 `TMPDIR` 設為短且非連結的目錄（例如 `/private/tmp/...`）：預設 `/var/folders/...` 超過 unix socket 路徑上限，且 `/var` 是連結，安裝測試會依設計拒絕。

`make test` 以隔離暫存目錄與 C17 引擎 驗證組字、UTF-16 游標、候選 ID、一般／同音 Tab 補全、提交／取消、欄位隔離、斷線重啟、鍵盤快捷鍵、分段 IPC 回應、超長／截斷訊框與逾時；不讀寫日常個人詞庫。

`make test-ui` 驗證候選面板排版、螢幕邊界、點選 ID 與不能取得主視窗／鍵盤焦點的設定，另檢查亮／暗外觀、標籤對齊與整列點選、近音附註及降低透明度的實色回退；有圖形桌面時短暫顯示面板，沒有螢幕時會標明改用模擬螢幕範圍。不切換目前輸入來源。早期 6 項面板檢查曾使用無螢幕模式；各次執行環境以報告為準，實際跨應用焦點行為仍在 ime#30 追蹤。

安裝後需在 TextEdit、Safari／Chrome 文字欄位、Terminal 各檢查：

1. `a86qi6`（麻婆）組字，Tab 補全、Enter 提交；空白組字時 Tab／Enter 交還應用程式；組字中沒有補全的 Tab、↑、PgDn 吃掉不動作。
2. `]`、↓ 開候選；方向鍵、翻頁、數字、滑鼠與 Esc；候選框跟隨游標且不搶走輸入焦點。
3. 中文前後有 emoji 時，左右移動、Home／End（Fn＋←／→）和退格仍正確；多螢幕與螢幕邊緣候選位置。
4. 組字中點擊其他欄位、切换 App／輸入來源、Command＋C／V／A；不可重複提交或跨欄位殘留。
5. 密碼欄位與 Secure Keyboard Entry 回到系統鍵盤；睡眠／喚醒及引擎意外結束後仍能繼續輸入。

平台依據：[Apple IMKServer](https://developer.apple.com/documentation/inputmethodkit/imkserver)、[IMKServerInput](https://developer.apple.com/documentation/inputmethodkit/imkserverinput)。候選位置使用 SDK `IMKTextInput` 所定義的「相對組字區 UTF-16 位置」，不是整份文件的位置。

### 選字位置

設定 → 選字 →「修改字詞的位置」可選游標前方／後方。macOS 預設前方：`他│好` 按 ↓ 修改「他」，詞尾按 ↓ 可重選整個詞；候選內 Tab 切換詞長時向左延伸或縮短。選字後游標位置保持不變。若習慣原有方式，可選「游標後方」，或執行 `0c-update set candidate-cursor after -apply`；改回前方使用 `before`。尚未儲存這項設定的既有安裝也採前方預設。

候選窗標示 `修改「他」 · Tab 切換詞長`，讓單字與整詞的替換範圍可見；多排上下鍵可跨頁並在頭尾切換詞長。
