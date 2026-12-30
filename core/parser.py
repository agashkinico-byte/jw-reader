"""
core/parser.py — Unpacks, inspects, and reads .jwpub archives and their internal SQLite databases.
Supports AES-128-CBC + zlib decoding of Document/Footnote/DatedText blobs, TOC tree extraction,
weekly meeting document lookup, and media URL rewriting.
"""

from __future__ import annotations

import datetime
import hashlib
import json
import re
import sqlite3
import zipfile
import zlib
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

try:
    from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes
    _HAS_CRYPTOGRAPHY = True
except ImportError:
    Cipher = algorithms = modes = None  # type: ignore[assignment]
    _HAS_CRYPTOGRAPHY = False

# Pure-Python FIPS-197 AES-128-CBC decryptor fallback (used on 32/64-bit Linux Mint without compiled cryptography)
_AES_SBOX = (
    0x63,0x7c,0x77,0x7b,0xf2,0x6b,0x6f,0xc5,0x30,0x01,0x67,0x2b,0xfe,0xd7,0xab,0x76,
    0xca,0x82,0xc9,0x7d,0xfa,0x59,0x47,0xf0,0xad,0xd4,0xa2,0xaf,0x9c,0xa4,0x72,0xc0,
    0xb7,0xfd,0x93,0x26,0x36,0x3f,0xf7,0xcc,0x34,0xa5,0xe5,0xf1,0x71,0xd8,0x31,0x15,
    0x04,0xc7,0x23,0xc3,0x18,0x96,0x05,0x9a,0x07,0x12,0x80,0xe2,0xeb,0x27,0xb2,0x75,
    0x09,0x83,0x2c,0x1a,0x1b,0x6e,0x5a,0xa0,0x52,0x3b,0xd6,0xb3,0x29,0xe3,0x2f,0x84,
    0x53,0xd1,0x00,0xed,0x20,0xfc,0xb1,0x5b,0x6a,0xcb,0xbe,0x39,0x4a,0x4c,0x58,0xcf,
    0xd0,0xef,0xaa,0xfb,0x43,0x4d,0x33,0x85,0x45,0xf9,0x02,0x7f,0x50,0x3c,0x9f,0xa8,
    0x51,0xa3,0x40,0x8f,0x92,0x9d,0x38,0xf5,0xbc,0xb6,0xda,0x21,0x10,0xff,0xf3,0xd2,
    0xcd,0x0c,0x13,0xec,0x5f,0x97,0x44,0x17,0xc4,0xa7,0x7e,0x3d,0x64,0x5d,0x19,0x73,
    0x60,0x81,0x4f,0xdc,0x22,0x2a,0x90,0x88,0x46,0xee,0xb8,0x14,0xde,0x5e,0x0b,0xdb,
    0xe0,0x32,0x3a,0x0a,0x49,0x06,0x24,0x5c,0xc2,0xd3,0xac,0x62,0x91,0x95,0xe4,0x79,
    0xe7,0xc8,0x37,0x6d,0x8d,0xd5,0x4e,0xa9,0x6c,0x56,0xf4,0xea,0x65,0x7a,0xae,0x08,
    0xba,0x78,0x25,0x2e,0x1c,0xa6,0xb4,0xc6,0xe8,0xdd,0x74,0x1f,0x4b,0xbd,0x8b,0x8a,
    0x70,0x3e,0xb5,0x66,0x48,0x03,0xf6,0x0e,0x61,0x35,0x57,0xb9,0x86,0xc1,0x1d,0x9e,
    0xe1,0xf8,0x98,0x11,0x69,0xd9,0x8e,0x94,0x9b,0x1e,0x87,0xe9,0xce,0x55,0x28,0xdf,
    0x8c,0xa1,0x89,0x0d,0xbf,0xe6,0x42,0x68,0x41,0x99,0x2d,0x0f,0xb0,0x54,0xbb,0x16,
)
_AES_INV_SBOX = tuple(_AES_SBOX.index(i) for i in range(256))
_AES_RCON = (0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1B, 0x36)


def _gmul(a: int, b: int) -> int:
    p = 0
    for _ in range(8):
        if b & 1:
            p ^= a
        hi = a & 0x80
        a = (a << 1) & 0xFF
        if hi:
            a ^= 0x1B
        b >>= 1
    return p


_GMUL9 = tuple(_gmul(i, 9) for i in range(256))
_GMUL11 = tuple(_gmul(i, 11) for i in range(256))
_GMUL13 = tuple(_gmul(i, 13) for i in range(256))
_GMUL14 = tuple(_gmul(i, 14) for i in range(256))


def _aes128_expand_key(key: bytes) -> list[bytes]:
    w = list(key)
    for r in range(10):
        t0, t1, t2, t3 = _AES_SBOX[w[-3]] ^ _AES_RCON[r], _AES_SBOX[w[-2]], _AES_SBOX[w[-1]], _AES_SBOX[w[-4]]
        for i, tb in enumerate((t0, t1, t2, t3)):
            w.append(w[-16] ^ tb)
        for _ in range(12):
            w.append(w[-16] ^ w[-4])
    return [bytes(w[i : i + 16]) for i in range(0, 176, 16)]


def _aes128_decrypt_block(block: bytes, rkeys: list[bytes]) -> bytes:
    inv = _AES_INV_SBOX
    s = [block[i] ^ rkeys[10][i] for i in range(16)]
    for rnd in range(9, 0, -1):
        # InvShiftRows + InvSubBytes
        s = [
            inv[s[0]],  inv[s[13]], inv[s[10]], inv[s[7]],
            inv[s[4]],  inv[s[1]],  inv[s[14]], inv[s[11]],
            inv[s[8]],  inv[s[5]],  inv[s[2]],  inv[s[15]],
            inv[s[12]], inv[s[9]],  inv[s[6]],  inv[s[3]],
        ]
        rk = rkeys[rnd]
        s = [s[i] ^ rk[i] for i in range(16)]
        # InvMixColumns
        ns = [0] * 16
        for c in range(0, 16, 4):
            a0, a1, a2, a3 = s[c], s[c + 1], s[c + 2], s[c + 3]
            ns[c]     = _GMUL14[a0] ^ _GMUL11[a1] ^ _GMUL13[a2] ^ _GMUL9[a3]
            ns[c + 1] = _GMUL9[a0]  ^ _GMUL14[a1] ^ _GMUL11[a2] ^ _GMUL13[a3]
            ns[c + 2] = _GMUL13[a0] ^ _GMUL9[a1]  ^ _GMUL14[a2] ^ _GMUL11[a3]
            ns[c + 3] = _GMUL11[a0] ^ _GMUL13[a1] ^ _GMUL9[a2]  ^ _GMUL14[a3]
        s = ns
    # Final round
    rk0 = rkeys[0]
    return bytes((
        inv[s[0]] ^ rk0[0],   inv[s[13]] ^ rk0[1],  inv[s[10]] ^ rk0[2],  inv[s[7]] ^ rk0[3],
        inv[s[4]] ^ rk0[4],   inv[s[1]] ^ rk0[5],   inv[s[14]] ^ rk0[6],  inv[s[11]] ^ rk0[7],
        inv[s[8]] ^ rk0[8],   inv[s[5]] ^ rk0[9],   inv[s[2]] ^ rk0[10],  inv[s[15]] ^ rk0[11],
        inv[s[12]] ^ rk0[12], inv[s[9]] ^ rk0[13],  inv[s[6]] ^ rk0[14],  inv[s[3]] ^ rk0[15],
    ))


