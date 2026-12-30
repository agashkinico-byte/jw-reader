"""
build.py — Universal cross-platform release builder for JW Reader.
Auto-detects Windows or Linux, generates application icons (`ui/icon.ico` & `ui/icon.png`)
via Pillow if missing, and builds a single autonomous executable in `dist/`:
  - Windows: `dist/JW_Reader.exe`
  - Linux:   `dist/JW_Reader`
"""

from __future__ import annotations

import argparse
import os
import platform
import shutil
import subprocess
import sys
from pathlib import Path

ROOT_DIR = Path(__file__).resolve().parent
UI_DIR = ROOT_DIR / "ui"
DIST_DIR = ROOT_DIR / "dist"
BUILD_DIR = ROOT_DIR / "build"
SPEC_FILE = ROOT_DIR / "JW_Reader.spec"
ICON_ICO = UI_DIR / "icon.ico"
ICON_PNG = UI_DIR / "icon.png"


def generate_icons(force: bool = False) -> None:
    """Generate clean JW Library-inspired square icons (`ui/icon.png` + multi-size `ui/icon.ico`)."""
    if not force and ICON_ICO.is_file() and ICON_PNG.is_file():
        print(f"[icons] Using existing icons: {ICON_ICO.name}, {ICON_PNG.name}")
        return

    try:
        from PIL import Image, ImageDraw, ImageFont
    except ImportError:
        print("[icons] WARNING: Pillow not installed; skipping icon generation.")
        return

    UI_DIR.mkdir(parents=True, exist_ok=True)
    size = 512
    img = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    draw = ImageDraw.Draw(img)

    # Signature JW Reader royal blue rounded tile (#4A6DA7) with subtle plum bottom accent (#5B3C88)
    margin = 20
    radius = 96
    draw.rounded_rectangle(
        [margin, margin, size - margin, size - margin],
        radius=radius,
        fill=(74, 109, 167, 255),
    )
    # Subtle top-left gloss highlight band
    draw.rounded_rectangle(
        [margin + 12, margin + 12, size - margin - 12, size // 2 + 20],
        radius=radius - 14,
        fill=(89, 126, 187, 110),
    )
    # Subtle inner border
    draw.rounded_rectangle(
        [margin, margin, size - margin, size - margin],
        radius=radius,
        outline=(255, 255, 255, 65),
        width=6,
    )
    # Bottom open-book accent bar in warm plum-gold
    bar_w = 240
    bar_h = 16
    bar_x = (size - bar_w) // 2
    bar_y = size - 108
    draw.rounded_rectangle(
        [bar_x, bar_y, bar_x + bar_w, bar_y + bar_h],
        radius=8,
        fill=(255, 255, 255, 210),
    )

    # Load bold sans-serif font across Windows / Linux
    font_candidates = [
        "C:/Windows/Fonts/segoeuib.ttf",
        "C:/Windows/Fonts/arialbd.ttf",
        "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf",
        "/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf",
        "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf",
    ]
    font = None
    for fp in font_candidates:
        if Path(fp).is_file():
            try:
                font = ImageFont.truetype(fp, 215)
                break
            except Exception:
                pass
    if font is None:
        font = ImageFont.load_default()

    text = "JW"
    bbox = draw.textbbox((0, 0), text, font=font)
    tw = bbox[2] - bbox[0]
    th = bbox[3] - bbox[1]
    tx = (size - tw) / 2 - bbox[0]
    ty = (size - th) / 2 - bbox[1] - 26

    # Soft drop shadow + crisp white letters
    draw.text((tx, ty + 6), text, font=font, fill=(32, 48, 82, 140))
    draw.text((tx, ty), text, font=font, fill=(255, 255, 255, 255))

    # Save 256x256 PNG (for Linux) and multi-resolution ICO (for Windows)
    img_256 = img.resize((256, 256), Image.Resampling.LANCZOS)
    img_256.save(ICON_PNG, format="PNG")
    img.save(
        ICON_ICO,
        format="ICO",
        sizes=[(16, 16), (24, 24), (32, 32), (48, 48), (64, 64), (128, 128), (256, 256)],
    )
    print(f"[icons] Generated {ICON_ICO} and {ICON_PNG}")


def build_release(use_cli_args: bool = False, clean: bool = True) -> Path:
    os_name = platform.system()
    is_windows = os_name.lower() == "windows"
    print(f"[build] Target OS: {os_name} ({platform.machine()})")
    print(f"[build] Python: {sys.executable}")

    generate_icons(force=False)

    if clean:
        for d in (BUILD_DIR, DIST_DIR):
            if d.is_dir():
                shutil.rmtree(d, ignore_errors=True)

    if not use_cli_args and SPEC_FILE.is_file():
        cmd = [
            sys.executable,
            "-m",
            "PyInstaller",
            "--clean",
            "--noconfirm",
            str(SPEC_FILE),
        ]
    else:
        sep = ";" if is_windows else ":"
        icon_path = ICON_ICO if is_windows else ICON_PNG
        cmd = [
            sys.executable,
            "-m",
            "PyInstaller",
            "--clean",
            "--noconfirm",
            "--onefile",
            "--noconsole",
            "--name",
            "JW_Reader",
            "--add-data",
            f"{UI_DIR}{sep}ui",
            "--collect-data",
            "certifi",
            "--collect-submodules",
            "uvicorn",
        ]
        if is_windows:
            cmd += ["--collect-all", "webview", "--collect-all", "clr_loader", "--collect-all", "pythonnet"]
        else:
            # On Linux, exclude GTK/Qt/tkinter/webview so the binary stays lean and never conflicts with host .so libs
            for exc_mod in ("gi", "PyQt5", "PyQt6", "PySide6", "tkinter", "webview"):
                cmd += ["--exclude-module", exc_mod]
        if icon_path.is_file():
            cmd += ["--icon", str(icon_path)]
        hidden = [
            "fastapi",
            "starlette",
            "uvicorn",
            "sqlite3",
            "certifi",
            "httpx",
            "httpcore",
            "socksio",
            "cryptography",
            "bs4",
            "anyio",
            "h11",
            "pydantic",
        ]
        if is_windows:
            hidden.append("webview")
        for imp in hidden:
            cmd += ["--hidden-import", imp]
        cmd.append(str(ROOT_DIR / "main.py"))

    print("[build] Running:", " ".join(cmd))
    env = os.environ.copy()
    env.setdefault("PYTHONUTF8", "1")
    subprocess.run(cmd, cwd=str(ROOT_DIR), env=env, check=True)

    expected = DIST_DIR / ("JW_Reader.exe" if is_windows else "JW_Reader")
    if not expected.is_file():
        raise FileNotFoundError(f"Expected built executable not found: {expected}")

    size_mb = expected.stat().st_size / (1024 * 1024)
    print(f"\n[build] SUCCESS! Standalone release built:")
    print(f"        Path: {expected}")
    print(f"        Size: {size_mb:.2f} MB")
    return expected


def main() -> int:
    parser = argparse.ArgumentParser(description="Build standalone or portable JW Reader release")
    parser.add_argument("--portable", action="store_true", help="Build Windows Portable ZIP with signed Python Embeddable")
    parser.add_argument("--regen-icons", action="store_true", help="Force regenerate ui/icon.ico and ui/icon.png")
    parser.add_argument("--no-clean", action="store_true", help="Keep previous build/ and dist/ directories")
    parser.add_argument("--cli", action="store_true", help="Pass PyInstaller flags directly instead of JW_Reader.spec")
    args = parser.parse_args()

    if args.regen_icons:
        generate_icons(force=True)
    if args.portable:
        from build_portable import build_portable

        build_portable(clean=not args.no_clean)
        return 0
    build_release(use_cli_args=args.cli, clean=not args.no_clean)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
