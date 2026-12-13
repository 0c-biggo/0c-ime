.PHONY: help assets upgrade test-upgrade test-release test-source-release test-sim test-arm64
.DEFAULT_GOAL := help

PULL ?= 1

help:
	@echo 'make assets           下載與這份原始碼相符的字典與模型（RELEASE=vX.Y.Z 指定版本，MODELS=0 只取字典）'
	@echo 'make upgrade          更新已安裝的 Linux Fcitx5 輸入法（含 git pull）'
	@echo 'make upgrade PULL=0   使用目前工作目錄，略過 git pull'
	@echo 'make test-release     驗證打包檢查與隔離安裝／回復流程（含 go test）、神經推論 C 的測試與 ASan／fuzz'
	@echo 'make test-source-release  驗證 GitHub 原始碼與模型 tarball 流程'
	@echo 'make test-arm64       在 arm64（qemu 或 Apple Silicon）跑 core 測試並對照 amd64 的解碼結果'
	@echo 'python3 scripts/source_release.py --help  建立原始碼發佈檔與另附的模型檔'
	@echo 'make build PREFIX=/usr && make install PREFIX=/usr DESTDIR=…  發行版的系統安裝（由套件管理員更新，見 platforms/linux-system）'
	@echo 'python3 scripts/package_release.py --help  建立完整 Linux 套件'
	@echo 'python3 scripts/package_windows.py --help  建立 Windows x64 套件（在 Windows 執行）'
	@echo 'python3 scripts/package_windows_installer.py --help  將 Windows ZIP 製成 EXE 安裝精靈'
	@echo 'go run ./cmd/0c-update status  檢查套件版本'

assets:
	python3 scripts/fetch_assets.py $(if $(RELEASE),--release $(RELEASE),) $(if $(filter 0,$(MODELS)),--no-models,)

upgrade:
	python3 scripts/upgrade.py $(if $(filter 0,$(PULL)),--no-pull,)

# 第二項：S3 上 0.2.0 起每一版的 Linux 0c-update 對新格式索引的相容性（#295；第一次約下載 300 MB，快取在 ~/.cache/0c/old-updaters）。
test-upgrade:
	python3 -m unittest discover -s scripts -p 'test_upgrade.py'
	python3 -m unittest discover -s scripts -p 'test_old_updaters.py'

test-sim:
	go test -count=1 -timeout 60m -run TestSimulated ./internal/autoupdate/ -sim.seeds=300 -sim.days=21

# Linux 套件的安裝、更新、回復與移除在 0c-update（#412）；第二行另與 0.2.18 的 install.py 逐位元組對照（需要 python3）。
test-release:
	python3 -m unittest discover -s scripts -p 'test_release.py'
	go test -count=1 ./internal/linuxinstall/ ./cmd/0c-update/
	python3 -m unittest discover -s platforms/linux-fcitx5/test -p 'l3_result_test.py'
	$(MAKE) -C platforms/neural/qsel test test-asan fuzz BUILD=$(abspath build/qsel-test)
	$(MAKE) test-source-release

test-source-release:
	python3 scripts/check_public_tree.py
	python3 -m unittest discover -s scripts -p 'test_source_release.py'
	python3 -m unittest discover -s scripts -p 'test_copyright.py'

# arm64（手機、Apple Silicon）上跑 core 的測試，並把解碼結果跟 amd64 逐項對照（#325）。桌面評測都在 amd64 跑，
# arm64 的分數最後幾位本來就不同（math.Log／Exp 各架構實作不同、FMA 融合）；這裡確認候選、順序與路徑一樣。
# amd64 主機用 qemu-user（apt install qemu-user-static，或 ARM64_EXEC=<qemu-aarch64-static 的路徑>）；
# Apple Silicon 直接跑 arm64，amd64 那份經 Rosetta 算。
HOST_ARCH   = $(shell $(GO) env GOHOSTARCH 2>/dev/null)
ARM64_EXEC ?= $(if $(filter arm64,$(HOST_ARCH)),,$(firstword $(shell command -v qemu-aarch64-static qemu-aarch64 2>/dev/null)))
ARM64_OUT  ?= build/arm64

