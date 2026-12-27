$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

# 1. Build React + Vite frontend with pnpm
Write-Host "Building React frontend (web/) ..."
pnpm --dir web build
if ($LASTEXITCODE -ne 0) {
  throw "Frontend build failed"
}

# 2. Sync web/dist into assets/dashboard/ for go:embed (preserving .gitkeep)
Write-Host "Syncing web/dist -> assets/dashboard ..."
if (Test-Path "assets\dashboard") {
  Get-ChildItem -Path "assets\dashboard" -Force | Where-Object { $_.Name -ne ".gitkeep" } | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue
} else {
  New-Item -ItemType Directory -Force -Path "assets\dashboard" | Out-Null
}
Copy-Item -Recurse -Force "web\dist\*" "assets\dashboard\"

# 3. Cross-compile all 6 targets via GoFrame CLI (base options in hack/config.yaml -> gfcli.build)
Write-Host "Running gf build for Windows (amd64,386 with windowsgui) ..."
gf build --system windows --arch amd64,386 --extra '-trimpath -ldflags=\"-s -w -H=windowsgui\"'
if ($LASTEXITCODE -ne 0) {
  throw "gf build (windows) failed"
}

Write-Host "Running gf build for Linux (amd64,386) ..."
gf build --system linux --arch amd64,386 --extra '-trimpath -ldflags=\"-s -w\"'
if ($LASTEXITCODE -ne 0) {
  throw "gf build (linux) failed"
}

Write-Host "Running gf build for macOS (darwin arm64,amd64) ..."
gf build --system darwin --arch arm64,amd64 --extra '-trimpath -ldflags=\"-s -w\"'
if ($LASTEXITCODE -ne 0) {
  throw "gf build (darwin) failed"
}

# 3b. Build Android WebView APK when Android SDK is configured
if ($env:ANDROID_HOME -or $env:ANDROID_SDK_ROOT) {
  Write-Host "Building Android APK (build_android.ps1 -SkipFrontend) ..."
  & (Join-Path $PSScriptRoot "build_android.ps1") -SkipFrontend
  if ($LASTEXITCODE -ne 0) {
    throw "Android APK build failed"
  }
}

# 4. Refresh release folder and zip archive matching gf build layout
Write-Host "Refreshing dist/Antigravity扩展-额度计费.zip ..."
$distDir = Join-Path $PSScriptRoot "dist\Antigravity扩展-额度计费"
if (Test-Path $distDir) {
  Remove-Item -Recurse -Force $distDir -ErrorAction SilentlyContinue
}
$targets = @(
  @{ Sub = "windows_amd64"; File = "antigravity-dashboard.exe" },
  @{ Sub = "windows_386";   File = "antigravity-dashboard.exe" },
  @{ Sub = "linux_amd64";   File = "antigravity-dashboard" },
  @{ Sub = "linux_386";     File = "antigravity-dashboard" },
  @{ Sub = "darwin_arm64";  File = "antigravity-dashboard" },
  @{ Sub = "darwin_amd64";  File = "antigravity-dashboard" }
)
foreach ($t in $targets) {
  $dstSub = Join-Path $distDir ("bin\" + $t.Sub)
  New-Item -ItemType Directory -Force -Path $dstSub | Out-Null
  Copy-Item -Force (Join-Path $PSScriptRoot ("bin\" + $t.Sub + "\" + $t.File)) (Join-Path $dstSub $t.File)
}
Copy-Item -Force (Join-Path $PSScriptRoot "LICENSE") (Join-Path $distDir "LICENSE")
Copy-Item -Force (Join-Path $PSScriptRoot "README.md") (Join-Path $distDir "README.md")
Copy-Item -Force (Join-Path $PSScriptRoot "open_dashboard_go.bat") (Join-Path $distDir "open_dashboard_go.bat")

# Ensure Unix scripts stay LF in both root and dist
foreach ($unixScript in @("open_dashboard_go.sh", "open_dashboard_go.command", "build_mac.sh")) {
  $srcPath = Join-Path $PSScriptRoot $unixScript
  $dstPath = Join-Path $distDir $unixScript
  $lf = [System.IO.File]::ReadAllText($srcPath).Replace("`r`n", "`n")
  [System.IO.File]::WriteAllText($srcPath, $lf, [System.Text.UTF8Encoding]::new($false))
  [System.IO.File]::WriteAllText($dstPath, $lf, [System.Text.UTF8Encoding]::new($false))
}

# Build ZIP archive (using python zipfile when available to preserve 0755 executable bits on Linux/macOS)
$zipPath = Join-Path $PSScriptRoot "dist\Antigravity扩展-额度计费.zip"
if (Test-Path $zipPath) {
  Remove-Item -Force $zipPath
}
if (Get-Command python -ErrorAction SilentlyContinue) {
  @'
import os, sys, zipfile
dist_dir, zip_path = sys.argv[1], sys.argv[2]
base = os.path.dirname(dist_dir)
with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED) as zf:
    for dp, _, fns in os.walk(dist_dir):
        for fn in sorted(fns):
            full = os.path.join(dp, fn)
            rel = os.path.relpath(full, base).replace("\\", "/")
            zi = zipfile.ZipInfo(rel)
            zi.compress_type = zipfile.ZIP_DEFLATED
            is_exec = (
                fn.endswith(".sh")
                or fn.endswith(".command")
                or (("linux_" in rel or "darwin_" in rel) and not fn.endswith(".exe"))
            )
            zi.external_attr = (0o755 if is_exec else 0o644) << 16
            with open(full, "rb") as f:
                zf.writestr(zi, f.read())
'@ | python - $distDir $zipPath
  if ($LASTEXITCODE -ne 0) {
    throw "Failed to create zip archive"
  }
} else {
  Compress-Archive -Path $distDir -DestinationPath $zipPath -Force
}

Write-Host "`nBuilt binaries:"
Get-ChildItem -Recurse -File "bin" | Where-Object { $_.Name -notlike "*.exe~" } | Select-Object FullName, Length | Format-Table -AutoSize
Write-Host "Release archive: $zipPath ($( (Get-Item $zipPath).Length ) bytes)"
