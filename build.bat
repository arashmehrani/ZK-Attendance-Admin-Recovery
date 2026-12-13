@echo off
setlocal EnableExtensions
cd /d "%~dp0"

echo === ZK Attendance Admin Recovery ===
echo.

if not exist "go.mod" goto no_project

rem --- 1. Go toolchain -------------------------------------------------------
where go >nul 2>nul
if errorlevel 1 goto no_go

for /f "tokens=3" %%v in ('go version') do set "GOVER=%%v"
set "GOVER=%GOVER:go=%"
for /f "tokens=1,2 delims=." %%a in ("%GOVER%") do (
  set "GOMAJOR=%%a"
  set "GOMINOR=%%b"
)
if "%GOMAJOR%"=="" goto no_go
if %GOMAJOR% LSS 1 goto old_go
if %GOMAJOR% EQU 1 if %GOMINOR% LSS 26 goto old_go
echo [ok] Go %GOVER%

rem --- 2. Manifest resource (window style, tooltips, DPI) --------------------
if not exist "cmd\zkadmin\rsrc.syso" goto no_syso
echo [ok] cmd\zkadmin\rsrc.syso

rem --- 3. Module dependencies ------------------------------------------------
go mod download
if errorlevel 1 goto no_deps
echo [ok] module dependencies

rem --- build -----------------------------------------------------------------
if not exist dist mkdir dist

set CGO_ENABLED=0
set GOOS=windows
set GOARCH=amd64

echo.
echo Building...
go build -ldflags "-H windowsgui -s -w" -o dist\zk-attendance-admin-recovery.exe .\cmd\zkadmin
if errorlevel 1 goto build_failed

echo.
for %%F in ("dist\zk-attendance-admin-recovery.exe") do echo [ok] dist\zk-attendance-admin-recovery.exe  (%%~zF bytes)

rem --- license files ship with the binary -----------------------------------
copy /y "LICENSE" "dist\LICENSE" >nul
copy /y "THIRD-PARTY-NOTICES.md" "dist\THIRD-PARTY-NOTICES.md" >nul
copy /y "internal\ui\assets\OFL.txt" "dist\OFL-Vazirmatn.txt" >nul
echo [ok] dist\LICENSE, dist\THIRD-PARTY-NOTICES.md, dist\OFL-Vazirmatn.txt
echo.
echo Done: %CD%\dist\zk-attendance-admin-recovery.exe
exit /b 0

rem --- failures --------------------------------------------------------------
:no_project
echo [x] go.mod not found in %CD%
echo.
echo     Run build.bat from the project folder.
exit /b 2

:no_go
echo [x] Go is not installed, or not on PATH.
echo.
echo     Install Go 1.26 or newer:
echo       winget install GoLang.Go
echo     or download from https://go.dev/dl/
echo.
echo     Then close and reopen the window, and check with:  go version
exit /b 2

:old_go
echo [x] Go %GOVER% is too old; this module needs 1.26 or newer.
echo.
echo     Upgrade:
echo       winget upgrade GoLang.Go
echo     or download from https://go.dev/dl/
exit /b 2

:no_syso
echo [x] cmd\zkadmin\rsrc.syso is missing.
echo.
echo     It carries the manifest that makes the window draw and its tooltips
echo     work; without it the app exits at startup. Regenerate it once with:
echo.
echo       go run github.com/akavel/rsrc@latest -manifest cmd\zkadmin\zkadmin.manifest -arch amd64 -o cmd\zkadmin\rsrc.syso
echo.
exit /b 2

:no_deps
echo [x] Go could not download the module dependencies.
echo.
echo     Check the network, then retry. If you are behind a proxy:
echo       go env -w GOPROXY=https://proxy.golang.org,direct
echo       go env -w HTTPS_PROXY=http://user:pass@host:port
echo     With the modules already cached, this step also works offline.
exit /b 2

:build_failed
echo.
echo [x] Build failed. The compiler message above says why.
exit /b 1
