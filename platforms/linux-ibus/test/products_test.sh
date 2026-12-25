#!/bin/sh
# IBus 上靈犀注音與靈犀字根裝在同一個帳號：登錄、打字、靈犀字根換新版、移除，另一套照常。在拋棄式容器裡以一般使用者執行：
#   dbus-run-session -- sh products_test.sh <靈犀注音套件目錄> <靈犀字根套件目錄> <更新目錄>
# 更新目錄的內容見 linux-fcitx5/test/products_update_probe.py。會重新啟動這個帳號的 ibus-daemon，不要在日常桌面執行。
set -eu
here=$(cd "$(dirname "$0")" && pwd)
zhuyin=$(realpath "$1"); zigen=$(realpath "$2"); feed=$(realpath "$3")
HOME=$(mktemp -d); XDG_RUNTIME_DIR=$(mktemp -d)
export HOME XDG_RUNTIME_DIR ZC_NO_SCHEDULE=1 GSETTINGS_BACKEND=keyfile IBUS_COMPONENT_PATH="$HOME/.local/share/ibus/component"
unset DISPLAY WAYLAND_DISPLAY IBUS_ADDRESS XDG_CONFIG_HOME XDG_DATA_HOME
stop() {
    for name in ibus-daemon 0c-ibus 0c-zigen-ibus 0c-server 0c-zigen-server; do pkill -x "$name" 2>/dev/null || true; done
    while pgrep -x 'ibus-daemon|0c-ibus|0c-zigen-ibus|0c-server|0c-zigen-serv.*' >/dev/null; do sleep .1; done
}
trap stop EXIT
start() {
    ibus-daemon --panel=disable --emoji-extension=disable --config=disable --cache=none --address="unix:path=$XDG_RUNTIME_DIR/ibus-$1" 2>>"$HOME/ibus.log" &
}
say() { echo "== $*"; }

say 兩套都裝
"$zhuyin/bin/0c-update" bundle install >"$HOME/install.log"
"$HOME/.local/bin/0c-ibus" register 2>&1 | head -3; stop
find "$HOME" -path "$HOME/.local/share/zuin/backups" -prune -o -type f ! -name '*.log' ! -path "$HOME/.config/ibus/*" ! -path "$HOME/.cache/*" -exec sha256sum {} + > "$HOME/before.log"
same() { sha256sum --quiet -c "$HOME/before.log" && echo 靈犀注音的檔案沒有變動; }
"$zigen/bin/0c-zigen-update" bundle install >>"$HOME/install.log"
"$HOME/.local/bin/0c-zigen-ibus" register 2>&1 | head -3; stop
grep -v 'xsessionrc$' "$HOME/before.log" | sha256sum --quiet -c && echo 靈犀注音的檔案沒有變動
cat "$HOME/.xsessionrc" # 兩套各有一段，移除時只拿掉自己的
start 1; python3 "$here/products_probe.py" zuin=ji3=我

say 加入倉頡與速成 # 設定程式按「加入」就是執行這個命令；GNOME 依這份清單切換輸入法
for kind in cangjie quick; do XDG_CURRENT_DESKTOP=GNOME "$HOME/.local/bin/0c-zigen-update" input-methods add $kind; echo; done
gsettings get org.gnome.desktop.input-sources sources | tee "$HOME/sources.log"
grep -q "('ibus', '0c-cangjie'), ('ibus', '0c-quick')" "$HOME/sources.log"
python3 "$here/products_probe.py" zuin=ji3=我 0c-cangjie=hqi=我 0c-quick=hi=的 zuin=su3=你

say 靈犀字根換新版
"$feed/0c-e2e-feed" -addr 127.0.0.1:8443 -root "$feed" -cert "$feed/feed-server.pem" -key "$feed/feed-server.key" >/dev/null 2>&1 &
trap "kill $! 2>/dev/null || true; stop" EXIT
python3 "$here/products_probe.py" --update "$feed"

say 移除靈犀字根
stop; "$HOME/.local/bin/0c-zigen-update" bundle uninstall
same
find "$HOME" -name '*zigen*' -not -path '*/0c-zigen/*' -not -name '*.log'
start 2; python3 "$here/products_probe.py" zuin=ji3=我

say 裝回靈犀字根，移除靈犀注音
stop; "$zigen/bin/0c-zigen-update" bundle install >/dev/null; "$HOME/.local/bin/0c-zigen-ibus" register 2>&1 | head -1; stop; "$HOME/.local/bin/0c-update" bundle uninstall
start 3; python3 "$here/products_probe.py" 0c-cangjie=hqi=我 0c-quick=hi=的
echo PASS
