@echo off
rem Build the x64 C server with Visual Studio 2022; the test wrapper also requests replay drivers.
setlocal
if "%~1"=="" (echo Usage: build_native_windows.cmd output-directory [zhconv.inc] [drivers] 1>&2 & exit /b 1)
set "OUT=%~f1"
set "TABLE=%~f2"
set "ROOT=%~dp0.."
set "CORE=%ROOT%\core\native"
set "HOST=%ROOT%\internal\nativeneural"
set "VSWHERE=%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe"
for /f "usebackq delims=" %%i in (`"%VSWHERE%" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VS=%%i"
if not defined VS (echo Missing MSVC x64 toolset 1>&2 & exit /b 1)
call "%VS%\VC\Auxiliary\Build\vcvars64.bat" >nul || exit /b 1
if not exist "%OUT%" mkdir "%OUT%" || exit /b 1
pushd "%OUT%" || exit /b 1
set FLAGS=/nologo /O2 /std:c17 /experimental:c11atomics /MT /utf-8 /W3 /we4013 /we4312 /D_CRT_SECURE_NO_WARNINGS /DYYJSON_DISABLE_UTILS=1 /DYYJSON_DISABLE_INCR_READER=1
set FLAGS=%FLAGS% /I"%ROOT%\internal\nativeipc" /I"%CORE%" /I"%HOST%" /I"%ROOT%\internal\nativedata" /I"%ROOT%\internal\nativeuser" /I"%ROOT%\internal\product" /I.
if "%ZC_PRODUCT%"=="zigen" set FLAGS=%FLAGS% /DZC_PRODUCT_ZIGEN
powershell.exe -NoProfile -Command "$lines=foreach($line in Get-Content -Encoding utf8 -LiteralPath ($env:ROOT+'\core\english\alnum.tsv')){if($line -cmatch '^([a-z0-9]+)\s+(literal|keys)(?:\s|$)'){$tag=if($Matches[2] -eq 'keys'){'KEYS'}else{'TOKEN'};'{'+[char]34+$Matches[1]+[char]34+','+$tag+'},'}elseif($line -and !$line.StartsWith('#')){throw 'invalid alnum.tsv'}};Set-Content -LiteralPath alnum.inc -Value $lines -Encoding ascii" || goto fail
if defined TABLE (
    copy /y "%TABLE%" zhconv.inc >nul || goto fail
) else (
    python "%ROOT%\scripts\native_zhconv_table.py" zhconv.inc || goto fail
)
if not exist obj mkdir obj || goto fail
cl %FLAGS% /Foobj\ /c "%CORE%\*.c" "%ROOT%\internal\nativedata\*.c" "%ROOT%\internal\nativeuser\*.c" "%CORE%\third_party\yyjson\yyjson.c" "%HOST%\worker.c" "%HOST%\process_windows.c" "%HOST%\package.c" "%HOST%\digest.c" "%HOST%\supervisor.c" || goto fail
if not exist ipcobj mkdir ipcobj || goto fail
set "IPC=%ROOT%\internal\nativeipc"
cl %FLAGS% /Foipcobj\ /c "%IPC%\api.c" "%IPC%\ipc.c" "%IPC%\pipes.c" "%IPC%\request.c" "%IPC%\service.c" "%IPC%\settings.c" "%IPC%\snapshot.c" "%IPC%\table.c" "%IPC%\vocab*.c" || goto fail
lib /nologo /out:native.lib obj\*.obj ipcobj\*.obj || goto fail
set "SERVER=%ROOT%\cmd\0c-server\native"
set SERVERFLAGS=
if defined ZC_NATIVE_VERSION set SERVERFLAGS=/DZC_BUILD_VERSION=\"%ZC_NATIVE_VERSION%\"
if "%ZC_NATIVE_E2E%"=="1" set SERVERFLAGS=%SERVERFLAGS% /DZC_E2E_TEST
cl %FLAGS% %SERVERFLAGS% /I"%SERVER%" "%SERVER%\api_config.c" "%SERVER%\host.c" "%SERVER%\offline.c" "%SERVER%\stdio.c" "%SERVER%\recall.c" "%SERVER%\diagnose.c" "%SERVER%\models.c" "%SERVER%\windows\*.c" native.lib bcrypt.lib advapi32.lib /Fe:0c-server.exe || goto fail
if not "%~3"=="drivers" goto done
set "DRIVERS=%ROOT%\internal\nativecheck\testdata"
cl %FLAGS% "%DRIVERS%\ipc.c" native.lib bcrypt.lib advapi32.lib /Fe:ipc.exe || goto fail
for %%d in (decode neural save_schedule) do (
    cl %FLAGS% "%DRIVERS%\%%d.c" native.lib bcrypt.lib /Fe:%%d.exe || goto fail
)
:done
popd
exit /b 0
:fail
popd
exit /b 1
