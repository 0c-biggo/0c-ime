# 更新頁的「新版內容」（#410）的 UI 測試，由 smoke.sh 載入（共用 launch、check、new_home、state_json、tabs 等函式）。
# 用真的 0c-update 與真的設定程式，不連網：內容先放在快取（update/release-notes.json，來源是正式的官網清單網址），
# 快取有要列的版本時 0c-update 不連線；「取不到」的場景把索引指到本機沒有人聽的埠。
#   - 有新版：notes -json 列目前版本之後到新版為止的每一版，分「所有系統」與「Linux」，別的系統的項目不在裡面；
#     畫面截圖 unotes-update.png。開著 4 秒（更新頁每秒重讀狀態）只呼叫一次 notes。
#   - 已是最新版：列目前這一版；Tab 順序是 檢查更新、更新方式、內容的框、「完整更新紀錄」，Enter 把官網更新紀錄交給 xdg-open。
#   - 取不到：畫面只留「完整更新紀錄」連結，沒有錯誤提示；更新方式照樣能改。
# 兩組的顯示、框內捲動、重畫後捲動位置不變、純文字、舊版 0c-update 不呼叫由 update_notes_page_test.py（Playwright）與 update_notes_test.js 負責。

NOTES_SOURCE='https://s3.biggo.com/0c-releases/feeds/public-beta-site.json'
notes_receipt() { printf '{"version":"%s","active":true}\n' "$2" > "$(base_of "$1")/install-receipt.json"; }
notes_cache() { # 場景：快取裡有 0.2.17–0.2.19 三版
  cat > "$(base_of "$1")/update/release-notes.json" <<JSON
{"schema":1,"source":"$NOTES_SOURCE","fetched_at":"2026-12-15T01:00:00Z","entries":[
 {"version":"0.2.19","date":"2026-12-15","items":["設定程式的「更新」頁會列出新版的內容。","Linux（IBus）：候選窗不再閃一下。","Windows：工作列圖示換了。","macOS、Linux：選單多一項。"]},
 {"version":"0.2.18","date":"2026-12-10","items":["符號按 ↓ 可以換的同組符號變多了。","Mac：安裝程式修正。"]},
 {"version":"0.2.17","date":"2026-12-04","items":["這一版不該出現在新版內容裡。"]}]}
JSON
}
notes_calls() { grep -c '^start [0-9]* notes ' "$CALLS"; }
notes_json() { # 場景 Python 判斷式（d 是 notes -json 的結果）
  HOME="$(home_of "$1")" "$UPDATE_BIN" notes -json -offline | python3 -c "import json,sys; d=json.load(sys.stdin); sys.exit(0 if ($2) else 1)"
}
NOTES_TS=',"last_check":"2026-12-15T01:00:00Z","last_success":"2026-12-15T01:00:00Z","next_check":"2026-12-15T07:00:00Z"'
NOTES_TARGET=',"target":{"version":"0.2.19","kind":"core","url":"https://example.invalid/x","sha256":"'$(printf 'a%.0s' $(seq 64))'","size":123,"found_at":"2026-12-15T01:00:00Z"},"latest":{"version":"0.2.19","eligible":true}'

# 有新版：0.2.17 → 0.2.19。
new_home unotes
notes_receipt unotes 0.2.17
notes_cache unotes
state_json unotes found "$NOTES_TS$NOTES_TARGET"
check "status -json 回報 features.update_notes" bash -c "HOME='$(home_of unotes)' '$UPDATE_BIN' status -json | python3 -c \"import json,sys; sys.exit(0 if json.load(sys.stdin)['features'].get('update_notes') is True else 1)\""
check "notes -json：0.2.17 之後到 0.2.19 的兩版，新的在上，分所有系統與 Linux；別的系統不列、平台名稱拿掉" notes_json unotes "
d['ok'] is True and d['notes']['kind']=='update' and d['notes']['from']=='0.2.17' and d['notes']['to']=='0.2.19' and d['notes']['system']=='Linux'
and [v['version'] for v in d['notes']['versions']]==['0.2.19','0.2.18']
and d['notes']['versions'][0]['all']==['設定程式的「更新」頁會列出新版的內容。']
and d['notes']['versions'][0]['system']==['IBus：候選窗不再閃一下。','選單多一項。']
and d['notes']['versions'][1]['all']==['符號按 ↓ 可以換的同組符號變多了。'] and d['notes']['versions'][1]['system']==[]"
launch unotes update
if window_up; then
  ready
  wait_for 10 bash -c "grep -q '^end [0-9]* notes ' '$CALLS'"
  sleep 4 # 更新頁每秒重讀狀態；內容不重讀
  ushot unotes-update
  check "開著更新頁 4 秒：notes 只呼叫一次（每秒的狀態輪詢不重讀）" bash -c "[ \"\$(grep -c '^start [0-9]* notes ' '$CALLS')\" = 1 ]"
  check "這段時間狀態照常每秒重讀" bash -c "[ \"\$(grep -c '^start [0-9]* status ' '$CALLS')\" -ge 3 ]"
