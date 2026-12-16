@echo off
rem Build the same server as package_windows.py, plus the native replay drivers.
call "%~dp0..\..\scripts\build_native_windows.cmd" "%~1" "%~2" drivers
exit /b %errorlevel%
