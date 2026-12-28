#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "${SCRIPT_DIR}"

# 1. Resolve Android SDK
SDK_ROOT="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [[ -z "${SDK_ROOT}" || ! -d "${SDK_ROOT}" ]]; then
  echo "ERROR: ANDROID_HOME or ANDROID_SDK_ROOT is not set or does not exist." >&2
  exit 1
fi

PLATFORM_DIR="$(find "${SDK_ROOT}/platforms" -maxdepth 1 -mindepth 1 -type d -name 'android-*' | awk -F- '$NF >= 34' | sort -t- -k2 -nr | head -n1)"
if [[ -z "${PLATFORM_DIR}" ]]; then
  echo "ERROR: No Android platform >= android-34 found under ${SDK_ROOT}/platforms" >&2
  exit 1
fi
ANDROID_JAR="${PLATFORM_DIR}/android.jar"

BT_DIR="$(find "${SDK_ROOT}/build-tools" -maxdepth 1 -mindepth 1 -type d | awk -F/ '{v=$NF; split(v,a,"."); if (a[1] >= 34) print $0}' | sort -V | tail -n1)"
if [[ -z "${BT_DIR}" ]]; then
  echo "ERROR: No Android build-tools >= 34 found under ${SDK_ROOT}/build-tools" >&2
  exit 1
fi

AAPT2="${BT_DIR}/aapt2"
D8="${BT_DIR}/d8"
ZIPALIGN="${BT_DIR}/zipalign"
APKSIGNER="${BT_DIR}/apksigner"

# 2. Resolve App Version & Version Code
VERSION="${APP_VERSION:-${GITHUB_REF_NAME:-}}"
if [[ -z "${VERSION}" ]]; then
  VERSION="$(git describe --tags --abbrev=0 2>/dev/null || echo 'dev')"
fi

VERSION_CODE=1
if [[ "${VERSION}" =~ ^v?([0-9]+)\.([0-9]+)\.([0-9]+) ]]; then
  MAJOR="${BASH_REMATCH[1]}"
  MINOR="${BASH_REMATCH[2]}"
  PATCH="${BASH_REMATCH[3]}"
  VERSION_CODE=$(( MAJOR * 10000 + MINOR * 100 + PATCH ))
  if (( VERSION_CODE < 1 )); then VERSION_CODE=1; fi
fi

echo "Building Android APK (${VERSION}, code=${VERSION_CODE}) using $(basename "${PLATFORM_DIR}") / build-tools $(basename "${BT_DIR}") ..."

# 3. Build React frontend unless SKIP_FRONTEND=1
if [[ "${SKIP_FRONTEND:-0}" != "1" ]]; then
  echo "Building React frontend (web/) ..."
  pnpm --dir web build
fi

WEB_DIST="${SCRIPT_DIR}/web/dist"
if [[ ! -f "${WEB_DIST}/index.html" ]]; then
  WEB_DIST="${SCRIPT_DIR}/assets/dashboard"
fi
if [[ ! -f "${WEB_DIST}/index.html" ]]; then
  echo "ERROR: Frontend build output not found in web/dist or assets/dashboard." >&2
  exit 1
fi

# 4. Prepare transient build directory
BUILD_DIR="${SCRIPT_DIR}/android/build"
rm -rf "${BUILD_DIR}"
ASSETS_STAGE="${BUILD_DIR}/assets/dashboard"
GEN_DIR="${BUILD_DIR}/gen"
CLASSES_DIR="${BUILD_DIR}/classes"
DEX_DIR="${BUILD_DIR}/dex"
mkdir -p "${ASSETS_STAGE}" "${GEN_DIR}" "${CLASSES_DIR}" "${DEX_DIR}"

cp -R "${WEB_DIST}/." "${ASSETS_STAGE}/"
rm -f "${ASSETS_STAGE}/.gitkeep"
if [[ -f "${SCRIPT_DIR}/assets/config/pricing.json" ]]; then
  cp "${SCRIPT_DIR}/assets/config/pricing.json" "${ASSETS_STAGE}/pricing.json"
fi

# Generate BuildMeta.java inside android/build/gen
META_DIR="${GEN_DIR}/com/syyhunfhds/antigravitydashboard"
mkdir -p "${META_DIR}"
cat > "${META_DIR}/BuildMeta.java" <<EOF
package com.syyhunfhds.antigravitydashboard;