else bad "unotes/update 視窗沒有出現"; cat /tmp/app-unotes-update.log; fi
stop_app

# 已是最新版：列目前這一版；「完整更新紀錄」用鍵盤開。
new_home ucurrent
notes_receipt ucurrent 0.2.19
notes_cache ucurrent
state_json ucurrent idle "$NOTES_TS"
mkdir -p "$(home_of ucurrent)/fakebin"
printf '#!/bin/sh\nprintf "%%s\\n" "$@" >> "%s/opened-urls"\n' "$(home_of ucurrent)" > "$(home_of ucurrent)/fakebin/xdg-open"
chmod +x "$(home_of ucurrent)/fakebin/xdg-open"
check "notes -json：沒有新版時是目前這一版" notes_json ucurrent "d['notes']['kind']=='current' and [v['version'] for v in d['notes']['versions']]==['0.2.19']"
env HOME="$(home_of ucurrent)" PATH="$(home_of ucurrent)/fakebin:$PATH" $(calls_env) "$SETTINGS_BIN" --page update >/tmp/app-ucurrent-update.log 2>&1 &
APP_PID=$!
if window_up; then
  ready
  wait_for 10 bash -c "grep -q '^end [0-9]* notes ' '$CALLS'"
  sleep 1.5
  ushot unotes-current
  # 檢查更新、更新方式（原本的兩站不變，update-mode.sh 的 UMODE_SELECT），接著是內容的框、「完整更新紀錄」。
  tabs $((UMODE_SELECT + 2)); xdotool key Return
  check "第 4 個 Tab 是「完整更新紀錄」：Enter 把官網更新紀錄交給 xdg-open" bash -c "for _ in \$(seq 20); do grep -qx 'https://0c.biggo.com/updates/' '$(home_of ucurrent)/opened-urls' 2>/dev/null && exit 0; sleep .2; done; exit 1"
  check "只開了這一個網址" bash -c "[ \"\$(wc -l < '$(home_of ucurrent)/opened-urls')\" = 1 ]"
else bad "ucurrent/update 視窗沒有出現"; cat /tmp/app-ucurrent-update.log; fi
stop_app

# 取不到（索引指到本機沒有人聽的埠，沒有快取）：只留連結、不報錯，更新方式照樣能改。
new_home unone
notes_receipt unone 0.2.19
state_json unone idle "$NOTES_TS"',"feed":"https://127.0.0.1:9/feeds/none.json"'
check "notes -json 連不上：ok、notes 是 null" bash -c "HOME='$(home_of unone)' '$UPDATE_BIN' notes -json | python3 -c \"import json,sys; d=json.load(sys.stdin); sys.exit(0 if d['ok'] is True and d['notes'] is None else 1)\""
launch unone update
if window_up; then
  ready
  wait_for 10 bash -c "grep -q '^end [0-9]* notes [0-9]* 0\$' '$CALLS'"
  sleep 1.5
  ushot unotes-none
  tabs $UMODE_SELECT
  press Down
  check "取不到內容時更新方式照樣能改（自動更新 → 下載後詢問）" umode_is unone ask
else bad "unone/update 視窗沒有出現"; cat /tmp/app-unone-update.log; fi
stop_app
