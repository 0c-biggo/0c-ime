# 兩套共用的設定程式（cargo feature shared）的冒煙測試，由 smoke.sh 載入（PRODUCT=shared）。
# SETTINGS_BIN 是 0c-settings，ZIGEN_SETTINGS_BIN 是同一個檔案的另一個名字 0c-zigen-settings（硬連結）；
# UPDATE_BIN、ZIGEN_UPDATE_BIN 是兩套真的 0c-update。用哪一個照系統的規則找（~/.local/bin），不用 ZC_UPDATER 指定，
# 每次呼叫都記在 $CALLS。OFFICIAL_BIN（可省略）是官網建法的靈犀注音設定。在沒有安裝 0c 套件的容器裡執行，否則會找到系統的 0c-update。截圖 shared-*.png。
IMFAKE=/src/platforms/settings/test/fake-update.py
ZHUYIN=靈犀注音設定 ZIGEN=靈犀字根設定
zh_settings() { echo "$(home_of "$1")/.local/share/0c/settings.json"; }
zi_settings() { echo "$(home_of "$1")/.local/share/0c-zigen/settings.json"; }
sh_home() { # 場景 裝了哪幾套（0c、0c-zigen）…
  local name=$1 id real home; shift
  home=$(home_of "$name")
  rm -rf "$home"; mkdir -p "$home/.local/bin"
  for id in "$@"; do
    real=$UPDATE_BIN; [ "$id" = 0c-zigen ] && real=$ZIGEN_UPDATE_BIN
    if [ "$id" = "${FAKE_ID:-}" ]; then # 這一套經過替身（fake-update.py），其他指令仍轉給真的
      python3 "$IMFAKE" --init "$home/v.json" empty
      printf '#!/bin/sh\nexport REAL_UPDATER=%s FAKE_VOCAB=%s/v.json %s FAKE_LOG=%s/fake.log\nexec python3 %s "$@"\n' "$real" "$home" "${FAKE_ENV:-}" "$home" "$IMFAKE" > "$home/fake"
      chmod +x "$home/fake"; real=$home/fake
    fi
    printf '#!/bin/sh\necho "%s $*" >> /tmp/which.log\nexport CALLS_TARGET=%s UPDATE_CALLS=%s\nexec bash %s "$@"\n' "$id" "$real" "$CALLS" "$CALLS_SH" > "$home/.local/bin/$id-update"
    chmod +x "$home/.local/bin/$id-update"
    mkdir -p "$home/.local/share/$id" # 已有設定檔的畫面就不是全新安裝
    printf '{"schema":1}\n' > "$home/.local/share/$id/settings.json"
  done
}
sh_launch() { # 場景 執行檔 頁面 [環境變數…]
  local name=$1 bin=$2 page=$3; shift 3
  : > "$CALLS"; : > /tmp/which.log
  env HOME="$(home_of "$name")" "$@" "$bin" --page "$page" >"/tmp/app-$name-$page.log" 2>&1 &
  APP_PID=$!
  window_up_as "$ZHUYIN" "$ZIGEN" && ready
}
again() { HOME=$(home_of "$1") timeout 10 "$2" --page "$3" >/tmp/second.log 2>&1; } # 場景 執行檔 頁面：已經開著時再啟動一次
titled() { [ -n "$(TITLE=$1 app_windows "$APP_PID")" ]; }
window_up_as() { # 等這個行程的視窗，名稱是其中一個
  local deadline=$((SECONDS + 30)) t
  while [ $SECONDS -lt $deadline ]; do for t in "$@"; do titled "$t" && return 0; done; sleep 0.1; done
  bad "設定視窗沒有出現"; cat "$(ls -t /tmp/app-*.log | head -1)"; return 1
}
one_window() { [ "$(TITLE='靈犀(注音|字根)設定' app_windows | wc -l)" = 1 ]; }
shows() { titled "$1" && one_window; }
sh_shot() { local id; id=$(app_windows_any); [ -n "$id" ] && import -window "$id" "$OUT/$1.png"; }
app_windows_any() { TITLE='靈犀(注音|字根)設定' app_window "$APP_PID"; }
used() { awk '{print $1}' /tmp/which.log | sort -u | paste -sd' '; } # 呼叫過哪幾套的 0c-update
switched() { # 記號：這之後另一套讀過設定，畫面已經換好
  calls_wait ready "$1"; sleep .5
}
same() { cmp -s "$1" "$2"; }

