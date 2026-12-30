"""
core/services.py — High-level domain services for JW Reader:
1. Daily Text (auto-detects es{YY}, downloads if missing, extracts today/yesterday/tomorrow)
2. Weekly Meetings (current week dates, auto-resolves mwb odd-month + Watchtower Study +2mo offset)
3. Latest Videos (Mediator v1 API with short in-memory TTL cache + offline MP4 download)
4. Online Publications Catalog (JW v4 catalog.db.gz sync + fast language cache in library_index.db)
All network calls respect proxy settings stored in `settings`.
"""

from __future__ import annotations

import datetime
import re
import sqlite3
import time
from pathlib import Path
from typing import Any
from urllib.parse import parse_qs, quote, urlparse

from core.database import LibraryDatabase, SUPPORTED_LANGUAGES, get_lang_badge, normalize_category
from core.downloader import CATALOG_IMAGE_BASE_URL, JWDownloader
from core.parser import JwpubParser
from core.paths import (
    AUDIO_DIR,
    CACHE_DIR,
    DATA_DIR,
    DOWNLOADS_DIR,
    IMAGES_CACHE_DIR,
    VIDEOS_DIR,
    ensure_data_dirs,
)

MONTHS_BY_UI: dict[str, dict[int, str]] = {
    "en": {1: "January", 2: "February", 3: "March", 4: "April", 5: "May", 6: "June", 7: "July", 8: "August", 9: "September", 10: "October", 11: "November", 12: "December"},
    "ru": {1: "января", 2: "февраля", 3: "марта", 4: "апреля", 5: "мая", 6: "июня", 7: "июля", 8: "августа", 9: "сентября", 10: "октября", 11: "ноября", 12: "декабря"},
    "es": {1: "enero", 2: "febrero", 3: "marzo", 4: "abril", 5: "mayo", 6: "junio", 7: "julio", 8: "agosto", 9: "septiembre", 10: "octubre", 11: "noviembre", 12: "diciembre"},
    "de": {1: "Januar", 2: "Februar", 3: "März", 4: "April", 5: "Mai", 6: "Juni", 7: "Juli", 8: "August", 9: "September", 10: "Oktober", 11: "November", 12: "Dezember"},
    "fr": {1: "janvier", 2: "février", 3: "mars", 4: "avril", 5: "mai", 6: "juin", 7: "juillet", 8: "août", 9: "septembre", 10: "octobre", 11: "novembre", 12: "décembre"},
}

WEEKDAYS_BY_UI: dict[str, dict[int, str]] = {
    "en": {0: "Monday", 1: "Tuesday", 2: "Wednesday", 3: "Thursday", 4: "Friday", 5: "Saturday", 6: "Sunday"},
    "ru": {0: "Понедельник", 1: "Вторник", 2: "Среда", 3: "Четверг", 4: "Пятница", 5: "Суббота", 6: "Воскресенье"},
    "es": {0: "Lunes", 1: "Martes", 2: "Miércoles", 3: "Jueves", 4: "Viernes", 5: "Sábado", 6: "Domingo"},
    "de": {0: "Montag", 1: "Dienstag", 2: "Mittwoch", 3: "Donnerstag", 4: "Freitag", 5: "Samstag", 6: "Sonntag"},
    "fr": {0: "Lundi", 1: "Mardi", 2: "Mercredi", 3: "Jeudi", 4: "Vendredi", 5: "Samedi", 6: "Dimanche"},
}

CATALOG_TYPE_TO_CATEGORY: dict[int, str] = {
    1: "Bibles",
    2: "Books",
    4: "Brochures",
    6: "Reference",
    7: "Workbooks",
    10: "Brochures",
    13: "Magazines",
    14: "Magazines",
    17: "Guidelines",
    22: "Reference",
    30: "Workbooks",
    31: "Brochures",
}

BIBLE_BOOKS_EN: dict[int, tuple[str, str]] = {
    1: ("Ge", "Genesis"), 2: ("Ex", "Exodus"), 3: ("Le", "Leviticus"), 4: ("Nu", "Numbers"), 5: ("De", "Deuteronomy"),
    6: ("Jos", "Joshua"), 7: ("Jg", "Judges"), 8: ("Ru", "Ruth"), 9: ("1Sa", "1 Samuel"), 10: ("2Sa", "2 Samuel"),
    11: ("1Ki", "1 Kings"), 12: ("2Ki", "2 Kings"), 13: ("1Ch", "1 Chronicles"), 14: ("2Ch", "2 Chronicles"), 15: ("Ezr", "Ezra"),
    16: ("Ne", "Nehemiah"), 17: ("Es", "Esther"), 18: ("Job", "Job"), 19: ("Ps", "Psalms"), 20: ("Pr", "Proverbs"),
    21: ("Ec", "Ecclesiastes"), 22: ("Ca", "Song of Solomon"), 23: ("Isa", "Isaiah"), 24: ("Jer", "Jeremiah"),
    25: ("La", "Lamentations"), 26: ("Eze", "Ezekiel"), 27: ("Da", "Daniel"), 28: ("Ho", "Hosea"), 29: ("Joe", "Joel"),
    30: ("Am", "Amos"), 31: ("Ob", "Obadiah"), 32: ("Jon", "Jonah"), 33: ("Mic", "Micah"), 34: ("Na", "Nahum"),
    35: ("Hab", "Habakkuk"), 36: ("Zep", "Zephaniah"), 37: ("Hag", "Haggai"), 38: ("Zec", "Zechariah"), 39: ("Mal", "Malachi"),
    40: ("Mt", "Matthew"), 41: ("Mr", "Mark"), 42: ("Lu", "Luke"), 43: ("Joh", "John"), 44: ("Ac", "Acts"),
    45: ("Ro", "Romans"), 46: ("1Co", "1 Corinthians"), 47: ("2Co", "2 Corinthians"), 48: ("Ga", "Galatians"), 49: ("Eph", "Ephesians"),
    50: ("Php", "Philippians"), 51: ("Col", "Colossians"), 52: ("1Th", "1 Thessalonians"), 53: ("2Th", "2 Thessalonians"),
    54: ("1Ti", "1 Timothy"), 55: ("2Ti", "2 Timothy"), 56: ("Tit", "Titus"), 57: ("Phm", "Philemon"), 58: ("Heb", "Hebrews"),
    59: ("Jas", "James"), 60: ("1Pe", "1 Peter"), 61: ("2Pe", "2 Peter"), 62: ("1Jo", "1 John"), 63: ("2Jo", "2 John"),
    64: ("3Jo", "3 John"), 65: ("Jude", "Jude"), 66: ("Re", "Revelation"),
}

_SAFE_FILE_RE = re.compile(r"[^A-Za-z0-9._-]+")
_BIBLE_HREF_RE = re.compile(
    r"^(?:jwpub://)?b/([^/]+)/(\d+):(\d+)(?::(\d+))?(?:-(\d+):(\d+)(?::(\d+))?)?",
    re.IGNORECASE,
)
_PUB_HREF_RE = re.compile(
    r"^(?:jwpub://)?p/([^:/]+):(\d+)(?::(\d+))?(?:/(\d+)(?::\d+)?(?:-(\d+)(?::\d+)?)?)?",
    re.IGNORECASE,
)

