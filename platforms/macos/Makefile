ROOT := ../..
# 建哪一套輸入法（docs/zigen-product.md）：預設是靈犀注音，PRODUCT=zigen 是靈犀字根。輸出目錄分開，物件不混用。
# 名稱與 internal/product 相同，由那裡的 macos_test.go 核對；RES 底下是 Info.plist、UpdateAgent.plist、Resources 等有識別碼的檔案。
PRODUCT ?=
ifeq ($(PRODUCT),zigen)
ID := 0c-zigen
AGENT := com.biggo.zigen.update
ENTRY := 要用的輸入法（靈犀倉頡、靈犀速成等）
BUILD := build/zigen
RES := zigen
ICONS := Icon/0c-cangjie.tiff Icon/0c-quick.tiff Icon/0c-array.tiff Icon/0c-dayi.tiff Icon/0c-lingmi.tiff Icon/0c-table.tiff
APP_ICON := Icon/AppIcon-zigen.icns
else ifeq ($(PRODUCT),)
ID := 0c
AGENT := com.biggo.0c.update
ENTRY := 靈犀注音
BUILD := build
RES := .
ICONS := Icon/0c.tiff
APP_ICON := Icon/AppIcon.icns
else
$(error PRODUCT 只能是空的（靈犀注音）或 zigen（靈犀字根）)
endif
APP := $(BUILD)/$(ID).app
LAUNCHER := $(ID)-settings-launcher
DATA_DIR ?= $(abspath $(ROOT)/build/data)
# scripts/prepare_neural.py --platform macos-<arm64|amd64> 的輸出；空值則不內附神經模型（退回統計引擎）。
NEURAL_DIR ?=
# App 內附的 0c-update（自動更新排程以 SMAppService 執行它，見 Sources/UpdateAgent.swift）；空值則不內附排程。
UPDATER ?=
# 只支援 stdio 的 AI 工具用的轉接 0c-mcp（#126），放在 Contents/MacOS/0c-mcp；空值則不內附。
MCP ?=
# scripts/build_settings_macos.py 產生的 0c-settings.app（設定程式）；內附在 Contents/Helpers/，空值則不內附。
SETTINGS_APP ?=
# 排程喚起間隔（秒）；查詢頻率由協調器決定。E2E 建置用 60。
AGENT_INTERVAL ?= 900
SWIFTC ?= xcrun swiftc
# 目標架構：arm64 或 x86_64（Apple Silicon 交叉編譯 Intel 版）。外殼與引擎使用同一個目標架構。
ARCH ?= $(shell uname -m)
NATIVE_BUILD := $(abspath $(BUILD))/native-$(ARCH)
SWIFTFLAGS := -swift-version 5 -O -target $(ARCH)-apple-macosx13.0 $(if $(PRODUCT),-D ZIGEN)
SHARED := Sources/Product.swift Sources/Protocol.swift Sources/InputKind.swift Sources/MarkedText.swift Sources/EngineClient.swift Sources/CandidateSize.swift Sources/KeyMapping.swift Sources/ModelStatus.swift Sources/CaretGeometry.swift Sources/RequestQueue.swift Sources/SecureInputPolicy.swift Sources/RightShift.swift Sources/FloatingComposition.swift Sources/CaretText.swift

.PHONY: all app server test test-zigen zigen-rules zigen-sources test-controller-recovery test-floating test-request-queue test-input-source test-retire test-secure-input test-ui test-update-ui test-update-notification test-notification-permission test-update-agent test-shell-probe test-settings-launcher data-basic install clean icon
all: app

