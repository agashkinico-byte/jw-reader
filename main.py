"""
main.py — Entry point for JW Reader.
Runs FastAPI (serving the JW Library UI, local library, Daily Text, Weekly Meetings,
Latest Videos + MP4 download, and Online Catalog v4) in a background thread and opens
the native desktop window via PyWebView (1200x800).
"""

from __future__ import annotations

import argparse
import logging
import os
import platform
import shutil
import signal
import socket
import sqlite3
import subprocess
import sys
import threading
import time
import traceback
import webbrowser
from pathlib import Path
from typing import Any, Dict, List, Optional, Tuple, Union
from urllib.parse import unquote

# Ensure application root and bundled pure-Python `vendor/` are on sys.path
# (allows running directly with system python3 on Linux Mint without pip/venv or internet)
_APP_ROOT_PATH = Path(__file__).resolve().parent
_VENDOR_PATH = _APP_ROOT_PATH / "vendor"
if _VENDOR_PATH.is_dir() and str(_VENDOR_PATH) not in sys.path:
    sys.path.insert(0, str(_VENDOR_PATH))
if str(_APP_ROOT_PATH) not in sys.path:
    sys.path.insert(0, str(_APP_ROOT_PATH))

import uvicorn
from fastapi import FastAPI, HTTPException, Query, Request
from fastapi.responses import FileResponse
from fastapi.staticfiles import StaticFiles
from pydantic import BaseModel

from core.database import LibraryDatabase, SUPPORTED_LANGUAGES
from core.parser import JwpubParser
from core.paths import (
    APP_BASE_DIR,
    APP_LOG_PATH,
    DATA_DIR,
    DB_PATH,
    DOWNLOADS_DIR,
    ICON_ICO,
    ICON_PNG,
    IS_FROZEN,
    UI_DIR,
    ensure_data_dirs,
)
from core.services import JWService

ensure_data_dirs()


def _configure_logging() -> logging.Logger:
    logger = logging.getLogger("jw_reader")
    if logger.handlers:
        return logger
    logger.setLevel(logging.INFO)
    fmt = logging.Formatter("%(asctime)s [%(levelname)s] %(message)s")
    try:
        fh = logging.FileHandler(APP_LOG_PATH, encoding="utf-8")
        fh.setFormatter(fmt)
        logger.addHandler(fh)
    except OSError:
        pass
    if sys.stderr is not None:
        sh = logging.StreamHandler(sys.stderr)
        sh.setFormatter(fmt)
        logger.addHandler(sh)

    def _sys_excepthook(exc_type: Any, exc_val: Any, exc_tb: Any) -> None:
        logger.critical(
            "Unhandled exception:\n%s",
            "".join(traceback.format_exception(exc_type, exc_val, exc_tb)),
        )

    def _thread_excepthook(args: Any) -> None:
        logger.critical(
            "Unhandled thread exception (%s):\n%s",
            getattr(args.thread, "name", "unknown"),
            "".join(traceback.format_exception(args.exc_type, args.exc_value, args.exc_traceback)),
        )

    sys.excepthook = _sys_excepthook
    threading.excepthook = _thread_excepthook
    return logger


logger = _configure_logging()
_shutdown_event = threading.Event()
LITE_MODE: bool = "--lite" in sys.argv

BASE_DIR = APP_BASE_DIR
LIBRARY_DIR = DATA_DIR

db = LibraryDatabase(db_path=DB_PATH, library_root=LIBRARY_DIR)
service = JWService(db)

app = FastAPI(title="JW Reader", version="1.0.0")
app.mount("/static", StaticFiles(directory=str(UI_DIR)), name="static")
app.mount("/library-files", StaticFiles(directory=str(LIBRARY_DIR)), name="library-files")


class ImportPathRequest(BaseModel):
    path: str


class CatalogDownloadRequest(BaseModel):
    pub: str
    issue: Optional[Union[str, int]] = None
    langwritten: Optional[str] = None


class VideoDownloadRequest(BaseModel):
    guid: str
    title: str
    quality: str
    url: str
    duration_formatted: str = ""
    thumbnail_url: str = ""


class AudioDownloadRequest(BaseModel):
    guid: str
    title: str
    url: str
    album_title: str = ""
    duration_formatted: str = ""
    thumbnail_url: str = ""


