# 在真的 TSF 裡以按鍵走過倉頡、速成、行列與大易的規則，並確認與靈犀注音、微軟注音互相切換時不丟字、不混用。
# 規則同 platforms/linux-fcitx5/test/zigen_probe.py；資料包用 scripts/native_toy.go 產生的，字碼見該檔；
# 裝的是正式字典時加 -Data shipped。
# 只向自己的測試視窗送鍵。要在已登入的互動工作階段執行，靈犀注音與靈犀字根都要裝好，要測的五種（注音、倉頡、速成、行列、大易）都加入這個帳號的語言清單。
param(
    [Parameter(Mandatory=$true)][string]$Out,
    [ValidateSet('wpf','winforms')][string]$App = 'wpf',
    [ValidateSet('toy','shipped')][string]$Data = 'toy',
    # unavailable：引擎不支援或資料包沒有倉頡、速成的詞庫，按鍵應原樣交給應用程式，注音照常。
    [ValidateSet('ready','unavailable')][string]$Engine = 'ready',
    # 配合 unavailable：核對完建立 <Out>.swap，等外面換好並啟動引擎、刪掉它，再確認不必重開應用程式就能打。
    [switch]$Swap
)
$ErrorActionPreference = 'Stop'
$checks = New-Object Collections.ArrayList
$report = [ordered]@{ app = $App; engine = $Engine; bits = [IntPtr]::Size * 8; passed = $false; checks = $checks; error = '' }
Add-Type -AssemblyName System.Windows.Forms, PresentationFramework, PresentationCore, WindowsBase
Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class ZigenProbe {
  [StructLayout(LayoutKind.Sequential)] struct Profile {
    public uint type; public ushort langid; public Guid clsid, profile, category; public IntPtr substitute; public uint caps; public IntPtr hkl; public uint flags; }
  [ComImport, Guid("71C6E74C-0F28-11D8-A82A-00065B84435C"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IProfiles {
    [PreserveSig] int ActivateProfile(uint type, ushort language, ref Guid clsid, ref Guid profile, IntPtr hkl, uint flags);
    [PreserveSig] int DeactivateProfile(uint type, ushort language, ref Guid clsid, ref Guid profile, IntPtr hkl, uint flags);
    [PreserveSig] int GetProfile(uint type, ushort language, ref Guid clsid, ref Guid profile, IntPtr hkl, out Profile p);
    [PreserveSig] int EnumProfiles(ushort language, out IntPtr e);
    [PreserveSig] int ReleaseInputProcessor(ref Guid clsid, uint flags);
    [PreserveSig] int RegisterProfile(); [PreserveSig] int UnregisterProfile();
    [PreserveSig] int GetActiveProfile(ref Guid category, out Profile p);
  }
  [DllImport("user32.dll")] public static extern IntPtr GetForegroundWindow();
  [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr hwnd, out uint pid);
  [DllImport("user32.dll")] static extern bool SetForegroundWindow(IntPtr hwnd);
  [DllImport("user32.dll")] static extern bool AttachThreadInput(uint from, uint to, bool attach);
  [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
  [DllImport("user32.dll")] static extern void keybd_event(byte key, byte scan, uint flags, UIntPtr extra);
  [DllImport("user32.dll")] static extern uint MapVirtualKey(uint code, uint type);
  public static bool Claim(IntPtr hwnd) {
    uint pid; uint fg = GetWindowThreadProcessId(GetForegroundWindow(), out pid), me = GetCurrentThreadId();
    bool attached = fg != 0 && fg != me && AttachThreadInput(fg, me, true);
    bool ok = SetForegroundWindow(hwnd);
    if (attached) AttachThreadInput(fg, me, false);
    return ok;
  }
  public static void Key(byte vk) {
    byte scan = (byte)MapVirtualKey(vk, 0);
    keybd_event(vk, scan, 0, UIntPtr.Zero); keybd_event(vk, scan, 2, UIntPtr.Zero);
  }
  public static Guid Use(Guid clsid, Guid profile) {
    object obj = Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("33C53A50-F456-4884-B049-85FD643ECFED")));
    try {
      var manager = (IProfiles)obj;
      Marshal.ThrowExceptionForHR(manager.ActivateProfile(1, 0x0404, ref clsid, ref profile, IntPtr.Zero, 0x20000000));
      Guid keyboard = new Guid("34745C63-B2F0-4784-8B67-5E12C8701A31"); Profile p;
      Marshal.ThrowExceptionForHR(manager.GetActiveProfile(ref keyboard, out p));
      return p.profile;
    } finally { Marshal.FinalReleaseComObject(obj); }
  }
}
'@
$zero = [guid]'138C35D0-7F08-4CEF-BA90-C34C16301528'
$zigen = [guid]'21D8866A-6BEB-4EA0-A9CC-0E87BF3808D3'
$tips = @{
    zhuyin    = @($zero, [guid]'EF62F743-9855-4C94-A658-1F0F98B7B840')
    cangjie   = @($zigen, [guid]'41E9D178-6C91-4544-BE81-5AAF7329CD78')
    quick     = @($zigen, [guid]'6CD813AA-2767-4B7B-9FA9-8AAD75F7FFFC')
    array     = @($zigen, [guid]'38EAEFB1-89F4-4C9B-B582-54FAB2DFB306')
    dayi      = @($zigen, [guid]'2F728152-DB2C-43C5-ADBD-2F8D91637E9D')
    microsoft = @([guid]'B115690A-EA02-48D5-A231-E3578D2FDF80', [guid]'B2F9C502-1742-11D4-9790-0080C882687E')
}
# hqi 的第二個候選與 dvp 的第一個猜測，兩份字典不同
$second, $guess = if ($Data -eq 'toy') { '牛', '想' } else { '牫', '民' }
$named = @{ Space = 0x20; Enter = 0x0D; Escape = 0x1B; Backspace = 0x08; KP2 = 0x62; Shift = 0xA1; Comma = 0xBC; Down = 0x28; Quote = 0xDE; LBracket = 0xDB; Equal = 0xBB; Tab = 0x09 }

function Pump([int]$Milliseconds) {
    $until = [DateTime]::UtcNow.AddMilliseconds($Milliseconds)
    do {
        if ($App -eq 'wpf') {
            $frame = New-Object Windows.Threading.DispatcherFrame
            [void][Windows.Threading.Dispatcher]::CurrentDispatcher.BeginInvoke([Windows.Threading.DispatcherPriority]::Background, [Action]{ $frame.Continue = $false }.GetNewClosure())
            [Windows.Threading.Dispatcher]::PushFrame($frame)
        } else { [Windows.Forms.Application]::DoEvents() }
        Start-Sleep -Milliseconds 5
    } while ([DateTime]::UtcNow -lt $until)
}
function Foreground {
    for ($i = 0; $i -lt 10 -and [ZigenProbe]::GetForegroundWindow() -ne $handle; $i++) { [void][ZigenProbe]::Claim($handle); Pump 200 }
    if ([ZigenProbe]::GetForegroundWindow() -ne $handle) { throw '測試視窗不在前景，不送鍵' }
}
function Focus($Box) { [void]$Box.Focus(); Pump 150 }
function Use([string]$Name) {
    $got = [ZigenProbe]::Use($tips[$Name][0], $tips[$Name][1]); Pump 250
    if ($got -ne $tips[$Name][1]) { throw "目前的 profile 是 $got，不是 $Name" }
}
# 一串按鍵以空白分開；單一字元照字面，其他是 $named 的名稱
function Press([string]$Keys) {
    Foreground
    foreach ($k in $Keys.Split(' ')) {
        $vk = if ($k.Length -eq 1) { [byte][char]::ToUpperInvariant($k[0]) } else { [byte]$named[$k] }
        [ZigenProbe]::Key($vk); Pump 40
    }
    Pump 120
}
# WPF 的文字包含組字區；EDIT 只有送出的字，組字還在時另外給 $Sent
function Expect([string]$Step, [string]$Want, [string]$Sent = $Want, $Box = $script:box) {
    if ($App -eq 'winforms') { $Want = $Sent }
    # 引擎剛啟動或重啟時第一個按鍵要等它，最多 5 秒
    $until = [DateTime]::UtcNow.AddSeconds(5)
    while ($Box.Text -ne $Want -and [DateTime]::UtcNow -lt $until) { Pump 50 }
    [void]$checks.Add([ordered]@{ step = $Step; got = $Box.Text; want = $Want })
    if ($Box.Text -ne $Want) { throw "$Step：文字是「$($Box.Text)」，應為「$Want」" }
}
function Reset { $box.Text = ''; $other.Text = ''; Focus $box }

$win = $null
try {
    if ($App -eq 'wpf') {
        $win = New-Object Windows.Window
        $box, $other = (New-Object Windows.Controls.TextBox), (New-Object Windows.Controls.TextBox)
        $panel = New-Object Windows.Controls.StackPanel
        foreach ($b in $box, $other) { $b.FontSize = 28; [void]$panel.Children.Add($b) }
        $win.Content = $panel; $win.Title = '0c zigen probe'; $win.Width = 600; $win.Height = 200; $win.Topmost = $true
        $win.Show(); $handle = (New-Object Windows.Interop.WindowInteropHelper($win)).Handle
    } else {
        $win = New-Object Windows.Forms.Form
        $box, $other = (New-Object Windows.Forms.TextBox), (New-Object Windows.Forms.TextBox)
        $box.Dock = 'Top'; $other.Dock = 'Bottom'; $win.Font = New-Object Drawing.Font('Microsoft JhengHei UI', 20)
        $win.Controls.AddRange(@($box, $other)); $win.Text = '0c zigen probe'; $win.Width = 600; $win.Height = 200; $win.TopMost = $true
        $win.Show(); $handle = $win.Handle
    }
    Pump 500; Foreground; Focus $box

    if ($Engine -eq 'unavailable') {
        foreach ($kind in 'cangjie', 'quick') {
            Reset; Use $kind
            Press 'h q i 7 Space'; Expect "$kind 開不了時按鍵原樣交給應用程式" 'hqi7 '
        }
        Reset; Use 'zhuyin'; Press 'j'; Expect '注音照常' 'ㄨ' ''; Press 'Escape'; Expect '注音 Esc' ''
        if ($Swap) {
            Reset; Use 'cangjie'; Press 'h'; Expect '換引擎前' 'h'
            Set-Content -LiteralPath "$Out.swap" ''
            $until = [DateTime]::UtcNow.AddSeconds(30)
            while ((Test-Path -LiteralPath "$Out.swap") -and [DateTime]::UtcNow -lt $until) { Pump 100 }
            Press 'h q i Space'; Expect '換引擎後' 'h我'
        }
    } else {
        Use 'cangjie'
        Press 'h q i'; Expect '打碼顯示字根' '竹手戈' ''
        Press 'Space'; Expect '空白送出第一個字' '我'
        Reset; Press 'h q i KP2'; Expect '數字鍵盤選第二個' $second
        Reset; Press 'd v p Space'; Expect '空白列出猜測，不送出' '木女心' ''
        Press '1'; Expect '數字選猜測' $guess
        Reset; Press 'd u Backspace'; Expect '退格刪一碼' '木' ''
        Press 'u p Enter'; Expect 'Enter 送出字' '想'
        Reset; Press 'q q q q q q'; Expect '最多五碼' '手手手手手' ''
        Press 'Escape'; Expect 'Esc 清掉碼' ''
        Press 'h q i Comma'; Expect '標點先送字' '我，'
        Reset; Press '7 Space 7 Backspace'; Expect '沒有組字時交還按鍵' '7 '
        Reset; Press 'h q i Shift'; Expect '切英文時送字' '我'
        Press 'a'; Expect '英文模式' '我a'
        Press 'Shift a'; Expect '切回中文' '我a日' '我a'
        Press 'Escape'; Expect '切回中文後 Esc' '我a'

        Reset; Use 'quick'
        Press 'd p'; Expect '速成滿兩碼收字' '想' ''
        Press 'Enter'; Expect '速成 Enter 送出' '想'
        Reset; Press 'h i a f'; Expect '整句依詞選字' '風景' ''
        Press 'Enter'; Expect '送出整句' '風景'

        Reset; Use 'array'
        Press 't Space'; Expect '行列只有一個字時空白送出' '的'
        Reset; Press 'p u 2'; Expect '行列數字選簡碼' '胃'
        Reset; Press 'p u Space'; Expect '行列有重碼時停下來選' '0^7^' ''
        Press 'Down Enter'; Expect '行列方向鍵與 Enter 選字' '胃'
        Reset; Press 'w 1 2'; Expect '行列數字選符號' '、'
        Reset; Press '1 0'; Expect '行列沒有組字時數字交還' '10'

        Reset; Use 'dayi'
        Press 'd j Space'; Expect '大易空白送出' '明'
        Reset; Press 'd Space'; Expect '大易有重碼時停下來選' '日' ''
        Press 'Quote'; Expect "大易用 ' 選第二個" '曰'
        Reset; Press '4 Space Space'; Expect '大易數字是字根，空白選第一個' '四'
        Reset; Press 'Quote LBracket'; Expect '大易沒有組字時單按打標點' '，。'
        Reset; Press 'Equal Tab Quote'; Expect "大易按 = 再按 Tab 開 Emoji 選單，用 ' 選第二個" '😀'
        Reset; Press 'Equal Tab Escape d j Space'; Expect 'Emoji 選單按 Esc 關掉，接著打字' '明'

        Reset; Use 'cangjie'; Press 'h q i'
        Use 'quick'; Expect '倉頡換速成時送字' '我'
        Press 'd p'; Expect '換成速成' '我想' '我'
        Use 'zhuyin'; Expect '速成換注音時送字' '我想'
        Press 'j'; Expect '換成注音' '我想ㄨ' '我想'
        Press 'Escape'; Expect '注音 Esc' '我想'
        if (Test-Path "Registry::HKEY_CLASSES_ROOT\CLSID\{$($tips.microsoft[0])}") {
            Use 'cangjie'; Press 'h q i'
            Use 'microsoft'; Expect '倉頡換別的輸入法時送字' '我想我'
            Use 'quick'; Press 'd p Enter'; Expect '從別的輸入法換成速成' '我想我想'
        } else { [void]$checks.Add([ordered]@{ step = '這台電腦沒有微軟注音，沒試和它互換'; got = ''; want = '' }) }

        Reset; Use 'cangjie'; Press 'h q i'
        Focus $other; Expect '換輸入框時送字' '我'
        Press 'd u p Space'; Expect '另一個輸入框' '想' -Box $other
        Focus $box; Press 'a'; Expect '回到第一個輸入框' '我日' '我'
        Press 'Escape'; Expect '回到第一個輸入框 Esc' '我'
    }
    $report.passed = $true
} catch { $report.error = $_.Exception.Message } finally {
    if ($win) { $win.Close() }
    $report | ConvertTo-Json -Depth 4 | Set-Content -LiteralPath $Out -Encoding UTF8
}