# ---- 只裝一套：用哪個名字啟動都是那一套，沒有切換 ----
sh_home only-zh 0c
for bin in "$SETTINGS_BIN" "$ZIGEN_SETTINGS_BIN"; do
  sh_launch only-zh "$bin" keyboard
  check "只裝注音，以 ${bin##*/} 啟動：注音的設定" shows "$ZHUYIN"
  check "只呼叫注音的 0c-update" test "$(used)" = 0c
  sh_shot "shared-only-zhuyin-${bin##*/}"
  stop_app
done
sh_home only-zi 0c-zigen
for bin in "$ZIGEN_SETTINGS_BIN" "$SETTINGS_BIN"; do
  sh_launch only-zi "$bin" overview
  check "只裝字根，以 ${bin##*/} 啟動：字根的設定" shows "$ZIGEN"
  check "只呼叫字根的 0c-update" test "$(used)" = 0c-zigen
  sh_shot "shared-only-zigen-${bin##*/}"
  stop_app
done

# ---- 兩套都裝：最前面兩個 Tab 站是「注音」「字根」；切過去留在同一頁，改的是那一套的設定 ----
sh_home both 0c 0c-zigen
sh_launch both "$SETTINGS_BIN" keyboard
check "以 0c-settings 啟動：注音" shows "$ZHUYIN"
sh_shot shared-both-zhuyin
cp "$(zh_settings both)" /tmp/zh-before.json 2>/dev/null || : > /tmp/zh-before.json
mark=$(calls_mark); : > /tmp/which.log
tabs 2; xdotool key space
check "按「字根」：同一個視窗換成字根" wait_for 10 shows "$ZIGEN"
switched "$mark"
check "之後呼叫的是字根的 0c-update" test "$(used)" = 0c-zigen
sh_shot shared-both-zigen
cp "$(zi_settings both)" /tmp/zi-before.json 2>/dev/null || : > /tmp/zi-before.json
tabs 11; press space # 焦點還在「字根」；搜尋框、9 頁導覽，再來是「鍵盤與符號」的第一項
check "改到字根的設定" bash -c "! cmp -s /tmp/zi-before.json '$(zi_settings both)'"
check "注音的設定沒有動" bash -c "[ ! -e '$(zh_settings both)' ] || cmp -s /tmp/zh-before.json '$(zh_settings both)'"

# ---- 改了字根的開關就馬上切到注音：寫的還是字根的設定 ----
cp "$(zi_settings both)" /tmp/zi-before.json; cp "$(zh_settings both)" /tmp/zh-before.json
mark=$(calls_mark)
xdotool key space; again both "$SETTINGS_BIN" keyboard
check "切到注音" wait_for 10 shows "$ZHUYIN"
switched "$mark"
check "改的是字根的設定" wait_for 10 bash -c "! cmp -s /tmp/zi-before.json '$(zi_settings both)'"
check "沒有寫到注音" same /tmp/zh-before.json "$(zh_settings both)"
mark=$(calls_mark); again both "$ZIGEN_SETTINGS_BIN" keyboard; check "切回字根" wait_for 10 shows "$ZIGEN"; switched "$mark"

# ---- 已經開著時從另一套的選單打開：在同一個視窗切過去，開在指定的頁面 ----
pid=$APP_PID; mark=$(calls_mark); : > /tmp/which.log
check "以 0c-settings 再啟動一次：很快結束" again both "$SETTINGS_BIN" candidates
check "同一個視窗換成注音" wait_for 10 shows "$ZHUYIN"
switched "$mark"
check "還是原來的行程" kill -0 "$pid"
check "呼叫的是注音的 0c-update" test "$(used)" = 0c
sh_shot shared-again-zhuyin
check "同一套再啟動一次：只換頁" again both "$SETTINGS_BIN" mode
sleep 1; check "還是注音" shows "$ZHUYIN"; sh_shot shared-again-mode

# ---- 詞彙頁常駐的 watch 跟著換 ----
stop_app
FAKE_ID=0c sh_home watch 0c 0c-zigen # 沒有引擎時讀不到注音的詞，也就沒有 watch，所以用替身
sh_launch watch "$SETTINGS_BIN" vocab
watch_of() { pgrep -f "$1 vocab watc[h]" >/dev/null; }
check "注音的 watch 在執行" wait_for 10 watch_of fake-update.py
again watch "$ZIGEN_SETTINGS_BIN" vocab
check "切到字根的「我的詞彙」" wait_for 10 shows "$ZIGEN"
check "注音的 watch 結束" wait_for 10 bash -c "! pgrep -f 'fake-update.py vocab watc[h]' >/dev/null"
check "字根的 watch 在執行" wait_for 10 watch_of "$ZIGEN_UPDATE_BIN"
sh_shot shared-vocab-zigen
stop_app
check "結束後沒有留下 watch" wait_for 5 bash -c "! pgrep -f 'vocab watc[h]' >/dev/null"