test-arm64:
	@[ "$(HOST_ARCH)" = arm64 ] || [ -n "$(ARM64_EXEC)" ] || { echo '找不到 qemu-aarch64-static：apt install qemu-user-static，或設 ARM64_EXEC=<路徑>' >&2; exit 1; }
	mkdir -p $(ARM64_OUT)
	GOARCH=amd64 ZERO_C_GOLDEN_DUMP=$(abspath $(ARM64_OUT))/plain-amd64.json $(GO) test -count=1 -run '^TestPlainLatticeGolden$$' ./core/decode
	GOARCH=arm64 ZERO_C_GOLDEN_COMPARE=$(abspath $(ARM64_OUT))/plain-amd64.json $(GO) test -count=1 $(if $(ARM64_EXEC),-exec $(ARM64_EXEC)) ./core/...

# ---- 系統安裝（Linux 發行版套件，#181）----
# make && make install PREFIX=/usr DESTDIR=<暫存根目錄>：把兩種外殼（Fcitx5、IBus）、引擎、0c-update、設定程式、
# 圖示、應用程式選單項目、字典與神經推論 worker 放到系統目錄，並放上 distribution.json（由套件管理員更新）。
# 不寫安裝收據、不建 systemd 單元、不碰任何家目錄；個人資料照舊在 ~/.local/share/zuin。路徑與相依見 platforms/linux-system/README.md。
PREFIX       ?= /usr/local
BINDIR       ?= $(PREFIX)/bin
LIBDIR       ?= $(PREFIX)/lib
LIBEXECDIR   ?= $(PREFIX)/libexec
DATAROOTDIR  ?= $(PREFIX)/share
MANDIR       ?= $(DATAROOTDIR)/man
DESTDIR      ?=
GO           ?= go
CARGO        ?= cargo
GOBUILDFLAGS ?= -trimpath
VERSION      ?= $(shell git describe --tags --match 'v[0-9]*' 2>/dev/null | sed 's/^v//')
# 字典：0c-ime 原始碼 tarball 的 assets/data（make assets）；也可指向套件或 0c-compile 的輸出。
DATA         ?= assets/data
FCITX5       ?= 1
IBUS         ?= 1
SETTINGS     ?= 1
# 已建好的設定程式（例如 scripts/build_settings_linux.py 的輸出）；空的時候以 cargo 建置。
SETTINGS_BIN ?=
# 模型配對清單（#180）：0c-ime 原始碼 tarball 的 models/pairing.lock.json，綁定 assets/data。0c-update 從 Hugging Face
# 下載模型後在本機配對，結果要等於這份清單；字典不是清單上的那一份（例如自己重建）時下載的模型不會啟用。
PAIRING_LOCK ?= models/pairing.lock.json
# MODEL_DOWNLOAD=0：關掉設定程式的「下載模型」與沒有模型時的提醒（distribution.json 的 model_download）。
MODEL_DOWNLOAD ?= 1
comma := ,

ZC_LIBEXEC   := $(LIBEXECDIR)/0c
ZC_SHARE     := $(DATAROOTDIR)/0c
SYSBUILD     := build/system
GO_MODULE    := $(shell $(GO) list -m 2>/dev/null)
GO_LDFLAGS   := -X main.buildVersion=$(VERSION) -X $(GO_MODULE)/internal/installs.LibexecDir=$(ZC_LIBEXEC) \
                -X $(GO_MODULE)/internal/installs.DataDir=$(ZC_SHARE) -X $(GO_MODULE)/internal/installs.BinDir=$(BINDIR)