class HighlightCreateRequest(BaseModel):
    target_type: str = "document"
    publication_id: Optional[int] = None
    document_id: Optional[int] = None
    book_num: Optional[int] = None
    chapter_num: Optional[int] = None
    paragraph_id: str = ""
    selected_text: str
    color: str = "yellow"
    note: str = ""
    tags: List[str] = []
    saved_to_study: bool = True
    source_title: str = ""


class HighlightUpdateRequest(BaseModel):
    color: Optional[str] = None
    note: Optional[str] = None
    tags: Optional[List[str]] = None
    saved_to_study: Optional[bool] = None


class StudyAnswerSaveRequest(BaseModel):
    field_id: str
    answer_text: str = ""


def auto_import_workspace_jwpubs() -> list[dict[str, Any]]:
    """Import any .jwpub test files placed in the project root if library is empty."""
    imported: list[dict[str, Any]] = []
    if db.list_publications():
        return imported
    for candidate in sorted(BASE_DIR.glob("*.jwpub")):
        try:
            imported.append(db.import_jwpub(candidate))
        except Exception as exc:
            logger.warning("Could not auto-import %s: %s", candidate.name, exc)
    return imported


@app.get("/")
def serve_index() -> FileResponse:
    return FileResponse(UI_DIR / "index.html")


@app.get("/api/health")
def health() -> dict[str, Any]:
    return {
        "status": "ok",
        "frozen": IS_FROZEN,
        "lite_mode": LITE_MODE,
        "data_dir": str(LIBRARY_DIR),
        "ui_dir": str(UI_DIR),
        "publications_count": len(db.list_publications()),
    }


@app.post("/api/shutdown")
def shutdown_app() -> dict[str, str]:
    """Gracefully stop the background JW Reader server (used by the UI Exit button on Linux/macOS)."""
    logger.info("Shutdown requested via /api/shutdown")
    _shutdown_event.set()
    threading.Timer(0.35, lambda: os._exit(0)).start()
    return {"status": "shutting_down"}


# ==================== Settings & Languages ====================
@app.get("/api/languages")
def list_languages() -> dict[str, Any]:
    return {
        "current_pub_lang": db.get_language(),
        "current_ui_lang": db.get_ui_language(),
        "languages": SUPPORTED_LANGUAGES,
        "ui_languages": [
            {"code": "en", "label": "English"},
            {"code": "ru", "label": "Русский"},
            {"code": "es", "label": "Español"},
            {"code": "de", "label": "Deutsch"},
            {"code": "fr", "label": "Français"},
        ],
    }


@app.get("/api/settings")
def get_settings() -> dict[str, str]:
    return db.get_settings()


@app.post("/api/settings")
def update_settings(payload: dict[str, Any]) -> dict[str, str]:
    for key, value in payload.items():
        db.set_setting(str(key), str(value))
    # Clear in-memory media caches when language/proxy changes
    service._videos_cache.clear()
    service._mediator_cache.clear()
    service._pub_audio_cache.clear()
    return db.get_settings()


# ==================== Local Publications & Reader ====================
@app.get("/api/publications")
def list_publications(category: Optional[str] = None) -> list[dict[str, Any]]:
    return db.list_publications(category=category)


@app.post("/api/publications/import-path")
def import_publication_by_path(req: ImportPathRequest) -> dict[str, Any]:
    try:
        return db.import_jwpub(req.path)
    except FileNotFoundError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


@app.post("/api/publications/import-upload")
async def import_publication_upload(request: Request) -> dict[str, Any]:
    raw_name = unquote(request.headers.get("x-filename", "upload.jwpub"))
    safe_name = Path(raw_name).name or "upload.jwpub"
    if not safe_name.lower().endswith(".jwpub"):
        raise HTTPException(status_code=400, detail="Поддерживаются только файлы .jwpub")

    DOWNLOADS_DIR.mkdir(parents=True, exist_ok=True)
    target_path = DOWNLOADS_DIR / safe_name

    body = await request.body()
    if not body:
        raise HTTPException(status_code=400, detail="Пустой файл")
    target_path.write_bytes(body)

    try:
        return db.import_jwpub(target_path)
    except Exception as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc


@app.delete("/api/publications/{pub_id}")
def delete_publication(pub_id: int) -> dict[str, bool]:
    deleted = db.delete_publication(pub_id, remove_files=True)
    if not deleted:
        raise HTTPException(status_code=404, detail="Публикация не найдена")
    return {"deleted": True}


