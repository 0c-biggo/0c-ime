"""打包時選哪一套輸入法（docs/zigen-product.md）。名稱與 internal/product 相同，由 test_release.py 核對。"""

from dataclasses import dataclass


@dataclass(frozen=True)
class Product:
    key: str      # make PRODUCT=、go -tags 的值；靈犀注音是空字串
    id: str       # 套件的 product 與程式名前綴
    name: str
    settings: str
    prefix: str   # S3 上的檔案前綴：靈犀注音沒有
    settings_id: str  # 設定程式的識別碼（macOS 的 bundle ID）

    @property
    def feed(self):
        """更新索引的名稱：feeds/<feed>.json。"""
        return self.prefix + "public-beta"

    @property
    def releases(self):
        """套件在 bucket 裡的目錄。兩套各自編版號，放在不同目錄才不會撞在一起。"""
        return "releases/" + self.prefix.replace("-", "/")

    @property
    def installer(self):
        """一行安裝腳本的檔名（不含副檔名）。"""
        return self.prefix + "install"

    @property
    def tags(self):
        return [self.key] if self.key else []

    @property
    def settings_program(self):
        """設定程式的執行檔名；套件、桌面項目與視窗的 app id 都用它。"""
        return self.id + "-settings"

    @property
    def settings_features(self):
        """設定程式的 cargo features（platforms/settings/src/product.rs）。"""
        return ",".join(["tauri/custom-protocol", *self.tags])


PRODUCTS = {"zhuyin": Product("", "0c", "靈犀注音", "靈犀注音設定", "", "com.biggo.0c.settings"),
            "zigen": Product("zigen", "0c-zigen", "靈犀字根", "靈犀字根設定", "zigen-", "com.biggo.zigen.settings")}


def product_option(parser):
    parser.add_argument("--product", choices=sorted(PRODUCTS), default="zhuyin", help="哪一套輸入法：zhuyin 是靈犀注音，zigen 是靈犀字根")