$(BUILD)/$(ID): $(wildcard Sources/*.swift)
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework InputMethodKit -framework Carbon -framework IOKit -framework ServiceManagement -framework UserNotifications $^ -o $@

$(BUILD)/$(LAUNCHER): Sources/Product.swift SettingsLauncher/Launcher.swift SettingsLauncher/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework CoreServices $^ -o $@

ifneq ($(strip $(SETTINGS_APP)),)
app: $(BUILD)/$(LAUNCHER)
endif

server:
	$(MAKE) -C $(ROOT) native-server NATIVE_OUT=$(NATIVE_BUILD) NATIVE_CFLAGS="-target $(ARCH)-apple-macosx13.0" NATIVE_VERSION=$(or $(NATIVE_VERSION),$(BUILD_VERSION),dev) PRODUCT=$(PRODUCT)
	cp $(NATIVE_BUILD)/0c-server $(BUILD)/$(ID)-server.tmp && mv $(BUILD)/$(ID)-server.tmp $(BUILD)/$(ID)-server

.PHONY: toy-data
toy-data:
	cd $(ROOT) && go run scripts/native_toy.go $(abspath $(BUILD))/toy

# Data is explicitly selected; never silently package the toy test dictionary.
app: $(BUILD)/$(ID) server $(RES)/Info.plist $(ICONS) $(APP_ICON) $(RES)/UpdateAgent.plist
	test -f "$(DATA_DIR)/manifest.json"$(if $(PRODUCT), && test -f "$(DATA_DIR)/zigen/manifest.json")
	@mkdir -p "$(APP)/Contents/MacOS" "$(APP)/Contents/Resources"
	rm -rf "$(APP)/Contents/MacOS"
	mkdir -p "$(APP)/Contents/MacOS"
	cp $(BUILD)/$(ID) $(BUILD)/$(ID)-server "$(APP)/Contents/MacOS/"
	rm -rf "$(APP)/Contents/Library" "$(APP)/Contents/Helpers" "$(APP)/Contents/Resources"/*.tiff
	if [ -n "$(SETTINGS_APP)" ]; then \
	  test -f "$(SETTINGS_APP)/Contents/MacOS/$(ID)-settings" && \
	  mkdir -p "$(APP)/Contents/Helpers" "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/MacOS" "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/Resources" && \
	  ditto "$(SETTINGS_APP)" "$(APP)/Contents/Helpers/$(ID)-settings.app" && \
	  cp $(BUILD)/$(LAUNCHER) "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/MacOS/" && \
	  cp $(RES)/SettingsLauncher/Info.plist "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/Info.plist" && \
	  { [ -z "$(BUNDLE_VERSION)" ] || { plutil -replace CFBundleVersion -string "$(BUNDLE_VERSION)" "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/Info.plist" && \
	    plutil -replace CFBundleShortVersionString -string "$(SHORT_VERSION)" "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/Info.plist"; }; } && \
	  cp $(APP_ICON) "$(APP)/Contents/Helpers/$(LAUNCHER).app/Contents/Resources/AppIcon.icns" && \
	  codesign --force --sign - "$(APP)/Contents/Helpers/$(LAUNCHER).app"; fi
	if [ -n "$(UPDATER)" ]; then \
	  cp "$(UPDATER)" "$(APP)/Contents/MacOS/$(ID)-update" && \
	  mkdir -p "$(APP)/Contents/Library/LaunchAgents" && \
	  sed 's/@INTERVAL@/$(AGENT_INTERVAL)/' $(RES)/UpdateAgent.plist > "$(APP)/Contents/Library/LaunchAgents/$(AGENT).plist" && \
	  plutil -lint "$(APP)/Contents/Library/LaunchAgents/$(AGENT).plist"; fi
	if [ -n "$(MCP)" ]; then cp "$(MCP)" "$(APP)/Contents/MacOS/0c-mcp"; fi
	cp $(RES)/Info.plist "$(APP)/Contents/Info.plist"
	# 版本號由打包程式給（scripts/macos_version.py）：CFBundleVersion 隨版本遞增，LaunchServices 才不會開到備份裡的舊 App（#77）；
	# ZCBuildVersion 是完整版本，外殼用它判斷自己是不是更新目標。開發建置不給，維持 Info.plist 的預設值。
	if [ -n "$(BUNDLE_VERSION)" ]; then \
	  plutil -replace CFBundleVersion -string "$(BUNDLE_VERSION)" "$(APP)/Contents/Info.plist" && \
	  plutil -replace CFBundleShortVersionString -string "$(SHORT_VERSION)" "$(APP)/Contents/Info.plist"; fi
	if [ -n "$(BUILD_VERSION)" ]; then plutil -replace ZCBuildVersion -string "$(BUILD_VERSION)" "$(APP)/Contents/Info.plist"; fi
	cp $(ICONS) "$(APP)/Contents/Resources/"
	cp $(APP_ICON) "$(APP)/Contents/Resources/AppIcon.icns"
	for l in $(RES)/Resources/*.lproj; do mkdir -p "$(APP)/Contents/Resources/$$(basename $$l)" && cp $$l/InfoPlist.strings "$(APP)/Contents/Resources/$$(basename $$l)/"; done
	rm -rf "$(APP)/Contents/Resources/data" "$(APP)/Contents/Resources/neural"
	ditto "$(DATA_DIR)" "$(APP)/Contents/Resources/data"
	if [ -n "$(NEURAL_DIR)" ]; then test -f "$(NEURAL_DIR)/select/manifest.json" && ditto "$(NEURAL_DIR)" "$(APP)/Contents/Resources/neural"; fi
	plutil -lint "$(APP)/Contents/Info.plist"
	codesign --force --sign - "$(APP)/Contents/MacOS/$(ID)-server"
	if [ -n "$(UPDATER)" ]; then codesign --force --sign - "$(APP)/Contents/MacOS/$(ID)-update"; fi
	if [ -n "$(MCP)" ]; then codesign --force --sign - "$(APP)/Contents/MacOS/0c-mcp"; fi
	codesign --force --sign - "$(APP)"
	codesign --verify --strict "$(APP)"

# 選單列圖示由 Icon/make_icon.swift 產生，產物 Icon/0c.tiff 隨原始碼保存；改圖時重跑。
# App 圖示 Icon/AppIcon.icns 由 Icon/make_app_icon.swift 產生（同官網 favicon），同樣隨原始碼保存。
icon:
	@mkdir -p $(BUILD)
	swift Icon/make_icon.swift 注 Icon/0c.tiff $(BUILD)/icon-preview.png
	swift Icon/make_icon.swift 倉 Icon/0c-cangjie.tiff $(BUILD)/icon-cangjie-preview.png
	swift Icon/make_icon.swift 速 Icon/0c-quick.tiff $(BUILD)/icon-quick-preview.png
	swift Icon/make_icon.swift 列 Icon/0c-array.tiff $(BUILD)/icon-array-preview.png
	swift Icon/make_icon.swift 易 Icon/0c-dayi.tiff $(BUILD)/icon-dayi-preview.png
	swift Icon/make_icon.swift 米 Icon/0c-lingmi.tiff $(BUILD)/icon-lingmi-preview.png
	swift Icon/make_icon.swift 自 Icon/0c-table.tiff $(BUILD)/icon-table-preview.png

data-basic:
	cd $(ROOT) && go run ./cmd/0c-compile -bigram '' -out build/macos-basic-data

$(BUILD)/integration-test: $(SHARED) Tests/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework Carbon $^ -o $@

test: $(BUILD)/integration-test server toy-data test-input-source test-request-queue test-retire test-secure-input test-controller-recovery test-zigen test-floating test-notification-permission test-update-agent test-shell-probe
	$(BUILD)/integration-test "$(abspath $(BUILD)/0c-server)" "$(abspath $(BUILD))/toy"
	cd $(ROOT) && ZC_NATIVE_BIN="$(abspath $(BUILD))" go test -count=1 -run '^Test(VocabOffline|PersonalResetNative)' ./cmd/0c-update
	cd $(ROOT) && ZC_NATIVE_BIN="$(abspath $(BUILD))" go test -tags nativegolden -count=1 ./cmd/0c-cli ./cmd/0c-reading-eval ./cmd/0c-cross-eval ./cmd/0c-context-recall-eval ./cmd/0c-context-eval ./cmd/0c-recall-eval ./cmd/0c-incremental-cases ./cmd/0c-single-gate ./cmd/0c-personal-sim ./cmd/0c-personal-eval ./cmd/0c-eval ./cmd/0c-fuzzy-eval ./internal/fuzzyeval ./internal/nativeinput ./internal/eval ./internal/datapack ./core/behavior
	cd $(ROOT) && ZC_NATIVE_BIN="$(abspath $(BUILD))" go test -tags nativegolden -count=1 -run '^TestPortFuzzyEval$$' ./internal/nativecheck

# Same controller/IPC implementation with headless host adapters; no IMK
# registration, desktop event injection, installation or real user data.
$(BUILD)/controller-recovery/InputController.swift: Sources/InputController.swift Tests/ControllerRecovery/prepare.py
	@mkdir -p "$(dir $@)"
	python3 Tests/ControllerRecovery/prepare.py $< $@

$(BUILD)/controller-recovery-test: $(filter-out Sources/ModelStatus.swift,$(SHARED)) $(BUILD)/controller-recovery/InputController.swift Tests/ControllerRecovery/Host.swift Tests/ControllerRecovery/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework Carbon $^ -o $@

test-controller-recovery: $(BUILD)/controller-recovery-test server toy-data
	python3 Tests/ControllerRecovery/run.py "$(abspath $(BUILD)/0c-server)" "$(abspath $(BUILD))/toy" "$(abspath $(BUILD)/controller-recovery-test)"

# 靈犀字根：以 PRODUCT=zigen 建置，物件在 build/zigen。
test-zigen:
	$(MAKE) PRODUCT=zigen zigen-rules zigen-sources test-update-ui

# 倉頡與速成的規則、切換與引擎開不了時的行為：同樣用正式的控制器與私有引擎。
$(BUILD)/rules-test: $(filter-out Sources/ModelStatus.swift,$(SHARED)) $(BUILD)/controller-recovery/InputController.swift Tests/ControllerRecovery/Host.swift Tests/Zigen/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework Carbon $^ -o $@

zigen-rules: $(BUILD)/rules-test server toy-data
	python3 Tests/Zigen/run.py "$(abspath $(BUILD)/$(ID)-server)" "$(abspath $(BUILD))/toy" "$(abspath $(BUILD)/rules-test)"

$(BUILD)/sources-test: Sources/Product.swift Sources/InputKind.swift Sources/InputSourceLookup.swift Tests/Zigen/InputSource/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

zigen-sources: $(BUILD)/sources-test
	$(BUILD)/sources-test $(RES)/Info.plist

# 浮動組字的判斷（#84）與診斷計數檔（#266）：純邏輯與暫存目錄，不碰 IMK 或使用者資料。
$(BUILD)/floating-test: Sources/Product.swift Sources/FloatingComposition.swift Sources/ShellStats.swift Tests/Floating/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-floating: $(BUILD)/floating-test
	$(BUILD)/floating-test

# 安全輸入被背景程式卡住的判斷（#349）：純邏輯，不讀系統狀態、不跳視窗。
$(BUILD)/secure-input-test: Sources/Product.swift Sources/SecureInputPolicy.swift Sources/SecureInputWatch.swift Tests/SecureInput/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-secure-input: $(BUILD)/secure-input-test
	$(BUILD)/secure-input-test

$(BUILD)/request-queue-test: Sources/Protocol.swift Sources/RequestQueue.swift Tests/RequestQueue/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-request-queue: $(BUILD)/request-queue-test
	$(BUILD)/request-queue-test

$(BUILD)/retire-test: Sources/Product.swift Sources/Retire.swift Sources/Handover.swift Tests/Retire/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-retire: $(BUILD)/retire-test
	$(BUILD)/retire-test

$(BUILD)/input-source-test: Sources/Product.swift Sources/InputKind.swift Sources/InputSourceLookup.swift Tests/InputSource/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-input-source: $(BUILD)/input-source-test
	$(BUILD)/input-source-test

$(BUILD)/presentation-test: Sources/Protocol.swift Sources/MarkedText.swift Sources/CandidateSize.swift Sources/CandidatePanel.swift Tests/Presentation/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit $^ -o $@

test-ui: $(BUILD)/presentation-test
	$(BUILD)/presentation-test

$(BUILD)/update-menu-test: Sources/Product.swift Sources/UpdateMenu.swift Tests/UpdateMenu/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit $^ -o $@

test-update-ui: $(BUILD)/update-menu-test
	$(BUILD)/update-menu-test

$(BUILD)/update-notification-test: Sources/Product.swift Sources/UpdateMenu.swift Sources/NotificationPermission.swift Sources/UpdateNotification.swift Tests/UpdateNotification/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework UserNotifications $^ -o $@

test-update-notification: $(BUILD)/update-notification-test
	$(BUILD)/update-notification-test

# 通知權限什麼時候正式詢問（#350）：純邏輯與暫存檔，不呼叫通知中心。
$(BUILD)/notification-permission-test: Sources/Product.swift Sources/NotificationPermission.swift Tests/NotificationPermission/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework UserNotifications $^ -o $@

test-notification-permission: $(BUILD)/notification-permission-test
	$(BUILD)/notification-permission-test

# 背景排程的每日檢查（#391）：SMAppService 與通知換成假的，查詢卡住時主執行緒照常、不重入；不碰系統的背景項目服務。
$(BUILD)/update-agent-test: Sources/Product.swift Sources/UpdateAgent.swift Sources/Handover.swift Sources/UpdateMenu.swift Sources/NotificationPermission.swift Sources/UpdateNotification.swift Tests/UpdateAgent/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework ServiceManagement -framework UserNotifications $^ -o $@

test-update-agent: $(BUILD)/update-agent-test
	$(BUILD)/update-agent-test

# 輸入法程式有沒有回應（#393）：自己開假的 NSConnection 服務（正常／主執行緒卡住），不碰真的輸入法或系統設定。
$(BUILD)/shell-probe-test: Sources/ShellProbe.swift Tests/ShellProbe/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) $^ -o $@

test-shell-probe: $(BUILD)/shell-probe-test
	$(BUILD)/shell-probe-test

$(BUILD)/settings-launcher-test: Sources/Product.swift SettingsLauncher/Launcher.swift Tests/SettingsLauncher/main.swift
	@mkdir -p $(BUILD)
	$(SWIFTC) $(SWIFTFLAGS) -framework AppKit -framework CoreServices $^ -o $@

test-settings-launcher: $(BUILD)/settings-launcher-test
	$(BUILD)/settings-launcher-test

# First install only. Updating a running input method needs a logout/relogin.
install: app
	test ! -e "$(HOME)/Library/Input Methods/$(ID).app"
	$(if $(PRODUCT),,test ! -e "$(HOME)/Library/Input Methods/Zuin.app")
	mkdir -p "$(HOME)/Library/Input Methods"
	ditto "$(APP)" "$(HOME)/Library/Input Methods/$(ID).app"
	@echo "已安裝。登出再登入，在系統設定 → 鍵盤 → 文字輸入 → 編輯加入 $(ENTRY)。"

clean:
	rm -rf $(BUILD)
