@echo off
setlocal
cd /d "%~dp0"

set "EXE="
if /i "%PROCESSOR_ARCHITECTURE%"=="AMD64" (
  if exist "bin\windows_amd64\antigravity-dashboard.exe" set "EXE=bin\windows_amd64\antigravity-dashboard.exe"
) else if /i "%PROCESSOR_ARCHITEW6432%"=="AMD64" (
  if exist "bin\windows_amd64\antigravity-dashboard.exe" set "EXE=bin\windows_amd64\antigravity-dashboard.exe"
)
if not defined EXE (
  if exist "bin\windows_386\antigravity-dashboard.exe" set "EXE=bin\windows_386\antigravity-dashboard.exe"
)
if not defined EXE (
  if exist "antigravity-dashboard.exe" set "EXE=antigravity-dashboard.exe"
)
if not defined EXE (
  echo antigravity-dashboard binary not found in bin\windows_amd64\ or bin\windows_386\.
  pause
  exit /b 1
)

start "" "%EXE%" %*
