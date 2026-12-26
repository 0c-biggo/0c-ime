#!/bin/sh
# 起私有的 Fcitx5（沒有顯示器，只開 DBus 與 IBus 介面）與 0c-server，跑 shift_release_probe.py（#165）。
# 用法：dbus-run-session -- sh shift_release_test.sh <lib0c.so> <0c-server> <資料包目錄> [<lib0c-zigen.so> <0c-zigen-server> [<0c-zigen-update>]]
# 給了靈犀字根的外殼與引擎時，把它載入同一個 Fcitx5，改跑 zigen_probe.py：倉頡、速成、行列、大易的規則、和靈犀注音互相切換，以及沒有碼表的
# 靈米與自訂碼表。這時資料包用 scripts/native_toy.go 產生的。再給更新器時接著跑 input_methods_probe.py：清單的查詢、加入與移除。
# 只在暫時的家目錄與 XDG_RUNTIME_DIR 裡動作；要在拋棄式容器或 desktop_test.py 那樣的私有 session bus 裡跑，
# 不要在日常桌面的 session bus 上執行（會跟正在用的 Fcitx5 搶名稱）。中英切換鍵設為 both，左右 Shift 都驗。
set -eu
here=$(cd "$(dirname "$0")" && pwd)
lib=$(realpath "$1"); server=$(realpath "$2"); data=$(realpath "$3")
case "$lib" in *.so) lib=${lib%.so} ;; esac
HOME=$(mktemp -d); XDG_RUNTIME_DIR=$(mktemp -d)
export HOME XDG_RUNTIME_DIR XDG_CONFIG_HOME="$HOME/.config" XDG_DATA_HOME="$HOME/.local/share"
unset DISPLAY WAYLAND_DISPLAY FCITX_ADDON_DIRS ZUIN_TRACE
share=$XDG_DATA_HOME/fcitx5
mkdir -p "$share/addon" "$share/inputmethod" "$XDG_CONFIG_HOME/fcitx5" "$XDG_DATA_HOME/0c" "$XDG_RUNTIME_DIR/0c"
sed "s|^Library=lib0c\$|Library=$lib|" "$here/../0c-addon.conf" > "$share/addon/0c.conf"
cp "$here/../0c-im.conf" "$share/inputmethod/zuin.conf"
printf '[Groups/0]\nName=Default\nDefault Layout=us\nDefaultIM=zuin\n\n[Groups/0/Items/0]\nName=keyboard-us\nLayout=\n\n[Groups/0/Items/1]\nName=zuin\nLayout=\n\n[Groups/0/Items/2]\nName=0c-cangjie\nLayout=\n\n[Groups/0/Items/3]\nName=0c-quick\nLayout=\n\n[Groups/0/Items/4]\nName=0c-array\nLayout=\n\n[Groups/0/Items/5]\nName=0c-dayi\nLayout=\n\n[Groups/0/Items/6]\nName=0c-lingmi\nLayout=\n\n[Groups/0/Items/7]\nName=0c-table\nLayout=\n\n[GroupOrder]\n0=Default\n' \
    > "$XDG_CONFIG_HOME/fcitx5/profile"
printf '{"toggle_key":"both"}\n' > "$XDG_DATA_HOME/0c/settings.json"
"$server" -data "$data" -user "$HOME/user.json" -socket "$XDG_RUNTIME_DIR/0c/0c.sock" 2>"$HOME/server.log" &
srv=$!; probe=shift_release_probe.py
if [ $# -ge 5 ]; then
    probe=zigen_probe.py; zserver=$(realpath "$5")
    zlib=$HOME/.local/lib/fcitx5/lib0c-zigen.so # 更新器以這個位置核對載入的是目前安裝的外殼
    mkdir -p "${zlib%/*}"; cp "$4" "$zlib"
    sed "s|^Library=lib0c-zigen\$|Library=${zlib%.so}|" "$here/../0c-zigen-addon.conf" > "$share/addon/0c-zigen.conf"
    for im in cangjie quick array dayi lingmi table; do cp "$here/../0c-$im.conf" "$share/inputmethod/"; done
    mkdir -p "$XDG_DATA_HOME/0c-zigen" "$XDG_RUNTIME_DIR/0c-zigen"
    cp "$XDG_DATA_HOME/0c/settings.json" "$XDG_DATA_HOME/0c-zigen/"
    "$zserver" -data "$data" -user "$XDG_DATA_HOME/0c-zigen/user.json" -socket "$XDG_RUNTIME_DIR/0c-zigen/0c-zigen.sock" 2>>"$HOME/server.log" &
    srv="$srv $!"
fi
fcitx5 --disable=xcb,xim,wayland,waylandim,classicui,kimpanel,notificationitem,virtualkeyboard 2>"$HOME/fcitx5.log" &
fx=$!
trap 'kill $fx $srv 2>/dev/null || true' EXIT
failed() { echo '--- fcitx5.log'; tail -n 40 "$HOME/fcitx5.log"; echo '--- server.log'; tail -n 20 "$HOME/server.log"; exit 1; }
python3 "$here/$probe" right,left || failed
if [ $# -ge 6 ]; then
    updater=$(realpath "$6"); export GTK_IM_MODULE=fcitx
    python3 "$here/input_methods_probe.py" "$updater" live || failed
    kill $fx; wait $fx || true
    python3 "$here/input_methods_probe.py" "$updater" stopped || failed
fi
