"""從 go.mod 固定的 graphemes 版本產生 C 核心使用的 Unicode 屬性區間。"""

from pathlib import Path
import subprocess
import tempfile


def main():
    package = "github.com/clipperhouse/uax29/v2/graphemes"
    directory = subprocess.check_output(["go", "list", "-f", "{{.Dir}}", package], text=True).strip()
    trie = (Path(directory) / "trie.go").read_text()
    with tempfile.TemporaryDirectory() as tmp:
        src = Path(tmp) / "properties.go"
        src.write_text(trie.replace("package graphemes", 'package main\nimport "fmt"', 1) + r"""
func main() {
    var last property
    lo := 0
    for r:=0; r<=0x110000; r++ {
        current,_:=lookup(string(rune(r)))
        if r>=0xac00 && r<=0xd7a3 { current=0 } // Hangul LV、LVT 直接算
        if current!=last {
            if last!=0 { fmt.Printf("    {0x%x,0x%x,0x%x},\n",lo,r-1,last) }
            last,lo=current,r
        }
    }
}
""")
        table = subprocess.check_output(["go", "run", str(src)], text=True)
    props = trie.split("const (", 1)[1].split(")", 1)[0].strip().splitlines()
    names = [p.strip().split()[0].removeprefix("_") for p in props]
    prefix = "// 由 scripts/native_grapheme_table.py 產生。\nenum {\n"
    prefix += "".join(f"    GB_{name}=1u<<{i},\n" for i, name in enumerate(names))
    prefix += "};\nstatic const struct { uint32_t first, last, flags; } properties[] = {\n"
    Path("core/native/grapheme_table.h").write_text(prefix + table + "};\n")


if __name__ == "__main__":
    main()
