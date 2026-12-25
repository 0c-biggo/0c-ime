#!/usr/bin/env python3
"""由靈犀注音的圖示產生靈犀字根的圖示（#433）：同一個「0C.」造型，底色從深青換成深赭紅。

  python3 scripts/make_zigen_icons.py

字形是 macOS 的系統字型，在其他平台畫不出一樣的，所以不重畫，直接把已經畫好的每個尺寸逐點換底色：圖示只有底色與
白色兩種顏色，紅色分量（底色 0、白色 255）就是白色占的比例。靈犀注音的圖示改了就再跑一次。需要 Pillow。
"""
import io
from pathlib import Path
import struct

from PIL import Image

ROOT = Path(__file__).resolve().parents[1]
ICONS = ROOT / "platforms/settings/icons"
MAC = ROOT / "platforms/macos/Icon"
EMBED = ROOT / "internal/settingsapp"
BASE = (0x8F, 0x3D, 0x22)  # 與 platforms/linux-fcitx5/icons/0c-zigen-*.svg 的底色相同

RECOLOR = [bytes(round(base + (255 - base) * white / 255) for white in range(256)) for base in BASE]


def recolor_png(data):
    image = Image.open(io.BytesIO(data)).convert("RGBA")
    white, _, _, alpha = image.split()
    out = io.BytesIO()
    Image.merge("RGBA", [white.point(list(table)) for table in RECOLOR] + [alpha]).save(out, "PNG", optimize=True)
    return out.getvalue()


def recolor_ico(data):
    """ico：檔頭之後每個尺寸 16 位元組，最後兩欄是 PNG 的長度與位置。"""
    count = struct.unpack("<H", data[4:6])[0]
    entries, images = [], []
    offset = 6 + 16 * count
    for i in range(count):
        entry = data[6 + 16 * i:22 + 16 * i]
        size, start = struct.unpack("<II", entry[8:])
        png = recolor_png(data[start:start + size])
        entries.append(entry[:8] + struct.pack("<II", len(png), offset))
        images.append(png)
        offset += len(png)
    return data[:6] + b"".join(entries + images)


def unpack_channel(data, pos, size):
    """icns 的 RLE：128 以上是重複（減 125 次），以下是原樣的（加 1 個）。"""
    out = bytearray()
    while len(out) < size:
        head = data[pos]
        if head >= 128:
            out += data[pos + 1:pos + 2] * (head - 125)
            pos += 2
        else:
            out += data[pos + 1:pos + head + 2]
            pos += head + 2
    return bytes(out), pos


def pack_channel(channel):
    out, i = bytearray(), 0
    while i < len(channel):
        run = 1
        while run < 130 and channel[i:i + 1] == channel[i + run:i + run + 1]:
            run += 1
        if run >= 3:
            out += bytes([run + 125, channel[i]])
            i += run
            continue
        end = i + run
        while end < len(channel) and end - i < 128 and channel[end:end + 1] * 3 != channel[end:end + 3]:
            end += 1
        out += bytes([end - i - 1]) + channel[i:end]
        i = end
    return bytes(out)


def recolor_argb(data, size):
    """ic04、ic05：ARGB 四個字母後面是透明度、紅、綠、藍四段 RLE。"""
    alpha, pos = unpack_channel(data, 4, size)
    white, _ = unpack_channel(data, pos, size)
    return b"ARGB" + b"".join(pack_channel(c) for c in [alpha] + [white.translate(table) for table in RECOLOR])


def recolor_icns(data):
    out, pos = b"", 8
    while pos < len(data):
        kind, size = data[pos:pos + 4], struct.unpack(">I", data[pos + 4:pos + 8])[0]
        body = data[pos + 8:pos + size]
        if body.startswith(b"\x89PNG"):
            body = recolor_png(body)
        elif body.startswith(b"ARGB"):
            body = recolor_argb(body, {b"ic04": 16 * 16, b"ic05": 32 * 32}[kind])
        out += kind + struct.pack(">I", len(body) + 8) + body
        pos += size
    return b"icns" + struct.pack(">I", len(out) + 8) + out


def main():
    zigen = ICONS / "zigen"
    zigen.mkdir(exist_ok=True)
    for name in ("32x32.png", "128x128.png", "128x128@2x.png", "icon.png"):
        (zigen / name).write_bytes(recolor_png((ICONS / name).read_bytes()))
    (zigen / "icon.ico").write_bytes(recolor_ico((ICONS / "icon.ico").read_bytes()))
    (ROOT / "platforms/settings/ui/icon-zigen.png").write_bytes(recolor_png((ROOT / "platforms/settings/ui/icon.png").read_bytes()))
    (EMBED / "icon-zigen.png").write_bytes((zigen / "128x128.png").read_bytes())
    (EMBED / "icon-zigen.ico").write_bytes((zigen / "icon.ico").read_bytes())
    (MAC / "AppIcon-zigen.icns").write_bytes(recolor_icns((MAC / "AppIcon.icns").read_bytes()))


if __name__ == "__main__":
    main()