public final class BuildMeta {
    public static final String APP_VERSION = "${VERSION}";
    private BuildMeta() {}
}
EOF

# 5. Compile & link resources with aapt2
RES_ZIP="${BUILD_DIR}/res.zip"
UNSIGNED_APK="${BUILD_DIR}/unsigned.apk"
"${AAPT2}" compile --dir "${SCRIPT_DIR}/android/res" -o "${RES_ZIP}"
"${AAPT2}" link \
  -I "${ANDROID_JAR}" \
  --manifest "${SCRIPT_DIR}/android/AndroidManifest.xml" \
  -A "${BUILD_DIR}/assets" \
  --java "${GEN_DIR}" \
  --version-code "${VERSION_CODE}" \
  --version-name "${VERSION}" \
  --min-sdk-version 26 \
  --target-sdk-version 34 \
  -o "${UNSIGNED_APK}" \
  "${RES_ZIP}"

# 6. Compile Java 17 sources
mapfile -t JAVA_FILES < <(find "${SCRIPT_DIR}/android/src" "${GEN_DIR}" -type f -name '*.java')
javac -encoding UTF-8 -source 17 -target 17 -Xlint:-options -classpath "${ANDROID_JAR}" -d "${CLASSES_DIR}" "${JAVA_FILES[@]}"

# 7. Dex classes with d8
mapfile -t CLASS_FILES < <(find "${CLASSES_DIR}" -type f -name '*.class')
"${D8}" --release --min-api 26 --lib "${ANDROID_JAR}" --output "${DEX_DIR}" "${CLASS_FILES[@]}"

# 8. Repack APK with normalized POSIX paths + uncompressed classes.dex, then zipalign
REPACKED_APK="${BUILD_DIR}/repacked.apk"
python3 - "${UNSIGNED_APK}" "${DEX_DIR}/classes.dex" "${REPACKED_APK}" <<'PY'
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
PY
ALIGNED_APK="${BUILD_DIR}/aligned.apk"
"${ZIPALIGN}" -f -p 4 "${REPACKED_APK}" "${ALIGNED_APK}"

# 9. Resolve signing keystore
KS_PATH="${ANDROID_KEYSTORE_PATH:-}"
KS_PASS="${ANDROID_KEYSTORE_PASS:-}"
KS_ALIAS="${ANDROID_KEY_ALIAS:-}"
KEY_PASS="${ANDROID_KEY_PASS:-}"

if [[ -z "${KS_PATH}" || ! -f "${KS_PATH}" ]]; then
  mkdir -p "${HOME}/.android"
  KS_PATH="${HOME}/.android/debug.keystore"
  KS_PASS="android"
  KS_ALIAS="androiddebugkey"
  KEY_PASS="android"
  if [[ ! -f "${KS_PATH}" ]]; then
    echo "Generating local/CI debug keystore at ${KS_PATH} ..."
    keytool -genkeypair -noprompt \
      -keystore "${KS_PATH}" \
      -storepass "${KS_PASS}" \
      -alias "${KS_ALIAS}" \
      -keypass "${KEY_PASS}" \
      -keyalg RSA \
      -keysize 2048 \
      -validity 10000 \
      -dname "CN=Antigravity Debug,O=Antigravity,C=US" >/dev/null
  fi
fi

# 10. Sign & verify APK
OUT_DIR="${SCRIPT_DIR}/bin/android"
mkdir -p "${OUT_DIR}"
VERSIONED_APK="${OUT_DIR}/antigravity-dashboard-${VERSION}-android.apk"
GENERIC_APK="${OUT_DIR}/antigravity-dashboard-android.apk"

"${APKSIGNER}" sign \
  --ks "${KS_PATH}" \
  --ks-pass "pass:${KS_PASS}" \
  --ks-key-alias "${KS_ALIAS}" \
  --key-pass "pass:${KEY_PASS}" \
  --v1-signing-enabled true \
  --v2-signing-enabled true \
  --v3-signing-enabled true \
  --out "${VERSIONED_APK}" \
  "${ALIGNED_APK}"

cp "${VERSIONED_APK}" "${GENERIC_APK}"
"${APKSIGNER}" verify --verbose "${VERSIONED_APK}"

ls -lh "${VERSIONED_APK}"
