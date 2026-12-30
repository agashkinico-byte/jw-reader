#!/usr/bin/env bash
# build_macos_sierra.sh — Builds a fully self-contained, drag-and-drop macOS `.app` bundle + `.dmg`
# with an embedded portable Python runtime (`python-build-standalone`).
#
# Usage:
#   ./build_macos_sierra.sh             # Default: Intel x86_64 macOS 10.12+ -> dist/JW_Reader_macOS_Sierra.dmg
#   ./build_macos_sierra.sh --arm64     # Apple Silicon macOS 11+           -> dist/JW_Reader_macOS_Universal.dmg

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT_DIR"

MODE="sierra"
if [ "${1:-}" = "--arm64" ] || [ "${1:-}" = "--universal" ]; then
  MODE="universal"
fi

PBS_TAG="20240415"
if [ "$MODE" = "universal" ]; then
  MIN_MACOS="11.0"
  PY_VER_SHORT="3.12"
  PBS_FILE="cpython-3.12.3+20240415-aarch64-apple-darwin-install_only.tar.gz"
  PBS_URL="https://github.com/astral-sh/python-build-standalone/releases/download/${PBS_TAG}/cpython-3.12.3%2B${PBS_TAG}-aarch64-apple-darwin-install_only.tar.gz"
  DMG_NAME="JW_Reader_macOS_Universal.dmg"
  DIST_WORK="$ROOT_DIR/dist_macos_universal"
else
  MIN_MACOS="10.12"
  PY_VER_SHORT="3.10"
  PBS_FILE="cpython-3.10.14+20240415-x86_64-apple-darwin-install_only.tar.gz"
  PBS_URL="https://github.com/astral-sh/python-build-standalone/releases/download/${PBS_TAG}/cpython-3.10.14%2B${PBS_TAG}-x86_64-apple-darwin-install_only.tar.gz"
  DMG_NAME="JW_Reader_macOS_Sierra.dmg"
  DIST_WORK="$ROOT_DIR/dist_sierra"
fi

APP_BUNDLE="$DIST_WORK/JW_Reader.app"
CONTENTS="$APP_BUNDLE/Contents"
MACOS_DIR="$CONTENTS/MacOS"
RESOURCES="$CONTENTS/Resources"
APP_SRC_DIR="$RESOURCES/app"
RUNTIME_DIR="$RESOURCES/runtime"
DMG_STAGE="$DIST_WORK/dmg_stage"
DIST_OUT="$ROOT_DIR/dist"
DMG_OUT="$DIST_OUT/$DMG_NAME"

echo "============================================================"
echo "  Building JW_Reader.app + $DMG_NAME (mode=$MODE, minOS=$MIN_MACOS)"
echo "  Host: $(uname -a)"
echo "============================================================"

rm -rf "$DIST_WORK"
mkdir -p "$MACOS_DIR" "$APP_SRC_DIR" "$RUNTIME_DIR" "$DIST_OUT"

# 1. Download & unpack portable python-build-standalone runtime
CACHE_DIR="$ROOT_DIR/build/macos_cache"
mkdir -p "$CACHE_DIR"
PBS_TAR="$CACHE_DIR/$PBS_FILE"

if [ ! -s "$PBS_TAR" ]; then
  echo "[1/7] Downloading portable Python ($PBS_FILE)..."
  curl -fSL -o "$PBS_TAR" "$PBS_URL"
else
  echo "[1/7] Using cached $PBS_FILE"
fi

echo "[2/7] Extracting portable Python runtime into $RUNTIME_DIR..."
tar -xzf "$PBS_TAR" -C "$RUNTIME_DIR" --strip-components=1

PY_BIN="$RUNTIME_DIR/bin/python3"
if [ ! -x "$PY_BIN" ]; then
  echo "[ERROR] Embedded python3 binary not found at $PY_BIN"
  exit 1
fi
echo "      Embedded Python: $("$PY_BIN" --version) ($(file "$PY_BIN"))"

# 2. Install dependencies inside bundled runtime
echo "[3/7] Installing dependencies into bundled runtime..."
unset PYTHONPATH PYTHONHOME || true
export PYTHONUTF8=1

"$PY_BIN" -m pip install --no-cache-dir --upgrade pip
if [ "$MODE" = "sierra" ]; then
  # Strictly <= macOS 10.12 compatible x86_64 wheels (no pywebview/pyobjc, pure-Python uvicorn/h11)
  "$PY_BIN" -m pip install --no-cache-dir --only-binary=:all: \
    "cffi==1.17.1" \
    "cryptography==44.0.3" \
    "fastapi>=0.115.0" \
    "uvicorn>=0.32.0" \
    "httpx[socks]>=0.28.0" \
    "certifi>=2024.0.0" \
    "beautifulsoup4>=4.12.0"
else
  # Modern macOS 11+ (Apple Silicon): install core deps + optional pywebview
  "$PY_BIN" -m pip install --no-cache-dir --only-binary=:all: \
    "fastapi>=0.115.0" \
    "uvicorn>=0.32.0" \
    "httpx[socks]>=0.28.0" \
    "certifi>=2024.0.0" \
    "cryptography>=44.0.0" \
    "beautifulsoup4>=4.12.0"
  "$PY_BIN" -m pip install --no-cache-dir pywebview || true
