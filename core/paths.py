"""
core/paths.py — Unified path resolver for JW Reader (source, portable, and PyInstaller builds).

Rules:
- RESOURCE_DIR: bundled read-only assets (`/ui`, icons). Uses `sys._MEIPASS` when
  frozen (`getattr(sys, 'frozen', False)`), otherwise the project root directory.
- DATA_DIR: writable user library (`/library`, `library_index.db`, catalog cache,
  downloaded publications, videos, audio, `app.log`). Prefers `APP_BASE_DIR / "library"`
  so portable installs keep everything next to the script/executable; automatically
  falls back to the OS user application-data directory (`~/Library/Application Support/JW_Reader/library`
  on macOS) if the app folder is read-only (e.g., `/Applications` or a mounted DMG).
"""

from __future__ import annotations

import os
import sys
from pathlib import Path

IS_FROZEN: bool = bool(getattr(sys, "frozen", False))

if IS_FROZEN:
    RESOURCE_DIR: Path = Path(getattr(sys, "_MEIPASS", Path(sys.executable).resolve().parent)).resolve()
    APP_BASE_DIR: Path = Path(sys.executable).resolve().parent
else:
    RESOURCE_DIR = Path(__file__).resolve().parent.parent
    APP_BASE_DIR = RESOURCE_DIR


def _is_writable_dir(target: Path) -> bool:
    """Return True if `target` can be created and written to by the current user."""
    try:
        target.mkdir(parents=True, exist_ok=True)
        probe = target / ".jw_write_probe"
        probe.write_text("ok", encoding="utf-8")
        probe.unlink(missing_ok=True)
        return True
    except OSError:
        return False


def _resolve_data_dir() -> Path:
    # Inside a macOS .app bundle (e.g. /Applications/JW_Reader.app/Contents/Resources/app),
    # ALWAYS store user data in ~/Library/Application Support/JW_Reader/library so the .app
    # stays immutable (preserving codesign) and works without admin rights in /Applications.
    if sys.platform == "darwin" and ".app/Contents/" in APP_BASE_DIR.as_posix():
        mac_app_support = Path.home() / "Library" / "Application Support" / "JW_Reader" / "library"
        mac_app_support.mkdir(parents=True, exist_ok=True)
        return mac_app_support

    # Inside a Linux AppImage, prefer `library/` next to the .AppImage file itself (portable),
    # falling back to ~/.local/share/JW_Reader/library if its folder is read-only.
    appimage_env = os.environ.get("APPIMAGE")
    if appimage_env and sys.platform.startswith("linux"):
        appimage_lib = Path(appimage_env).resolve().parent / "library"
        if _is_writable_dir(appimage_lib):
            return appimage_lib

    portable_dir = APP_BASE_DIR / "library"
    if _is_writable_dir(portable_dir):
        return portable_dir

    # Fallback when running from a read-only directory (e.g., macOS DMG / /Applications)
    if sys.platform == "darwin":
        fallback = Path.home() / "Library" / "Application Support" / "JW_Reader" / "library"
    elif sys.platform.startswith("win"):
        local_app = os.environ.get("LOCALAPPDATA")
        base = Path(local_app) if local_app else Path.home()
        fallback = base / "JW_Reader" / "library"
    else:
        xdg = os.environ.get("XDG_DATA_HOME")
        base = Path(xdg) if xdg else (Path.home() / ".local" / "share")
        fallback = base / "JW_Reader" / "library"

    fallback.mkdir(parents=True, exist_ok=True)
    return fallback


UI_DIR: Path = RESOURCE_DIR / "ui"
ICON_ICO: Path = UI_DIR / "icon.ico"
ICON_PNG: Path = UI_DIR / "icon.png"

DATA_DIR: Path = _resolve_data_dir()
DB_PATH: Path = DATA_DIR / "library_index.db"
DOWNLOADS_DIR: Path = DATA_DIR / "downloads"
CACHE_DIR: Path = DATA_DIR / "cache"
IMAGES_CACHE_DIR: Path = CACHE_DIR / "images"
VIDEOS_DIR: Path = DATA_DIR / "videos"
AUDIO_DIR: Path = DATA_DIR / "audio"
APP_LOG_PATH: Path = DATA_DIR / "app.log"


def ensure_data_dirs() -> None:
    """Create the `library/` directory tree if it does not yet exist."""
    for d in (DATA_DIR, DOWNLOADS_DIR, CACHE_DIR, IMAGES_CACHE_DIR, VIDEOS_DIR, AUDIO_DIR):
        d.mkdir(parents=True, exist_ok=True)