@app.get("/api/publications/{pub_id}/toc")
def get_publication_toc(pub_id: int) -> dict[str, Any]:
    pub = db.get_publication(pub_id)
    if not pub:
        raise HTTPException(status_code=404, detail="Публикация не найдена")
    db_file = Path(pub["db_path"])
    if not db_file.is_file():
        raise HTTPException(status_code=404, detail="Внутренняя база публикации не найдена")

    toc = JwpubParser.get_toc(db_file)
    meps_to_doc_id: dict[str, int] = {}
    conn = sqlite3.connect(db_file)
    try:
        for doc_id, meps_id in conn.execute(
            "SELECT DocumentId, MepsDocumentId FROM Document WHERE MepsDocumentId IS NOT NULL"
        ).fetchall():
            meps_to_doc_id[str(meps_id)] = int(doc_id)
    finally:
        conn.close()

    return {
        "publication": pub,
        "toc": toc,
        "meps_to_doc_id": meps_to_doc_id,
    }


@app.get("/api/publications/{pub_id}/documents/{doc_id}")
def get_publication_document(pub_id: int, doc_id: int) -> dict[str, Any]:
    pub = db.get_publication(pub_id)
    if not pub:
        raise HTTPException(status_code=404, detail="Публикация не найдена")
    db_file = Path(pub["db_path"])
    if not db_file.is_file():
        raise HTTPException(status_code=404, detail="Внутренняя база публикации не найдена")
    try:
        doc = JwpubParser.get_document(
            db_path=db_file,
            document_id=doc_id,
            media_url_prefix=pub["media_url_prefix"],
        )
        doc["highlights"] = db.list_highlights(
            target_type="document",
            publication_id=pub_id,
            document_id=doc_id,
        )
        doc["study_answers"] = db.get_study_answers(pub_id, doc_id)
        return doc
    except KeyError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/publications/{pub_id}/documents/{doc_id}/answers")
def get_document_answers(pub_id: int, doc_id: int) -> dict[str, str]:
    return db.get_study_answers(pub_id, doc_id)


@app.put("/api/publications/{pub_id}/documents/{doc_id}/answers")
def save_document_answer(pub_id: int, doc_id: int, req: StudyAnswerSaveRequest) -> dict[str, Any]:
    db.upsert_study_answer(pub_id, doc_id, req.field_id, req.answer_text)
    return {"saved": True, "field_id": req.field_id}


@app.get("/api/library/downloaded")
def get_unified_downloaded_library(lang: str = Query(default="all")) -> dict[str, Any]:
    return service.get_all_downloaded_manager(lang_filter=lang)


@app.get("/api/publications/{pub_id}/documents/{doc_id}/audio")
def get_publication_document_audio(pub_id: int, doc_id: int) -> dict[str, Any]:
    return service.get_document_audio(pub_id=pub_id, doc_id=doc_id)


# ==================== Bible Navigation & Reader ====================
@app.get("/api/bible/status")
def get_bible_status() -> dict[str, Any]:
    return service.get_bible_status()


@app.get("/api/bible/books")
def get_bible_books() -> dict[str, Any]:
    return service.get_bible_status()


@app.get("/api/bible/books/{book_num}/chapters/{chapter_num}")
def get_bible_chapter(book_num: int, chapter_num: int) -> dict[str, Any]:
    try:
        return service.get_bible_chapter(book_num=book_num, chapter_num=chapter_num)
    except LookupError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except KeyError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/bible/books/{book_num}/intro")
