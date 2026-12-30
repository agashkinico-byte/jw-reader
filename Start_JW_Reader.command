#!/usr/bin/env bash
set -e

# Always switch to the directory where Start_JW_Reader.command resides
APP_DIR="$(cd "$(dirname "$0")" && pwd)"
cd "$APP_DIR"

echo "=========================================="
echo "  JW Reader — macOS Sierra / Intel Launcher"
echo "=========================================="
echo ""

# Locate Python 3.9+ (prefer official python.org installer for macOS 10.9+)
PYTHON_BIN=""
CANDIDATES=(
  "/Library/Frameworks/Python.framework/Versions/3.9/bin/python3"
  "/Library/Frameworks/Python.framework/Versions/3.12/bin/python3"
  "/Library/Frameworks/Python.framework/Versions/3.11/bin/python3"
  "/Library/Frameworks/Python.framework/Versions/3.10/bin/python3"
  "/usr/local/bin/python3"
  "/opt/homebrew/bin/python3"
)

if command -v python3 >/dev/null 2>&1; then
  CANDIDATES+=("$(command -v python3)")
fi

for cand in "${CANDIDATES[@]}"; do
  if [ -x "$cand" ]; then
    if "$cand" -c "import sys; raise SystemExit(0 if sys.version_info >= (3, 9) else 1)" >/dev/null 2>&1; then
      PYTHON_BIN="$cand"
      break
    fi
  fi
done

if [ -z "$PYTHON_BIN" ]; then
  MSG_EN="Python 3.9+ was not found on this Mac. Please install the included 'python-3.9.13-macos11.pkg' package (double-click it in this folder), then run Start_JW_Reader.command again."
  MSG_RU="Python 3.9+ не найден на этом Mac. Пожалуйста, установите приложенный файл 'python-3.9.13-macos11.pkg' (двойной клик по нему в этой папке), а затем снова запустите Start_JW_Reader.command."
  echo "[!] $MSG_RU"
  echo "[!] $MSG_EN"
  echo ""

  if command -v osascript >/dev/null 2>&1; then
    osascript -e "display dialog \"$MSG_RU\n\n$MSG_EN\" with title \"JW Reader\" buttons {\"OK\"} default button \"OK\" with icon caution" >/dev/null 2>&1 || true
  fi

  if [ -f "$APP_DIR/python-3.9.13-macos11.pkg" ]; then
    echo "Opening python-3.9.13-macos11.pkg installer..."
    open "$APP_DIR/python-3.9.13-macos11.pkg" || true
  fi
  read -r -p "Press Enter to close..."
  exit 1
fi

echo "[OK] Using Python: $PYTHON_BIN ($("$PYTHON_BIN" --version 2>&1))"

# First-run setup: create local venv and install dependencies
if [ ! -f "$APP_DIR/venv/.installed_ok" ]; then
  echo ""
  echo "[1/3] Creating local virtual environment (venv)..."
  "$PYTHON_BIN" -m venv "$APP_DIR/venv"

  echo "[2/3] Upgrading pip..."
  "$APP_DIR/venv/bin/python" -m pip install --upgrade pip || true

  echo "[3/3] Installing JW Reader dependencies (this takes 1-2 minutes on first run)..."
  # Install core backend & network dependencies first (excluding pywebview/pyobjc so old macOS never fails)
  grep -vi '^pywebview' "$APP_DIR/requirements.txt" > "$APP_DIR/venv/.req_core.txt"
  "$APP_DIR/venv/bin/python" -m pip install --no-cache-dir -r "$APP_DIR/venv/.req_core.txt"

  # Try optional native pywebview (safe to ignore if pyobjc is unavailable on Sierra/High Sierra)
  echo "[Optional] Attempting to install pywebview (skipped safely if unsupported on macOS 10.12)..."
  "$APP_DIR/venv/bin/python" -m pip install --no-cache-dir pywebview || true

  touch "$APP_DIR/venv/.installed_ok"
  echo "[OK] Setup complete!"
  echo ""
fi

echo "Starting JW Reader..."
echo "(Keep this terminal window open while reading. Close it or press Ctrl+C to quit.)"
echo ""

"$APP_DIR/venv/bin/python" "$APP_DIR/main.py"
