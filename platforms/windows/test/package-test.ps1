# 在 Windows x64 建置機執行，不註冊輸入法、不使用日常詞庫。
param([Parameter(Mandatory=$true)][string]$BundleDir)
$ErrorActionPreference = "Stop"
$bundle = (Resolve-Path -LiteralPath $BundleDir).Path
$root = (Resolve-Path (Join-Path $PSScriptRoot "..\..\..")).Path
$updater = Join-Path $bundle "0c-update.exe"
$server = Join-Path $bundle "0c-server.exe"
& $updater verify -bundle $bundle
if ($LASTEXITCODE -ne 0) { throw "套件驗證失敗" }
& $server -check-data -data (Join-Path $bundle "data")
if ($LASTEXITCODE -ne 0) { throw "字典驗證失敗" }
Push-Location $root
try {
    go test ./...
    if ($LASTEXITCODE -ne 0) { throw "Go 測試失敗" }
    $oldNativeBin = $env:ZC_NATIVE_BIN
    try {
        $env:ZC_NATIVE_BIN = $bundle
        go test -count=1 -run '^TestVocabOffline' ./cmd/0c-update
        if ($LASTEXITCODE -ne 0) { throw "套件引擎離線詞彙測試失敗" }
        go test -tags nativegolden -count=1 ./cmd/0c-cli ./cmd/0c-reading-eval ./cmd/0c-cross-eval ./cmd/0c-context-recall-eval ./cmd/0c-context-eval ./cmd/0c-recall-eval ./cmd/0c-incremental-cases ./cmd/0c-single-gate ./cmd/0c-personal-sim ./cmd/0c-personal-eval ./cmd/0c-eval ./cmd/0c-fuzzy-eval ./internal/fuzzyeval ./internal/nativeinput ./internal/eval ./internal/datapack ./core/behavior
        if ($LASTEXITCODE -ne 0) { throw "套件引擎 CLI 測試失敗" }
        go test -tags nativegolden -count=1 -run '^TestPortFuzzyEval$' ./internal/nativecheck
        if ($LASTEXITCODE -ne 0) { throw "模糊音神經評測失敗" }
    } finally { $env:ZC_NATIVE_BIN = $oldNativeBin }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "Go vet 失敗" }
    & (Join-Path $PSScriptRoot 'session-test.ps1') -BundleDir $bundle
    # 測試引擎（含內附神經 worker）執行後，套件內容不得改變；否則安裝後的收據核對會失敗。
    & $updater verify -bundle $bundle
    if ($LASTEXITCODE -ne 0) { throw "執行後套件內容改變（例如寫入 bytecode）" }
    Write-Host "套件、Go 與 Rust 管道測試通過；TSF 桌面操作與註冊／回復仍須另外驗收。"
} finally { Pop-Location }