def get_bible_book_intro(book_num: int) -> dict[str, Any]:
    try:
        return service.get_bible_book_intro(book_num=book_num)
    except (LookupError, KeyError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.get("/api/bible/books/{book_num}/chapters/{chapter_num}/audio")
def get_bible_chapter_audio(book_num: int, chapter_num: int) -> dict[str, Any]:
    return service.get_bible_chapter_audio(book_num=book_num, chapter_num=chapter_num)


@app.get("/api/bible/books/{book_num}/chapters/{chapter_num}/verses/{verse_num}/study")
def get_bible_verse_study(
    book_num: int,
    chapter_num: int,
    verse_num: int,
    lang: Optional[str] = Query(default=None),
) -> dict[str, Any]:
    try:
        return service.get_bible_verse_study(
            book_num=book_num,
            chapter_num=chapter_num,
            verse_num=verse_num,
            langwritten=lang,
        )
    except (LookupError, KeyError) as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc


@app.post("/api/bible/download-bundle")
def download_bible_bundle(langwritten: Optional[str] = Query(default=None)) -> dict[str, Any]:
    try:
        return service.download_study_bible_bundle(langwritten=langwritten)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Download failed: {exc}") from exc


# ==================== Universal jwpub:// Link & Video Resolver ====================
@app.get("/api/links/resolve")
def resolve_jwpub_link(
    href: str = Query(default=""),
    current_pub_id: Optional[int] = Query(default=None),
    data_video: str = Query(default=""),
) -> dict[str, Any]:
    return service.resolve_jwpub_link(
        href=href,
        current_pub_id=current_pub_id,
        data_video=data_video,
    )


@app.get("/api/media/resolve")
def resolve_article_video(
    href: str = Query(default=""),
    data_video: str = Query(default=""),
) -> dict[str, Any]:
    video = service.resolve_article_video(href=href, data_video=data_video)
    if not video:
        raise HTTPException(status_code=404, detail="Видео не найдено")
    return video


# ==================== Highlights, Tags & Notes ====================
@app.get("/api/tags")
def list_all_tags() -> list[dict[str, Any]]:
    return db.list_all_tags()


@app.get("/api/highlights")
def list_highlights(
    target_type: Optional[str] = Query(default=None),
    publication_id: Optional[int] = Query(default=None),
    document_id: Optional[int] = Query(default=None),
    book_num: Optional[int] = Query(default=None),
    chapter_num: Optional[int] = Query(default=None),
    tag: Optional[str] = Query(default=None),
    search: Optional[str] = Query(default=None),
    saved_only: bool = Query(default=False),
) -> list[dict[str, Any]]:
    return db.list_highlights(
        target_type=target_type,
        publication_id=publication_id,
        document_id=document_id,
        book_num=book_num,
        chapter_num=chapter_num,
        tag=tag,
        search=search,
        saved_only=saved_only,
    )


@app.post("/api/highlights")
def create_highlight(req: HighlightCreateRequest) -> dict[str, Any]:
    if not req.selected_text.strip():
        raise HTTPException(status_code=400, detail="Selected text cannot be empty")
    payload = req.model_dump() if hasattr(req, "model_dump") else req.dict()
    return db.add_highlight(payload)


@app.patch("/api/highlights/{highlight_id}")
def update_highlight(highlight_id: int, req: HighlightUpdateRequest) -> dict[str, Any]:
    updated = db.update_highlight(
        highlight_id,
        color=req.color,
        note=req.note,
        tags=req.tags,
        saved_to_study=req.saved_to_study,
    )
    if not updated:
        raise HTTPException(status_code=404, detail="Highlight not found")
    return updated


@app.delete("/api/highlights/{highlight_id}")
def delete_highlight(highlight_id: int) -> dict[str, bool]:
    if not db.delete_highlight(highlight_id):
        raise HTTPException(status_code=404, detail="Выделение не найдено")
    return {"deleted": True}


# ==================== 1. Daily Text ====================
@app.get("/api/daily-text")
def get_daily_text(
    date: Optional[str] = Query(default=None, description="ISO date YYYY-MM-DD"),
    auto_download: bool = Query(default=True),
) -> dict[str, Any]:
    try:
        return service.get_daily_text(date_str=date, auto_download=auto_download)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=f"Неверный формат даты: {exc}") from exc


# ==================== 2. Weekly Meetings ====================
@app.get("/api/meetings/current")
def get_current_meetings(
    date: Optional[str] = Query(default=None, description="ISO date YYYY-MM-DD"),
) -> dict[str, Any]:
    try:
        return service.get_current_meetings(date_str=date)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=f"Неверный формат даты: {exc}") from exc


# ==================== 3. Mediator Categories, Videos, Audio & Offline Downloads ====================
@app.get("/api/media/category/{category_key}")
def get_media_category(
    category_key: str,
    refresh: bool = Query(default=False),
) -> dict[str, Any]:
    try:
        return service.get_mediator_category(category_key=category_key, force_refresh=refresh)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка загрузки категории {category_key}: {exc}") from exc


@app.get("/api/media/videos")
def get_latest_videos(
    limit: int = Query(default=20, ge=1, le=50),
    refresh: bool = Query(default=False),
) -> dict[str, Any]:
    try:
        videos = service.get_latest_videos(limit=limit, force_refresh=refresh)
        return {"langwritten": db.get_language(), "count": len(videos), "videos": videos}
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка загрузки видео: {exc}") from exc


