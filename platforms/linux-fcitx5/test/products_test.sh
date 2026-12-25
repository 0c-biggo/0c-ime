#!/bin/sh
# 靈犀注音與靈犀字根裝在同一個帳號：各自安裝、打字、移除，另一套照常。用解開的真套件，在拋棄式容器裡以一般使用者執行：
#   dbus-run-session -- sh products_test.sh <靈犀注音套件目錄> <靈犀字根套件目錄> [更新目錄]
# 給了更新目錄就一起測靈犀字根換新版與故障版退回，內容見 products_update_probe.py；目錄裡另要有 0c-e2e-feed 與它的憑證。
# 會停掉並重新啟動這個帳號的 Fcitx5，不要在日常桌面執行。
set -eu
here=$(cd "$(dirname "$0")" && pwd)
zhuyin=$(realpath "$1"); zigen=$(realpath "$2")
HOME=$(mktemp -d); XDG_RUNTIME_DIR=$(mktemp -d)
export HOME XDG_RUNTIME_DIR ZC_NO_SCHEDULE=1
unset DISPLAY WAYLAND_DISPLAY FCITX_ADDON_DIRS XDG_CONFIG_HOME XDG_DATA_HOME
mkdir -p "$HOME/.config/fcitx5"

stop() {
    pkill -x fcitx5 2>/dev/null || true
    while pgrep -x fcitx5 >/dev/null; do sleep .1; done
    for engine in 0c-server 0c-zigen-server; do pkill -x "$engine" 2>/dev/null || true; done
    while pgrep -x 0c-server >/dev/null || pgrep -x 0c-zigen-server >/dev/null; do sleep .1; done
}
trap stop EXIT
start() { # 輸入法 ID…
    i=1; { printf '[Groups/0]\nName=Default\nDefault Layout=us\nDefaultIM=keyboard-us\n\n[Groups/0/Items/0]\nName=keyboard-us\nLayout=\n'
        for im in "$@"; do printf '\n[Groups/0/Items/%d]\nName=%s\nLayout=\n' $i "$im"; i=$((i+1)); done
        printf '\n[GroupOrder]\n0=Default\n'; } > "$HOME/.config/fcitx5/profile"
    fcitx5 --disable=xcb,xim,wayland,waylandim,classicui,kimpanel,notificationitem,virtualkeyboard 2>"$HOME/fcitx5.log" &
}
say() { echo "== $*"; }

say 兩套都裝
"$zhuyin/bin/0c-update" bundle install >"$HOME/zhuyin.log"
find "$HOME" -path "$HOME/.local/share/zuin/backups" -prune -o -type f ! -name '*.log' -exec sha256sum {} + | sort > "$HOME/before.log"
"$zigen/bin/0c-zigen-update" bundle install
sha256sum --quiet -c "$HOME/before.log" && echo 靈犀注音的檔案沒有變動
start zuin
python3 "$here/products_probe.py" zuin=ji3=我

say 加入倉頡與速成 # 設定程式按「加入」就是執行這個命令
for kind in cangjie quick; do "$HOME/.local/bin/0c-zigen-update" input-methods add $kind; echo; done
python3 "$here/products_probe.py" zuin=ji3=我 0c-cangjie=hqi=我 0c-quick=hi=的 zuin=su3=你

if [ $# -ge 3 ]; then
    say 靈犀字根換新版
    feed=$(realpath "$3")
    "$feed/0c-e2e-feed" -addr 127.0.0.1:8443 -root "$feed" -cert "$feed/feed-server.pem" -key "$feed/feed-server.key" >/dev/null 2>&1 &
    trap "kill $! 2>/dev/null || true; stop" EXIT
    python3 "$here/products_update_probe.py" "$feed"
    sha256sum --quiet -c "$HOME/before.log" && echo 靈犀注音的檔案沒有變動
fi

say 移除靈犀字根
stop; "$HOME/.local/bin/0c-zigen-update" bundle uninstall
sha256sum --quiet -c "$HOME/before.log" && echo 靈犀注音的檔案沒有變動
find "$HOME" -name '*zigen*' -not -path '*/0c-zigen/*' -not -name '*.log'
start zuin; python3 "$here/products_probe.py" zuin=ji3=我

say 裝回靈犀字根，移除靈犀注音
stop; "$zigen/bin/0c-zigen-update" bundle install >/dev/null; "$HOME/.local/bin/0c-update" bundle uninstall
start 0c-cangjie 0c-quick; python3 "$here/products_probe.py" 0c-cangjie=hqi=我 0c-quick=hi=的
echo PASS
