# JW Reader

## 🇬🇧 English — JW Reader v1.0.0 (Pure Go, Standalone ~12 MB)

An ultra-lightweight, standalone cross-platform desktop client inspired by **JW Library** for **Windows**, **macOS** (Intel Sierra 10.12+ & Apple Silicon M1–M4), and **Linux** (32-bit & 64-bit) — powered by pure **Go (`CGO_ENABLED=0`)** with embedded UI and SQLite.  
No Python, no installation, and no GitHub account required — just download one file for your OS below and launch it.

### ⬇ Download Latest Release

👉 **[Download JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Operating System | File | Quick Start |
| :--- | :--- | :--- |
| **Windows** *(8 / 8.1 / 10 / 11, 64-bit)* | [`jw-reader-windows-amd64.exe`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Download anywhere and double-click to launch. |
| **Linux (64-bit)** *(Mint, Ubuntu, Debian, Arch, Fedora)* | [`jw-reader-linux-amd64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Make executable (`chmod +x jw-reader-linux-amd64` or via Properties) and double-click. |
| **Linux (32-bit / Older PCs)** | [`jw-reader-linux-386`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Make executable (`chmod +x jw-reader-linux-386`) and run (`--lite` for fast Lite Mode). |
| **macOS Intel** *(Sierra 10.12 – Sonoma 14)* | [`jw-reader-darwin-amd64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | `chmod +x jw-reader-darwin-amd64` → Right-click → **Open**. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`jw-reader-darwin-arm64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | `chmod +x jw-reader-darwin-arm64` → Right-click → **Open**. |

### ✨ Features
- **Meeting Multimedia Panel & Second-Display Projector (`/projector`):** Instant grid of all article images, meeting videos, and songs with **Download All Meeting Media**, fast **Other Songs (`1–164`)** picker (**Video with Lyrics** / **Instrumental** / **Vocal**), auto-detected secondary screen (`window.getScreenDetails()` + F11 fallback), smooth **Yeartext** idle screen (auto from `es` or custom editable), auto-return after video playback, and **Black Screen** toggle.
- **Home & Daily Text:** Auto-updated **Daily Text** (`es26`+), **Latest Publications**, and **Latest Videos**.
- **Study Bible (`nwtsty`) & 3-Block Research Guide (`rsg`):** 66-book navigator, chapter MP3 audio, and clickable verse numbers opening *Study Notes*, *Research Guide — Current Verse*, and *Research Guide — Whole Chapter*.
- **Unified Library & Catalog v4:** Streaming `catalog.db.gz` sync, `.jwpub` downloads, categorized **Videos** (`360p–720p` + offline `.mp4`), **Audio** (`MP3` offline), and **Downloaded** storage manager.
- **Personal Study:** 5-color text highlighter, auto-saved study answer fields, notes, and `#tags`.
- **Multilingual & Proxy:** Instant UI & content language switching (`English`, `Русский`, `Español`, `Deutsch`, `Français`, etc.), Light/Dark themes, `--lite` mode, and built-in **HTTP / SOCKS5 proxy**.

### 🛠 Build from Source (Go)
```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o jw-reader ./cmd/jw-reader
./jw-reader
```

---

## 🇷🇺 Русский — JW Reader v1.0.0 (чистый Go, один файл ~12 МБ)

Сверхлёгкий автономный кроссплатформенный настольный клиент в стиле **JW Library** для **Windows**, **macOS** (Intel Sierra 10.12+ и Apple Silicon M1–M4) и **Linux** (32-bit и 64-bit), написанный на чистом **Go (`CGO_ENABLED=0`)** со встроенным интерфейсом и SQLite.  
Установка Python, библиотек и регистрация на GitHub **не требуются** — просто скачайте один файл для вашей системы и запустите его.

### ⬇ Скачать последнюю версию

👉 **[Скачать JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Операционная система | Файл | Быстрый запуск |
| :--- | :--- | :--- |
| **Windows** *(8 / 8.1 / 10 / 11, 64-bit)* | [`jw-reader-windows-amd64.exe`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Скачайте в любую папку и запустите двойным кликом. |
| **Linux (64-bit)** *(Mint, Ubuntu, Debian, Arch, Fedora)* | [`jw-reader-linux-amd64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Разрешите выполнение (`chmod +x jw-reader-linux-amd64` или через Свойства → Права) и запустите двойным кликом. |
| **Linux (32-bit / старые ПК)** | [`jw-reader-linux-386`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Разрешите выполнение (`chmod +x jw-reader-linux-386`) и запустите (`--lite` для быстрого режима). |
| **macOS Intel** *(от Sierra 10.12 до Sonoma 14)* | [`jw-reader-darwin-amd64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | `chmod +x jw-reader-darwin-amd64` → Правый клик → **Открыть**. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`jw-reader-darwin-arm64`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | `chmod +x jw-reader-darwin-arm64` → Правый клик → **Открыть**. |

### ✨ Основные возможности
- **Панель «Мультимедиа» для встреч и второй монитор (`/projector`):** сетка всех фото, видео и песен из открытой статьи с кнопкой **«Скачать все медиа к встрече»**, быстрый выбор **«Других песен» (`1–164`)** с форматами (**Видео с текстом** / **Инструментал** / **Вокал**), автоопределение второго экрана (`window.getScreenDetails()` + резерв F11), заставка с **Годовым текстом** (авто из `es` или редактируется вручную), автовозврат после видео и кнопка **«Чёрный экран»**.
- **Главная и Текст на день:** автообновляемый **Текст на день** (`es26`+), ленты **«Последние публикации»** и **«Последние видео»**.
- **Учебная Библия (`nwtsty`) и 3-блочный Путеводитель (`rsg`):** 66 книг с цветовой кодировкой, аудио глав и кликабельные стихи с учебными примечаниями и ссылками Путеводителя.
- **Единая Библиотека и Каталог v4:** потоковая синхронизация `catalog.db.gz`, скачивание `.jwpub`, разделы **Видео** (`360p–720p` + офлайн `.mp4`), **Аудио** (офлайн `.mp3`) и менеджер **Загруженных файлов**.
- **Личное изучение:** 5-цветный маркер, автосохранение ответов в полях, заметки и теги (`#faith`, `#prayer` и др.).
- **Мультиязычность и прокси:** мгновенное переключение языков (`English`, `Русский`, `Español`, `Deutsch`, `Français` и др.), светлая/тёмная тема, режим `--lite` и встроенная поддержка **HTTP / SOCKS5 прокси**.
