@echo off
setlocal
pushd "%~dp0" || exit /b 1
py -3 -B serve.py --open
if errorlevel 1 pause
popd