# Fcitx5 只從自己的 addon 目錄載入外殼（Debian 是多架構的 /usr/lib/<triplet>/fcitx5）。PREFIX=/usr 時裝到那裡、
# addon 設定寫相對的 Library；其他 PREFIX 裝到 $(LIBDIR)/fcitx5，Library 寫絕對路徑（Fcitx5 不必另外設定）。
FCITX5_SYSTEM_ADDONDIR := $(shell pkg-config --variable=libdir Fcitx5Core 2>/dev/null)/fcitx5
FCITX5_ADDONDIR ?= $(if $(filter /usr,$(PREFIX)),$(FCITX5_SYSTEM_ADDONDIR),$(LIBDIR)/fcitx5)
FCITX5_LIBRARY  := $(if $(filter $(FCITX5_SYSTEM_ADDONDIR),$(FCITX5_ADDONDIR)),lib0c,$(FCITX5_ADDONDIR)/lib0c)
# ibus-daemon 只讀它自己的元件目錄（編譯時的 datadir/ibus/component，Debian 是 /usr/share/ibus/component；
# 設了 IBUS_COMPONENT_PATH 才讀別處），不看 PREFIX：PREFIX=/usr/local 時裝到 /usr/local/share 不會被讀到。
# 所以預設一律裝到 ibus 的目錄（pkg-config ibus-1.0 的 datadir；沒有 libibus-1.0-dev 時是 /usr/share）。
IBUS_DATADIR      := $(or $(shell pkg-config --variable=datadir ibus-1.0 2>/dev/null),/usr/share)
IBUS_COMPONENTDIR ?= $(IBUS_DATADIR)/ibus/component
SETTINGS_OUT := $(if $(SETTINGS_BIN),$(SETTINGS_BIN),$(SYSBUILD)/settings/release/0c-settings)
# man page 的日期：SOURCE_DATE_EPOCH（發行版建置會設，可重現）、HEAD 的 commit 時間，都沒有時用今天。
MAN_DATE ?= $(shell date -u -d @$(or $(SOURCE_DATE_EPOCH),$(shell git log -1 --format=%ct 2>/dev/null),$(shell date +%s)) +%Y-%m-%d)
# 0c-update 的命令列入口 $(BINDIR)/0c-update 是指向 libexec 的相對連結（同在 PREFIX 底下，DESTDIR 暫存樹裡也解得開）。
# PREFIX=~/.local 時那裡是官網安裝的 0c-update：不是指向我們的就不蓋掉、uninstall 也不刪。
ZC_UPDATE_LINK := $(DESTDIR)$(BINDIR)/0c-update
ours_link = [ -L $(ZC_UPDATE_LINK) ] && [ "$$(readlink -m $(ZC_UPDATE_LINK))" = "$$(readlink -m $(DESTDIR)$(ZC_LIBEXEC)/0c-update)" ]

# 從 .in 範本換掉路徑、版本後裝成 644，直接寫到安裝位置：install 不寫建置目錄，sudo make install 才不會留下 root 擁有的檔案。$(1) 範本、$(2) 安裝位置、$(3) sed 參數。
define install_template
install -d $(dir $(DESTDIR)$(2)) && sed $(3) $(1) > $(DESTDIR)$(2) && chmod 644 $(DESTDIR)$(2)
endef

.PHONY: build build-go build-neural build-fcitx5 build-settings install uninstall check-version

build: build-go build-neural $(if $(filter 1,$(FCITX5)),build-fcitx5) $(if $(filter 1,$(SETTINGS)),$(if $(SETTINGS_BIN),,build-settings))

check-version:
	@test -n '$(VERSION)' || { echo '請指定 VERSION（例如 make VERSION=0.2.3；沒有 git 時無法自動取得）' >&2; exit 1; }

# 0c-update、0c-ibus、0c-mcp 不依賴 C 函式庫（同官網套件）；0c-server 照官網套件以預設方式建置。
build-go: check-version
	@mkdir -p $(SYSBUILD)
	$(GO) build $(GOBUILDFLAGS) -ldflags '$(GO_LDFLAGS)' -o $(SYSBUILD)/0c-server ./cmd/0c-server
	$(foreach b,0c-update 0c-mcp $(if $(filter 1,$(IBUS)),0c-ibus),CGO_ENABLED=0 $(GO) build $(GOBUILDFLAGS) -ldflags '$(GO_LDFLAGS)' -o $(SYSBUILD)/$(b) ./cmd/$(b) &&) true

