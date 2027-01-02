.PHONY: help assets upgrade test-zigen test-upgrade test-release test-source-release test-sim test-arm64 native-core native-server native-api native-drivers test-native-regression test-native-golden test-native test-native-asan
.PHONY: test-fast test-integration test-go test-vet native-golden-drivers test-native-run
.DEFAULT_GOAL := help

PULL ?= 1

help:
	@echo 'make assets           下載與這份原始碼相符的字典與模型（RELEASE=vX.Y.Z 指定版本，MODELS=0 只取字典）'
	@echo 'make upgrade          更新已安裝的 Linux Fcitx5 輸入法（含 git pull）'
	@echo 'make upgrade PULL=0   使用目前工作目錄，略過 git pull'
	@echo 'make test-fast        增量建置並跑輸入回歸，可用 FAST_RUN 和 FAST_PKGS 指定案例與套件'
	@echo 'make test-integration 整合後跑 go test ./...、go vet ./... 與一般 C 核心回歸'
	@echo 'make test-upgrade     驗證升級流程及舊版更新器相容性'
	@echo 'make test-release     驗證打包與隔離安裝／回復、C 核心對照、神經推論與 ASan／fuzz'
	@echo 'make test-zigen       靈犀字根（-tags zigen）的編譯檢查與專屬測試'
	@echo 'make test-source-release  驗證 GitHub 原始碼與模型 tarball 流程'
	@echo 'make test-arm64       在 arm64（qemu 或 Apple Silicon）跑 core 測試並對照 amd64 的解碼結果'
	@echo 'make native-core      建置移植中的 C17 靜態函式庫（不切換桌面引擎）'
	@echo 'make native-api        建置提供本機詞庫 API 的 0c-update（PRODUCT=zigen 是 0c-zigen-update）'
	@echo 'make native-cli        建置 C 引擎、CLI 與離線評測工具，輸出到 build/native'
	@echo 'make native-server     建置 Unix 的 C17 常駐引擎，輸出到 build/native'
	@echo 'make test-native-golden  用固定指令與預期回覆重播 C 引擎，不連入 Go 選字邏輯'
	@echo 'make test-native-regression  僅用 C 核心執行固定回歸案例'
	@echo 'make test-native      以相同按鍵與詞庫比對 C17 核心和 Go 實作（PRODUCT=zigen 測靈犀字根的引擎）'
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

# 建哪一套輸入法（internal/product）：預設是靈犀注音，PRODUCT=zigen 是靈犀字根。輸出目錄分開，物件不混用。
PRODUCT ?=
ifneq ($(filter-out zigen,$(PRODUCT)),)
$(error PRODUCT 只能是空的（靈犀注音）或 zigen（靈犀字根）)
endif
# 靈犀字根和靈犀注音共用程式碼：三個平台都要編得過，再跑只屬於它的測試。
test-zigen:
	GOOS=linux $(GO) vet -tags zigen ./cmd/... ./internal/...
	GOOS=windows CGO_ENABLED=0 $(GO) build -tags zigen -o /dev/null ./cmd/0c-update
	GOOS=darwin CGO_ENABLED=0 $(GO) build -tags zigen -o /dev/null ./cmd/0c-update
	$(GO) test -tags zigen -run 'Zigen|HeaderMatches' ./cmd/... ./internal/...
	$(MAKE) PRODUCT=zigen native-golden-drivers
	ZC_NATIVE_BIN="$(abspath build/native-zigen)" $(GO) test -tags zigen -run "^TestZigenVocabOffline$$" ./cmd/0c-update
	ZC_NATIVE_BIN="$(abspath build/native-zigen)" $(GO) test -tags zigen,nativegolden -run "^TestZigen(DoubleBackspace|GuessCommit)" ./internal/nativecheck

PRODUCT_CPPFLAGS := $(if $(PRODUCT),-DZC_PRODUCT_ZIGEN) -Iinternal/product
PRODUCT_GOFLAGS  := $(if $(PRODUCT),-tags $(PRODUCT))
# 測試要和引擎用同一個產品標籤，預期值才對得上。
comma := ,
PRODUCT_TEST_TAG := $(addprefix $(comma),$(PRODUCT))
NATIVE_OUT ?= build/native$(addprefix -,$(PRODUCT))
NATIVE_FLAGS = -std=c17 -O2 -Wall -Wextra -pedantic $(CPPFLAGS) $(CFLAGS) $(NATIVE_CFLAGS)
NATIVE_LIB = $(NATIVE_OUT)/lib0c-core.a
NATIVE_OBJ = $(addprefix $(NATIVE_OUT)/,binfmt.o unicode.o custom.o custom_edit.o custom_keys.o zhuyin.o nine.o nine_segment.o spatial.o merge.o predict.o output.o zhconv.o pinyin.o roots.o zigen.o cangjie.o zhuyin_keys.o lexicon.o lm.o personal.o store.o learn.o learned.o habits.o english.o mixed.o prune.o charfreq.o fuzzy.o phonetic.o symbols.o palette.o grapheme.o tokens.o punctuate.o sequence.o nbest.o rerank.o engine.o vocab_query.o preedit.o input_style.o literal_tail.o session.o user_json.o yyjson.o adapt.o decode.o repeat.o prefix.o candidates.o)

