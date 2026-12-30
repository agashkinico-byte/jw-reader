# JW Reader

## 🇬🇧 English — JW Reader v1.0.0

A lightweight, fast, cross-platform desktop client inspired by **JW Library** for **Windows**, **macOS** (including older Intel Macs from macOS Sierra 10.12+), and **Linux** (32-bit & 64-bit).  
No Python installation and no GitHub account are required — simply download the prebuilt package for your operating system below.

### ⬇ Download Latest Release

👉 **[Download JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Operating System | File | Quick Start |
| :--- | :--- | :--- |
| **Windows 8 / 8.1 / 10** *(and Win 11 without Smart App Control)* | [`JW_Reader.exe`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Download the single standalone file anywhere.<br>Double-click **`JW_Reader.exe`** to launch. |
| **Windows 11** *(strict Smart App Control)* | [`JW_Reader_Portable_Windows.zip`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Unzip the archive powered by official signed Python Embeddable.<br>Double-click **`JW_Reader.bat`** to launch. |
| **macOS Intel** *(Sierra 10.12 – Sonoma 14)* | [`JW_Reader_macOS_Sierra.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Open `.dmg` and drag **`JW_Reader.app`** to **Applications**.<br>First launch: Right-click → **Open** *(Firefox 115 ESR or Chromium Legacy recommended on Sierra)*. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`JW_Reader_macOS_Universal.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Open `.dmg` and drag **`JW_Reader.app`** to **Applications**.<br>First launch: Right-click → **Open**. |
| **Linux Mint & Older PCs** *(32-bit & 64-bit)* | [`JW_Reader_Linux_Mint_Installer.run`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Right-click → **Properties → Permissions → Allow executing file as program**.<br>Double-click — installs offline automatically, creates a trusted Desktop shortcut, and launches in fast **Lite Mode**. |
| **Modern Linux** *(Ubuntu, Debian, Arch, Fedora x86_64)* | [`JW_Reader-x86_64.AppImage`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Make executable (`chmod +x JW_Reader-x86_64.AppImage` or via Properties).<br>Double-click to run. |

### ✨ Features
- **Home & Daily Text:** Auto-updated **Daily Text** (`es26`+), **Latest Publications**, and **Latest Videos**.
- **Study Bible (`nwtsty`) & Research Guide (`rsg`):** Color-coded 66-book navigator, chapter MP3 audio playback, and clickable verse numbers opening a 3-section study drawer (*Study Notes*, *Research Guide — Current Verse*, *Research Guide — Whole Chapter*).
- **Congregation Meetings:** Auto-detected current week (*Life and Ministry Workbook* `mwb`, *Watchtower Study* `w`) plus essential meeting publications (`sjj`, `lmd`, `th`) with instant in-panel scripture, song + MP3, video, and publication links.
- **Unified Library:** Searchable JW v4 online catalog with `.jwpub` downloads, categorized **Videos** (360p / 480p / 720p player + offline `.mp4`), **Audio** (songs, dramas, Bible readings + offline `.mp3`), and a **Downloaded** storage manager with language badges & filters.
- **Personal Study:** 5-color text highlighter, auto-saved study answer fields, personal notes, and `#tag` organization with search & tag cloud.
- **Multilingual, Lite Mode & Proxy:** Instant UI & content language switching (English default, Russian, Spanish, German, French, and more), Light/Dark themes, fast **Lite Mode** (`--lite`) for older PCs, and built-in **HTTP / SOCKS5 proxy** support.

### 🛠 Run from Source
```bash
python -m venv venv
# Windows: venv\Scripts\activate   |   macOS / Linux: source venv/bin/activate
pip install -r requirements.txt
python main.py
```

---

## 🇷🇺 Русский — JW Reader v1.0.0

Лёгкий, быстрый кроссплатформенный настольный клиент в стиле **JW Library** для **Windows**, **macOS** (включая старые Intel Mac начиная с macOS Sierra 10.12+) и **Linux** (32-bit и 64-bit).  
Установка Python и регистрация на GitHub **не требуются** — просто скачайте готовую сборку для вашей системы ниже.

### ⬇ Скачать последнюю версию

👉 **[Скачать JW Reader (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

| Операционная система | Файл | Быстрый запуск |
| :--- | :--- | :--- |
| **Windows 8 / 8.1 / 10** *(и Win 11 без Smart App Control)* | [`JW_Reader.exe`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Скачайте одиночный автономный файл в любую папку.<br>Запустите **`JW_Reader.exe`** двойным кликом. |
| **Windows 11** *(со строгим Smart App Control)* | [`JW_Reader_Portable_Windows.zip`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Распакуйте портативный архив (на базе официального подписанного Python Embeddable).<br>Запустите **`JW_Reader.bat`** двойным кликом. |
| **macOS Intel** *(от Sierra 10.12 до Sonoma 14)* | [`JW_Reader_macOS_Sierra.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg` и перетащите **`JW_Reader.app`** в **Applications (Программы)**.<br>Первый запуск: Правый клик → **Открыть** *(на Sierra рекомендуется Firefox 115 ESR или Chromium Legacy)*. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`JW_Reader_macOS_Universal.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg` и перетащите **`JW_Reader.app`** в **Applications (Программы)**.<br>Первый запуск: Правый клик → **Открыть**. |
| **Linux Mint и старые ПК** *(32-bit и 64-bit)* | [`JW_Reader_Linux_Mint_Installer.run`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Правый клик → **Свойства → Права → «Разрешить выполнение файла как программы»**.<br>Запустите двойным кликом — программа сама установится без интернета, создаст доверенный ярлык на Рабочем столе и откроется в быстром **Lite Mode**. |
| **Современный Linux** *(Ubuntu, Debian, Arch, Fedora x86_64)* | [`JW_Reader-x86_64.AppImage`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Сделайте файл исполняемым (`chmod +x JW_Reader-x86_64.AppImage` или через Свойства).<br>Запустите двойным кликом. |

### ✨ Основные возможности
- **Главная и Текст на день:** автообновляемый **Текст на день** (`es26` и др.), ленты **«Последние публикации»** и **«Последние видео»**.
- **Учебная Библия (`nwtsty`) и Путеводитель (`rsg`):** сетка из 66 книг с цветовой кодировкой, аудиочтение глав и кликабельные номера стихов с 3-блочной правой панелью (*Учебные примечания*, *Путеводитель — текущий стих*, *Путеводитель — вся глава*).
- **Встречи собрания:** автоопределение текущей недели («Жизнь и служение» `mwb`, «Сторожевая башня» `w`), пособия `sjj`, `lmd`, `th` с мгновенным открытием стихов, песен + MP3, видеороликов и ссылок на публикации прямо в боковой панели.
- **Единая Библиотека:** онлайн-каталог публикаций JW v4 с поиском и загрузкой `.jwpub`, разделы **Видео** (плеер 360p / 480p / 720p + сохранение `.mp4`), **Аудио** (песни, постановки, чтение Библии + сохранение `.mp3`) и менеджер **Загруженных файлов** с фильтрами по языку и подсчётом места на диске.
- **Личное изучение:** 5-цветный маркер выделения текста, автосохранение ответов в полях для изучения, заметки и система тегов (`#faith`, `#prayer` и др.) с облаком тегов и поиском.
- **Мультиязычность, Lite Mode и прокси:** мгновенное переключение языков интерфейса и контента (`English`, `Русский`, `Español`, `Deutsch`, `Français` и др.), светлая/тёмная тема, облегчённый режим **Lite Mode** (`--lite`) для старых ПК и встроенная поддержка **HTTP / SOCKS5 прокси**.