@app.post("/api/media/videos/download")
def download_video_mp4(req: VideoDownloadRequest) -> dict[str, Any]:
    try:
        return service.download_video_mp4(
            guid=req.guid,
            title=req.title,
            quality=req.quality,
            url=req.url,
            duration_formatted=req.duration_formatted,
            thumbnail_url=req.thumbnail_url,
        )
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка скачивания видео: {exc}") from exc


@app.post("/api/media/audio/download")
def download_audio_mp3(req: AudioDownloadRequest) -> dict[str, Any]:
    try:
        return service.download_audio_mp3(
            guid=req.guid,
            title=req.title,
            url=req.url,
            album_title=req.album_title,
            duration_formatted=req.duration_formatted,
            thumbnail_url=req.thumbnail_url,
        )
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка скачивания аудио: {exc}") from exc


@app.get("/api/media/downloaded")
def get_downloaded_media() -> dict[str, Any]:
    return service.get_downloaded_media()


@app.delete("/api/media/downloaded/{media_type}/{guid}")
def delete_downloaded_media(media_type: str, guid: str) -> dict[str, bool]:
    ok = service.delete_downloaded_media(media_type=media_type, guid=guid)
    if not ok:
        raise HTTPException(status_code=404, detail="Медиафайл не найден")
    return {"deleted": True}


