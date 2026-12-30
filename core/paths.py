"""
core/paths.py — Unified path resolver for JW Reader (source & PyInstaller frozen builds).

Rules:
- RESOURCE_DIR: bundled read-only assets (`/ui`, icons). Uses `sys._MEIPASS` when
  frozen (`getattr(sys, 'frozen', False)`), otherwise the project root directory.
- DATA_DIR: writable user library (`/library`, `library_index.db`, catalog cache,
  downloaded publications, videos, audio, `app.log`). Always lives next to the
  executable (`Path(sys.executable).parent / "library"`) when frozen, or `./library`
  when running from Python source — making the app completely portable.
"""

from __future__ import annotations

import sys
from pathlib import Path

IS_FROZEN: bool = bool(getattr(sys, "frozen", False))

if IS_FROZEN:
    RESOURCE_DIR: Path = Path(getattr(sys, "_MEIPASS", Path(sys.executable).resolve().parent)).resolve()
    APP_BASE_DIR: Path = Path(sys.executable).resolve().parent
else:
    RESOURCE_DIR = Path(__file__).resolve().parent.parent
    APP_BASE_DIR = RESOURCE_DIR

UI_DIR: Path = RESOURCE_DIR / "ui"
ICON_ICO: Path = UI_DIR / "icon.ico"
ICON_PNG: Path = UI_DIR / "icon.png"

DATA_DIR: Path = APP_BASE_DIR / "library"
DB_PATH: Path = DATA_DIR / "library_index.db"
DOWNLOADS_DIR: Path = DATA_DIR / "downloads"
CACHE_DIR: Path = DATA_DIR / "cache"
IMAGES_CACHE_DIR: Path = CACHE_DIR / "images"
VIDEOS_DIR: Path = DATA_DIR / "videos"
AUDIO_DIR: Path = DATA_DIR / "audio"
APP_LOG_PATH: Path = DATA_DIR / "app.log"


def ensure_data_dirs() -> None:
    """Create the portable `library/` directory tree if it does not yet exist."""
    for d in (DATA_DIR, DOWNLOADS_DIR, CACHE_DIR, IMAGES_CACHE_DIR, VIDEOS_DIR, AUDIO_DIR):
        d.mkdir(parents=True, exist_ok=True)
