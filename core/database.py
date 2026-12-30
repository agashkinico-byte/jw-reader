"""
core/database.py — SQLite index database (`library_index.db`) and JWPUB importer for JW Reader.
Tracks imported publications, online catalog cache, downloaded videos, audio tracks,
bookmarks, notes, and user settings (theme, font size, language, proxy).
"""

from __future__ import annotations

import json
import shutil
import sqlite3
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Iterator

from core.parser import JwpubParser
from core.paths import DATA_DIR, DB_PATH

LIBRARY_ROOT = DATA_DIR
DEFAULT_DB_PATH = DB_PATH

DEFAULT_SETTINGS: dict[str, str] = {
    "theme": "light",
    "font_size": "18",
    "ui_lang": "en",
    "langwritten": "E",
    "sync_ui_with_pub_lang": "true",
    "proxy_enabled": "false",
    "proxy_url": "",
}

# Verified JW MEPS Language IDs from official catalog.db v4
SUPPORTED_LANGUAGES: list[dict[str, Any]] = [
    {"code": "E", "meps_id": 0, "name": "English", "vernacular": "English", "ui_lang": "en"},
    {"code": "U", "meps_id": 207, "name": "Russian", "vernacular": "Русский", "ui_lang": "ru"},
    {"code": "S", "meps_id": 1, "name": "Spanish", "vernacular": "Español", "ui_lang": "es"},
    {"code": "X", "meps_id": 2, "name": "German", "vernacular": "Deutsch", "ui_lang": "de"},
    {"code": "F", "meps_id": 3, "name": "French", "vernacular": "Français", "ui_lang": "fr"},
    {"code": "I", "meps_id": 4, "name": "Italian", "vernacular": "Italiano", "ui_lang": "en"},
    {"code": "T", "meps_id": 5, "name": "Portuguese (Brazil)", "vernacular": "Português", "ui_lang": "en"},
    {"code": "O", "meps_id": 6, "name": "Dutch", "vernacular": "Nederlands", "ui_lang": "en"},
    {"code": "P", "meps_id": 198, "name": "Polish", "vernacular": "Polski", "ui_lang": "en"},
    {"code": "K", "meps_id": 253, "name": "Ukrainian", "vernacular": "Українська", "ui_lang": "ru"},
    {"code": "J", "meps_id": 7, "name": "Japanese", "vernacular": "日本語", "ui_lang": "en"},
    {"code": "KO", "meps_id": 129, "name": "Korean", "vernacular": "한국어", "ui_lang": "en"},
    {"code": "CHS", "meps_id": 279, "name": "Chinese (Simplified)", "vernacular": "中文（简体）", "ui_lang": "en"},
    {"code": "Z", "meps_id": 230, "name": "Swedish", "vernacular": "Svenska", "ui_lang": "en"},
    {"code": "FI", "meps_id": 67, "name": "Finnish", "vernacular": "Suomi", "ui_lang": "en"},
    {"code": "D", "meps_id": 54, "name": "Danish", "vernacular": "Dansk", "ui_lang": "en"},
    {"code": "N", "meps_id": 184, "name": "Norwegian", "vernacular": "Norsk", "ui_lang": "en"},
    {"code": "TG", "meps_id": 231, "name": "Tagalog", "vernacular": "Tagalog", "ui_lang": "en"},
]

MEPS_LANGUAGE_BY_CODE: dict[str, int] = {
    item["code"].upper(): int(item["meps_id"]) for item in SUPPORTED_LANGUAGES
}
CODE_BY_MEPS_LANGUAGE: dict[int, str] = {
    int(item["meps_id"]): item["code"] for item in SUPPORTED_LANGUAGES
}

LANG_BADGE_MAP: dict[str, str] = {
    "E": "EN",
    "U": "RU",
    "S": "ES",
    "X": "DE",
    "F": "FR",
    "I": "IT",
    "T": "PT",
    "O": "NL",
    "P": "PL",
    "K": "UK",
    "J": "JA",
    "KO": "KO",
    "CHS": "ZH",
    "Z": "SV",
    "FI": "FI",
    "D": "DA",
    "N": "NO",
    "TG": "TL",
}


def get_lang_badge(code: str | None) -> str:
    c = (code or "E").strip().upper()
    return LANG_BADGE_MAP.get(c, c or "EN")

CATEGORY_ALIASES: dict[str, str] = {
    "все": "All",
    "all": "All",
    "библия": "Bibles",
    "библии": "Bibles",
    "bibles": "Bibles",
    "bible": "Bibles",
    "книга": "Books",
    "книги": "Books",
    "books": "Books",
    "book": "Books",
    "брошюра": "Brochures",
    "брошюры": "Brochures",
    "brochures": "Brochures",
    "brochure": "Brochures",
    "журнал": "Magazines",
    "журналы": "Magazines",
    "magazines": "Magazines",
    "magazine": "Magazines",
    "встречи": "Workbooks",
    "рабочие тетради": "Workbooks",
    "workbooks": "Workbooks",
    "workbook": "Workbooks",
    "справочник": "Reference",
    "справочники": "Reference",
    "reference": "Reference",
    "указания": "Guidelines",
    "guidelines": "Guidelines",
}


def normalize_category(cat: str | None) -> str | None:
    if not cat:
        return None
    return CATEGORY_ALIASES.get(cat.strip().lower(), cat.strip())


