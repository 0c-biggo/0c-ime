"""打包、資料包、發布索引與各平台套件的檢查。

Linux 套件的安裝、更新、回復與移除改由 0c-update 處理（#412），那些測試在 internal/linuxinstall（go test）。
"""

import io
import json
import os
import re
import shutil
import plistlib
from pathlib import Path
import struct
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import linux_install_helpers as installer
import build_settings_macos
import macos_version
import package_macos
import package_macos_pkg
import package_release as packager
import package_windows
import package_windows_installer
from products import PRODUCTS
import release_feed
import site_manifest
import make_installer


class ReleaseTests(unittest.TestCase):
    @staticmethod
    def data_snapshot(stage):
        return {p.relative_to(stage): (p.read_bytes(), p.stat().st_mtime_ns)
                for p in stage.rglob("*") if p.is_file()}

    @staticmethod
    def source_notice(sources, statements=None):
        statements = statements or ["Permission is granted to redistribute this test fixture."] * len(sources)
        return "資料包\n\n" + "\n".join(
            f"== {s['Name']}（{s['ID']}）==\n授權：{s['License']}\n版本：{s['Version']}\n"
            f"網址：{s['URL']}\n姓名標示：{s['Attribution']}\n\n{statement}\n"
            for s, statement in zip(sources, statements))

    def write_paired_data(self, stage, *, public=False):
        """A paired fixture, including legacy mixed data that must never be sanitized for release."""
        source = {"ID": "fixture", "Name": "測試詞條", "URL": "https://example.org/fixture",
                  "Version": "1.0", "License": "MIT", "Attribution": "Fixture authors", "Distributable": True}
        manifest = {"format": 2, "files": {}, "counts": {"words": 3},
                    "options": {"Public": public}, "sources": [source], "runtime": {"context_weight": 0.075}}
        if not public:
            source = dict(source, ID=packager.PRIVATE_RESEARCH_SOURCE, License="研究資料", Distributable=False)
            manifest["sources"].append(source)
            manifest["research_news_mix"] = {"source": source, "base_manifest_sha256": "c" * 64,
                                             "bigram": {"max_row_mass_change": 1e-12}}
        data, neural = stage / "data", stage / "neural"
        data.mkdir(parents=True)
        for name in ("lexicon.bin", "lm.bin"):
            (data / name).write_bytes(("fixture " + name).encode())
            manifest["files"][name] = {"sha256": installer.digest(data / name), "size": (data / name).stat().st_size}
        (data / "report.txt").write_text("fixture\n")
        (data / "manifest.json").write_bytes(packager.json_bytes(manifest))
        notice = self.source_notice(manifest["sources"])
        if not public:
            notice += "研究來源：" + json.dumps(source, ensure_ascii=False) + "\n"
        (data / "NOTICE.txt").write_text(notice, encoding="utf-8")
        old = installer.digest(data / "manifest.json")
        for kind in ("select", "punct"):
            (neural / kind).mkdir(parents=True)
            (neural / kind / "model.onnx").write_bytes(kind.encode())
            (neural / kind / "vocab.json").write_bytes(packager.json_bytes(
                {"schema": "zuin-phonetic-v1", "characters": ["一", "ㄅ"], "dictionary_sha256": old}))
            model = {"schema": kind, "files": {"model.onnx": installer.digest(neural / kind / "model.onnx"),
                                               "vocab.json": installer.digest(neural / kind / "vocab.json")}}
            if kind == "select":
                model["dictionary_sha256"] = old
            (neural / kind / "manifest.json").write_bytes(packager.json_bytes(model))
        return data, neural, manifest, old

    def test_public_collect_sources_retain_attribution_and_license(self):
        root = Path(__file__).resolve().parents[1]
        sources, statements = [], []
        for line in (root / "data/sources/ledger.tsv").read_text(encoding="utf-8").splitlines():
            fields = line.split("\t")
            if fields[0] in ("0c_collect", "0c_collect-ns", "0c_collect-ss"):
                source = dict(zip(("ID", "Name", "URL", "Version", "License", "Distributable", "Attribution"), fields))
                self.assertEqual(source["License"], "CC-BY-SA-4.0")
                self.assertEqual(source["Distributable"], "yes")
                source["Distributable"] = True
                sources.append(source)
                statements.append((root / "data/sources/licenses" / (source["ID"] + ".txt")).read_text(encoding="utf-8"))
        self.assertEqual(len(sources), 3)
        data, _, manifest, _ = self.write_paired_data(self.root / "collect", public=True)
        manifest["sources"] = sources
        (data / "manifest.json").write_bytes(packager.json_bytes(manifest))
        (data / "NOTICE.txt").write_text(self.source_notice(sources, statements), encoding="utf-8")
        before = self.data_snapshot(data)
        self.assertEqual(packager.prepare_shipped_data(data), installer.digest(data / "manifest.json"))
        self.assertEqual(self.data_snapshot(data), before)

    def test_ledger_sources_have_complete_public_notices(self):
        sources, statements = [], []
        for line in (packager.ROOT / "data/sources/ledger.tsv").read_text(encoding="utf-8").splitlines():
            if not line or line.startswith("#"):
                continue
            values = line.split("\t")
            self.assertEqual(len(values), 7)
            source = dict(zip(("ID", "Name", "URL", "Version", "License", "Distributable", "Attribution"), values))
            self.assertEqual(source["Distributable"], "yes")
            source["Distributable"] = True
            sources.append(source)
            statement = (packager.ROOT / "data/sources/licenses" / (source["ID"] + ".txt")).read_text(encoding="utf-8")
            self.assertTrue(statement.strip(), source["ID"])
            statements.append(statement)
        packager.check_public_sources({"options": {"Public": True}, "sources": sources},
                                     self.source_notice(sources, statements))

    def test_preview_preserves_private_sources_notices_and_model_pairing(self):
        stage = self.root / "stage"
        data, neural, _, old = self.write_paired_data(stage)
        before = self.data_snapshot(stage)
        self.assertEqual(packager.prepare_shipped_data(data, neural, public=False), old)
        self.assertEqual(self.data_snapshot(stage), before)
        with self.assertRaisesRegex(ValueError, "-public"):
            packager.prepare_shipped_data(data, neural)
        self.assertEqual(self.data_snapshot(stage), before)

    def test_public_manifest_and_models_are_never_rebound(self):
        stage = self.root / "stage"
        data, neural, _, old = self.write_paired_data(stage, public=True)
        before = self.data_snapshot(stage)
        for models in (None, neural):
            self.assertEqual(packager.prepare_shipped_data(data, models), old)
            self.assertEqual(self.data_snapshot(stage), before)

    def test_shipped_manifest_rejects_broken_pairing_without_writing(self):
        def snapshot(stage):
            return {p: p.read_bytes() for p in stage.rglob("*") if p.is_file()}
        cases = {
            "選字 manifest": ("select/manifest.json", "dictionary_sha256", "不配對"),
            "選字 vocab": ("select/vocab.json", "dictionary_sha256", "vocab.json 與模型 manifest 不符"),
            "補標點 vocab": ("punct/vocab.json", "dictionary_sha256", "vocab.json 與模型 manifest 不符"),
        }
        for label, (name, key, error) in cases.items():
            with self.subTest(label):
                stage = self.root / ("broken-" + name.replace("/", "-"))
                data, neural, _, _ = self.write_paired_data(stage)
                path = neural / name
                value = json.loads(path.read_text(encoding="utf-8"))
                value[key] = "d" * 64
                path.write_bytes(packager.json_bytes(value))
                before = snapshot(stage)
                with self.assertRaisesRegex(ValueError, error):
                    packager.prepare_data_manifest(data, neural)
                self.assertEqual(snapshot(stage), before)
        # vocab.json 雜湊照樣登記在模型 manifest、只是記的字典不同：配對不成立。
        for kind in ("select", "punct"):
            with self.subTest(kind + " 登記過的 vocab"):
                stage = self.root / ("stale-" + kind)
                data, neural, _, _ = self.write_paired_data(stage)
                vocab = json.loads((neural / kind / "vocab.json").read_text(encoding="utf-8"))
                vocab["dictionary_sha256"] = "d" * 64
                (neural / kind / "vocab.json").write_bytes(packager.json_bytes(vocab))
                model = json.loads((neural / kind / "manifest.json").read_text(encoding="utf-8"))
                model["files"]["vocab.json"] = installer.digest(neural / kind / "vocab.json")
                (neural / kind / "manifest.json").write_bytes(packager.json_bytes(model))
                before = snapshot(stage)
                with self.assertRaisesRegex(ValueError, "不配對"):
                    packager.prepare_data_manifest(data, neural)
                self.assertEqual(snapshot(stage), before)

    def test_rejects_before_desktop_packing_or_metadata_changes(self):
        stage = self.root / "stage"
        self.write_paired_data(stage)
        before = self.data_snapshot(stage)
        with patch.object(packager.subprocess, "run") as run:
            with self.assertRaisesRegex(ValueError, "-public"):
                packager.prepare_shipped_data(stage / "data", stage / "neural", go="go")
        run.assert_not_called()
        self.assertEqual(self.data_snapshot(stage), before)

    def test_desktop_packing_preserves_provenance_and_pairing(self):
        for public in (False, True):
            with self.subTest(public=public):
                data, neural, manifest, old = self.write_paired_data(self.root / str(public), public=public)
                notice = (data / "NOTICE.txt").read_bytes()

                def convert(cmd, *, cwd, stdout, check):
                    self.assertEqual(cmd, ["go", "run", "./cmd/0c-compile", "-desktop-lm", str(data.resolve())])
                    self.assertEqual(cwd, packager.ROOT)
                    self.assertTrue(check)
                    stdout.write(b"packed lm")

                with patch.object(packager.subprocess, "run", side_effect=convert):
                    new = packager.prepare_shipped_data(data, neural, go="go", public=public)
                self.assertNotEqual(new, old)
                self.assertEqual(new, installer.digest(data / "manifest.json"))
                manifest["files"]["lm.bin"] = {"sha256": installer.digest(data / "lm.bin"), "size": 9}
                self.assertEqual(json.loads((data / "manifest.json").read_bytes()), manifest)
                self.assertEqual((data / "NOTICE.txt").read_bytes(), notice)
                self.assertEqual(packager.prepare_data_manifest(data, neural), new)
                self.assertEqual((neural / "pairing.lock.json").read_bytes(), packager.pairing_lock(new))

    def test_english_staging_keeps_chinese_hash_and_detects_tampering(self):
        source = self.bundle / "data"
        before = installer.digest(source / "manifest.json")
        packager.copy_english(source, source, "go")
        self.assertEqual(installer.digest(source / "manifest.json"), before)
        manifest = packager.check_english(source)
        self.assertEqual((manifest["format"], manifest["words"]), (2, 82559))  # 桌面出貨詞頻包（#358）
        copied = self.root / "copied-data"
        copied.mkdir()
        with patch.object(packager.subprocess, "run", side_effect=AssertionError("Existing packs must be copied")):
            packager.copy_english(source, copied, "go")
        for name in packager.ENGLISH_FILES:
            self.assertEqual(installer.digest(source / "english" / name), installer.digest(copied / "english" / name))
        (copied / "english/words.bin").write_bytes(b"tampered")
        with self.assertRaisesRegex(ValueError, "雜湊"):
            packager.check_english(copied)

    def test_format1_english_pack_is_replaced_with_the_frequency_pack(self):
        # 0.2.14 以前的資料包帶格式 1 的英文包：打包時改編詞頻包（格式 2，#358），中文 manifest 不變。
        source = self.bundle / "data"
        before = installer.digest(source / "manifest.json")
        subprocess.run(["go", "run", "./cmd/0c-english", "-source", str(packager.ROOT / "data/english"),
                        "-out", str(source / "english")], cwd=packager.ROOT, check=True, capture_output=True)
        self.assertEqual(packager.check_english(source)["format"], 1)
        copied = self.root / "copied-data"
        copied.mkdir()
        packager.copy_english(source, copied, "go")
        self.assertEqual(packager.check_english(copied)["format"], 2)
        self.assertTrue((copied / "english/bigram.bin").is_file())
        packager.copy_english(source, source, "go")
        self.assertEqual(packager.check_english(source)["format"], 2)
        self.assertEqual(installer.digest(source / "manifest.json"), before)
        (source / "english/bigram.bin").write_bytes(b"tampered")
        with self.assertRaisesRegex(ValueError, "雜湊"):
            packager.check_english(source)

    def test_one_line_installer_pins_bootstrap_and_rejects_unsafe_values(self):
        with tempfile.TemporaryDirectory() as temp:
            boot = Path(temp) / "0c-update"
            boot.write_bytes(b"bootstrap")
            out = make_installer.generate(Path(temp) / "out", "https://example.test/feeds", "https://example.test/feeds/public-beta.json",
                                          "public-beta", {"linux_amd64": (boot, "https://example.test/releases/v/0c-update")})
            sh = out["install.sh"].read_text()
            self.assertIn(make_installer.sha256(boot), sh)
            self.assertIn("Darwin-arm64) URL=''", sh)
            self.assertIn("Darwin-x86_64) URL=''", sh)
            self.assertIn("sysctl.proc_translated", sh)  # Rosetta 終端機在 Apple 晶片上也回報 x86_64
            subprocess.run(["sh", "-n", str(out["install.sh"])], check=True)
            self.assertIn(b"\r\n", out["install.cmd"].read_bytes())
            with self.assertRaises(ValueError):
                make_installer.generate(Path(temp) / "bad", "https://example.test/feeds", "https://x/'; rm -rf ~", "public-beta", {})

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.bundle = self.root / "bundle"
        for name in installer.PAYLOAD:
            path = self.bundle / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("new " + name)

    def test_packaging_checks_the_prebuilt_settings_program(self):
        def elf(machine):
            return b"\x7fELF" + bytes(14) + machine.to_bytes(2, "little") + bytes(40)
        def prebuilt(body, notices="Tauri 授權文字"):
            directory = self.root / f"prebuilt-{len(list(self.root.glob('prebuilt-*')))}"
            directory.mkdir()
            (directory / "0c-settings").write_bytes(body)
            (directory / "NOTICES.txt").write_text(notices)
            return directory
        stage = self.root / "stage"
        text = packager.add_settings(stage, prebuilt(elf(62)), machine="x86_64")
        self.assertEqual(text, "Tauri 授權文字")
        target = stage / "bin/0c-settings"
        self.assertEqual(target.read_bytes(), elf(62))
        self.assertTrue(os.access(target, os.X_OK))
        with self.assertRaisesRegex(ValueError, "x86_64"):
            packager.add_settings(self.root / "wrong-arch", prebuilt(elf(183)), machine="x86_64")
        packager.add_settings(self.root / "arm", prebuilt(elf(183)), machine="aarch64")
        with self.assertRaisesRegex(ValueError, "Linux 執行檔"):
            packager.add_settings(self.root / "not-elf", prebuilt(b"#!/bin/sh\n" + bytes(30)), machine="x86_64")
        with self.assertRaisesRegex(ValueError, "授權聲明"):
            packager.add_settings(self.root / "no-notices", prebuilt(elf(62), notices="  \n"), machine="x86_64")
        with self.assertRaisesRegex(ValueError, "一般檔案"):
            packager.add_settings(self.root / "missing", self.root / "does-not-exist", machine="x86_64")

    def test_linux_packaging_matches_arm64_tools_to_the_bundle(self):
        import collect_notices
        with patch.object(collect_notices, "go_sections", return_value=[]) as deps:
            collect_notices.collect("linux-arm64")
            self.assertEqual(deps.call_args.args[-1], "arm64")

        program = self.root / "0c-update"
        program.write_bytes(b"\x7fELF" + bytes(14) + (62).to_bytes(2, "little"))
        with self.assertRaisesRegex(ValueError, "aarch64.*0c-update"):
            packager.check_linux_elf(program, "aarch64")

    def test_windows_packaging_checks_the_prebuilt_settings_program(self):
        def pe(machine=b"\x64\x86"):
            return b"MZ" + bytes(0x3a) + (0x40).to_bytes(4, "little") + b"PE\0\0" + machine + bytes(40)

        def prebuilt(name, body=None, notices="Tauri 授權文字"):
            directory = self.root / name
            directory.mkdir()
            (directory / "0c-settings.exe").write_bytes(pe() if body is None else body)
            (directory / "NOTICES.txt").write_text(notices)
            return directory
        program, notices = package_windows.check_settings(prebuilt("win-ok"))
        self.assertEqual((program.name, notices), ("0c-settings.exe", "Tauri 授權文字"))
        with self.assertRaisesRegex(ValueError, "x64"):
            package_windows.check_settings(prebuilt("win-arm", pe(b"\x64\xaa")))
        with self.assertRaisesRegex(ValueError, "PE"):
            package_windows.check_settings(prebuilt("win-elf", b"\x7fELF" + bytes(80)))
        with self.assertRaisesRegex(ValueError, "授權聲明"):
            package_windows.check_settings(prebuilt("win-notices", notices=" \n"))
        with self.assertRaisesRegex(ValueError, "一般檔案"):
            package_windows.check_settings(self.root / "win-missing")
        self.assertIn("0c-settings.exe", package_windows.DESCRIPTIONS)
        info = package_windows.version_info("0c-settings.exe", "0.1.0-dev.43", False)
        self.assertIn("靈犀注音設定程式".encode("utf-16-le"), info)
        self.assertIn("0c-settings".encode("utf-16-le"), info)
        # 0c-mcp（#126）同樣寫入版本資訊並簽章；說明出現在檔案內容與 SmartScreen 報告。
        info = package_windows.version_info("0c-mcp.exe", "0.2.0-dev.1", False)
        self.assertIn("靈犀注音 AI 工具轉接（MCP）".encode("utf-16-le"), info)
        # 0c-updatew（#289）：排程與通知按鈕執行的啟動器必須是 GUI 子系統（2），主控台程式（3）會閃出視窗。
        self.assertIn("0c-updatew.exe", package_windows.DESCRIPTIONS)

        def with_subsystem(value):
            body = bytearray(pe() + bytes(64))
            struct.pack_into("<H", body, 0x40 + 24 + 68, value)
            target = self.root / f"subsystem-{value}.exe"
            target.write_bytes(bytes(body))
            return target
        self.assertEqual(package_windows.pe_subsystem(with_subsystem(2)), package_windows.PE_SUBSYSTEM_GUI)
        self.assertEqual(package_windows.pe_subsystem(with_subsystem(3)), 3)

    def test_macos_packaging_checks_the_prebuilt_settings_app(self):
        arm64 = package_macos.MACHO_ARM64 + bytes(40)

        def prebuilt(name, body=arm64, notices="Tauri 授權文字", plist="<plist/>"):
            directory = self.root / name
            app = directory / "0c-settings.app/Contents"
            (app / "MacOS").mkdir(parents=True)
            (app / "Info.plist").write_text(plist)
            (app / "MacOS/0c-settings").write_bytes(body)
            (directory / "NOTICES.txt").write_text(notices)
            return directory
        app, notices = package_macos.check_settings(prebuilt("mac-ok"))
        self.assertEqual((app.name, notices), ("0c-settings.app", "Tauri 授權文字"))
        x86_64 = bytes.fromhex("cffaedfe") + bytes.fromhex("07000001") + bytes(40)
        with self.assertRaisesRegex(ValueError, "arm64"):
            package_macos.check_settings(prebuilt("mac-x86", x86_64))
        with self.assertRaisesRegex(ValueError, "arm64"):
            package_macos.check_settings(prebuilt("mac-script", b"#!/bin/sh\n" + bytes(30)))
        with self.assertRaisesRegex(ValueError, "授權聲明"):
            package_macos.check_settings(prebuilt("mac-notices", notices=" \n"))
        with self.assertRaisesRegex(ValueError, "Info.plist"):
            package_macos.check_settings(prebuilt("mac-plist", plist=""))
        linked = prebuilt("mac-link")
        (linked / "0c-settings.app/Contents/Resources").symlink_to("/etc")
        with self.assertRaisesRegex(ValueError, "符號連結"):
            package_macos.check_settings(linked)
        with self.assertRaisesRegex(ValueError, "找不到設定程式"):
            package_macos.check_settings(self.root / "does-not-exist")
        # Intel 版套件只收 x86_64 的設定程式。
        app, _ = package_macos.check_settings(prebuilt("mac-intel", x86_64), "amd64")
        self.assertEqual(app.name, "0c-settings.app")
        with self.assertRaisesRegex(ValueError, "amd64"):
            package_macos.check_settings(prebuilt("mac-intel-arm", arm64), "amd64")

    def test_macos_settings_app_metadata_matches_what_the_packager_and_updater_expect(self):
        plist = build_settings_macos.info_plist("0.1.0-dev.43")
        self.assertEqual(plist["CFBundleExecutable"], "0c-settings")
        self.assertEqual(plist["CFBundleShortVersionString"], "0.1.0")
        self.assertEqual(plist["CFBundleVersion"], "100.1.3043000")
        self.assertEqual(plist["CFBundleIdentifier"], "com.biggo.0c.settings")
        self.assertTrue(plist["LSMultipleInstancesProhibited"])
        self.assertNotIn("LSUIElement", plist)  # 設定程式是一般視窗程式，要出現在 Dock
        with self.assertRaises(ValueError):
            build_settings_macos.info_plist("dev")

    def test_macos_intel_pkg_stops_on_apple_silicon(self):
        # Intel 版的 pkg 讓 Apple 晶片原生跑安裝程式（不先要求 Rosetta），才能擋下並說明改下載 Apple 晶片版。
        import xml.dom.minidom
        doc = xml.dom.minidom.parseString(package_macos_pkg.distribution("0.2.8", "amd64").encode("utf-8"))
        self.assertEqual(doc.getElementsByTagName("options")[0].getAttribute("hostArchitectures"), "x86_64,arm64")
        self.assertEqual(doc.getElementsByTagName("installation-check")[0].getAttribute("script"),
                         "checkIntelMac() && checkInstalledVersion()")
        script = doc.getElementsByTagName("script")[0].firstChild.data
        self.assertIn('system.sysctl("hw.optional.arm64") != 1', script)
        self.assertIn("function checkInstalledVersion()", script)
        arm = xml.dom.minidom.parseString(package_macos_pkg.distribution("0.2.8").encode("utf-8"))
        self.assertEqual(arm.getElementsByTagName("options")[0].getAttribute("hostArchitectures"), "arm64")
        self.assertNotIn("checkIntelMac", arm.toxml())

    def test_macos_pkg_refuses_downgrade_before_installing(self):
        # 已安裝較新的版本時，安裝程式在開始前就說明原因（postinstall 失敗只會顯示通用的「安裝失敗」）。
        # 比的是 CFBundleVersion，跟 App 的 Info.plist 用同一個公式。
        import xml.dom.minidom
        text = package_macos_pkg.distribution("0.2.0")
        xml.dom.minidom.parseString(text.encode("utf-8"))
        self.assertIn('<installation-check script="checkInstalledVersion()"/>', text)
        self.assertIn(f'"{macos_version.bundle_version("0.2.0")}"', text)
        self.assertIn("/Library/Input Methods/0c.app", text)
        self.assertIn("這個安裝檔是 0.2.0", text)
        self.assertIn('\\"$HOME/Library/Application Support/0c/bin/0c-update\\" rollback', text)
        self.assertIn("<title>靈犀注音 0.2.0</title>", text)

    def test_macos_pkg_pages_do_not_ask_upgraders_to_log_out(self):
        # #170：一般升級不必登出。#469 移除後重裝時，系統設定已加入，選單列仍可能缺項。
        self.assertIn("不必登出", package_macos_pkg.welcome("0.2.0"))
        self.assertIn("從舊版升級時不必登出", package_macos_pkg.conclusion())
        self.assertNotIn("登出再登入後全面生效", package_macos_pkg.conclusion())
        self.assertIn("登出目前帳號再重新登入", package_macos_pkg.conclusion())

    def test_macos_pkg_reinstall_missing_menu_item(self):
        note = next((line for line in package_macos_pkg.conclusion().splitlines() if "移除後重新安裝" in line), "")
        for text in ("系統設定", "靈犀注音", "選單列", "儲存工作", "登出再登入"):
            self.assertIn(text, note)
        self.assertNotIn("重新加入", note)

    def test_macos_zigen_packages_name_only_themselves(self):
        # #433 兩套可以裝在同一台：安裝檔的識別碼、檢查的 App、更新工具與說明都不能指到靈犀注音。
        import xml.dom.minidom
        from products import PRODUCTS
        zigen = PRODUCTS["zigen"]
        for arch in ("arm64", "amd64"):
            text = package_macos_pkg.distribution("0.1.0", arch, zigen)
            doc = xml.dom.minidom.parseString(text.encode("utf-8"))
            self.assertEqual({e.getAttribute("id") for e in doc.getElementsByTagName("pkg-ref")}, {"com.biggo.inputmethod.zigen.pkg"})
            self.assertIn('/Library/Input Methods/0c-zigen.app"', text)
            self.assertIn('/Library/Application Support/0c-zigen/bin/0c-zigen-update\\" rollback', text)
            self.assertNotIn("個人學習", text)
            self.assertNotIn("靈犀注音", text)
        pages = package_macos_pkg.welcome("0.1.0", zigen) + package_macos_pkg.conclusion(zigen)
        for word in ("靈犀注音", "/0c/", "右 Shift", "個人學習"):
            self.assertNotIn(word, pages)
        # 安裝只登記：說明設定程式會打開、在裡面加入哪些，以及碼表要自己匯入。
        for word in ("自動打開「靈犀字根設定」", "靈犀倉頡、靈犀速成、靈犀行列、靈犀大易、靈米或靈犀自訂碼表", "嘸蝦米碼表"):
            self.assertIn(word, pages)
        self.assertNotIn("自動打開", package_macos_pkg.conclusion())
        for product in PRODUCTS.values():
            info = plistlib.loads((packager.ROOT / "platforms/macos" / product.key / "Info.plist").read_bytes())
            self.assertEqual(package_macos_pkg.BUNDLES[product.id], info["CFBundleIdentifier"])
        self.assertEqual(package_macos.settings_launcher(zigen), "Contents/Helpers/0c-zigen-settings-launcher.app")

    def test_macos_zigen_pkg_opens_settings_only_after_a_first_double_click_install(self):
        from products import PRODUCTS
        self.assertNotIn("open-settings", package_macos_pkg.postinstall("0c-1.0.0-macos-arm64", "public-beta"))
        if os.geteuid() == 0:
            self.skipTest("以 root 執行時一律不開")
        name = "0c-zigen-1.0.0-macos-arm64"
        scripts, tools, home = self.root / "scripts", self.root / "tools", self.root / "home dir"
        app, stable = home / "Library/Input Methods/0c-zigen.app", home / "Library/Application Support/0c-zigen/bin/0c-zigen-update"
        log = self.root / "log"

        def tool(path, body):
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("#!/bin/sh\n" + body)
            path.chmod(0o755)

        def run(first=True, install=0, open_settings=0, session="Aqua", **env):
            shutil.rmtree(home, ignore_errors=True)
            log.write_text("")
            if not first:
                app.mkdir(parents=True)
            tool(stable, f'echo "$1" >> "{log}"; exit {open_settings}')
            tool(scripts / name / "0c-zigen-update", f'echo "$1" >> "{log}"; mkdir -p "{app}"; exit {install}')
            tool(tools / "launchctl", f'[ "$1" = managername ] && echo {session}')
            tool(scripts / "postinstall", package_macos_pkg.postinstall(name, "public-beta", PRODUCTS["zigen"]).removeprefix("#!/bin/sh\n"))
            done = subprocess.run([str(scripts / "postinstall")], env={"HOME": str(home), "PATH": f"{tools}:/usr/bin:/bin", **env})
            return done.returncode, log.read_text().split()

        self.assertEqual(run(), (0, ["install", "open-settings"]))
        self.assertEqual(run(open_settings=1), (0, ["install", "open-settings"]))  # 打不開不算安裝失敗
        self.assertEqual(run(first=False), (0, ["install"]))
        self.assertEqual(run(COMMAND_LINE_INSTALL="1"), (0, ["install"]))
        self.assertEqual(run(session="Background"), (0, ["install"]))
        self.assertEqual(run(install=3), (3, ["install"]))

    def test_macos_zigen_takes_only_its_own_settings_app_and_no_model(self):
        from products import PRODUCTS
        from types import SimpleNamespace
        contents = self.root / "0c-settings.app/Contents"
        (contents / "MacOS").mkdir(parents=True)
        (contents / "Info.plist").write_text("<plist/>")
        (contents / "MacOS/0c-settings").write_bytes(package_macos.MACHO_ARM64 + bytes(40))
        (self.root / "NOTICES.txt").write_text("授權文字")
        package_macos.check_settings(self.root)
        with self.assertRaisesRegex(ValueError, "找不到設定程式"):
            package_macos.check_settings(self.root, product=PRODUCTS["zigen"])
        with self.assertRaisesRegex(ValueError, "不附模型"):
            package_macos.build(SimpleNamespace(product="zigen", neural=self.root))

    def test_macos_bundle_version_increases_with_every_release(self):
        # 舊版一律寫 1；新版號必須都比 1 新，且依 semver 順序遞增，LaunchServices 才會選最新的 App（#77）。
        order = ["0.1.0-alpha.1", "0.1.0-beta.2", "0.1.0-dev.58", "0.1.0-dev.58.1", "0.1.0-dev.59", "0.1.0-rc.1",
                 "0.1.0", "0.1.1-dev.1", "0.2.0-dev.1", "1.0.0"]
        key = lambda v: tuple(int(x) for x in macos_version.bundle_version(v).split("."))
        self.assertEqual([key(v) for v in order], sorted(key(v) for v in order))
        self.assertGreater(key("0.1.0-dev.59"), (1,))
        self.assertEqual(macos_version.bundle_version("0.1.0-dev.59"), "100.1.3059000")
        self.assertEqual(macos_version.short_version("0.1.0-dev.59"), "0.1.0")
        for bad in ["dev", "0.1.0-foo.1", "0.1.0-dev.1000", "0.1.0-dev"]:
            with self.assertRaises(ValueError):
                macos_version.bundle_version(bad)

    def test_macos_signing_seals_nested_apps_before_the_outer_app(self):
        outer = self.root / "0c.app"
        files = ["Contents/MacOS/0c", "Contents/MacOS/0c-update", "Contents/MacOS/0c-mcp", "Contents/Resources/data/lexicon.bin",
                 "Contents/Helpers/0c-settings.app/Contents/MacOS/0c-settings",
                 "Contents/Helpers/0c-settings.app/Contents/Info.plist",
                 package_macos.settings_launcher() + "/Contents/MacOS/0c-settings-launcher",
                 package_macos.settings_launcher() + "/Contents/Info.plist"]
        for name in files:
            path = outer / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b"x")
        nested = outer / "Contents/Helpers/0c-settings.app"
        launcher = outer / package_macos.settings_launcher()
        machos = {outer / "Contents/MacOS/0c", outer / "Contents/MacOS/0c-update", outer / "Contents/MacOS/0c-mcp", nested / "Contents/MacOS/0c-settings",
                  launcher / "Contents/MacOS/0c-settings-launcher"}
        order = package_macos.signing_order(outer, lambda p: p in machos)
        self.assertEqual(order[-1], outer)
        self.assertEqual(set(order[-3:-1]), {nested, launcher})
        self.assertEqual(set(order[:-3]), machos)
        for app, exe in ((nested, "0c-settings"), (launcher, "0c-settings-launcher")):
            self.assertLess(order.index(app / "Contents/MacOS" / exe), order.index(app))
        self.assertNotIn(outer / "Contents/Resources/data/lexicon.bin", order)
        single = self.root / "0c-update"
        single.write_bytes(b"x")
        self.assertEqual(package_macos.signing_order(single, lambda p: True), [single])

    def test_macos_launcher_has_independent_identity_and_searchable_names(self):
        self.assertEqual(package_macos.settings_launcher(), "Contents/Helpers/0c-settings-launcher.app", "must use a standard nested-code location so stapling does not break the outer seal")
        info = plistlib.loads((packager.ROOT / "platforms/macos/SettingsLauncher/Info.plist").read_bytes())
        self.assertEqual(info["CFBundleIdentifier"], "com.biggo.0c.settings-launcher")
        self.assertNotEqual(info["CFBundleIdentifier"], build_settings_macos.info_plist("0.1.0-dev.55")["CFBundleIdentifier"])
        self.assertEqual(info["CFBundleExecutable"], "0c-settings-launcher")
        self.assertIn("靈犀注音", info["CFBundleDisplayName"])
        self.assertIn("0c", info["CFBundleDisplayName"])
        self.assertTrue(info["LSUIElement"])
        self.assertTrue(info["0cManagedSettingsLauncher"])
        self.assertEqual(info["LSMinimumSystemVersion"], "13.0")

    def test_macos_notarization_staples_and_assesses_the_launcher_and_outer_app(self):
        stage, temp = self.root / "stage", self.root / "notary"
        (stage / "0c.app" / package_macos.settings_launcher()).mkdir(parents=True)
        def run(args, **kwargs):
            if "submit" in args:
                return subprocess.CompletedProcess(args, 0, '{"id":"test-ticket","status":"Accepted"}', "")
            return subprocess.CompletedProcess(args, 0, "", "source=Notarized Developer ID")
        with patch.object(package_macos.subprocess, "run", side_effect=run) as mocked:
            package_macos.notarize(stage, temp, "test-profile")
        calls = [c.args[0] for c in mocked.call_args_list]
        for app in (stage / "0c.app" / package_macos.settings_launcher(), stage / "0c.app"):
            for action in ("staple", "validate"):
                self.assertIn(["xcrun", "stapler", action, str(app)], calls)
            self.assertIn(["spctl", "--assess", "--type", "execute", "-vv", str(app)], calls)
        self.assertIn(["codesign", "--verify", "--deep", "--strict", str(stage / "0c.app")], calls)

    def test_windows_binary_architecture_validation(self):
        import struct
        file = self.root / "fixture.exe"
        file.write_bytes(b"MZ" + b"\0" * 58 + struct.pack("<I", 64) + b"PE\0\0\x64\x86")
        package_windows.check_pe(file)
        file.write_bytes(file.read_bytes()[:-2] + b"\x4c\x01")
        with self.assertRaisesRegex(ValueError, "x64"):
            package_windows.check_pe(file)
        # 32 位元應用程式用的 x86/0c_tsf.dll（#112）要是 i686，不能誤放 x64 那份。
        package_windows.check_pe(file, "x86")
        file.write_bytes(file.read_bytes()[:-2] + b"\x64\x86")
        with self.assertRaisesRegex(ValueError, "x86"):
            package_windows.check_pe(file, "x86")
        self.assertEqual([package_windows.dll32(p) for p in PRODUCTS.values()], ["x86/0c_tsf.dll", "x86/0c-zigen_tsf.dll"])

    def test_windows_registration_fingerprint(self):
        # #294：release.json 的 tsf_registration 是 DLL 註冊內容加上有沒有 32 位元 DLL 的 SHA-256；相同時外殼更新不跳 UAC。
        import hashlib
        spec = "0c-tsf-registration 1\nclsid {138C35D0-7F08-4CEF-BA90-C34C16301528} 靈犀注音\n"
        with_x86 = package_windows.registration_fingerprint(spec, True)
        self.assertEqual(with_x86, hashlib.sha256((spec + "x86 x86/0c_tsf.dll\n").encode()).hexdigest())
        self.assertEqual(with_x86, package_windows.registration_fingerprint(spec, True))
        self.assertNotEqual(with_x86, package_windows.registration_fingerprint(spec, False))
        self.assertNotEqual(with_x86, package_windows.registration_fingerprint(spec + "category {X}\n", True))
        for bad in ("", "something else\n", spec.rstrip("\n")):
            with self.assertRaisesRegex(ValueError, "註冊內容"):
                package_windows.registration_fingerprint(bad, True)
        self.assertIn("ZcRegistrationSpec", (packager.ROOT / "platforms/windows/tsf/src/lib.rs").read_text(encoding="utf-8"))

    def test_windows_zhuyin_registration_is_unchanged_since_0_9_7(self):
        # 0.9.7 正式套件的 tsf_registration。變了，已安裝的電腦更新時就要系統管理員權限（#433：加倉頡、速成時差點變）。
        # 前幾行由 register.rs 的 registration_spec_lists_everything_registered 核對與 DLL 相同。
        spec = """0c-tsf-registration 1
clsid {138C35D0-7F08-4CEF-BA90-C34C16301528} 靈犀注音
inproc64 tsf\\0c_tsf.dll Apartment
inproc32-if-present tsf\\x86\\0c_tsf.dll Apartment
profile 0x0404 {EF62F743-9855-4C94-A658-1F0F98B7B840} 靈犀注音
icon tsf\\0c_tsf.dll 0
category {34745C63-B2F0-4784-8B67-5E12C8701A31}
category {13A016DF-560B-46CD-947A-4C3AF1E0E35D}
category {25504FB4-7BAB-4BC1-9C69-CF81890F0EF5}
category {49D2F9CF-1F5E-11D7-A6D3-00065B84435C}
category {364215D9-75BC-11D7-A6EF-00065B84435C}
category {046B8C80-1647-40F7-9B21-B93B81AABC1B}
"""
        self.assertEqual(package_windows.registration_fingerprint(spec, True), "191ba1d93869e35e0dcb5b9b18715825b1e08ff38764fde2aef6ec81f95ca33c")

    def test_windows_products_share_no_file_name(self):
        zhuyin, zigen = PRODUCTS["zhuyin"], PRODUCTS["zigen"]
        for name, what in package_windows.DESCRIPTIONS.items():
            self.assertEqual(package_windows.own(name), name)
            self.assertTrue(package_windows.own(name, zigen).startswith("0c-zigen"), name)
            info = package_windows.version_info(package_windows.own(name, zigen), "1.0.0", False, zigen)
            self.assertIn(("靈犀字根" + what).encode("utf-16-le"), info)
            self.assertNotIn("靈犀注音".encode("utf-16-le"), info)
        spec = "0c-tsf-registration 1\n"
        self.assertNotEqual(package_windows.registration_fingerprint(spec, True, zhuyin), package_windows.registration_fingerprint(spec, True, zigen))

    def test_windows_builds_every_native_source(self):
        # Windows 的引擎用另一份檔案清單，新增 .c 時容易漏掉，要到 Windows 上連結才會發現。
        listed = (packager.ROOT / "scripts/build_native_windows.cmd").read_text(encoding="utf-8")
        for path in (packager.ROOT / "internal/nativeipc").glob("*.c"):
            if path.name != "unix.c" and not path.name.startswith("vocab"):
                self.assertIn('"%IPC%\\' + path.name + '"', listed)

    def test_windows_neural_packaging(self):
        # copy_neural 會先讀取套件內的字典 manifest，worker 也要能在簽章前寫入版本資訊。
        source = (packager.ROOT / "scripts/package_windows.py").read_text(encoding="utf-8")
        self.assertLess(source.index('copy(data / filename, "data/" + filename)'), source.index("copy_neural(args.neural, stage)"))
        info = package_windows.version_info("0c-neural.exe", "0.2.19", False)
        self.assertIn("靈犀注音神經推論程式".encode("utf-16-le"), info)

    def test_windows_binaries_do_not_need_the_visual_cpp_redistributable(self):
        # #261：0.2.7／0.2.8 的 x64 0c_tsf.dll 與 0c-ui.exe 匯入 VCRUNTIME140.dll，沒裝 VC++ 可轉散發套件的電腦
        # regsvr32 載不了 DLL（exit status 3），安裝精靈在註冊那步失敗。UCRT（api-ms-win-crt-*）是 Windows 10 內建，可以。
        import struct

        def fake_pe(imports, delayed=(), pe32=False):
            # 一個 .idata 區段（RVA 0x1000、檔案位移 0x200）放匯入描述、延遲載入描述與 DLL 名稱。
            rva = 0x1000
            table, delay_table = 20 * (len(imports) + 1), 32 * (len(delayed) + 1)
            strings, names = b"", []
            for name in (*imports, *delayed):
                names.append(rva + table + delay_table + len(strings))
                strings += name.encode() + b"\0"
            section = b"".join(struct.pack("<5I", 0, 0, 0, n, 0) for n in names[:len(imports)]) + bytes(20)
            section += b"".join(struct.pack("<8I", 1, n, 0, 0, 0, 0, 0, 0) for n in names[len(imports):]) + bytes(32)
            section += strings
            magic, directories = (0x10B, 96) if pe32 else (0x20B, 112)
            optional = bytearray(directories + 16 * 8)
            struct.pack_into("<H", optional, 0, magic)
            struct.pack_into("<I", optional, directories - 4, 16)
            struct.pack_into("<II", optional, directories + 8, rva, table)
            if delayed:
                struct.pack_into("<II", optional, directories + 13 * 8, rva + table, delay_table)
            coff = struct.pack("<HHIIIHH", 0x14C if pe32 else 0x8664, 1, 0, 0, 0, len(optional), 0x2022)
            header = struct.pack("<8sIIIIIIHHI", b".idata", len(section), rva, len(section), 0x200, 0, 0, 0, 0, 0)
            return (b"MZ" + bytes(58) + struct.pack("<I", 64) + b"PE\0\0" + coff + bytes(optional) + header).ljust(0x200, b"\0") + section

        file = self.root / "0c_tsf.dll"
        dynamic = ("KERNEL32.dll", "msctf.dll", "VCRUNTIME140.dll", "api-ms-win-crt-runtime-l1-1-0.dll")
        file.write_bytes(fake_pe(dynamic))
        self.assertEqual(package_windows.pe_imports(file), list(dynamic))
        with self.assertRaisesRegex(ValueError, "VCRUNTIME140.dll"):
            package_windows.check_static_crt(file)
        for imports, delayed, pe32 in ((("kernel32.dll",), ("MSVCP140.dll",), False),
                                       (("kernel32.dll", "vcruntime140_1.dll"), (), False),
                                       (("KERNEL32.dll", "VCRUNTIME140.dll"), (), True)):
            file.write_bytes(fake_pe(imports, delayed, pe32))
            self.assertEqual(package_windows.pe_imports(file), [*imports, *delayed])
            with self.assertRaisesRegex(ValueError, "Visual C\\+\\+"):
                package_windows.check_static_crt(file)
        static = ("kernel32.dll", "ole32.dll", "msctf.dll", "api-ms-win-crt-heap-l1-1-0.dll", "ucrtbase.dll")
        for pe32 in (False, True):
            file.write_bytes(fake_pe(static, ("oleacc.dll",), pe32))
            package_windows.check_static_crt(file)
        file.write_bytes(fake_pe(()))  # Go 程式只匯入 kernel32；沒有匯入也不算錯
        self.assertEqual(package_windows.pe_imports(file), [])
        file.write_bytes(b"MZ" + bytes(80))
        with self.assertRaisesRegex(ValueError, "PE"):
            package_windows.pe_imports(file)
        # 靜態連結寫在 Cargo 設定裡（每個 MSVC target，含 cargo test、驗收腳本自己的建置），不靠打包腳本的環境變數。
        import tomllib
        config = tomllib.loads((package_windows.PLATFORM / ".cargo/config.toml").read_text(encoding="utf-8"))
        flags = config["target"]['cfg(all(windows, target_env = "msvc"))']["rustflags"]
        self.assertIn("target-feature=+crt-static", " ".join(flags))

    def test_windows_version_info_resource(self):
        import struct
        def parse(data, offset=0):
            length, value_length, kind = struct.unpack_from("<HHH", data, offset)
            end = data.index(b"\0\0", offset + 6)
            while (end - offset - 6) % 2:
                end = data.index(b"\0\0", end + 1)
            key = data[offset + 6:end].decode("utf-16-le")
            cursor = (end + 2 + 3) & ~3
            size = value_length * 2 if kind == 1 else value_length
            value = data[cursor:cursor + size]
            cursor = (cursor + size + 3) & ~3
            children = []
            while cursor < offset + length:
                child, cursor = parse(data, cursor)
                children.append(child)
            return (key, kind, value, children), (offset + length + 3) & ~3

        data = package_windows.version_info("0c_tsf.dll", "0.1.0-dev.37", dll=True)
        (key, _, fixed, children), end = parse(data)
        self.assertEqual((key, end), ("VS_VERSION_INFO", len(data)))
        fields = struct.unpack("<13I", fixed)
        self.assertEqual(fields[0], 0xFEEF04BD)
        self.assertEqual(fields[2:4], (0 << 16 | 1, 0 << 16 | 0))   # 0.1.0.0
        self.assertEqual(fields[9], 2)                              # VFT_DLL
        (string_info, _, _, [table]), (var_info, _, _, [translation]) = children
        self.assertEqual((string_info, table[0], var_info), ("StringFileInfo", "040404B0", "VarFileInfo"))
        strings = {k: v.decode("utf-16-le").rstrip("\0") for k, kind, v, _ in table[3] if kind == 1}
        self.assertEqual(strings["CompanyName"], "FUNMULA PTE. LTD.")
        self.assertEqual(strings["FileVersion"], "0.1.0-dev.37")
        self.assertEqual(strings["OriginalFilename"], "0c_tsf.dll")
        self.assertEqual((strings["FileDescription"], strings["ProductName"]), ("靈犀注音輸入法（TSF 文字服務）", "靈犀注音（0c）"))
        self.assertEqual(translation[2], struct.pack("<HH", 0x0404, 1200))
        exe = struct.unpack("<13I", parse(package_windows.version_info("0c-update.exe", "1.2.3", dll=False))[0][2])
        self.assertEqual((exe[2], exe[3], exe[9]), (1 << 16 | 2, 3 << 16 | 0, 1))

    def test_authenticode_leaf_signer_ignores_timestamp_chain(self):
        output = """Signing Certificate Chain:
    Issued to: Microsoft Identity Verification Root Certificate Authority 2020
        Issued to: Microsoft ID Verified Code Signing PCA 2021
            Issued to: Microsoft ID Verified CS AOC CA 03
                Issued to: FUNMULA PTE. LTD.
The signature is timestamped: Fri Oct 02 00:19:52 2026
Timestamp Verified by:
    Issued to: Microsoft Identity Verification Root Certificate Authority 2020
        Issued to: Microsoft Public RSA Timestamping CA 2020
            Issued to: Microsoft Public RSA Time Stamping Authority
Successfully verified: 0c-update.exe
"""
        self.assertEqual(package_windows.leaf_signer(output), "FUNMULA PTE. LTD.")
        self.assertIsNone(package_windows.leaf_signer("SignTool Error: No signature found."))

    def test_setup_release_labels(self):
        label = package_windows_installer.installer_label
        self.assertEqual(label("0.2.20", "public-beta"), "公開測試版")
        self.assertEqual(label("1.0.0-pre1", "public-beta"), "公開測試版")
        self.assertEqual(label("1.0.0", "internal-preview"), "內部預覽版")
        for version in ("1.0.0", "1.0.1", "2.0.0"):
            self.assertEqual(label(version, "public-beta"), "")

    def test_setup_rejects_tampered_or_extra_payload_before_bootstrap(self):
        import hashlib
        import zipfile
        names = ('0c-update.exe', '0c-server.exe', '0c-ui.exe', '0c_tsf.dll', 'x86/0c_tsf.dll', 'TERMS.md', 'LICENSE', 'legal/README.md', 'THIRD_PARTY_NOTICES.txt',
                 'data/manifest.json', 'data/lexicon.bin', 'data/lm.bin', 'data/NOTICE.txt', 'data/report.txt')
        payload = {name: name.encode() for name in names}
        release = {'schema': 1, 'product': '0c', 'version': '0.1.0', 'channel': 'internal-preview',
                   'os': 'windows', 'arch': 'amd64',
                   'files': {name: hashlib.sha256(data).hexdigest() for name, data in payload.items()}}
        archive = self.root / 'windows.zip'
        def save():
            with zipfile.ZipFile(archive, 'w') as package:
                package.writestr('bundle/release.json', json.dumps(release))
                for name, data in payload.items():
                    package.writestr('bundle/' + name, data)
        save()
        _, product, updater, terms = package_windows_installer.read_bundle(archive)
        self.assertEqual(product.id, '0c')
        self.assertEqual(updater, payload['0c-update.exe'])
        self.assertEqual(terms, 'TERMS.md')
        # 條款頁不論在哪個系統打包、原檔用哪種換行，都是一行一個 CRLF
        for text in ('條款\n\n內容\n', '條款\r\n\r\n內容\r\n'):
            self.assertEqual(package_windows_installer.terms_page(text), '\ufeff條款\r\n\r\n內容\r\n'.encode())
        payload['0c-update.exe'] = b'tampered'
        save()
        with self.assertRaisesRegex(ValueError, '雜湊'):
            package_windows_installer.read_bundle(archive)
        payload['0c-update.exe'] = b'0c-update.exe'
        payload['unexpected.dll'] = b'extra'
        save()
        with self.assertRaisesRegex(ValueError, '未列出'):
            package_windows_installer.read_bundle(archive)
        del payload['unexpected.dll']
        # 沒有 32 位元 DLL 的套件做不出能給 32 位元應用程式用的安裝精靈（#112）。
        saved = payload.pop('x86/0c_tsf.dll'), release['files'].pop('x86/0c_tsf.dll')
        save()
        with self.assertRaisesRegex(ValueError, '缺少必要檔案'):
            package_windows_installer.read_bundle(archive)
        payload['x86/0c_tsf.dll'], release['files']['x86/0c_tsf.dll'] = saved
        for name in ('TERMS.md', 'LICENSE', 'legal/README.md'):
            with self.subTest(missing=name):
                saved = payload.pop(name), release['files'].pop(name)
                save()
                with self.assertRaisesRegex(ValueError, '缺少必要檔案'):
                    package_windows_installer.read_bundle(archive)
                payload[name], release['files'][name] = saved
        # 內容是靈犀注音、product 寫成靈犀字根的套件不收。
        release['product'] = '0c-zigen'
        save()
        with self.assertRaisesRegex(ValueError, '缺少必要檔案'):
            package_windows_installer.read_bundle(archive)

    def test_bundle_keeps_license_texts_and_terms_together(self):
        stage = self.root / "licensed-bundle"
        packager.copy_licenses(stage)
        for source, destination in packager.LICENSE_FILES.items():
            self.assertEqual((stage / destination).read_bytes(), (packager.ROOT / source).read_bytes())
        self.assertIn("GNU AFFERO GENERAL PUBLIC LICENSE", (stage / "LICENSE").read_text())
        self.assertIn("AGPL-3.0-only", (stage / "TERMS.md").read_text())

    def test_missing_license_stops_staging_before_any_copy(self):
        source = self.root / "license-source"
        source.mkdir()
        for name in packager.LICENSE_FILES:
            path = source / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("fixture license")
        for name in packager.LICENSE_FILES:
            with self.subTest(name=name):
                path = source / name
                path.unlink()
                stage = self.root / "incomplete-license-bundle"
                with patch.object(packager, "ROOT", source), self.assertRaises((ValueError, OSError)):
                    packager.copy_licenses(stage)
                self.assertFalse(stage.exists())
                path.write_text("fixture license")

    def test_notices_cover_shipped_go_and_bundled_headers(self):
        import collect_notices
        goroot = subprocess.run(["go", "env", "GOROOT"], capture_output=True, text=True).stdout.strip()
        if collect_notices.go_license(goroot) is None:
            self.skipTest(f"GOROOT {goroot} 沒有 LICENSE（例如 Debian 的 golang-go）")
        text = collect_notices.collect("linux-amd64")
        self.assertIn("Go 工具鏈與標準函式庫", text)
        self.assertIn("nlohmann/json", text)
        self.assertIn("TERMS.md", text)
        self.assertIn("LICENSE", text)
        self.assertIn("legal/README.md", text)
        self.assertIn("OpenCC ver.1.4.2", text)  # 輸出簡體字的字典編在 0c-server 裡（#118）
        self.assertIn("Apache License", text)

    def test_versions_match_updater_constraints(self):
        for version in ("0.1.0", "1.2.3-beta.1", "1.0.0-rc.10"):
            self.assertTrue(packager.valid_version(version))
        for version in ("01.2.3", "1.0.0-01", "../escape", "1.0.0-", "1.0.0-beta..1"):
            self.assertFalse(packager.valid_version(version))

    CHANGELOG = """# 更新紀錄

## 未發布

- 還沒上架的內容不進官網。

## 0.1.0-dev.39（2026-10-03，public-beta）

### 公開摘要

- 新功能一句話，見[說明](https://0c.biggo.com/help/)。
- 第二項跨行
  接續。

### 開發紀錄

- `internal/path` 這類內部細節不出現在官網。

## 0.1.0-dev.38（2026-10-02，public-beta）

### 公開摘要

- 上一版。
"""
    BASE = "https://s3.biggo.com/0c-releases/releases/0.1.0-dev.39/"

    def site_feed(self, withdrawn=None):
        assets = [("linux", "amd64", "0c-0.1.0-dev.39-linux-amd64.tar.gz", 30), ("windows", "amd64", "0c-0.1.0-dev.39-windows-amd64.zip", 20),
                  ("darwin", "arm64", "0c-0.1.0-dev.39-macos-arm64.tar.gz", 10)]
        return {"version": "0.1.0-dev.39", "channel": "public-beta", "withdrawn": withdrawn,
                "assets": [{"os": o, "arch": a, "url": self.BASE + n, "sha256": n[-8:] * 8, "size": z} for o, a, n, z in assets]}

    def site_uploads(self, feed):
        uploads = [(a["url"].rsplit("/", 1)[1], a["url"], a["sha256"], a["size"]) for a in feed["assets"]]
        for name in ("0c-0.1.0-dev.39-windows-amd64-setup.exe", "0c-0.1.0-dev.39-macos-arm64.pkg"):
            uploads.append((name, self.BASE + name, "e" * 64, 5))
        return uploads

    def test_changelog_public_summary(self):
        entries = site_manifest.parse_changelog(self.CHANGELOG)
        self.assertEqual([e["version"] for e in entries], ["0.1.0-dev.39", "0.1.0-dev.38"])
        self.assertEqual(entries[0], {"version": "0.1.0-dev.39", "date": "2026-10-03", "stage": "public-beta",
                                      "items": ["新功能一句話，見[說明](https://0c.biggo.com/help/)。", "第二項跨行接續。"]})
        for bad in (self.CHANGELOG.replace("### 公開摘要\n\n- 上一版。\n", ""),  # 已上架版本缺公開摘要
                    self.CHANGELOG.replace("（2026-10-02，public-beta）", "(2026-10-02, public-beta)"),  # 標題格式
                    self.CHANGELOG.replace("https://0c.biggo.com/help/", "http://0c.biggo.com/help/"),
                    self.CHANGELOG.replace("新功能一句話", "**新功能**一句話"),
                    self.CHANGELOG.replace("- 上一版。", "上一版。")):
            with self.assertRaises(ValueError):
                site_manifest.parse_changelog(bad)
        preview = self.CHANGELOG.replace("（2026-10-03，public-beta）", "（2026-10-03，internal-preview）")
        self.assertEqual([e["version"] for e in site_manifest.parse_changelog(preview)], ["0.1.0-dev.38"])

    def test_stable_release_keeps_existing_update_channel(self):
        name = "0c-1.0.0-linux-amd64.tar.gz"
        url = "https://example.org/releases/1.0.0/" + name
        asset = {"os": "linux", "arch": "amd64", "url": url, "sha256": "a" * 64, "size": 30}
        feed = {"version": "1.0.0", "channel": "public-beta", "assets": [asset]}
        uploads = [(name, url, asset["sha256"], asset["size"])]
        changelog = site_manifest.parse_changelog(self.CHANGELOG.replace("0.1.0-dev.39", "1.0.0"))
        with self.assertRaisesRegex(ValueError, "stable"):
            site_manifest.build(feed, uploads, changelog, "t")
        changelog[0]["stage"] = "stable"
        site = site_manifest.build(feed, uploads, changelog, "t")
        self.assertEqual(site["channel"], "public-beta")
        self.assertEqual([e["stage"] for e in site["changelog"]], ["stable", "public-beta"])

    def test_site_manifest_matches_signed_feed(self):
        feed = self.site_feed()
        changelog = site_manifest.parse_changelog(self.CHANGELOG)
        site = site_manifest.build(feed, self.site_uploads(feed), changelog, "2026-10-03T08:00:00Z")
        self.assertEqual((site["schema"], site["version"], site["withdrawn"], site["changelog"]), (1, "0.1.0-dev.39", None, changelog))
        self.assertEqual(list(site["platforms"]), ["windows-amd64", "linux-amd64", "macos-arm64"])
        self.assertEqual(site["platforms"]["linux-amd64"], {"installer": {"url": feed["assets"][0]["url"], "size": 30, "sha256": feed["assets"][0]["sha256"]}})
        self.assertTrue(site["platforms"]["windows-amd64"]["installer"]["url"].endswith("-setup.exe"))
        self.assertTrue(site["platforms"]["macos-arm64"]["installer"]["url"].endswith(".pkg"))
        uploads = self.site_uploads(feed)
        uploads[1] = (uploads[1][0], uploads[1][1], "0" * 64, uploads[1][3])  # ZIP 與已簽章索引不符
        with self.assertRaises(ValueError):
            site_manifest.build(feed, uploads, changelog, "t")
        with self.assertRaises(ValueError):  # Windows 沒有 setup.exe
            site_manifest.build(feed, self.site_uploads(feed)[:3] + self.site_uploads(feed)[4:], changelog, "t")
        with self.assertRaises(ValueError):  # CHANGELOG 最新的已上架版本不是索引版本
            site_manifest.build(feed, self.site_uploads(feed), changelog[1:], "t")

    def test_site_manifest_lists_intel_mac_after_apple_silicon(self):
        feed = self.site_feed()
        feed["assets"].append({"os": "darwin", "arch": "amd64", "url": self.BASE + "0c-0.1.0-dev.39-macos-amd64.tar.gz",
                               "sha256": "c" * 64, "size": 11})
        uploads = self.site_uploads(feed) + [("0c-0.1.0-dev.39-macos-amd64.pkg", self.BASE + "0c-0.1.0-dev.39-macos-amd64.pkg", "d" * 64, 12)]
        site = site_manifest.build(feed, uploads, site_manifest.parse_changelog(self.CHANGELOG), "t")
        self.assertEqual(list(site["platforms"]), ["windows-amd64", "linux-amd64", "macos-arm64", "macos-amd64"])
        self.assertEqual(site["platforms"]["macos-amd64"], {
            "installer": {"url": self.BASE + "0c-0.1.0-dev.39-macos-amd64.pkg", "size": 12, "sha256": "d" * 64},
            "archive": {"url": self.BASE + "0c-0.1.0-dev.39-macos-amd64.tar.gz", "size": 11, "sha256": "c" * 64}})
        with self.assertRaisesRegex(ValueError, "macos-amd64"):  # Intel 版沒有 pkg
            site_manifest.build(feed, uploads[:-1], site_manifest.parse_changelog(self.CHANGELOG), "t")

    def test_site_linux_arm64_is_a_separate_installer_and_optional_in_history(self):
        feed = self.site_feed()
        arm = {"os": "linux", "arch": "arm64", "url": self.BASE + "0c-0.1.0-dev.39-linux-arm64.tar.gz",
               "sha256": "a" * 64, "size": 45}
        feed["assets"].append(arm)
        uploads = self.site_uploads(feed)
        log = site_manifest.parse_changelog(self.CHANGELOG)
        old = {"version": "0.1.0-dev.38", "platforms": self.old_platforms()}
        site = site_manifest.build(feed, uploads, log, "t", history=old)
        self.assertEqual(list(site["platforms"]), ["windows-amd64", "linux-amd64", "linux-arm64", "macos-arm64"])
        self.assertEqual(site["platforms"]["linux-arm64"], {"installer": {k: arm[k] for k in ("url", "size", "sha256")}})
        self.assertEqual(site["changelog"][1]["platforms"], old["platforms"])
        arm["url"] = feed["assets"][0]["url"]
        with self.assertRaisesRegex(ValueError, "linux-arm64"):
            site_manifest.build(feed, uploads, log, "t")

    def test_site_manifest_withdrawn(self):
        feed = self.site_feed(withdrawn=["0.1.0-dev.39"])
        changelog = site_manifest.parse_changelog(self.CHANGELOG)
        with self.assertRaises(ValueError):
            site_manifest.build(feed, self.site_uploads(feed), changelog, "t")
        site = site_manifest.build(feed, self.site_uploads(feed), changelog, "t", "此版有問題，請暫停下載。")
        self.assertEqual(site["withdrawn"], {"reason": "此版有問題，請暫停下載。"})
        with self.assertRaises(ValueError):  # 沒有撤回卻填理由
            site_manifest.build(self.site_feed(), self.site_uploads(feed), changelog, "t", "理由")

    def old_platforms(self, version="0.1.0-dev.38", mac_installer=True):
        base = f"https://s3.biggo.com/0c-releases/releases/{version}/0c-{version}"
        f = lambda suffix, size: {"url": base + suffix, "size": size, "sha256": "a" * 64}
        mac = {"archive": f("-macos-arm64.tar.gz", 7)}
        if mac_installer:
            mac["installer"] = f("-macos-arm64.pkg", 8)
        return {"windows-amd64": {"installer": f("-windows-amd64-setup.exe", 9), "archive": f("-windows-amd64.zip", 6)},
                "linux-amd64": {"installer": f("-linux-amd64.tar.gz", 5)}, "macos-arm64": mac}

    def test_site_manifest_carries_past_downloads(self):
        # #81：舊版的下載資料從線上清單帶下來；上一版取線上清單最上層；目前版本不附。
        feed = self.site_feed()
        changelog = site_manifest.parse_changelog(self.CHANGELOG)
        history = {"version": "0.1.0-dev.38", "withdrawn": None, "platforms": self.old_platforms(),
                   "changelog": [{"version": "0.1.0-dev.38", "items": ["上一版。"]}]}
        site = site_manifest.build(feed, self.site_uploads(feed), changelog, "t", history=history)
        self.assertNotIn("platforms", site["changelog"][0])
        self.assertEqual(site["changelog"][1]["platforms"], self.old_platforms())
        self.assertEqual(list(site["changelog"][1]["platforms"]), ["windows-amd64", "linux-amd64", "macos-arm64"])
        # 之後的版本：已在 changelog 裡的資料原樣保留，即使它已不是線上清單的最上層。
        later = {"version": "0.1.0-dev.39", "platforms": site["platforms"], "changelog": site["changelog"]}
        again = site_manifest.build(feed, self.site_uploads(feed), changelog, "t", history=later)
        self.assertEqual(again["changelog"][1]["platforms"], self.old_platforms())
        # 沒有線上清單時與以前相同：各版只有說明。
        plain = site_manifest.build(feed, self.site_uploads(feed), changelog, "t")
        self.assertEqual(plain["changelog"], changelog)
        # backfill 只補線上清單沒有的版本；只有 archive 的平台照列。
        filled = site_manifest.build(feed, self.site_uploads(feed), changelog, "t",
                                     backfill={"0.1.0-dev.38": self.old_platforms(mac_installer=False)})
        self.assertEqual(filled["changelog"][1]["platforms"]["macos-arm64"], {"archive": self.old_platforms()["macos-arm64"]["archive"]})
        self.assertEqual(site_manifest.build(feed, self.site_uploads(feed), changelog, "t", history=history,
                                             backfill={"0.1.0-dev.38": {}})["changelog"][1]["platforms"], self.old_platforms())

    def test_site_manifest_drops_withdrawn_past_downloads(self):
        feed = self.site_feed(withdrawn=["0.1.0-dev.38"])
        changelog = site_manifest.parse_changelog(self.CHANGELOG)
        history = {"version": "0.1.0-dev.38", "platforms": self.old_platforms(), "changelog": []}
        site = site_manifest.build(feed, self.site_uploads(feed), changelog, "t", history=history)
        self.assertNotIn("platforms", site["changelog"][1])
        self.assertEqual(site["changelog"][1]["items"], ["上一版。"])  # 說明照常保留

    def test_site_manifest_rejects_bad_past_downloads(self):
        feed = self.site_feed()
        changelog = site_manifest.parse_changelog(self.CHANGELOG)
        def bad(edit):
            platforms = self.old_platforms()
            edit(platforms)
            with self.assertRaises(ValueError):
                site_manifest.build(feed, self.site_uploads(feed), changelog, "t", backfill={"0.1.0-dev.38": platforms})
        bad(lambda p: p["linux-amd64"]["installer"].update(url=p["linux-amd64"]["installer"]["url"].replace("dev.38", "dev.37")))
        bad(lambda p: p["linux-amd64"]["installer"].update(url=p["linux-amd64"]["installer"]["url"].replace("https", "http")))
        bad(lambda p: p["windows-amd64"].update(installer=p["windows-amd64"]["archive"]))  # 角色與檔名不符
        bad(lambda p: p["linux-amd64"]["installer"].update(size=0))
        bad(lambda p: p["linux-amd64"]["installer"].update(size=True))
        bad(lambda p: p["linux-amd64"]["installer"].update(sha256="A" * 64))
        bad(lambda p: p.update({"freebsd-amd64": p["linux-amd64"]}))
        bad(lambda p: p.update({"linux-amd64": {}}))
        bad(lambda p: p["linux-amd64"].update(extra=p["linux-amd64"]["installer"]))

    def test_repository_changelog_has_public_summaries(self):
        entries = site_manifest.parse_changelog((Path(__file__).resolve().parents[1] / "CHANGELOG.md").read_text(encoding="utf-8"))
        self.assertIn("0.1.0-dev.18", [e["version"] for e in entries])
        self.assertNotIn("0.1.0-dev.17", [e["version"] for e in entries])

    def test_unreleased_public_summary(self):
        text = self.CHANGELOG.replace("- 還沒上架的內容不進官網。", "### 公開摘要\n\n- 下一版的一項\n  接續。\n- Windows：第二項。\n\n### 開發紀錄\n\n- 內部細節。")
        self.assertEqual(site_manifest.unreleased_summary(text), ["下一版的一項接續。", "Windows：第二項。"])
        self.assertEqual(site_manifest.unreleased_summary(self.CHANGELOG), [])  # 沒有「### 公開摘要」小節
        self.assertEqual([e["version"] for e in site_manifest.parse_changelog(text)], ["0.1.0-dev.39", "0.1.0-dev.38"])

    def test_notes_lint_blocks_unknown_platform_prefixes(self):
        # 設定程式更新頁依平台前綴分組（#410）；規則在 Go（internal/releasenotes），這裡經 0c-release notes-lint 用同一份。
        good = [{"version": "0.2.19", "items": ["更新頁會列出新版的內容。", "Windows：工作列圖示換了。", "Linux（IBus）：候選窗不再閃。",
                                                "Windows、macOS：候選字再大一級，見[說明](https://0c.biggo.com/guide/settings/)。"]},
                {"version": "0.1.0-dev.39", "items": ["macOS 提供雙擊安裝的 .pkg：依畫面安裝即可。"]}]  # 0.2.19 以前已發布的不檢查
        site_manifest.lint_notes(good)
        for item in ("Linux 發行版套件：不再需要 python3。", "Intel Mac：快了一倍。", "Windows 11：工作列圖示換了。", "GNOME：平板模式不再卡。"):
            with self.assertRaises(ValueError, msg=item) as caught:
                site_manifest.lint_notes(good + [{"version": "未發布", "items": [item]}])
            self.assertIn(item, str(caught.exception))
            self.assertIn("未發布", str(caught.exception))
        with self.assertRaises(ValueError):
            site_manifest.lint_notes([{"version": "0.2.19", "items": ["字" * 601]}])  # 超過設定程式每項顯示的上限

    def test_repository_changelog_passes_notes_lint(self):
        for name in ("CHANGELOG.md", "CHANGELOG-zigen.md"):
            with self.subTest(name):
                text = (Path(__file__).resolve().parents[1] / name).read_text(encoding="utf-8")
                entries = site_manifest.parse_changelog(text)
                items = site_manifest.unreleased_summary(text)
                for item in items:
                    site_manifest.check_item("未發布", item)  # 等改成版號才擋，就來不及在建置前改
                site_manifest.lint_notes(entries + [{"version": "未發布", "items": items}])

    def test_release_docs_are_explicit_and_copied_without_rewriting(self):
        with self.assertRaisesRegex(ValueError, "--release-docs"):
            packager.check_release_docs(None)
        external = self.root / "external-docs"
        external.mkdir()
        stage = self.root / "documented-package"
        stage.mkdir()
        for name in packager.RELEASE_DOC_FILES:
            (external / name).write_bytes(("# " + name + "\r\nExternal package instructions.\r\n").encode())
        packager.copy_release_docs(external, stage)
        for name in packager.RELEASE_DOC_FILES:
            self.assertEqual((external / name).read_bytes(), (stage / name).read_bytes())
        for name in packager.RELEASE_DOC_FILES:
            with self.subTest(name=name):
                original = (external / name).read_bytes()
                (external / name).write_text("   ")
                with self.assertRaisesRegex(ValueError, "不可為空"):
                    packager.check_release_docs(external)
                (external / name).unlink()
                with self.assertRaises((ValueError, OSError)):
                    packager.check_release_docs(external)
                (external / name).write_bytes(original)

    def test_all_platforms_require_external_docs_before_building(self):
        from types import SimpleNamespace
        data, _, _, _ = self.write_paired_data(self.root / "external-docs-gate", public=True)
        out = self.root / "output"
        args = SimpleNamespace(product="zhuyin", version="0.2.0", preview=False, data=data, out=out, release_docs=None, arch="arm64")
        for module, system, machine in ((packager, "linux", "x86_64"),
                                         (package_windows, "win32", "AMD64"),
                                         (package_macos, "darwin", "arm64")):
            with self.subTest(platform=system), patch.object(module.sys, "platform", system), \
                    patch.object(module.platform, "machine", return_value=machine), \
                    patch.object(subprocess, "run") as run, patch.object(subprocess, "check_output") as output:
                with self.assertRaisesRegex(ValueError, "--release-docs"):
                    module.build(args)
                run.assert_not_called()
                output.assert_not_called()
                self.assertFalse(out.exists())

    def test_update_feed_preserves_hashes_and_rejects_mixed_versions(self):
        import zipfile
        def archive(version, os_name):
            file = self.root / (os_name + ".zip")
            release = {"schema": 1, "product": "0c", "version": version,
                       "channel": "internal-preview", "os": os_name, "arch": "amd64"}
            with zipfile.ZipFile(file, "w") as package:
                package.writestr("bundle/release.json", json.dumps(release))
            return file
        windows = archive("0.1.0", "windows")
        linux = archive("0.1.0", "linux")
        assets = [(windows, "https://example.org/windows.zip"), (linux, "https://example.org/linux.tar.gz")]
        feed = release_feed.make_feed(assets)
        self.assertEqual(feed["assets"][0]["sha256"], installer.digest(windows))
        self.assertEqual(feed["assets"][1]["size"], linux.stat().st_size)
        archive("0.2.0", "linux")
        with self.assertRaisesRegex(ValueError, "版本"):
            release_feed.make_feed(assets)
        with self.assertRaisesRegex(ValueError, "重複"):
            release_feed.make_feed([assets[0], assets[0]])
        with self.assertRaisesRegex(ValueError, "HTTPS"):
            release_feed.make_feed([(windows, "http://example.org/windows.zip")])

    def test_public_data_rejects_incomplete_or_private_provenance(self):
        data, _, baseline, _ = self.write_paired_data(self.root / "data-gate", public=True)
        cases = []
        for value in (None, {}, {"Public": False}, {"Public": 1}, {"Public": "true"}):
            cases.append(("options", value))
        for value in (None, [], {}, [None]):
            cases.append(("sources", value))
        for value in (None, False, 0, 1, "yes", "true"):
            cases.append(("Distributable", value))
        for field in ("ID", "Name", "URL", "Version", "License", "Attribution"):
            for value in (None, "", "-", " unknown ", "未定", 123, "line\nbreak"):
                cases.append((field, value))
        cases += [("License", "私有"), ("ID", packager.PRIVATE_RESEARCH_SOURCE),
                  ("ID", "../fixture"), ("research_news_mix", {}),
                  ("sources", baseline["sources"] * 2)]
        for field, value in cases:
            with self.subTest(field=field, value=value):
                manifest = json.loads(json.dumps(baseline))
                target = manifest if field in ("options", "sources", "research_news_mix") else manifest["sources"][0]
                if value is None:
                    target.pop(field, None)
                else:
                    target[field] = value
                (data / "manifest.json").write_bytes(packager.json_bytes(manifest))
                before = self.data_snapshot(data)
                with self.assertRaises(ValueError):
                    packager.prepare_shipped_data(data)
                self.assertEqual(self.data_snapshot(data), before)
        (data / "manifest.json").write_bytes(packager.json_bytes(baseline))
        (data / "lm.bin").write_bytes(b"tampered")
        for public in (False, True):
            with self.assertRaisesRegex(ValueError, "雜湊"):
                packager.check_data(data, public)

    def test_public_notice_requires_matching_sources_metadata_and_license_statements(self):
        data, _, manifest, _ = self.write_paired_data(self.root / "notice-gate", public=True)
        notice = (data / "NOTICE.txt").read_text(encoding="utf-8")
        cases = ["", "資料包\n", notice + notice, notice.replace("（fixture）", "（other）"),
                 notice.replace("測試詞條", "other"), notice.replace("授權：MIT", "授權：私有"),
                 notice.replace("版本：1.0", "版本：2.0"), notice.replace("https://example.org/fixture", "other"),
                 notice.replace("姓名標示：Fixture authors", "姓名標示：other"),
                 notice[:notice.index("Permission")], notice + "研究來源：{}\n"]
        for broken in cases:
            with self.subTest(notice=broken):
                (data / "NOTICE.txt").write_text(broken, encoding="utf-8")
                before = self.data_snapshot(data)
                with self.assertRaises(ValueError):
                    packager.prepare_shipped_data(data)
                self.assertEqual(self.data_snapshot(data), before)
        (data / "NOTICE.txt").write_bytes(notice.replace("\n", "\r\n").encode())
        packager.check_data(data, True)

    def test_removing_legacy_source_markers_does_not_make_data_public(self):
        data, _, manifest, _ = self.write_paired_data(self.root / "stripped")
        # Reproduce old packaging: private sources and the nested marker disappear,
        # while the binary dictionary and mixed statistics remain untouched.
        manifest["sources"] = manifest["sources"][:1]
        del manifest["research_news_mix"]["source"]
        (data / "NOTICE.txt").write_text(self.source_notice(manifest["sources"]), encoding="utf-8")
        for public in (False, True):
            manifest["options"]["Public"] = public
            (data / "manifest.json").write_bytes(packager.json_bytes(manifest))
            before = self.data_snapshot(data)
            with self.assertRaisesRegex(ValueError, "重新編譯"):
                packager.prepare_shipped_data(data)
            self.assertEqual(self.data_snapshot(data), before)

    def test_all_platform_builds_reject_private_data_before_building(self):
        from types import SimpleNamespace
        data, _, manifest, _ = self.write_paired_data(self.root / "platform-gate", public=True)
        manifest["sources"][0]["Distributable"] = False
        (data / "manifest.json").write_bytes(packager.json_bytes(manifest))
        before = self.data_snapshot(data)
        out = self.root / "output"
        args = SimpleNamespace(product="zhuyin", version="0.2.0", preview=False, data=data, out=out, arch="arm64")
        for module, system, machine in ((packager, "linux", "x86_64"),
                                         (package_windows, "win32", "AMD64"),
                                         (package_macos, "darwin", "arm64")):
            with self.subTest(platform=system), patch.object(module.sys, "platform", system), \
                    patch.object(module.platform, "machine", return_value=machine), \
                    patch.object(subprocess, "run") as run, patch.object(subprocess, "check_output") as output:
                with self.assertRaisesRegex(ValueError, "不可散布"):
                    module.build(args)
                run.assert_not_called()
                output.assert_not_called()
                self.assertFalse(out.exists())
                self.assertEqual(self.data_snapshot(data), before)

    def test_prepare_neural_checks_the_worker_platform(self):
        # neural/ 的 worker 是平台的執行檔：格式與 CPU 架構不符（例如把 Linux 建的放進 Windows 套件）就拒絕。
        import prepare_neural
        elf = lambda machine: b"\x7fELF" + bytes(14) + machine.to_bytes(2, "little") + bytes(64)
        macho = lambda cpu: b"\xcf\xfa\xed\xfe" + cpu.to_bytes(4, "little") + bytes(64)
        pe = b"MZ" + bytes(0x3A) + (0x40).to_bytes(4, "little") + b"PE\0\0" + (0x8664).to_bytes(2, "little") + bytes(64)
        import hf_models
        tag = hf_models.SOURCE_TAG + hf_models.worker_source_sha().encode()
        samples = {name: body + tag for name, body in {
            "linux-amd64": elf(62), "linux-arm64": elf(183), "macos-arm64": macho(0x0100000C),
            "macos-amd64": macho(0x01000007), "windows-amd64": pe}.items()}
        with tempfile.TemporaryDirectory() as temp:
            for name, body in samples.items():
                (Path(temp) / name).write_bytes(body)
            for platform in prepare_neural.PLATFORMS:
                for name in samples:
                    if name == platform:
                        prepare_neural.check_worker(Path(temp) / name, platform)
                    else:
                        with self.assertRaisesRegex(ValueError, f"不是 {platform} 的執行檔"):
                            prepare_neural.check_worker(Path(temp) / name, platform)
            # 平台對、但不是這份原始碼建的（例如用 --worker 給了舊的 0c-neural.exe）
            (Path(temp) / "old").write_bytes(pe + hf_models.SOURCE_TAG + b"0" * 64)
            with self.assertRaisesRegex(ValueError, "不是由這份原始碼建的"):
                prepare_neural.check_worker(Path(temp) / "old", "windows-amd64")
        import collect_notices
        self.assertFalse(hasattr(collect_notices, "python_sections"))  # worker 是自有程式，沒有內附的第三方元件

    def test_bundle_name_is_not_rebound_while_packaging(self):
        # dev.60 前 #80 的迴圈 `for name in NEURAL_CRT` 蓋掉了套件名稱，Windows ZIP 的頂層目錄變成 msvcp140_1.dll/。
        import ast
        for module in ("package_windows", "package_macos", "package_release"):
            path = Path(__file__).resolve().parent / f"{module}.py"
            tree = ast.parse(path.read_text(encoding="utf-8"))
            build = next(f for f in tree.body if isinstance(f, ast.FunctionDef) and f.name == "build")
            binds = [n.lineno for n in ast.walk(build) if isinstance(n, ast.Name) and n.id == "name" and isinstance(n.ctx, ast.Store)]
            self.assertLessEqual(len(binds), 1, f"{module}.build() 重新指派了套件名稱 name：第 {binds} 行")

    def test_settings_ui_script_parses(self):
        # dev.60 前曾重複宣告 const REASON，整支設定程式畫面載入失敗；node 可用時檢查語法。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        for name in ("app.js", "models.js", "vocab.js", "vocab-text.js", "personal-reset.js", "search.js", "update-notes.js", "input-methods.js", "product.js"):
            app = Path(__file__).resolve().parents[1] / "platforms/settings/ui" / name
            result = subprocess.run([node, "--check", str(app)], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, name + "：" + result.stderr)

    def test_settings_ui_engine_state(self):
        # 總覽「輸入法仍未全部切換」的判斷：核心更新後不誤報、外殼等重新登入時要提示（0.2.1 候選版冒煙）。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/engine_state_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_personal_reset(self):
        # #301「我的詞彙」頁「靈犀學到的」底下的清除學習紀錄：確認文案、0c-update personal reset -json 結果的提示，成功時才通知清單重讀。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/personal_reset_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_vocab_text(self):
        # #255「我的詞彙」匯出與匯入的文字格式：匯出再匯入詞彙相同（破音字讀音、英文詞、含換行與 Tab 的片語），
        # 貼上「詞＋Tab＋讀音」不再把讀音切成另一行，合併只加不刪，超過 500 個分批；
        # 微軟注音「使用者造詞工具」匯出的 UTF-16 檔（音節以全形空白補位、一聲寫 ˉ、行尾捷徑鍵，#402）。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/vocab_text_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_models(self):
        # #180「模型」頁：內建只顯示資訊、可下載／下載中／已安裝／重新下載各自的按鈕、缺推論元件與網址白名單。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/models_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_input_styles(self):
        # #225 輸入習慣頁的預覽／複製流程；#275／#318 被內建風格鎖住的項目按下去直接複製成自訂（同名時加編號），其他原因停用的不複製。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/input_styles_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_update_mode(self):
        # #244 更新方式的名稱與說明：Windows 的「自動」要照實說外殼更新會詢問，值 auto／ask／manual 不變。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/update_mode_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_update_notes(self):
        # #410 更新頁的「新版內容」：每一版分「所有系統」與這個系統兩組、空的組不列；沒有內容或格式不對時整塊不顯示；
        # 舊版 0c-update（沒有 features.update_notes）與套件管理員安裝的不呼叫 notes。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/update_notes_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_item_help(self):
        # #362 選項提示只顯示選中那一項、「說明」連結只認官網說明文件；舊版 0c-update 沒有這兩個欄位時不顯示。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/item_help_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_search(self):
        # #363 設定搜尋的比對與排序：名稱、說明、選項名稱、選項提示與關鍵字；不分大小寫與全半形、多個詞都要命中；
        # 分組照側邊欄的頁面順序、組內照頁面由上到下；停用的項目帶原因與實際使用的值；舊版 0c-update 沒有 keywords 照樣能搜。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/search_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_products_never_share_published_paths(self):
        """兩套放在同一個 bucket：索引、套件、一行安裝都不能寫到對方的位置。"""
        zhuyin, zigen = PRODUCTS["zhuyin"], PRODUCTS["zigen"]
        self.assertEqual((zhuyin.feed, zhuyin.releases, zhuyin.installer), ("public-beta", "releases/", "install"))
        self.assertEqual((zigen.feed, zigen.releases, zigen.installer), ("zigen-public-beta", "releases/zigen/", "zigen-install"))
        self.assertIn(f"/feeds/{zigen.feed}.json", (packager.ROOT / "internal/product/zigen.go").read_text(encoding="utf-8"))
        name = "0c-zigen-0.1.0-linux-amd64.tar.gz"
        self.assertEqual(site_manifest.classify(name, "0.1.0", "zigen"), ("linux-amd64", "installer"))
        for version in ("0.1.0", "zigen-0.1.0"):
            self.assertIsNone(site_manifest.classify(name, version))
        self.assertIsNone(site_manifest.classify("0c-0.1.0-linux-amd64.tar.gz", "0.1.0", "zigen"))
        boot = self.root / "0c-zigen-update"
        boot.write_bytes(b"bootstrap")
        out = make_installer.generate(self.root / "out", "https://example.test/feeds", "https://example.test/feeds/zigen-public-beta.json",
                                      "public-beta", {"linux_amd64": (boot, "https://example.test/0c-zigen-update")}, product="zigen")
        self.assertEqual(set(out), {"zigen-install.sh", "zigen-install.ps1", "zigen-install.cmd"})
        for path in out.values():
            self.assertNotIn("靈犀注音", path.read_text(encoding="utf-8"))

    def test_products_match_go(self):
        for product in PRODUCTS.values():
            source = (Path(__file__).resolve().parents[1] / "internal/product" / ((product.key or "zhuyin") + ".go")).read_text(encoding="utf-8")
            go = dict(re.findall(r'^\t(ID|Name|Settings|SettingsID)\s*= "(.*?)"', source, re.M))
            self.assertEqual((go["ID"], go["Name"], go["Settings"], go["SettingsID"]), (product.id, product.name, product.settings, product.settings_id))
        plist = build_settings_macos.info_plist("0.1.0", PRODUCTS["zigen"])
        self.assertEqual((plist["CFBundleIdentifier"], plist["CFBundleExecutable"], plist["CFBundleName"]),
                         ("com.biggo.zigen.settings", "0c-zigen-settings", "靈犀字根設定"))
        for product in PRODUCTS.values():  # 跟檔名不同的話，Dock 不用 InfoPlist.strings 的名稱
            plist = build_settings_macos.info_plist("0.1.0", product)
            self.assertEqual((plist["CFBundleDisplayName"], plist["LSHasLocalizedDisplayName"]), (product.settings_program, True))

    def test_settings_ui_product(self):
        # #433 兩套輸入法共用一份畫面：沒有 product 的舊版 0c-update 是靈犀注音；靈犀字根的名稱、圖示與範例不提注音。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/product_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_input_methods(self):
        # #433 靈犀字根總覽的「倉頡與速成」：查不到清單時說明原因；加入後以重查的結果為準。
        node = shutil.which("node")
        if not node:
            self.skipTest("沒有 node")
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test/input_methods_test.js"
        result = subprocess.run([node, "--test", str(test)], capture_output=True, text=True)
        self.assertEqual(result.returncode, 0, result.stdout + result.stderr)

    def test_settings_ui_waits_on_updater_calls(self):
        # #366：畫面測試等「讀完設定」「儲存完成、畫面重讀設定」，看 calls.sh 記下的 0c-update 呼叫，不靠固定秒數。
        import importlib.util
        path = Path(__file__).resolve().parents[1] / "platforms/settings/test/calls_wait.py"
        spec = importlib.util.spec_from_file_location("calls_wait", path)
        calls = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(calls)
        ev = lambda text: [line.split() for line in text.strip().splitlines()]  # noqa: E731
        # 開窗：讀完設定、沒有進行中的呼叫才算畫好；status 還沒回來不算。
        self.assertFalse(calls.met(ev("start 1 status\nstart 2 settings"), "ready"))
        self.assertFalse(calls.met(ev("start 1 status\nstart 2 settings\nend 2 settings 0"), "ready"))
        self.assertTrue(calls.met(ev("start 1 status\nstart 2 settings\nend 2 settings 0\nend 1 status 0"), "ready"))
        # 儲存：set 還在跑、set 剛結束還沒重讀、重讀到一半都不算；之前就開始的 settings 不算重讀。
        self.assertFalse(calls.met(ev("start 3 set"), "saved"))
        self.assertFalse(calls.met(ev("start 3 set\nend 3 set 0"), "saved"))
        self.assertFalse(calls.met(ev("start 3 set\nend 3 set 0\nstart 4 status\nstart 5 settings\nend 5 settings 0"), "saved"))
        self.assertFalse(calls.met(ev("start 3 set\nstart 9 settings\nend 3 set 0\nend 9 settings 0"), "saved"))
        self.assertTrue(calls.met(ev("start 3 set\nend 3 set 0\nstart 4 status\nstart 5 settings\nend 5 settings 0\nend 4 status 0"), "saved"))
        # 複製成自訂再改一項：最後一個動作（set）之後的重讀才算。
        self.assertFalse(calls.met(ev("start 1 profile\nend 1 profile 0\nstart 2 settings\nend 2 settings 0\nstart 3 set"), "saved"))
        # 更新頁每秒查一次 status：讀取不算動作，只有讀取時一直等不到 saved。
        self.assertFalse(calls.met(ev("start 1 status\nend 1 status 0\nstart 2 settings\nend 2 settings 0"), "saved"))
        # 上一個設定程式（100）被結束時還沒跑完的 settings，在新的（200）啟動、紀錄清空後才寫下結束：不算新的讀完設定。
        with tempfile.TemporaryDirectory() as tmp:
            log = Path(tmp) / "calls.log"
            log.write_text("end 7 settings 100 0\n")
            self.assertTrue(calls.met(calls.parse(str(log), 0), "ready"))  # 不分是誰的會誤判
            self.assertFalse(calls.met(calls.parse(str(log), 0, "200"), "ready"))
            log.write_text(log.read_text() + "start 8 status 200\nstart 9 settings 200\nend 9 settings 200 0\nend 8 status 200 0\n")
            self.assertTrue(calls.met(calls.parse(str(log), 0, "200"), "ready"))

    def test_settings_ui_window_search_survives_vanishing_windows(self):
        # #366：Ubuntu 22.04 的 xdotool 3.20160805 搜尋到一半有視窗被摧毀就因 BadWindow 結束（--sync 也一起放棄），
        # 畫面測試「視窗沒有出現」的偶發失敗就是這個。視窗一律經 smoke.sh 的 app_windows 找（遇到 BadWindow 重查）。
        test = Path(__file__).resolve().parents[1] / "platforms/settings/test"
        for script in sorted(test.glob("*.sh")):
            for number, line in enumerate(script.read_text(encoding="utf-8").splitlines(), 1):
                if "xdotool search" in line and not line.lstrip().startswith("#"):
                    self.assertTrue(script.name == "smoke.sh" and "2>/tmp/xdotool.err" in line,
                                    f"{script.name}:{number} 直接用 xdotool search；改用 app_windows／app_window")
                    self.assertNotIn("--sync", line, f"{script.name}:{number}")
        # Xvfb 預設在最後一個用戶端離開時重設、重設期間不收連線：場景之間正好一個用戶端都不剩，要 -noreset。
        xvfb = [line for line in (test / "smoke.sh").read_text(encoding="utf-8").splitlines() if line.startswith("Xvfb ")]
        self.assertEqual(len(xvfb), 1)
        self.assertIn(" -noreset ", xvfb[0])

    def test_settings_ui_refuses_a_second_run_on_the_same_output(self):
        # #366：同一個 --out 同時跑兩份會互相蓋掉截圖與 bin（0.2.14 的紀錄）；第二份要拒絕並說明，不同的 --out 可以並行。
        import test_settings_ui
        with tempfile.TemporaryDirectory() as tmp:
            first = test_settings_ui.lock_out(Path(tmp))
            script = f"import sys; sys.path.insert(0, {str(Path(__file__).resolve().parent)!r}); import test_settings_ui, pathlib; test_settings_ui.lock_out(pathlib.Path({tmp!r}))"
            result = subprocess.run([shutil.which("python3") or "python3", "-c", script], capture_output=True, text=True)
            self.assertEqual(result.returncode, 1)
            self.assertIn("不同的 --out", result.stderr)
            first.close()
            result = subprocess.run([shutil.which("python3") or "python3", "-c", script], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)

    def test_system_install_puts_ibus_component_where_ibus_daemon_reads(self):
        # #181：ibus-daemon 只讀它自己的元件目錄（IBus 1.5.34 實測不讀 /usr/local/share/ibus/component），
        # 所以 make install PREFIX=/usr/local 也要把 0c.xml 放到 ibus 的目錄；明確指定 IBUS_COMPONENTDIR 時照指定。
        if not shutil.which("make") or not shutil.which("pkg-config"):
            self.skipTest("沒有 make 或 pkg-config")
        root = Path(__file__).resolve().parents[1]

        def component_dir(pc_dir, *extra):
            env = {**os.environ, "PKG_CONFIG_LIBDIR": pc_dir, "PKG_CONFIG_PATH": ""}
            result = subprocess.run(["make", "-s", "-n", "-C", str(root), "install", "PREFIX=/usr/local", "VERSION=0.0.0",
                                     "DESTDIR=/stage", "FCITX5=0", "SETTINGS=0", *extra], capture_output=True, text=True, env=env)
            self.assertEqual(result.returncode, 0, result.stderr)
            dests = [line.split()[-1] for line in result.stdout.splitlines() if line.split() and line.split()[-1].endswith("/0c.xml")]
            self.assertEqual(len(dests), 1, result.stdout)
            return str(Path(dests[0]).parent)

        with tempfile.TemporaryDirectory() as empty, tempfile.TemporaryDirectory() as pc:
            self.assertEqual(component_dir(empty), "/stage/usr/share/ibus/component")  # 沒有 libibus-1.0-dev
            Path(pc, "ibus-1.0.pc").write_text("prefix=/opt/ibus\ndatadir=${prefix}/share\nName: ibus-1.0\n"
                                               "Description: t\nVersion: 1.5.34\n", encoding="utf-8")
            self.assertEqual(component_dir(pc), "/stage/opt/ibus/share/ibus/component")
            self.assertEqual(component_dir(empty, "IBUS_COMPONENTDIR=/usr/local/share/ibus/component"),
                             "/stage/usr/local/share/ibus/component")

    def test_pairing_lock_matches_0c_ime_pair_models(self):
        # #180：發版產生的 pairing.lock 與 0c-ime 以 scripts/pair_models.py 產生的逐位元組相同（兩份不同的字典）。
        import pairing_lock
        testdata = Path(__file__).resolve().parents[1] / "internal/models/testdata"
        for name in ("0c-ime-dfsg-pairing.lock.json", "0c-ime-0.2.3-pairing.lock.json"):
            expected = (testdata / name).read_bytes()
            dictionary = json.loads(expected)["dictionary_manifest_sha256"]
            self.assertEqual(pairing_lock.pairing_lock(dictionary), expected, name)
        with tempfile.TemporaryDirectory() as temp:
            data = Path(temp, "data")
            data.mkdir()
            (data / "manifest.json").write_bytes(b'{"x": 1}\n')
            out = Path(temp, "neural/pairing.lock.json")
            dictionary = pairing_lock.write_pairing_lock(data, out)
            self.assertEqual(json.loads(out.read_bytes())["dictionary_manifest_sha256"], installer.digest(data / "manifest.json"))
            self.assertEqual(dictionary, installer.digest(data / "manifest.json"))

    def test_system_install_ships_pairing_lock_and_model_download_switch(self):
        # #180：make install 把配對清單放在字典旁的 neural/；MODEL_DOWNLOAD=0 寫進 distribution.json 關掉下載與提醒。
        if not shutil.which("make"):
            self.skipTest("沒有 make")
        root = Path(__file__).resolve().parents[1]
        lock = root / "internal/models/testdata/0c-ime-dfsg-pairing.lock.json"

        def dry_run(*extra):
            result = subprocess.run(["make", "-s", "-n", "-C", str(root), "install", "PREFIX=/usr", "VERSION=0.0.0", "DESTDIR=/stage",
                                     "FCITX5=0", "IBUS=0", "SETTINGS=0", *extra], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            return result.stdout

        out = dry_run(f"PAIRING_LOCK={lock}")
        self.assertIn(f"install -Dm644 '{lock}' /stage/usr/share/0c/neural/pairing.lock.json", out)
        self.assertIn('"version":"%s"}', out)
        self.assertNotIn("model_download", out)
        self.assertIn('"model_download":false}', dry_run(f"PAIRING_LOCK={lock}", "MODEL_DOWNLOAD=0"))
        self.assertNotIn("neural/pairing.lock.json\n", dry_run("PAIRING_LOCK=/nonexistent/pairing.lock.json"))

    def test_system_install_puts_0c_update_on_path_with_man_pages(self):
        # #239：系統安裝把 libexec 的 0c-update 以相對連結放到 BINDIR、裝上 0c-update(1)／0c-mcp(1)；uninstall 一併收回。
        # 真的跑 make install：install -D、cp --no-preserve、ln -r、readlink -m 只有 GNU coreutils 有（macOS 上略過）。
        if not shutil.which("make"):
            self.skipTest("沒有 make")
        if "GNU coreutils" not in subprocess.run(["ln", "--version"], capture_output=True, text=True).stdout:
            self.skipTest("不是 GNU coreutils")
        root = Path(__file__).resolve().parents[1]
        with tempfile.TemporaryDirectory() as tmp:
            tmp = Path(tmp)
            build, data, stage = tmp / "build", tmp / "data", tmp / "stage"
            for name in ["0c-server", "0c-update", "0c-mcp", "qsel/0c-neural"]:
                (build / name).parent.mkdir(parents=True, exist_ok=True)
                (build / name).write_text("#!/bin/sh\n")
                (build / name).chmod(0o755)
            data.mkdir()
            (data / "manifest.json").write_text("{}\n")
            common = ["make", "-s", "-C", str(root), "PREFIX=/usr", "VERSION=9.8.7", f"DESTDIR={stage}", f"SYSBUILD={build}",
                      f"DATA={data}", "PAIRING_LOCK=/nonexistent", "FCITX5=0", "IBUS=0", "SETTINGS=0"]
            env = {**os.environ, "SOURCE_DATE_EPOCH": "1700000000"}
            result = subprocess.run([*common, "install"], capture_output=True, text=True, env=env)
            self.assertEqual(result.returncode, 0, result.stderr)
            link = stage / "usr/bin/0c-update"
            self.assertTrue(link.is_symlink())
            self.assertFalse(os.path.isabs(os.readlink(link)))  # Debian Policy 10.5：同一個頂層目錄內用相對連結
            self.assertEqual(link.resolve(), (stage / "usr/libexec/0c/0c-update").resolve())
            self.assertFalse((build / "templates").exists())  # install 不寫建置目錄：sudo make install 不留 root 擁有的檔案
            # 神經推論 worker 跟 0c-server 同在 libexec（0c-server 在自己旁邊找它）；不再裝 Python worker
            self.assertTrue(os.access(stage / "usr/libexec/0c/0c-neural", os.X_OK))
            self.assertEqual(list((stage / "usr/share/0c").glob("neural/*.py")), [])
            for name in ["0c-update", "0c-mcp"]:
                page = stage / "usr/share/man/man1" / f"{name}.1"
                text = page.read_text()
                self.assertIn('"2023-11-14" "0c-ime 9.8.7"', text)
                self.assertNotIn("@", text)
                self.assertEqual(page.stat().st_mode & 0o777, 0o644)
            # 重裝：自己的連結照樣換新
            result = subprocess.run([*common, "install"], capture_output=True, text=True, env=env)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(link.resolve(), (stage / "usr/libexec/0c/0c-update").resolve())
            self.assertNotIn("Debian", (stage / "usr/share/man/man1/0c-update.1").read_text())
            result = subprocess.run([*common, "uninstall"], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertFalse(os.path.lexists(link))
            self.assertFalse((stage / "usr/libexec/0c/0c-neural").exists())
            self.assertFalse((stage / "usr/share/man/man1/0c-update.1").exists())
            self.assertFalse((stage / "usr/share/man/man1/0c-mcp.1").exists())
            # PREFIX=~/.local：BINDIR 已有官網安裝的 0c-update（指向 ~/.local/share/zuin），install 不蓋掉、uninstall 不刪
            personal = stage / "usr/bin/0c-update"
            personal.symlink_to("../share/zuin/bin/0c-update")
            result = subprocess.run([*common, "install"], capture_output=True, text=True, env=env)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("不覆蓋", result.stderr)
            self.assertEqual(os.readlink(personal), "../share/zuin/bin/0c-update")
            result = subprocess.run([*common, "uninstall"], capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(os.readlink(personal), "../share/zuin/bin/0c-update")
            personal.unlink()
            personal.write_text("#!/bin/sh\n")  # 一般檔案也一樣
            subprocess.run([*common, "install"], capture_output=True, text=True, env=env, check=True)
            subprocess.run([*common, "uninstall"], capture_output=True, text=True, check=True)
            self.assertEqual(personal.read_text(), "#!/bin/sh\n")

    def system_install_fixture(self):
        if not shutil.which("make"):
            self.skipTest("沒有 make")
        if "GNU coreutils" not in subprocess.run(["ln", "--version"], capture_output=True, text=True).stdout:
            self.skipTest("不是 GNU coreutils")
        root = Path(__file__).resolve().parents[1]
        build, data, stage = self.root / "build", self.root / "data", self.root / "stage"
        for name in ["0c-server", "0c-update", "0c-mcp", "qsel/0c-neural", "fcitx5/lib0c.so"]:
            (build / name).parent.mkdir(parents=True, exist_ok=True)
            (build / name).write_text("#!/bin/sh\n")
            (build / name).chmod(0o755)
        (data / "english").mkdir(parents=True)
        command = ["make", "-s", "-C", str(root), "PREFIX=/usr", "VERSION=9.8.7", f"DESTDIR={stage}", f"SYSBUILD={build}",
                   f"DATA={data}", "PAIRING_LOCK=/nonexistent", "FCITX5=1", "FCITX5_ADDONDIR=/usr/lib/fcitx5",
                   "IBUS=0", "SETTINGS=0", "install"]
        files = ["manifest.json", "lm.bin", "english/words.bin"]
        installed = {name: stage / "usr/share/0c/data" / name for name in files}
        installed["lib0c.so"] = stage / "usr/lib/fcitx5/lib0c.so"

        def install(content, **env):
            for name in files:
                (data / name).write_bytes(content)
            (build / "fcitx5/lib0c.so").write_bytes(content)
            return subprocess.run(command, capture_output=True, text=True, env={**os.environ, **env})

        return install, installed, stage

    def test_system_install_zigen_and_zhuyin_are_independent(self):
        _, _, stage = self.system_install_fixture()
        root = Path(__file__).resolve().parents[1]
        build, data = self.root / "build", self.root / "data"
        (data / "manifest.json").write_text("{}")
        for name in ("0c-ibus", "0c-settings", "fcitx5/lib0c-zigen.so"):
            shutil.copy(build / "0c-server", build / name)

        def run(target, product, *args, ok=True):
            result = subprocess.run(["make", "-s", "-C", str(root), target, *args, "PREFIX=/usr", "VERSION=9.8.7",
                                     f"PRODUCT={product}", f"DESTDIR={stage}", f"SYSBUILD={build}", f"DATA={data}",
                                     "PAIRING_LOCK=/nonexistent", "FCITX5=1", "FCITX5_ADDONDIR=/usr/lib/fcitx5",
                                     "IBUS=1", "IBUS_COMPONENTDIR=/usr/share/ibus/component", "SETTINGS=1",
                                     f"SETTINGS_BIN={build}/0c-settings"], capture_output=True, text=True)
            if ok:
                self.assertEqual(result.returncode, 0, result.stderr)
            else:
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("go run ./cmd/0c-zigen", result.stderr)

        run("install", "zigen", ok=False)
        self.assertFalse((stage / "usr").exists())
        shared = stage / "usr/share/0c-zigen/data/manifest.json"
        shared.parent.mkdir(parents=True)
        shared.write_text("data package")
        run("install", "zigen", "INSTALL_DATA=0")
        run("uninstall", "zigen", "INSTALL_DATA=0")
        self.assertEqual(shared.read_text(), "data package")
        shared.unlink()
        (data / "zigen").mkdir()
        for name in ("manifest.json", "quick.bin", "cangjie.bin", "array.bin"):
            run("install", "zigen", ok=False)
            (data / "zigen" / name).write_text(name)

        for first, second in (("", "zigen"), ("zigen", "")):
            run("install", first)
            if first == "zigen":
                run("install-dayi-download", first)
            before = self.data_snapshot(stage)
            run("install", second)
            if second == "zigen":
                run("install-dayi-download", second)
            usr = stage / "usr"
            for name in ("0c", "0c-zigen"):
                self.assertTrue((usr / f"bin/{name}-update").samefile(usr / f"libexec/{name}/{name}-update"))
                self.assertTrue((usr / f"bin/{name}-settings").is_file())
                self.assertTrue((usr / f"lib/fcitx5/lib{name}.so").is_file())
                self.assertIn(f"/usr/libexec/{name}/{name}-ibus --ibus",
                              (usr / f"share/ibus/component/{name}.xml").read_text())
            self.assertEqual({p.stem for p in (usr / "share/fcitx5/inputmethod").glob("*.conf")},
                             {"zuin", "0c-cangjie", "0c-quick", "0c-array", "0c-dayi", "0c-lingmi", "0c-table"})
            helper = usr / "libexec/0c-zigen/0c-zigen-dayi"
            desktop = usr / "share/applications/0c-zigen-dayi.desktop"
            self.assertTrue(helper.is_file() and desktop.is_file())
            run("uninstall", second)
            self.assertEqual(self.data_snapshot(stage), before)
            run("uninstall", first)
            self.assertFalse([p for p in stage.rglob("*") if p.is_file() or p.is_symlink()])

    def test_system_install_replaces_mapped_files_without_touching_the_old_inode(self):
        # 第二頁在新版結尾之外。先確認 inode 已換，再讀舊映射，以免就地截短時測試本身收到 SIGBUS。
        import mmap
        install, installed, stage = self.system_install_fixture()
        old, new = b"a" * mmap.PAGESIZE + b"old tail", b"new"
        result = install(old)
        self.assertEqual(result.returncode, 0, result.stderr)
        held = {}
        for name, path in installed.items():
            with path.open("rb") as stream:
                mapping = mmap.mmap(stream.fileno(), 0, access=mmap.ACCESS_READ)
                self.addCleanup(mapping.close)
                held[name] = os.fstat(stream.fileno()).st_ino, mapping
        result = install(new)
        self.assertEqual(result.returncode, 0, result.stderr)
        for name, path in installed.items():
            inode, mapping = held[name]
            self.assertNotEqual(path.stat().st_ino, inode, name)
            self.assertEqual(mapping[:], old, name)
            self.assertEqual(path.read_bytes(), new, name)
            self.assertEqual(path.stat().st_mode & 0o777, 0o644, name)
        self.assertEqual(installed["english/words.bin"].parent.stat().st_mode & 0o777, 0o755)
        self.assertEqual(list(stage.rglob(".0c-install.*")), [])

    def test_system_install_stops_before_replacing_data_if_find_fails(self):
        install, installed, stage = self.system_install_fixture()
        result = install(b"old")
        self.assertEqual(result.returncode, 0, result.stderr)
        # 模擬 find 已輸出檔名才報錯，避免 root 執行時 chmod 000 仍能讀。
        find = self.root / "find"
        find.write_text('#!/bin/sh\nif [ "$2" = -type ] && [ "$3" = f ]; then\n'
                        '  "$REAL_FIND" "$@"\n  echo "failed to list data" >&2\n  exit 1\nfi\n'
                        'exec "$REAL_FIND" "$@"\n')
        find.chmod(0o755)
        scratch = self.root / "tmp"
        scratch.mkdir()
        result = install(b"new", PATH=f"{self.root}:{os.environ['PATH']}", REAL_FIND=shutil.which("find"), TMPDIR=str(scratch))
        self.assertIn("failed to list data", result.stderr)
        self.assertNotEqual(result.returncode, 0)
        for name, path in installed.items():
            self.assertEqual(path.read_bytes(), b"old", name)
        self.assertEqual(list(scratch.iterdir()), [])
        self.assertEqual(list(stage.rglob(".0c-install.*")), [])

    def test_system_install_rejects_directory_in_place_of_mapped_file(self):
        install, installed, stage = self.system_install_fixture()
        result = install(b"old")
        self.assertEqual(result.returncode, 0, result.stderr)
        lm = installed["lm.bin"]
        lm.unlink()
        lm.mkdir()
        result = install(b"new")
        self.assertNotEqual(result.returncode, 0)
        self.assertEqual(installed["manifest.json"].read_bytes(), b"old")
        self.assertEqual(list(lm.iterdir()), [])
        self.assertEqual(list(stage.rglob(".0c-install.*")), [])


class HFModelsTests(unittest.TestCase):
    """#180：官網套件內建 Hugging Face 公開版模型（scripts/hf_models.py），0.2.2 以前的內部匯出視為等價。"""

    OLD = {"select": "cef689f1e706537e54eaed4241a776f1ea41b4cad2b504061d1e27cd0c1ca342",
           "punct": "2d98c7c6c75dc9d46081e967dbd2fccef67f73a1ed9b2da44d7e02002e760cf5"}

    def setUp(self):
        import hf_models
        import pairing_lock
        self.hf, self.pairing = hf_models, pairing_lock
        self.temp = tempfile.TemporaryDirectory()
        self.root = Path(self.temp.name)
        # 小的假權重：models.lock 只換 model.onnx、LICENSE、README.md 的雜湊；manifest.json、vocab.json 仍是上游原檔。
        lock = json.loads(hf_models.LOCK.read_bytes())
        self.weights = self.root / "hf"
        for role in hf_models.ROLES:
            for name in ("model.onnx", "LICENSE", "README.md"):
                content = f"{role} {name}\n".encode() * 100
                (self.weights / role).mkdir(parents=True, exist_ok=True)
                (self.weights / role / name).write_bytes(content)
                lock["models"][role]["files"][name] = {"sha256": installer.digest(self.weights / role / name), "size": len(content)}
        self.lock = self.root / "models.lock.json"
        self.lock.write_text(json.dumps(lock, indent=2) + "\n", encoding="utf-8")
        self.data = self.root / "data"
        self.data.mkdir()
        (self.data / "manifest.json").write_bytes(b'{"format": 2, "dictionary": "release"}\n')
        # 假權重不是真的 ONNX：轉檔換成寫一個檔頭雜湊正確的 model.qsel（資料段就是原本的位元組）
        def convert(onnx, out, go="go", *, compact=False):
            role = Path(onnx).parent.name
            Path(out).write_bytes(self.qsel(Path(onnx).read_bytes(), kind=int(role == "punct"), version=3 if compact else 2))

        converter = patch.object(hf_models, "convert", convert)
        converter.start()
        self.addCleanup(converter.stop)

    @staticmethod
    def qsel(data, source=None, *, kind=0, version=2):
        import hashlib
        import struct
        source = source or hashlib.sha256(data).digest()
        header = bytearray(128)
        header[:8] = b"0CQSEL1\0"
        struct.pack_into("<IIIIQQ", header, 8, version, 128, 0, kind, 128, len(data))
        header[40:72] = hashlib.sha256(data).digest()
        header[72:104] = source
        return bytes(header) + data

    def tearDown(self):
        self.temp.cleanup()

    def test_identity_accepts_hugging_face_and_old_shipped_hashes(self):
        lock = json.loads(self.hf.LOCK.read_bytes())
        for role in self.hf.ROLES:
            self.assertEqual(self.hf.model_identity(role, lock["models"][role]["files"]["model.onnx"]["sha256"]), "upstream")
            self.assertIsNone(self.hf.model_identity(role, "c" * 64))
        # 0.2.12 select 換成 d512-cv2-20261111：0.2.2 以前與 0.2.3–0.2.11 內建的 select 都不再是上游，punct 照舊
        self.assertEqual(self.hf.model_identity("punct", self.OLD["punct"]), "equivalent")
        self.assertIsNone(self.hf.model_identity("select", self.OLD["select"]))
        self.assertIsNone(self.hf.model_identity("select", "71af1f0e77b2752cc71cbc04bf19c8e8f2e765662246f766e65a2822bab4e66e"))
        self.assertIsNone(self.hf.model_identity("punct", self.OLD["select"]))  # 不跨角色
        # models.lock 換了 revision：舊的等價紀錄不再適用
        lock["models"]["punct"]["revision"] = "e" * 40
        bumped = self.root / "bumped.lock.json"
        bumped.write_text(json.dumps(lock), encoding="utf-8")
        self.assertIsNone(self.hf.model_identity("punct", self.OLD["punct"], bumped))
        # 等價清單與 Go 編進 0c-update 的是同一份，記的上游與 models.lock 一致
        equivalent = json.loads(self.hf.EQUIVALENT.read_text(encoding="utf-8"))
        real = json.loads(self.hf.LOCK.read_bytes())["models"]
        for role, item in equivalent["models"].items():
            self.assertEqual((item["repository"], item["revision"], item["model.onnx"]),
                             (real[role]["repository"], real[role]["revision"], real[role]["files"]["model.onnx"]["sha256"]))

    def test_fetch_verifies_source_and_caches_downloads(self):
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        self.assertEqual(sorted(weights["select"]), ["LICENSE", "README.md", "model.onnx"])
        (self.weights / "punct/model.onnx").write_bytes(b"tampered")
        with self.assertRaisesRegex(ValueError, "punct/model.onnx 與 models.lock 不符"):
            self.hf.fetch(self.weights, lock_path=self.lock)
        (self.weights / "punct/model.onnx").write_bytes("punct model.onnx\n".encode() * 100)
        # 沒有 --from：從鏡像（Hugging Face 的 <repo>/resolve/<revision>/<檔名>）下載進快取，第二次不再下載
        lock = json.loads(self.lock.read_bytes())
        urls = []

        def fake_download(url, target):
            urls.append(url)
            role = "select" if "/0c-sequence-d512/" in url else "punct"
            target.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(self.weights / role / url.rsplit("/", 1)[1], target)

        with patch.object(self.hf, "download", fake_download):
            cache = self.root / "cache"
            got = self.hf.fetch(cache=cache, base_url="https://mirror.test/", lock_path=self.lock)
            self.assertEqual(len(urls), 6)
            self.assertIn(f"https://mirror.test/Funmula/0c-sequence-d512/resolve/{lock['models']['select']['revision']}/model.onnx", urls)
            self.assertEqual(got["punct"]["model.onnx"], cache / "punct" / lock["models"]["punct"]["revision"] / "model.onnx")
            self.hf.fetch(cache=cache, base_url="https://mirror.test", lock_path=self.lock)
            self.assertEqual(len(urls), 6)

    def test_replace_models_pairs_public_models_and_matches_pairing_lock(self):
        # 現有的 neural/：worker、模型（含舊的 export-validation.json）；換模型時沿用 worker，模型照 models.lock 重新配對
        old = self.root / "old-neural"
        for path in ("README.txt",
                     "select/model.qsel", "select/manifest.json", "select/vocab.json", "select/export-validation.json",
                     "punct/model.qsel", "punct/manifest.json", "punct/vocab.json", "pairing.lock.json"):
            (old / path).parent.mkdir(parents=True, exist_ok=True)
            (old / path).write_text("old " + path)
        worker = b"worker " + self.hf.SOURCE_TAG + self.hf.worker_source_sha().encode()
        (old / "0c-neural").write_bytes(worker)
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        out = self.hf.replace_models(old, self.data, self.root / "new/neural", weights, self.lock)
        self.assertEqual((out / "0c-neural").read_bytes(), worker)
        self.assertFalse((out / "pairing.lock.json").exists())
        self.assertEqual(sorted(p.name for p in (out / "select").iterdir()), ["LICENSE", "README.md", "manifest.json", "model.qsel", "vocab.json"])
        dictionary = installer.digest(self.data / "manifest.json")
        expected = json.loads(self.pairing.pairing_lock(dictionary, self.lock))
        for role in self.hf.ROLES:
            self.assertEqual((out / role / "model.qsel").read_bytes(), self.qsel(
                (self.weights / role / "model.onnx").read_bytes(), kind=int(role == "punct"), version=3 if role == "select" else 2))
            self.assertEqual(json.loads((out / role / "vocab.json").read_bytes())["dictionary_sha256"], dictionary)
            for name in ("manifest.json", "vocab.json"):
                self.assertEqual(installer.digest(out / role / name), expected["packages"][role][name]["sha256"], f"{role}/{name}")
        self.assertEqual(self.hf.check_shipped(out, self.data, self.lock), self.pairing.pairing_lock(dictionary, self.lock))
        with self.assertRaisesRegex(ValueError, "輸出已存在"):
            self.hf.replace_models(old, self.data, out, weights, self.lock)
        # 內部匯出的 neural/（manifest 不是上游的）不能當公開包出貨
        with self.assertRaisesRegex(ValueError, "不是公開版模型配對出貨字典的結果"):
            self.hf.check_shipped(old, self.data, self.lock)
        # 沒有 worker 不能出貨
        (out / "0c-neural").rename(self.root / "worker")
        with self.assertRaisesRegex(ValueError, "應恰有一個 worker"):
            self.hf.check_shipped(out, self.data, self.lock)
        (self.root / "worker").rename(out / "0c-neural")
        # 不是這份原始碼建的 worker（例如換模型時沿用的舊 neural/ 在 worker.c 改過之後）：打包與換模型都擋下
        stale = b"worker " + self.hf.SOURCE_TAG + b"0" * 64
        (out / "0c-neural").write_bytes(stale)
        with self.assertRaisesRegex(ValueError, "不是由這份原始碼建的"):
            self.hf.check_shipped(out, self.data, self.lock)
        (old / "0c-neural").write_bytes(stale)
        with self.assertRaisesRegex(ValueError, "不是由這份原始碼建的"):
            self.hf.replace_models(old, self.data, self.root / "stale/neural", weights, self.lock)
        (out / "0c-neural").write_bytes(worker)
        # 權重不是 models.lock 的 model.onnx 轉出、轉出後壞了、或出貨 model.onnx，都擋下
        good = (out / "select/model.qsel").read_bytes()
        for bad, message in ((self.qsel(b"other weights", version=3), "不是由 models.lock 的 model.onnx 轉出"),
                             (good[:-1] + bytes([good[-1] ^ 1]), "已損毀"), (good + b"x", "大小不符")):
            (out / "select/model.qsel").write_bytes(bad)
            with self.assertRaisesRegex(ValueError, message):
                self.hf.check_shipped(out, self.data, self.lock)
        (out / "select/model.qsel").write_bytes(good)
        shutil.copyfile(self.weights / "select/model.onnx", out / "select/model.onnx")
        with self.assertRaisesRegex(ValueError, "不該出貨"):
            self.hf.check_shipped(out, self.data, self.lock)

    def test_selection_format_options(self):
        import argparse
        parser = argparse.ArgumentParser()
        self.hf.selection_options(parser)
        self.assertTrue(parser.parse_args([]).compact_select)
        self.assertTrue(parser.parse_args(["--compact-select"]).compact_select)
        self.assertFalse(parser.parse_args(["--fp32-select"]).compact_select)

    def test_conversion_rejects_wrong_selection_format(self):
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        convert = self.hf.convert

        def wrong_format(onnx, out, go, *, compact):
            convert(onnx, out, go, compact=not compact if Path(out).parent.name == "select" else False)

        for compact, version in ((True, 3), (False, 2)):
            with self.subTest(compact=compact), patch.object(self.hf, "convert", wrong_format), self.assertRaisesRegex(
                    ValueError, f"預期 qsel v{version}"):
                self.hf.write_packages(weights, installer.digest(self.data / "manifest.json"), self.root / str(version),
                                       self.lock, compact_select=compact)

    def test_fp32_selection_requires_explicit_packaging_option(self):
        out = self.root / "fp32"
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        lock = self.hf.write_packages(weights, installer.digest(self.data / "manifest.json"), out,
                                      self.lock, compact_select=False)
        (out / "0c-neural").write_bytes(self.hf.SOURCE_TAG + self.hf.worker_source_sha().encode())
        with self.assertRaisesRegex(ValueError, "預期 qsel v3"):
            self.hf.check_shipped(out, self.data, self.lock)
        self.assertEqual(self.hf.check_shipped(out, self.data, self.lock, compact_select=False), lock)
        for role in self.hf.ROLES:
            self.assertEqual(self.hf.qsel_header(out / role / "model.qsel")["version"], 2)

    def test_compact_only_for_selection(self):
        out = self.root / "neural"
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        lock = self.hf.write_packages(weights, installer.digest(self.data / "manifest.json"), out,
                                      self.lock)
        (out / "0c-neural").write_bytes(self.hf.SOURCE_TAG + self.hf.worker_source_sha().encode())
        self.assertEqual(self.hf.check_shipped(out, self.data, self.lock), lock)
        for role, version in (("select", 3), ("punct", 2)):
            self.assertEqual(self.hf.qsel_header(out / role / "model.qsel")["version"], version)
        for role, kind, version, message in (("select", 0, 4, "不支援"), ("punct", 1, 3, "不支援"),
                                              ("select", 1, 2, "模型種類"), ("punct", 0, 2, "模型種類")):
            with self.subTest(role=role, kind=kind, version=version):
                path = out / role / "model.qsel"
                good = path.read_bytes()
                path.write_bytes(self.qsel(weights[role]["model.onnx"].read_bytes(), kind=kind, version=version))
                with self.assertRaisesRegex(ValueError, message):
                    self.hf.check_shipped(out, self.data, self.lock)
                path.write_bytes(good)

    def test_shipped_repairing_keeps_the_pairing_lock_consistent(self):
        # 打包時 prepare_data_manifest 拿掉不公開來源、把模型改配對到出貨 manifest：結果仍等於出貨字典的 pairing.lock。
        news = {"ID": "zuin-news-stratified-20260921", "Name": "新聞", "Distributable": False}
        (self.data / "manifest.json").write_bytes(packager.json_bytes(
            {"format": 2, "sources": [{"ID": "zhwiki", "Distributable": True}, news]}))
        weights = self.hf.fetch(self.weights, lock_path=self.lock)
        neural = self.root / "neural"
        neural.mkdir()
        self.hf.write_packages(weights, installer.digest(self.data / "manifest.json"), neural, self.lock)
        (neural / "0c-neural").write_bytes(self.hf.SOURCE_TAG + self.hf.worker_source_sha().encode())
        shipped = packager.prepare_data_manifest(self.data, neural)
        self.assertEqual(shipped, installer.digest(self.data / "manifest.json"))
        self.assertEqual(json.loads(self.hf.check_shipped(neural, self.data, self.lock))["dictionary_manifest_sha256"], shipped)

    def test_missing_in_vocab_lists_unknown_characters(self):
        # #172 的 18 個人名字都在公開版模型的 vocab 裡；沒有的字逐一列出（兩個模型各一）
        self.assertEqual(self.hf.missing_in_vocab(list("凃姸晗峯鳯伃珢瀞㵢彣烱瓈慜諪琹坣佀啓")), [])
        self.assertEqual(self.hf.missing_in_vocab(["𠀀"]), ["select:𠀀", "punct:𠀀"])

    def test_prepare_neural_takes_models_from_the_lock(self):
        import prepare_neural
        import sys
        parser_help = subprocess.run([sys.executable, "-B", str(Path(prepare_neural.__file__)), "--help"],
                                     capture_output=True, text=True).stdout
        self.assertIn("--models", parser_help)
        self.assertNotIn("--select", parser_help)


if __name__ == "__main__":
    unittest.main()