def _aes128_cbc_decrypt_pure(key: bytes, iv: bytes, data: bytes) -> bytes:
    rkeys = _aes128_expand_key(key)
    out = bytearray(len(data))
    prev = iv
    for off in range(0, len(data), 16):
        blk = data[off : off + 16]
        dec = _aes128_decrypt_block(blk, rkeys)
        for i in range(16):
            out[off + i] = dec[i] ^ prev[i]
        prev = blk
    return bytes(out)


def _aes128_cbc_decrypt(key: bytes, iv: bytes, data: bytes) -> bytes:
    if _HAS_CRYPTOGRAPHY and Cipher is not None:
        cipher = Cipher(algorithms.AES(key), modes.CBC(iv))
        decryptor = cipher.decryptor()
        return decryptor.update(data) + decryptor.finalize()
    return _aes128_cbc_decrypt_pure(key, iv, data)

_JWPUB_XOR_KEY = bytes.fromhex(
    "11cbb5587e32846d4c26790c633da289f66fe5842a3a585ce1bc3a294af5ada7"
)

_MEDIA_SRC_RE = re.compile(r'jwpub-media://([^"\'\s<>]+)', re.IGNORECASE)
_SAFE_FOLDER_RE = re.compile(r"[^A-Za-z0-9._-]+")
_MEPS_DOC_LINK_RE = re.compile(r'jwpub://p/[^:/]+:(\d+)', re.IGNORECASE)
_VERSE_ID_RE = re.compile(r'id="v(\d+)-(\d+)-(\d+)(?:-\d+)?"')


@dataclass
class TableSchemaInfo:
    name: str
    sql: str
    row_count: int
    columns: list[dict[str, Any]] = field(default_factory=list)


@dataclass
class JwpubInspection:
    jwpub_path: Path
    extracted_dir: Path
    outer_entries: list[str]
    manifest: dict[str, Any]
    inner_entries: list[str]
    db_path: Path | None
    tables: list[TableSchemaInfo] = field(default_factory=list)
    publication_row: dict[str, Any] = field(default_factory=dict)
    sample_documents: list[dict[str, Any]] = field(default_factory=list)


