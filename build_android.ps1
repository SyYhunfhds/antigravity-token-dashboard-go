param(
  [switch]$SkipFrontend,
  [string]$Version = ""
)

$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot

# 1. Resolve Android SDK & Java tools
$sdkRoot = if ($env:ANDROID_HOME) { $env:ANDROID_HOME } elseif ($env:ANDROID_SDK_ROOT) { $env:ANDROID_SDK_ROOT } else { "" }
if (-not $sdkRoot -or -not (Test-Path $sdkRoot)) {
  throw "ANDROID_HOME or ANDROID_SDK_ROOT is not set or does not exist."
}

$platformDirs = Get-ChildItem -Directory (Join-Path $sdkRoot "platforms") -ErrorAction SilentlyContinue |
  Where-Object { $_.Name -match '^android-(\d+)$' -and [int]$Matches[1] -ge 34 } |
  Sort-Object { [int]($_.Name -replace '^android-', '') } -Descending
if (-not $platformDirs) {
  throw "No Android platform >= android-34 found under $sdkRoot\platforms"
}
$androidJar = Join-Path $platformDirs[0].FullName "android.jar"

$btDirs = Get-ChildItem -Directory (Join-Path $sdkRoot "build-tools") -ErrorAction SilentlyContinue |
  Where-Object { $_.Name -match '^(\d+)\.' -and [int]$Matches[1] -ge 34 } |
  Sort-Object { [version]($_.Name -replace '-.*$', '') } -Descending
if (-not $btDirs) {
  throw "No Android build-tools >= 34 found under $sdkRoot\build-tools"
}
$btDir = $btDirs[0].FullName

$aapt2 = Join-Path $btDir "aapt2.exe"
$d8 = Join-Path $btDir "d8.bat"
$zipalign = Join-Path $btDir "zipalign.exe"
$apksigner = Join-Path $btDir "apksigner.bat"

$javaBin = if ($env:JAVA_HOME) { Join-Path $env:JAVA_HOME "bin" } else { "" }
$javac = if ($javaBin -and (Test-Path (Join-Path $javaBin "javac.exe"))) { Join-Path $javaBin "javac.exe" } else { "javac" }
$keytool = if ($javaBin -and (Test-Path (Join-Path $javaBin "keytool.exe"))) { Join-Path $javaBin "keytool.exe" } else { "keytool" }
$pythonExe = if (Get-Command python -ErrorAction SilentlyContinue) { "python" } elseif (Get-Command python3 -ErrorAction SilentlyContinue) { "python3" } else { throw "python or python3 is required to repack APK entries." }

# 2. Resolve App Version & Version Code
if (-not $Version) {
  if ($env:APP_VERSION) {
    $Version = $env:APP_VERSION
  } elseif ($env:GITHUB_REF_NAME) {
    $Version = $env:GITHUB_REF_NAME
  } else {
    try {
      $gitTag = (& git describe --tags --abbrev=0 2>$null)
      if ($LASTEXITCODE -eq 0 -and $gitTag) {
        $Version = $gitTag.Trim()
      }
    } catch {}
  }
}
if (-not $Version) { $Version = "dev" }

$versionCode = 1
if ($Version -match '^v?(\d+)\.(\d+)\.(\d+)') {
  $versionCode = ([int]$Matches[1] * 10000) + ([int]$Matches[2] * 100) + [int]$Matches[3]
  if ($versionCode -lt 1) { $versionCode = 1 }
}

Write-Host "Building Android APK ($Version, code=$versionCode) using $($platformDirs[0].Name) / build-tools $($btDirs[0].Name) ..."

# 3. Build React frontend unless skipped
if (-not $SkipFrontend) {
  Write-Host "Building React frontend (web/) ..."
  & pnpm --dir web build
  if ($LASTEXITCODE -ne 0) { throw "Frontend build failed" }
}

