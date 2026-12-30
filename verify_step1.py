"""
verify_step1.py — Step 1 verification script.
1. Tests fetching links and downloading a test publication via jw.org GETPUBMEDIALINKS API
   (pub=w, issue=202501, langwritten=U).
2. Unpacks the test .jwpub file(s), opens the internal SQLite database, and prints:
   - Outer and inner archive structure + manifest.json summary
   - All SQLite tables, row counts, columns, and CREATE TABLE schemas for key tables
   - Publication metadata and detected text storage/encryption format (with decoded HTML preview)
"""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path

from core.downloader import JWDownloader
from core.parser import JwpubParser

BASE_DIR = Path(__file__).resolve().parent
LIBRARY_DIR = BASE_DIR / "library"
DOWNLOADS_DIR = LIBRARY_DIR / "downloads"


def print_header(title: str) -> None:
    print("\n" + "=" * 78)
    print(f"  {title}")
    print("=" * 78)


def test_api_download(pub: str, issue: str, lang: str, proxy_url: str | None) -> Path | None:
    print_header(f"1. Проверка API GETPUBMEDIALINKS (pub={pub}, issue={issue}, langwritten={lang})")
    downloader = JWDownloader(download_dir=DOWNLOADS_DIR, proxy_url=proxy_url)

    try:
        payload, all_items = downloader.get_available_files(
            pub=pub, langwritten=lang, issue=issue
        )
    except Exception as exc:
        print(f"[!] Ошибка обращения к API jw.org: {type(exc).__name__}: {exc}")
        print("    Подсказка: при региональной блокировке передайте --proxy socks5://127.0.0.1:1080")
        return None

    pub_name = payload.get("pubName", "<не указано>")
    formats = sorted({item.file_format for item in all_items})
    print(f"[OK] Ответ получен! Публикация: {pub_name}")
    print(f"     Доступные форматы ({len(all_items)} файлов): {', '.join(formats)}")

    jwpub_items = [i for i in all_items if i.file_format == "JWPUB"]
    mp3_items = [i for i in all_items if i.file_format == "MP3"]
    print(f"     JWPUB: {len(jwpub_items)} шт., MP3-дорожек: {len(mp3_items)} шт.")

    if not jwpub_items:
        print("[!] Файл формата JWPUB не найден в ответе API.")
        return None

    target_item = jwpub_items[0]
    print(f"     URL: {target_item.url}")
    print(f"     Размер: {target_item.filesize} байт | SHA256: {target_item.checksum}")

    last_pct = {"val": -1}

    def on_progress(downloaded: int, total: int | None) -> None:
        if total:
            pct = int(downloaded * 100 / total)
            if pct >= last_pct["val"] + 20 or pct == 100:
                last_pct["val"] = pct
                print(f"     Загрузка: {pct:3d}% ({downloaded:,} / {total:,} байт)")

    downloaded_path = downloader.download_file(target_item.url, progress_callback=on_progress)
    print(f"[OK] Скачан файл: {downloaded_path} ({downloaded_path.stat().st_size:,} байт)")
    return downloaded_path


def inspect_jwpub(jwpub_path: Path) -> None:
    print_header(f"2. Распаковка и анализ SQLite базы: {jwpub_path.name}")
    parser = JwpubParser(library_root=LIBRARY_DIR)
    info = parser.inspect(jwpub_path)

    print(f"Распаковано в: {info.extracted_dir}")
    print(f"Внешний ZIP ({len(info.outer_entries)} файлов): {info.outer_entries}")
    print(f"Внутренний ZIP `contents` ({len(info.inner_entries)} файлов): {info.inner_entries[:12]}"
          + (" ..." if len(info.inner_entries) > 12 else ""))
    print(f"Внутренняя SQLite БД: {info.db_path}")

    print("\n--- manifest.json (ключевые поля) ---")
    manifest_summary = {
        k: v for k, v in info.manifest.items()
        if k in ("name", "hash", "timestamp", "version", "expandedSize", "publication")
    }
    print(json.dumps(manifest_summary, ensure_ascii=False, indent=2))

    print("\n--- Таблица Publication (метаданные) ---")
    for k, v in info.publication_row.items():
        if v not in (None, "", 0):
            print(f"  {k}: {v}")

    print(f"\n--- Структура таблиц SQLite (всего {len(info.tables)}) ---")
    for tbl in info.tables:
        col_list = ", ".join(
            f"{c['name']}:{c['type']}" + (" [PK]" if c["pk"] else "")
            for c in tbl.columns
        )
        print(f"  • {tbl.name:<34} | строк: {tbl.row_count:<6} | {col_list}")

    print("\n--- CREATE TABLE для ключевых таблиц контента ---")
    key_tables = {"Publication", "Document", "DocumentMultimedia", "Multimedia", "Extract", "BibleBook", "BibleChapter", "BibleVerse"}
    for tbl in info.tables:
        if tbl.name in key_tables:
            print(f"\n{tbl.sql};")

    print("\n--- Формат хранения текста (примеры из таблицы Document) ---")
    for doc in info.sample_documents:
        print(
            f"\n  DocumentId={doc['DocumentId']} | MepsDocId={doc['MepsDocumentId']} | "
            f"Class={doc['Class']} | Title={doc['Title']!r}"
        )
        print(f"  Размер BLOB: {doc['raw_size']} байт | Формат: {doc['storage_format']}")
        preview = doc["decoded_preview"].replace("\n", " ").replace("\r", "")
        print(f"  Превью декодированного контента:\n    {preview[:320]}")


def main() -> None:
    if sys.stdout.encoding and sys.stdout.encoding.lower() != "utf-8":
        sys.stdout.reconfigure(encoding="utf-8", errors="replace")

    argp = argparse.ArgumentParser(description="Verify Step 1: API + JWPUB SQLite inspection")
    argp.add_argument("--pub", default="w", help="Publication symbol (default: w)")
    argp.add_argument("--issue", default="202501", help="Publication issue YYYYMM (default: 202501)")
    argp.add_argument("--lang", default="U", help="JW language code (default: U = Russian)")
    argp.add_argument("--proxy", default=None, help="Optional HTTP/SOCKS5 proxy URL")
    args = argp.parse_args()

    # Step 1a: Test API download
    downloaded = test_api_download(args.pub, args.issue, args.lang, args.proxy)

    # Step 1b: Inspect local .jwpub in workspace root if present, otherwise the downloaded one
    local_jwpubs = sorted(BASE_DIR.glob("*.jwpub"))
    target_to_inspect = local_jwpubs[0] if local_jwpubs else downloaded

    if target_to_inspect:
        inspect_jwpub(target_to_inspect)
    else:
        print("\n[!] Нет .jwpub файла для анализа (ни локального, ни скачанного).")
        sys.exit(1)

    if downloaded and local_jwpubs and downloaded.resolve() != local_jwpubs[0].resolve():
        print(f"\n[INFO] Дополнительно проверим скачанный через API файл: {downloaded.name}")
        parser = JwpubParser(library_root=LIBRARY_DIR)
        api_info = parser.inspect(downloaded)
        print(
            f"[OK] {downloaded.name}: таблиц={len(api_info.tables)}, "
            f"Publication.Title={api_info.publication_row.get('Title')!r}, "
            f"формат текста={api_info.sample_documents[0]['storage_format'] if api_info.sample_documents else 'N/A'}"
        )


if __name__ == "__main__":
    main()
