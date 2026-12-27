#!/usr/bin/python3
"""沒有安裝完整設定程式的系統套件也能從應用程式選單下載大易。"""

import json
from pathlib import Path

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import Gio, GLib, Gtk

UPDATER = str(Path(__file__).resolve().with_name("0c-zigen-update"))


class Dayi(Gtk.MessageDialog):
    def __init__(self):
        super().__init__(title="靈犀字根", text="大易四碼和符號表")
        self.set_icon_name("preferences-desktop-keyboard")
        self.close_button = self.add_button("關閉", Gtk.ResponseType.CLOSE)
        self.action = self.add_button("下載並加入", Gtk.ResponseType.ACCEPT)
        self.action.get_style_context().add_class("suggested-action")
        self.connect("response", self.respond)
        self.child = None
        self.show_all()
        self.run_tables(False)

    def respond(self, _dialog, response):
        if response == Gtk.ResponseType.ACCEPT:
            if self.child is None:
                self.run_tables(True)
            return
        if self.child:
            self.child.force_exit()
        self.destroy()
        Gtk.main_quit()

    def run_tables(self, download):
        self.action.hide()
        self.close_button.set_label("取消")
        self.format_secondary_text("正在準備大易碼表…" if download else "正在檢查碼表…")
        args = [UPDATER, "tables"]
        if download:
            args.extend(["download", "dayi"])
        try:
            self.child = Gio.Subprocess.new(args, Gio.SubprocessFlags.STDOUT_PIPE)
            self.child.communicate_utf8_async(None, None, self.finished, download)
        except GLib.Error as err:
            self.result(err.message)

    def result(self, text, label=None):
        self.child = None
        self.format_secondary_text(text)
        self.close_button.set_label("關閉")
        if label:
            self.action.set_label(label)
            self.action.show()

    def finished(self, child, task, download):
        try:
            _, output, _ = child.communicate_utf8_finish(task)
            doc = json.loads(output)
        except (GLib.Error, ValueError):
            self.result("無法讀取靈犀字根的回應，請確認套件已安裝。")
            return
        if not doc.get("ok"):
            self.result(doc["error"]["message"], "重試" if download else None)
            return
        dayi = next((t for t in doc["tables"] if t["kind"] == "dayi"), None)
        if not dayi:
            self.result("目前使用的版本未啟用另行下載。若已內附大易，請直接在輸入法清單加入。")
        elif dayi["state"] == "broken":
            self.result("大易碼表驗證失敗，請從 GitHub 重新下載（約 150 KB）。", "重新下載並加入")
        elif dayi["state"] != "ready":
            self.result("從 GitHub 下載約 150 KB，驗證後存到個人目錄並加入輸入法清單。", "下載並加入")
        elif not download:
            self.result("大易碼表已下載，可以離線加入輸入法清單。", "加入")
        elif any(m["kind"] == "dayi" and m["added"] for m in doc.get("input_methods", [])):
            self.result(doc.get("note") or "已加入靈犀大易。從輸入法選單切換就能使用。")
        else:
            reason = doc.get("add_error") or doc.get("note") or "請稍後再試。"
            self.result("碼表已下載，輸入法清單還沒列出大易。\n" + reason, "重新加入")


if __name__ == "__main__":
    Dayi()
    Gtk.main()