# 神經推論 worker（platforms/neural/qsel，C11＋pthreads）；0c-server 在自己旁邊（libexec）找到它。
build-neural:
	$(MAKE) -C platforms/neural/qsel BUILD=$(abspath $(SYSBUILD))/qsel $(abspath $(SYSBUILD))/qsel/0c-neural

build-fcitx5: check-version
	$(MAKE) -C platforms/linux-fcitx5 BUILD=$(abspath $(SYSBUILD))/fcitx5 SHELL_VERSION=$(VERSION) \
		ZC_SYSTEM_LIBEXECDIR=$(ZC_LIBEXEC) ZC_SYSTEM_DATADIR=$(ZC_SHARE) $(abspath $(SYSBUILD))/fcitx5/lib0c.so

build-settings: check-version
	cd platforms/settings && ZC_BUILD_VERSION=$(VERSION) ZC_SYSTEM_LIBEXECDIR=$(ZC_LIBEXEC) ZC_SYSTEM_BINDIR=$(BINDIR) \
		CARGO_TARGET_DIR=$(abspath $(SYSBUILD))/settings $(CARGO) build --release --locked --features tauri/custom-protocol

install: check-version
	@test -f '$(DATA)/manifest.json' || { echo '找不到字典 $(DATA)/manifest.json；以 DATA=<字典目錄> 指定（0c-ime 原始碼 tarball 在 assets/data）' >&2; exit 1; }
	@test -x $(SYSBUILD)/0c-server -a -x $(SYSBUILD)/qsel/0c-neural || { echo '請先執行 make build（以同樣的 PREFIX 與 VERSION）' >&2; exit 1; }
	install -Dm755 $(SYSBUILD)/0c-server $(DESTDIR)$(ZC_LIBEXEC)/0c-server
	install -Dm755 $(SYSBUILD)/0c-update $(DESTDIR)$(ZC_LIBEXEC)/0c-update
	install -Dm755 $(SYSBUILD)/qsel/0c-neural $(DESTDIR)$(ZC_LIBEXEC)/0c-neural
	install -Dm755 $(SYSBUILD)/0c-mcp $(DESTDIR)$(BINDIR)/0c-mcp
	@# 設定、詞彙、模型的命令列入口要打得到；程式本身留在 libexec，判斷系統安裝時會解開連結
	@if [ -e $(ZC_UPDATE_LINK) -o -L $(ZC_UPDATE_LINK) ] && ! { $(ours_link); }; then \
		echo '$(ZC_UPDATE_LINK) 已是別的 0c-update（例如官網安裝），不覆蓋；系統安裝的在 $(ZC_LIBEXEC)/0c-update' >&2; \
	else install -d $(DESTDIR)$(BINDIR) && ln -sfr $(DESTDIR)$(ZC_LIBEXEC)/0c-update $(ZC_UPDATE_LINK); fi
	$(foreach m,0c-update 0c-mcp,$(call install_template,platforms/linux-system/man/$(m).1.in,$(MANDIR)/man1/$(m).1,-e 's|@VERSION@|$(VERSION)|g' -e 's|@DATE@|$(MAN_DATE)|g') &&) true
	install -d $(DESTDIR)$(ZC_SHARE)/data
	cp -R --no-preserve=mode,ownership '$(DATA)/.' $(DESTDIR)$(ZC_SHARE)/data/
	chmod -R u=rwX,go=rX $(DESTDIR)$(ZC_SHARE)/data
ifneq ($(wildcard $(PAIRING_LOCK)),)
	install -Dm644 '$(PAIRING_LOCK)' $(DESTDIR)$(ZC_SHARE)/neural/pairing.lock.json
	@grep -q "$$(sha256sum '$(DATA)/manifest.json' | cut -d' ' -f1)" '$(PAIRING_LOCK)' || echo '注意：$(PAIRING_LOCK) 不是 $(DATA) 的配對清單，下載的模型不會啟用' >&2
