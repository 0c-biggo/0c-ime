# 靈犀字根總覽的「倉頡與速成」（#433）的 UI 測試，由 zigen.sh 載入（共用 launch、check、new_home、tabs 等函式）。
# 這裡是沒有 features.tables 的舊版 0c-update：只有兩列、只能加入。有碼表的六列在 tables.sh（#463）。
# input-methods 由假的 0c-update（fake-update.py，FAKE_INPUT_METHODS）依契約回應；status、settings 照舊轉給真的 0c-update。
# 「加入」是總覽最上面的兩個按鈕：側欄之後第一個是倉頡，再一個是速成。
# 已加入就沒有按鈕，按到的會是後面的「查看」；由收到的指令確認沒有再加入。截圖 im-*.png。

IMFAKE=/src/platforms/settings/test/fake-update.py
im_state() { echo "$(home_of "$1")/input-methods.json"; }
im_home() { # 場景 狀態 JSON
  new_home "$1"
  state_json "$1" idle ',"last_check":"2026-12-25T01:00:00Z","last_success":"2026-12-25T01:00:00Z"'
  python3 "$IMFAKE" --init "$(home_of "$1")/fake-vocab.json" empty
  printf '%s\n' "$2" > "$(im_state "$1")"
}
im_launch() { # 場景 [頁面]
  local name=$1
  env HOME="$(home_of "$name")" REAL_UPDATER="$UPDATE_BIN" $(calls_env "$IMFAKE") FAKE_VOCAB="$(home_of "$name")/fake-vocab.json" \
    FAKE_INPUT_METHODS="$(im_state "$name")" FAKE_LOG="$(home_of "$name")/fake.log" "$SETTINGS_BIN" --page "${2:-overview}" >"/tmp/app-$name-overview.log" 2>&1 &
  APP_PID=$!
}
im_calls() { grep -c "\"op\": \"input-methods\", \"args\": \[$2\]" "$(home_of "$1")/fake.log" 2>/dev/null || true; } # 場景 參數
im_called() { [ "$(im_calls "$1" "$2")" -ge "$3" ]; } # 場景 參數 至少幾次
im_added() { python3 -c "import json,sys; sys.exit(0 if sys.argv[2] in json.load(open(sys.argv[1]))['added'] else 1)" "$(im_state "$1")" "$2"; }
im_requeried() { # 場景：最後一次 add 之後又查詢過
  python3 - "$(home_of "$1")/fake.log" <<'PY'
import json,sys
calls=[e['args'] for e in map(json.loads,open(sys.argv[1])) if e.get('op')=='input-methods']
last=max((i for i,a in enumerate(calls) if a),default=None)
sys.exit(0 if last is not None and [] in calls[last+1:] else 1)
PY
}
im_scene() { # 場景 狀態 截圖檔名：只開總覽、截圖
  im_home "$1" "$2"; im_launch "$1"
  if window_up; then ready; wait_for 5 im_called "$1" '' 1; sleep .5; window_shot "$3"; ok "$1 總覽截圖"
  else bad "$1/overview 視窗沒有出現"; cat "/tmp/app-$1-overview.log"; fi
}

# ---- 兩種都還沒加入：先加速成，焦點移到倉頡那顆，再按一次加入倉頡 ----
im_scene imadd '{"added":[]}' im-none
check "開總覽就查詢、沒有自己加入任何一種" im_called imadd '' 1
check "還沒按就沒有加入" bash -c "! grep -q '\"add\"' '$(home_of imadd)/fake.log'"
tabs $((NAV + 2)); xdotool key space
check "第二顆「加入」：加入速成" wait_for 10 im_added imadd quick
check "加入後重新查詢狀態" wait_for 10 im_requeried imadd
sleep 1; window_shot im-one-added
xdotool key space
check "加入速成後焦點在倉頡那顆：空白鍵加入倉頡" wait_for 10 im_added imadd cangjie
sleep 1; window_shot im-both-added
xdotool key Tab space; sleep 1
check "已加入就沒有按鈕，兩種各只加入一次" bash -c "[ \"\$(grep -c '\"add\"' '$(home_of imadd)/fake.log')\" = 2 ]"
stop_app

# ---- 還有一步要使用者做（macOS 的詢問）：說明在那一列下面；清單列出後，視窗重新取得焦點就變成已加入 ----
im_scene imnote '{"added":[],"add":"pending","note":"請在跳出的詢問按「允許」"}' im-note-before
tabs $((NAV + 1)); xdotool key space
check "倉頡送出加入" wait_for 10 im_called imnote '"add", "cangjie"' 1
check "等使用者允許時也重新查詢" wait_for 10 im_requeried imnote
sleep 1; window_shot im-note
stop_app

# ---- 加入失敗：顯示原因，按鈕留著可以再按；其他設定不受影響 ----
im_scene imfail '{"added":[],"add":"fail","note":"系統拒絕了這個變更"}' im-fail-before
tabs $((NAV + 2)); xdotool key space
check "速成送出加入（失敗）" wait_for 10 im_called imfail '"add", "quick"' 1
wait_for 10 im_requeried imfail; sleep 1; window_shot im-fail
xdotool key space
check "失敗後焦點還在同一顆，可以再按一次" wait_for 10 im_called imfail '"add", "quick"' 2
stop_app

# ---- 查不到清單：說明原因、沒有按鈕，總覽其他部分照常 ----
im_scene imquery '{"added":[],"query":"fail"}' im-query-fail
tabs $((NAV + 1)); xdotool key space; sleep 1.5
check "查不到清單：沒有「加入」可按" bash -c "! grep -q '\"add\"' '$(home_of imquery)/fake.log'"
check "查不到清單：設定程式仍在執行" kill -0 "$APP_PID"
stop_app

# ---- 系統套件安裝（#181）：照樣顯示、照樣能加入（0c-zigen-update 放行由 TestZigenPackageManagedAllowsInputMethods 驗） ----
im_scene imsys '{"added":[],"package_manager":true}' im-system
tabs $((NAV + 2)); xdotool key space
check "系統套件安裝也能加入" wait_for 10 im_added imsys quick
stop_app
