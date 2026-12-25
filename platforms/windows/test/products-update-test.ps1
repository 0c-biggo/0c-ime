# 靈犀字根換新版、換到故障版時，靈犀注音不受影響（docs/zigen-product.md）。在裝了兩套的測試帳號以一般權限執行。
# -Root 目錄裡有 1.zip（新版）、2.zip（引擎版本不符的故障版）、測試金鑰簽的 1.json（-kind shell）、
# 2.json（-kind core：會自動退回的是只換引擎的更新），以及 0c-e2e-feed.exe 與它的憑證。裝著的靈犀字根與這兩份套件都以
# --preview --e2etest 建置。打字用同目錄的 zigen-probe.ps1。
param([Parameter(Mandatory=$true)][string]$Root, [Parameter(Mandatory=$true)][string]$Out)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$base = "$env:LOCALAPPDATA\0c-Zigen"
$zhuyin = "$env:LOCALAPPDATA\Zuin"
$checks = New-Object Collections.ArrayList
$report = [ordered]@{ passed = $false; from = ''; to = ''; bad = ''; checks = $checks; error = '' }
function Check([bool]$Ok, [string]$Name, [string]$Detail = '') { if (-not $Ok) { throw "${Name}：$Detail" }; [void]$checks.Add($Name) }
function Json([string]$Path) { Get-Content -LiteralPath $Path -Raw -Encoding UTF8 | ConvertFrom-Json }
function Hash([string]$Path) { (Get-FileHash -LiteralPath $Path).Hash.ToLowerInvariant() }
function Engine { @(Get-Process 0c-zigen-server -ErrorAction SilentlyContinue | ForEach-Object Path) -join ';' }
# 靈犀注音的收據、固定路徑的 DLL、註冊與引擎行程
function Zhuyin { @((Hash "$zhuyin\install-receipt.json"), (Hash "$zhuyin\tsf\0c_tsf.dll"),
    (Get-Item 'Registry::HKEY_CLASSES_ROOT\CLSID\{138C35D0-7F08-4CEF-BA90-C34C16301528}\InprocServer32').GetValue(''),
    (@(Get-Process 0c-server | ForEach-Object Id) -join ',')) -join ' ' }
# 讓更新器自己查索引、下載、安裝並核對；回傳它的狀態
function Update([int]$Serial) {
    $state = [ordered]@{ schema = 1; install_id = 'products-test'; mode = 'auto'; stage = 'idle'; feed = "https://127.0.0.1:8443/$Serial.json"; test = @{ idle_needed = '2s' } }
    New-Item -ItemType Directory -Force "$base\update" | Out-Null
    [IO.File]::WriteAllText("$base\update\state.json", ($state | ConvertTo-Json -Depth 5))
    $p = Start-Process "$base\bin\0c-zigen-update.exe" -ArgumentList 'auto -now' -PassThru -Wait -WindowStyle Hidden -RedirectStandardOutput "$Out.out.txt" -RedirectStandardError "$Out.err.txt"
    $script:said = "$($p.ExitCode) " + ((Get-Content "$Out.out.txt", "$Out.err.txt" -Encoding UTF8) -join ' / ')
    return Json "$base\update\state.json"
}
function TypeAll([string]$When) {
    # 像使用者一樣關掉更新通知：它留在畫面上會占住前景
    [Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] > $null
    try { [Windows.UI.Notifications.ToastNotificationManager]::History.Clear('Zigen.0c.Update') } catch {}
    Start-Sleep 1
    foreach ($app in 'wpf', 'winforms') {
        $result = "$Out.$app.json"; Remove-Item -LiteralPath $result -ErrorAction SilentlyContinue
        $p = Start-Process powershell.exe -ArgumentList "-NoProfile -STA -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$PSScriptRoot\zigen-probe.ps1`" -Data shipped -App $app -Out `"$result`"" -PassThru
        [void]$p.WaitForExit(60000)
        $r = Json $result
        Check $r.passed "${When}：$app 三種輸入法都打得出字" $r.error
    }
}
$feed = $null
try {
    $feed = Start-Process "$Root\0c-e2e-feed.exe" -ArgumentList "-addr 127.0.0.1:8443 -root `"$Root`" -cert `"$Root\feed-server.pem`" -key `"$Root\feed-server.key`"" -PassThru -WindowStyle Hidden
    Start-Sleep 1
    $report.from = (Json "$base\install-receipt.json").version
    $before = Zhuyin
    $report.to = (Json "$Root\1.json").version; $s = Update 1
    Check ($s.stage -eq 'active') '更新完成' "$($s | ConvertTo-Json -Compress -Depth 5) $said"
    $receipt = Json "$base\install-receipt.json"; $dll = Hash "$base\tsf\0c-zigen_tsf.dll"
    Check ($receipt.version -eq $report.to) '收據是新版' $receipt.version
    Check ((Zhuyin) -eq $before) '更新時沒有動到靈犀注音' (Zhuyin)
    TypeAll '更新後'
    Check ((Engine) -like "*\$($report.to)-*") '新版引擎在跑' (Engine)
    $report.bad = (Json "$Root\2.json").version; $s = Update 2
    Check ($s.stage -eq 'failed' -and $s.failed -contains $report.bad) '故障版不再重試' "$($s | ConvertTo-Json -Compress -Depth 5) $said"
    Check ((Json "$base\install-receipt.json").version -eq $report.to -and (Hash "$base\tsf\0c-zigen_tsf.dll") -eq $dll) '退回新版的程式與 DLL' (Json "$base\install-receipt.json").version
    Check ((Zhuyin) -eq $before) '退回時沒有動到靈犀注音' (Zhuyin)
    TypeAll '退回後'
    Check ((Engine) -like "*\$($report.to)-*") '退回後新版引擎在跑' (Engine)
    $report.passed = $true
} catch { $report.error = "$($_.Exception.Message) $($_.InvocationInfo.ScriptLineNumber)" } finally {
    if ($feed) { Stop-Process $feed -Force -ErrorAction SilentlyContinue }
    $report | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $Out -Encoding UTF8
}
