#!/usr/bin/env python3
"""由 Linux 的向量圖示產生 Windows 輸入法清單的圖示（#463）：倉、速、列、易、米、自各一個 .ico。

  python3 scripts/make_zigen_windows_icons.py [預覽圖.png]

筆畫只有一份，在 platforms/linux-fcitx5/icons/0c-zigen-*.svg。那是照 16×16 的像素格畫的，直接縮放到 20、24 會糊；
這裡把橫線與直線移到最近的像素、其餘的點照比例跟著移，再用超取樣畫出來。SVG 改了就再跑一次。需要 Pillow。
"""
import io
from pathlib import Path
import re
import struct
import sys

from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parents[1]
SVG = ROOT / "platforms/linux-fcitx5/icons"
OUT = ROOT / "platforms/windows/icons"
KINDS = ("cangjie", "quick", "array", "dayi", "lingmi", "table")
SIZES = (16, 20, 24, 32, 40, 48, 64, 256)  # 100%～300% 縮放的清單與工作列，加上檔案總管的大圖示


def strokes(svg):
    """SVG 的 path 轉成折線。只認得這些圖示用到的 M、L、C、h、v、z。"""
    out = []
    for command, args in re.findall(r"([MLChvz])([^MLChvz]*)", re.search(r'<path d="([^"]+)"', svg)[1]):
        n = [float(v) for v in re.findall(r"-?\d*\.?\d+", args)]
        if command == "M":
            out.append([(n[0], n[1])])
            continue
        line = out[-1]
        x, y = line[-1]
        if command == "L":
            line.append((n[0], n[1]))
        elif command == "h":
            line.append((x + n[0], y))
        elif command == "v":
            line.append((x, y + n[0]))
        elif command == "z":
            line.append(line[0])
        else:
            a, b, c = zip(n[0::2], n[1::2])
            for i in range(1, 25):
                t = i / 24
                line.append(tuple((1 - t) ** 3 * p0 + 3 * (1 - t) ** 2 * t * p1 + 3 * (1 - t) * t ** 2 * p2 + t ** 3 * p3
                                  for p0, p1, p2, p3 in zip((x, y), a, b, c)))
    return out


def grid(lines, axis, size, width):
    """這個方向的座標 → 像素。橫線（直線）對齊像素格，兩條線至少隔一個像素；其餘的點在相鄰兩條線之間內插。"""
    # 曲線收尾接近水平的一段（「速」的最後一筆）也算橫線。
    flat = sorted({b[axis] for line in lines for a, b in zip(line, line[1:]) if abs(a[axis] - b[axis]) < .01})
    fixed = [value for value, after in zip(flat, flat[1:] + [99]) if after - value > .1]
    half = width % 2 / 2
    points = [(0, 0)]
    for value in fixed:
        at = round(value * size / 16 - half) + half
        if len(points) > 1:
            at = max(at, points[-1][1] + width + 1)
        points.append((value, at))
    points.append((16, size))

    def place(value):
        for (a, pa), (b, pb) in zip(points, points[1:]):
            if value <= b:
                return pa + (value - a) * (pb - pa) / (b - a)
        return size
    return place


def colour(svg, pattern):
    return re.search(pattern + r'="(#\w{6})"', svg)[1]


def draw(svg, size):
    lines = strokes(svg)
    width = max(1, round(size / 16 + .1))
    x, y = (grid(lines, axis, size, width) for axis in (0, 1))
    k = 16 if size <= 64 else 4
    image = Image.new("RGBA", (size * k, size * k), colour(svg, r'rect[^>]* stroke') + "00")
    pen = ImageDraw.Draw(image)
    edge, radius = size * k / 32, 3 * size * k / 16
    pen.rounded_rectangle((0, 0, size * k - 1, size * k - 1), radius, colour(svg, r'rect[^>]* stroke'))
    pen.rounded_rectangle((edge, edge, size * k - 1 - edge, size * k - 1 - edge), radius - edge, colour(svg, "fill"))
    r = width * k / 2
    for line in lines:
        dots = [(x(a) * k, y(b) * k) for a, b in line]
        pen.line(dots, colour(svg, r'<g[^>]* stroke'), round(2 * r))
        for a, b in dots:
            pen.ellipse((a - r, b - r, a + r - 1, b + r - 1), colour(svg, r'<g[^>]* stroke'))
    return image.resize((size, size), Image.Resampling.BOX)


def ico(images):
    entries, data = [], []
    offset = 6 + 16 * len(images)
    for image in images:
        png = io.BytesIO()
        image.save(png, "PNG", optimize=True)
        side = image.width % 256  # 256 記成 0
        entries.append(struct.pack("<BBBBHHII", side, side, 0, 0, 1, 32, png.tell(), offset))
        data.append(png.getvalue())
        offset += png.tell()
    return struct.pack("<HHH", 0, 1, len(images)) + b"".join(entries + data)


def preview(icons, path):
    """每種一列：各尺寸原寸，再把 16、20、24 放大四倍看像素，最右邊是縮小的 256；上半淺色背景，下半深色。"""
    row, zoom = 100, 4
    wide = sum(size + 16 for size in SIZES[:-1]) + sum(size * zoom + 16 for size in SIZES[:3]) + 120
    sheet = Image.new("RGB", (wide, row * len(icons) * 2), "#f3f3f3")
    sheet.paste("#202020", (0, row * len(icons), wide, sheet.height))
    for half in range(2):
        top = half * row * len(icons)
        for i, images in enumerate(icons):
            left = 16
            for image in images[:-1]:
                sheet.paste(image, (left, top + i * row + (row - image.height) // 2), image)
                left += image.width + 16
            for image in images[:3]:
                big = image.resize((image.width * zoom, image.width * zoom), Image.Resampling.NEAREST)
                sheet.paste(big, (left, top + i * row + (row - big.height) // 2), big)
                left += big.width + 16
            small = images[-1].resize((88, 88), Image.Resampling.LANCZOS)
            sheet.paste(small, (left, top + i * row + 6), small)
    sheet.save(path)


def main():
    OUT.mkdir(exist_ok=True)
    icons = []
    for kind in KINDS:
        svg = (SVG / f"0c-zigen-{kind}.svg").read_text(encoding="utf-8")
        icons.append([draw(svg, size) for size in SIZES])
        (OUT / f"{kind}.ico").write_bytes(ico(icons[-1]))
    if sys.argv[1:]:
        preview(icons, sys.argv[1])


if __name__ == "__main__":
    main()
