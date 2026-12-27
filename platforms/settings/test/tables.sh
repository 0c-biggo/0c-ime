# 靈犀字根總覽的六種輸入法與匯入碼表（#463）的 UI 測試，由 zigen.sh 在 input-methods.sh 之後載入（共用 im_* 函式）。
# 狀態檔有 tables 時，假的 0c-update（fake-update.py）當成有 features.tables 的版本；檔案對話框是真的 GTK 對話框。
# 總覽的 Tab 站：倉頡、速成、行列、大易各一個，接著是靈米與自訂碼表那兩列的按鈕。匯入頁：回到總覽、刪除碼表（有碼表時）、
# 從已安裝的匯入（supported 時）、選擇檔案、網址、下載並匯入。截圖 tb-*.png。

READY='{"state":"ready","file":"liu.cin","chars":13000,"imported_at":"2026-12-26T10:00:00+08:00"}'
tb_calls() { python3 - "$(home_of "$1")/fake.log" "$2" <<'PY'
import json,sys
print(sum(e.get('op')=='tables' and ' '.join(e['args'])==sys.argv[2] for e in map(json.loads,open(sys.argv[1]))))
PY
}
tb_called() { [ "$(tb_calls "$1" "$2")" -ge "${3:-1}" ]; } # 場景 參數（以空白接起來） 至少幾次
tb_state() { # 場景 種類 → 狀態與檔名
  python3 -c "import json,sys; t=json.load(open(sys.argv[1]))['tables'].get(sys.argv[2],{}); print(t.get('state','none'),t.get('file',''))" "$(im_state "$1")" "$2"
}
tb_is() { [ "$(tb_state "$1" "$2")" = "$3" ]; }
tb_scene() { im_scene "$@"; wait_for 10 tb_called "$1" ''; sleep .3; window_shot "$3"; }
tb_open() { tabs "$1"; xdotool key space; sleep .5; } # 按第幾個 Tab 站的按鈕打開匯入頁；焦點移到標題，往後數是頁內的控制項
tb_slow_pid() { python3 - "$(home_of "$1")/fake.log" <<'PY'
import json,sys
pids=[e['pid'] for e in map(json.loads,open(sys.argv[1])) if e.get('op')=='tables-slow']
print(pids[-1] if pids else '')
PY
}
tb_slow() { [ -n "$(tb_slow_pid "$1")" ]; }
tb_gone() { ! kill -0 "$(tb_slow_pid "$1")" 2>/dev/null; }
dialog_window() { TITLE='選擇碼表檔' app_window; }
dialog_up() { [ -n "$(dialog_window)" ]; }
dialog_down() { [ -z "$(dialog_window)" ]; }
# 按視窗的關閉鈕：Xvfb 沒有視窗管理員，自己送 WM_DELETE_WINDOW（這版 xdotool 還沒有 windowquit）。
close_window() { python3 - "$(app_window)" <<'PY'
import ctypes,sys
X=ctypes.CDLL('libX11.so.6')
for name in ('XOpenDisplay','XInternAtom'): getattr(X,name).restype=ctypes.c_ulong
class Message(ctypes.Structure): # XClientMessageEvent，補到 XEvent 的大小
    _fields_=[('type',ctypes.c_int),('serial',ctypes.c_ulong),('sent',ctypes.c_int),('display',ctypes.c_ulong),('window',ctypes.c_ulong),
              ('kind',ctypes.c_ulong),('format',ctypes.c_int),('data',ctypes.c_long*5),('pad',ctypes.c_long*24)]
display=ctypes.c_void_p(X.XOpenDisplay(None)); window=int(sys.argv[1])
atom=lambda name: X.XInternAtom(display,name,0)
event=Message(33,0,1,display.value,window,atom(b'WM_PROTOCOLS'),32,(ctypes.c_long*5)(atom(b'WM_DELETE_WINDOW')))
X.XSendEvent(display,ctypes.c_ulong(window),0,ctypes.c_long(0),ctypes.byref(event)); X.XSync(display,0)
PY
}

