#!/bin/sh
# #477 在新建的 Xvfb 測兩個 Linux 外殼共用的 XKB 路徑；絕不在呼叫者的 DISPLAY 送鍵。
# 用法：sh platforms/linux-ibus/test/caps_lock_test.sh build/native/0c-server
set -eu
exec xvfb-run -a -s '-noreset -screen 0 640x480x24' env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET XDG_SESSION_TYPE=x11 LC_ALL=C sh -eu -c '
    xdotool key Num_Lock Caps_Lock
    xset q | grep "Caps Lock: *on.*Num Lock: *on"
    if XDG_SESSION_TYPE=wayland "$1" --x11-caps-off; then exit 1; fi
    if WAYLAND_DISPLAY=wayland-0 "$1" --x11-caps-off; then exit 1; fi
    xset q | grep "Caps Lock: *on.*Num Lock: *on"
    "$1" --x11-caps-off
    xset q | grep "Caps Lock: *off.*Num Lock: *on"
    if "$1" --x11-caps-off; then exit 1; fi
    xset q | grep "Caps Lock: *off.*Num Lock: *on"
' sh "$1"