# 66 Bible books metadata: (number, Russian abbr, full name, testament, JW Library category group)
BIBLE_BOOKS_META: dict[int, tuple[str, str, str, str]] = {
    1: ("Быт", "Бытие", "hebrew", "pentateuch"),
    2: ("Исх", "Исход", "hebrew", "pentateuch"),
    3: ("Лев", "Левит", "hebrew", "pentateuch"),
    4: ("Чис", "Числа", "hebrew", "pentateuch"),
    5: ("Вт", "Второзаконие", "hebrew", "pentateuch"),
    6: ("ИсН", "Иисус Навин", "hebrew", "historical"),
    7: ("Сд", "Судьи", "hebrew", "historical"),
    8: ("Рф", "Руфь", "hebrew", "historical"),
    9: ("1См", "1 Самуила", "hebrew", "historical"),
    10: ("2См", "2 Самуила", "hebrew", "historical"),
    11: ("1Цр", "1 Царей", "hebrew", "historical"),
    12: ("2Цр", "2 Царей", "hebrew", "historical"),
    13: ("1Лт", "1 Летопись", "hebrew", "historical"),
    14: ("2Лт", "2 Летопись", "hebrew", "historical"),
    15: ("Езд", "Ездра", "hebrew", "historical"),
    16: ("Не", "Неемия", "hebrew", "historical"),
    17: ("Эсф", "Эсфирь", "hebrew", "historical"),
    18: ("Иов", "Иов", "hebrew", "poetic"),
    19: ("Пс", "Псалмы", "hebrew", "poetic"),
    20: ("Пр", "Притчи", "hebrew", "poetic"),
    21: ("Эк", "Экклезиаст", "hebrew", "poetic"),
    22: ("Псн", "Песнь Соломона", "hebrew", "poetic"),
    23: ("Ис", "Исаия", "hebrew", "prophetic"),
    24: ("Иер", "Иеремия", "hebrew", "prophetic"),
    25: ("Плч", "Плач Иеремии", "hebrew", "prophetic"),
    26: ("Иез", "Иезекииль", "hebrew", "prophetic"),
    27: ("Дан", "Даниил", "hebrew", "prophetic"),
    28: ("Ос", "Осия", "hebrew", "prophetic"),
    29: ("Ил", "Иоиль", "hebrew", "prophetic"),
    30: ("Ам", "Амос", "hebrew", "prophetic"),
    31: ("Авд", "Авдий", "hebrew", "prophetic"),
    32: ("Ион", "Иона", "hebrew", "prophetic"),
    33: ("Мих", "Михей", "hebrew", "prophetic"),
    34: ("На", "Наум", "hebrew", "prophetic"),
    35: ("Авв", "Аввакум", "hebrew", "prophetic"),
    36: ("Соф", "Софония", "hebrew", "prophetic"),
    37: ("Агг", "Аггей", "hebrew", "prophetic"),
    38: ("Зх", "Захария", "hebrew", "prophetic"),
    39: ("Мл", "Малахия", "hebrew", "prophetic"),
    40: ("Мф", "Матфея", "greek", "gospels"),
    41: ("Мк", "Марка", "greek", "gospels"),
    42: ("Лк", "Луки", "greek", "gospels"),
    43: ("Ин", "Иоанна", "greek", "gospels"),
    44: ("Деян", "Деяния", "greek", "acts"),
    45: ("Рим", "Римлянам", "greek", "letters"),
    46: ("1Кр", "1 Коринфянам", "greek", "letters"),
    47: ("2Кр", "2 Коринфянам", "greek", "letters"),
    48: ("Гл", "Галатам", "greek", "letters"),
    49: ("Эф", "Эфесянам", "greek", "letters"),
    50: ("Флп", "Филиппийцам", "greek", "letters"),
    51: ("Кл", "Колоссянам", "greek", "letters"),
    52: ("1Фс", "1 Фессалоникийцам", "greek", "letters"),
    53: ("2Фс", "2 Фессалоникийцам", "greek", "letters"),
    54: ("1Тм", "1 Тимофею", "greek", "letters"),
    55: ("2Тм", "2 Тимофею", "greek", "letters"),
    56: ("Тит", "Титу", "greek", "letters"),
    57: ("Фм", "Филимону", "greek", "letters"),
    58: ("Евр", "Евреям", "greek", "letters"),
    59: ("Иак", "Иакова", "greek", "letters"),
    60: ("1Пт", "1 Петра", "greek", "letters"),
    61: ("2Пт", "2 Петра", "greek", "letters"),
    62: ("1Ин", "1 Иоанна", "greek", "letters"),
    63: ("2Ин", "2 Иоанна", "greek", "letters"),
    64: ("3Ин", "3 Иоанна", "greek", "letters"),
    65: ("Иуд", "Иуды", "greek", "letters"),
    66: ("Отк", "Откровение", "greek", "revelation"),
}


def _make_book_abbr(book_num: int, title: str, lang: str) -> str:
    """Return a short book tile abbreviation matching the Bible's own language."""
    code = (lang or "E").strip().upper()
    if code == "E" and book_num in BIBLE_BOOKS_EN:
        return BIBLE_BOOKS_EN[book_num][0]
    if code in ("U", "K") and book_num in BIBLE_BOOKS_META:
        return BIBLE_BOOKS_META[book_num][0]
    clean = (title or "").strip()
    if not clean:
        return str(book_num)
    parts = clean.split()
    if len(parts) >= 2 and parts[0].isdigit():
        return f"{parts[0]}{parts[1][:2]}"
    return clean[:3]


def format_date_localized(d: datetime.date, ui_lang: str = "en") -> str:
    lang = ui_lang if ui_lang in MONTHS_BY_UI else "en"
    wd = WEEKDAYS_BY_UI[lang][d.weekday()]
    mo = MONTHS_BY_UI[lang][d.month]
    if lang == "en":
        return f"{wd}, {mo} {d.day}, {d.year}"
    if lang == "es":
        return f"{wd}, {d.day} de {mo} de {d.year}"
    return f"{wd}, {d.day} {mo} {d.year}"


def format_week_range_localized(monday: datetime.date, sunday: datetime.date, ui_lang: str = "en") -> str:
    lang = ui_lang if ui_lang in MONTHS_BY_UI else "en"
    m1 = MONTHS_BY_UI[lang][monday.month]
    m2 = MONTHS_BY_UI[lang][sunday.month]
    if lang == "en":
        if monday.month == sunday.month:
            return f"{m1} {monday.day}–{sunday.day}, {sunday.year}"
        if monday.year == sunday.year:
            return f"{m1} {monday.day} – {m2} {sunday.day}, {sunday.year}"
        return f"{m1} {monday.day}, {monday.year} – {m2} {sunday.day}, {sunday.year}"
    if monday.month == sunday.month:
        return f"{monday.day}–{sunday.day} {m2} {sunday.year}"
    if monday.year == sunday.year:
        return f"{monday.day} {m1} — {sunday.day} {m2} {sunday.year}"
    return f"{monday.day} {m1} {monday.year} — {sunday.day} {m2} {sunday.year}"


def compute_mwb_issue(target_date: datetime.date) -> str:
    """Compute bimonthly Meeting Workbook issue YYYYMM (Jan-Feb=01, Mar-Apr=03, ..., Nov-Dec=11)."""
    odd_month = target_date.month if target_date.month % 2 == 1 else target_date.month - 1
    return f"{target_date.year}{odd_month:02d}"


def compute_watchtower_study_issue(target_date: datetime.date) -> str:
    """
    Watchtower Study articles are studied ~2 months AFTER the issue's cover month.
    For example, articles studied in Dec 2026 (including Dec 28, 2026 – Jan 3, 2027)
    belong to the October 2026 issue (202610).
    Using Monday of the week aligns cross-month weeks cleanly.
    """
    monday = target_date - datetime.timedelta(days=target_date.weekday())
    year = monday.year
    month = monday.month - 2
    if month <= 0:
        month += 12
        year -= 1
    return f"{year}{month:02d}"