# ---- 新版大易下載後直接加入，移除後再加入不再下載 ----
tb_scene tbdayi '{"added":["cangjie"],"tables":{"dayi":{"state":"none"}}}' tb-dayi-download
tabs $((NAV + 4)); xdotool key space
check "大易按「下載並加入」" wait_for 10 im_added tbdayi dayi
check "使用固定來源下載大易" tb_called tbdayi 'download dayi'
sleep 1; window_shot tb-dayi-ready
xdotool key space
check "下載後可以移除" wait_for 10 im_called tbdayi '"remove", "dayi"' 1
sleep 1; xdotool key space
check "再次加入使用已下載的碼表" wait_for 10 im_called tbdayi '"add", "dayi"' 1
check "只下載一次" test "$(tb_calls tbdayi 'download dayi')" = 1
sleep 1; xdotool key shift+Tab space # 管理碼表
sleep .5; xdotool key Tab space # 刪除碼表
check "刪除大易碼表" wait_for 10 tb_called tbdayi "delete dayi"
sleep 1; xdotool key space
check "刪除後可重新下載" wait_for 10 tb_called tbdayi "download dayi" 2
stop_app

# ---- 行列、大易內建碼表：按一下就加入，再按一次移除 ----
tb_scene tbbuiltin '{"added":["cangjie"],"tables":{}}' tb-builtin
tabs $((NAV + 3)); xdotool key space
check "第三列「加入」：加入行列" wait_for 10 im_added tbbuiltin array
sleep 1; window_shot tb-array-added
xdotool key --delay 120 Tab space
check "第四列「加入」：加入大易" wait_for 10 im_added tbbuiltin dayi
sleep 1; xdotool key space
check "焦點在大易的「移除」：空白鍵移除" wait_for 10 im_called tbbuiltin '"remove", "dayi"' 1
stop_app

# ---- 只認得四種的 0c-update：不列行列與大易，其他照常 ----
tb_scene tbfour '{"added":["cangjie"],"tables":{},"kinds":["cangjie","quick","lingmi","table"]}' tb-four
tabs $((NAV + 2)); xdotool key space
check "四列時速成照樣加入" wait_for 10 im_added tbfour quick
stop_app

# ---- 找得到已安裝的碼表：按一下就匯入並加入；移除後碼表還在 ----
tb_scene tbhome '{"added":["cangjie"],"tables":{},"installed":{"supported":true,"path":"C:\\Program Files\\BoshiamyTIP\\liu-uni.tab"}}' tb-home
tabs $((NAV + 6)); xdotool key space # 倉頡「移除」、速成、行列、大易「加入」、其他方式、匯入
check "靈米按「匯入」：從已安裝的碼表匯入" wait_for 10 tb_called tbhome 'import lingmi --installed'
check "匯入後靈米有碼表" wait_for 10 tb_is tbhome lingmi 'ready liu-uni.tab'
check "匯入後靈米已加入" im_added tbhome lingmi
sleep 1; window_shot tb-imported
xdotool key space
check "焦點在靈米的「移除」：空白鍵移除" wait_for 10 im_called tbhome '"remove", "lingmi"' 1
sleep 1; window_shot tb-removed
check "移除後不在清單，碼表還在" bash -c "$(declare -f home_of im_state im_added tb_state tb_is); ! im_added tbhome lingmi && tb_is tbhome lingmi 'ready liu-uni.tab'"
check "倉頡沒有被動到" im_added tbhome cangjie
stop_app

