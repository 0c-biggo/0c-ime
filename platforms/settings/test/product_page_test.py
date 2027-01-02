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

REMOVED = ["注音", "模糊音", "神經選字", "聲調", "輸入習慣", "鍵盤排列", "混打", "補標點", "下載模型"]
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

    def open_product(self, product, page="overview", missing=False, tables=False, kinds=None, switch=False):
        """tables: an updater with features.tables (#463); without it only 倉頡 and 速成 are listed. kinds: what it reports.
        switch: both products are installed and share this program."""
        settings, status = json.loads(json.dumps(self.docs[product]))
        for doc in (settings, status):
            doc["features"].pop("tables", None)
            if tables:
                doc["features"]["tables"] = True
        names = {"cangjie": "靈犀倉頡", "quick": "靈犀速成", "array": "靈犀行列", "dayi": "靈犀大易", "lingmi": "靈米", "table": "靈犀自訂碼表"}
        names = {kind: names[kind] for kind in kinds or (names if tables else ("cangjie", "quick"))}
        methods = {"schema": 1, "ok": True, "note": "", "input_methods": [
            {"kind": kind, "name": name, "added": kind == "quick"} for kind, name in names.items()]}
        imported = {"schema": 1, "ok": True, "installed": {"supported": False}, "tables": [
            {"kind": "lingmi", "state": "none"}, {"kind": "table", "state": "ready", "file": "array.cin", "chars": 27000}]}
        self.page = self.browser.new_page(viewport={"width": 960, "height": 680})
        self.addCleanup(self.page.close)
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.page.add_init_script("""
          window.setInterval = () => 0;
          window.ZC_PRODUCT = %s;
          window.testCommands = [];
          let phrases = [];
          let version = 0;
          window.requests = [];
          window.testImport = () => ({schema: 1, ok: false, error: {code: 'error', message: '這個網址是網頁，不是碼表檔。'}});
          const docs = %s;
          window.__TAURI__ = {core: {invoke: async (command, args) => {
            window.testCommands.push(command);
            (window.testArgs ||= []).push([command, args]);
            if (command === 'select_product') { if (window.testBlocked) throw window.testBlocked; return null; }
            if (command === 'app_info') return {platform: 'linux/x86_64', version: '0.1.0'};
            if (command in docs) return structuredClone(docs[command]);
            if (command === 'vocab_request') {
              const r = args.request;
              window.requests.push(r.op);
              if (r.op === 'phrase-add') phrases.push({id: ++version, text: r.texts[0]});
              if (r.op === 'phrase-remove') { phrases = phrases.filter(p => !r.ids.includes(p.id)); version++; }
              return {ok: true, version, count: 0, phrases: structuredClone(phrases)};
            }
            if (command === 'personal_command') return {ok: true};
            if (command === 'import_table') return window.testImport(args);
            throw '找不到更新器';
          }}, event: {listen: async () => () => {}}};
        """ % (json.dumps(settings["product"], ensure_ascii=False), json.dumps({} if missing else {
            "get_settings": settings, "get_status": status, "input_methods": methods, "tables_command": imported, "update_notes": {"schema": 1, "ok": True, "notes": None}}, ensure_ascii=False)))
        self.page.goto(f"http://127.0.0.1:{self.server.server_port}/index.html?page={page}" + (f"&product={settings['product']['id']}&switch=1" if switch else ""))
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
        pages = ["總覽", "中英切換", "選字", "鍵盤與符號", "輸出設定", "我的詞彙", "更新", "問題排解", "關於"]
        self.assertEqual(self.nav(), pages)
        self.assertEqual(self.js("[document.title, document.querySelector('.brand').textContent, document.querySelector('.brand img').getAttribute('src')]"),
                         ["靈犀字根設定", "靈犀字根", "icon-zigen.png"])
        self.assertEqual(self.headings(), ["倉頡與速成", "狀態"])
        self.assertEqual(self.labels(), ["靈犀倉頡", "靈犀速成", "目前執行的輸入引擎", "更新", "更新方式", "我的詞彙"])
        for page in ("overview", "mode", "candidates", "keyboard", "output", "vocab", "update", "troubleshoot", "about"):
            self.page.locator(f".nav[data-page={page}]").click()
            self.page.wait_for_timeout(30)
            self.assert_no_zhuyin(self.js("document.body.innerText"))
            self.assertEqual(self.page.locator("[data-help], .notes-more").count(), 0, page)
            self.assertEqual(self.js("Array.from(document.querySelectorAll('.desc, .label, .value, .hint')).filter((n) => n.scrollWidth > n.clientWidth + 1).map((n) => n.textContent)"), [], page)
            if page == "candidates":
                self.page.locator("[data-focus=candidate-preview]").click()
                self.assertEqual(self.js("Array.from(document.querySelectorAll('.candidate-example > span')).map((n) => n.lastChild.textContent).join('')"), "的我得等特風待私射符")
                self.assertIn("打錯字根時提示", self.labels())
                self.assertEqual(self.headings(), ["全部輸入法", "倉頡、速成", "只有速成"])  # nothing falls into 其他
        self.assertNotIn("models_command", self.js("window.testCommands"))
        self.assertEqual(self.errors, [])

    def test_zigen_custom_completion(self):
        self.open_product("zigen", "vocab")
        field = self.page.get_by_label("新增自訂詞")
        field.fill("靈犀科技")
        field.press("Enter")
        self.page.get_by_text("1／200 個詞", exact=True).wait_for()
        self.page.locator('[data-focus="personal-reset"]').click()
        self.page.locator('[data-focus="personal-reset-confirm"]').click()
        self.page.get_by_role("button", name="刪除「靈犀科技」").click()
        self.page.get_by_text("0／200 個詞", exact=True).wait_for()
        self.assertIn("personal_command", self.js("window.testCommands"))
        self.assertEqual(set(self.js("window.requests")), {"phrases", "phrase-add", "phrase-remove"})
        self.assertEqual(self.errors, [])

    def test_zigen_groups_say_which_input_methods_use_them(self):
        """依據見 README 的對照表；文字來自更新器。"""
        self.open_product("zigen", "candidates", tables=True)
        groups = self.js("""Array.from(document.querySelectorAll('#page-candidates .card')).map((card) =>
          [card.previousElementSibling.textContent, Array.from(card.querySelectorAll('.label')).map((n) => n.textContent)])""")
        self.assertEqual([(title, set(labels) - {"候選字大小"}) for title, labels in groups], [
            ("全部輸入法", {"選字排列", "每頁候選數", "打錯字根時提示", "依前文選字", "顯示中文補全提示", "記住常用詞", "連按兩次 Backspace 清除字根", "打錯字根時自動送出猜測的字", "候選窗的空白鍵", "候選方向鍵"}),
            ("倉頡、速成", {"選字鍵"}),
            ("只有速成", {"空白鍵選字", "修改字詞的位置", "選字後游標移到下一個字", "按 Esc 清除整段組字",
                      "組字時的 Tab", "組字時的 ↑", "候選窗的 Tab", "候選窗的 Enter"})])
        text = self.js("document.querySelector('#page-candidates').innerText")
        self.assertIn("行列、大易、靈米和自訂碼表用自己的選字鍵，不受影響。", text)
        self.assertIn("行列、大易固定十個", text)
        self.assertIn("有提示時按 Tab 補全", text)
        self.assertEqual(self.js("""document.querySelector('[aria-labelledby="label-style-tab"]').selectedOptions[0].textContent"""), "接受補全")

    def test_zigen_lists_the_methods_that_need_a_table(self):
        self.open_product("zigen", tables=True)
        self.assertEqual(self.headings(), ["輸入法", "狀態"])
        self.assertEqual(self.labels(), ["倉頡", "速成", "行列", "大易", "靈米", "自訂碼表", "目前執行的輸入引擎", "更新", "更新方式", "我的詞彙"])
        self.assert_no_zhuyin(self.js("document.body.innerText"))
        self.assertNotIn("靈犀行列", self.js("document.body.innerText"))
        # At the smallest window size the four rows without a table stay on one line.
        self.page.set_viewport_size({"width": 640, "height": 480})
        self.assertEqual(len(set(self.js("Array.from(document.querySelectorAll('#page-overview .card')[0].children).slice(0, 4).map((n) => Math.round(n.offsetHeight / 2))"))), 1)
        self.assertEqual(self.js("document.documentElement.scrollWidth <= innerWidth"), True)
        self.page.set_viewport_size({"width": 960, "height": 680})
        self.page.locator("#search-input").focus()
        for word in ("行列", "大易", "靈米", "嘸蝦米", "自訂碼表", "匯入碼表", "行易"):
            self.page.locator("#search-input").fill(word)
            self.assertIn("page:overview", [r["id"] for r in self.results()], word)
        self.page.keyboard.press("Enter")
        self.assertEqual(self.shown_page(), ["page-overview"])
        self.assertEqual(self.errors, [])

    def test_methods_the_updater_does_not_know_are_not_listed(self):
        self.open_product("zigen", tables=True, kinds=["cangjie", "quick", "lingmi", "table"])
        self.assertEqual(self.labels()[:5], ["倉頡", "速成", "靈米", "自訂碼表", "目前執行的輸入引擎"])
        self.page.locator("#search-input").fill("行列")
        self.assertNotIn("page:overview", [r["id"] for r in self.results()])
        self.assertEqual(self.errors, [])

    def test_zigen_dayi_keys(self):
        self.open_product("zigen", "keyboard", tables=True)
        self.assertEqual(self.headings()[-1], "大易")
        card = self.page.locator("#page-keyboard .card").last
        self.assertEqual(card.locator(".label").all_text_contents(), ["大易的 ' [ ] - \\ ` 鍵"])
        self.assertEqual(card.locator("fieldset.segments span").all_text_contents(), ["標點", "地址"])
        self.assertEqual(self.js("document.querySelector('input[name=dayi-keys]:checked').value"), "punctuation")
        self.page.locator("#search-input").focus()
        for word in ("大易", "地址", "標點", "號路街"):
            self.page.locator("#search-input").fill(word)
            self.assertIn("item:dayi-keys", [r["id"] for r in self.results()], word)
        self.page.locator("#search-input").fill("行列")
        self.assertEqual([r["id"] for r in self.results()], ["page:overview", "item:style-page-size", "item:selection-keys"])
        self.assertEqual(self.errors, [])

    def test_old_zigen_updater_keeps_the_two_rows(self):
        self.open_product("zigen")
        self.assertEqual(self.labels()[:2], ["靈犀倉頡", "靈犀速成"])
        self.assertEqual(self.page.locator("#page-overview button", has_text="移除").count(), 0)
        self.assertNotIn("tables_command", self.js("window.testCommands"))
        self.page.locator("#search-input").fill("嘸蝦米")
        self.assertEqual(self.results(), [])

    def test_import_page_keeps_the_address_and_the_focus_when_redrawn(self):
        self.open_product("zigen", tables=True)
        self.page.locator("[data-focus=table-open-lingmi]").click()
        self.assertEqual(self.js("[document.activeElement.textContent, document.querySelector('.nav[aria-current=page]').textContent]"), ["匯入靈米碼表", "總覽"])
        box = self.page.locator("#table-url")
        box.click()
        self.page.keyboard.type("https://example.com/liu.cin")
        self.js("document.activeElement.setSelectionRange(8, 15)")
        redraw = "() => { window.dispatchEvent(new Event('focus')); return new Promise((done) => setTimeout(done, 100)); }"
        # Something else changed meanwhile, so the background refresh really redraws the page.
        self.js("document.querySelector('#table-url').dataset.old = '1'")
        self.js(redraw)
        self.assertEqual(self.js("(({id, value, selectionStart, selectionEnd, dataset}) => [id, value, selectionStart, selectionEnd, dataset.old])(document.activeElement)"),
                         ["table-url", "https://example.com/liu.cin", 8, 15, None])
        # An input method is composing in the box: do not take the box away.
        box.dispatch_event("compositionstart")
        self.js("document.querySelector('#table-url').dataset.old = '1'")
        self.js(redraw)
        self.assertEqual(self.js("document.querySelector('#table-url').dataset.old"), "1")
        box.dispatch_event("compositionend")
        self.page.keyboard.press("Enter")
        self.page.locator("[role=alert]").wait_for()
        self.assertEqual(self.js("[document.querySelector('[role=alert]').textContent, document.activeElement.id]"), ["這個網址是網頁，不是碼表檔。", "table-url"])
        # Clicking 總覽 in the sidebar leaves the page.
        self.page.locator(".nav[data-page=overview]").click()
        self.assertEqual(self.headings(), ["輸入法", "狀態"])
        self.assertEqual(self.errors, [])

    def test_leaving_during_an_import_keeps_the_progress(self):
        self.open_product("zigen", tables=True)
        self.js("() => { window.testImport = () => new Promise((resolve) => { window.testDone = resolve; }); }")
        self.page.locator("[data-focus=table-open-lingmi]").click()
        self.page.locator("#table-url").fill("https://example.com/liu.cin")
        self.page.keyboard.press("Enter")
        self.assertEqual(self.js("[document.activeElement.textContent, document.querySelector('progress').hasAttribute('value')]"), ["取消", False])
        self.page.locator(".nav[data-page=output]").click()
        self.page.locator(".nav[data-page=overview]").click()
        self.assertEqual(self.page.locator("[data-focus=table-cancel]").count(), 1)
        self.js("window.testDone({schema: 1, ok: false, error: {code: 'error', message: '連不上這個網站。'}})")
        self.page.locator("[role=alert]").wait_for()
        self.assertEqual(self.errors, [])

    def test_zigen_opens_overview_for_pages_it_does_not_have(self):
        for page in ("styles", "models"):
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
        self.page.locator(".nav[data-page=keyboard]").click()
        self.assertEqual(self.headings(), ["標點與空格", "表情符號", "按鍵操作"])
        for word in ("大易", "行列", "倉頡"):
            self.page.locator("#search-input").fill(word)
            self.assertEqual(self.results(), [], word)
        self.page.locator(".nav[data-page=overview]").click()
        self.assertNotIn("input_methods", self.js("window.testCommands"))
        self.assertEqual(self.js("document.title"), "靈犀注音設定")

    def test_switch_is_there_only_when_both_are_installed(self):
        for product, name in (("zhuyin", "靈犀注音"), ("zigen", "靈犀字根")):
            self.open_product(product)
            self.assertEqual(self.js("['.brand', '.products'].map((s) => document.querySelector(s).offsetHeight > 0)"), [True, False], product)
            self.assertEqual(self.page.locator(".brand").inner_text().strip(), name)
            self.assertNotIn("product", [key for _, args in self.js("window.testArgs") for key in (args or {})])
            self.open_product(product, switch=True)
            self.assertEqual(self.js("['.brand', '.products'].map((s) => document.querySelector(s).offsetHeight > 0)"), [False, True], product)
            self.assertEqual(self.js("Array.from(document.querySelectorAll('.product')).map((b) => [b.textContent, b.getAttribute('aria-pressed')])"),
                             [["注音", str(product == "zhuyin").lower()], ["字根", str(product == "zigen").lower()]])
            self.assertEqual(self.errors, [])

    def test_switch_keeps_the_page_and_names_the_product_of_every_command(self):
        self.open_product("zhuyin", "keyboard", switch=True)
        self.page.get_by_role("button", name="注音", exact=True).click()  # the current one: nothing to do
        self.page.get_by_role("button", name="字根", exact=True).click()
        self.page.wait_for_timeout(50)
        self.page.get_by_role("button", name="字根", exact=True).click()  # already switching
        calls = self.js("window.testArgs")
        self.assertEqual([args for command, args in calls if command == "select_product"], [{"id": "0c-zigen", "page": "keyboard", "focus": False, "product": "0c"}])
        self.assertEqual({(args or {}).get("product") for _, args in calls}, {"0c"})
        self.assertEqual(self.errors, [])

    def test_shared_program_names_the_product_without_the_switch(self):
        self.open_product("zigen", switch=True)
        self.page.goto(self.page.url.replace("&switch=1", ""))  # only one is installed when the page opens
        self.page.wait_for_function("(window.testCommands || []).includes('app_info')")
        self.page.wait_for_timeout(100)
        self.js("window.ZC_PRODUCT = {id: '0c', name: '靈犀注音', settings: '靈犀注音設定'}")
        self.page.locator(".nav", has_text="鍵盤與符號").click()
        self.page.locator("main > .page:not([hidden]) [role=switch]").first.click()
        self.page.wait_for_function("window.testCommands.includes('set_settings')")
        self.assertEqual({(args or {}).get("product") for _, args in self.js("window.testArgs")}, {"0c-zigen"})

    def test_switch_says_why_it_cannot(self):
        self.open_product("zigen", switch=True)
        self.js("window.testBlocked = '碼表還在匯入，完成後才能切換到靈犀注音。'")
        for _ in range(2):  # and can be tried again
            self.page.get_by_role("button", name="注音", exact=True).click()
            self.page.get_by_text("碼表還在匯入，完成後才能切換到靈犀注音。").wait_for()
        self.assertEqual(self.js("window.testCommands.filter((c) => c === 'select_product').length"), 2)
        self.assertEqual(self.errors, [])

    def test_switch_by_keyboard_keeps_the_focus(self):
        self.open_product("zhuyin", switch=True)
        self.page.keyboard.press("Tab")
        self.page.keyboard.press("Tab")
        self.page.keyboard.press("Enter")
        self.page.wait_for_timeout(50)
        self.assertEqual([args["focus"] for command, args in self.js("window.testArgs") if command == "select_product"], [True])
        self.page.goto(self.page.url + "&focus=1")  # the program loads the page again
        self.page.wait_for_function("document.activeElement.getAttribute('aria-pressed') === 'true'")

    def test_switch_fits_the_smallest_window(self):
        self.open_product("zigen", switch=True)
        self.page.set_viewport_size({"width": 640, "height": 480})
        self.assertEqual(self.js("document.documentElement.scrollWidth <= innerWidth"), True)
        self.assertEqual(self.js("Array.from(document.querySelectorAll('.product')).every((b) => b.scrollWidth <= b.clientWidth)"), True)


class ChromiumProductTest(ProductTests, base.PageTests, unittest.TestCase):
    launch = staticmethod(base.launch_chromium)


class WebKitProductTest(ProductTests, base.PageTests, unittest.TestCase):
    launch = staticmethod(base.launch_webkit)


if __name__ == "__main__":
    unittest.main()