class JWService:
    """Coordinates database, parser, and proxy-aware downloader."""

    def __init__(self, db: LibraryDatabase) -> None:
        self.db = db
        self.library_root = db.library_root
        if self.library_root == DATA_DIR:
            ensure_data_dirs()
            self.downloads_dir = DOWNLOADS_DIR
            self.cache_dir = CACHE_DIR
            self.images_cache_dir = IMAGES_CACHE_DIR
            self.videos_dir = VIDEOS_DIR
            self.audio_dir = AUDIO_DIR
        else:
            self.downloads_dir = self.library_root / "downloads"
            self.cache_dir = self.library_root / "cache"
            self.images_cache_dir = self.cache_dir / "images"
            self.videos_dir = self.library_root / "videos"
            self.audio_dir = self.library_root / "audio"
            for d in (self.downloads_dir, self.cache_dir, self.images_cache_dir, self.videos_dir, self.audio_dir):
                d.mkdir(parents=True, exist_ok=True)
        self._videos_cache: dict[str, tuple[float, list[dict[str, Any]]]] = {}
        self._mediator_cache: dict[tuple[str, str], tuple[float, dict[str, Any]]] = {}
        self._pub_audio_cache: dict[tuple[str, str, str, int | None], tuple[float, list[dict[str, Any]]]] = {}
        self._catalog_doc_indexed = False

    def make_downloader(self) -> JWDownloader:
        return JWDownloader(
            download_dir=self.downloads_dir,
            proxy_url=self.db.get_proxy_url(),
        )

    @staticmethod
    def proxied_thumb_url(remote_url: str | None) -> str | None:
        if not remote_url:
            return None
        return f"/api/media/thumb?url={quote(remote_url, safe='')}"

    # ==================== Download & Import Publication ====================
    def download_and_import_publication(
        self,
        pub: str,
        issue: str | int | None = None,
        langwritten: str | None = None,
    ) -> dict[str, Any]:
        lang = (langwritten or self.db.get_language()).strip() or "E"
        # Alias rsg19 -> rsg (official GETPUBMEDIALINKS KeySymbol for Research Guide)
        api_pub = "rsg" if pub.strip().lower() == "rsg19" else pub.strip()
        downloader = self.make_downloader()
        _payload, items = downloader.get_available_files(
            pub=api_pub,
            langwritten=lang,
            issue=issue,
            fileformat="JWPUB",
        )
        if not items:
            raise LookupError(f"JWPUB not found in API for pub={api_pub}, issue={issue}, lang={lang}")
        downloaded_path = downloader.download_file(items[0].url)
        return self.db.import_jwpub(downloaded_path)

    def download_study_bible_bundle(self, langwritten: str | None = None) -> dict[str, Any]:
        """Download both Study Bible (nwtsty) and Research Guide (rsg) for the active language."""
        lang = (langwritten or self.db.get_language()).strip() or "E"
        bible = self.db.find_bible_publication(langwritten=lang)
        if not bible:
            bible = self.download_and_import_publication("nwtsty", langwritten=lang)
        rsg = self.db.find_research_guide(langwritten=lang)
        rsg_error = None
        if not rsg:
            try:
                rsg = self.download_and_import_publication("rsg", langwritten=lang)
            except Exception as exc:
                rsg_error = str(exc)
        return {"bible": bible, "research_guide": rsg, "rsg_error": rsg_error}

    @staticmethod
    def _dir_size_bytes(path: Path) -> int:
        if not path.exists():
            return 0
        if path.is_file():
            return path.stat().st_size
        total = 0
        for p in path.rglob("*"):
            if p.is_file():
                try:
                    total += p.stat().st_size
                except OSError:
                    pass
        return total

    def get_all_downloaded_manager(self, lang_filter: str = "all") -> dict[str, Any]:
        """Unified Library -> Downloaded manager: publications + videos + audio with disk usage & language filter."""
        active_lang = self.db.get_language()
        active_meps_id = self.db.get_meps_language_id(active_lang)
        norm_filter = "current" if (lang_filter or "all").strip().lower() == "current" else "all"

        pubs = self.db.list_publications()
        pubs_out: list[dict[str, Any]] = []
        pubs_bytes = 0
        for p in pubs:
            if norm_filter == "current":
                matches = (
                    p.get("meps_language_index") == active_meps_id
                    or str(p.get("language", "")).upper() == active_lang.upper()
                )
                if not matches:
                    continue
            row = dict(p)
            sz = self._dir_size_bytes(Path(p["extracted_dir"])) if p.get("extracted_dir") else 0
            row["disk_bytes"] = sz
            row["lang_badge"] = get_lang_badge(row.get("language"))
            pubs_bytes += sz
            pubs_out.append(row)

        media = self.get_downloaded_media()
        videos = media["videos"]
        audio = media["audio"]
        if norm_filter == "current":
            videos = [v for v in videos if str(v.get("langwritten", "E")).upper() == active_lang.upper()]
            audio = [a for a in audio if str(a.get("langwritten", "E")).upper() == active_lang.upper()]

        vid_bytes = sum(int(v.get("filesize") or 0) for v in videos)
        aud_bytes = sum(int(a.get("filesize") or 0) for a in audio)
        return {
            "active_lang": active_lang,
            "active_lang_badge": get_lang_badge(active_lang),
            "lang_filter": norm_filter,
            "total_bytes": pubs_bytes + vid_bytes + aud_bytes,
            "publications_bytes": pubs_bytes,
            "videos_bytes": vid_bytes,
            "audio_bytes": aud_bytes,
            "publications": pubs_out,
            "videos": videos,
            "audio": audio,
        }

    # ==================== 1. Daily Text ====================
    def get_daily_text(
        self,
        date_str: str | None = None,
        auto_download: bool = True,
    ) -> dict[str, Any]:
        if date_str:
            target_date = datetime.date.fromisoformat(date_str)
        else:
            target_date = datetime.date.today()

        es_symbol = f"es{target_date.year % 100:02d}"
        lang = self.db.get_language()
        ui_lang = self.db.get_ui_language()
        pub = self.db.find_local_publication(key_symbol=es_symbol, symbol=es_symbol, langwritten=lang)

        auto_downloaded = False
        error_msg: str | None = None

        if not pub and auto_download:
            try:
                pub = self.download_and_import_publication(pub=es_symbol, langwritten=lang)
                auto_downloaded = True
            except Exception as exc:
                error_msg = f"Could not download {es_symbol} ({lang}): {exc}"

        prev_date = (target_date - datetime.timedelta(days=1)).isoformat()
        next_date = (target_date + datetime.timedelta(days=1)).isoformat()
        today_iso = datetime.date.today().isoformat()

        if not pub:
            return {
                "available": False,
                "date": target_date.isoformat(),
                "date_label": format_date_localized(target_date, ui_lang),
                "is_today": target_date.isoformat() == today_iso,
                "prev_date": prev_date,
                "next_date": next_date,
                "es_symbol": es_symbol,
                "langwritten": lang,
                "error": error_msg or f"Publication {es_symbol} ({lang}) not found.",
            }

        dated = JwpubParser.get_dated_text(
            db_path=pub["db_path"],
            target_date=target_date,
            media_url_prefix=pub["media_url_prefix"],
        )
        if not dated:
            return {
                "available": False,
                "date": target_date.isoformat(),
                "date_label": format_date_localized(target_date, ui_lang),
                "is_today": target_date.isoformat() == today_iso,
                "prev_date": prev_date,
                "next_date": next_date,
                "es_symbol": es_symbol,
                "langwritten": lang,
                "pub_id": pub["id"],
                "error": f"No entry found in {pub['title']} for {target_date.isoformat()}.",
            }

        return {
            "available": True,
            "auto_downloaded": auto_downloaded,
            "date": target_date.isoformat(),
            "date_label": format_date_localized(target_date, ui_lang),
            "is_today": target_date.isoformat() == today_iso,
            "prev_date": prev_date,
            "next_date": next_date,
            "es_symbol": es_symbol,
            "langwritten": lang,
            "pub_id": pub["id"],
            "pub_title": pub["title"],
            "document_id": dated["document_id"],
            "caption": dated["caption"],
            "html": dated["html"],
        }

    # ==================== 2. Weekly Meetings & Meeting Publications (sjj, lmd, th) ====================
    def get_current_meetings(self, date_str: str | None = None) -> dict[str, Any]:
        target_date = datetime.date.fromisoformat(date_str) if date_str else datetime.date.today()
        monday = target_date - datetime.timedelta(days=target_date.weekday())
        sunday = monday + datetime.timedelta(days=6)
        date_iso = target_date.isoformat()
        lang = self.db.get_language()
        ui_lang = self.db.get_ui_language()

        # Ensure catalog cache exists for active language (fast if already cached)
        try:
            self.sync_catalog(force=False)
        except Exception:
            pass

        mwb_cat = self.db.find_catalog_dated_pub(lang, "mwb", date_iso)
        w_cat = self.db.find_catalog_dated_pub(lang, "w", date_iso)

        if mwb_cat and mwb_cat.get("issue_tag"):
            mwb_issue = str(mwb_cat["issue_tag"])[:6]
        else:
            mwb_issue = compute_mwb_issue(target_date)
            mwb_cat = self.db.find_catalog_entry(lang, "mwb", int(mwb_issue + "00"))

        if w_cat and w_cat.get("issue_tag"):
            w_issue = str(w_cat["issue_tag"])[:6]
        else:
            w_issue = compute_watchtower_study_issue(target_date)
            w_cat = self.db.find_catalog_entry(lang, "w", int(w_issue + "00"))

        def _build_meeting_card(
            kind: str,
            pub_code: str,
            issue_ym: str,
            default_title: str,
            cat_entry: dict[str, Any] | None,
        ) -> dict[str, Any]:
            local_pub = self.db.find_local_publication(
                key_symbol=pub_code, issue_tag=issue_ym, langwritten=lang
            )
            week_doc: dict[str, Any] | None = None
            if local_pub:
                week_doc = JwpubParser.find_week_document(local_pub["db_path"], target_date)

            cover_url = None
            if local_pub and local_pub.get("cover_url"):
                cover_url = local_pub["cover_url"]
            elif cat_entry and cat_entry.get("cover_url"):
                cover_url = self.proxied_thumb_url(cat_entry["cover_url"])

            title = (
                (local_pub["title"] if local_pub else None)
                or (cat_entry.get("issue_title") or cat_entry.get("title") if cat_entry else None)
                or default_title
            )
            return {
                "kind": kind,
                "pub_code": pub_code,
                "langwritten": lang,
                "issue": issue_ym,
                "issue_tag": int(issue_ym + "00"),
                "title": title,
                "cover_url": cover_url,
                "downloaded": local_pub is not None,
                "pub_id": local_pub["id"] if local_pub else None,
                "week_doc_id": week_doc["document_id"] if week_doc else None,
                "week_article_title": week_doc["title"] if week_doc else "",
                "week_context_title": week_doc["context_title"] if week_doc else "",
            }

        mwb_card = _build_meeting_card(
            kind="mwb",
            pub_code="mwb",
            issue_ym=mwb_issue,
            default_title=f"Life and Ministry Meeting Workbook ({mwb_issue[:4]}/{mwb_issue[4:]})",
            cat_entry=mwb_cat,
        )
        w_card = _build_meeting_card(
            kind="w",
            pub_code="w",
            issue_ym=w_issue,
            default_title=f"The Watchtower ({w_issue[:4]}/{w_issue[4:]})",
            cat_entry=w_cat,
        )

        # Essential Meeting Publications block: sjj, lmd, th
        meeting_pubs_spec = [
            ("sjj", "“Sing Out Joyfully” to Jehovah", "sjj / sjjm"),
            ("lmd", "Love People—Make Disciples", "lmd"),
            ("th", "Apply Yourself to Reading and Teaching", "th"),
        ]
        meeting_publications: list[dict[str, Any]] = []
        for sym, default_en, subtitle_hint in meeting_pubs_spec:
            local_pub = self.db.find_local_publication(key_symbol=sym, symbol=sym, langwritten=lang)
            cat_entry = self.db.find_catalog_entry(lang, sym, 0)
            cover_url = None
            if local_pub and local_pub.get("cover_url"):
                cover_url = local_pub["cover_url"]
            elif cat_entry and cat_entry.get("cover_url"):
                cover_url = self.proxied_thumb_url(cat_entry["cover_url"])
            title = (
                (local_pub["title"] if local_pub else None)
                or (cat_entry.get("title") if cat_entry else None)
                or default_en
            )
            meeting_publications.append(
                {
                    "symbol": sym,
                    "langwritten": lang,
                    "title": title,
                    "subtitle": subtitle_hint,
                    "year": (local_pub["year"] if local_pub else (cat_entry["year"] if cat_entry else 0)),
                    "size_bytes": int(cat_entry.get("size_bytes") or 0) if cat_entry else 0,
                    "cover_url": cover_url,
                    "downloaded": local_pub is not None,
                    "pub_id": local_pub["id"] if local_pub else None,
                }
            )

        return {
            "date": date_iso,
            "langwritten": lang,
            "week_start": monday.isoformat(),
            "week_end": sunday.isoformat(),
            "week_label": format_week_range_localized(monday, sunday, ui_lang),
            "prev_week_date": (target_date - datetime.timedelta(days=7)).isoformat(),
            "next_week_date": (target_date + datetime.timedelta(days=7)).isoformat(),
            "cards": [mwb_card, w_card],
            "meeting_publications": meeting_publications,
        }

    # ==================== 3. Mediator Categories (VideoOnDemand / Audio) & Offline Media ====================
    def _enrich_media_item(
        self,
        item: dict[str, Any],
        downloaded_videos: dict[str, dict[str, Any]],
        downloaded_audio: dict[str, dict[str, Any]],
    ) -> dict[str, Any]:
        row = dict(item)
        row["thumbnail_proxy_url"] = self.proxied_thumb_url(item.get("thumbnail_url"))
        if item.get("media_type") == "audio":
            dl_info = downloaded_audio.get(item["guid"])
            row["downloaded"] = dl_info is not None
            row["local_url"] = dl_info["local_url"] if dl_info else None
            row["downloaded_quality"] = "MP3" if dl_info else None
        else:
            dl_info = downloaded_videos.get(item["guid"])
            row["downloaded"] = dl_info is not None
            row["local_url"] = dl_info["local_url"] if dl_info else None
            row["downloaded_quality"] = dl_info["quality"] if dl_info else None
        return row

    def get_mediator_category(
        self,
        category_key: str = "VideoOnDemand",
        force_refresh: bool = False,
    ) -> dict[str, Any]:
        """
        Fetch and enrich any Mediator v1 Video or Audio category with proxied thumbnails
        and local offline download states. For root `Audio`, also includes JW Library's
        `VOXDramas` (Аудиопостановки) and `VOXDramaticBibleReading` (Художественное чтение Библии).
        """
        lang = self.db.get_language()
        cache_key = (lang, category_key)
        now = time.monotonic()
        cached = self._mediator_cache.get(cache_key)

        if not force_refresh and cached and (now - cached[0]) < 600:
            raw_cat = cached[1]
        else:
            downloader = self.make_downloader()
            raw_cat = downloader.get_mediator_category(category_key=category_key, lang=lang)

            # Enrich root Audio with extra official JW audio root sections (Dramas & Dramatic Bible Reading)
            if category_key == "Audio":
                existing_keys = {sc["key"] for sc in raw_cat.get("subcategories", [])}
                extra_audio_keys = [
                    ("VOXDramas", "Audio Dramas"),
                    ("VOXDramaticBibleReading", "Dramatic Bible Readings"),
                ]
                for extra_key, fallback_name in extra_audio_keys:
                    if extra_key in existing_keys:
                        continue
                    try:
                        extra_cat = downloader.get_mediator_category(category_key=extra_key, lang=lang)
                        extra_media = extra_cat.get("media") or []
                        if extra_media or extra_cat.get("subcategories"):
                            raw_cat["subcategories"].append(
                                {
                                    "key": extra_key,
                                    "name": extra_cat.get("name") or fallback_name,
                                    "type": extra_cat.get("type") or "ondemand",
                                    "description": extra_cat.get("description") or "",
                                    "thumbnail_url": extra_cat.get("thumbnail_url"),
                                    "media_count": len(extra_media),
                                }
                            )
                            # Warm cache for instant click-through
                            self._mediator_cache[(lang, extra_key)] = (now, extra_cat)
                    except Exception:
                        pass

            self._mediator_cache[cache_key] = (now, raw_cat)

        downloaded_videos = self.db.get_downloaded_videos_map()
        downloaded_audio = self.db.get_downloaded_audio_map()

        subcategories = []
        for sc in raw_cat.get("subcategories") or []:
            sc_copy = dict(sc)
            sc_copy["thumbnail_proxy_url"] = self.proxied_thumb_url(sc.get("thumbnail_url"))
            subcategories.append(sc_copy)

        media = [
            self._enrich_media_item(m, downloaded_videos, downloaded_audio)
            for m in (raw_cat.get("media") or [])
        ]

        return {
            "langwritten": lang,
            "key": raw_cat["key"],
            "name": raw_cat["name"],
            "type": raw_cat["type"],
            "description": raw_cat.get("description") or "",
            "thumbnail_url": raw_cat.get("thumbnail_url"),
            "thumbnail_proxy_url": self.proxied_thumb_url(raw_cat.get("thumbnail_url")),
            "subcategories": subcategories,
            "media": media,
        }

    def get_latest_videos(self, limit: int = 20, force_refresh: bool = False) -> list[dict[str, Any]]:
        cat = self.get_mediator_category(category_key="LatestVideos", force_refresh=force_refresh)
        return (cat.get("media") or [])[:limit]

    def download_video_mp4(
        self,
        guid: str,
        title: str,
        quality: str,
        url: str,
        duration_formatted: str = "",
        thumbnail_url: str = "",
    ) -> dict[str, Any]:
        safe_guid = _SAFE_FILE_RE.sub("_", guid or "video")[:40]
        safe_q = _SAFE_FILE_RE.sub("_", quality or "mp4")
        dest = self.videos_dir / f"{safe_guid}_{safe_q}.mp4"

        downloader = self.make_downloader()
        saved = downloader.download_file(url, dest_path=dest)
        size = saved.stat().st_size
        self.db.record_downloaded_video(
            guid=guid,
            title=title,
            quality=quality,
            local_path=str(saved),
            filesize=size,
            duration_formatted=duration_formatted,
            thumbnail_url=thumbnail_url,
            langwritten=self.db.get_language(),
        )
        rel = saved.relative_to(self.library_root).as_posix()
        return {
            "guid": guid,
            "quality": quality,
            "local_path": str(saved),
            "local_url": f"/library-files/{rel}",
            "filesize": size,
        }

    def download_audio_mp3(
        self,
        guid: str,
        title: str,
        url: str,
        album_title: str = "",
        duration_formatted: str = "",
        thumbnail_url: str = "",
    ) -> dict[str, Any]:
        safe_guid = _SAFE_FILE_RE.sub("_", guid or "audio")[:48]
        dest = self.audio_dir / f"{safe_guid}.mp3"

        downloader = self.make_downloader()
        saved = downloader.download_file(url, dest_path=dest)
        size = saved.stat().st_size
        self.db.record_downloaded_audio(
            guid=guid,
            title=title,
            local_path=str(saved),
            filesize=size,
            album_title=album_title,
            duration_formatted=duration_formatted,
            thumbnail_url=thumbnail_url,
            langwritten=self.db.get_language(),
        )
        rel = saved.relative_to(self.library_root).as_posix()
        return {
            "guid": guid,
            "local_path": str(saved),
            "local_url": f"/library-files/{rel}",
            "filesize": size,
        }

    def get_downloaded_media(self) -> dict[str, Any]:
        videos_map = self.db.get_downloaded_videos_map()
        audio_map = self.db.get_downloaded_audio_map()

        videos = []
        for v in videos_map.values():
            row = dict(v)
            row["media_type"] = "video"
            row["thumbnail_proxy_url"] = self.proxied_thumb_url(v.get("thumbnail_url"))
            row["downloaded"] = True
            row["downloaded_quality"] = v.get("quality")
            row["files"] = [
                {
                    "label": v.get("quality") or "MP4",
                    "url": v.get("local_url"),
                    "filesize": v.get("filesize") or 0,
                    "mimetype": "video/mp4",
                }
            ]
            videos.append(row)

        audio = []
        for a in audio_map.values():
            row = dict(a)
            row["media_type"] = "audio"
            row["thumbnail_proxy_url"] = self.proxied_thumb_url(a.get("thumbnail_url"))
            row["downloaded"] = True
            row["files"] = [
                {
                    "label": "MP3",
                    "url": a.get("local_url"),
                    "filesize": a.get("filesize") or 0,
                    "mimetype": "audio/mpeg",
                }
            ]
            audio.append(row)

        return {"videos": videos, "audio": audio}

    def delete_downloaded_media(self, media_type: str, guid: str) -> bool:
        if media_type == "audio":
            return self.db.delete_downloaded_audio(guid)
        if media_type == "video":
            return self.db.delete_downloaded_video(guid)
        return False

    # ==================== 4. Online Catalog Sync & Query ====================
    def sync_catalog(self, force: bool = False) -> dict[str, Any]:
        lang = self.db.get_language()
        meps_lang_id = self.db.get_meps_language_id(lang)
        meta = self.db.get_catalog_meta()
        existing_rev = meta.get(f"rev_{lang}")

        total_existing, sample_existing = self.db.query_catalog(lang, limit=1, offset=0)
        has_dates = bool(
            sample_existing
            and (sample_existing[0].get("cataloged_on") or sample_existing[0].get("last_modified"))
        )
        if not force and existing_rev and total_existing > 0 and has_dates:
            return {
                "langwritten": lang,
                "revision": existing_rev,
                "count": total_existing,
                "updated_at": meta.get(f"updated_{lang}", ""),
                "from_cache": True,
            }

        local_catalog_db = self.cache_dir / "catalog.db"
        local_rev_file = self.cache_dir / "catalog.rev"
        if not force and local_catalog_db.is_file() and local_rev_file.is_file():
            revision = local_rev_file.read_text(encoding="utf-8").strip() or "local"
            catalog_db_path = local_catalog_db
        else:
            downloader = self.make_downloader()
            try:
                manifest = downloader.fetch_catalog_manifest()
                remote_rev = str(manifest["current"])
                revision, catalog_db_path = downloader.download_catalog_db(
                    cache_dir=self.cache_dir,
                    revision=remote_rev,
                )
            except Exception:
                if local_catalog_db.is_file():
                    revision = (
                        local_rev_file.read_text(encoding="utf-8").strip()
                        if local_rev_file.is_file()
                        else "local"
                    )
                    catalog_db_path = local_catalog_db
                else:
                    raise

        # Extract compact slice for the active language
        conn = sqlite3.connect(catalog_db_path)
        conn.row_factory = sqlite3.Row
        try:
            # Build best image map per PublicationId (prefer square ~270..600px)
            img_rows = conn.execute(
                """
                SELECT pa.PublicationId, ia.Width, ia.Height, ia.NameFragment
                FROM Publication p
                JOIN PublicationAsset pa ON pa.PublicationId = p.Id
                JOIN PublicationAssetImageMap m ON m.PublicationAssetId = pa.Id
                JOIN ImageAsset ia ON ia.Id = m.ImageAssetId
                WHERE p.MepsLanguageId = ?
                """,
                (meps_lang_id,),
            ).fetchall()

            best_img: dict[int, tuple[int, str]] = {}
            for r in img_rows:
                pid = int(r["PublicationId"])
                w = int(r["Width"] or 0)
                h = int(r["Height"] or 0)
                frag = str(r["NameFragment"] or "")
                if not frag:
                    continue
                is_square = abs(w - h) <= 40
                # Score: prefer square medium/large covers (250-600px), then larger
                score = (10000 if is_square else 0) + (5000 if 240 <= w <= 650 else 0) + min(w, 1200)
                prev = best_img.get(pid)
                if prev is None or score > prev[0]:
                    best_img[pid] = (score, CATALOG_IMAGE_BASE_URL + frag.lstrip("/"))

            # Build DatedText range per PublicationId
            dated_rows = conn.execute(
                """
                SELECT dt.PublicationId, MIN(dt.Start) as min_start, MAX(dt.End) as max_end
                FROM DatedText dt
                JOIN Publication p ON p.Id = dt.PublicationId
                WHERE p.MepsLanguageId = ?
                GROUP BY dt.PublicationId
                """,
                (meps_lang_id,),
            ).fetchall()
            dated_map = {
                int(r["PublicationId"]): (r["min_start"], r["max_end"])
                for r in dated_rows
            }

            pub_rows = conn.execute(
                """
                SELECT p.Id, p.PublicationTypeId, p.IssueTagNumber, p.Year,
                       p.Symbol, p.KeySymbol, p.Title, p.ShortTitle, p.IssueTitle, p.CoverTitle,
                       pa.Size as AssetSize, pa.CatalogedOn, pa.LastModified
                FROM Publication p
                LEFT JOIN PublicationAsset pa ON pa.PublicationId = p.Id
                WHERE p.MepsLanguageId = ?
                ORDER BY p.Year DESC, p.IssueTagNumber DESC
                """,
                (meps_lang_id,),
            ).fetchall()

            entries: list[dict[str, Any]] = []
            seen_ids: set[int] = set()
            for r in pub_rows:
                pid = int(r["Id"])
                if pid in seen_ids:
                    continue
                seen_ids.add(pid)
                ptype = int(r["PublicationTypeId"] or 0)
                category = CATALOG_TYPE_TO_CATEGORY.get(ptype, "Books")
                title = (
                    r["IssueTitle"]
                    or r["ShortTitle"]
                    or r["Title"]
                    or r["KeySymbol"]
                    or "Untitled"
                )
                d_start, d_end = dated_map.get(pid, (None, None))
                cover_url = best_img[pid][1] if pid in best_img else None
                entries.append(
                    {
                        "catalog_pub_id": pid,
                        "langwritten": lang,
                        "meps_language_id": meps_lang_id,
                        "key_symbol": str(r["KeySymbol"] or r["Symbol"] or ""),
                        "symbol": str(r["Symbol"] or r["KeySymbol"] or ""),
                        "issue_tag": int(r["IssueTagNumber"] or 0),
                        "year": int(r["Year"] or 0),
                        "pub_type_id": ptype,
                        "category": category,
                        "title": title,
                        "short_title": r["ShortTitle"] or r["Title"] or title,
                        "issue_title": r["IssueTitle"] or "",
                        "cover_title": r["CoverTitle"] or "",
                        "cover_url": cover_url,
                        "size_bytes": int(r["AssetSize"] or 0),
                        "dated_start": d_start,
                        "dated_end": d_end,
                        "cataloged_on": str(r["CatalogedOn"] or ""),
                        "last_modified": str(r["LastModified"] or ""),
                    }
                )
        finally:
            conn.close()

        count = self.db.replace_catalog_entries(lang, entries, revision)
        return {
            "langwritten": lang,
            "revision": revision,
            "count": count,
            "updated_at": self.db.get_catalog_meta().get(f"updated_{lang}", ""),
            "from_cache": False,
        }

    def _enrich_catalog_items(self, items: list[dict[str, Any]], langwritten: str | None = None) -> list[dict[str, Any]]:
        lang = (langwritten or self.db.get_language()).upper()
        meps_id = self.db.get_meps_language_id(lang)
        local_pubs = [
            lp
            for lp in self.db.list_publications()
            if lp.get("meps_language_index") == meps_id or str(lp.get("language", "")).upper() == lang
        ]
        local_by_key_issue: dict[tuple[str, str], dict[str, Any]] = {}
        local_by_symbol: dict[str, dict[str, Any]] = {}
        for lp in local_pubs:
            issue_str = str(lp.get("issue_tag") or "0")
            if len(issue_str) == 6 and issue_str.isdigit():
                issue_str += "00"
            local_by_key_issue[(lp["undated_symbol"].lower(), issue_str)] = lp
            local_by_key_issue[(lp["symbol"].lower(), issue_str)] = lp
            if issue_str in ("0", ""):
                local_by_symbol[lp["symbol"].lower()] = lp
                local_by_symbol[lp["undated_symbol"].lower()] = lp

        enriched: list[dict[str, Any]] = []
        for it in items:
            issue_str = str(it["issue_tag"] or 0)
            matched = (
                local_by_key_issue.get((it["key_symbol"].lower(), issue_str))
                or local_by_key_issue.get((it["symbol"].lower(), issue_str))
                or (local_by_symbol.get(it["symbol"].lower()) if issue_str == "0" else None)
            )
            row = dict(it)
            row["category"] = normalize_category(row.get("category")) or row.get("category")
            row["downloaded"] = matched is not None
            row["local_pub_id"] = matched["id"] if matched else None
            row["cover_proxy_url"] = (
                matched["cover_url"]
                if matched and matched.get("cover_url")
                else self.proxied_thumb_url(it.get("cover_url"))
            )
            enriched.append(row)
        return enriched

    def get_latest_catalog_publications(self, limit: int = 10) -> dict[str, Any]:
        lang = self.db.get_language()
        sync_info = self.sync_catalog(force=False)
        raw = self.db.query_latest_catalog(langwritten=lang, limit=limit)
        items = self._enrich_catalog_items(raw)
        return {
            "langwritten": lang,
            "revision": sync_info["revision"],
            "count": len(items),
            "items": items,
        }

    def list_catalog(
        self,
        category: str | None = None,
        search: str | None = None,
        limit: int = 60,
        offset: int = 0,
    ) -> dict[str, Any]:
        lang = self.db.get_language()
        sync_info = self.sync_catalog(force=False)
        total, items = self.db.query_catalog(
            langwritten=lang,
            category=category,
            search=search,
            limit=limit,
            offset=offset,
        )
        enriched = self._enrich_catalog_items(items)
        return {
            "total": total,
            "limit": limit,
            "offset": offset,
            "revision": sync_info["revision"],
            "langwritten": lang,
            "items": enriched,
        }

    # ==================== 5. Bible Navigator & Reader (nwtsty / nwt) ====================
    def get_bible_status(self) -> dict[str, Any]:
        lang = self.db.get_language()
        bible_pub = self.db.find_bible_publication(langwritten=lang)
        if not bible_pub:
            return {
                "installed": False,
                "langwritten": lang,
                "lang_badge": get_lang_badge(lang),
                "publication": None,
                "research_guide_installed": self.db.find_research_guide(langwritten=lang) is not None,
                "books": [],
            }

        bible_lang = bible_pub.get("language") or lang
        raw_books = JwpubParser.get_bible_books(bible_pub["db_path"])
        books = []
        for b in raw_books:
            num = b["book_number"]
            ru_abbr, ru_full, testament, group = BIBLE_BOOKS_META.get(
                num, (str(num), b["chapter_title"], "hebrew" if num <= 39 else "greek", "historical")
            )
            en_abbr, en_full = BIBLE_BOOKS_EN.get(num, (str(num), b["chapter_title"]))
            native_name = b["chapter_title"] or b["display_title"] or en_full
            abbr = _make_book_abbr(num, native_name, bible_lang)
            books.append(
                {
                    **b,
                    "abbr": abbr,
                    "abbr_en": en_abbr,
                    "abbr_ru": ru_abbr,
                    "name": native_name,
                    "name_ru": ru_full,
                    "name_en": en_full,
                    "testament": testament,
                    "group": group,
                }
            )
        return {
            "installed": True,
            "langwritten": bible_lang,
            "lang_badge": get_lang_badge(bible_lang),
            "publication": bible_pub,
            "research_guide_installed": self.db.find_research_guide(langwritten=bible_lang) is not None,
            "books": books,
        }

    def get_bible_verse_study(
        self,
        book_num: int,
        chapter_num: int,
        verse_num: int,
        langwritten: str | None = None,
    ) -> dict[str, Any]:
        active_lang = self.db.get_language()
        req_lang = (langwritten or active_lang).strip() or active_lang
        bible_pub = self.db.find_bible_publication(langwritten=req_lang)
        if not bible_pub and req_lang.upper() != active_lang.upper():
            bible_pub = self.db.find_bible_publication(langwritten=active_lang)
        if not bible_pub:
            raise LookupError("Bible is not installed for the active language.")
        resolved_lang = bible_pub.get("language") or req_lang
        rsg_pub = self.db.find_research_guide(langwritten=resolved_lang)
        if not rsg_pub and resolved_lang.upper() != active_lang.upper():
            rsg_pub = self.db.find_research_guide(langwritten=active_lang)
        data = JwpubParser.get_bible_verse_study_data(
            bible_db_path=bible_pub["db_path"],
            book_num=book_num,
            chapter_num=chapter_num,
            verse_num=verse_num,
            bible_media_prefix=bible_pub["media_url_prefix"],
            rsg_db_path=rsg_pub["db_path"] if rsg_pub else None,
        )
        data["langwritten"] = resolved_lang
        data["lang_badge"] = get_lang_badge(resolved_lang)
        data["bible_title"] = bible_pub["title"]
        data["rsg_installed"] = rsg_pub is not None
        data["rsg_title"] = rsg_pub["title"] if rsg_pub else "Research Guide (rsg)"
        return data

    def get_bible_chapter(self, book_num: int, chapter_num: int) -> dict[str, Any]:
        lang = self.db.get_language()
        bible_pub = self.db.find_bible_publication(langwritten=lang)
        if not bible_pub:
            raise LookupError("Bible is not installed for the active language. Download nwtsty in the Bible tab.")
        bible_lang = bible_pub.get("language") or lang
        data = JwpubParser.get_bible_chapter(
            db_path=bible_pub["db_path"],
            book_num=book_num,
            chapter_num=chapter_num,
            media_url_prefix=bible_pub["media_url_prefix"],
        )
        ru_abbr, ru_full, testament, group = BIBLE_BOOKS_META.get(
            book_num, (str(book_num), data["chapter_title"], "hebrew", "historical")
        )
        en_abbr, en_full = BIBLE_BOOKS_EN.get(book_num, (str(book_num), data["chapter_title"]))
        native_name = data["chapter_title"] or data["book_title"] or en_full
        data["publication_id"] = bible_pub["id"]
        data["langwritten"] = bible_lang
        data["book_abbr"] = _make_book_abbr(book_num, native_name, bible_lang)
        data["book_name"] = native_name
        data["book_name_ru"] = ru_full
        data["book_name_en"] = en_full
        data["testament"] = testament
        data["group"] = group
        data["highlights"] = self.db.list_highlights(
            target_type="bible",
            publication_id=bible_pub["id"],
            book_num=book_num,
            chapter_num=chapter_num,
        )
        return data

    def get_bible_book_intro(self, book_num: int) -> dict[str, Any]:
        bible_pub = self.db.find_bible_publication(langwritten=self.db.get_language())
        if not bible_pub:
            raise LookupError("Bible is not installed.")
        books = JwpubParser.get_bible_books(bible_pub["db_path"])
        target = next((b for b in books if b["book_number"] == book_num), None)
        if not target:
            raise KeyError(f"Book #{book_num} not found")
        doc_id = target["intro_doc_id"] or target["outline_doc_id"] or target["book_doc_id"]
        if doc_id is None:
            raise LookupError("No introduction available for this book")
        doc = JwpubParser.get_document(
            db_path=bible_pub["db_path"],
            document_id=doc_id,
            media_url_prefix=bible_pub["media_url_prefix"],
        )
        doc["publication_id"] = bible_pub["id"]
        doc["book"] = book_num
        doc["book_title"] = target["display_title"]
        return doc

    # ==================== 6. Publication & Bible MP3 Audio Lookup ====================
    def _get_pub_mp3_tracks(
        self,
        pub_code: str,
        issue: str | int | None = None,
        booknum: int | None = None,
        track: int | None = None,
        langwritten: str | None = None,
    ) -> list[dict[str, Any]]:
        lang = (langwritten or self.db.get_language()).strip() or "E"
        issue_key = str(issue or "")
        cache_key = (lang, pub_code.lower(), issue_key, booknum if track is None else -track)
        now = time.monotonic()
        cached = self._pub_audio_cache.get(cache_key)
        if cached and (now - cached[0]) < 900:
            raw_tracks = cached[1]
        else:
            downloader = self.make_downloader()
            try:
                _payload, items = downloader.get_available_files(
                    pub=pub_code,
                    langwritten=lang,
                    issue=issue,
                    fileformat="MP3",
                    booknum=booknum,
                    track=track,
                )
            except Exception:
                items = []
            raw_tracks = [
                {
                    "guid": f"mp3_{lang}_{pub_code}_{issue_key}_{booknum or 0}_{it.track or idx}",
                    "title": it.title,
                    "track": it.track,
                    "docid": it.docid,
                    "duration": it.duration or 0,
                    "filesize": it.filesize or 0,
                    "url": it.url,
                }
                for idx, it in enumerate(items)
            ]
            self._pub_audio_cache[cache_key] = (now, raw_tracks)

        dl_audio = self.db.get_downloaded_audio_map()
        out = []
        for t in raw_tracks:
            row = dict(t)
            dl = dl_audio.get(row["guid"])
            row["downloaded"] = dl is not None
            row["local_url"] = dl["local_url"] if dl else None
            out.append(row)
        return out

    def get_bible_chapter_audio(self, book_num: int, chapter_num: int) -> dict[str, Any]:
        tracks = self._get_pub_mp3_tracks(pub_code="nwt", booknum=book_num)
        matched = next((t for t in tracks if t.get("track") == chapter_num), None)
        if not matched and 1 <= chapter_num <= len(tracks):
            matched = tracks[chapter_num - 1]
        return {
            "available": matched is not None,
            "track": matched,
            "all_tracks_count": len(tracks),
        }

    def get_song_audio(self, song_number: int, langwritten: str | None = None) -> dict[str, Any] | None:
        tracks = self._get_pub_mp3_tracks(pub_code="sjjm", track=song_number, langwritten=langwritten)
        if tracks:
            return tracks[0]
        # Fallback: query all sjjm tracks and pick track == song_number
        all_tracks = self._get_pub_mp3_tracks(pub_code="sjjm", langwritten=langwritten)
        return next((t for t in all_tracks if t.get("track") == song_number), None)

    def get_document_audio(self, pub_id: int, doc_id: int) -> dict[str, Any]:
        pub = self.db.get_publication(pub_id)
        if not pub:
            return {"available": False, "track": None}

        conn = sqlite3.connect(pub["db_path"])
        conn.row_factory = sqlite3.Row
        try:
            cols = {c[1] for c in conn.execute("PRAGMA table_info(Document)").fetchall()}
            sel_ch = "ChapterNumber" if "ChapterNumber" in cols else "NULL AS ChapterNumber"
            doc = conn.execute(
                f"SELECT DocumentId, MepsDocumentId, {sel_ch}, Title FROM Document WHERE DocumentId = ?",
                (doc_id,),
            ).fetchone()
        finally:
            conn.close()

        if not doc:
            return {"available": False, "track": None}

        pub_code = pub.get("undated_symbol") or pub.get("symbol") or ""
        issue = pub.get("issue_tag")
        if issue in ("0", "", None):
            issue = None

        # Songbook sjj uses sjjm MP3 tracks by ChapterNumber
        pub_lang = pub.get("language") or self.db.get_language()
        if pub_code.lower() == "sjj" and doc["ChapterNumber"]:
            song_track = self.get_song_audio(int(doc["ChapterNumber"]), langwritten=pub_lang)
            return {"available": song_track is not None, "track": song_track}

        tracks = self._get_pub_mp3_tracks(pub_code=pub_code, issue=issue, langwritten=pub_lang)
        if not tracks:
            return {"available": False, "track": None}

        meps_id = doc["MepsDocumentId"]
        matched = next((t for t in tracks if meps_id and t.get("docid") == meps_id), None)
        if not matched and doc["ChapterNumber"]:
            matched = next((t for t in tracks if t.get("track") == doc["ChapterNumber"]), None)
        return {
            "available": matched is not None,
            "track": matched,
            "all_tracks": tracks,
        }

    # ==================== 7. Universal jwpub:// Link Resolver ====================
    def _lookup_catalog_by_meps_doc_id(
        self,
        meps_doc_id: int,
        langwritten: str | None = None,
    ) -> dict[str, Any] | None:
        cat_db = self.cache_dir / "catalog.db"
        if not cat_db.is_file():
            return None
        meps_lang_id = self.db.get_meps_language_id(langwritten or self.db.get_language())
        conn = sqlite3.connect(cat_db)
        conn.row_factory = sqlite3.Row
        try:
            if not self._catalog_doc_indexed:
                conn.execute(
                    "CREATE INDEX IF NOT EXISTS idx_pubdoc_docid ON PublicationDocument(DocumentId)"
                )
                conn.commit()
                self._catalog_doc_indexed = True
            row = conn.execute(
                """
                SELECT p.Id, p.KeySymbol, p.Symbol, p.IssueTagNumber, p.Year,
                       p.Title, p.ShortTitle, p.IssueTitle
                FROM PublicationDocument pd
                JOIN Publication p ON p.Id = pd.PublicationId
                WHERE pd.DocumentId = ? AND p.MepsLanguageId = ?
                ORDER BY p.Year DESC, p.IssueTagNumber DESC
                LIMIT 1
                """,
                (meps_doc_id, meps_lang_id),
            ).fetchone()
            return dict(row) if row else None
        finally:
            conn.close()

    def _find_local_doc_by_meps_id(
        self,
        meps_doc_id: int,
        current_pub_id: int | None = None,
        langwritten: str | None = None,
    ) -> tuple[dict[str, Any], dict[str, Any]] | None:
        pubs = self.db.list_publications()
        target_meps_lang = self.db.get_meps_language_id(langwritten) if langwritten else None
        # Prefer current pub, then matching language pubs, then any pub
        pubs.sort(
            key=lambda p: (
                0 if (current_pub_id is not None and p["id"] == current_pub_id) else 1,
                0 if (target_meps_lang is not None and p.get("meps_language_index") == target_meps_lang) else 1,
            )
        )
        for p in pubs:
            if target_meps_lang is not None and p.get("meps_language_index") != target_meps_lang and p["id"] != current_pub_id:
                continue
            db_file = Path(p["db_path"])
            if not db_file.is_file():
                continue
            try:
                doc = JwpubParser.find_document_by_meps_id(
                    db_file, meps_doc_id, media_url_prefix=p["media_url_prefix"]
                )
                if doc:
                    return (p, doc)
            except Exception:
                continue
        return None

    def resolve_article_video(
        self,
        href: str = "",
        data_video: str = "",
    ) -> dict[str, Any] | None:
        """
        Resolve an in-article video link (data-video="webpubvid://?pub=...&track=...",
        href="https://www.jw.org/finder?lank=pub-..._VIDEO", or jwpub://v/...) into
        a playable video object with MP4 qualities for our built-in HTML5 player.
        """
        lang = self.db.get_language()
        lank: str | None = None
        pub: str | None = None
        track: int | None = None
        docid: int | None = None
        issue: str | None = None

        # Parse query params from both href and data_video
        for raw in (href, data_video):
            if not raw:
                continue
            parsed = urlparse(raw)
            qs = parse_qs(parsed.query)
            if not lank and qs.get("lank"):
                lank = qs["lank"][0]
            if not pub and qs.get("pub"):
                pub = qs["pub"][0]
            if track is None and qs.get("track") and qs["track"][0].isdigit():
                track = int(qs["track"][0])
            if docid is None and qs.get("docid") and qs["docid"][0].isdigit():
                docid = int(qs["docid"][0])
            if not issue and qs.get("issue"):
                issue = qs["issue"][0]
            if qs.get("langwritten"):
                lang = qs["langwritten"][0] or lang
            elif qs.get("wtlocale"):
                lang = qs["wtlocale"][0] or lang

            # Also support jwpub://v/<lank> or jwpub://v/<lang>/<lank>
            if raw.lower().startswith("jwpub://v/"):
                tail = raw[len("jwpub://v/"):].strip("/")
                parts = [p for p in tail.split("/") if p]
                if len(parts) == 1 and not lank:
                    lank = parts[0]
                elif len(parts) >= 2 and not lank:
                    lank = parts[-1]

        downloader = self.make_downloader()
        video_obj: dict[str, Any] | None = None

        # 1) Prefer Mediator v1 media-items API when `lank` is known (gives rich title, thumb, description & all MP4s)
        if lank:
            try:
                video_obj = downloader.get_mediator_media_item(lank=lank, lang=lang)
            except Exception:
                video_obj = None

        # 2) Fallback: GETPUBMEDIALINKS MP4 by pub+track(+issue) or docid
        if not video_obj and (pub or docid is not None):
            try:
                payload, items = downloader.get_available_files(
                    pub=pub,
                    langwritten=lang,
                    issue=issue,
                    fileformat="MP4",
                    track=track,
                    docid=docid,
                )
                if items:
                    def _q_rank(lbl: str) -> int:
                        d = "".join(c for c in str(lbl) if c.isdigit())
                        return int(d) if d else 0

                    files_out = sorted(
                        [
                            {
                                "label": it.label or "MP4",
                                "url": it.url,
                                "filesize": int(it.filesize or 0),
                                "mimetype": it.mimetype or "video/mp4",
                            }
                            for it in items
                        ],
                        key=lambda x: _q_rank(x["label"]),
                        reverse=True,
                    )
                    dur_sec = int(items[0].duration or 0)
                    dur_fmt = f"{dur_sec // 60}:{dur_sec % 60:02d}" if dur_sec > 0 else ""
                    guid = lank or f"vid_{lang}_{pub or docid}_{issue or 0}_{track or 0}"
                    video_obj = {
                        "guid": guid,
                        "natural_key": guid,
                        "media_type": "video",
                        "title": items[0].title or payload.get("pubName") or "Видео",
                        "description": "",
                        "duration": dur_sec,
                        "duration_formatted": dur_fmt,
                        "first_published": "",
                        "thumbnail_url": None,
                        "files": files_out,
                    }
            except Exception:
                video_obj = None

        if not video_obj:
            return None

        dl_videos = self.db.get_downloaded_videos_map()
        dl_audio = self.db.get_downloaded_audio_map()
        return self._enrich_media_item(video_obj, dl_videos, dl_audio)

    def resolve_jwpub_link(
        self,
        href: str,
        current_pub_id: int | None = None,
        data_video: str = "",
    ) -> dict[str, Any]:
        href = (href or "").strip()
        data_video = (data_video or "").strip()
        active_lang = self.db.get_language()
        pub_lang = active_lang
        if current_pub_id is not None:
            cur_pub = self.db.get_publication(current_pub_id)
            if cur_pub and cur_pub.get("language"):
                pub_lang = str(cur_pub["language"]).strip() or active_lang

        # 0) Video link inside article (data-video="webpubvid://...", jwpub://v/..., or finder lank=...VIDEO)
        is_video_link = (
            bool(data_video)
            or href.lower().startswith("jwpub://v/")
            or href.lower().startswith("webpubvid://")
            or ("jw.org/finder" in href.lower() and "lank=" in href.lower() and "_video" in href.lower())
        )
        if is_video_link:
            video = self.resolve_article_video(href=href, data_video=data_video)
            if video:
                return {"kind": "video", "installed": True, "href": href, "data_video": data_video, "video": video}
            return {
                "kind": "unknown",
                "installed": False,
                "href": href,
                "data_video": data_video,
                "message": "Could not resolve MP4 video stream via jw.org API.",
            }

        # 0b) jw.org/finder publication link (e.g. https://www.jw.org/finder?prefer=content&wtlocale=E&pub=ijwwd)
        if "jw.org/finder" in href.lower():
            parsed = urlparse(href)
            qs = parse_qs(parsed.query)
            f_pub = (qs.get("pub") or [None])[0]
            f_docid = (qs.get("docid") or [None])[0]
            f_issue = (qs.get("issue") or [None])[0]
            f_lang = (qs.get("wtlocale") or qs.get("langwritten") or [pub_lang])[0] or pub_lang
            if f_docid and f_docid.isdigit():
                href = f"jwpub://p/{f_lang}:{f_docid}/"
            elif f_pub:
                local_p = self.db.find_local_publication(
                    key_symbol=f_pub, issue_tag=f_issue, symbol=f_pub, langwritten=f_lang
                )
                if local_p:
                    toc = JwpubParser.get_toc(local_p["db_path"])
                    doc_id = toc.get("default_doc_id")
                    if doc_id is not None:
                        doc = JwpubParser.get_document(local_p["db_path"], doc_id, local_p["media_url_prefix"])
                        return {
                            "kind": "publication",
                            "installed": True,
                            "is_same_publication": local_p["id"] == current_pub_id,
                            "href": href,
                            "langwritten": local_p.get("language") or f_lang,
                            "pub_id": local_p["id"],
                            "pub_title": local_p["title"],
                            "document_id": doc["document_id"],
                            "title": doc["title"],
                            "html": doc["html"],
                        }
                cat_entry = self.db.find_catalog_entry(
                    f_lang, f_pub, int(f_issue + "00") if f_issue and len(f_issue) == 6 else 0
                )
                if cat_entry:
                    return {
                        "kind": "publication",
                        "installed": False,
                        "href": href,
                        "langwritten": f_lang,
                        "key_symbol": cat_entry["key_symbol"] or f_pub,
                        "issue_tag": cat_entry["issue_tag"] or 0,
                        "title": cat_entry["title"],
                        "year": cat_entry["year"],
                        "cover_proxy_url": self.proxied_thumb_url(cat_entry.get("cover_url")),
                    }

        # 1) Bible verse or range: jwpub://b/NWTR/19:23:1-19:23:4 (mapped strictly by BookNumber 1..66)
        bm = _BIBLE_HREF_RE.match(href)
        if bm:
            version, b1_s, c1_s, v1_s, b2_s, c2_s, v2_s = bm.groups()
            b1, c1 = int(b1_s), int(c1_s)
            v1 = int(v1_s) if v1_s else None
            b2 = int(b2_s) if b2_s else b1
            c2 = int(c2_s) if c2_s else c1
            v2 = int(v2_s) if v2_s else v1

            # Prefer the open publication's language Bible, falling back to active app language
            bible_pub = self.db.find_bible_publication(langwritten=pub_lang)
            if not bible_pub and pub_lang.upper() != active_lang.upper():
                bible_pub = self.db.find_bible_publication(langwritten=active_lang)

            def _fallback_bname(num: int, target_l: str) -> str:
                if target_l.upper() in ("U", "K"):
                    return BIBLE_BOOKS_META.get(num, (str(num), f"Книга {num}", "hebrew", "historical"))[1]
                return BIBLE_BOOKS_EN.get(num, (str(num), f"Book {num}"))[1]

            def _format_ref(name1: str, name2: str) -> str:
                if v1 is None:
                    return f"{name1} {c1}"
                if b1 == b2 and c1 == c2 and (v2 is None or v1 == v2):
                    return f"{name1} {c1}:{v1}"
                if b1 == b2 and c1 == c2:
                    return f"{name1} {c1}:{v1}–{v2}"
                if b1 == b2:
                    return f"{name1} {c1}:{v1}–{c2}:{v2 or ''}"
                return f"{name1} {c1}:{v1} — {name2} {c2}:{v2 or ''}"

            if not bible_pub:
                ref_label = _format_ref(_fallback_bname(b1, pub_lang), _fallback_bname(b2, pub_lang))
                return {
                    "kind": "bible",
                    "installed": False,
                    "href": href,
                    "langwritten": pub_lang,
                    "version": version,
                    "book": b1,
                    "chapter": c1,
                    "verse_start": v1,
                    "verse_end": v2,
                    "reference": ref_label,
                    "download_symbol": "nwtsty",
                }

            resolved_lang = bible_pub.get("language") or pub_lang
            all_verses: list[dict[str, Any]] = []
            book1_name = ""
            if b1 == b2 and c1 == c2:
                res = JwpubParser.get_bible_verses(bible_pub["db_path"], b1, c1, v1, v2)
                book1_name = res.get("book_title") or ""
                all_verses.extend(res["verses"])
            elif b1 == b2 and c2 > c1 and (c2 - c1) <= 3:
                for ch_num in range(c1, c2 + 1):
                    lo = v1 if ch_num == c1 else 1
                    hi = v2 if ch_num == c2 else 999
                    res = JwpubParser.get_bible_verses(bible_pub["db_path"], b1, ch_num, lo, hi)
                    if not book1_name:
                        book1_name = res.get("book_title") or ""
                    all_verses.extend(res["verses"])
            else:
                res = JwpubParser.get_bible_verses(bible_pub["db_path"], b1, c1, v1, v1 if v1 else None)
                book1_name = res.get("book_title") or ""
                all_verses.extend(res["verses"])

            # Look up book2 name directly from BibleBook if cross-book range
            book2_name = book1_name
            if b2 != b1:
                books_list = JwpubParser.get_bible_books(bible_pub["db_path"])
                b2_row = next((x for x in books_list if x["book_number"] == b2), None)
                book2_name = (
                    (b2_row["chapter_title"] or b2_row["display_title"])
                    if b2_row
                    else _fallback_bname(b2, resolved_lang)
                )
            if not book1_name:
                book1_name = _fallback_bname(b1, resolved_lang)

            ref_label = _format_ref(book1_name, book2_name)

            # Attach Research Guide (rsg) verse entries in the same language (with fallback to active language)
            rsg_pub = self.db.find_research_guide(langwritten=resolved_lang)
            if not rsg_pub and resolved_lang.upper() != active_lang.upper():
                rsg_pub = self.db.find_research_guide(langwritten=active_lang)
            rsg_verse_entries: list[dict[str, Any]] = []
            study_notes_count = 0
            if v1 is not None:
                try:
                    study = JwpubParser.get_bible_verse_study_data(
                        bible_db_path=bible_pub["db_path"],
                        book_num=b1,
                        chapter_num=c1,
                        verse_num=v1,
                        bible_media_prefix=bible_pub["media_url_prefix"],
                        rsg_db_path=rsg_pub["db_path"] if rsg_pub else None,
                    )
                    rsg_verse_entries = study.get("rsg_verse_entries") or []
                    study_notes_count = len(study.get("study_notes") or [])
                except Exception:
                    pass

            return {
                "kind": "bible",
                "installed": True,
                "href": href,
                "langwritten": resolved_lang,
                "lang_badge": get_lang_badge(resolved_lang),
                "version": version,
                "bible_pub_id": bible_pub["id"],
                "bible_title": bible_pub["title"],
                "book": b1,
                "chapter": c1,
                "verse_start": v1,
                "verse_end": v2,
                "book_name": book1_name,
                "reference": ref_label,
                "verses": all_verses,
                "rsg_installed": rsg_pub is not None,
                "rsg_title": rsg_pub["title"] if rsg_pub else "Research Guide (rsg)",
                "rsg_verse_entries": rsg_verse_entries,
                "study_notes_count": study_notes_count,
            }

        # 2) Publication or Song link: jwpub://p/E:<docId>[/<p1>-<p2>]
        pm = _PUB_HREF_RE.match(href)
        if pm:
            lang_part, id1_s, id2_s, p1_s, p2_s = pm.groups()
            target_lang = (lang_part or pub_lang).upper()
            meps_doc_id = int(id2_s) if id2_s else int(id1_s)
            para_start = int(p1_s) if p1_s else None
            para_end = int(p2_s) if p2_s else para_start

            cat_pub = self._lookup_catalog_by_meps_doc_id(meps_doc_id, langwritten=target_lang)
            is_song = (
                (cat_pub and str(cat_pub.get("KeySymbol", "")).lower() in ("sjj", "sjjm"))
                or (1102016801 <= meps_doc_id <= 1102017100)
            )

            if is_song:
                sjj_pub = self.db.find_local_publication(key_symbol="sjj", symbol="sjj", langwritten=target_lang)
                song_doc = None
                song_num = meps_doc_id - 1102016800 if 1102016801 <= meps_doc_id <= 1102017100 else None
                if sjj_pub:
                    song_doc = JwpubParser.find_document_by_meps_id(
                        sjj_pub["db_path"], meps_doc_id, media_url_prefix=sjj_pub["media_url_prefix"]
                    )
                    if song_doc and song_doc.get("chapter_number"):
                        song_num = int(song_doc["chapter_number"])
                audio_track = self.get_song_audio(song_num, langwritten=target_lang) if song_num else None
                return {
                    "kind": "song",
                    "installed": sjj_pub is not None and song_doc is not None,
                    "href": href,
                    "langwritten": target_lang,
                    "song_number": song_num,
                    "download_symbol": "sjj",
                    "pub_id": sjj_pub["id"] if sjj_pub else None,
                    "pub_title": sjj_pub["title"] if sjj_pub else "“Sing Out Joyfully” to Jehovah (sjj)",
                    "document_id": song_doc["document_id"] if song_doc else None,
                    "title": song_doc["title"] if song_doc else f"Song {song_num or ''}".strip(),
                    "html": song_doc["html"] if song_doc else "",
                    "audio": audio_track,
                }

            # Check local installed publications for this MepsDocumentId (prefer current pub & matching lang)
            local_match = self._find_local_doc_by_meps_id(
                meps_doc_id, current_pub_id=current_pub_id, langwritten=target_lang
            )
            if local_match:
                pub_rec, doc = local_match
                return {
                    "kind": "publication",
                    "installed": True,
                    "is_same_publication": pub_rec["id"] == current_pub_id,
                    "href": href,
                    "langwritten": target_lang,
                    "meps_doc_id": meps_doc_id,
                    "pub_id": pub_rec["id"],
                    "pub_title": pub_rec["title"],
                    "document_id": doc["document_id"],
                    "title": doc["title"],
                    "html": doc["html"],
                    "para_start": para_start,
                    "para_end": para_end,
                }

            # Not installed locally -> return catalog metadata + cover URL for 1-click download & open!
            if cat_pub:
                key_sym = cat_pub["KeySymbol"] or cat_pub["Symbol"]
                issue_tag = int(cat_pub["IssueTagNumber"] or 0)
                cached_entry = self.db.find_catalog_entry(target_lang, key_sym, issue_tag)
                cover_proxy = (
                    self.proxied_thumb_url(cached_entry.get("cover_url"))
                    if cached_entry and cached_entry.get("cover_url")
                    else None
                )
                return {
                    "kind": "publication",
                    "installed": False,
                    "href": href,
                    "langwritten": target_lang,
                    "meps_doc_id": meps_doc_id,
                    "key_symbol": key_sym,
                    "issue_tag": issue_tag,
                    "title": cat_pub["IssueTitle"] or cat_pub["ShortTitle"] or cat_pub["Title"],
                    "year": cat_pub["Year"],
                    "cover_proxy_url": cover_proxy,
                    "para_start": para_start,
                    "para_end": para_end,
                }

            return {
                "kind": "unknown",
                "installed": False,
                "href": href,
                "data_video": data_video,
                "meps_doc_id": meps_doc_id,
                "message": "Публикация по этой ссылке не найдена локально или в каталоге.",
            }

        return {
            "kind": "unknown",
            "installed": False,
            "href": href,
            "data_video": data_video,
            "message": "Неподдерживаемый или внешний формат ссылки.",
        }