def classify_publication_category(
    manifest: dict[str, Any],
    pub_row: dict[str, Any],
) -> tuple[str, bool]:
    pub_manifest = manifest.get("publication") or {}
    categories = [str(c).lower() for c in (pub_manifest.get("categories") or [])]
    attributes = [str(a).lower() for a in (pub_manifest.get("attributes") or [])]
    issue_attrs = [str(a).lower() for a in (pub_manifest.get("issueAttributes") or [])]
    all_attrs = set(attributes + issue_attrs)

    cat_sym = str(pub_row.get("PublicationCategorySymbol") or "").lower()
    pub_type = str(pub_row.get("PublicationType") or pub_manifest.get("publicationType") or "").lower()
    undated = str(pub_row.get("UndatedSymbol") or pub_manifest.get("undatedSymbol") or "").lower()

    if cat_sym == "bi" or "bi" in categories or "bible" in pub_type or undated in ("nwt", "nwtsty", "bi12", "rbi8"):
        return ("Библия", False)

    if cat_sym == "mwb" or "mwb" in categories or undated == "mwb" or "meeting" in pub_type:
        return ("Встречи", True)

    if cat_sym in ("w", "wp", "g") or any(c in ("w", "wp", "g") for c in categories) or "watchtower" in pub_type or "awake" in pub_type:
        is_study_w = (undated == "w" or "w" in categories) and (
            "study" in all_attrs or "для изучения" in str(pub_row.get("Title", "")).lower()
        )
        return ("Журнал", is_study_w)

    if cat_sym in ("brch", "bklt", "es") or any(c in ("brch", "bklt", "es") for c in categories) or "brochure" in pub_type or undated.startswith("es"):
        return ("Брошюра", False)

    if cat_sym in ("it", "dx", "gloss", "rs", "web") or "insight" in pub_type or "index" in pub_type or "glossary" in pub_type:
        return ("Справочник", False)

    return ("Книга", False)