fi

# Clean build caches & unused stdlib tests/tkinter to keep .dmg lean
find "$RUNTIME_DIR" -type d -name "__pycache__" -exec rm -rf {} + || true
rm -rf "$RUNTIME_DIR/lib/python${PY_VER_SHORT}/test" \
       "$RUNTIME_DIR/lib/python${PY_VER_SHORT}/idlelib" \
       "$RUNTIME_DIR/lib/python${PY_VER_SHORT}/tkinter" || true

# 3. Copy application sources (main.py, core/, ui/)
echo "[4/7] Copying JW Reader application sources..."
cp "$ROOT_DIR/main.py" "$APP_SRC_DIR/main.py"
cp -R "$ROOT_DIR/core" "$APP_SRC_DIR/core"
cp -R "$ROOT_DIR/ui" "$APP_SRC_DIR/ui"
find "$APP_SRC_DIR" -type d -name "__pycache__" -exec rm -rf {} + || true

# 4. Generate native Apple icon.icns from ui/icon.png (via sips + iconutil)
echo "[5/7] Creating macOS icon.icns and Info.plist..."
if [ -f "$ROOT_DIR/ui/icon.png" ] && command -v sips >/dev/null 2>&1 && command -v iconutil >/dev/null 2>&1; then
  ICONSET="$DIST_WORK/icon.iconset"
  mkdir -p "$ICONSET"
  for sz in 16 32 64 128 256; do
    sips -z "$sz" "$sz" "$ROOT_DIR/ui/icon.png" --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
    sz2=$((sz * 2))
    sips -z "$sz2" "$sz2" "$ROOT_DIR/ui/icon.png" --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
  done
  iconutil -c icns "$ICONSET" -o "$RESOURCES/icon.icns"
  rm -rf "$ICONSET"
  echo "      Generated $RESOURCES/icon.icns"
fi

cat > "$CONTENTS/Info.plist" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>JW Reader</string>
  <key>CFBundleDisplayName</key>
  <string>JW Reader</string>
  <key>CFBundleIdentifier</key>
  <string>org.jwreader.desktop</string>
  <key>CFBundleVersion</key>
  <string>1.0.0</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0.0</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleExecutable</key>
  <string>JW_Reader</string>
  <key>CFBundleIconFile</key>
  <string>icon</string>
  <key>LSMinimumSystemVersion</key>
  <string>${MIN_MACOS}</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

# 5. Create executable launcher JW_Reader.app/Contents/MacOS/JW_Reader
cat > "$MACOS_DIR/JW_Reader" << 'EOF'
#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
RESOURCES_DIR="$(cd "$SCRIPT_DIR/../Resources" && pwd)"
RUNTIME_PY="$RESOURCES_DIR/runtime/bin/python3"
APP_MAIN="$RESOURCES_DIR/app/main.py"

LOG_DIR="$HOME/Library/Application Support/JW_Reader/library"
mkdir -p "$LOG_DIR"

unset PYTHONPATH PYTHONHOME || true
export PYTHONUTF8=1
export PATH="/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

exec "$RUNTIME_PY" "$APP_MAIN" >>"$LOG_DIR/launcher.log" 2>&1
EOF
chmod +x "$MACOS_DIR/JW_Reader"

# 6. Smoke-test bundled runtime imports & DATA_DIR resolution
echo "[6/7] Smoke-testing bundled JW_Reader.app runtime..."
"$PY_BIN" -c "
import pathlib, sys
sys.path.insert(0, '$APP_SRC_DIR')
import core.paths, main, fastapi, uvicorn, httpx, socksio, cryptography, bs4, certifi
print('  UI_DIR  :', core.paths.UI_DIR)
print('  DATA_DIR:', core.paths.DATA_DIR)
assert core.paths.UI_DIR.is_dir()
expected_parent = pathlib.Path.home() / 'Library' / 'Application Support' / 'JW_Reader'
assert core.paths.DATA_DIR.parent == expected_parent, f'Unexpected DATA_DIR: {core.paths.DATA_DIR}'
print('  [OK] All core imports & macOS Application Support DATA_DIR verified!')
"

# Ad-hoc sign the complete .app bundle
echo "[7/7] Ad-hoc signing JW_Reader.app and building $DMG_NAME..."
codesign --force --deep --sign - "$APP_BUNDLE"
codesign --verify --deep --strict "$APP_BUNDLE" || true

# Stage DMG contents: JW_Reader.app + /Applications symlink + README
mkdir -p "$DMG_STAGE"
cp -R "$APP_BUNDLE" "$DMG_STAGE/JW_Reader.app"
ln -s /Applications "$DMG_STAGE/Applications"
if [ -f "$ROOT_DIR/README_MACOS_SIERRA.txt" ]; then
  cp "$ROOT_DIR/README_MACOS_SIERRA.txt" "$DMG_STAGE/README_MACOS_SIERRA.txt"
fi

rm -f "$DMG_OUT"
hdiutil create \
  -volname "JW Reader" \
  -srcfolder "$DMG_STAGE" \
  -ov \
  -format UDZO \
  "$DMG_OUT"

ls -lh "$DMG_OUT"
echo "[SUCCESS] Standalone macOS DMG created at: $DMG_OUT"
