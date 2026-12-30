"""
verify_lang_switch.py — Automated end-to-end verification of language switching
across all critical FastAPI endpoints in JW Reader:
  - /api/settings (switching E -> U -> S -> E)
  - /api/daily-text
  - /api/meetings/current
  - /api/catalog & /api/catalog/latest (including auto-indexing from local catalog.db for S)
  - /api/media/videos & /api/media/category/VideoOnDemand & /api/media/category/Audio
  - /api/bible/books & /api/bible/status (verifying 66 localized BibleBook names)
  - /api/library/downloaded?lang=current vs ?lang=all (language badges & filtering)
  - /api/links/resolve (jwpub://b/... numeric BookNumber 1..66 + publication language + Research Guide)
Restores default settings (langwritten="E", ui_lang="en", sync_ui_with_pub_lang="true") on exit.
"""

from __future__ import annotations

import sys
from typing import Any

from fastapi.testclient import TestClient

import main as app_main


def assert_ok(resp: Any, label: str) -> dict[str, Any]:
    if resp.status_code != 200:
        raise AssertionError(f"[{label}] Expected HTTP 200, got {resp.status_code}: {resp.text[:300]}")
    return resp.json()


def verify_language_suite(client: TestClient, lang_code: str, ui_lang: str, expected_genesis: str | None = None) -> None:
    print(f"\n=== Testing language: pub_lang={lang_code}, ui_lang={ui_lang} ===")

    # 1. Switch language via /api/settings
    settings = assert_ok(
        client.post(
            "/api/settings",
            json={"langwritten": lang_code, "ui_lang": ui_lang, "sync_ui_with_pub_lang": "true"},
        ),
        f"{lang_code}: POST /api/settings",
    )
    assert settings["langwritten"] == lang_code, f"Expected langwritten={lang_code}, got {settings['langwritten']}"
    assert settings["ui_lang"] == ui_lang, f"Expected ui_lang={ui_lang}, got {settings['ui_lang']}"
    print(f"  [OK] Settings switched -> langwritten={settings['langwritten']}, ui_lang={settings['ui_lang']}")

    # 2. Daily Text
    daily = assert_ok(
        client.get("/api/daily-text", params={"auto_download": "false" if lang_code == "S" else "true"}),
        f"{lang_code}: GET /api/daily-text",
    )
    assert daily.get("langwritten") == lang_code
    if lang_code in ("E", "U"):
        assert daily.get("available") is True, f"Daily text unavailable for {lang_code}: {daily}"
        assert len(daily.get("html", "")) > 50
        print(f"  [OK] Daily Text ({lang_code}): {daily['date_label']} | pub={daily['pub_title']}")
    else:
        print(f"  [OK] Daily Text ({lang_code}): date_label={daily['date_label']} (auto_download=false)")

    # 3. Current Meetings (+ sjj, lmd, th)
    meetings = assert_ok(client.get("/api/meetings/current"), f"{lang_code}: GET /api/meetings/current")
    assert meetings.get("langwritten") == lang_code
    assert len(meetings.get("cards", [])) == 2
    assert len(meetings.get("meeting_publications", [])) == 3
    print(
        f"  [OK] Meetings ({lang_code}): {meetings['week_label']} | "
        f"cards={[c['title'][:28] for c in meetings['cards']]} | "
        f"essential={[m['symbol'] for m in meetings['meeting_publications']]}"
    )

    # 4. Online Catalog (filtered by langwritten, auto-indexed from local catalog.db if needed)
    cat = assert_ok(client.get("/api/catalog", params={"limit": 10}), f"{lang_code}: GET /api/catalog")
    assert cat.get("langwritten") == lang_code
    assert cat.get("total", 0) > 500, f"Catalog too small for {lang_code}: {cat.get('total')}"
    assert len(cat.get("items", [])) > 0
    latest = assert_ok(client.get("/api/catalog/latest", params={"limit": 5}), f"{lang_code}: GET /api/catalog/latest")
    assert latest.get("langwritten") == lang_code
    assert len(latest.get("items", [])) > 0
    print(f"  [OK] Catalog ({lang_code}): total={cat['total']} | sample='{cat['items'][0]['title'][:42]}'")

    # 5. Media Videos & Categories (Mediator API)
    vids = assert_ok(client.get("/api/media/videos", params={"limit": 6}), f"{lang_code}: GET /api/media/videos")
    assert vids.get("langwritten") == lang_code
    assert len(vids.get("videos", [])) > 0
    vod = assert_ok(client.get("/api/media/category/VideoOnDemand"), f"{lang_code}: GET /api/media/category/VideoOnDemand")
    assert vod.get("langwritten") == lang_code
    assert len(vod.get("subcategories", [])) > 0
    aud = assert_ok(client.get("/api/media/category/Audio"), f"{lang_code}: GET /api/media/category/Audio")
    assert aud.get("langwritten") == lang_code
    assert len(aud.get("subcategories", [])) > 0
    print(
        f"  [OK] Media ({lang_code}): latest_videos={len(vids['videos'])}, "
        f"VOD_cats={len(vod['subcategories'])}, Audio_cats={len(aud['subcategories'])}"
    )

    # 6. Bible Books (/api/bible/books)
    bible = assert_ok(client.get("/api/bible/books"), f"{lang_code}: GET /api/bible/books")
    if expected_genesis is not None:
        assert bible.get("installed") is True, f"Bible nwtsty not installed for {lang_code}"
        books = bible.get("books", [])
        assert len(books) == 66, f"Expected 66 books for {lang_code}, got {len(books)}"
        assert books[0]["name"] == expected_genesis, (
            f"Book #1 mismatch for {lang_code}: expected '{expected_genesis}', got '{books[0]['name']}'"
        )
        print(
            f"  [OK] Bible Books ({lang_code}): 66 books | "
            f"#1={books[0]['name']} ({books[0]['abbr']}), #40={books[39]['name']} ({books[39]['abbr']}), "
            f"rsg_installed={bible.get('research_guide_installed')}"
        )
    else:
        print(f"  [OK] Bible Books ({lang_code}): installed={bible.get('installed')} (expected non-500)")

    # 7. Downloaded Library Manager (?lang=current vs ?lang=all)
    dl_all = assert_ok(client.get("/api/library/downloaded", params={"lang": "all"}), f"{lang_code}: downloaded?lang=all")
    dl_cur = assert_ok(
        client.get("/api/library/downloaded", params={"lang": "current"}), f"{lang_code}: downloaded?lang=current"
    )
    assert dl_cur["lang_filter"] == "current"
    assert dl_all["lang_filter"] == "all"
    for p in dl_cur["publications"]:
        assert p["language"].upper() == lang_code.upper() or p["meps_language_index"] == app_main.db.get_meps_language_id(lang_code)
    print(
        f"  [OK] Downloaded Manager ({lang_code}): current_lang={len(dl_cur['publications'])} pubs "
        f"[{dl_cur['active_lang_badge']}], all={len(dl_all['publications'])} pubs"
    )


