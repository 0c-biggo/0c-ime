# 在獨立管道執行 TSF 整合測試。每種設定有自己的個人資料目錄與引擎。
param(
    [Parameter(Mandatory=$true)][string]$BundleDir,
    [ValidateSet('x86_64','i686')][string]$Target = 'x86_64'
)
$ErrorActionPreference = 'Stop'
$bundle = (Resolve-Path -LiteralPath $BundleDir).Path
$root = (Resolve-Path (Join-Path $PSScriptRoot '..\..\..')).Path
$temp = Join-Path ([IO.Path]::GetTempPath()) ("0c-tsf-" + [guid]::NewGuid().ToString("N"))
$cases = [ordered]@{
    ZUIN_TEST_PIPE = @()
    ZUIN_TEST_ENGLISH_PIPE = @('set','english-autocomplete','on')
    ZUIN_TEST_MIXED_PIPE = @('set','mixed-input','on')
    ZUIN_TEST_START_ENGLISH_PIPE = @('set','mode-memory','native','start-mode','english')
    ZUIN_TEST_SIMPLIFIED_PIPE = @()
    ZUIN_TEST_KIND_PIPE = @()
    ZUIN_TEST_HOTKEY_PIPE = @('set','simplified-hotkey','on')
    ZUIN_TEST_FULL_WIDTH_PIPE = @('profile','select','microsoft')
    ZUIN_TEST_CAPS_PIPE = @('set','caps-lock-english','on')
    ZUIN_TEST_CAPS_OFF_PIPE = @('set','caps-lock-off-on-zhuyin','on')
    ZUIN_TEST_CAPS_BOTH_PIPE = @('set','caps-lock-off-on-zhuyin','on','caps-lock-english','on','mode-memory','shared')
    ZUIN_TEST_CAPS_START_ENGLISH_PIPE = @('set','caps-lock-english','on','mode-memory','native','start-mode','english')
    ZUIN_TEST_CAPS_LOWER_PIPE = @('set','caps-lock-english','on','english-autocomplete','on','style-caps-letter','lower')
}
$previous = @{}
$processes = @()
$local = $env:LOCALAPPDATA
New-Item -ItemType Directory $temp | Out-Null
Push-Location $root
try {
    go run scripts/native_toy.go "$temp\toy"
    if ($LASTEXITCODE) { throw "測試字典建置失敗" }
    foreach ($name in $cases.Keys) {
        $dir = "$temp\$name"
        New-Item -ItemType Directory -Path "$dir\Zuin" | Out-Null
        $data = "$bundle\data"
        if ($name -ne 'ZUIN_TEST_PIPE') {
            # 以可編輯的舊設定起始，避免同時載入十份模型。英文補字和混打需要正式資料包。
            '{"selection":"statistical","punctuation":false}' | Set-Content -Encoding ASCII "$dir\Zuin\settings.json"
            if ($name -in 'ZUIN_TEST_SIMPLIFIED_PIPE','ZUIN_TEST_KIND_PIPE','ZUIN_TEST_HOTKEY_PIPE','ZUIN_TEST_FULL_WIDTH_PIPE','ZUIN_TEST_START_ENGLISH_PIPE','ZUIN_TEST_CAPS_START_ENGLISH_PIPE') {
                $data = "$temp\toy"
            }
            $options = $cases[$name]
            if ($options.Count) {
                $env:LOCALAPPDATA = $dir
                & "$bundle\0c-update.exe" @options | Out-Null
                if ($LASTEXITCODE) { throw "$name 寫入設定失敗" }
                $env:LOCALAPPDATA = $local
            }
        }
        $pipe = "\\.\pipe\0c-test-" + [guid]::NewGuid().ToString("N")
        $arguments = @('-data', ('"' + $data + '"'), '-user', ('"' + $dir + '\Zuin\user.json"'), '-socket', $pipe)
        $process = Start-Process -FilePath "$bundle\0c-server.exe" -ArgumentList $arguments -PassThru -NoNewWindow -RedirectStandardOutput "$dir\server.out" -RedirectStandardError "$dir\server.err"
        $processes += $process
        $ready = $false
        for ($attempt = 0; $attempt -lt 30; $attempt++) {
            if ($process.HasExited) { throw "$name 提前結束 $(Get-Content "$dir\server.err" -Raw)" }
            $client = [IO.Pipes.NamedPipeClientStream]::new('.', $pipe.Substring(9), [IO.Pipes.PipeDirection]::InOut)
            try { $client.Connect(1000); $ready = $true; break } catch [TimeoutException] { } finally { $client.Dispose() }
        }
        if (-not $ready) { throw "$name 管道啟動逾時" }
        $previous[$name] = [Environment]::GetEnvironmentVariable($name)
        [Environment]::SetEnvironmentVariable($name, $pipe)
    }
    Set-Location (Join-Path $root "platforms\windows")
    # Windows PowerShell 5.1 外層重新導向時會將 Cargo 的編譯進度視為錯誤。
    $ErrorActionPreference = 'Continue'
    cargo test --locked --release --target "$Target-pc-windows-msvc"
    $ErrorActionPreference = 'Stop'
    if ($LASTEXITCODE) { throw "Rust／管道整合測試失敗" }
} finally {
    $env:LOCALAPPDATA = $local
    foreach ($name in $previous.Keys) { [Environment]::SetEnvironmentVariable($name, $previous[$name]) }
    foreach ($process in $processes) {
        if (-not $process.HasExited) { Stop-Process -InputObject $process -ErrorAction SilentlyContinue }
        $process.WaitForExit()
        $process.Dispose()
    }
    Pop-Location
    Remove-Item -LiteralPath $temp -Recurse -Force
}