# ---- ZC_UPDATER（0c-update open-settings 會帶）只給啟動時的那一套 ----
printf '#!/bin/sh\necho "env $*" >> /tmp/which.log\nexec %s "$@"\n' "$UPDATE_BIN" > /tmp/env-update; chmod +x /tmp/env-update
sh_launch both "$SETTINGS_BIN" overview ZC_UPDATER="$CALLS_SH" CALLS_TARGET=/tmp/env-update UPDATE_CALLS="$CALLS"
check "帶 ZC_UPDATER 啟動時用它" test "$(used)" = env
mark=$(calls_mark); : > /tmp/which.log
again both "$ZIGEN_SETTINGS_BIN" overview
check "切到字根" wait_for 10 shows "$ZIGEN"
switched "$mark"
check "字根不用注音的 ZC_UPDATER" test "$(used)" = 0c-zigen
stop_app

# ---- 匯入碼表時不能切換；取消之後可以 ----
ih=$(home_of import)
FAKE_ID=0c-zigen FAKE_ENV=FAKE_INPUT_METHODS=$ih/im.json sh_home import 0c 0c-zigen
echo '{"added":[],"tables":{},"import":"slow"}' > "$ih/im.json"
importing() { pgrep -f 'fake-update.py tables impor[t]' >/dev/null; }
sh_launch import "$ZIGEN_SETTINGS_BIN" overview
check "以 0c-zigen-settings 啟動：字根" shows "$ZIGEN"
sleep 1
tabs $((2 + 10 + 5)); xdotool key space; sleep .5 # 兩個切換、搜尋框與 9 頁導覽，第五列是靈米的「匯入碼表」
tabs 2; xdotool type --delay 40 'https://example.com/liu.cin'; xdotool key Return
check "碼表正在下載" wait_for 10 importing
check "這時以 0c-settings 啟動：很快結束" again import "$SETTINGS_BIN" overview
sleep 1; check "還是字根，下載沒有中斷" bash -c "$(declare -f importing); importing"; check "沒有換成注音" shows "$ZIGEN"
sh_shot shared-import-blocked
xdotool key space # 焦點在「取消」
check "取消下載" wait_for 5 bash -c "! pgrep -f 'fake-update.py tables impor[t]' >/dev/null"
sleep .5; again import "$SETTINGS_BIN" overview
check "取消之後可以切換" wait_for 10 shows "$ZHUYIN"
stop_app

# ---- Wayland 再啟動一次會換新視窗；匯入時留著原來的，進度與「取消」都還在 ----
echo '{"added":[],"tables":{},"import":"slow"}' > "$ih/im.json"
sh_launch import "$ZIGEN_SETTINGS_BIN" overview XDG_SESSION_TYPE=wayland GDK_BACKEND=x11
sleep 1; old=$(app_windows_any)
again import "$ZIGEN_SETTINGS_BIN" overview
check "沒有匯入時換成新視窗" wait_for 10 bash -c "$(declare -f app_windows app_window app_windows_any); APP_PID=$APP_PID; n=\$(app_windows_any); [ -n \"\$n\" ] && [ \"\$n\" != $old ]"
sleep 2; old=$(app_windows_any); xdotool windowfocus "$old"
tabs $((2 + 10 + 5)); xdotool key space; sleep .5
tabs 2; xdotool type --delay 40 'https://example.com/liu.cin'; xdotool key Return
check "碼表正在下載" wait_for 10 importing
again import "$ZIGEN_SETTINGS_BIN" overview; sleep 1
check "匯入中再啟動一次：還是原來的視窗" test "$(app_windows_any)" = "$old"
sh_shot shared-import-again
xdotool key space
check "仍然可以取消" wait_for 5 bash -c "! pgrep -f 'fake-update.py tables impor[t]' >/dev/null"
stop_app

# ---- 官網的靈犀注音設定（OFFICIAL_BIN，不是 shared 建的）同時開著：各自是單一實例 ----
if [ -n "${OFFICIAL_BIN:-}" ]; then
  sh_launch both "$OFFICIAL_BIN" keyboard; official=$APP_PID
  HOME=$(home_of both) "$ZIGEN_SETTINGS_BIN" --page candidates >/tmp/app-both-official.log 2>&1 &
  APP_PID=$!
  check "官網注音開著時，字根另外開出來" wait_for 15 titled "$ZIGEN"
  check "官網注音還在" kill -0 "$official"
  stop_app; APP_PID=$official; stop_app
fi
