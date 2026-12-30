"""
core/downloader.py — Client for jw.org public APIs:
- GETPUBMEDIALINKS (JWPUB / MP3 downloads)
- Mediator v1 LatestVideos API (videos + MP4 progressive downloads)
- Publications Catalog v4 (manifest.json + catalog.db.gz)
- Cached/proxied CDN thumbnail fetching
All requests honor the optional HTTP / SOCKS5 proxy from settings.
"""

from __future__ import annotations

import gzip
import hashlib
import ssl
from dataclasses import dataclass
from pathlib import Path
from typing import Any, Callable
from urllib.parse import urlparse

import certifi
import httpx

from core.paths import DOWNLOADS_DIR

GETPUBMEDIALINKS_URL = "https://b.jw-cdn.org/apis/pub-media/GETPUBMEDIALINKS"
MEDIATOR_CATEGORY_URL = "https://b.jw-cdn.org/apis/mediator/v1/categories/{lang}/{category_key}"
MEDIATOR_MEDIA_ITEM_URL = "https://b.jw-cdn.org/apis/mediator/v1/media-items/{lang}/{lank}"
MEDIATOR_LATEST_VIDEOS_URL = "https://b.jw-cdn.org/apis/mediator/v1/categories/{lang}/LatestVideos"
CATALOG_MANIFEST_URL = "https://app.jw-cdn.org/catalogs/publications/v4/manifest.json"
CATALOG_DB_URL_TEMPLATE = "https://app.jw-cdn.org/catalogs/publications/v4/{rev}/catalog.db.gz"
CATALOG_IMAGE_BASE_URL = "https://app.jw-cdn.org/catalogs/publications/"

ALLOWED_IMAGE_HOSTS = (
    "jw-cdn.org",
    "akamaihd.net",
    "jw.org",
)

DEFAULT_LANGUAGE = "E"  # English ("E" in JW MEPS language codes)
DEFAULT_TIMEOUT = 30.0
DEFAULT_HEADERS = {
    "User-Agent": "JW-Reader/0.3 (Cross-Platform Python Client)",
    "Accept": "application/json",
}

ProgressCallback = Callable[[int, int | None], None]


@dataclass
class MediaFileItem:
    """Represents a single downloadable media file returned by GETPUBMEDIALINKS."""

    title: str
    file_format: str
    url: str
    filesize: int | None
    checksum: str | None
    mimetype: str | None
    track: int | None = None
    duration: float | None = None
    docid: int | None = None
    label: str | None = None


