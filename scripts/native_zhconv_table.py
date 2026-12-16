"""把隨附的 tw2s 字典編成 C 核心共用的唯讀表。"""

from pathlib import Path
import sys


ROOT = Path(__file__).resolve().parents[1] / "internal/simplified/opencc"


def dictionary(name):
    reverse = name == "TWVariants"
    entries = {}
    preferred = {}
    for i, line in enumerate((ROOT / (name + ".txt")).read_text(encoding="utf-8").splitlines(), 1):
        if reverse and line.startswith("# @reverse-prefer:"):
            fields = line.split(":", 1)[1].split()
            if len(fields) not in (1, 2):
                raise ValueError(f"{name}:{i} 反轉指定格式錯誤")
            preferred[fields[0]] = fields[-1]
        if not line or line.startswith("#"):
            continue
        key, _, values = line.partition("\t")
        if not key or not values:
            raise ValueError(f"{name}:{i} 缺少鍵或值")
        if reverse:
            for value in values.split(" "):
                entries.setdefault(value, []).append(key)
        else:
            entries.setdefault(key, [values.split(" ", 1)[0]])
    for key, value in preferred.items():
        if value not in entries.get(key, []):
            raise ValueError(f"{name} 找不到指定的反轉 {key} → {value}")
    if not entries:
        raise ValueError(f"{name} 沒有詞條")
    return {k: preferred.get(k, v[0]) for k, v in entries.items()}


def generate():
    units = []
    lines = ["// 由 scripts/native_zhconv_table.py 產生。"]
    for name in ("CJK_Compatibility_Ideographs", "TWVariants", "TWVariantsRevPhrases", "TSPhrases", "TSCharacters"):
        entries = dictionary(name)
        lines.append(f"static const mapping {name}[] = {{")
        # 首字相同時先比對長詞。鍵的首字存在索引，其餘的字和輸出放在同一個陣列。
        for key in sorted(entries, key=lambda k: (k[0], -len(k), k)):
            value = entries[key]
            if len(key) != len(value) or len(key) > 65535 or len(units) > 65535:
                raise ValueError(f"{name} 超出等長轉換表範圍 {key} → {value}")
            lines.append(f"    {{{ord(key[0])},{len(units)},{len(key)}}},")
            units.extend(map(ord, key[1:] + value))
        lines.append("};")
    lines.append("static const uint32_t units[] = {")
    for start in range(0, len(units), 12):
        lines.append("    " + ",".join(map(str, units[start:start + 12])) + ",")
    lines.append("};")
    return "\n".join(lines) + "\n"


if __name__ == "__main__":
    Path(sys.argv[1]).write_text(generate(), encoding="utf-8")
