"""
build_portable.py — Builds a fully self-contained, Smart-App-Control-friendly
Windows Portable distribution (`dist/JW_Reader_Portable_Windows.zip`) using the
official digitally signed Python Embeddable Package (`python-3.12.8-embed-amd64.zip`).

Because it runs on official signed PSF binaries (`runtime\\pythonw.exe main.py`)
instead of an unsigned PyInstaller bootloader `.exe`, Windows 11 Smart App Control
will not block execution, and users do NOT need Python installed on their PC.
"""

from __future__ import annotations

import argparse
import os
import shutil
import subprocess
import sys
import urllib.request
import zipfile
from pathlib import Path

ROOT_DIR = Path(__file__).resolve().parent
DIST_DIR = ROOT_DIR / "dist"
PORTABLE_DIR = ROOT_DIR / "dist_portable"
CACHE_DIR = ROOT_DIR / "build" / "portable_cache"

PYTHON_VERSION = "3.12.8"
PYTHON_MAJOR_MINOR = "312"
EMBED_ZIP_NAME = f"python-{PYTHON_VERSION}-embed-amd64.zip"
EMBED_URL = f"https://www.python.org/ftp/python/{PYTHON_VERSION}/{EMBED_ZIP_NAME}"
GET_PIP_URL = "https://bootstrap.pypa.io/get-pip.py"
OUTPUT_ZIP = DIST_DIR / "JW_Reader_Portable_Windows.zip"

LAUNCHER_BAT = """@echo off
cd /d "%~dp0"
start "" "runtime\\pythonw.exe" main.py
exit
"""


def _download_file(url: str, dest: Path) -> Path:
    dest.parent.mkdir(parents=True, exist_ok=True)
    if dest.is_file() and dest.stat().st_size > 0:
        print(f"[portable] Using cached {dest.name}")
        return dest
    print(f"[portable] Downloading {url} ...")
    req = urllib.request.Request(url, headers={"User-Agent": "JW-Reader-Builder/1.0"})
    with urllib.request.urlopen(req, timeout=120) as resp, dest.open("wb") as out:
        shutil.copyfileobj(resp, out)
    print(f"[portable] Saved {dest.name} ({dest.stat().st_size / 1048576:.2f} MB)")
    return dest


def _ensure_icons() -> None:
    try:
        from build import generate_icons

        generate_icons(force=False)
    except Exception as exc:
        print(f"[portable] Icon check skipped: {exc}")


def _copy_app_sources(target_dir: Path) -> None:
    """Copy main.py, core/, and ui/ into dist_portable/ (excluding __pycache__)."""
    shutil.copy2(ROOT_DIR / "main.py", target_dir / "main.py")
    ignore = shutil.ignore_patterns("__pycache__", "*.pyc", "*.pyo", ".DS_Store")
    shutil.copytree(ROOT_DIR / "core", target_dir / "core", ignore=ignore)
    shutil.copytree(ROOT_DIR / "ui", target_dir / "ui", ignore=ignore)
    print("[portable] Copied main.py, core/, and ui/")


def _patch_pth_file(runtime_dir: Path) -> None:
    """Enable `import site` and add `..` (app root) + `Lib\\site-packages` to python312._pth."""
    pth_candidates = list(runtime_dir.glob("python*._pth"))
    if not pth_candidates:
        pth_file = runtime_dir / f"python{PYTHON_MAJOR_MINOR}._pth"
    else:
        pth_file = pth_candidates[0]

    lines = [
        f"python{PYTHON_MAJOR_MINOR}.zip",
        ".",
        "..",
        "Lib\\site-packages",
        "",
        "# Enable site-packages for embedded portable runtime",
        "import site",
        "",
    ]
    pth_file.write_text("\n".join(lines), encoding="utf-8")
    print(f"[portable] Configured {pth_file.name} (enabled site-packages + app root '..')")