# ---- 選擇檔案：真的系統對話框。按取消不做事；選了就匯入，路徑有空白也一樣 ----
im_home tbfile '{"added":[],"tables":{}}'
mkdir -p "$(home_of tbfile)/my tables"; echo x > "$(home_of tbfile)/my tables/array 30.cin"
im_launch tbfile
if window_up; then
  ready; wait_for 10 tb_called tbfile ''; sleep .5
  tb_open $((NAV + 6)) # 倉頡、速成、行列、大易、靈米「匯入碼表」、自訂碼表「匯入碼表」
  window_shot tb-import-table
  tabs 1; xdotool key space
  check "選擇檔案：開了系統的檔案對話框" wait_for 10 dialog_up
  sleep .5; import -window root "$OUT/tb-dialog.png"
  xdotool windowfocus "$(dialog_window)"; xdotool key --delay 100 Escape
  check "對話框按 Esc 關掉" wait_for 10 dialog_down
  check "沒選檔案就不匯入" tb_is tbfile table 'none '
  xdotool windowfocus "$(app_window)"; sleep .5; xdotool key space
  check "焦點還在「選擇檔案…」：可以再開一次" wait_for 10 dialog_up
  xdotool windowfocus "$(dialog_window)"; sleep .3
  # 打「/」時對話框才換成路徑輸入欄，緊接著的下一個字會漏掉（/tmp 變成 /mp）。先打「/」，等輸入欄好了再打其餘的。
  path="$(home_of tbfile)/my tables/array 30.cin"
  xdotool type /; sleep .5; xdotool type --delay 40 "${path#/}"; sleep .5; xdotool key Return
  check "選的檔案匯入成自訂碼表" wait_for 10 tb_is tbfile table 'ready array 30.cin'
  check "匯入後自訂碼表已加入" wait_for 10 im_added tbfile table
  sleep 1; window_shot tb-file-imported
else bad "tbfile/overview 視窗沒有出現"; cat /tmp/app-tbfile-overview.log; fi
stop_app

# ---- 從網址下載：取消會結束下載的行程；網址留著，可以再下載 ----
tb_scene tburl '{"added":[],"tables":{},"import":"slow"}' tb-not-found
tb_open $((NAV + 5))
tabs 2; xdotool type --delay 40 'https://example.com/liu.cin'; xdotool key Return
check "網址原樣交給 0c-update" wait_for 10 tb_called tburl 'import lingmi --url https://example.com/liu.cin'
check "下載還在進行" wait_for 10 tb_slow tburl
sleep .5; window_shot tb-downloading
xdotool key space # 下載中焦點在「取消」
check "取消：下載的行程馬上結束" wait_for 3 tb_gone tburl
sleep .5; window_shot tb-cancelled
check "取消後沒有碼表" tb_is tburl lingmi 'none '
xdotool key space
check "取消後可以再下載同一個網址" wait_for 10 tb_called tburl 'import lingmi --url https://example.com/liu.cin' 2
sleep .3; close_window
check "下載中關掉視窗：設定程式結束" wait_for 10 bash -c "! kill -0 $APP_PID 2>/dev/null"
check "下載的行程也結束" wait_for 3 tb_gone tburl
stop_app

# ---- 更換失敗：說明原因，原本的碼表不動；接著刪除碼表 ----
tb_scene tbfail '{"added":["lingmi"],"tables":{"lingmi":'"$READY"'},"import":"fail","import_error":"這個網址是網頁，不是碼表檔。請貼碼表檔案的網址。"}' tb-ready
tb_open $((NAV + 5))
tabs 3; xdotool type --delay 40 'https://example.com/page'; xdotool key Return
check "更換碼表送出網址" wait_for 10 tb_called tbfail 'import lingmi --url https://example.com/page'
sleep 1; window_shot tb-failed
check "失敗後原本的碼表還在" tb_is tbfail lingmi 'ready liu.cin'
xdotool key --delay 120 shift+Tab shift+Tab space # 網址 → 選擇檔案 → 刪除碼表
check "刪除碼表" wait_for 10 tb_called tbfail 'delete lingmi'
sleep 1; window_shot tb-deleted
check "刪除後也不在清單" bash -c "$(declare -f home_of im_state im_added); ! im_added tbfail lingmi"
stop_app

# ---- 碼表壞了 ----
tb_scene tbbroken '{"added":["lingmi"],"tables":{"lingmi":{"state":"broken","detail":"檔案不完整"},"table":'"$READY"'}}' tb-broken
stop_app
