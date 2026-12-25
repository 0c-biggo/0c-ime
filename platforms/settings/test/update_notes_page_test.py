"""Real-browser tests for the release notes on the update page (#410):
python3 platforms/settings/test/update_notes_page_test.py

Runs the actual HTML/CSS/JS in Chromium (WebView2 on Windows) and WebKit (WebKitGTK on Linux,
WKWebView on macOS) at the default window size, 960x680. Requires Playwright; an engine that is
missing is skipped. Mocks only the Tauri command boundary (status and `0c-update notes -json`).
Does not run an engine, touch personal settings or use the network.
"""
from functools import partial
from http.server import ThreadingHTTPServer
import json
from pathlib import Path
import sys
import threading
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
from scroll_position_test import QuietHandler, launch_chromium, launch_webkit  # noqa: E402

UI = Path(__file__).resolve().parents[1] / "ui"
MORE_URL = "https://0c.biggo.com/updates/"
LONG = "組字中靈犀的引擎一時沒有回應（例如剛更新完正在重新啟動、電腦很忙）時，按的鍵會直接交給程式；現在這時會先把畫面上的組字照原樣留下、結束組字，刪掉的字不會再跑回來。"


def status(target="0.2.19", installed="0.2.17", notes=True, **extra):
    doc = {"schema": 1, "installed": installed, "engine": "", "mode": "auto", "stage": "idle", "updates": "self",
           "runtime": {"state": "running", "version": installed},
           "features": {"vocab": False, "update_mode": True},
           "update": {"state": "up_to_date", "installed": installed, "stage": "idle",
                      "last_check": "2026-12-15T01:00:00Z", "last_success": "2026-12-15T01:00:00Z", "next_check": "2026-12-15T07:00:00Z"}}
    if notes:
        doc["features"]["update_notes"] = True
    if target:
        doc["stage"] = "found"
        doc["update"].update(state="update_available", stage="found", target={"version": target, "kind": "shell", "size": 123, "sha256": "a" * 64},
                             latest={"version": target, "eligible": True}, blocked={"reason": "needs_download", "detail": "有新版本，按立即下載", "since": "2026-12-15T01:00:00Z"})
        doc["mode"] = "manual"
        doc["blocked"] = doc["update"]["blocked"]
        doc["action"] = "download"
    doc.update(extra)
    return doc


def update_notes():
    return {"schema": 1, "ok": True, "notes": {"kind": "update", "from": "0.2.17", "to": "0.2.19", "system": "Linux", "versions": [
        {"version": "0.2.19", "date": "2026-12-15", "all": ["設定程式的「更新」頁會列出新版的內容。", LONG, LONG], "system": ["IBus：候選窗不再閃一下。", LONG]},
        {"version": "0.2.18", "date": "2026-12-10", "all": [LONG, LONG, LONG, LONG], "system": []},
    ]}}


def current_notes():
    return {"schema": 1, "ok": True, "notes": {"kind": "current", "from": "0.2.19", "to": "0.2.19", "system": "Linux", "versions": [
        {"version": "0.2.19", "date": "2026-12-15", "all": ["設定程式的「更新」頁會列出新版的內容。"], "system": ["IBus：候選窗不再閃一下。"]}]}}


