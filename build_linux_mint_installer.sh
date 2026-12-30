#!/usr/bin/env bash
# build_linux_mint_installer.sh — Builds a single-file, architecture-independent
# (32-bit & 64-bit) self-extracting installer `dist/JW_Reader_Linux_Mint_Installer.run`
# for Linux Mint, Ubuntu, Debian, Arch, and Fedora.
# Bundles 100% pure-Python (`py3-none-any`) wheels in `vendor/` so JW Reader runs
# offline on system `python3` without `pip`, `venv`, or compiled `.so` binaries.

set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT_DIR"

WORK_DIR="$ROOT_DIR/build/linux_mint_installer"
STAGE_DIR="$WORK_DIR/payload"
WHEELS_DIR="$WORK_DIR/wheels"
VENDOR_DIR="$STAGE_DIR/vendor"
DIST_DIR="$ROOT_DIR/dist"
OUT_RUN="$DIST_DIR/JW_Reader_Linux_Mint_Installer.run"

rm -rf "$WORK_DIR"
mkdir -p "$STAGE_DIR" "$WHEELS_DIR" "$VENDOR_DIR" "$DIST_DIR"

echo "[1/5] Downloading 100% pure-Python (py3-none-any) wheels for 32/64-bit compatibility..."
python3 -m pip download \
  --dest "$WHEELS_DIR" \
  --no-deps \
  --only-binary=:all: \
  "pydantic==1.10.19" \
  "fastapi==0.109.2" \
  "starlette==0.36.3" \
  "uvicorn==0.30.6" \
  "click==8.1.7" \
  "h11==0.14.0" \
  "anyio==4.4.0" \
  "sniffio==1.3.1" \
  "typing-extensions==4.12.2" \
  "exceptiongroup==1.2.2" \
  "httpx==0.27.2" \
  "httpcore==1.0.5" \
  "socksio==1.0.0" \
  "beautifulsoup4==4.12.3" \
  "soupsieve==2.6" \
  "requests==2.32.3" \
  "urllib3==2.2.3" \
  "charset-normalizer==3.4.0" \
  "idna==3.10" \
  "certifi==2024.8.30" \
  "PySocks==1.7.1" \
  "python-multipart==0.0.12"