class JwpubParser:
    """Extracts .jwpub packages, reads metadata, TOC, DatedText, and decodes article HTML."""

    def __init__(self, library_root: Path | str) -> None:
        self.library_root = Path(library_root).resolve()
        self.library_root.mkdir(parents=True, exist_ok=True)

    @staticmethod
    def read_manifest(jwpub_path: Path | str) -> dict[str, Any]:
        src = Path(jwpub_path).resolve()
        if not src.is_file():
            raise FileNotFoundError(f"JWPUB file not found: {src}")
        with zipfile.ZipFile(src, "r") as zf:
            if "manifest.json" in zf.namelist():
                return json.loads(zf.read("manifest.json").decode("utf-8"))
        return {}

    @staticmethod
    def compute_folder_name(manifest: dict[str, Any], fallback_stem: str) -> str:
        pub = manifest.get("publication") or {}
        symbol = (
            pub.get("symbol")
            or pub.get("uniqueSymbol")
            or pub.get("undatedSymbol")
            or fallback_stem
        )
        issue_id = pub.get("issueId") or pub.get("issueTagNumber") or 0
        year = pub.get("year") or 0
        lang = pub.get("language")
        lang_part = f"L{lang}" if lang is not None else "L0"

        if issue_id and int(issue_id) != 0:
            issue_str = str(issue_id)
            if len(issue_str) == 8 and issue_str.endswith("00"):
                issue_str = issue_str[:-2]
            raw = f"{symbol}_{lang_part}_{issue_str}"
        elif year:
            raw = f"{symbol}_{lang_part}_{year}"
        else:
            raw = f"{symbol}_{lang_part}"

        return _SAFE_FOLDER_RE.sub("_", raw).strip("_") or fallback_stem

    @staticmethod
    def resolve_cover_file(contents_dir: Path, manifest: dict[str, Any]) -> Path | None:
        pub = manifest.get("publication") or {}
        images = pub.get("images") or []

        def _rank(img: dict[str, Any]) -> tuple[int, int]:
            img_type = img.get("type", "")
            width = int(img.get("width") or 0)
            if img_type == "c":
                return (0, -width)
            if img_type == "t":
                return (1, -width)
            if img_type == "lsr":
                return (2, -width)
            return (3, -width)

        for img in sorted(images, key=_rank):
            fname = img.get("fileName")
            if fname:
                candidate = contents_dir / fname
                if candidate.is_file():
                    return candidate

        for pattern in ("*_cvr.jpg", "*_cvr.png", "*_sqr*.jpg", "*.jpg", "*.png"):
            matches = sorted(contents_dir.glob(pattern))
            if matches:
                return matches[0]
        return None

    def extract(
        self,
        jwpub_path: Path | str,
        target_dir: Path | str | None = None,
    ) -> tuple[Path, list[str], dict[str, Any], list[str], Path | None]:
        src = Path(jwpub_path).resolve()
        if not src.is_file():
            raise FileNotFoundError(f"JWPUB file not found: {src}")

        manifest = self.read_manifest(src)
        if target_dir is None:
            folder_name = self.compute_folder_name(manifest, src.stem)
            out_dir = self.library_root / folder_name
        else:
            out_dir = Path(target_dir).resolve()

        out_dir.mkdir(parents=True, exist_ok=True)

        with zipfile.ZipFile(src, "r") as outer_zip:
            outer_entries = outer_zip.namelist()
            outer_zip.extractall(out_dir)

        manifest_path = out_dir / "manifest.json"
        if manifest_path.is_file():
            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))

        contents_dir = out_dir / "contents_unpacked"
        contents_dir.mkdir(parents=True, exist_ok=True)
        inner_entries: list[str] = []

        contents_zip_path = out_dir / "contents"
        if contents_zip_path.is_file() and zipfile.is_zipfile(contents_zip_path):
            with zipfile.ZipFile(contents_zip_path, "r") as inner_zip:
                inner_entries = inner_zip.namelist()
                inner_zip.extractall(contents_dir)

        db_path = self._find_sqlite_db(contents_dir) or self._find_sqlite_db(out_dir)
        return out_dir, outer_entries, manifest, inner_entries, db_path

    @staticmethod
    def _find_sqlite_db(directory: Path) -> Path | None:
        for candidate in sorted(directory.rglob("*.db")):
            if candidate.is_file():
                return candidate
        return None

    @staticmethod
    def derive_publication_key_iv(
        meps_language_index: int,
        symbol: str,
        year: int,
        issue_tag_number: int = 0,
    ) -> tuple[bytes, bytes]:
        if issue_tag_number and int(issue_tag_number) != 0:
            card = f"{meps_language_index}_{symbol}_{year}_{issue_tag_number}"
        else:
            card = f"{meps_language_index}_{symbol}_{year}"
        digest = hashlib.sha256(card.encode("utf-8")).digest()
        xored = bytes(a ^ b for a, b in zip(digest, _JWPUB_XOR_KEY))
        return xored[:16], xored[16:]

    @classmethod
    def decode_content_blob(
        cls,
        blob: bytes | str | None,
        meps_language_index: int | None = None,
        symbol: str | None = None,
        year: int | None = None,
        issue_tag_number: int = 0,
    ) -> tuple[str, str]:
        if blob is None:
            return ("null", "")
        if isinstance(blob, str):
            return ("plain_text_utf8", blob)

        try:
            text = blob.decode("utf-8")
            if "<" in text or text.isprintable():
                return ("raw_utf8_bytes", text)
        except UnicodeDecodeError:
            pass

        try:
            decompressed = zlib.decompress(blob)
            return ("zlib_utf8", decompressed.decode("utf-8", errors="replace"))
        except Exception:
            pass

        if (
            meps_language_index is not None
            and symbol is not None
            and year is not None
            and len(blob) >= 16
            and len(blob) % 16 == 0
        ):
            candidates = [(meps_language_index, symbol, year, int(issue_tag_number or 0))]
            if issue_tag_number:
                candidates.append((meps_language_index, symbol, year, 0))
            for lang_idx, sym, yr, issue_tag in candidates:
                try:
                    key, iv = cls.derive_publication_key_iv(lang_idx, sym, yr, issue_tag)
                    padded = _aes128_cbc_decrypt(key, iv, blob)
                    pad_len = padded[-1]
                    if 1 <= pad_len <= 16 and padded.endswith(bytes([pad_len]) * pad_len):
                        decrypted = padded[:-pad_len]
                    else:
                        decrypted = padded
                    decompressed = zlib.decompress(decrypted)
                    return (
                        f"aes128_cbc_zlib (card={lang_idx}_{sym}_{yr}"
                        + (f"_{issue_tag}" if issue_tag else "")
                        + ")",
                        decompressed.decode("utf-8", errors="replace"),
                    )
                except Exception:
                    continue

        return (f"unknown_binary ({len(blob)} bytes, hex={blob[:16].hex()})", "")

    @staticmethod
    def _read_pub_crypto_meta(conn: sqlite3.Connection) -> tuple[int | None, str | None, int | None, int]:
        row = conn.execute(
            "SELECT MepsLanguageIndex, Symbol, Year, IssueTagNumber FROM Publication LIMIT 1"
        ).fetchone()
        if not row:
            return (None, None, None, 0)
        return (
            row["MepsLanguageIndex"],
            row["Symbol"],
            row["Year"],
            int(row["IssueTagNumber"] or 0),
        )

    @classmethod
    def get_dated_text(
        cls,
        db_path: Path | str,
        target_date: datetime.date,
        media_url_prefix: str = "",
    ) -> dict[str, Any] | None:
        """
        Extract the DatedText HTML entry matching `target_date` (e.g. Daily Text from es26).
        """
        date_int = int(target_date.strftime("%Y%m%d"))
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }
            if "DatedText" not in tables:
                return None

            row = conn.execute(
                "SELECT DatedTextId, DocumentId, Link, FirstDateOffset, LastDateOffset, Caption, Content "
                "FROM DatedText WHERE FirstDateOffset <= ? AND LastDateOffset >= ? "
                "ORDER BY DatedTextId ASC LIMIT 1",
                (date_int, date_int),
            ).fetchone()
            if not row:
                return None

            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            _, html = cls.decode_content_blob(
                row["Content"],
                meps_language_index=lang_idx,
                symbol=symbol,
                year=year,
                issue_tag_number=issue_tag,
            )
            if media_url_prefix:
                prefix = media_url_prefix.rstrip("/")
                html = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", html)

            return {
                "dated_text_id": int(row["DatedTextId"]),
                "document_id": int(row["DocumentId"]) if row["DocumentId"] is not None else None,
                "first_date": int(row["FirstDateOffset"]),
                "last_date": int(row["LastDateOffset"]),
                "caption": row["Caption"] or "",
                "html": html,
            }
        finally:
            conn.close()

    @classmethod
    def find_week_document(
        cls,
        db_path: Path | str,
        target_date: datetime.date,
    ) -> dict[str, Any] | None:
        """
        Find the DocumentId & title corresponding to `target_date`'s week inside a
        Watchtower Study (`w`) or Meeting Workbook (`mwb`) database.
        """
        date_int = int(target_date.strftime("%Y%m%d"))
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }
            if "DatedText" not in tables or "Document" not in tables:
                return None

            row = conn.execute(
                "SELECT DatedTextId, DocumentId, Link, FirstDateOffset, LastDateOffset, Caption, Content "
                "FROM DatedText WHERE FirstDateOffset <= ? AND LastDateOffset >= ? "
                "ORDER BY DatedTextId ASC LIMIT 1",
                (date_int, date_int),
            ).fetchone()
            if not row:
                return None

            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            _, dt_html = cls.decode_content_blob(
                row["Content"],
                meps_language_index=lang_idx,
                symbol=symbol,
                year=year,
                issue_tag_number=issue_tag,
            )

            resolved_doc_id = int(row["DocumentId"]) if row["DocumentId"] is not None else None
            # In Watchtower Study, DatedText points to TOC (Class='68') and its HTML links to the study article via MepsDocumentId
            if dt_html:
                m = _MEPS_DOC_LINK_RE.search(dt_html)
                if m:
                    meps_id = int(m.group(1))
                    target_doc = conn.execute(
                        "SELECT DocumentId, Title, ContextTitle FROM Document WHERE MepsDocumentId = ? LIMIT 1",
                        (meps_id,),
                    ).fetchone()
                    if target_doc:
                        return {
                            "document_id": int(target_doc["DocumentId"]),
                            "title": target_doc["Title"] or "",
                            "context_title": target_doc["ContextTitle"] or "",
                            "first_date": int(row["FirstDateOffset"]),
                            "last_date": int(row["LastDateOffset"]),
                        }

            if resolved_doc_id is not None:
                doc_row = conn.execute(
                    "SELECT DocumentId, Title, ContextTitle FROM Document WHERE DocumentId = ? LIMIT 1",
                    (resolved_doc_id,),
                ).fetchone()
                if doc_row:
                    return {
                        "document_id": int(doc_row["DocumentId"]),
                        "title": doc_row["Title"] or "",
                        "context_title": doc_row["ContextTitle"] or "",
                        "first_date": int(row["FirstDateOffset"]),
                        "last_date": int(row["LastDateOffset"]),
                    }
            return None
        finally:
            conn.close()

    @classmethod
    def get_toc(cls, db_path: Path | str) -> dict[str, Any]:
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }

            doc_meta: dict[int, dict[str, Any]] = {}
            ordered_docs: list[int] = []
            if "Document" in tables:
                for d in conn.execute(
                    "SELECT DocumentId, MepsDocumentId, Class, Title, TocTitle, ContextTitle, Subtitle "
                    "FROM Document ORDER BY DocumentId ASC"
                ).fetchall():
                    doc_id = int(d["DocumentId"])
                    ordered_docs.append(doc_id)
                    doc_meta[doc_id] = {
                        "document_id": doc_id,
                        "meps_document_id": d["MepsDocumentId"],
                        "class": str(d["Class"] or ""),
                        "title": d["TocTitle"] or d["Title"] or f"Документ {doc_id}",
                        "context_title": d["ContextTitle"] or "",
                        "subtitle": d["Subtitle"] or "",
                    }

            tree_roots: list[dict[str, Any]] = []
            flat_doc_ids: list[int] = []

            if "PublicationViewItem" in tables:
                rows = conn.execute(
                    "SELECT PublicationViewItemId, ParentPublicationViewItemId, Title, DefaultDocumentId "
                    "FROM PublicationViewItem ORDER BY PublicationViewItemId ASC"
                ).fetchall()

                nodes: dict[int, dict[str, Any]] = {}
                for r in rows:
                    item_id = int(r["PublicationViewItemId"])
                    parent_id = int(r["ParentPublicationViewItemId"])
                    doc_id = int(r["DefaultDocumentId"]) if r["DefaultDocumentId"] is not None else -1
                    meta = doc_meta.get(doc_id, {})
                    node = {
                        "id": item_id,
                        "parent_id": parent_id,
                        "title": r["Title"] or meta.get("title") or f"Раздел {item_id}",
                        "context_title": meta.get("context_title", ""),
                        "document_id": doc_id if doc_id >= 0 else None,
                        "children": [],
                    }
                    nodes[item_id] = node

                for node in nodes.values():
                    pid = node["parent_id"]
                    if pid in nodes:
                        nodes[pid]["children"].append(node)
                    else:
                        tree_roots.append(node)

                if len(tree_roots) == 1 and tree_roots[0]["document_id"] is None and tree_roots[0]["children"]:
                    tree_roots = tree_roots[0]["children"]

                def _collect_ids(items: list[dict[str, Any]]) -> None:
                    for it in items:
                        if it["document_id"] is not None and it["document_id"] not in flat_doc_ids:
                            flat_doc_ids.append(it["document_id"])
                        _collect_ids(it["children"])

                _collect_ids(tree_roots)

            if not tree_roots and ordered_docs:
                for doc_id in ordered_docs:
                    meta = doc_meta[doc_id]
                    tree_roots.append(
                        {
                            "id": doc_id,
                            "parent_id": -1,
                            "title": meta["title"],
                            "context_title": meta["context_title"],
                            "document_id": doc_id,
                            "children": [],
                        }
                    )
                flat_doc_ids = list(ordered_docs)

            default_doc_id = flat_doc_ids[0] if flat_doc_ids else None
            if len(flat_doc_ids) > 1:
                first_meta = doc_meta.get(flat_doc_ids[0], {})
                if first_meta.get("class") == "39":
                    for cand in flat_doc_ids:
                        if doc_meta.get(cand, {}).get("class") not in ("39", "68"):
                            default_doc_id = cand
                            break

            return {
                "items": tree_roots,
                "flat_doc_ids": flat_doc_ids,
                "default_doc_id": default_doc_id,
            }
        finally:
            conn.close()

    @classmethod
    def get_document(
        cls,
        db_path: Path | str,
        document_id: int,
        media_url_prefix: str,
    ) -> dict[str, Any]:
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            doc_cols = {
                c[1] for c in conn.execute("PRAGMA table_info(Document)").fetchall()
            }
            sel_subtitle = "Subtitle" if "Subtitle" in doc_cols else "'' AS Subtitle"
            sel_ctx = "ContextTitle" if "ContextTitle" in doc_cols else "'' AS ContextTitle"
            sel_class = "Class" if "Class" in doc_cols else "'' AS Class"
            doc = conn.execute(
                f"SELECT DocumentId, MepsDocumentId, {sel_class}, Title, {sel_subtitle}, {sel_ctx}, Content "
                "FROM Document WHERE DocumentId = ?",
                (document_id,),
            ).fetchone()
            if not doc:
                raise KeyError(f"DocumentId {document_id} not found")

            _, html = cls.decode_content_blob(
                doc["Content"],
                meps_language_index=lang_idx,
                symbol=symbol,
                year=year,
                issue_tag_number=issue_tag,
            )

            prefix = media_url_prefix.rstrip("/")
            html = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", html)

            footnotes: dict[str, str] = {}
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }
            if "Footnote" in tables:
                fn_rows = conn.execute(
                    "SELECT FootnoteIndex, Content FROM Footnote WHERE DocumentId = ? ORDER BY FootnoteIndex",
                    (document_id,),
                ).fetchall()
                for fn in fn_rows:
                    _, fn_html = cls.decode_content_blob(
                        fn["Content"],
                        meps_language_index=lang_idx,
                        symbol=symbol,
                        year=year,
                        issue_tag_number=issue_tag,
                    )
                    fn_html = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", fn_html)
                    footnotes[str(fn["FootnoteIndex"])] = fn_html

            all_ids = [
                int(r[0])
                for r in conn.execute(
                    "SELECT DocumentId FROM Document ORDER BY DocumentId ASC"
                ).fetchall()
            ]
            prev_id = next_id = None
            if document_id in all_ids:
                idx = all_ids.index(document_id)
                if idx > 0:
                    prev_id = all_ids[idx - 1]
                if idx < len(all_ids) - 1:
                    next_id = all_ids[idx + 1]

            return {
                "document_id": int(doc["DocumentId"]),
                "meps_document_id": doc["MepsDocumentId"],
                "class": str(doc["Class"] or ""),
                "title": doc["Title"] or f"Документ {document_id}",
                "subtitle": doc["Subtitle"] or "",
                "context_title": doc["ContextTitle"] or "",
                "html": html,
                "footnotes": footnotes,
                "prev_doc_id": prev_id,
                "next_doc_id": next_id,
            }
        finally:
            conn.close()

    @classmethod
    def find_document_by_meps_id(
        cls,
        db_path: Path | str,
        meps_document_id: int,
        media_url_prefix: str = "",
    ) -> dict[str, Any] | None:
        """Find and decode a Document by its MepsDocumentId inside a publication SQLite DB."""
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }
            if "Document" not in tables:
                return None
            cols = {c[1] for c in conn.execute("PRAGMA table_info(Document)").fetchall()}
            if "MepsDocumentId" not in cols:
                return None
            has_ch = "ChapterNumber" in cols
            sel = "DocumentId, ChapterNumber" if has_ch else "DocumentId"
            row = conn.execute(
                f"SELECT {sel} FROM Document WHERE MepsDocumentId = ? LIMIT 1",
                (meps_document_id,),
            ).fetchone()
            if not row:
                return None
            doc_id = int(row["DocumentId"])
            chapter_num = row["ChapterNumber"] if has_ch else None
        finally:
            conn.close()

        doc = cls.get_document(db_path, doc_id, media_url_prefix=media_url_prefix)
        doc["chapter_number"] = chapter_num
        return doc

    @classmethod
    def find_song_document(
        cls,
        db_path: Path | str,
        song_number: int,
        media_url_prefix: str = "",
    ) -> dict[str, Any] | None:
        """Find a song inside sjj by ChapterNumber or MepsDocumentId."""
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            row = conn.execute(
                "SELECT DocumentId, ChapterNumber FROM Document "
                "WHERE ChapterNumber = ? OR MepsDocumentId = ? LIMIT 1",
                (song_number, 1102016800 + song_number),
            ).fetchone()
            if not row:
                return None
            doc_id = int(row["DocumentId"])
        finally:
            conn.close()
        doc = cls.get_document(db_path, doc_id, media_url_prefix=media_url_prefix)
        doc["song_number"] = song_number
        return doc

    # ==================== Bible Reader (BibleBook / BibleChapter / BibleVerse) ====================
    @classmethod
    def get_bible_books(cls, db_path: Path | str) -> list[dict[str, Any]]:
        """List all 66 books from a Bible JWPUB database with chapter counts and intro document IDs."""
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            tables = {
                r[0]
                for r in conn.execute(
                    "SELECT name FROM sqlite_master WHERE type='table'"
                ).fetchall()
            }
            if "BibleBook" not in tables or "BibleChapter" not in tables:
                return []

            counts = {
                int(r["BookNumber"]): int(r["cnt"])
                for r in conn.execute(
                    "SELECT BookNumber, COUNT(*) as cnt FROM BibleChapter GROUP BY BookNumber"
                ).fetchall()
            }
            rows = conn.execute(
                "SELECT BibleBookId, BookDocumentId, IntroDocumentId, OutlineDocumentId, "
                "BookDisplayTitle, ChapterDisplayTitle, HasCommentary "
                "FROM BibleBook ORDER BY BibleBookId ASC"
            ).fetchall()

            books: list[dict[str, Any]] = []
            for r in rows:
                bnum = int(r["BibleBookId"])
                books.append(
                    {
                        "book_number": bnum,
                        "display_title": r["BookDisplayTitle"] or r["ChapterDisplayTitle"] or f"Книга {bnum}",
                        "chapter_title": r["ChapterDisplayTitle"] or r["BookDisplayTitle"] or f"Книга {bnum}",
                        "chapter_count": counts.get(bnum, 0),
                        "intro_doc_id": int(r["IntroDocumentId"]) if r["IntroDocumentId"] is not None else None,
                        "outline_doc_id": int(r["OutlineDocumentId"]) if r["OutlineDocumentId"] is not None else None,
                        "book_doc_id": int(r["BookDocumentId"]) if r["BookDocumentId"] is not None else None,
                    }
                )
            return books
        finally:
            conn.close()

    @classmethod
    def get_bible_verses(
        cls,
        db_path: Path | str,
        book_num: int,
        chapter_num: int,
        verse_start: int | None = None,
        verse_end: int | None = None,
    ) -> dict[str, Any]:
        """Extract exact verses (or entire chapter verses) from BibleBook / BibleChapter / BibleVerse."""
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            book = conn.execute(
                "SELECT BookDisplayTitle, ChapterDisplayTitle FROM BibleBook WHERE BibleBookId = ? LIMIT 1",
                (book_num,),
            ).fetchone()
            ch = conn.execute(
                "SELECT FirstVerseId, LastVerseId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1",
                (book_num, chapter_num),
            ).fetchone()
            if not ch:
                raise KeyError(f"Глава {book_num}:{chapter_num} не найдена в Библии")

            rows = conn.execute(
                "SELECT BibleVerseId, Label, Content FROM BibleVerse "
                "WHERE BibleVerseId BETWEEN ? AND ? ORDER BY BibleVerseId ASC",
                (ch["FirstVerseId"], ch["LastVerseId"]),
            ).fetchall()

            verses: list[dict[str, Any]] = []
            for r in rows:
                _, vhtml = cls.decode_content_blob(
                    r["Content"],
                    meps_language_index=lang_idx,
                    symbol=symbol,
                    year=year,
                    issue_tag_number=issue_tag,
                )
                m = _VERSE_ID_RE.search(vhtml)
                vnum = int(m.group(3)) if m else None
                if vnum is None:
                    continue
                if verse_start is not None:
                    v_hi = verse_end if verse_end is not None else verse_start
                    if vnum < verse_start or vnum > v_hi:
                        continue
                verses.append(
                    {
                        "verse_id": int(r["BibleVerseId"]),
                        "book": book_num,
                        "chapter": chapter_num,
                        "verse": vnum,
                        "html": vhtml,
                    }
                )

            return {
                "book": book_num,
                "chapter": chapter_num,
                "book_title": (book["ChapterDisplayTitle"] or book["BookDisplayTitle"]) if book else f"Книга {book_num}",
                "verses": verses,
            }
        finally:
            conn.close()

    @classmethod
    def get_bible_chapter(
        cls,
        db_path: Path | str,
        book_num: int,
        chapter_num: int,
        media_url_prefix: str = "",
    ) -> dict[str, Any]:
        """Decode a full BibleChapter with its footnotes and marginal parallel references."""
        conn = sqlite3.connect(db_path)
        conn.row_factory = sqlite3.Row
        try:
            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            book = conn.execute(
                "SELECT BibleBookId, BookDisplayTitle, ChapterDisplayTitle, IntroDocumentId, OutlineDocumentId "
                "FROM BibleBook WHERE BibleBookId = ? LIMIT 1",
                (book_num,),
            ).fetchone()
            if not book:
                raise KeyError(f"Книга Библии #{book_num} не найдена")

            ch = conn.execute(
                "SELECT * FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1",
                (book_num, chapter_num),
            ).fetchone()
            if not ch:
                raise KeyError(f"Глава {book_num}:{chapter_num} не найдена")

            total_chapters = conn.execute(
                "SELECT COUNT(*) FROM BibleChapter WHERE BookNumber = ?", (book_num,)
            ).fetchone()[0]

            prefix = media_url_prefix.rstrip("/")
            parts: list[str] = []
            for col in ("PreContent", "Content", "PostContent"):
                if ch[col]:
                    _, decoded = cls.decode_content_blob(
                        ch[col],
                        meps_language_index=lang_idx,
                        symbol=symbol,
                        year=year,
                        issue_tag_number=issue_tag,
                    )
                    if prefix:
                        decoded = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", decoded)
                    parts.append(decoded)
            full_html = "\n".join(parts)

            # Decode footnotes for this chapter
            footnotes: dict[str, str] = {}
            if ch["FirstFootnoteId"] is not None and ch["LastFootnoteId"] is not None:
                fn_rows = conn.execute(
                    "SELECT FootnoteIndex, Content FROM Footnote "
                    "WHERE FootnoteId BETWEEN ? AND ? ORDER BY FootnoteId ASC",
                    (ch["FirstFootnoteId"], ch["LastFootnoteId"]),
                ).fetchall()
                for fn in fn_rows:
                    _, fn_html = cls.decode_content_blob(
                        fn["Content"],
                        meps_language_index=lang_idx,
                        symbol=symbol,
                        year=year,
                        issue_tag_number=issue_tag,
                    )
                    if prefix:
                        fn_html = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", fn_html)
                    footnotes[str(fn["FootnoteIndex"])] = fn_html

            # Decode marginal cross-references (BlockNumber -> list of target verses)
            marginals: dict[str, list[dict[str, Any]]] = {}
            if ch["FirstBibleCitationId"] is not None and ch["LastBibleCitationId"] is not None:
                cit_rows = conn.execute(
                    "SELECT BlockNumber, FirstBibleVerseId, LastBibleVerseId "
                    "FROM BibleCitation "
                    "WHERE BibleCitationId BETWEEN ? AND ? "
                    "ORDER BY BlockNumber ASC, ElementNumber ASC",
                    (ch["FirstBibleCitationId"], ch["LastBibleCitationId"]),
                ).fetchall()

                # Collect unique verse IDs to decode in one batch
                needed_ids: set[int] = set()
                for cr in cit_rows:
                    if cr["FirstBibleVerseId"] is not None and cr["LastBibleVerseId"] is not None:
                        lo, hi = int(cr["FirstBibleVerseId"]), int(cr["LastBibleVerseId"])
                        for vid in range(lo, min(hi + 1, lo + 8)):
                            needed_ids.add(vid)

                verse_cache: dict[int, tuple[int, int, int, str]] = {}
                if needed_ids:
                    placeholders = ",".join("?" for _ in needed_ids)
                    for vr in conn.execute(
                        f"SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId IN ({placeholders})",
                        list(needed_ids),
                    ).fetchall():
                        _, vh = cls.decode_content_blob(
                            vr["Content"],
                            meps_language_index=lang_idx,
                            symbol=symbol,
                            year=year,
                            issue_tag_number=issue_tag,
                        )
                        m = _VERSE_ID_RE.search(vh)
                        if m:
                            verse_cache[int(vr["BibleVerseId"])] = (
                                int(m.group(1)),
                                int(m.group(2)),
                                int(m.group(3)),
                                vh,
                            )

                book_titles = {
                    int(b["BibleBookId"]): (b["ChapterDisplayTitle"] or b["BookDisplayTitle"] or f"Книга {b['BibleBookId']}")
                    for b in conn.execute("SELECT BibleBookId, BookDisplayTitle, ChapterDisplayTitle FROM BibleBook").fetchall()
                }

                for cr in cit_rows:
                    if cr["BlockNumber"] is None or cr["FirstBibleVerseId"] is None:
                        continue
                    lo = int(cr["FirstBibleVerseId"])
                    hi = int(cr["LastBibleVerseId"] if cr["LastBibleVerseId"] is not None else lo)
                    entries = [verse_cache[v] for v in range(lo, min(hi + 1, lo + 8)) if v in verse_cache]
                    if not entries:
                        continue
                    b0, c0, v0, _ = entries[0]
                    _, _, v1, _ = entries[-1]
                    bname = book_titles.get(b0, f"Книга {b0}")
                    ref_label = f"{bname} {c0}:{v0}" if v0 == v1 else f"{bname} {c0}:{v0}–{v1}"
                    marginals.setdefault(str(cr["BlockNumber"]), []).append(
                        {
                            "book": b0,
                            "chapter": c0,
                            "verse_start": v0,
                            "verse_end": v1,
                            "label": ref_label,
                            "verses": [{"verse": e[2], "html": e[3]} for e in entries],
                        }
                    )

            # Prev / next chapter (across books too)
            prev_ch = next_ch = None
            if chapter_num > 1:
                prev_ch = {"book": book_num, "chapter": chapter_num - 1}
            elif book_num > 1:
                prev_max = conn.execute(
                    "SELECT MAX(ChapterNumber) FROM BibleChapter WHERE BookNumber = ?", (book_num - 1,)
                ).fetchone()[0]
                if prev_max:
                    prev_ch = {"book": book_num - 1, "chapter": int(prev_max)}

            if chapter_num < total_chapters:
                next_ch = {"book": book_num, "chapter": chapter_num + 1}
            elif book_num < 66:
                has_next = conn.execute(
                    "SELECT 1 FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = 1", (book_num + 1,)
                ).fetchone()
                if has_next:
                    next_ch = {"book": book_num + 1, "chapter": 1}

            return {
                "book": book_num,
                "chapter": chapter_num,
                "book_title": book["BookDisplayTitle"] or book["ChapterDisplayTitle"],
                "chapter_title": book["ChapterDisplayTitle"] or book["BookDisplayTitle"],
                "total_chapters": int(total_chapters),
                "intro_doc_id": int(book["IntroDocumentId"]) if book["IntroDocumentId"] is not None else None,
                "html": full_html,
                "footnotes": footnotes,
                "marginals": marginals,
                "prev_chapter": prev_ch,
                "next_chapter": next_ch,
            }
        finally:
            conn.close()

    @classmethod
    def get_bible_verse_study_data(
        cls,
        bible_db_path: Path | str,
        book_num: int,
        chapter_num: int,
        verse_num: int,
        bible_media_prefix: str = "",
        rsg_db_path: Path | str | None = None,
    ) -> dict[str, Any]:
        """
        Extract complete study materials for a clicked Bible verse:
        1) Study Notes (nwtsty VerseCommentary + Footnotes + Parallel BibleCitations)
        2) Research Guide (rsg) references for this specific verse
        3) Research Guide (rsg) references for the entire chapter
        """
        conn = sqlite3.connect(bible_db_path)
        conn.row_factory = sqlite3.Row
        try:
            lang_idx, symbol, year, issue_tag = cls._read_pub_crypto_meta(conn)
            book = conn.execute(
                "SELECT BookDisplayTitle, ChapterDisplayTitle FROM BibleBook WHERE BibleBookId = ? LIMIT 1",
                (book_num,),
            ).fetchone()
            ch = conn.execute(
                "SELECT FirstVerseId, LastVerseId FROM BibleChapter WHERE BookNumber = ? AND ChapterNumber = ? LIMIT 1",
                (book_num, chapter_num),
            ).fetchone()
            if not ch:
                raise KeyError(f"Chapter {book_num}:{chapter_num} not found")

            first_vid = int(ch["FirstVerseId"])
            last_vid = int(ch["LastVerseId"])

            # Locate exact BibleVerseId for verse_num inside chapter
            target_vid: int | None = None
            verse_html = ""
            vid_to_vnum: dict[int, int] = {}
            for vr in conn.execute(
                "SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId BETWEEN ? AND ? ORDER BY BibleVerseId ASC",
                (first_vid, last_vid),
            ).fetchall():
                _, vh = cls.decode_content_blob(
                    vr["Content"], lang_idx, symbol, year, issue_tag
                )
                m = _VERSE_ID_RE.search(vh)
                if m:
                    vn = int(m.group(3))
                    vid_to_vnum[int(vr["BibleVerseId"])] = vn
                    if vn == verse_num:
                        target_vid = int(vr["BibleVerseId"])
                        verse_html = vh

            if target_vid is None:
                raise KeyError(f"Verse {book_num}:{chapter_num}:{verse_num} not found")

            tables = {
                r[0]
                for r in conn.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()
            }
            prefix = bible_media_prefix.rstrip("/")

            # 1a. Study Notes from nwtsty VerseCommentary
            study_notes: list[dict[str, Any]] = []
            if "VerseCommentary" in tables and "VerseCommentaryMap" in tables:
                for row in conn.execute(
                    """
                    SELECT vc.VerseCommentaryId, vc.Label, vc.Content
                    FROM VerseCommentaryMap vcm
                    JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
                    WHERE vcm.BibleVerseId = ?
                    ORDER BY vc.VerseCommentaryId ASC
                    """,
                    (target_vid,),
                ).fetchall():
                    _, note_html = cls.decode_content_blob(
                        row["Content"], lang_idx, symbol, year, issue_tag
                    )
                    if prefix:
                        note_html = _MEDIA_SRC_RE.sub(lambda m: f"{prefix}/{m.group(1)}", note_html)
                    study_notes.append(
                        {
                            "id": int(row["VerseCommentaryId"]),
                            "label": row["Label"] or "",
                            "html": note_html,
                        }
                    )

            # 1b. Footnotes for this verse
            footnotes: list[str] = []
            if "Footnote" in tables:
                for fn in conn.execute(
                    "SELECT Content FROM Footnote WHERE BibleVerseId = ? ORDER BY FootnoteId ASC",
                    (target_vid,),
                ).fetchall():
                    _, fn_html = cls.decode_content_blob(
                        fn["Content"], lang_idx, symbol, year, issue_tag
                    )
                    if fn_html:
                        footnotes.append(fn_html)

            # 1c. Parallel Bible references for this verse
            parallel_refs: list[dict[str, Any]] = []
            if "BibleCitation" in tables:
                cit_rows = conn.execute(
                    """
                    SELECT FirstBibleVerseId, LastBibleVerseId
                    FROM BibleCitation
                    WHERE BibleVerseId = ? AND FirstBibleVerseId IS NOT NULL
                    ORDER BY BlockNumber ASC, ElementNumber ASC
                    LIMIT 25
                    """,
                    (target_vid,),
                ).fetchall()
                needed: set[int] = set()
                for cr in cit_rows:
                    lo = int(cr["FirstBibleVerseId"])
                    hi = int(cr["LastBibleVerseId"] if cr["LastBibleVerseId"] is not None else lo)
                    for vid in range(lo, min(hi + 1, lo + 5)):
                        needed.add(vid)
                vcache: dict[int, tuple[int, int, int, str]] = {}
                if needed:
                    ph = ",".join("?" for _ in needed)
                    for vr in conn.execute(
                        f"SELECT BibleVerseId, Content FROM BibleVerse WHERE BibleVerseId IN ({ph})",
                        list(needed),
                    ).fetchall():
                        _, vh = cls.decode_content_blob(vr["Content"], lang_idx, symbol, year, issue_tag)
                        m = _VERSE_ID_RE.search(vh)
                        if m:
                            vcache[int(vr["BibleVerseId"])] = (int(m.group(1)), int(m.group(2)), int(m.group(3)), vh)
                book_titles = {
                    int(b["BibleBookId"]): (b["ChapterDisplayTitle"] or b["BookDisplayTitle"] or f"Book {b['BibleBookId']}")
                    for b in conn.execute("SELECT BibleBookId, BookDisplayTitle, ChapterDisplayTitle FROM BibleBook").fetchall()
                }
                seen_labels: set[str] = set()
                for cr in cit_rows:
                    lo = int(cr["FirstBibleVerseId"])
                    hi = int(cr["LastBibleVerseId"] if cr["LastBibleVerseId"] is not None else lo)
                    entries = [vcache[v] for v in range(lo, min(hi + 1, lo + 5)) if v in vcache]
                    if not entries:
                        continue
                    b0, c0, v0, _ = entries[0]
                    _, _, v1, _ = entries[-1]
                    bname = book_titles.get(b0, f"Book {b0}")
                    lbl = f"{bname} {c0}:{v0}" if v0 == v1 else f"{bname} {c0}:{v0}–{v1}"
                    if lbl in seen_labels:
                        continue
                    seen_labels.add(lbl)
                    parallel_refs.append(
                        {
                            "book": b0,
                            "chapter": c0,
                            "verse_start": v0,
                            "label": lbl,
                            "verses": [{"verse": e[2], "html": e[3]} for e in entries],
                        }
                    )
        finally:
            conn.close()

        # 2 & 3. Research Guide (rsg) — Verse entries AND Whole Chapter entries
        rsg_verse_entries: list[dict[str, Any]] = []
        rsg_chapter_entries: list[dict[str, Any]] = []
        if rsg_db_path and Path(rsg_db_path).is_file():
            rconn = sqlite3.connect(rsg_db_path)
            rconn.row_factory = sqlite3.Row
            try:
                rlang, rsym, ryr, rissue = cls._read_pub_crypto_meta(rconn)
                rtables = {
                    r[0]
                    for r in rconn.execute("SELECT name FROM sqlite_master WHERE type='table'").fetchall()
                }
                if "VerseCommentary" in rtables and "VerseCommentaryMap" in rtables:
                    # Exact verse
                    for row in rconn.execute(
                        """
                        SELECT vc.VerseCommentaryId, vc.Label, vc.Content
                        FROM VerseCommentaryMap vcm
                        JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
                        WHERE vcm.BibleVerseId = ?
                        ORDER BY vc.VerseCommentaryId ASC
                        """,
                        (target_vid,),
                    ).fetchall():
                        _, h = cls.decode_content_blob(row["Content"], rlang, rsym, ryr, rissue)
                        rsg_verse_entries.append(
                            {
                                "verse": verse_num,
                                "label": f"{chapter_num}:{verse_num}",
                                "html": h,
                            }
                        )

                    # Whole chapter
                    for row in rconn.execute(
                        """
                        SELECT vcm.BibleVerseId, vc.Label, vc.Content
                        FROM VerseCommentaryMap vcm
                        JOIN VerseCommentary vc ON vc.VerseCommentaryId = vcm.VerseCommentaryId
                        WHERE vcm.BibleVerseId BETWEEN ? AND ?
                        ORDER BY vcm.BibleVerseId ASC, vc.VerseCommentaryId ASC
                        """,
                        (first_vid, last_vid),
                    ).fetchall():
                        _, h = cls.decode_content_blob(row["Content"], rlang, rsym, ryr, rissue)
                        vn = vid_to_vnum.get(int(row["BibleVerseId"]), 0)
                        rsg_chapter_entries.append(
                            {
                                "verse": vn,
                                "label": f"{chapter_num}:{vn}" if vn else f"{chapter_num}",
                                "html": h,
                            }
                        )
            finally:
                rconn.close()

        book_name = (book["ChapterDisplayTitle"] or book["BookDisplayTitle"]) if book else f"Book {book_num}"
        return {
            "book": book_num,
            "chapter": chapter_num,
            "verse": verse_num,
            "bible_verse_id": target_vid,
            "book_title": book_name,
            "reference": f"{book_name} {chapter_num}:{verse_num}",
            "verse_html": verse_html,
            "study_notes": study_notes,
            "footnotes": footnotes,
            "parallel_refs": parallel_refs,
            "rsg_verse_entries": rsg_verse_entries,
            "rsg_chapter_entries": rsg_chapter_entries,
        }

    def inspect(
        self,
        jwpub_path: Path | str,
        target_dir: Path | str | None = None,
    ) -> JwpubInspection:
        extracted_dir, outer_entries, manifest, inner_entries, db_path = self.extract(
            jwpub_path, target_dir=target_dir
        )

        tables: list[TableSchemaInfo] = []
        publication_row: dict[str, Any] = {}
        sample_documents: list[dict[str, Any]] = []

        if db_path and db_path.is_file():
            conn = sqlite3.connect(db_path)
            conn.row_factory = sqlite3.Row
            try:
                table_rows = conn.execute(
                    "SELECT name, sql FROM sqlite_master WHERE type='table' ORDER BY name"
                ).fetchall()

                for tr in table_rows:
                    tname = tr["name"]
                    tsql = tr["sql"] or ""
                    count = conn.execute(f'SELECT COUNT(*) FROM "{tname}"').fetchone()[0]
                    col_rows = conn.execute(f'PRAGMA table_info("{tname}")').fetchall()
                    columns = [
                        {
                            "name": c["name"],
                            "type": c["type"],
                            "notnull": bool(c["notnull"]),
                            "pk": bool(c["pk"]),
                        }
                        for c in col_rows
                    ]
                    tables.append(
                        TableSchemaInfo(
                            name=tname,
                            sql=tsql,
                            row_count=count,
                            columns=columns,
                        )
                    )

                table_names = {t.name for t in tables}

                if "Publication" in table_names:
                    pub = conn.execute("SELECT * FROM Publication LIMIT 1").fetchone()
                    if pub:
                        publication_row = {
                            k: (f"<BLOB {len(v)} bytes>" if isinstance(v, bytes) else v)
                            for k, v in dict(pub).items()
                        }

                if "Document" in table_names:
                    doc_rows = conn.execute(
                        "SELECT DocumentId, MepsDocumentId, Class, Title, Subtitle, Content FROM Document LIMIT 5"
                    ).fetchall()

                    meps_lang = publication_row.get("MepsLanguageIndex")
                    symbol = publication_row.get("Symbol") or publication_row.get("KeySymbol")
                    year = publication_row.get("Year")
                    issue_tag = int(publication_row.get("IssueTagNumber") or 0)

                    for dr in doc_rows:
                        fmt, decoded = self.decode_content_blob(
                            dr["Content"],
                            meps_language_index=meps_lang,
                            symbol=symbol,
                            year=year,
                            issue_tag_number=issue_tag,
                        )
                        sample_documents.append(
                            {
                                "DocumentId": dr["DocumentId"],
                                "MepsDocumentId": dr["MepsDocumentId"],
                                "Class": dr["Class"],
                                "Title": dr["Title"],
                                "Subtitle": dr["Subtitle"],
                                "raw_size": len(dr["Content"]) if dr["Content"] else 0,
                                "storage_format": fmt,
                                "decoded_preview": decoded[:400],
                            }
                        )
            finally:
                conn.close()

        return JwpubInspection(
            jwpub_path=Path(jwpub_path).resolve(),
            extracted_dir=extracted_dir,
            outer_entries=outer_entries,
            manifest=manifest,
            inner_entries=inner_entries,
            db_path=db_path,
            tables=tables,
            publication_row=publication_row,
            sample_documents=sample_documents,
        )