@app.get("/api/media/thumb")
def get_proxied_thumbnail(url: str = Query(...)) -> FileResponse:
    try:
        downloader = service.make_downloader()
        cached_file, mime = downloader.fetch_cached_image(url, service.images_cache_dir)
        return FileResponse(cached_file, media_type=mime)
    except ValueError as exc:
        raise HTTPException(status_code=400, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Не удалось загрузить превью: {exc}") from exc


# ==================== 4. Online Catalog v4 ====================
@app.get("/api/catalog/latest")
def list_latest_catalog(limit: int = Query(default=10, ge=1, le=30)) -> dict[str, Any]:
    try:
        return service.get_latest_catalog_publications(limit=limit)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка загрузки последних публикаций: {exc}") from exc


@app.get("/api/catalog")
def list_online_catalog(
    category: Optional[str] = Query(default=None),
    search: Optional[str] = Query(default=None),
    limit: int = Query(default=60, ge=1, le=200),
    offset: int = Query(default=0, ge=0),
) -> dict[str, Any]:
    try:
        return service.list_catalog(
            category=category,
            search=search,
            limit=limit,
            offset=offset,
        )
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка загрузки каталога: {exc}") from exc


@app.post("/api/catalog/sync")
def sync_online_catalog() -> dict[str, Any]:
    try:
        return service.sync_catalog(force=True)
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка обновления каталога: {exc}") from exc


@app.post("/api/catalog/download")
def download_catalog_publication(req: CatalogDownloadRequest) -> dict[str, Any]:
    try:
        return service.download_and_import_publication(
            pub=req.pub,
            issue=req.issue,
            langwritten=req.langwritten,
        )
    except LookupError as exc:
        raise HTTPException(status_code=404, detail=str(exc)) from exc
    except Exception as exc:
        raise HTTPException(status_code=502, detail=f"Ошибка скачивания публикации: {exc}") from exc


# ==================== PyWebView Desktop Bridge ====================
class DesktopBridge:
    """JS-to-Python API exposed to the PyWebView window."""

    def __init__(self) -> None:
        self._window: Any = None

    def bind_window(self, window: Any) -> None:
        self._window = window

    def open_jwpub_dialog(self) -> dict[str, Any]:
        import webview

        if self._window is None:
            return {"cancelled": True, "imported": [], "errors": ["Окно не инициализировано"]}

        dialog_type = getattr(webview, "FileDialog", None)
        open_mode = dialog_type.OPEN if dialog_type is not None else webview.OPEN_DIALOG
        selected = self._window.create_file_dialog(
            open_mode,
            allow_multiple=True,
            file_types=("Публикации JW (*.jwpub)", "Все файлы (*.*)"),
        )
        if not selected:
            return {"cancelled": True, "imported": [], "errors": []}

        imported: list[dict[str, Any]] = []
        errors: list[str] = []
        for file_path in selected:
            try:
                imported.append(db.import_jwpub(file_path))
            except Exception as exc:
                errors.append(f"{Path(file_path).name}: {exc}")

        return {"cancelled": False, "imported": imported, "errors": errors}


def _find_free_port(preferred: int = 0) -> int:
    """Allocate a guaranteed free local port on 127.0.0.1."""
    if preferred and preferred > 0:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            try:
                s.bind(("127.0.0.1", preferred))
                return preferred
            except OSError:
                pass
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def _wait_for_server(host: str, port: int, timeout: float = 10.0) -> bool:
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
            if s.connect_ex((host, port)) == 0:
                return True
        time.sleep(0.05)
    return False


def _run_server(host: str, port: int) -> None:
    try:
        # log_config=None avoids uvicorn's DefaultFormatter crashing when sys.stdout is None (--noconsole)
        config = uvicorn.Config(
            app,
            host=host,
            port=port,
            log_level="warning",
            log_config=None,
            access_log=False,
        )
        server = uvicorn.Server(config)
        server.run()
    except Exception:
        logger.exception("FastAPI/Uvicorn server crashed")


def _find_app_mode_browser() -> str | None:
    """Locate a Chromium-based browser supporting `--app=<url>` for seamless fallback mode."""
    system = platform.system().lower()
    if system == "windows":
        candidates = [
            Path(os.environ.get("PROGRAMFILES(X86)", r"C:\Program Files (x86)")) / "Microsoft/Edge/Application/msedge.exe",
            Path(os.environ.get("PROGRAMFILES", r"C:\Program Files")) / "Microsoft/Edge/Application/msedge.exe",
            Path(os.environ.get("PROGRAMFILES", r"C:\Program Files")) / "Google/Chrome/Application/chrome.exe",
            Path(os.environ.get("PROGRAMFILES(X86)", r"C:\Program Files (x86)")) / "Google/Chrome/Application/chrome.exe",
            Path(os.environ.get("LOCALAPPDATA", "")) / "Google/Chrome/Application/chrome.exe",
            Path(os.environ.get("LOCALAPPDATA", "")) / "BraveSoftware/Brave-Browser/Application/brave.exe",
        ]
        for p in candidates:
            if p.is_file():
                return str(p)
        for name in ("msedge", "chrome", "brave"):
            found = shutil.which(name)
            if found:
                return found
    else:
        for name in (
            "google-chrome",
            "google-chrome-stable",
            "chromium",
            "chromium-browser",
            "microsoft-edge",
            "microsoft-edge-stable",
            "brave-browser",
        ):
            found = shutil.which(name)
            if found:
                return found
    return None


def _find_macos_third_party_browser() -> Optional[Tuple[str, Path, bool]]:
    """
    Search /Applications and ~/Applications for modern third-party browsers on macOS.
    Priority: Firefox -> Chromium (incl. Chromium Legacy) -> Google Chrome -> Brave -> Opera.
    Returns (kind, binary_or_app_path, supports_app_flag) or None.
    """
    search_roots = [Path("/Applications"), Path.home() / "Applications"]
    specs: List[Tuple[str, str, str, bool]] = [
        ("firefox", "Firefox.app", "Contents/MacOS/firefox", False),
        ("firefox", "Firefox ESR.app", "Contents/MacOS/firefox", False),
        ("chromium", "Chromium.app", "Contents/MacOS/Chromium", True),
        ("chromium", "Chromium Legacy.app", "Contents/MacOS/Chromium", True),
        ("chrome", "Google Chrome.app", "Contents/MacOS/Google Chrome", True),
        ("brave", "Brave Browser.app", "Contents/MacOS/Brave Browser", True),
        ("opera", "Opera.app", "Contents/MacOS/Opera", True),
    ]
    for kind, app_name, rel_bin, supports_app in specs:
        for root in search_roots:
            app_bundle = root / app_name
            if not app_bundle.is_dir():
                continue
            bin_path = app_bundle / rel_bin
            if supports_app and bin_path.is_file():
                return (kind, bin_path, True)
            if not supports_app:
                return (kind, app_bundle, False)
    return None


def _keep_server_alive_notice(url: str, browser_label: str) -> None:
    if sys.stdout is not None:
        print(
            f"\nJW Reader is running in {browser_label} at {url}\n"
            "Use the Quit button in the top bar (or press Ctrl+C) to stop the server.\n",
            flush=True,
        )
    try:
        while not _shutdown_event.is_set():
            _shutdown_event.wait(0.5)
    except KeyboardInterrupt:
        pass


def _launch_linux_gui(url: str) -> None:
    """
    Reliable browser-first GUI launcher for all Linux distributions (Mint, Ubuntu, Debian, Arch, Fedora).
    Avoids fragile GTK / WebKit2GTK / Qt native library dependencies inside PyInstaller binaries.
    """
    # 1) Prefer Chromium-based browsers in clean standalone --app window mode
    for name in (
        "google-chrome",
        "google-chrome-stable",
        "chromium",
        "chromium-browser",
        "brave-browser",
        "microsoft-edge",
        "microsoft-edge-stable",
    ):
        browser = shutil.which(name)
        if not browser:
            continue
        logger.info("Linux: launching %s in --app mode (%s)", browser, url)
        profile_dir = DATA_DIR / "cache" / "browser_app_profile"
        profile_dir.mkdir(parents=True, exist_ok=True)
        cmd = [
            browser,
            f"--app={url}",
            "--window-size=1200,800",
            f"--user-data-dir={profile_dir}",
            "--no-first-run",
            "--no-default-browser-check",
        ]
        try:
            proc = subprocess.Popen(cmd)
            while proc.poll() is None and not _shutdown_event.is_set():
                time.sleep(0.3)
            if proc.poll() is None:
                proc.terminate()
            return
        except Exception:
            logger.exception("Linux --app launch failed for %s", browser)

    # 2) Firefox / Firefox ESR in a dedicated new window
    for ff_name in ("firefox", "firefox-esr"):
        ff = shutil.which(ff_name)
        if ff:
            logger.info("Linux: launching %s --new-window %s", ff, url)
            try:
                subprocess.Popen([ff, "--new-window", url])
                _keep_server_alive_notice(url, ff_name)
                return
            except Exception:
                logger.exception("Linux firefox launch failed for %s", ff)

    # 3) Standard desktop opener (xdg-open) or Python webbrowser fallback
    xdg = shutil.which("xdg-open")
    if xdg:
        logger.info("Linux: opening %s via xdg-open", url)
        try:
            subprocess.Popen([xdg, url])
            _keep_server_alive_notice(url, "system browser (xdg-open)")
            return
        except Exception:
            logger.exception("Linux xdg-open failed")

    logger.info("Linux: falling back to webbrowser.open(%s)", url)
    webbrowser.open(url)
    _keep_server_alive_notice(url, "default browser")


def _launch_macos_gui(url: str) -> None:
    """
    Smart macOS launcher tailored for macOS Sierra (10.12) / High Sierra (10.13) and modern macOS:
    1) Prefer modern third-party browsers (Firefox / Chromium / Chrome / Brave / Opera) so modern
       CSS/JS renders cleanly even when system Safari/WKWebView is outdated.
    2) If none installed, attempt native PyWebView.
    3) If PyWebView fails (e.g. pyobjc incompatible on Sierra), fall back to system Safari.
    """
    found = _find_macos_third_party_browser()
    if found:
        kind, target, supports_app = found
        if supports_app:
            logger.info("macOS: launching Chromium-family browser in --app mode: %s", target)
            profile_dir = DATA_DIR / "cache" / "browser_app_profile"
            profile_dir.mkdir(parents=True, exist_ok=True)
            cmd = [
                str(target),
                f"--app={url}",
                "--window-size=1200,800",
                f"--user-data-dir={profile_dir}",
                "--no-first-run",
                "--no-default-browser-check",
            ]
            try:
                proc = subprocess.Popen(cmd)
                if sys.stdout is not None:
                    print(f"JW Reader opened in {target.name} ({url}). Close the app window to exit.", flush=True)
                proc.wait()
                return
            except Exception:
                logger.exception("macOS Chromium --app launch failed; falling back to `open`")

        # Firefox or fallback: launch via macOS `open -a <AppBundle> <url>` and keep server alive
        app_bundle = target if target.suffix == ".app" else target.parents[2]
        logger.info("macOS: launching %s with URL %s", app_bundle, url)
        try:
            subprocess.Popen(["open", "-a", str(app_bundle), url])
            _keep_server_alive_notice(url, app_bundle.name)
            return
        except Exception:
            logger.exception("macOS `open -a` failed for %s", app_bundle)

    # No third-party browser found -> try native PyWebView, then fall back to Safari
    try:
        _launch_native_webview(url)
        return
    except Exception as exc:
        logger.warning("macOS PyWebView unavailable (%s); falling back to Safari.", exc)
        logger.debug(traceback.format_exc())

    logger.info("macOS: opening default Safari at %s", url)
    try:
        subprocess.Popen(["open", "-a", "Safari", url])
    except Exception:
        webbrowser.open(url)
    _keep_server_alive_notice(url, "Safari")


def _launch_browser_fallback(url: str) -> None:
    """Fallback UI launcher when native PyWebView engine is unavailable on the host OS."""
    if sys.platform == "darwin":
        _launch_macos_gui(url)
        return

    browser = _find_app_mode_browser()
    if browser:
        logger.info("Launching browser app-mode fallback: %s --app=%s", browser, url)
        profile_dir = DATA_DIR / "cache" / "browser_app_profile"
        profile_dir.mkdir(parents=True, exist_ok=True)
        cmd = [
            browser,
            f"--app={url}",
            "--window-size=1200,800",
            f"--user-data-dir={profile_dir}",
            "--no-first-run",
            "--no-default-browser-check",
        ]
        try:
            proc = subprocess.Popen(cmd)
            proc.wait()
            return
        except Exception:
            logger.exception("Browser app-mode launch failed; falling back to webbrowser.open")

    logger.info("Opening default system browser at %s", url)
    webbrowser.open(url)
    _keep_server_alive_notice(url, "default browser")


def _launch_native_webview(url: str) -> None:
    """Launch native desktop window using PyWebView (Edge WebView2 on Windows, GTK/Qt on Linux)."""
    import webview

    bridge = DesktopBridge()
    window = webview.create_window(
        title="JW Reader",
        url=url,
        width=1200,
        height=800,
        min_size=(860, 600),
        js_api=bridge,
    )
    bridge.bind_window(window)

    icon_path = ICON_ICO if platform.system().lower() == "windows" else ICON_PNG
    start_kwargs: dict[str, Any] = {}
    if icon_path.is_file():
        start_kwargs["icon"] = str(icon_path)

    webview.start(**start_kwargs)


def main() -> None:
    global LITE_MODE
    parser = argparse.ArgumentParser(description="JW Reader Desktop App")
    parser.add_argument("--web", action="store_true", help="Run FastAPI server only without GUI window")
    parser.add_argument("--browser", action="store_true", help="Open directly in system browser app-mode")
    parser.add_argument("--lite", action="store_true", help="Enable lightweight Lite Mode for older PCs")
    parser.add_argument("--port", type=int, default=0, help="Local port (default: auto-select free port)")
    args = parser.parse_args()
    LITE_MODE = bool(args.lite)

    logger.info(
        "Starting JW Reader (frozen=%s, lite=%s, data_dir=%s, ui_dir=%s)",
        IS_FROZEN,
        LITE_MODE,
        LIBRARY_DIR,
        UI_DIR,
    )
    auto_import_workspace_jwpubs()

    port = _find_free_port(args.port)
    url = f"http://127.0.0.1:{port}"
    logger.info("Allocated local server URL: %s", url)

    if args.web:
        if sys.stdout is not None:
            print(f"JW Reader web server running at {url}", flush=True)
        _run_server("127.0.0.1", port)
        return

    server_thread = threading.Thread(target=_run_server, args=("127.0.0.1", port), daemon=True, name="fastapi-server")
    server_thread.start()
    if not _wait_for_server("127.0.0.1", port, timeout=10.0):
        logger.error("Local FastAPI server failed to bind on %s within 10s", url)
        return

    def _handle_signal(_signum: int, _frame: Any) -> None:
        logger.info("Received termination signal; shutting down JW Reader")
        _shutdown_event.set()

    for sig_name in ("SIGINT", "SIGTERM"):
        sig = getattr(signal, sig_name, None)
        if sig is not None:
            try:
                signal.signal(sig, _handle_signal)
            except Exception:
                pass

    if args.browser:
        _launch_browser_fallback(url)
        return

    if sys.platform == "darwin":
        _launch_macos_gui(url)
        return

    if sys.platform.startswith("linux"):
        _launch_linux_gui(url)
        return

    try:
        _launch_native_webview(url)
    except Exception as exc:
        logger.warning("PyWebView initialization failed (%s); switching to browser app-mode fallback.", exc)
        logger.debug(traceback.format_exc())
        _launch_browser_fallback(url)


if __name__ == "__main__":
    main()