class UpdateNotesTests:
    @classmethod
    def setUpClass(cls):
        try:
            from playwright.sync_api import sync_playwright
        except ImportError:
            raise unittest.SkipTest("requires Playwright")
        cls.playwright = sync_playwright().start()
        try:
            cls.browser = cls.launch(cls.playwright)
        except unittest.SkipTest:
            cls.playwright.stop()
            raise
        cls.server = ThreadingHTTPServer(("127.0.0.1", 0), partial(QuietHandler, directory=str(UI)))
        cls.thread = threading.Thread(target=cls.server.serve_forever, daemon=True)
        cls.thread.start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.thread.join()
        cls.server.server_close()
        cls.browser.close()
        cls.playwright.stop()

    def open(self, state, notes, page="update", viewport=(960, 680)):
        """notes: the `0c-update notes -json` document, or the string 'throw' (the command fails)."""
        self.page = self.browser.new_page(viewport={"width": viewport[0], "height": viewport[1]})
        self.addCleanup(self.page.close)
        self.errors = []
        self.page.on("pageerror", lambda error: self.errors.append(str(error)))
        self.page.add_init_script("""
          window.testIntervals = [];
          window.setInterval = (callback, delay) => window.testIntervals.push({callback, delay});
          window.testStatus = STATUS;
          window.testNotes = NOTES;
          window.testCalls = [];
          window.testOpened = [];
          window.testSettle = async () => {
            await new Promise(resolve => setTimeout(resolve, 50));
            await new Promise(requestAnimationFrame);
            await new Promise(resolve => setTimeout(resolve, 50));
          };
          // 更新頁每秒的狀態輪詢（pollUpdate）。
          window.testPoll = async () => { await window.testIntervals.find(timer => timer.callback.name === 'pollUpdate').callback(); await window.testSettle(); };
          window.__TAURI__ = {
            core: {invoke: async (command, args) => {
              window.testCalls.push(command);
              if (command === 'app_info') return {platform: 'linux/x86_64'};
              if (command === 'get_settings') return {items: [], file: {state: 'ok', read_only: false}, features: {vocab: false}};
              if (command === 'get_status') return structuredClone(window.testStatus);
              if (command === 'update_notes') {
                if (window.testNotes === 'throw') throw new Error('0c-update 執行逾時（超過 30 秒）');
                return structuredClone(window.testNotes);
              }
              if (command === 'check_update') return {schema: 1, ok: true, update: structuredClone(window.testStatus.update)};
              if (command === 'open_url') { window.testOpened.push(args.url); return null; }
              if (command === 'models_command') return {ok: false, error: {code: 'unavailable', message: ''}};
              throw new Error('unexpected command: ' + command);
            }}, event: {listen: async () => () => {}}
          };
        """.replace("STATUS", json.dumps(state, ensure_ascii=False)).replace("NOTES", json.dumps(notes, ensure_ascii=False)))
        self.page.goto(f"http://127.0.0.1:{self.server.server_port}/index.html?page={page}")
        ready = '#page-update [data-focus="update-history"], #page-update .notice.info' if page == "update" else f"#page-{page} h1"
        self.page.locator(ready).first.wait_for(state="attached")
        self.page.evaluate("window.testSettle()")

    def calls(self, command):
        return self.page.evaluate("(command) => window.testCalls.filter((name) => name === command).length", command)

    def texts(self, selector):
        return self.page.locator("#page-update " + selector).all_text_contents()

    def toast(self):
        return self.page.evaluate("(() => { const node = document.getElementById('toast'); return node && !node.hidden ? node.textContent : ''; })()")

    def test_update_lists_each_version_in_two_groups(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        self.assertEqual(self.texts(".notes h2"), ["新版內容"])
        self.assertEqual(self.texts(".notes-summary"), ["從目前的版本到 0.2.19 共 2 個版本，新的在上面。"])
        self.assertEqual(self.texts(".notes-version h3"), ["0.2.192026-12-15", "0.2.182026-12-10"])
        self.assertEqual(self.texts('[data-version="0.2.19"] h4'), ["所有系統", "Linux"])
        self.assertEqual(self.texts('[data-version="0.2.18"] h4'), ["所有系統"])  # 沒有項目的那一組不列組名
        self.assertEqual(self.texts('[data-version="0.2.19"] li')[:1] + self.texts('[data-version="0.2.19"] li')[3:4], ["設定程式的「更新」頁會列出新版的內容。", "IBus：候選窗不再閃一下。"])
        self.assertEqual(self.calls("update_notes"), 1)
        self.assertEqual(self.errors, [])

    def test_buttons_and_mode_stay_in_view_and_the_box_scrolls(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        box = self.page.evaluate("""(() => {
          const rect = (selector) => { const r = document.querySelector('#page-update ' + selector).getBoundingClientRect(); return {top: r.top, bottom: r.bottom, height: r.height}; };
          const node = document.querySelector('.notes-box');
          return {check: rect('[data-focus="check"]'), download: rect('[data-focus="download"]'), mode: rect('#update-mode'), title: rect('.notes h2'),
                  box: rect('.notes-box'), facts: rect('dl.facts'), scrollHeight: node.scrollHeight, clientHeight: node.clientHeight,
                  order: Array.from(document.querySelectorAll('#page-update > *')).map((n) => n.className || n.tagName)};
        })()""")
        # 主要按鈕與更新方式在內容上面，不用捲就看得到；內容的標題也在第一個畫面裡。
        for name in ("check", "download", "mode"):
            self.assertLess(box[name]["bottom"], box["title"]["top"], name)
            self.assertLess(box[name]["bottom"], 680, name)
        self.assertLess(box["title"]["bottom"], 680)
        # 內容比框高：框自己捲，高度有上限，後面的「詳細資訊」接在框下面。
        self.assertGreater(box["scrollHeight"], box["clientHeight"] + 100)
        self.assertLess(box["box"]["height"], 340)
        self.assertGreater(box["facts"]["top"], box["box"]["bottom"])
        self.assertEqual(self.errors, [])

    def test_polling_keeps_the_same_node_scroll_and_selection(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        before = self.page.evaluate("""async () => {
          window.testNode = document.querySelector('.notes-box');
          window.testNode.scrollTop = 130;
          document.querySelector('main').scrollTop = 60;
          const range = document.createRange();
          range.selectNodeContents(document.querySelector('[data-version="0.2.19"] li'));
          getSelection().removeAllRanges(); getSelection().addRange(range);
          await window.testSettle();
          return {box: window.testNode.scrollTop, main: document.querySelector('main').scrollTop, selected: String(getSelection())};
        }""")
        self.assertEqual(before["box"], 130)
        self.assertEqual(before["selected"], "設定程式的「更新」頁會列出新版的內容。")
        for _ in range(3):
            after = self.page.evaluate("""async () => {
              window.testStatus.update.last_check = new Date().toISOString();
              await window.testPoll();
              return {same: window.testNode === document.querySelector('.notes-box') && window.testNode.isConnected,
                      box: window.testNode.scrollTop, main: document.querySelector('main').scrollTop, selected: String(getSelection())};
            }""")
            self.assertEqual(after, {"same": True, "box": 130, "main": before["main"], "selected": before["selected"]})
        self.assertGreaterEqual(self.calls("get_status"), 4)
        self.assertEqual(self.calls("update_notes"), 1)  # 每秒的輪詢不重讀
        self.assertEqual(self.errors, [])

    def test_polling_while_a_button_is_held_does_not_lose_the_click(self):
        self.open(status(target=None, installed="0.2.19"), {"schema": 1, "ok": True, "notes": None})
        poll = """async (installed) => { window.testStatus.installed = window.testStatus.update.installed = installed; await window.testPoll(); }"""
        shown = "(text) => document.getElementById('page-update').textContent.includes(text)"
        check = self.page.locator('[data-focus="check"]')

        box = check.bounding_box()
        self.page.mouse.move(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
        self.page.mouse.down()
        self.page.evaluate(poll, "0.2.20")
        self.page.mouse.up()
        self.page.evaluate("window.testSettle()")
        self.assertEqual(self.calls("check_update"), 1)
        self.assertTrue(self.page.evaluate(shown, "0.2.20"))

        check.focus()
        self.page.keyboard.down("Space")
        self.page.evaluate(poll, "0.2.21")
        self.page.keyboard.up("Space")
        self.page.evaluate("window.testSettle()")
        self.assertEqual(self.calls("check_update"), 2)

        # 按下後移開再放掉：不算點到，但按著時讀到的狀態要補畫，之後照常每秒重畫。
        self.page.mouse.down()
        self.page.evaluate(poll, "0.2.22")
        self.page.mouse.move(5, 5)
        self.page.mouse.up()
        self.page.evaluate("window.testSettle()")
        self.assertEqual(self.calls("check_update"), 2)
        self.assertTrue(self.page.evaluate(shown, "0.2.22"))
        self.page.evaluate(poll, "0.2.23")
        self.assertTrue(self.page.evaluate(shown, "0.2.23"))
        self.assertEqual(self.errors, [])

    def test_becomes_this_version_after_the_update_is_installed(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        self.page.evaluate("""async ([next, notes]) => { window.testStatus = next; window.testNotes = notes; await window.testPoll(); }""",
                           [status(target=None, installed="0.2.19"), current_notes()])
        self.page.locator('.notes[data-notes="current"]').wait_for()
        self.assertEqual(self.texts(".notes h2"), ["這一版的內容"])
        self.assertEqual(self.texts(".notes-summary"), [])
        self.assertEqual(self.texts(".notes-version h4"), ["所有系統", "Linux"])
        self.assertEqual(self.calls("update_notes"), 2)
        self.assertEqual(self.page.locator("#page-update .notes").count(), 1)
        self.assertEqual(self.errors, [])

    def test_nothing_to_show_leaves_only_the_link(self):
        for notes in ({"schema": 1, "ok": True, "notes": None}, {"schema": 1, "ok": False, "error": {"code": "usage", "message": "未知命令"}},
                      "throw", {"schema": 1, "ok": True, "notes": {"kind": "update", "versions": "x"}}):
            self.open(status(), notes)
            self.assertEqual(self.calls("update_notes"), 1, notes)
            self.assertEqual(self.page.locator("#page-update .notes-box").count(), 0, notes)
            self.assertEqual(self.texts(".notes h2"), [], notes)
            self.assertEqual(self.page.locator('#page-update [data-focus="update-history"]').count(), 1)
            self.assertEqual(self.toast(), "", notes)  # 取不到不報錯
            self.assertEqual(self.errors, [])

    def test_old_updater_is_never_asked(self):
        self.open(status(notes=False), "throw")
        self.assertEqual(self.calls("update_notes"), 0)
        self.assertEqual(self.page.locator("#page-update .notes-box").count(), 0)
        self.assertEqual(self.page.locator('#page-update [data-focus="update-history"]').count(), 1)
        self.page.evaluate("window.testPoll()")
        self.assertEqual(self.calls("update_notes"), 0)
        self.assertEqual(self.texts("#update-mode option"), ["自動更新（建議）", "下載後詢問", "手動更新"])  # 其他照舊
        self.assertEqual(self.errors, [])

    def test_rolled_back_to_an_old_updater_drops_the_notes(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        self.page.evaluate("""async (next) => { window.testStatus = next; window.testNotes = 'throw'; await window.testPoll(); }""",
                           status(target=None, installed="0.2.17", notes=False))
        self.assertEqual(self.page.locator("#page-update .notes-box").count(), 0)
        self.assertEqual(self.page.locator('#page-update [data-focus="update-history"]').count(), 1)
        self.assertEqual(self.calls("update_notes"), 1)
        self.assertEqual(self.errors, [])

    def test_package_managed_has_no_notes(self):
        self.open(status(target=None, updates="package-manager"), "throw")
        self.assertEqual(self.calls("update_notes"), 0)
        self.assertEqual(self.page.locator("#page-update .notes").count(), 0)
        self.assertIn("套件管理員", self.page.locator("#page-update .notice").text_content())
        self.assertEqual(self.errors, [])

    def test_link_opens_the_updates_page_and_tab_order(self):
        self.open(status(), update_notes())
        self.page.locator(".notes-box").wait_for()
        self.page.locator('[data-focus="update-history"]').click()
        self.assertEqual(self.page.evaluate("window.testOpened"), [MORE_URL])
        # Tab 順序：檢查更新、立即下載、更新方式（原本的三站不變），接著是內容的框（方向鍵捲動）與連結。
        self.page.locator('[data-focus="check"]').focus()
        order = []
        for _ in range(4):
            self.page.keyboard.press("Tab")
            order.append(self.page.evaluate("document.activeElement.dataset.focus || document.activeElement.tagName"))
        self.assertEqual(order, ["download", "update-mode", "update-notes", "update-history"])
        self.page.keyboard.press("Enter")
        self.assertEqual(self.page.evaluate("window.testOpened"), [MORE_URL, MORE_URL])
        self.assertEqual(self.errors, [])

    def test_check_now_reads_the_notes_again(self):
        self.open(status(target=None, installed="0.2.19"), {"schema": 1, "ok": True, "notes": None})
        self.assertEqual(self.page.locator("#page-update .notes-box").count(), 0)
        self.page.evaluate("window.testNotes = NOTES".replace("NOTES", json.dumps(current_notes(), ensure_ascii=False)))
        self.page.locator('[data-focus="check"]').click()
        self.page.locator(".notes-box").wait_for()
        self.assertEqual(self.calls("check_update"), 1)
        self.assertEqual(self.calls("update_notes"), 2)
        self.assertEqual(self.texts(".notes h2"), ["這一版的內容"])
        self.assertEqual(self.errors, [])

    def test_opening_the_page_again_reads_again_but_other_pages_do_not(self):
        self.open(status(), update_notes(), page="overview")
        self.assertEqual(self.calls("update_notes"), 0)  # 別的頁面不讀
        self.page.locator('.nav[data-page="update"]').click()
        self.page.locator(".notes-box").wait_for()
        self.assertEqual(self.calls("update_notes"), 1)
        self.page.locator('.nav[data-page="about"]').click()
        self.page.locator('.nav[data-page="update"]').click()
        self.page.evaluate("window.testSettle()")
        self.assertEqual(self.calls("update_notes"), 2)
        self.assertEqual(self.page.locator("#page-update .notes").count(), 1)
        self.assertEqual(self.errors, [])

    def test_text_is_never_markup(self):
        hostile = '<img src=x onerror="window.testPwned=1"> <script>window.testPwned=1</script> [連結](https://evil.example) `code`'
        notes = update_notes()
        notes["notes"]["versions"] = [{"version": "0.2.19", "date": "2026-12-15", "all": [hostile], "system": []}]
        notes["notes"]["system"] = "<b>Linux</b>"
        self.open(status(), notes)
        self.page.locator(".notes-box").wait_for()
        self.assertEqual(self.texts(".notes-version li"), [hostile])
        self.assertEqual(self.page.locator("#page-update .notes img, #page-update .notes script, #page-update .notes a, #page-update .notes b").count(), 0)
        self.assertIsNone(self.page.evaluate("window.testPwned || null"))
        self.assertEqual(self.errors, [])

    def test_version_with_changes_only_for_other_systems(self):
        notes = current_notes()
        notes["notes"]["versions"][0].update(all=[], system=[])
        self.open(status(target=None, installed="0.2.19"), notes)
        self.page.locator(".notes-box").wait_for()
        self.assertEqual(self.texts(".notes-version h4"), [])
        self.assertEqual(self.texts(".notes-empty"), ["這一版的改動都在其他系統。"])
        self.assertEqual(self.errors, [])

    def test_small_window_and_dark_theme_do_not_overflow(self):
        for scheme in ("light", "dark"):
            self.open(status(), update_notes(), viewport=(640, 480))
            self.page.emulate_media(color_scheme=scheme)
            self.page.locator(".notes-box").wait_for()
            overflow = self.page.evaluate("""(() => {
              const main = document.querySelector('main'), box = document.querySelector('.notes-box');
              return {main: main.scrollWidth - main.clientWidth, box: box.scrollWidth - box.clientWidth};
            })()""")
            self.assertEqual(overflow, {"main": 0, "box": 0}, scheme)
            self.assertEqual(self.errors, [])


class ChromiumUpdateNotesTests(UpdateNotesTests, unittest.TestCase):
    """WebView2 (Windows) is Chromium."""
    launch = staticmethod(launch_chromium)


class WebKitUpdateNotesTests(UpdateNotesTests, unittest.TestCase):
    """WebKitGTK (Linux) and WKWebView (macOS) are WebKit."""
    launch = staticmethod(launch_webkit)


if __name__ == '__main__':
    unittest.main()
