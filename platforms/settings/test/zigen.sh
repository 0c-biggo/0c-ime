# 靈犀字根的設定程式（#433）的冒煙測試，由 smoke.sh 載入（共用 launch、check、new_home、tabs 等函式）。
# 側欄 9 頁：總覽、中英切換、選字、鍵盤與符號、輸出設定、我的詞彙、更新、問題排解、關於；NAV 是搜尋框加上它們。
# 截圖只截設定視窗（zigen-<頁面>.png），共用畫面的操作由靈犀注音的測試涵蓋，這裡只驗產品不同的地方。
NAV=10

# ---- 全新安裝，引擎在執行：九頁都開得起來 ----
new_home zigen
rm "$(base_of zigen)/settings.json"
state_json zigen idle ',"last_check":"2026-12-25T01:00:00Z","last_success":"2026-12-25T01:00:00Z","next_check":"2026-12-25T07:00:00Z","latest":{"version":"'"$ENGINE_VERSION"'","eligible":true}'
printf '{"version":"%s","active":true}\n' "$ENGINE_VERSION" > "$(base_of zigen)/install-receipt.json"
engine() { # 啟動引擎，等它可以連線
  mkdir -p -m 700 "$XDG_RUNTIME_DIR/${ENGINE_SOCKET%/*}"
  HOME=$(home_of zigen) "$SERVER_BIN" -data "$DATA" -user "$(base_of zigen)/user.json" -socket "$XDG_RUNTIME_DIR/$ENGINE_SOCKET" >/tmp/server.log 2>&1 &
  SERVER_PID=$!
  wait_for 10 test -S "$XDG_RUNTIME_DIR/$ENGINE_SOCKET"
}
engine
# 裝了 Fcitx5 但還沒執行的電腦：更新器讀寫這個帳號的 Fcitx5 profile（還沒有 profile，一種都沒加入）。
mkdir -p /tmp/fcitx-bin; printf '#!/bin/sh\n' > /tmp/fcitx-bin/fcitx5; chmod +x /tmp/fcitx-bin/fcitx5
PATH=/tmp/fcitx-bin:$PATH
PROFILE=$(home_of zigen)/.config/fcitx5/profile
item() { # 鍵 欄位 → settings -json 裡那一項的值
  run_update zigen settings -json | python3 -c "import json,sys; it=next(x for x in json.load(sys.stdin)['items'] if x['key']==sys.argv[1]); print(str(it.get(sys.argv[2])).lower())" "$1" "$2"
}
check "更新器看得到執行中的引擎" test "$(item document-context running)" = on
check "中文補全預設開啟" test "$(item chinese-completion running)" = on
check "個人學習預設開啟" test "$(item personal-learning running)" = on
check "不用注音讀音就能加詞" run_update zigen vocab add 靈犀科技
check "字根詞在引擎的自訂清單" grep -q '靈犀科技' "$(base_of zigen)/vocab.json"
for page in overview mode candidates keyboard output vocab update troubleshoot about; do
  launch zigen "$page"
  if window_up; then ready; sleep .5; window_shot "zigen-$page"; ok "$page 視窗出現並截圖"
  else bad "$page 視窗沒有出現"; cat "/tmp/app-zigen-$page.log"; fi
  stop_app
done

# 字根的「我的詞彙」沒有分類分頁。刪除唯一的詞時，焦點交給「復原」，按下後必須真的把詞加回來。
launch zigen vocab
if window_up; then
  ready
  tabs $((NAV + 3)) # 新增欄位、加入、刪除（唯一一筆的上下移按鈕停用）
  xdotool key Return
  zigen_words_contain() { run_update zigen vocab list -json | grep -q "$1"; }
  check "刪除自訂詞" wait_for 4 zigen_words_contain '"count":0'
  # 引擎已刪除、watch 已通知時，焦點仍可能停在「刪除」。等視窗下方中央出現深色的復原提示再按 Enter。
  undo_window=$(app_window)
  undo_visible() {
    [ -n "$undo_window" ] && [ "$(import -window "$undo_window" -gravity South -crop 160x30+0+35 +repage -colorspace Gray -format '%[fx:mean<0.6]' info:)" = 1 ]
  }
  check "畫面出現復原提示" wait_for 4 undo_visible
  window_shot zigen-vocab-undo
  xdotool key Return
  check "復原刪除的自訂詞" wait_for 10 zigen_words_contain 靈犀科技
else bad "vocab 視窗沒有出現"; cat /tmp/app-zigen.log; fi
stop_app

# ---- 總覽第二顆「加入」：真的更新器把速成寫進 Fcitx5 的輸入法清單 ----
launch zigen overview
if window_up; then
  ready; sleep .5
  check "打開總覽不會自己加入" test ! -e "$PROFILE"
  tabs $((NAV + 2)); xdotool key space
  check "速成加進輸入法清單" wait_for 10 grep -qx "Name=0c-quick" "$PROFILE"
  check "沒有加入倉頡，也沒有加入靈犀注音" bash -c "! grep -qxE 'Name=(0c-cangjie|zuin)' '$PROFILE'"
  sleep .5; window_shot zigen-overview-added
else bad "overview 視窗沒有出現"; cat /tmp/app-zigen-overview.log; fi
stop_app

# ---- 用鍵盤改設定：寫進靈犀字根自己的 settings.json，引擎交接後以新設定執行 ----
launch zigen candidates
if window_up; then
  ready
  tabs $((NAV + 5)); press space # 選字排列、看整頁、每頁候選數、打錯字根時提示、依前文選字
  check "依前文選字可關閉" grep -q '"document_context": false' "$(settings_of zigen)"
  check "套用後引擎已交接退出" wait_for 10 bash -c "! kill -0 $SERVER_PID 2>/dev/null"
  engine
  check "重新啟動的引擎用新的設定" test "$(item document-context running),$(item document-context pending)" = off,false
  second=$(HOME=$(home_of zigen) ZC_UPDATER=$UPDATE_BIN timeout 10 "$SETTINGS_BIN" --page update >/tmp/second.log 2>&1; echo $?)
  check "第二個實例很快結束（單一實例）" test "$second,$(app_windows | wc -l)" = 0,1
else bad "candidates 視窗沒有出現"; cat /tmp/app-zigen-candidates.log; fi
stop_app

# ---- 「大易」那一組：六個鍵改打地址，引擎照新的執行 ----
launch zigen keyboard
if window_up; then
  ready
  tabs $((NAV + 8)); press Right # Ctrl＋標點、標點寬度、自動加空格、Emoji 選單、將 = 放在第一項、標點操作、Shift＋空白、大易的鍵
  check "大易的鍵改成地址" grep -q '"dayi_address": true' "$(settings_of zigen)"
  sleep .5; window_shot zigen-dayi-keys
  check "套用後引擎已交接退出（大易）" wait_for 10 bash -c "! kill -0 $SERVER_PID 2>/dev/null"
  engine
  check "重新啟動的引擎打地址" test "$(item dayi-keys running),$(item dayi-keys pending)" = address,false
else bad "keyboard 視窗沒有出現"; cat /tmp/app-zigen-keyboard.log; fi
stop_app
kill "$SERVER_PID" 2>/dev/null

# ---- 總覽的「輸入法」：加入與移除，再來是匯入碼表 ----
. "$(dirname "$0")/input-methods.sh"
. "$(dirname "$0")/tables.sh"