echo "[2/5] Unpacking wheels into vendor/..."
for whl in "$WHEELS_DIR"/*.whl; do
  python3 -m zipfile -e "$whl" "$VENDOR_DIR"
done

# Strip metadata and verify ZERO compiled .so binaries exist in vendor/ (guarantees 32-bit & 64-bit support!)
rm -rf "$VENDOR_DIR"/*.dist-info "$VENDOR_DIR"/*.data
find "$VENDOR_DIR" -type d -name "__pycache__" -exec rm -rf {} + || true
SO_COUNT="$(find "$VENDOR_DIR" -name "*.so" | wc -l)"
if [ "$SO_COUNT" -ne 0 ]; then
  echo "[ERROR] Found compiled .so files in vendor/ (would break 32-bit Linux Mint):"
  find "$VENDOR_DIR" -name "*.so"
  exit 1
fi
echo "      [OK] vendor/ is 100% pure Python (0 .so files)"

echo "[3/5] Copying main.py, core/, and ui/..."
cp "$ROOT_DIR/main.py" "$STAGE_DIR/main.py"
cp -R "$ROOT_DIR/core" "$STAGE_DIR/core"
cp -R "$ROOT_DIR/ui" "$STAGE_DIR/ui"
find "$STAGE_DIR" -type d -name "__pycache__" -exec rm -rf {} + || true

echo "[4/5] Smoke-testing vendored app with isolated system python3..."
python3 -I -c "
import sys
sys.path.insert(0, '$STAGE_DIR')
import main, core.paths, core.parser, core.downloader, fastapi, uvicorn, pydantic, httpx, requests, socks
assert main.app is not None
print('  [OK] Isolated python3 imported main + vendor/ cleanly (pydantic:', pydantic.__version__, ')')
"
rm -rf "$STAGE_DIR/library"

echo "[5/5] Creating self-extracting installer $OUT_RUN..."
PAYLOAD_TAR="$WORK_DIR/payload.tar.gz"
tar -czf "$PAYLOAD_TAR" -C "$STAGE_DIR" .

HEADER_SH="$WORK_DIR/installer_header.sh"
cat > "$HEADER_SH" << 'INSTALLER_EOF'
#!/usr/bin/env bash
# JW Reader — Self-Extracting One-Click Installer for Linux Mint / Ubuntu / Debian / Arch / Fedora
# Works on both 32-bit and 64-bit systems using built-in system python3 (no pip/venv/internet needed).

set -euo pipefail

INSTALL_DIR="$HOME/.local/share/JW_Reader"
APPLICATIONS_DIR="$HOME/.local/share/applications"

notify_user() {
  local title="$1"
  local msg="$2"
  local icon="${3:-}"
  if command -v notify-send >/dev/null 2>&1; then
    if [ -n "$icon" ] && [ -f "$icon" ]; then
      notify-send -i "$icon" "$title" "$msg" >/dev/null 2>&1 || true
    else
      notify-send "$title" "$msg" >/dev/null 2>&1 || true
    fi
  elif command -v zenity >/dev/null 2>&1; then
    zenity --info --title="$title" --text="$msg" >/dev/null 2>&1 || true
  else
    echo "[$title] $msg"
  fi
}

if ! command -v python3 >/dev/null 2>&1; then
  ERR_MSG="Python 3 не найден. Установите его командой: sudo apt install python3"
  if command -v zenity >/dev/null 2>&1; then
    zenity --error --title="JW Reader" --text="$ERR_MSG" >/dev/null 2>&1 || true
  else
    notify_user "JW Reader" "$ERR_MSG"
  fi
  exit 1
fi

mkdir -p "$INSTALL_DIR" "$APPLICATIONS_DIR"

# Extract embedded tar.gz payload into ~/.local/share/JW_Reader (preserving existing library/)
ARCHIVE_LINE="$(awk '/^__ARCHIVE_BELOW__/ {print NR + 1; exit 0;}' "$0")"
tail -n +"$ARCHIVE_LINE" "$0" | tar -xz -C "$INSTALL_DIR"

# Create Lite Mode launcher script
cat > "$INSTALL_DIR/launch.sh" << 'LAUNCH_EOF'
#!/usr/bin/env bash
APP_DIR="$HOME/.local/share/JW_Reader"
mkdir -p "$APP_DIR/library"
cd "$APP_DIR"
export PYTHONUTF8=1
exec python3 "$APP_DIR/main.py" --lite >>"$APP_DIR/library/launcher.log" 2>&1
LAUNCH_EOF
chmod +x "$INSTALL_DIR/launch.sh"

# Create Start Menu desktop entry
DESKTOP_FILE="$APPLICATIONS_DIR/jw-reader.desktop"
cat > "$DESKTOP_FILE" << DESK_EOF
[Desktop Entry]
Type=Application
Version=1.0
Name=JW Reader
Comment=Lightweight cross-platform JW Library reader
Exec=$INSTALL_DIR/launch.sh
Path=$INSTALL_DIR
Icon=$INSTALL_DIR/ui/icon.png
Categories=Education;Office;Utility;
Terminal=false
StartupNotify=true
DESK_EOF
chmod +x "$DESKTOP_FILE"

if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database "$APPLICATIONS_DIR" >/dev/null 2>&1 || true
fi

# Detect Desktop directory (supports both ~/Desktop and ~/Рабочий стол)
DESKTOP_DIR=""
if command -v xdg-user-dir >/dev/null 2>&1; then
  DESKTOP_DIR="$(xdg-user-dir DESKTOP 2>/dev/null || true)"
fi
if [ -z "$DESKTOP_DIR" ] || [ ! -d "$DESKTOP_DIR" ]; then
  if [ -d "$HOME/Desktop" ]; then
    DESKTOP_DIR="$HOME/Desktop"
  elif [ -d "$HOME/Рабочий стол" ]; then
    DESKTOP_DIR="$HOME/Рабочий стол"
  fi
fi

if [ -n "$DESKTOP_DIR" ] && [ -d "$DESKTOP_DIR" ]; then
  DESKTOP_SHORTCUT="$DESKTOP_DIR/JW_Reader.desktop"
  cp "$DESKTOP_FILE" "$DESKTOP_SHORTCUT"
  chmod +x "$DESKTOP_SHORTCUT"
  if command -v gio >/dev/null 2>&1; then
    gio set "$DESKTOP_SHORTCUT" metadata::trusted true >/dev/null 2>&1 || true
  fi
fi

notify_user "JW Reader" "Установка завершена! Ярлык добавлен на Рабочий стол." "$INSTALL_DIR/ui/icon.png"

# Launch JW Reader immediately in background so Nemo doesn't block
nohup "$INSTALL_DIR/launch.sh" >/dev/null 2>&1 &
disown || true

exit 0
__ARCHIVE_BELOW__
INSTALLER_EOF

cat "$HEADER_SH" "$PAYLOAD_TAR" > "$OUT_RUN"
chmod +x "$OUT_RUN"

ls -lh "$OUT_RUN"
echo "[SUCCESS] Self-extracting Linux Mint installer created: $OUT_RUN"