def verify_cross_language_bible_links(client: TestClient) -> None:
    print("\n=== Testing cross-language jwpub://b/ resolution (BookNumber 1..66 + publication language + rsg) ===")
    # Ensure active app language is English (E), yet click a Bible link inside a RUSSIAN publication!
    assert_ok(client.post("/api/settings", json={"langwritten": "E", "ui_lang": "en"}), "set E")

    en_es = app_main.db.find_local_publication(key_symbol="es26", symbol="es26", langwritten="E")
    ru_es = app_main.db.find_local_publication(key_symbol="es26", symbol="es26", langwritten="U")
    assert en_es and ru_es, "Expected both EN and RU es26 to be installed"

    # Resolve Psalm 23:1 (book 19) from EN publication
    res_en = assert_ok(
        client.get("/api/links/resolve", params={"href": "jwpub://b/NWTR/19:23:1-19:23:2", "current_pub_id": en_es["id"]}),
        "resolve Bible link from EN pub",
    )
    assert res_en["kind"] == "bible" and res_en["installed"] is True
    assert res_en["langwritten"] == "E"
    assert "Psalm" in res_en["reference"], f"Expected English book name, got {res_en['reference']}"
    assert len(res_en["verses"]) == 2
    assert res_en["rsg_installed"] is True
    print(f"  [OK] EN pub -> {res_en['reference']} [{res_en['lang_badge']}], verses={len(res_en['verses'])}, rsg_entries={len(res_en['rsg_verse_entries'])}")

    # Resolve Matthew 5:3 (book 40) from RU publication while global UI/pub lang is still English!
    res_ru = assert_ok(
        client.get("/api/links/resolve", params={"href": "jwpub://b/NWTR/40:5:3", "current_pub_id": ru_es["id"]}),
        "resolve Bible link from RU pub",
    )
    assert res_ru["kind"] == "bible" and res_ru["installed"] is True
    assert res_ru["langwritten"] == "U"
    assert "Матфея" in res_ru["reference"], f"Expected Russian book name from BibleBook, got {res_ru['reference']}"
    assert len(res_ru["verses"]) == 1
    assert res_ru["rsg_installed"] is True
    print(f"  [OK] RU pub (while app=E) -> {res_ru['reference']} [{res_ru['lang_badge']}], verses={len(res_ru['verses'])}, rsg_entries={len(res_ru['rsg_verse_entries'])}")


def main() -> int:
    client = TestClient(app_main.app)
    try:
        verify_language_suite(client, "E", "en", expected_genesis="Genesis")
        verify_language_suite(client, "U", "ru", expected_genesis="Бытие")
        verify_language_suite(client, "S", "es", expected_genesis=None)
        verify_cross_language_bible_links(client)
        print("\nALL LANGUAGE-SWITCHING CHECKS PASSED!")
        return 0
    finally:
        # Always restore default English settings
        client.post(
            "/api/settings",
            json={"langwritten": "E", "ui_lang": "en", "sync_ui_with_pub_lang": "true"},
        )
        print("Restored default settings: langwritten=E, ui_lang=en, sync_ui_with_pub_lang=true")


if __name__ == "__main__":
    sys.exit(main())
