# JW Reader

## 🇬🇧 English — JW Reader v1.0.0 (Pure Go, Clean Native App Window)

An ultra-lightweight, standalone cross-platform desktop client inspired by **JW Library** for **Windows**, **macOS** (Intel Sierra 10.12+ & Apple Silicon M1–M4), and **Linux** (32-bit & 64-bit) — powered by pure **Go (`CGO_ENABLED=0`)** with embedded UI and SQLite.  
No Python, no installation, no command prompt — all your files stay neatly organized in a single folder.

### ⬇ Download Latest Release

👉 **[Download JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Operating System | Package | Quick Start |
| :--- | :--- | :--- |
| **Windows** *(8 / 8.1 / 10 / 11, 64-bit)* | [`JW_Reader_Windows_x64.zip`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Extract the **`JW_Reader`** folder anywhere and double-click **`JW_Reader.exe`**. All data stays inside `JW_Reader\library\`. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`JW_Reader_macOS_AppleSilicon.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Open `.dmg`, drag **`JW_Reader.app`** to **Applications** (first run: Right-click → **Open**). |
| **macOS Intel** *(Sierra 10.12 – Sonoma 14)* | [`JW_Reader_macOS_Intel.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Open `.dmg`, drag **`JW_Reader.app`** to **Applications** (first run: Right-click → **Open**). |
| **Linux 64-bit** *(Mint, Ubuntu, Debian, Arch, Fedora)* | [`JW_Reader_Linux_x64.tar.gz`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Extract **`JW_Reader`** folder and run **`JW_Reader`** (or `./install_shortcut.sh` for a Desktop & Menu icon). Opens in a clean chromeless app window (even with Firefox on Linux Mint!). |
| **Linux 32-bit / Older PCs** | [`JW_Reader_Linux_x86_32bit.tar.gz`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Extract **`JW_Reader`** folder and run `./install_shortcut.sh` or `./JW_Reader --lite`. |

### ✨ Features
- **Meeting Multimedia Panel, Subtitles (CC) & Second-Display Projector (`/projector`):** High-res article images, meeting videos & songs with **Download All Meeting Media**, **WebVTT Subtitles (`CC`)**, **Always-On-Top Operator Video Control Bar**, **Other Songs (`1–164`)** (Lyrics Video / Instrumental / Vocal), auto-detected second screen, **Yeartext** idle screen, and **Black Screen**.
- **Personal Study & Playlists:** 5-color highlighter, auto-saved study answers, `#tags`, and **Playlists** (songs `sjj`, local photos & videos, reordering, and Second-Display presentation).
- **Home, Study Bible (`nwtsty`) + 3-Block Research Guide (`rsg`), Unified Library, Multilingual UI & HTTP/SOCKS5 Proxy.**

---

## 🇷🇺 Русский — JW Reader v1.0.0 (чистый Go, аккуратная папка и красивое окно приложения)

Сверхлёгкий автономный кроссплатформенный клиент в стиле **JW Library** для **Windows**, **macOS** (Intel Sierra 10.12+ и Apple Silicon M1–M4) и **Linux** (32-bit и 64-bit), написанный на чистом **Go (`CGO_ENABLED=0`)**.  
Не требует установки Python и не открывает окно командной строки — все рабочие файлы аккуратно хранятся в одной папке.

### ⬇ Скачать последнюю версию

👉 **[Скачать JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Операционная система | Архив / Образ | Быстрый запуск |
| :--- | :--- | :--- |
| **Windows** *(8 / 8.1 / 10 / 11, 64-bit)* | [`JW_Reader_Windows_x64.zip`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Распакуйте папку **`JW_Reader`** в любое место и запустите **`JW_Reader.exe`** двойным кликом. Все данные хранятся в `JW_Reader\library\`. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`JW_Reader_macOS_AppleSilicon.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg`, перетащите **`JW_Reader.app`** в **Программы (Applications)** (первый запуск: Правый клик → **Открыть**). |
| **macOS Intel** *(от Sierra 10.12 до Sonoma 14)* | [`JW_Reader_macOS_Intel.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg`, перетащите **`JW_Reader.app`** в **Программы (Applications)** (первый запуск: Правый клик → **Открыть**). |
| **Linux 64-bit** *(Linux Mint, Ubuntu, Debian, Arch, Fedora)* | [`JW_Reader_Linux_x64.tar.gz`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Распакуйте папку **`JW_Reader`** и запустите **`JW_Reader`** (или `./install_shortcut.sh` для ярлыка в меню и на Рабочем столе). Открывается в чистом окне без вкладок браузера даже на Firefox в Linux Mint! |
| **Linux 32-bit / старые ПК** | [`JW_Reader_Linux_x86_32bit.tar.gz`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Распакуйте папку **`JW_Reader`** и запустите `./install_shortcut.sh` или `./JW_Reader --lite`. |

### ✨ Основные возможности
- **Панель «Мультимедиа», Субтитры (`CC`) и Второй монитор (`/projector`):** все фото, видео и песни встречи с кнопкой **«Скачать все медиа к встрече»**, **субтитры (`CC`)**, **плавающая панель управления видео поверх главного экрана**, **«Другие песни» (`1–164`)**, автоопределение второго экрана, **Годовой текст** и **Чёрный экран**.
- **Личное изучение и Плейлисты:** 5-цветный маркер, автосохранение ответов, теги `#tags` и **Плейлисты** (песни общества, фото и видео с ПК, изменение порядка и трансляция на втором экране).
- **Главная, Учебная Библия (`nwtsty`) + 3-блочный Путеводитель (`rsg`), Единая Библиотека, мультиязычность и HTTP / SOCKS5 прокси.**