$webDist = Join-Path $PSScriptRoot "web\dist"
if (-not (Test-Path (Join-Path $webDist "index.html"))) {
  $webDist = Join-Path $PSScriptRoot "assets\dashboard"
}
if (-not (Test-Path (Join-Path $webDist "index.html"))) {
  throw "Frontend build output not found in web\dist or assets\dashboard."
}

# 4. Prepare transient build directory
$buildDir = Join-Path $PSScriptRoot "android\build"
if (Test-Path $buildDir) {
  Remove-Item -Recurse -Force $buildDir
}
$assetsStage = Join-Path $buildDir "assets\dashboard"
$genDir = Join-Path $buildDir "gen"
$classesDir = Join-Path $buildDir "classes"
$dexDir = Join-Path $buildDir "dex"
New-Item -ItemType Directory -Force -Path $assetsStage, $genDir, $classesDir, $dexDir | Out-Null

Get-ChildItem -Path $webDist -Force | Where-Object { $_.Name -ne ".gitkeep" } | ForEach-Object {
  Copy-Item -Recurse -Force $_.FullName $assetsStage
}
$pricingJson = Join-Path $PSScriptRoot "assets\config\pricing.json"
if (Test-Path $pricingJson) {
  Copy-Item -Force $pricingJson (Join-Path $assetsStage "pricing.json")
}

