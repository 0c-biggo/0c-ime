@echo off
rem Windows x64: build 0c-neural.exe with MSVC, C runtime linked statically (/MT).
rem qsel.c is compiled twice (plain C and /arch:AVX2); qsel_dispatch.c picks one by CPU,
rem as the Makefile does on x86.  See README.md.
rem   build_windows.cmd [output dir]     default build\windows
setlocal
set "SRC=%~dp0"
set "OUT=%~1"
if "%OUT%"=="" set "OUT=%SRC%build\windows"
set "VSWHERE=%ProgramFiles(x86)%\Microsoft Visual Studio\Installer\vswhere.exe"
for /f "usebackq delims=" %%i in (`"%VSWHERE%" -latest -products * -requires Microsoft.VisualStudio.Component.VC.Tools.x86.x64 -property installationPath`) do set "VS=%%i"
if not defined VS (echo build_windows: no MSVC x64 toolset found 1>&2 & exit /b 1)
call "%VS%\VC\Auxiliary\Build\vcvars64.bat" >nul || exit /b 1
if not exist "%OUT%" mkdir "%OUT%" || exit /b 1
set CFLAGS=/nologo /O2 /std:c11 /experimental:c11atomics /MT /utf-8 /W3 /D_CRT_SECURE_NO_WARNINGS
cl %CFLAGS% /DQSEL_VARIANT=base /c "%SRC%qsel.c" /Fo"%OUT%\qsel_base.obj" || exit /b 1
cl %CFLAGS% /arch:AVX2 /DQSEL_VARIANT=avx2 /c "%SRC%qsel.c" /Fo"%OUT%\qsel_avx2.obj" || exit /b 1
cl %CFLAGS% /c "%SRC%qsel_dispatch.c" /Fo"%OUT%\qsel_dispatch.obj" || exit /b 1
rem SHA-256 of the sources in this order (same as the Makefile and scripts/hf_models.py), embedded in the worker
set "SHA="
for /f "usebackq delims=" %%h in (`powershell -NoProfile -Command "$m = New-Object IO.MemoryStream; foreach ($f in 'worker.c','qsel.c','qsel.h','qsel_variant.h','qsel_dispatch.c','qsel_win.h') { $b = [IO.File]::ReadAllBytes($env:SRC + $f); $m.Write($b, 0, $b.Length) }; [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($m.ToArray())).Replace('-', '').ToLower()"`) do set "SHA=%%h"
if not defined SHA (echo build_windows: cannot hash the sources 1>&2 & exit /b 1)
cl %CFLAGS% /DQSEL_SOURCE_SHA=\"%SHA%\" /c "%SRC%worker.c" /Fo"%OUT%\worker.obj" || exit /b 1
link /nologo /OUT:"%OUT%\0c-neural.exe" /SUBSYSTEM:CONSOLE "%OUT%\worker.obj" "%OUT%\qsel_base.obj" "%OUT%\qsel_avx2.obj" "%OUT%\qsel_dispatch.obj" || exit /b 1
echo %OUT%\0c-neural.exe