class JWDownloader:
    """Handles querying jw.org APIs and downloading JWPUB / MP3 / MP4 / catalog files."""

    def __init__(
        self,
        download_dir: Path | str | None = None,
        proxy_url: str | None = None,
        timeout: float = DEFAULT_TIMEOUT,
    ) -> None:
        self.download_dir = Path(download_dir) if download_dir is not None else DOWNLOADS_DIR
        self.download_dir.mkdir(parents=True, exist_ok=True)
        self.proxy_url = proxy_url.strip() if proxy_url else None
        self.timeout = timeout

    def _build_client(self, timeout: float | None = None) -> httpx.Client:
        t = timeout if timeout is not None else self.timeout
        ssl_ctx = ssl.create_default_context(cafile=certifi.where())
        kwargs: dict[str, Any] = {
            "timeout": httpx.Timeout(t, connect=15.0),
            "headers": DEFAULT_HEADERS,
            "follow_redirects": True,
            "verify": ssl_ctx,
        }
        if self.proxy_url:
            kwargs["proxy"] = self.proxy_url
        return httpx.Client(**kwargs)

    # ==================== GETPUBMEDIALINKS ====================
    def fetch_pub_media_links(
        self,
        pub: str | None = None,
        langwritten: str = DEFAULT_LANGUAGE,
        issue: str | int | None = None,
        fileformat: str | None = None,
        alllangs: int = 0,
        booknum: int | None = None,
        track: int | None = None,
        docid: int | None = None,
    ) -> dict[str, Any]:
        """Query the GETPUBMEDIALINKS endpoint and return the parsed JSON payload."""
        params: dict[str, Any] = {
            "output": "json",
            "langwritten": langwritten,
            "alllangs": alllangs,
            "txtCMSLang": langwritten,
        }
        if pub:
            params["pub"] = pub
        if docid is not None:
            params["docid"] = int(docid)
        if issue is not None and str(issue).strip() and str(issue).strip() != "0":
            issue_str = str(issue).strip()
            if len(issue_str) == 8 and issue_str.endswith("00"):
                issue_str = issue_str[:-2]
            params["issue"] = issue_str
        if fileformat:
            params["fileformat"] = fileformat.upper()
        if booknum is not None:
            params["booknum"] = int(booknum)
        if track is not None:
            params["track"] = int(track)

        with self._build_client() as client:
            response = client.get(GETPUBMEDIALINKS_URL, params=params)
            response.raise_for_status()
            return response.json()

    def parse_media_items(
        self,
        payload: dict[str, Any],
        langwritten: str = DEFAULT_LANGUAGE,
        fileformat: str | None = None,
    ) -> list[MediaFileItem]:
        """Extract normalized MediaFileItem objects from a GETPUBMEDIALINKS JSON payload."""
        files_root = payload.get("files", {})
        lang_block = files_root.get(langwritten)
        if not lang_block and files_root:
            lang_block = next(iter(files_root.values()))
        if not isinstance(lang_block, dict):
            return []

        items: list[MediaFileItem] = []
        target_fmt = fileformat.upper() if fileformat else None

        for fmt, entries in lang_block.items():
            if target_fmt and fmt.upper() != target_fmt:
                continue
            if not isinstance(entries, list):
                continue
            for entry in entries:
                file_info = entry.get("file") or {}
                url = file_info.get("url")
                if not url:
                    continue
                items.append(
                    MediaFileItem(
                        title=entry.get("title") or payload.get("pubName") or "Untitled",
                        file_format=fmt.upper(),
                        url=url,
                        filesize=entry.get("filesize"),
                        checksum=file_info.get("checksum"),
                        mimetype=entry.get("mimetype"),
                        track=entry.get("track"),
                        duration=entry.get("duration"),
                        docid=entry.get("docid"),
                        label=entry.get("label"),
                    )
                )
        return items

    def get_available_files(
        self,
        pub: str | None = None,
        langwritten: str = DEFAULT_LANGUAGE,
        issue: str | int | None = None,
        fileformat: str | None = None,
        booknum: int | None = None,
        track: int | None = None,
        docid: int | None = None,
    ) -> tuple[dict[str, Any], list[MediaFileItem]]:
        payload = self.fetch_pub_media_links(
            pub=pub,
            langwritten=langwritten,
            issue=issue,
            fileformat=fileformat,
            booknum=booknum,
            track=track,
            docid=docid,
        )
        items = self.parse_media_items(
            payload=payload,
            langwritten=langwritten,
            fileformat=fileformat,
        )
        return payload, items

    # ==================== Mediator v1 Categories (VideoOnDemand / Audio / Subcategories) ====================
    @staticmethod
    def _pick_best_media_thumb(images: dict[str, Any]) -> str | None:
        if not isinstance(images, dict):
            return None
        for aspect in ("wss", "wsr", "lsr", "sqr", "sqs", "pnr"):
            group = images.get(aspect)
            if isinstance(group, dict):
                for size in ("md", "lg", "sm", "xs"):
                    url = group.get(size)
                    if url:
                        return str(url)
        return None

    @classmethod
    def _normalize_mediator_media_item(cls, item: dict[str, Any]) -> dict[str, Any] | None:
        raw_files = item.get("files") or []
        media_type = str(item.get("type") or "video").lower()
        is_audio = media_type == "audio"

        def _quality_rank(label: str) -> int:
            digits = "".join(ch for ch in str(label) if ch.isdigit())
            return int(digits) if digits else 0

        files_out: list[dict[str, Any]] = []
        seen_keys: set[str] = set()
        for f in raw_files:
            prog_url = f.get("progressiveDownloadURL")
            if not prog_url:
                continue
            mime = str(f.get("mimetype") or ("audio/mpeg" if is_audio else "video/mp4"))
            if "audio" in mime.lower():
                is_audio = True
            raw_label = str(f.get("label") or "").strip()
            label = raw_label or ("MP3" if is_audio else "MP4")
            dedup_key = f"{label}:{prog_url}" if is_audio else label
            if dedup_key in seen_keys:
                continue
            seen_keys.add(dedup_key)
            files_out.append(
                {
                    "label": label,
                    "url": prog_url,
                    "filesize": int(f.get("filesize") or 0),
                    "width": f.get("frameWidth"),
                    "height": f.get("frameHeight"),
                    "mimetype": mime,
                }
            )

        if not files_out:
            return None

        if not is_audio:
            files_out.sort(key=lambda x: _quality_rank(x["label"]), reverse=True)

        return {
            "guid": item.get("guid") or item.get("naturalKey") or "",
            "natural_key": item.get("naturalKey") or "",
            "media_type": "audio" if is_audio else "video",
            "title": item.get("title") or ("Аудиозапись" if is_audio else "Видео"),
            "description": item.get("description") or "",
            "duration": float(item.get("duration") or 0),
            "duration_formatted": item.get("durationFormattedHHMM")
            or item.get("durationFormattedMinSec")
            or "",
            "first_published": item.get("firstPublished") or "",
            "thumbnail_url": cls._pick_best_media_thumb(item.get("images") or {}),
            "files": files_out,
        }

    def get_mediator_category(
        self,
        category_key: str = "VideoOnDemand",
        lang: str = DEFAULT_LANGUAGE,
    ) -> dict[str, Any]:
        """
        Universal Mediator v1 client: fetches any Video or Audio category tree
        (`VideoOnDemand`, `LatestVideos`, `VODChildren`, `Audio`, `AudioOriginalSongs`, etc.)
        returning normalized subcategories and media items (video MP4 qualities or audio MP3 tracks).
        """
        url = MEDIATOR_CATEGORY_URL.format(
            lang=(lang or DEFAULT_LANGUAGE).strip() or DEFAULT_LANGUAGE,
            category_key=category_key,
        )
        with self._build_client() as client:
            response = client.get(url, params={"detailed": "1"})
            response.raise_for_status()
            payload = response.json()

        cat = payload.get("category") or {}
        raw_subcats = cat.get("subcategories") or []
        raw_media = cat.get("media") or []

        media_items: list[dict[str, Any]] = []
        for m in raw_media:
            norm = self._normalize_mediator_media_item(m)
            if norm:
                media_items.append(norm)

        subcategories: list[dict[str, Any]] = []
        for sc in raw_subcats:
            sc_thumb = self._pick_best_media_thumb(sc.get("images") or {})
            sc_media = sc.get("media") or []
            if not sc_thumb and sc_media:
                sc_thumb = self._pick_best_media_thumb(sc_media[0].get("images") or {})
            subcategories.append(
                {
                    "key": sc.get("key") or "",
                    "name": sc.get("name") or sc.get("key") or "",
                    "type": sc.get("type") or "container",
                    "description": sc.get("description") or "",
                    "thumbnail_url": sc_thumb,
                    "media_count": len(sc_media),
                }
            )

        cat_thumb = self._pick_best_media_thumb(cat.get("images") or {})
        if not cat_thumb and media_items:
            cat_thumb = media_items[0].get("thumbnail_url")

        return {
            "key": cat.get("key") or category_key,
            "name": cat.get("name") or category_key,
            "type": cat.get("type") or "container",
            "description": cat.get("description") or "",
            "thumbnail_url": cat_thumb,
            "subcategories": subcategories,
            "media": media_items,
        }

    def get_mediator_media_item(
        self,
        lank: str,
        lang: str = DEFAULT_LANGUAGE,
    ) -> dict[str, Any] | None:
        """Fetch a single video/audio item by its languageAgnosticNaturalKey (`lank`) from Mediator v1."""
        url = MEDIATOR_MEDIA_ITEM_URL.format(
            lang=(lang or DEFAULT_LANGUAGE).strip() or DEFAULT_LANGUAGE,
            lank=lank.strip(),
        )
        with self._build_client() as client:
            response = client.get(url)
            if response.status_code == 404:
                return None
            response.raise_for_status()
            payload = response.json()
        media_list = payload.get("media") or []
        if not media_list:
            return None
        return self._normalize_mediator_media_item(media_list[0])

    def fetch_latest_videos(
        self,
        langwritten: str = DEFAULT_LANGUAGE,
        limit: int = 24,
    ) -> list[dict[str, Any]]:
        """Fetch latest videos via get_mediator_category('LatestVideos')."""
        data = self.get_mediator_category(category_key="LatestVideos", lang=langwritten)
        return (data.get("media") or [])[:limit]

    # ==================== Publications Catalog v4 ====================
    def fetch_catalog_manifest(self) -> dict[str, Any]:
        with self._build_client() as client:
            response = client.get(CATALOG_MANIFEST_URL)
            response.raise_for_status()
            return response.json()

    def download_catalog_db(
        self,
        cache_dir: Path | str,
        revision: str | None = None,
    ) -> tuple[str, Path]:
        """Download and decompress official JW catalog.db.gz into cache_dir/catalog.db."""
        cache_path = Path(cache_dir)
        cache_path.mkdir(parents=True, exist_ok=True)

        if not revision:
            manifest = self.fetch_catalog_manifest()
            revision = str(manifest["current"])

        db_path = cache_path / "catalog.db"
        rev_file = cache_path / "catalog.rev"
        if db_path.is_file() and rev_file.is_file() and rev_file.read_text(encoding="utf-8").strip() == revision:
            return revision, db_path

        gz_url = CATALOG_DB_URL_TEMPLATE.format(rev=revision)
        gz_path = cache_path / "catalog.db.gz"
        self.download_file(gz_url, dest_path=gz_path)

        tmp_db = cache_path / "catalog.db.tmp"
        with gzip.open(gz_path, "rb") as src_gz, tmp_db.open("wb") as dst_db:
            while True:
                chunk = src_gz.read(1024 * 1024)
                if not chunk:
                    break
                dst_db.write(chunk)
        tmp_db.replace(db_path)
        gz_path.unlink(missing_ok=True)
        rev_file.write_text(revision, encoding="utf-8")
        return revision, db_path

    # ==================== Generic Stream Download & Cached Image Fetch ====================
    def download_file(
        self,
        url: str,
        dest_path: Path | str | None = None,
        progress_callback: ProgressCallback | None = None,
        chunk_size: int = 131072,
    ) -> Path:
        """Stream-download a file from `url` with optional progress reporting."""
        if dest_path is None:
            filename = url.rstrip("/").split("/")[-1].split("?")[0] or "download.bin"
            target = self.download_dir / filename
        else:
            target = Path(dest_path)

        target.parent.mkdir(parents=True, exist_ok=True)
        temp_target = target.with_suffix(target.suffix + ".part")

        with self._build_client(timeout=120.0) as client:
            with client.stream("GET", url) as response:
                response.raise_for_status()
                total_header = response.headers.get("Content-Length")
                total_bytes = int(total_header) if total_header and total_header.isdigit() else None
                downloaded = 0

                with temp_target.open("wb") as fh:
                    for chunk in response.iter_bytes(chunk_size=chunk_size):
                        if not chunk:
                            continue
                        fh.write(chunk)
                        downloaded += len(chunk)
                        if progress_callback:
                            progress_callback(downloaded, total_bytes)

        temp_target.replace(target)
        return target

    def fetch_cached_image(self, url: str, image_cache_dir: Path | str) -> tuple[Path, str]:
        """Fetch and disk-cache a remote JW CDN image honoring proxy settings."""
        parsed = urlparse(url)
        host = (parsed.hostname or "").lower()
        if parsed.scheme not in ("http", "https") or not any(
            host == allowed or host.endswith("." + allowed) for allowed in ALLOWED_IMAGE_HOSTS
        ):
            raise ValueError("Unsupported image host")

        cache_dir = Path(image_cache_dir)
        cache_dir.mkdir(parents=True, exist_ok=True)
        ext = Path(parsed.path).suffix.lower()
        if ext not in (".jpg", ".jpeg", ".png", ".webp"):
            ext = ".jpg"
        digest = hashlib.sha256(url.encode("utf-8")).hexdigest()[:24]
        cached_file = cache_dir / f"{digest}{ext}"
        mime = "image/png" if ext == ".png" else ("image/webp" if ext == ".webp" else "image/jpeg")

        if cached_file.is_file() and cached_file.stat().st_size > 0:
            return cached_file, mime

        with self._build_client(timeout=20.0) as client:
            resp = client.get(url)
            resp.raise_for_status()
            content_type = resp.headers.get("content-type", mime).split(";")[0].strip()
            cached_file.write_bytes(resp.content)
            return cached_file, content_type