# Generate BuildMeta.java inside build/gen (never dirties tracked files)
$metaPkgDir = Join-Path $genDir "com\syyhunfhds\antigravitydashboard"
New-Item -ItemType Directory -Force -Path $metaPkgDir | Out-Null
$escapedVer = $Version.Replace('\', '\\').Replace('"', '\"')
$buildMetaSrc = @"
package com.syyhunfhds.antigravitydashboard;

public final class BuildMeta {
    public static final String APP_VERSION = "$escapedVer";
    private BuildMeta() {}
}
"@
[System.IO.File]::WriteAllText((Join-Path $metaPkgDir "BuildMeta.java"), $buildMetaSrc, [System.Text.UTF8Encoding]::new($false))

# 5. Compile & link resources with aapt2
$resZip = Join-Path $buildDir "res.zip"
$unsignedApk = Join-Path $buildDir "unsigned.apk"
& $aapt2 compile --dir (Join-Path $PSScriptRoot "android\res") -o $resZip
if ($LASTEXITCODE -ne 0) { throw "aapt2 compile failed" }

& $aapt2 link `
  -I $androidJar `
  --manifest (Join-Path $PSScriptRoot "android\AndroidManifest.xml") `
  -A (Join-Path $buildDir "assets") `
  --java $genDir `
  --version-code $versionCode `
  --version-name $Version `
  --min-sdk-version 26 `
  --target-sdk-version 34 `
  -o $unsignedApk `
  $resZip
if ($LASTEXITCODE -ne 0) { throw "aapt2 link failed" }

# 6. Compile Java 17 sources
$javaFiles = @(
  (Get-ChildItem -Recurse -File (Join-Path $PSScriptRoot "android\src") -Filter "*.java").FullName
  (Get-ChildItem -Recurse -File $genDir -Filter "*.java").FullName
)
& $javac -encoding UTF-8 -source 17 -target 17 -Xlint:-options -classpath $androidJar -d $classesDir $javaFiles
if ($LASTEXITCODE -ne 0) { throw "javac compilation failed" }

# 7. Dex classes with d8
$classFiles = (Get-ChildItem -Recurse -File $classesDir -Filter "*.class").FullName
$joinedClasses = ($classFiles | ForEach-Object { '"' + $_ + '"' }) -join " "
& cmd /c "`"$d8`" --release --min-api 26 --lib `"$androidJar`" --output `"$dexDir`" $joinedClasses"
if ($LASTEXITCODE -ne 0) { throw "d8 dexing failed" }

# 8. Repack APK with normalized POSIX paths + uncompressed classes.dex, then zipalign
$repackedApk = Join-Path $buildDir "repacked.apk"
$dexFile = Join-Path $dexDir "classes.dex"
$repackPy = @"
import sys, zipfile

src_apk, dex_path, dst_apk = sys.argv[1], sys.argv[2], sys.argv[3]
STORED_EXTS = (".png", ".ico", ".webp")

with zipfile.ZipFile(src_apk, "r") as zin, zipfile.ZipFile(dst_apk, "w") as zout:
    for info in zin.infolist():
        if info.is_dir():
            continue
        norm_name = info.filename.replace("\\", "/")
        if norm_name == "classes.dex" or norm_name == "META-INF/MANIFEST.MF":
            continue
        lower = norm_name.lower()
        comp = zipfile.ZIP_STORED if (
            info.compress_type == zipfile.ZIP_STORED
            or norm_name == "resources.arsc"
            or lower.endswith(STORED_EXTS)
        ) else zipfile.ZIP_DEFLATED
        out_info = zipfile.ZipInfo(norm_name, date_time=info.date_time)
        out_info.compress_type = comp
        out_info.external_attr = info.external_attr
        zout.writestr(out_info, zin.read(info.filename), compress_type=comp)
    zout.write(dex_path, "classes.dex", compress_type=zipfile.ZIP_STORED)
"@
$repackScript = Join-Path $buildDir "repack_apk.py"
[System.IO.File]::WriteAllText($repackScript, $repackPy, [System.Text.UTF8Encoding]::new($false))
& $pythonExe $repackScript $unsignedApk $dexFile $repackedApk
if ($LASTEXITCODE -ne 0) { throw "Repacking APK with classes.dex failed" }

$alignedApk = Join-Path $buildDir "aligned.apk"
& $zipalign -f -p 4 $repackedApk $alignedApk
if ($LASTEXITCODE -ne 0) { throw "zipalign failed" }

# 9. Resolve signing keystore (env release keystore or ephemeral debug keystore in TEMP)
$ksPath = $env:ANDROID_KEYSTORE_PATH
$ksPass = $env:ANDROID_KEYSTORE_PASS
$ksAlias = $env:ANDROID_KEY_ALIAS
$keyPass = $env:ANDROID_KEY_PASS

if (-not $ksPath -or -not (Test-Path $ksPath)) {
  $ksPath = Join-Path $env:TEMP "antigravity-android-debug.keystore"
  $ksPass = "android"
  $ksAlias = "androiddebugkey"
  $keyPass = "android"
  if (-not (Test-Path $ksPath)) {
    Write-Host "Generating local dev keystore at $ksPath ..."
    & $keytool -genkeypair -noprompt `
      -keystore $ksPath `
      -storepass $ksPass `
      -alias $ksAlias `
      -keypass $keyPass `
      -keyalg RSA `
      -keysize 2048 `
      -validity 10000 `
      -dname "CN=Antigravity Debug,O=Antigravity,C=US" | Out-Null
    if ($LASTEXITCODE -ne 0) { throw "keytool failed to generate dev keystore" }
  }
}

# 10. Sign & verify APK
$outDir = Join-Path $PSScriptRoot "bin\android"
New-Item -ItemType Directory -Force -Path $outDir | Out-Null
$versionedApk = Join-Path $outDir "antigravity-dashboard-$Version-android.apk"
$genericApk = Join-Path $outDir "antigravity-dashboard-android.apk"

& cmd /c "`"$apksigner`" sign --ks `"$ksPath`" --ks-pass `"pass:$ksPass`" --ks-key-alias `"$ksAlias`" --key-pass `"pass:$keyPass`" --v1-signing-enabled true --v2-signing-enabled true --v3-signing-enabled true --out `"$versionedApk`" `"$alignedApk`""
if ($LASTEXITCODE -ne 0) { throw "apksigner sign failed" }

Copy-Item -Force $versionedApk $genericApk

Write-Host "Verifying APK signature ..."
& cmd /c "`"$apksigner`" verify --verbose `"$versionedApk`""
if ($LASTEXITCODE -ne 0) { throw "apksigner verify failed" }

$apkSize = (Get-Item $versionedApk).Length
Write-Host "`nBuilt Android APK: $versionedApk ($apkSize bytes)"