native-core: $(NATIVE_LIB)

NATIVE_JSON = core/native/third_party/yyjson
NATIVE_JSON_FLAGS = -DYYJSON_DISABLE_UTILS=1 -DYYJSON_DISABLE_INCR_READER=1
$(NATIVE_OUT)/input_style.o $(NATIVE_OUT)/palette.o $(NATIVE_OUT)/custom.o $(NATIVE_OUT)/custom_edit.o $(NATIVE_OUT)/user_json.o $(NATIVE_OUT)/tokens.o $(NATIVE_OUT)/yyjson.o: NATIVE_FLAGS += $(NATIVE_JSON_FLAGS)
$(NATIVE_OUT)/yyjson.o: $(NATIVE_JSON)/yyjson.c $(NATIVE_JSON)/yyjson.h
	@mkdir -p $(NATIVE_OUT)
	$(CC) $(NATIVE_FLAGS) -c $< -o $@

$(NATIVE_OUT)/input_style.o $(NATIVE_OUT)/palette.o $(NATIVE_OUT)/custom.o $(NATIVE_OUT)/custom_edit.o $(NATIVE_OUT)/user_json.o $(NATIVE_OUT)/tokens.o: $(NATIVE_JSON)/yyjson.h

$(NATIVE_OUT)/alnum.inc: core/english/alnum.tsv
	@mkdir -p $(NATIVE_OUT)
	awk -F '\t' '/^#/ || !NF {next} $$1 !~ /^[a-z0-9]+$$/ || $$2 !~ /^(literal|keys)$$/ {exit 1} {printf "{\"%s\",%s},\n", $$1, ($$2=="literal" ? "TOKEN" : "KEYS")}' $< > $@.tmp && mv $@.tmp $@