def _install_dependencies(runtime_dir: Path) -> None:
    """Bootstrap pip inside runtime/ and install requirements.txt into runtime/Lib/site-packages/."""
    python_exe = runtime_dir / "python.exe"
    if not python_exe.is_file():
        raise FileNotFoundError(f"Embedded python.exe not found in {runtime_dir}")

    get_pip_path = _download_file(GET_PIP_URL, CACHE_DIR / "get-pip.py")

    env = os.environ.copy()
    env.pop("PYTHONPATH", None)
    env.pop("PYTHONHOME", None)
    env["PYTHONUTF8"] = "1"

    print("[portable] Bootstrapping pip inside embedded runtime ...")
    subprocess.run(
        [str(python_exe), str(get_pip_path), "--no-warn-script-location"],
        cwd=str(runtime_dir),
        env=env,
        check=True,
    )

    # Embedded Python ignores PYTHONPATH due to ._pth, so sdist packages like proxy_tools
    # need setuptools + wheel installed directly and --no-build-isolation.
    print("[portable] Installing build helpers (setuptools, wheel) ...")
    subprocess.run(
        [
            str(python_exe),
            "-m",
            "pip",
            "install",
            "--no-cache-dir",
            "--no-warn-script-location",
            "setuptools",
            "wheel",
        ],
        cwd=str(runtime_dir),
        env=env,
        check=True,
    )

    print("[portable] Installing requirements.txt into runtime\\Lib\\site-packages ...")
    subprocess.run(
        [
            str(python_exe),
            "-m",
            "pip",
            "install",
            "--no-cache-dir",
            "--no-warn-script-location",
            "--no-build-isolation",
            "-r",
            str(ROOT_DIR / "requirements.txt"),
        ],
        cwd=str(runtime_dir),
        env=env,
        check=True,
    )

    # Remove build-only packages to keep the portable ZIP lean
    subprocess.run(
        [str(python_exe), "-m", "pip", "uninstall", "-y", "setuptools", "wheel", "pip"],
        cwd=str(runtime_dir),
        env=env,
        check=False,
    )


def _cleanup_runtime_bloat(portable_dir: Path) -> None:
    """Remove __pycache__ folders to keep the portable ZIP compact and clean."""
    removed = 0
    for cache_dir in list(portable_dir.rglob("__pycache__")):
        if cache_dir.is_dir():
            shutil.rmtree(cache_dir, ignore_errors=True)
            removed += 1
    print(f"[portable] Cleaned {removed} __pycache__ directories")


def _pack_zip(portable_dir: Path, zip_path: Path) -> Path:
    zip_path.parent.mkdir(parents=True, exist_ok=True)
    if zip_path.exists():
        zip_path.unlink()

    print(f"[portable] Packing {zip_path.name} ...")
    with zipfile.ZipFile(zip_path, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=6) as zf:
        for item in sorted(portable_dir.rglob("*")):
            if item.is_file():
                arcname = Path("JW_Reader_Portable") / item.relative_to(portable_dir)
                zf.write(item, arcname.as_posix())

    size_mb = zip_path.stat().st_size / (1024 * 1024)
    print(f"[portable] SUCCESS! Portable archive ready:")
    print(f"           Path: {zip_path}")
    print(f"           Size: {size_mb:.2f} MB")
    return zip_path


def build_portable(clean: bool = True) -> Path:
    _ensure_icons()

    if clean and PORTABLE_DIR.exists():
        shutil.rmtree(PORTABLE_DIR)
    PORTABLE_DIR.mkdir(parents=True, exist_ok=True)

    runtime_dir = PORTABLE_DIR / "runtime"
    runtime_dir.mkdir(parents=True, exist_ok=True)

    embed_zip = _download_file(EMBED_URL, CACHE_DIR / EMBED_ZIP_NAME)
    print(f"[portable] Extracting {embed_zip.name} into {runtime_dir} ...")
    with zipfile.ZipFile(embed_zip, "r") as zf:
        zf.extractall(runtime_dir)

    _patch_pth_file(runtime_dir)
    _install_dependencies(runtime_dir)
    _copy_app_sources(PORTABLE_DIR)

    # Create Windows launcher JW_Reader.bat
    bat_path = PORTABLE_DIR / "JW_Reader.bat"
    bat_path.write_text(LAUNCHER_BAT, encoding="ascii", newline="\r\n")
    print(f"[portable] Created launcher: {bat_path.name}")

    _cleanup_runtime_bloat(PORTABLE_DIR)
    return _pack_zip(PORTABLE_DIR, OUTPUT_ZIP)


def main() -> int:
    parser = argparse.ArgumentParser(description="Build Windows Portable JW Reader ZIP (signed Python Embeddable)")
    parser.add_argument("--no-clean", action="store_true", help="Do not delete existing dist_portable/ before build")
    args = parser.parse_args()
    build_portable(clean=not args.no_clean)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
