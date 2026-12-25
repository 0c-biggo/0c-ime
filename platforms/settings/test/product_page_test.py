"""Real-browser tests for the two products that share this UI (#433): python3 platforms/settings/test/product_page_test.py

Same setup as search_page_test.py: the actual HTML/CSS/JS in Chromium and WebKit, with settings and
status from the real updater built for each product. Mocks only the Tauri command boundary.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import search_page_test as base  # noqa: E402

REMOVED = ["注音", "模糊音", "神經選字", "聲調", "輸入習慣", "個人詞庫", "鍵盤排列", "混打", "補標點", "下載模型"]
_DOCS = {}


def documents(product):
    """(settings -json, status -json) from the real updater of this product, against an empty home."""
    if product not in _DOCS:
        go = shutil.which(os.environ.get("GO", "go"))
        if not go:
            raise unittest.SkipTest("requires Go (the items come from the updater)")
        with tempfile.TemporaryDirectory() as home:
            updater = Path(home) / "updater"
            subprocess.run([go, "build", "-tags", "zigen" if product == "zigen" else "", "-o", str(updater), "./cmd/0c-update"],
                           cwd=base.ROOT, env=dict(os.environ, CGO_ENABLED="0"), check=True)
            env = dict(os.environ, HOME=home, XDG_RUNTIME_DIR=str(Path(home) / "run"), XDG_DATA_HOME="", LOCALAPPDATA=home)
            _DOCS[product] = [json.loads(subprocess.run([str(updater), command, "-json"], cwd=home, env=env, capture_output=True, text=True, check=True).stdout)
                              for command in ("settings", "status")]
    return _DOCS[product]


class ProductTests:
    @classmethod
    def setUpClass(cls):
        cls.docs = {product: documents(product) for product in ("zhuyin", "zigen")}
        super().setUpClass()

    def open_product(self, product, page="overview", missing=False):
        settings, status = self.docs[product]
        methods = {"schema": 1, "ok": True, "note": "", "input_methods": [
            {"kind": "cangjie", "name": "靈犀倉頡", "added": False}, {"kind": "quick", "name": "靈犀速成", "added": True}]}
        self.page = self.browser.new_page(viewport={"width": 960, "height": 680})
        self.addCleanup(self.page.close)
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.page.add_init_script("""
          window.setInterval = () => 0;
          window.ZC_PRODUCT = %s;
          window.testCommands = [];
          const docs = %s;
          window.__TAURI__ = {core: {invoke: async (command, args) => {
            window.testCommands.push(command);
            if (command === 'app_info') return {platform: 'linux/x86_64', version: '0.1.0'};
            if (command in docs) return structuredClone(docs[command]);
            throw '找不到更新器';
          }}, event: {listen: async () => () => {}}};
        """ % (json.dumps(settings["product"], ensure_ascii=False), json.dumps({} if missing else {
            "get_settings": settings, "get_status": status, "input_methods": methods, "update_notes": {"schema": 1, "ok": True, "notes": None}}, ensure_ascii=False)))
        self.page.goto(f"http://127.0.0.1:{self.server.server_port}/index.html?page={page}")
        self.page.locator("main > .page:not([hidden]) :is(.card, .notice)").first.wait_for(state="attached")
        self.page.wait_for_function("window.testCommands.includes('app_info')")
        self.page.wait_for_timeout(100)

    def nav(self):
        return self.js("Array.from(document.querySelectorAll('.nav')).filter((n) => !n.hidden).map((n) => n.firstChild.textContent)")

    def headings(self):
        return self.js("Array.from(document.querySelectorAll('main > .page:not([hidden]) h2')).map((n) => n.textContent)")

    def labels(self):
        return self.js("Array.from(document.querySelectorAll('main > .page:not([hidden]) .label')).map((n) => n.textContent)")

    def assert_no_zhuyin(self, text):
        self.assertEqual([word for word in REMOVED if word in text], [], text)

    def test_zigen_pages(self):
        self.open_product("zigen")
        pages = ["總覽", "中英切換", "選字", "鍵盤與符號", "輸出設定", "更新", "問題排解", "關於"]
        self.assertEqual(self.nav(), pages)
        self.assertEqual(self.js("[document.title, document.querySelector('.brand').textContent, document.querySelector('.brand img').getAttribute('src')]"),
                         ["靈犀字根設定", "靈犀字根", "icon-zigen.png"])
        self.assertEqual(self.headings(), ["倉頡與速成", "狀態"])
        self.assertEqual(self.labels(), ["靈犀倉頡", "靈犀速成", "目前執行的輸入引擎", "更新", "更新方式"])
        for page in ("overview", "mode", "candidates", "keyboard", "output", "update", "troubleshoot", "about"):
            self.page.locator(f".nav[data-page={page}]").click()
            self.page.wait_for_timeout(30)
            self.assert_no_zhuyin(self.js("document.body.innerText"))
            self.assertEqual(self.page.locator("[data-help], .notes-more").count(), 0, page)
            self.assertEqual(self.js("Array.from(document.querySelectorAll('.desc, .label, .value, .hint')).filter((n) => n.scrollWidth > n.clientWidth + 1).map((n) => n.textContent)"), [], page)
            if page == "candidates":
                self.page.locator("[data-focus=candidate-preview]").click()
                self.assertEqual(self.js("Array.from(document.querySelectorAll('.candidate-example > span')).map((n) => n.lastChild.textContent).join('')"), "的我得等特風待私射符")
                self.assertIn("打錯字根時提示", self.labels())
        self.assertNotIn("models_command", self.js("window.testCommands"))
        self.assertEqual(self.errors, [])

    def test_zigen_opens_overview_for_pages_it_does_not_have(self):
        for page in ("styles", "models", "vocab"):
            self.open_product("zigen", page)
            self.assertEqual(self.shown_page(), ["page-overview"], page)

    def test_zigen_search_does_not_find_what_was_removed(self):
        self.open_product("zigen", "keyboard")
        self.page.locator("#search-input").focus()
        for word in REMOVED:
            self.page.locator("#search-input").fill(word)
            self.assertEqual(self.results(), [], word)
        self.assert_no_zhuyin(self.js("document.querySelector('.search-empty').innerText"))
        self.assertEqual(self.page.locator("[data-focus=search-guide]").count(), 0)
        self.page.locator("#search-input").fill("速成")
        self.assertIn("page:overview", [r["id"] for r in self.results()])

    def test_zigen_names_the_product_when_the_updater_is_missing(self):
        self.open_product("zigen", missing=True)
        self.assertIn("無法讀取靈犀字根的狀態：找不到更新器", self.js("document.body.innerText"))
        self.assertNotIn("輸入習慣", self.nav())

    def test_zhuyin_has_no_input_methods(self):
        self.open_product("zhuyin")
        self.assertEqual(self.nav(), ["總覽", "輸入習慣", "中英切換", "選字", "鍵盤與符號", "輸出設定", "我的詞彙", "模型", "更新", "問題排解", "關於"])
        text = self.js("document.body.innerText")
        self.assertNotIn("倉頡", text)
        self.assertNotIn("字根", text)
        self.assertEqual(self.headings(), [])
        self.assertNotIn("input_methods", self.js("window.testCommands"))
        self.assertEqual(self.js("document.title"), "靈犀注音設定")


class ChromiumProductTest(ProductTests, base.PageTests, unittest.TestCase):
    launch = staticmethod(base.launch_chromium)


class WebKitProductTest(ProductTests, base.PageTests, unittest.TestCase):
    launch = staticmethod(base.launch_webkit)


if __name__ == "__main__":
    unittest.main()