$(NATIVE_OUT)/zhconv.inc: scripts/native_zhconv_table.py $(wildcard internal/simplified/opencc/*.txt)
	@mkdir -p $(NATIVE_OUT)
	python3 $< $@.tmp && mv $@.tmp $@

$(NATIVE_OUT)/zhconv.o: $(NATIVE_OUT)/zhconv.inc
$(NATIVE_OUT)/zhconv.o: NATIVE_FLAGS += -I$(NATIVE_OUT)

$(NATIVE_OUT)/mixed.o: $(NATIVE_OUT)/alnum.inc
$(NATIVE_OUT)/mixed.o: NATIVE_FLAGS += -I$(NATIVE_OUT)

$(NATIVE_OUT)/%.o: core/native/%.c $(wildcard core/native/*.h)
	@mkdir -p $(NATIVE_OUT)
	$(CC) $(NATIVE_FLAGS) -c $< -o $@

$(NATIVE_LIB): $(NATIVE_OBJ)
	$(AR) rcs $@ $^

native-drivers: native-server native-api $(NATIVE_OUT)/0c-server-sync $(NATIVE_OUT)/ipc $(NATIVE_OUT)/save_schedule $(NATIVE_OUT)/custom $(NATIVE_OUT)/neural $(NATIVE_OUT)/compose $(NATIVE_OUT)/lookup $(NATIVE_OUT)/decode

NATIVE_DATA = internal/nativedata/data.c internal/nativedata/unseal.c
NATIVE_HOST = internal/nativedata/files.c internal/nativeneural/worker.c internal/nativeneural/process_posix.c internal/nativeneural/package.c internal/nativeneural/digest.c
# i386 的 readdir 也可能收到 64 位元目錄偏移量。服務和測試程式統一使用相同的檔案介面。
NATIVE_HOST_FLAGS = $(NATIVE_FLAGS) -D_FILE_OFFSET_BITS=64 $(NATIVE_JSON_FLAGS) $(PRODUCT_CPPFLAGS) -UNDEBUG -Icore/native -Iinternal/nativeneural -Iinternal/nativedata

# 增量建置也要在編譯器、旗標或建置規則變更後重建。
$(NATIVE_OUT)/build.flags: export BUILD_CONFIG := $(CC)|$(AR)|$(NATIVE_HOST_FLAGS)|$(LDFLAGS)
$(NATIVE_OUT)/build.flags: native-version-check
	@mkdir -p $(NATIVE_OUT)
	@printf '%s\n' "$$BUILD_CONFIG" > $@.tmp && { cmp -s $@.tmp $@ && rm $@.tmp || mv $@.tmp $@; }

$(NATIVE_OBJ): Makefile $(NATIVE_OUT)/build.flags

NATIVE_USER = internal/nativeuser/writer.c internal/nativeuser/user_file.c internal/nativeuser/save_schedule.c
NATIVE_IPC = internal/nativeipc/api.c internal/nativeipc/service.c internal/nativeipc/settings.c internal/nativeipc/table.c internal/nativeipc/ipc.c internal/nativeipc/request.c internal/nativeipc/vocab.c internal/nativeipc/vocab_edit.c internal/nativeipc/vocab_learning.c internal/nativeipc/vocab_query.c internal/nativeipc/snapshot.c internal/nativeipc/unix.c
NATIVE_SERVICE = $(NATIVE_IPC) $(NATIVE_USER) $(wildcard internal/nativeuser/*.h internal/nativeipc/*.h internal/nativedata/*.h) $(NATIVE_DATA) internal/nativedata/files.c internal/nativeneural/digest.c internal/nativeneural/digest.h $(NATIVE_LIB)
NATIVE_VERSION ?= dev
native-api:
	@mkdir -p $(NATIVE_OUT)
	CGO_ENABLED=0 $(GO) build $(PRODUCT_GOFLAGS) -o $(NATIVE_OUT)/$(if $(PRODUCT),0c-$(PRODUCT),0c)-update ./cmd/0c-update

NATIVE_CLI_PACKAGES = ./cmd/0c-cli ./cmd/0c-reading-eval ./cmd/0c-cross-eval ./cmd/0c-context-recall-eval ./cmd/0c-context-eval ./cmd/0c-recall-eval ./cmd/0c-incremental-cases ./cmd/0c-single-gate ./cmd/0c-personal-sim ./cmd/0c-personal-eval ./cmd/0c-eval ./cmd/0c-fuzzy-eval
.PHONY: native-cli test-native-deps
native-cli: native-server
	$(GO) build -o $(NATIVE_OUT)/ $(NATIVE_CLI_PACKAGES)

native-server: $(NATIVE_OUT)/0c-server
# 版本變更時即使原始碼沒動也要重新建置。
.PHONY: native-version-check
$(NATIVE_OUT)/server.version: native-version-check
	@mkdir -p $(NATIVE_OUT)
	@printf '%s\n' '$(NATIVE_VERSION)' '$(ZC_LIBEXEC)' '$(ZC_SHARE)' '$(PRODUCT)' > $@.tmp && { cmp -s $@.tmp $@ && rm $@.tmp || mv $@.tmp $@; }

$(NATIVE_OUT)/0c-server $(NATIVE_OUT)/0c-server-sync: $(NATIVE_OUT)/server.version $(wildcard cmd/0c-server/native/*.[ch]) \
		$(NATIVE_SERVICE) $(NATIVE_HOST) internal/nativeneural/supervisor.c $(wildcard internal/nativeneural/*.h) internal/product/product.h
	$(CC) $(NATIVE_HOST_FLAGS) -Iinternal/nativeipc -Iinternal/nativeuser $(if $(filter 0c-server-sync,$(@F)),-DZC_E2E_TEST) '-DZC_BUILD_VERSION="$(NATIVE_VERSION)"' '-DZC_SYSTEM_LIBEXECDIR="$(ZC_LIBEXEC)"' '-DZC_SYSTEM_DATADIR="$(ZC_SHARE)"' -pthread $(filter %.c,$^) $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

$(NATIVE_OUT)/ipc: internal/nativecheck/testdata/ipc.c $(NATIVE_SERVICE)
	$(CC) $(NATIVE_HOST_FLAGS) -Iinternal/nativeipc -Iinternal/nativeuser $(filter %.c,$^) $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

$(NATIVE_OUT)/neural: internal/nativecheck/testdata/neural.c internal/nativecheck/testdata/entry.h $(NATIVE_HOST) internal/nativeneural/supervisor.c $(wildcard internal/nativeneural/*.h internal/nativedata/*.h) $(NATIVE_LIB)
	$(CC) $(NATIVE_HOST_FLAGS) $< $(NATIVE_HOST) internal/nativeneural/supervisor.c -pthread $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

$(NATIVE_OUT)/save_schedule: internal/nativecheck/testdata/save_schedule.c internal/nativeuser/save_schedule.c internal/nativeuser/save_schedule.h
	@mkdir -p $(NATIVE_OUT)
	$(CC) $(NATIVE_FLAGS) -UNDEBUG -Iinternal/nativeuser $< internal/nativeuser/save_schedule.c $(LDFLAGS) -o $@

NATIVE_PROBES = $(wildcard internal/nativecheck/testdata/*_probe.h)
NATIVE_CODEC = internal/nativeipc/request.c internal/nativeipc/snapshot.c
$(NATIVE_OUT)/decode: internal/nativecheck/testdata/decode.c internal/nativecheck/testdata/entry.h $(NATIVE_PROBES) $(NATIVE_CODEC) internal/nativeipc/codec.h $(NATIVE_DATA) $(NATIVE_USER) $(wildcard internal/nativeuser/*.h) $(wildcard internal/nativeneural/*.h internal/nativedata/*.h) $(NATIVE_HOST) $(NATIVE_LIB)
	$(CC) $(NATIVE_HOST_FLAGS) -Iinternal/nativeuser -Iinternal/nativeipc $< $(NATIVE_CODEC) $(NATIVE_DATA) $(NATIVE_USER) $(NATIVE_HOST) -pthread $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

$(NATIVE_OUT)/ipc_request: internal/nativecheck/testdata/ipc_request.c internal/nativeipc/request.c internal/nativeipc/codec.h $(NATIVE_LIB)
	$(CC) $(NATIVE_FLAGS) $(NATIVE_JSON_FLAGS) -UNDEBUG -Icore/native -Iinternal/nativeipc $(filter %.c,$^) $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

$(NATIVE_OUT)/%: internal/nativecheck/testdata/%.c $(NATIVE_LIB)
	$(CC) $(NATIVE_FLAGS) -UNDEBUG -Icore/native $< $(NATIVE_LIB) $(LDFLAGS) -lm -o $@

ifeq ($(shell uname -s),Linux)
native-drivers: $(NATIVE_OUT)/remind
$(NATIVE_OUT)/remind: internal/nativecheck/testdata/remind.c cmd/0c-server/native/remind.c cmd/0c-server/native/remind.h internal/nativedata/files.c internal/nativeneural/digest.c $(NATIVE_LIB)
	$(CC) $(NATIVE_HOST_FLAGS) -Icmd/0c-server/native -pthread $(filter %.c,$^) $(NATIVE_LIB) $(LDFLAGS) -lm -o $@
test-native-regression: $(NATIVE_OUT)/remind
endif

test-native-regression: $(NATIVE_OUT)/custom_limits $(NATIVE_OUT)/save_schedule $(NATIVE_OUT)/ipc_request $(NATIVE_OUT)/mass_cache
	$(ZC_NATIVE_EXEC) $(NATIVE_OUT)/mass_cache
	$(ZC_NATIVE_EXEC) $(NATIVE_OUT)/custom_limits
	$(ZC_NATIVE_EXEC) $(NATIVE_OUT)/ipc_request
	$(ZC_NATIVE_EXEC) $(NATIVE_OUT)/save_schedule
ifeq ($(shell uname -s),Linux)
	$(ZC_NATIVE_EXEC) $(NATIVE_OUT)/remind
endif

native-golden-drivers: native-server $(NATIVE_OUT)/decode $(NATIVE_OUT)/ipc $(NATIVE_OUT)/neural

# 只快取編譯產物。Go 的測試快取看不到外部執行檔內容變更。
FAST_OUT = $(NATIVE_OUT)-fast
FAST_PKGS ?= ./internal/nativecheck ./core/session ./internal/settings
test-fast: export FAST_RUN ?= ^Test(SessionEdits|CandidateNavigation|ETenTypesSyllables|MixedSpaceStillCompletesFirstTone|EscapeClearsPendingZhuyinFirst|IPCHostLifecycle|OnePhoneticSymbolEdit|ProfilesMigrationAndCompleteRoundTrip)$$
test-fast:
	@test -n "$$FAST_RUN" && test -n "$(strip $(FAST_PKGS))" || { echo 'FAST_RUN 和 FAST_PKGS 不可為空' >&2; exit 1; }
	@$(MAKE) $(if $(filter -j%,$(MAKEFLAGS)),,-j6) native-golden-drivers NATIVE_OUT="$(FAST_OUT)"
	@set -eu; log=$$(mktemp); trap 'rm "$$log"' EXIT; \
		ZC_NATIVE_BIN="$(abspath $(FAST_OUT))" $(GO) test -tags nativegolden$(PRODUCT_TEST_TAG) -count=1 -v -run "$$FAST_RUN" $(FAST_PKGS) >"$$log" 2>&1 || { cat "$$log"; exit 1; }; \
		cat "$$log"; \
		grep -q '^--- PASS: ' "$$log" || { echo '沒有執行通過的案例，請檢查 FAST_RUN 和 FAST_PKGS' >&2; exit 1; }

# 保留相同的 test-native 相依項，同輪指定 test-release 時只跑一次一般 C 回歸。
test-integration: test-go test-vet test-native

test-go:
	$(GO) test ./...

test-vet:
	$(GO) vet ./...

test-native-golden: test-native-deps native-golden-drivers
	ZC_NATIVE_BIN="$(abspath $(NATIVE_OUT))" $(GO) test -tags nativegolden$(PRODUCT_TEST_TAG) -count=1 -v ./internal/nativecheck ./core/behavior ./internal/datapack

# 交付的命令與獨立回歸都不能連入 Go 選字引擎。
test-native-deps:
	@set -eu; pack=$$($(GO) list -tags nativecheck -test -deps ./internal/nativecheck); \
	if printf '%s\n' "$$pack" | grep -E '/core/engine$$'; then \
		echo '自備資料包對照仍依賴舊的 Go 引擎' >&2; exit 1; \
	fi; \
	deps=$$($(GO) list -test -deps ./cmd/...); \
	golden=$$($(GO) list -tags nativegolden -test -deps ./internal/nativecheck ./internal/autoupdate ./internal/vocabapi ./bridge/ipc ./internal/eval ./internal/datapack ./core/behavior); \
	standalone=$$($(GO) list -tags nativecheck,nativegolden -test -deps ./internal/nativecheck); \
	deps=$$(printf '%s\n%s\n%s' "$$deps" "$$golden" "$$standalone"); \
	if [ "$$($(GO) env GOOS)" != windows ]; then \
		checks=$$($(GO) list -tags nativecheck -test -deps ./internal/servercheck); \
		deps=$$(printf '%s\n%s' "$$deps" "$$checks"); \
	fi; \
	if printf '%s\n' "$$deps" | grep -E '/(core/(engine|session|personal|rerank|decode|suggest)|internal/(neural|datadir))$$'; then \
		echo '命令或服務回歸仍依賴 Go 輸入邏輯' >&2; exit 1; \
	fi

# nativecheck 啟用所有驅動程式。沒有自備資料包時加上 nativegolden，排除即時計算答案的 Go 引擎。
# 每次建在獨立目錄，避免不同 sanitizer 旗標共用產物和 Go 測試快取。
test-native: test-native-deps
	@set -eu; out=$$(mktemp -d); trap 'rm -rf "$$out"' EXIT; \
		$(MAKE) test-native-run NATIVE_OUT="$$out"

# 由子 make 建置並執行，讓 make -n 只列出指令。
test-native-run: native-drivers test-native-regression
	@set -eu; export ZC_NATIVE_BIN="$(abspath $(NATIVE_OUT))"; \
		$(GO) test -tags nativegolden$(PRODUCT_TEST_TAG) -count=1 -v $(NATIVE_CLI_PACKAGES) ./internal/fuzzyeval ./internal/nativeinput ./internal/eval ./internal/datapack ./core/behavior; \
		$(GO) test -tags nativecheck$(PRODUCT_TEST_TAG) -count=1 -v -run "^Test(Vocab|PersonalReset|ApplyReachesARealEngine|MacInstallGuard)" ./cmd/0c-update; \
		tags=nativecheck; if [ -z "$${ZC_NATIVE_DATA:-}" ]; then tags=nativecheck,nativegolden; fi; \
		$(GO) test -tags "$$tags$(PRODUCT_TEST_TAG)" -count=1 -v ./internal/nativecheck ./internal/servercheck; \
		if [ -n "$${ZUIN_TEST_NEURAL_WORKER:-}" ] && [ -n "$${ZUIN_TEST_NEURAL_PACKAGE:-}$${ZUIN_TEST_PUNCT_PACKAGE:-}" ]; then \
			$(GO) test -tags nativecheck$(PRODUCT_TEST_TAG) -count=1 -v -run "^TestPort" ./internal/neural; \
		fi

test-native-asan:
	$(MAKE) test-native NATIVE_CFLAGS='-O1 -g -fno-omit-frame-pointer -fsanitize=address,undefined -fno-sanitize-recover=undefined'

# Linux 套件的安裝、更新、回復與移除在 0c-update（#412）；第二行另與 0.2.18 的 install.py 逐位元組對照（需要 python3）。
test-release: test-native test-native-asan
	GOOS=linux GOARCH=386 GO386=softfloat CGO_ENABLED=0 $(GO) build ./cmd/0c-compile ./cmd/0c-cli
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
# 發行版把字典獨立打包時使用 INSTALL_DATA=0。
INSTALL_DATA ?= 1
FCITX5       ?= 1
IBUS         ?= 1
SETTINGS     ?= 1
# NEURAL=0：不建也不裝神經推論程式 0c-neural（只支援 little-endian，例如 s390x 不能用），引擎以統計選字。
NEURAL       ?= 1
# 已建好的設定程式（例如 scripts/build_settings_linux.py 的輸出）；空的時候以 cargo 建置。
SETTINGS_BIN ?=
# 模型配對清單（#180）：0c-ime 原始碼 tarball 的 models/pairing.lock.json，綁定 assets/data。0c-update 從 Hugging Face
# 下載模型後在本機配對，結果要等於這份清單；字典不是清單上的那一份（例如自己重建）時下載的模型不會啟用。
PAIRING_LOCK ?= models/pairing.lock.json
# MODEL_DOWNLOAD=0：關掉設定程式的「下載模型」與沒有模型時的提醒（distribution.json 的 model_download）。
MODEL_DOWNLOAD ?= 1

SYS_ID       := 0c$(addprefix -,$(PRODUCT))
ZC_LIBEXEC   := $(LIBEXECDIR)/$(SYS_ID)
ZC_SHARE     := $(DATAROOTDIR)/$(SYS_ID)
SYSBUILD     := build/system$(addprefix -,$(PRODUCT))
SYS_ICONS    := 0c-zhuyin 0c-english
SYS_METHODS  := zuin
SYS_GO       := 0c-update 0c-mcp
SYS_MAN      := 0c-update 0c-mcp
ifeq ($(PRODUCT),zigen)
SYS_METHODS  := $(addprefix 0c-,cangjie quick array dayi lingmi table)
SYS_ICONS    := $(patsubst 0c-%,0c-zigen-%,$(SYS_METHODS)) 0c-zigen-english
SYS_GO       := 0c-update
SYS_MAN      := 0c-zigen-update
NEURAL       := 0
MODEL_DOWNLOAD := 0
PAIRING_LOCK :=
endif
GO_MODULE    := $(shell $(GO) list -m 2>/dev/null)
GO_LDFLAGS   := -X main.buildVersion=$(VERSION) -X $(GO_MODULE)/internal/installs.LibexecDir=$(ZC_LIBEXEC) \
                -X $(GO_MODULE)/internal/installs.DataDir=$(ZC_SHARE) -X $(GO_MODULE)/internal/installs.BinDir=$(BINDIR)
# Fcitx5 只從自己的 addon 目錄載入外殼（Debian 是多架構的 /usr/lib/<triplet>/fcitx5）。PREFIX=/usr 時裝到那裡、
# addon 設定寫相對的 Library；其他 PREFIX 裝到 $(LIBDIR)/fcitx5，Library 寫絕對路徑（Fcitx5 不必另外設定）。
FCITX5_SYSTEM_ADDONDIR := $(shell pkg-config --variable=libdir Fcitx5Core 2>/dev/null)/fcitx5
FCITX5_ADDONDIR ?= $(if $(filter /usr,$(PREFIX)),$(FCITX5_SYSTEM_ADDONDIR),$(LIBDIR)/fcitx5)
FCITX5_LIBRARY  := $(if $(filter $(FCITX5_SYSTEM_ADDONDIR),$(FCITX5_ADDONDIR)),lib$(SYS_ID),$(FCITX5_ADDONDIR)/lib$(SYS_ID))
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
ZC_UPDATE_LINK := $(DESTDIR)$(BINDIR)/$(SYS_ID)-update
ours_link = [ -L $(ZC_UPDATE_LINK) ] && [ "$$(readlink -m $(ZC_UPDATE_LINK))" = "$$(readlink -m $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-update)" ]

# 從 .in 範本換掉路徑、版本後裝成 644，直接寫到安裝位置：install 不寫建置目錄，sudo make install 才不會留下 root 擁有的檔案。$(1) 範本、$(2) 安裝位置、$(3) sed 參數。
define install_template
install -d $(dir $(DESTDIR)$(2)) && sed $(3) $(1) > $(DESTDIR)$(2) && chmod 644 $(DESTDIR)$(2)
endef

# 換掉執行中程式映射的檔案（引擎 mmap 的字典、Fcitx5 dlopen 的 lib0c.so）：同目錄暫存檔再 rename，舊程序留在原 inode。
# cp、install 都就地覆寫同一個 inode，已驗證的內容會在執行中改變，檔案變短時讀到結尾外還會 SIGBUS。
# $(1) 來源、$(2) 安裝位置（都是 shell 字串，可引用變數）、$(3) 權限。
define atomic_install
d=$$(dirname $(2)) && install -d "$$d" && tmp=$$(mktemp "$$d/.0c-install.XXXXXX") && { install -m$(3) $(1) "$$tmp" && mv -fT -- "$$tmp" $(2) || { rm -f "$$tmp"; false; }; }
endef

.PHONY: build build-server build-go build-neural build-fcitx5 build-settings install uninstall check-version

build: build-server build-go $(if $(filter 1,$(NEURAL)),build-neural) $(if $(filter 1,$(FCITX5)),build-fcitx5) $(if $(filter 1,$(SETTINGS)),$(if $(SETTINGS_BIN),,build-settings))

check-version:
	@test -n '$(VERSION)' || { echo '請指定 VERSION（例如 make VERSION=0.2.3；沒有 git 時無法自動取得）' >&2; exit 1; }

build-server: check-version
	$(MAKE) native-server NATIVE_OUT=$(abspath $(SYSBUILD)) NATIVE_VERSION=$(VERSION)

# 0c-update、0c-ibus、0c-mcp 不依賴 C 函式庫（同官網套件）。
build-go: check-version
	@mkdir -p $(SYSBUILD)
	$(foreach b,$(SYS_GO) $(if $(filter 1,$(IBUS)),0c-ibus),CGO_ENABLED=0 $(GO) build $(PRODUCT_GOFLAGS) $(GOBUILDFLAGS) -ldflags '$(GO_LDFLAGS)' -o $(SYSBUILD)/$(b) ./cmd/$(b) &&) true

# 神經推論 worker（platforms/neural/qsel，C11＋pthreads）；0c-server 在自己旁邊（libexec）找到它。
build-neural:
	$(MAKE) -C platforms/neural/qsel BUILD=$(abspath $(SYSBUILD))/qsel $(abspath $(SYSBUILD))/qsel/0c-neural

build-fcitx5: check-version
	$(MAKE) -C platforms/linux-fcitx5 BUILD=$(abspath $(SYSBUILD))/fcitx5 SHELL_VERSION=$(VERSION) \
		ZC_SYSTEM_LIBEXECDIR=$(ZC_LIBEXEC) ZC_SYSTEM_DATADIR=$(ZC_SHARE) $(abspath $(SYSBUILD))/fcitx5/lib$(SYS_ID).so

build-settings: check-version
	cd platforms/settings && ZC_BUILD_VERSION=$(VERSION) ZC_SYSTEM_LIBEXECDIR=$(ZC_LIBEXEC) ZC_SYSTEM_BINDIR=$(BINDIR) \
		CARGO_TARGET_DIR=$(abspath $(SYSBUILD))/settings $(CARGO) build --release --locked --features tauri/custom-protocol$(if $(PRODUCT),$(comma)$(PRODUCT))

# 沒有打包 Tauri 設定程式的字根套件可單獨安裝這個入口。下載與驗證仍由 0c-zigen-update 負責。
.PHONY: install-dayi-download
install-dayi-download:
	@test "$(PRODUCT)" = zigen || { echo "請指定 PRODUCT=zigen" >&2; exit 1; }
	install -Dm755 platforms/linux-system/dayi.py $(DESTDIR)$(ZC_LIBEXEC)/0c-zigen-dayi
	$(call install_template,platforms/linux-system/0c-zigen-dayi.desktop.in,$(DATAROOTDIR)/applications/0c-zigen-dayi.desktop,'s|@LIBEXECDIR@|$(ZC_LIBEXEC)|g')

install: check-version
ifneq ($(INSTALL_DATA),0)
	@test -f '$(DATA)/manifest.json' || { echo '找不到字典 $(DATA)/manifest.json；以 DATA=<字典目錄> 指定（0c-ime 原始碼 tarball 在 assets/data）' >&2; exit 1; }
ifeq ($(PRODUCT),zigen)
	@for file in manifest.json quick.bin cangjie.bin array.bin; do \
		test ! -L "$(DATA)/zigen" && test -f "$(DATA)/zigen/$$file" && \
		test -s "$(DATA)/zigen/$$file" && test ! -L "$(DATA)/zigen/$$file" || { \
			echo "缺少字根資料 $(DATA)/zigen/$$file，請先執行 go run ./cmd/0c-zigen -data '$(DATA)'" >&2; exit 1; }; \
	done
endif
endif
	@test -x $(SYSBUILD)/0c-server $(if $(filter 1,$(NEURAL)),-a -x $(SYSBUILD)/qsel/0c-neural) || { echo '請先執行 make build（以同樣的 PREFIX 與 VERSION）' >&2; exit 1; }
	install -Dm755 $(SYSBUILD)/0c-server $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-server
	install -Dm755 $(SYSBUILD)/0c-update $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-update
	$(if $(filter 1,$(NEURAL)),install -Dm755 $(SYSBUILD)/qsel/0c-neural $(DESTDIR)$(ZC_LIBEXEC)/0c-neural)
ifeq ($(PRODUCT),)
	install -Dm755 $(SYSBUILD)/0c-mcp $(DESTDIR)$(BINDIR)/0c-mcp
endif
	@# 設定、詞彙、模型的命令列入口要打得到；程式本身留在 libexec，判斷系統安裝時會解開連結
	@if [ -e $(ZC_UPDATE_LINK) -o -L $(ZC_UPDATE_LINK) ] && ! { $(ours_link); }; then \
		echo '$(ZC_UPDATE_LINK) 已是別的 0c-update（例如官網安裝），不覆蓋；系統安裝的在 $(ZC_LIBEXEC)/$(SYS_ID)-update' >&2; \
	else install -d $(DESTDIR)$(BINDIR) && ln -sfr $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-update $(ZC_UPDATE_LINK); fi
	$(foreach m,$(SYS_MAN),$(call install_template,platforms/linux-system/man/$(m).1.in,$(MANDIR)/man1/$(m).1,-e 's|@VERSION@|$(VERSION)|g' -e 's|@DATE@|$(MAN_DATE)|g') &&) true
ifeq ($(INSTALL_DATA),0)
	install -d $(DESTDIR)$(ZC_SHARE)
else
	@# 完整列出字典才開始逐檔原子替換，避免管線吞掉 find 的錯誤。全部成功才換 manifest.json。
	@set -e; src='$(DATA)'; dst='$(DESTDIR)$(ZC_SHARE)/data'; \
	list=$$(mktemp); trap 'rm -f "$$list"' EXIT; \
	(CDPATH= cd "$$src" && find . -type f ! -path ./manifest.json -print0) > "$$list"; \
	install -d -m755 "$$dst"; \
	xargs -0 -r sh -c 'src=$$1; dst=$$2; shift 2; for f do \
		$(call atomic_install,"$$src/$$f","$$dst/$$f",644) || exit 1; \
	done' sh "$$src" "$$dst" < "$$list"; \
	$(call atomic_install,"$$src/manifest.json","$$dst/manifest.json",644)
	find $(DESTDIR)$(ZC_SHARE)/data -type d -exec chmod 755 {} +
endif
ifeq ($(PRODUCT),)
ifneq ($(wildcard $(PAIRING_LOCK)),)
	install -Dm644 '$(PAIRING_LOCK)' $(DESTDIR)$(ZC_SHARE)/neural/pairing.lock.json
ifneq ($(INSTALL_DATA),0)
	@grep -q "$$(sha256sum '$(DATA)/manifest.json' | cut -d' ' -f1)" '$(PAIRING_LOCK)' || echo '注意：$(PAIRING_LOCK) 不是 $(DATA) 的配對清單，下載的模型不會啟用' >&2
endif
else
	@echo '沒有 $(PAIRING_LOCK)，不提供下載模型（以 PAIRING_LOCK= 指定配對清單，見 scripts/pairing_lock.py）' >&2
endif
endif
	printf '{"schema":1,"updates":"package-manager","version":"%s"$(if $(filter 0,$(MODEL_DOWNLOAD)),$(comma)"model_download":false)}\n' '$(VERSION)' > $(DESTDIR)$(ZC_SHARE)/distribution.json
	chmod 644 $(DESTDIR)$(ZC_SHARE)/distribution.json
	$(foreach i,$(SYS_ICONS),install -Dm644 platforms/linux-fcitx5/icons/$(i).svg $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/scalable/status/$(i).svg &&) true
ifeq ($(FCITX5),1)
	$(call atomic_install,$(SYSBUILD)/fcitx5/lib$(SYS_ID).so,$(DESTDIR)$(FCITX5_ADDONDIR)/lib$(SYS_ID).so,644)
	$(call install_template,platforms/linux-fcitx5/$(SYS_ID)-addon.conf,$(DATAROOTDIR)/fcitx5/addon/$(SYS_ID).conf,'s|^Library=lib$(SYS_ID)$$|Library=$(FCITX5_LIBRARY)|')
	$(foreach m,$(SYS_METHODS),install -Dm644 platforms/linux-fcitx5/$(if $(filter zuin,$(m)),0c-im,$(m)).conf $(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod/$(m).conf &&) true
endif
ifeq ($(IBUS),1)
	install -Dm755 $(SYSBUILD)/0c-ibus $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-ibus
	$(call install_template,platforms/linux-ibus/$(SYS_ID).xml.in,$(IBUS_COMPONENTDIR)/$(SYS_ID).xml,-e 's|@LIBEXECDIR@|$(ZC_LIBEXEC)|g' -e 's|@DATAROOTDIR@|$(DATAROOTDIR)|g')
endif
ifeq ($(SETTINGS),1)
	install -Dm755 $(SETTINGS_OUT) $(DESTDIR)$(BINDIR)/$(SYS_ID)-settings
	install -Dm644 platforms/settings/icons/$(addsuffix /,$(PRODUCT))128x128.png $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/128x128/apps/$(SYS_ID)-settings.png
	$(call install_template,platforms/settings/$(SYS_ID)-settings.desktop.in,$(DATAROOTDIR)/applications/$(SYS_ID)-settings.desktop,'s|@BINDIR@|$(BINDIR)|g')
endif

uninstall:
	if $(ours_link); then rm -f $(ZC_UPDATE_LINK); fi
	rm -f $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-server $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-update $(DESTDIR)$(ZC_LIBEXEC)/$(SYS_ID)-ibus $(DESTDIR)$(ZC_LIBEXEC)/0c-neural \
	      $(if $(PRODUCT),,$(DESTDIR)$(BINDIR)/0c-mcp) $(DESTDIR)$(BINDIR)/$(SYS_ID)-settings $(DESTDIR)$(ZC_SHARE)/distribution.json \
	      $(foreach m,$(SYS_MAN),$(DESTDIR)$(MANDIR)/man1/$(m).1) \
	      $(DESTDIR)$(ZC_SHARE)/neural/pairing.lock.json \
	      $(DESTDIR)$(FCITX5_ADDONDIR)/lib$(SYS_ID).so $(DESTDIR)$(DATAROOTDIR)/fcitx5/addon/$(SYS_ID).conf \
	      $(foreach m,$(SYS_METHODS),$(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod/$(m).conf) $(DESTDIR)$(IBUS_COMPONENTDIR)/$(SYS_ID).xml \
	      $(DESTDIR)$(DATAROOTDIR)/applications/$(SYS_ID)-settings.desktop $(DESTDIR)$(DATAROOTDIR)/icons/hicolor/128x128/apps/$(SYS_ID)-settings.png \
	      $(foreach i,$(SYS_ICONS),$(DESTDIR)$(DATAROOTDIR)/icons/hicolor/scalable/status/$(i).svg)
ifeq ($(PRODUCT),zigen)
	rm -f $(DESTDIR)$(ZC_LIBEXEC)/0c-zigen-dayi $(DESTDIR)$(DATAROOTDIR)/applications/0c-zigen-dayi.desktop
endif
ifneq ($(INSTALL_DATA),0)
	rm -rf $(DESTDIR)$(ZC_SHARE)/data
endif
	-rmdir $(DESTDIR)$(ZC_SHARE)/neural $(DESTDIR)$(ZC_SHARE) $(DESTDIR)$(ZC_LIBEXEC) 2>/dev/null
	-rmdir $(DESTDIR)$(DATAROOTDIR)/fcitx5/inputmethod $(DESTDIR)$(DATAROOTDIR)/fcitx5/addon 2>/dev/null # 只刪空的：install 時建了，別的套件的檔案還在就留著
