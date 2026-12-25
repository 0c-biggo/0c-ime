#!/bin/sh
# 起私有的 ibus-daemon（沒有面板與設定服務），登錄靈犀注音與靈犀字根兩個外殼，跑 ibus_zigen_probe.py。
# 用法：dbus-run-session -- sh zigen_test.sh <0c-ibus> <0c-server> <0c-zigen-ibus> <0c-zigen-server> <資料包目錄> [unavailable]
# 資料包用 scripts/native_toy.go 產生的；unavailable 測資料包沒有字根詞庫的情形。
# 不要在日常桌面的 session bus 上執行。
set -eu
here=$(cd "$(dirname "$0")" && pwd)
shell=$(realpath "$1"); server=$(realpath "$2"); zshell=$(realpath "$3"); zserver=$(realpath "$4"); data=$(realpath "$5")
HOME=$(mktemp -d); XDG_RUNTIME_DIR=$(mktemp -d)
export HOME XDG_RUNTIME_DIR XDG_CONFIG_HOME="$HOME/.config" XDG_CACHE_HOME="$HOME/.cache" XDG_DATA_HOME="$HOME/.local/share"
export IBUS_COMPONENT_PATH="$HOME/component" IBUS_ADDRESS_FILE="$HOME/address" GSETTINGS_BACKEND=memory
unset DISPLAY WAYLAND_DISPLAY IBUS_ADDRESS
mkdir -p "$IBUS_COMPONENT_PATH" "$XDG_RUNTIME_DIR/0c" "$XDG_RUNTIME_DIR/0c-zigen" "$XDG_DATA_HOME/0c" "$XDG_DATA_HOME/0c-zigen"
"$shell" --component > "$IBUS_COMPONENT_PATH/0c.xml"
"$zshell" --component > "$IBUS_COMPONENT_PATH/0c-zigen.xml"
"$server" -data "$data" -user "$HOME/user.json" -socket "$XDG_RUNTIME_DIR/0c/0c.sock" 2>"$HOME/server.log" &
srv=$!
"$zserver" -data "$data" -user "$XDG_DATA_HOME/0c-zigen/user.json" -socket "$XDG_RUNTIME_DIR/0c-zigen/0c-zigen.sock" 2>>"$HOME/server.log" &
srv="$srv $!"
ibus-daemon --panel=disable --emoji-extension=disable --config=disable --cache=none --address="unix:path=$XDG_RUNTIME_DIR/ibus" 2>"$HOME/ibus.log" &
ib=$!
trap 'kill $ib $srv 2>/dev/null || true' EXIT
timeout 60 python3 "$here/ibus_zigen_probe.py" ${6:-} || { echo '--- ibus.log'; tail -n 40 "$HOME/ibus.log"; echo '--- server.log'; tail -n 20 "$HOME/server.log"; exit 1; }