else
	@echo '沒有 $(PAIRING_LOCK)，不提供下載模型（以 PAIRING_LOCK= 指定配對清單，見 scripts/pairing_lock.py）' >&2
endif
	printf '{"schema":1,"updates":"package-manager","version":"%s"$(if $(filter 0,$(MODEL_DOWNLOAD)),$(comma)"model_download":false)}\n' '$(VERSION)' > $(DESTDIR)$(ZC_SHARE)/distribution.json
	chmod 644 $(DESTDIR)$(ZC_SHARE)/distribution.json
	$(foreach i,0c-zhuyin 0c-english,install -Dm644 platforms/linux-fcitx5/icons/$(i).svg $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/scalable/status/$(i).svg &&) true
ifeq ($(FCITX5),1)
	install -Dm644 $(SYSBUILD)/fcitx5/lib0c.so $(DESTDIR)$(FCITX5_ADDONDIR)/lib0c.so
	$(call install_template,platforms/linux-fcitx5/0c-addon.conf,$(DATAROOTDIR)/fcitx5/addon/0c.conf,'s|^Library=lib0c$$|Library=$(FCITX5_LIBRARY)|')
	install -Dm644 platforms/linux-fcitx5/0c-im.conf $(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod/zuin.conf
endif
ifeq ($(IBUS),1)
	install -Dm755 $(SYSBUILD)/0c-ibus $(DESTDIR)$(ZC_LIBEXEC)/0c-ibus
	$(call install_template,platforms/linux-ibus/0c.xml.in,$(IBUS_COMPONENTDIR)/0c.xml,-e 's|@LIBEXECDIR@|$(ZC_LIBEXEC)|g' -e 's|@DATAROOTDIR@|$(DATAROOTDIR)|g')
endif
ifeq ($(SETTINGS),1)
	install -Dm755 $(SETTINGS_OUT) $(DESTDIR)$(BINDIR)/0c-settings
	install -Dm644 platforms/settings/icons/128x128.png $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/128x128/apps/0c-settings.png
	$(call install_template,platforms/settings/0c-settings.desktop.in,$(DATAROOTDIR)/applications/0c-settings.desktop,'s|@BINDIR@|$(BINDIR)|g')
endif

uninstall:
	if $(ours_link); then rm -f $(ZC_UPDATE_LINK); fi
	rm -f $(DESTDIR)$(ZC_LIBEXEC)/0c-server $(DESTDIR)$(ZC_LIBEXEC)/0c-update $(DESTDIR)$(ZC_LIBEXEC)/0c-ibus $(DESTDIR)$(ZC_LIBEXEC)/0c-neural \
	      $(DESTDIR)$(BINDIR)/0c-mcp $(DESTDIR)$(BINDIR)/0c-settings $(DESTDIR)$(ZC_SHARE)/distribution.json \
	      $(DESTDIR)$(MANDIR)/man1/0c-update.1 $(DESTDIR)$(MANDIR)/man1/0c-mcp.1 \
	      $(DESTDIR)$(ZC_SHARE)/neural/pairing.lock.json \
	      $(DESTDIR)$(FCITX5_ADDONDIR)/lib0c.so $(DESTDIR)$(DATAROOTDIR)/fcitx5/addon/0c.conf \
	      $(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod/zuin.conf $(DESTDIR)$(IBUS_COMPONENTDIR)/0c.xml \
	      $(DESTDIR)$(DATAROOTDIR)/applications/0c-settings.desktop $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/128x128/apps/0c-settings.png \
	      $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/scalable/status/0c-zhuyin.svg $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/scalable/status/0c-english.svg
	rm -rf $(DESTDIR)$(ZC_SHARE)/data
	-rmdir $(DESTDIR)$(ZC_SHARE)/neural $(DESTDIR)$(ZC_SHARE) $(DESTDIR)$(ZC_LIBEXEC) 2>/dev/null
	-rmdir $(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod $(DESTDIR)$(DATAROOTDIR)/fcitx5/addon 2>/dev/null # 只刪空的：install 時建了，別的套件的檔案還在就留著