class LibraryDatabase:
    """Manages local library catalog (`library_index.db`), catalog cache, and JWPUB imports."""

    def __init__(
        self,
        db_path: Path | str = DEFAULT_DB_PATH,
        library_root: Path | str = LIBRARY_ROOT,
    ) -> None:
        self.library_root = Path(library_root).resolve()
        self.library_root.mkdir(parents=True, exist_ok=True)
        self.db_path = Path(db_path).resolve()
        self.db_path.parent.mkdir(parents=True, exist_ok=True)
        self.parser = JwpubParser(library_root=self.library_root)
        self._init_schema()

    @contextmanager
    def connect(self) -> Iterator[sqlite3.Connection]:
        conn = sqlite3.connect(self.db_path)
        conn.row_factory = sqlite3.Row
        conn.execute("PRAGMA foreign_keys = ON;")
        try:
            yield conn
            conn.commit()
        finally:
            conn.close()

    def _init_schema(self) -> None:
        with self.connect() as conn:
            conn.executescript(
                """
                CREATE TABLE IF NOT EXISTS publications (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    symbol TEXT NOT NULL,
                    undated_symbol TEXT NOT NULL DEFAULT '',
                    issue_tag TEXT NOT NULL DEFAULT '0',
                    issue_number INTEGER NOT NULL DEFAULT 0,
                    language TEXT NOT NULL DEFAULT 'U',
                    meps_language_index INTEGER,
                    title TEXT NOT NULL,
                    short_title TEXT,
                    cover_title TEXT,
                    category TEXT NOT NULL DEFAULT 'Книга',
                    publication_type TEXT,
                    is_meeting_pub INTEGER NOT NULL DEFAULT 0,
                    year INTEGER NOT NULL DEFAULT 0,
                    folder_name TEXT NOT NULL,
                    extracted_dir TEXT NOT NULL,
                    db_path TEXT NOT NULL,
                    cover_path TEXT,
                    source_jwpub TEXT,
                    schema_version INTEGER,
                    imported_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    UNIQUE(symbol, issue_tag, meps_language_index)
                );

                CREATE TABLE IF NOT EXISTS catalog_meta (
                    key TEXT PRIMARY KEY,
                    value TEXT NOT NULL
                );

                CREATE TABLE IF NOT EXISTS catalog_cache (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    catalog_pub_id INTEGER NOT NULL,
                    langwritten TEXT NOT NULL,
                    meps_language_id INTEGER NOT NULL,
                    key_symbol TEXT NOT NULL,
                    symbol TEXT NOT NULL,
                    issue_tag INTEGER NOT NULL DEFAULT 0,
                    year INTEGER NOT NULL DEFAULT 0,
                    pub_type_id INTEGER NOT NULL DEFAULT 0,
                    category TEXT NOT NULL,
                    title TEXT NOT NULL,
                    short_title TEXT,
                    issue_title TEXT,
                    cover_title TEXT,
                    cover_url TEXT,
                    size_bytes INTEGER DEFAULT 0,
                    dated_start TEXT,
                    dated_end TEXT,
                    cataloged_on TEXT DEFAULT '',
                    last_modified TEXT DEFAULT '',
                    UNIQUE(langwritten, catalog_pub_id)
                );

                CREATE INDEX IF NOT EXISTS idx_catalog_lang_cat
                    ON catalog_cache(langwritten, category, year DESC, issue_tag DESC);

                CREATE TABLE IF NOT EXISTS downloaded_videos (
                    guid TEXT PRIMARY KEY,
                    title TEXT NOT NULL,
                    quality TEXT NOT NULL,
                    duration_formatted TEXT DEFAULT '',
                    thumbnail_url TEXT DEFAULT '',
                    local_path TEXT NOT NULL,
                    filesize INTEGER DEFAULT 0,
                    langwritten TEXT NOT NULL DEFAULT 'E',
                    downloaded_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
                );

                CREATE TABLE IF NOT EXISTS downloaded_audio (
                    guid TEXT PRIMARY KEY,
                    title TEXT NOT NULL,
                    album_title TEXT DEFAULT '',
                    duration_formatted TEXT DEFAULT '',
                    thumbnail_url TEXT DEFAULT '',
                    local_path TEXT NOT NULL,
                    filesize INTEGER DEFAULT 0,
                    langwritten TEXT NOT NULL DEFAULT 'E',
                    downloaded_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
                );

                CREATE TABLE IF NOT EXISTS audio_tracks (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    publication_id INTEGER NOT NULL,
                    track_number INTEGER NOT NULL,
                    document_id INTEGER,
                    title TEXT,
                    duration_seconds REAL,
                    remote_url TEXT,
                    local_path TEXT,
                    FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE CASCADE,
                    UNIQUE(publication_id, track_number)
                );

                CREATE TABLE IF NOT EXISTS bookmarks (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    publication_id INTEGER NOT NULL,
                    document_id INTEGER NOT NULL,
                    paragraph_id INTEGER,
                    title TEXT NOT NULL,
                    snippet TEXT,
                    slot INTEGER,
                    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE CASCADE
                );

                CREATE TABLE IF NOT EXISTS notes (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    publication_id INTEGER,
                    document_id INTEGER,
                    paragraph_id INTEGER,
                    title TEXT NOT NULL DEFAULT '',
                    content TEXT NOT NULL,
                    color TEXT DEFAULT 'yellow',
                    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE SET NULL
                );

                CREATE TABLE IF NOT EXISTS highlights (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    target_type TEXT NOT NULL DEFAULT 'document',
                    publication_id INTEGER,
                    document_id INTEGER,
                    book_num INTEGER,
                    chapter_num INTEGER,
                    paragraph_id TEXT DEFAULT '',
                    selected_text TEXT NOT NULL,
                    color TEXT NOT NULL DEFAULT 'yellow',
                    note TEXT NOT NULL DEFAULT '',
                    tags TEXT NOT NULL DEFAULT '[]',
                    saved_to_study INTEGER NOT NULL DEFAULT 1,
                    source_title TEXT NOT NULL DEFAULT '',
                    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
                );

                CREATE INDEX IF NOT EXISTS idx_highlights_target
                    ON highlights(target_type, publication_id, document_id, book_num, chapter_num);

                CREATE TABLE IF NOT EXISTS study_answers (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    publication_id INTEGER NOT NULL,
                    document_id INTEGER NOT NULL,
                    field_id TEXT NOT NULL,
                    answer_text TEXT NOT NULL DEFAULT '',
                    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                    UNIQUE(publication_id, document_id, field_id)
                );

                CREATE TABLE IF NOT EXISTS settings (
                    key TEXT PRIMARY KEY,
                    value TEXT NOT NULL
                );
                """
            )
            for key, value in DEFAULT_SETTINGS.items():
                conn.execute(
                    "INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)",
                    (key, value),
                )
            # Safe schema migrations for existing databases
            dv_cols = {c["name"] for c in conn.execute("PRAGMA table_info(downloaded_videos)").fetchall()}
            if "duration_formatted" not in dv_cols:
                conn.execute("ALTER TABLE downloaded_videos ADD COLUMN duration_formatted TEXT DEFAULT ''")
            if "thumbnail_url" not in dv_cols:
                conn.execute("ALTER TABLE downloaded_videos ADD COLUMN thumbnail_url TEXT DEFAULT ''")
            if "langwritten" not in dv_cols:
                conn.execute("ALTER TABLE downloaded_videos ADD COLUMN langwritten TEXT NOT NULL DEFAULT 'E'")

            da_cols = {c["name"] for c in conn.execute("PRAGMA table_info(downloaded_audio)").fetchall()}
            if "langwritten" not in da_cols:
                conn.execute("ALTER TABLE downloaded_audio ADD COLUMN langwritten TEXT NOT NULL DEFAULT 'E'")

            cc_cols = {c["name"] for c in conn.execute("PRAGMA table_info(catalog_cache)").fetchall()}
            if "cataloged_on" not in cc_cols:
                conn.execute("ALTER TABLE catalog_cache ADD COLUMN cataloged_on TEXT DEFAULT ''")
            if "last_modified" not in cc_cols:
                conn.execute("ALTER TABLE catalog_cache ADD COLUMN last_modified TEXT DEFAULT ''")

            hl_cols = {c["name"] for c in conn.execute("PRAGMA table_info(highlights)").fetchall()}
            if "tags" not in hl_cols:
                conn.execute("ALTER TABLE highlights ADD COLUMN tags TEXT NOT NULL DEFAULT '[]'")
            if "saved_to_study" not in hl_cols:
                conn.execute("ALTER TABLE highlights ADD COLUMN saved_to_study INTEGER NOT NULL DEFAULT 1")
            if "source_title" not in hl_cols:
                conn.execute("ALTER TABLE highlights ADD COLUMN source_title TEXT NOT NULL DEFAULT ''")

    # --- Settings ---
    def get_settings(self) -> dict[str, str]:
        with self.connect() as conn:
            rows = conn.execute("SELECT key, value FROM settings").fetchall()
            result = dict(DEFAULT_SETTINGS)
            for row in rows:
                result[row["key"]] = row["value"]
            return result

    def set_setting(self, key: str, value: str) -> None:
        with self.connect() as conn:
            conn.execute(
                "INSERT INTO settings (key, value) VALUES (?, ?) "
                "ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                (key, value),
            )

    def get_proxy_url(self) -> str | None:
        settings = self.get_settings()
        if settings.get("proxy_enabled", "false").lower() == "true":
            proxy = settings.get("proxy_url", "").strip()
            return proxy or None
        return None

    def get_language(self) -> str:
        return (self.get_settings().get("langwritten") or "E").strip() or "E"

    def get_ui_language(self) -> str:
        return (self.get_settings().get("ui_lang") or "en").strip().lower() or "en"

    def get_meps_language_id(self, langwritten: str | None = None) -> int:
        code = (langwritten or self.get_language()).upper()
        return MEPS_LANGUAGE_BY_CODE.get(code, 0)

    # --- JWPUB Import ---
    def import_jwpub(self, jwpub_path: Path | str) -> dict[str, Any]:
        src = Path(jwpub_path).resolve()
        if not src.is_file():
            raise FileNotFoundError(f"Файл не найден: {src}")

        extracted_dir, _outer, manifest, _inner, db_path = self.parser.extract(src)
        if not db_path or not db_path.is_file():
            raise RuntimeError(f"Внутри {src.name} не найдена SQLite база данных (.db)")

        pub_row: dict[str, Any] = {}
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            row = conn.execute("SELECT * FROM Publication LIMIT 1").fetchone()
            if row:
                pub_row = dict(row)
        finally:
            conn.close()

        pub_manifest = manifest.get("publication") or {}
        issue_props = pub_manifest.get("issueProperties") or {}

        symbol = str(pub_row.get("Symbol") or pub_manifest.get("symbol") or src.stem)
        undated_symbol = str(pub_row.get("UndatedSymbol") or pub_manifest.get("undatedSymbol") or symbol)
        issue_tag = str(pub_row.get("IssueTagNumber") or pub_manifest.get("issueId") or "0")
        issue_number = int(pub_row.get("IssueNumber") or pub_manifest.get("issueNumber") or 0)
        year = int(pub_row.get("Year") or pub_manifest.get("year") or 0)
        meps_lang_idx = int(pub_row.get("MepsLanguageIndex") or pub_manifest.get("language") or 0)
        schema_version = int(pub_manifest.get("schemaVersion") or pub_row.get("VersionNumber") or 0)

        parts = src.stem.split("_")
        lang_code = CODE_BY_MEPS_LANGUAGE.get(meps_lang_idx) or (
            parts[1].upper() if len(parts) >= 2 and parts[1].isalpha() else self.get_language()
        )

        title = (
            issue_props.get("title")
            or pub_row.get("DisplayTitle")
            or pub_row.get("ShortTitle")
            or pub_row.get("Title")
            or pub_manifest.get("title")
            or src.stem
        )
        short_title = pub_row.get("ShortTitle") or pub_manifest.get("shortTitle") or title
        cover_title = issue_props.get("coverTitle") or pub_row.get("UndatedReferenceTitle") or ""
        pub_type = str(pub_row.get("PublicationType") or pub_manifest.get("publicationType") or "")

        category, is_meeting_pub = classify_publication_category(manifest, pub_row)

        contents_dir = extracted_dir / "contents_unpacked"
        cover_file = self.parser.resolve_cover_file(contents_dir, manifest)
        cover_rel_path: str | None = None
        if cover_file and cover_file.is_file():
            try:
                cover_rel_path = cover_file.relative_to(self.library_root).as_posix()
            except ValueError:
                cover_rel_path = str(cover_file)

        folder_name = extracted_dir.name
        pub_data = {
            "symbol": symbol,
            "undated_symbol": undated_symbol,
            "issue_tag": issue_tag,
            "issue_number": issue_number,
            "language": lang_code,
            "meps_language_index": meps_lang_idx,
            "title": title,
            "short_title": short_title,
            "cover_title": cover_title,
            "category": category,
            "publication_type": pub_type,
            "is_meeting_pub": 1 if is_meeting_pub else 0,
            "year": year,
            "folder_name": folder_name,
            "extracted_dir": str(extracted_dir),
            "db_path": str(db_path),
            "cover_path": cover_rel_path,
            "source_jwpub": str(src),
            "schema_version": schema_version,
        }

        pub_id = self.upsert_publication(pub_data)
        record = self.get_publication(pub_id)
        assert record is not None
        return record

    def _enrich_pub_row(self, row: dict[str, Any]) -> dict[str, Any]:
        enriched = dict(row)
        cover_path = enriched.get("cover_path")
        enriched["cover_url"] = f"/library-files/{cover_path}" if cover_path else None
        enriched["media_url_prefix"] = f"/library-files/{enriched['folder_name']}/contents_unpacked"
        enriched["lang_badge"] = get_lang_badge(enriched.get("language"))
        return enriched

    def upsert_publication(self, pub_data: dict[str, Any]) -> int:
        with self.connect() as conn:
            conn.execute(
                """
                INSERT INTO publications (
                    symbol, undated_symbol, issue_tag, issue_number,
                    language, meps_language_index, title, short_title, cover_title,
                    category, publication_type, is_meeting_pub, year,
                    folder_name, extracted_dir, db_path, cover_path,
                    source_jwpub, schema_version
                ) VALUES (
                    :symbol, :undated_symbol, :issue_tag, :issue_number,
                    :language, :meps_language_index, :title, :short_title, :cover_title,
                    :category, :publication_type, :is_meeting_pub, :year,
                    :folder_name, :extracted_dir, :db_path, :cover_path,
                    :source_jwpub, :schema_version
                )
                ON CONFLICT(symbol, issue_tag, meps_language_index) DO UPDATE SET
                    undated_symbol = excluded.undated_symbol,
                    issue_number = excluded.issue_number,
                    language = excluded.language,
                    title = excluded.title,
                    short_title = excluded.short_title,
                    cover_title = excluded.cover_title,
                    category = excluded.category,
                    publication_type = excluded.publication_type,
                    is_meeting_pub = excluded.is_meeting_pub,
                    year = excluded.year,
                    folder_name = excluded.folder_name,
                    extracted_dir = excluded.extracted_dir,
                    db_path = excluded.db_path,
                    cover_path = excluded.cover_path,
                    source_jwpub = excluded.source_jwpub,
                    schema_version = excluded.schema_version,
                    imported_at = CURRENT_TIMESTAMP
                """,
                pub_data,
            )
            row = conn.execute(
                "SELECT id FROM publications WHERE symbol = ? AND issue_tag = ? AND meps_language_index = ?",
                (pub_data["symbol"], pub_data["issue_tag"], pub_data["meps_language_index"]),
            ).fetchone()
            return int(row["id"])

    def list_publications(self, category: str | None = None) -> list[dict[str, Any]]:
        with self.connect() as conn:
            if category == "Встречи":
                rows = conn.execute(
                    "SELECT * FROM publications WHERE category = 'Встречи' OR is_meeting_pub = 1 "
                    "ORDER BY year DESC, issue_tag DESC, title ASC"
                ).fetchall()
            elif category:
                rows = conn.execute(
                    "SELECT * FROM publications WHERE category = ? "
                    "ORDER BY year DESC, issue_tag DESC, title ASC",
                    (category,),
                ).fetchall()
            else:
                rows = conn.execute(
                    "SELECT * FROM publications ORDER BY year DESC, issue_tag DESC, imported_at DESC"
                ).fetchall()
            return [self._enrich_pub_row(dict(r)) for r in rows]

    def get_publication(self, pub_id: int) -> dict[str, Any] | None:
        with self.connect() as conn:
            row = conn.execute(
                "SELECT * FROM publications WHERE id = ?", (pub_id,)
            ).fetchone()
            return self._enrich_pub_row(dict(row)) if row else None

    def find_local_publication(
        self,
        key_symbol: str,
        issue_tag: str | int | None = None,
        symbol: str | None = None,
        langwritten: str | None = None,
    ) -> dict[str, Any] | None:
        """Find an already imported local publication matching key_symbol/symbol, optional issue, and language."""
        norm_issue = str(issue_tag or "0").strip()
        if len(norm_issue) == 6 and norm_issue.isdigit():
            norm_issue_8 = norm_issue + "00"
        else:
            norm_issue_8 = norm_issue

        lang_filter_sql = ""
        lang_params: list[Any] = []
        if langwritten:
            meps_id = self.get_meps_language_id(langwritten)
            lang_filter_sql = " AND (meps_language_index = ? OR UPPER(language) = UPPER(?))"
            lang_params = [meps_id, langwritten]

        with self.connect() as conn:
            if norm_issue not in ("", "0"):
                row = conn.execute(
                    f"""
                    SELECT * FROM publications
                    WHERE (LOWER(undated_symbol) = LOWER(?) OR LOWER(symbol) = LOWER(?))
                      AND (issue_tag = ? OR issue_tag = ?)
                      {lang_filter_sql}
                    LIMIT 1
                    """,
                    [key_symbol, symbol or key_symbol, norm_issue, norm_issue_8, *lang_params],
                ).fetchone()
            else:
                row = conn.execute(
                    f"""
                    SELECT * FROM publications
                    WHERE (LOWER(symbol) = LOWER(?) OR LOWER(undated_symbol) = LOWER(?))
                      AND (issue_tag = '0' OR issue_tag = '')
                      {lang_filter_sql}
                    LIMIT 1
                    """,
                    [symbol or key_symbol, key_symbol, *lang_params],
                ).fetchone()
                if not row:
                    row = conn.execute(
                        f"""
                        SELECT * FROM publications
                        WHERE (LOWER(symbol) = LOWER(?) OR LOWER(undated_symbol) = LOWER(?))
                          {lang_filter_sql}
                        ORDER BY year DESC, issue_tag DESC
                        LIMIT 1
                        """,
                        [symbol or key_symbol, key_symbol, *lang_params],
                    ).fetchone()
            return self._enrich_pub_row(dict(row)) if row else None

    def delete_publication(self, pub_id: int, remove_files: bool = True) -> bool:
        pub = self.get_publication(pub_id)
        if not pub:
            return False
        with self.connect() as conn:
            conn.execute("DELETE FROM publications WHERE id = ?", (pub_id,))
        if remove_files and pub.get("extracted_dir"):
            target = Path(pub["extracted_dir"]).resolve()
            if self.library_root in target.parents and target.is_dir():
                shutil.rmtree(target, ignore_errors=True)
        return True

    # --- Catalog Cache ---
    def get_catalog_meta(self) -> dict[str, str]:
        with self.connect() as conn:
            rows = conn.execute("SELECT key, value FROM catalog_meta").fetchall()
            return {r["key"]: r["value"] for r in rows}

    def set_catalog_meta(self, key: str, value: str) -> None:
        with self.connect() as conn:
            conn.execute(
                "INSERT INTO catalog_meta (key, value) VALUES (?, ?) "
                "ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                (key, value),
            )

    def replace_catalog_entries(
        self,
        langwritten: str,
        entries: list[dict[str, Any]],
        revision: str,
    ) -> int:
        with self.connect() as conn:
            conn.execute("DELETE FROM catalog_cache WHERE langwritten = ?", (langwritten,))
            conn.executemany(
                """
                INSERT OR REPLACE INTO catalog_cache (
                    catalog_pub_id, langwritten, meps_language_id,
                    key_symbol, symbol, issue_tag, year, pub_type_id,
                    category, title, short_title, issue_title, cover_title,
                    cover_url, size_bytes, dated_start, dated_end,
                    cataloged_on, last_modified
                ) VALUES (
                    :catalog_pub_id, :langwritten, :meps_language_id,
                    :key_symbol, :symbol, :issue_tag, :year, :pub_type_id,
                    :category, :title, :short_title, :issue_title, :cover_title,
                    :cover_url, :size_bytes, :dated_start, :dated_end,
                    :cataloged_on, :last_modified
                )
                """,
                entries,
            )
            conn.execute(
                "INSERT INTO catalog_meta (key, value) VALUES (?, ?) "
                "ON CONFLICT(key) DO UPDATE SET value = excluded.value",
                (f"rev_{langwritten}", revision),
            )
            conn.execute(
                "INSERT INTO catalog_meta (key, value) VALUES (?, CURRENT_TIMESTAMP) "
                "ON CONFLICT(key) DO UPDATE SET value = CURRENT_TIMESTAMP",
                (f"updated_{langwritten}",),
            )
            return len(entries)

    def query_catalog(
        self,
        langwritten: str,
        category: str | None = None,
        search: str | None = None,
        limit: int = 80,
        offset: int = 0,
    ) -> tuple[int, list[dict[str, Any]]]:
        where = ["langwritten = ?"]
        params: list[Any] = [langwritten]

        norm_cat = normalize_category(category)
        if norm_cat and norm_cat != "All":
            # Match both canonical English and legacy Russian cached category names
            aliases = [k for k, v in CATEGORY_ALIASES.items() if v == norm_cat]
            placeholders = ",".join("?" for _ in aliases)
            where.append(f"LOWER(category) IN ({placeholders})")
            params.extend(aliases)

        if search and search.strip():
            q = f"%{search.strip()}%"
            where.append(
                "(title LIKE ? OR short_title LIKE ? OR issue_title LIKE ? OR key_symbol LIKE ? OR symbol LIKE ?)"
            )
            params.extend([q, q, q, q, q])

        where_sql = " AND ".join(where)
        with self.connect() as conn:
            total = conn.execute(
                f"SELECT COUNT(*) FROM catalog_cache WHERE {where_sql}", params
            ).fetchone()[0]
            rows = conn.execute(
                f"""
                SELECT * FROM catalog_cache
                WHERE {where_sql}
                ORDER BY year DESC, issue_tag DESC, title ASC
                LIMIT ? OFFSET ?
                """,
                params + [limit, offset],
            ).fetchall()
            return int(total), [dict(r) for r in rows]

    def query_latest_catalog(
        self,
        langwritten: str,
        limit: int = 10,
    ) -> list[dict[str, Any]]:
        """Return newest books, brochures, magazines, and meeting workbooks sorted by CatalogedOn/LastModified."""
        with self.connect() as conn:
            rows = conn.execute(
                """
                SELECT * FROM catalog_cache
                WHERE langwritten = ?
                  AND pub_type_id IN (2, 4, 13, 14, 30)
                ORDER BY
                  CASE WHEN cataloged_on != '' THEN cataloged_on ELSE last_modified END DESC,
                  year DESC,
                  issue_tag DESC
                LIMIT ?
                """,
                (langwritten, limit),
            ).fetchall()
            return [dict(r) for r in rows]

    def find_catalog_dated_pub(
        self,
        langwritten: str,
        key_symbol: str,
        date_iso: str,
    ) -> dict[str, Any] | None:
        with self.connect() as conn:
            row = conn.execute(
                """
                SELECT * FROM catalog_cache
                WHERE langwritten = ? AND LOWER(key_symbol) = LOWER(?)
                  AND dated_start IS NOT NULL AND dated_end IS NOT NULL
                  AND dated_start <= ? AND dated_end >= ?
                ORDER BY issue_tag DESC
                LIMIT 1
                """,
                (langwritten, key_symbol, date_iso, date_iso),
            ).fetchone()
            return dict(row) if row else None

    def find_catalog_entry(
        self,
        langwritten: str,
        key_symbol: str,
        issue_tag: int = 0,
    ) -> dict[str, Any] | None:
        with self.connect() as conn:
            if issue_tag:
                row = conn.execute(
                    """
                    SELECT * FROM catalog_cache
                    WHERE langwritten = ? AND LOWER(key_symbol) = LOWER(?) AND issue_tag = ?
                    LIMIT 1
                    """,
                    (langwritten, key_symbol, issue_tag),
                ).fetchone()
            else:
                row = conn.execute(
                    """
                    SELECT * FROM catalog_cache
                    WHERE langwritten = ? AND (LOWER(key_symbol) = LOWER(?) OR LOWER(symbol) = LOWER(?))
                    ORDER BY year DESC, issue_tag DESC
                    LIMIT 1
                    """,
                    (langwritten, key_symbol, key_symbol),
                ).fetchone()
            return dict(row) if row else None

    # --- Downloaded Videos & Audio ---
    def record_downloaded_video(
        self,
        guid: str,
        title: str,
        quality: str,
        local_path: str,
        filesize: int,
        duration_formatted: str = "",
        thumbnail_url: str = "",
        langwritten: str = "E",
    ) -> None:
        with self.connect() as conn:
            conn.execute(
                """
                INSERT INTO downloaded_videos (guid, title, quality, duration_formatted, thumbnail_url, local_path, filesize, langwritten)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                ON CONFLICT(guid) DO UPDATE SET
                    title = excluded.title,
                    quality = excluded.quality,
                    duration_formatted = excluded.duration_formatted,
                    thumbnail_url = excluded.thumbnail_url,
                    local_path = excluded.local_path,
                    filesize = excluded.filesize,
                    langwritten = excluded.langwritten,
                    downloaded_at = CURRENT_TIMESTAMP
                """,
                (guid, title, quality, duration_formatted, thumbnail_url, local_path, filesize, langwritten or "E"),
            )

    def get_downloaded_videos_map(self) -> dict[str, dict[str, Any]]:
        with self.connect() as conn:
            rows = conn.execute("SELECT * FROM downloaded_videos ORDER BY downloaded_at DESC").fetchall()
            result: dict[str, dict[str, Any]] = {}
            for r in rows:
                d = dict(r)
                p = Path(d["local_path"])
                if p.is_file():
                    try:
                        rel = p.relative_to(self.library_root).as_posix()
                        d["local_url"] = f"/library-files/{rel}"
                    except ValueError:
                        d["local_url"] = None
                    d["langwritten"] = d.get("langwritten") or "E"
                    d["lang_badge"] = get_lang_badge(d["langwritten"])
                    result[d["guid"]] = d
            return result

    def delete_downloaded_video(self, guid: str) -> bool:
        with self.connect() as conn:
            row = conn.execute("SELECT local_path FROM downloaded_videos WHERE guid = ?", (guid,)).fetchone()
            if not row:
                return False
            conn.execute("DELETE FROM downloaded_videos WHERE guid = ?", (guid,))
        p = Path(row["local_path"]).resolve()
        if self.library_root in p.parents and p.is_file():
            p.unlink(missing_ok=True)
        return True

    def record_downloaded_audio(
        self,
        guid: str,
        title: str,
        local_path: str,
        filesize: int,
        album_title: str = "",
        duration_formatted: str = "",
        thumbnail_url: str = "",
        langwritten: str = "E",
    ) -> None:
        with self.connect() as conn:
            conn.execute(
                """
                INSERT INTO downloaded_audio (guid, title, album_title, duration_formatted, thumbnail_url, local_path, filesize, langwritten)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                ON CONFLICT(guid) DO UPDATE SET
                    title = excluded.title,
                    album_title = excluded.album_title,
                    duration_formatted = excluded.duration_formatted,
                    thumbnail_url = excluded.thumbnail_url,
                    local_path = excluded.local_path,
                    filesize = excluded.filesize,
                    langwritten = excluded.langwritten,
                    downloaded_at = CURRENT_TIMESTAMP
                """,
                (guid, title, album_title, duration_formatted, thumbnail_url, local_path, filesize, langwritten or "E"),
            )

    def get_downloaded_audio_map(self) -> dict[str, dict[str, Any]]:
        with self.connect() as conn:
            rows = conn.execute("SELECT * FROM downloaded_audio ORDER BY downloaded_at DESC").fetchall()
            result: dict[str, dict[str, Any]] = {}
            for r in rows:
                d = dict(r)
                p = Path(d["local_path"])
                if p.is_file():
                    try:
                        rel = p.relative_to(self.library_root).as_posix()
                        d["local_url"] = f"/library-files/{rel}"
                    except ValueError:
                        d["local_url"] = None
                    d["langwritten"] = d.get("langwritten") or "E"
                    d["lang_badge"] = get_lang_badge(d["langwritten"])
                    result[d["guid"]] = d
            return result

    def delete_downloaded_audio(self, guid: str) -> bool:
        with self.connect() as conn:
            row = conn.execute("SELECT local_path FROM downloaded_audio WHERE guid = ?", (guid,)).fetchone()
            if not row:
                return False
            conn.execute("DELETE FROM downloaded_audio WHERE guid = ?", (guid,))
        p = Path(row["local_path"]).resolve()
        if self.library_root in p.parents and p.is_file():
            p.unlink(missing_ok=True)
        return True

    def find_bible_publication(self, langwritten: str | None = None) -> dict[str, Any] | None:
        """Find best installed Bible publication for the requested (or active) language."""
        lang = langwritten or self.get_language()
        meps_id = self.get_meps_language_id(lang)
        with self.connect() as conn:
            for sym in ("nwtsty", "nwt", "bi12"):
                row = conn.execute(
                    "SELECT * FROM publications "
                    "WHERE (LOWER(symbol) = ? OR LOWER(undated_symbol) = ?) "
                    "  AND (meps_language_index = ? OR UPPER(language) = UPPER(?)) "
                    "LIMIT 1",
                    (sym, sym, meps_id, lang),
                ).fetchone()
                if row:
                    return self._enrich_pub_row(dict(row))
            row = conn.execute(
                "SELECT * FROM publications "
                "WHERE category = 'Библия' AND (meps_language_index = ? OR UPPER(language) = UPPER(?)) "
                "ORDER BY year DESC LIMIT 1",
                (meps_id, lang),
            ).fetchone()
            return self._enrich_pub_row(dict(row)) if row else None

    def find_research_guide(self, langwritten: str | None = None) -> dict[str, Any] | None:
        """Find installed Research Guide (rsg / rsg19 / rsg-u) for active language."""
        lang = langwritten or self.get_language()
        meps_id = self.get_meps_language_id(lang)
        with self.connect() as conn:
            row = conn.execute(
                """
                SELECT * FROM publications
                WHERE (LOWER(undated_symbol) IN ('rsg', 'rsg19') OR LOWER(symbol) LIKE 'rsg%')
                  AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
                ORDER BY year DESC
                LIMIT 1
                """,
                (meps_id, lang),
            ).fetchone()
            return self._enrich_pub_row(dict(row)) if row else None

    # --- Study Answers (auto-saved textareas in study articles) ---
    def get_study_answers(self, publication_id: int, document_id: int) -> dict[str, str]:
        with self.connect() as conn:
            rows = conn.execute(
                "SELECT field_id, answer_text FROM study_answers WHERE publication_id = ? AND document_id = ?",
                (publication_id, document_id),
            ).fetchall()
            return {str(r["field_id"]): str(r["answer_text"]) for r in rows}

    def upsert_study_answer(
        self,
        publication_id: int,
        document_id: int,
        field_id: str,
        answer_text: str,
    ) -> None:
        with self.connect() as conn:
            conn.execute(
                """
                INSERT INTO study_answers (publication_id, document_id, field_id, answer_text)
                VALUES (?, ?, ?, ?)
                ON CONFLICT(publication_id, document_id, field_id) DO UPDATE SET
                    answer_text = excluded.answer_text,
                    updated_at = CURRENT_TIMESTAMP
                """,
                (publication_id, document_id, field_id, answer_text),
            )

    # --- Highlights, Tags & Notes ---
    @staticmethod
    def _normalize_tags(raw_tags: Any) -> list[str]:
        if isinstance(raw_tags, str):
            try:
                parsed = json.loads(raw_tags)
                if isinstance(parsed, list):
                    raw_tags = parsed
                else:
                    raw_tags = [x.strip() for x in raw_tags.split(",")]
            except Exception:
                raw_tags = [x.strip() for x in raw_tags.split(",")]
        if not isinstance(raw_tags, list):
            return []
        cleaned: list[str] = []
        seen: set[str] = set()
        for t in raw_tags:
            val = str(t).strip().lstrip("#").lower()
            if val and val not in seen:
                seen.add(val)
                cleaned.append(val)
        return cleaned

    @classmethod
    def _format_highlight_row(cls, row: dict[str, Any]) -> dict[str, Any]:
        d = dict(row)
        d["tags"] = cls._normalize_tags(d.get("tags", "[]"))
        d["saved_to_study"] = bool(d.get("saved_to_study", 1))
        return d

    def list_highlights(
        self,
        target_type: str | None = None,
        publication_id: int | None = None,
        document_id: int | None = None,
        book_num: int | None = None,
        chapter_num: int | None = None,
        tag: str | None = None,
        search: str | None = None,
        saved_only: bool = False,
    ) -> list[dict[str, Any]]:
        where: list[str] = []
        params: list[Any] = []
        if target_type:
            where.append("target_type = ?")
            params.append(target_type)
        if publication_id is not None:
            where.append("publication_id = ?")
            params.append(publication_id)
        if document_id is not None:
            where.append("document_id = ?")
            params.append(document_id)
        if book_num is not None:
            where.append("book_num = ?")
            params.append(book_num)
        if chapter_num is not None:
            where.append("chapter_num = ?")
            params.append(chapter_num)
        if saved_only:
            where.append("saved_to_study = 1")
        if search and search.strip():
            q = f"%{search.strip()}%"
            where.append("(selected_text LIKE ? OR note LIKE ? OR source_title LIKE ? OR tags LIKE ?)")
            params.extend([q, q, q, q])
        where_sql = f"WHERE {' AND '.join(where)}" if where else ""
        with self.connect() as conn:
            rows = conn.execute(
                f"SELECT * FROM highlights {where_sql} ORDER BY updated_at DESC, created_at DESC", params
            ).fetchall()
            items = [self._format_highlight_row(dict(r)) for r in rows]
        if tag and tag.strip():
            norm_tag = tag.strip().lstrip("#").lower()
            items = [it for it in items if norm_tag in it["tags"]]
        return items

    def list_all_tags(self) -> list[dict[str, Any]]:
        counts: dict[str, int] = {}
        with self.connect() as conn:
            for row in conn.execute("SELECT tags FROM highlights").fetchall():
                for tg in self._normalize_tags(row["tags"]):
                    counts[tg] = counts.get(tg, 0) + 1
        return [
            {"tag": k, "count": v}
            for k, v in sorted(counts.items(), key=lambda x: (-x[1], x[0]))
        ]

    def add_highlight(self, data: dict[str, Any]) -> dict[str, Any]:
        payload = dict(data)
        payload["tags"] = json.dumps(self._normalize_tags(payload.get("tags", [])), ensure_ascii=False)
        payload["saved_to_study"] = 1 if payload.get("saved_to_study", True) else 0
        payload["source_title"] = str(payload.get("source_title") or "")
        with self.connect() as conn:
            cur = conn.execute(
                """
                INSERT INTO highlights (
                    target_type, publication_id, document_id, book_num, chapter_num,
                    paragraph_id, selected_text, color, note, tags, saved_to_study, source_title
                ) VALUES (
                    :target_type, :publication_id, :document_id, :book_num, :chapter_num,
                    :paragraph_id, :selected_text, :color, :note, :tags, :saved_to_study, :source_title
                )
                """,
                payload,
            )
            row = conn.execute(
                "SELECT * FROM highlights WHERE id = ?", (cur.lastrowid,)
            ).fetchone()
            return self._format_highlight_row(dict(row))

    def update_highlight(
        self,
        highlight_id: int,
        color: str | None = None,
        note: str | None = None,
        tags: list[str] | None = None,
        saved_to_study: bool | None = None,
    ) -> dict[str, Any] | None:
        with self.connect() as conn:
            existing = conn.execute("SELECT * FROM highlights WHERE id = ?", (highlight_id,)).fetchone()
            if not existing:
                return None
            new_color = color if color is not None else existing["color"]
            new_note = note if note is not None else existing["note"]
            new_tags = (
                json.dumps(self._normalize_tags(tags), ensure_ascii=False)
                if tags is not None
                else existing["tags"]
            )
            new_saved = (
                (1 if saved_to_study else 0)
                if saved_to_study is not None
                else existing["saved_to_study"]
            )
            conn.execute(
                "UPDATE highlights SET color = ?, note = ?, tags = ?, saved_to_study = ?, "
                "updated_at = CURRENT_TIMESTAMP WHERE id = ?",
                (new_color, new_note, new_tags, new_saved, highlight_id),
            )
            row = conn.execute("SELECT * FROM highlights WHERE id = ?", (highlight_id,)).fetchone()
            return self._format_highlight_row(dict(row)) if row else None

    def delete_highlight(self, highlight_id: int) -> bool:
        with self.connect() as conn:
            cur = conn.execute("DELETE FROM highlights WHERE id = ?", (highlight_id,))
            return cur.rowcount > 0

    def list_notes(self) -> list[dict[str, Any]]:
        with self.connect() as conn:
            rows = conn.execute("SELECT * FROM notes ORDER BY updated_at DESC").fetchall()
            return [dict(r) for r in rows]

    def list_bookmarks(self) -> list[dict[str, Any]]:
        with self.connect() as conn:
            rows = conn.execute("SELECT * FROM bookmarks ORDER BY created_at DESC").fetchall()
            return [dict(r) for r in rows]
