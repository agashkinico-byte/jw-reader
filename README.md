# JW Reader

Лёгкий кроссплатформенный настольный клиент в стиле **JW Library** для **Windows**, **macOS** (включая старые Intel Mac с macOS Sierra 10.12+) и **Linux**.  
*A lightweight cross-platform desktop companion inspired by **JW Library** for **Windows**, **macOS** (including Intel Macs on macOS Sierra 10.12+), and **Linux**.*

---

## ⬇ Скачать программу / Download

👉 **[Скачать последнюю версию (Windows / macOS / Linux) — GitHub Releases](https://github.com/agashkinico-byte/jw-reader/releases/latest)**

*(Регистрация на GitHub и установка Python **не требуются** — просто скачайте нужный файл со страницы релизов.)*

| Система / OS | Файл / File | Быстрый запуск / Quick Start |
| :--- | :--- | :--- |
| **Windows 8 / 8.1 / 10** *(и Win 11 без Smart App Control)* | [`JW_Reader.exe`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Скачайте одиночный файл **`JW_Reader.exe`** в любую папку.<br>Запустите его двойным кликом — папка `library/` создастся рядом автоматически. |
| **Windows 11** *(со строгим Smart App Control)* | [`JW_Reader_Portable_Windows.zip`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Распакуйте архив в любую папку.<br>Запустите **`JW_Reader.bat`** двойным кликом. |
| **macOS Intel** *(Sierra 10.12 – Sonoma 14)* | [`JW_Reader_macOS_Sierra.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg` и перетащите **`JW_Reader.app`** в **Applications**.<br>При первом запуске: правый клик по `JW_Reader.app` → **Открыть** *(на Sierra рекомендуется Firefox 115 ESR или Chromium Legacy)*. |
| **macOS Apple Silicon** *(M1 / M2 / M3 / M4)* | [`JW_Reader_macOS_Universal.dmg`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Откройте `.dmg` и перетащите **`JW_Reader.app`** в **Applications**.<br>При первом запуске: правый клик по `JW_Reader.app` → **Открыть**. |
| **Linux Mint** *(любые ПК, включая старые 32-bit и 64-bit)* | [`JW_Reader_Linux_Mint_Installer.run`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Правый клик → **Свойства → Права → «Разрешить выполнение файла как программы»**.<br>Откройте двойным кликом — программа сама установится, создаст ярлык на Рабочем столе и запустится в быстром режиме **Lite Mode**. |
| **Linux (Ubuntu / Debian / Arch / Fedora, x86_64)** | [`JW_Reader-x86_64.AppImage`](https://github.com/agashkinico-byte/jw-reader/releases/latest) | Правый клик → **Свойства → Права → «Разрешить выполнение файла как программы»** *(или `chmod +x JW_Reader-x86_64.AppImage`)*.<br>Запустите двойным кликом *(для ярлыка в меню «Пуск» доступен архив `JW_Reader-Linux-x86_64.tar.gz` со скриптом `install_shortcut.sh`)*. |

---

## ✨ Возможности / Features

### Русский
- **Главная страница:** автоматический **Текст на день** (`es26` и др.) по текущей дате, ленты **«Последние публикации»** и **«Последние видео»**.
- **Учебная Библия (`nwtsty`) и Путеводитель (`rsg`):** удобная сетка из 66 книг с цветовой кодировкой, переход по главам, аудиочтение глав и кликабельные номера стихов с 3-блочной правой панелью (*Учебные примечания*, *Путеводитель по текущему стиху* и *Путеводитель по всей главе*).
- **Встречи собрания:** автоматическое определение текущей недели, рабочая тетрадь «Жизнь и служение» (`mwb`), «Сторожевая башня» для изучения (`w`), а также пособия `sjj`, `lmd`, `th` с открытием ссылок на песни (текст + MP3), видео и цитаты прямо в боковой панели.
- **Единая Библиотека (`Library`):** онлайн-каталог публикаций JW v4 с поиском и загрузкой `.jwpub`, дерево категорий видео (`VideoOnDemand`) со встроенным HTML5-плеером (360p/480p/720p + сохранение `.mp4`), раздел аудиозаписей (`Audio`, песни, постановки + сохранение `.mp3`) и менеджер **Загруженных файлов** с фильтром по языку и подсчётом места на диске.
- **Личное изучение (`Personal Study`):** 5-цветный маркер выделения текста, автосохранение ответов в полях для изучения, заметки и система тегов (`#faith`, `#prayer` и др.) с облаком тегов и поиском.
- **Мультиязычность и прокси:** мгновенное переключение языков интерфейса и контента (`English`, `Русский`, `Español`, `Deutsch`, `Français` и др.), светлая/тёмная тема и встроенная поддержка **HTTP / SOCKS5 прокси**.

### English
- **Home:** auto-updated **Daily Text**, **Latest Publications**, and **Latest Videos**.
- **Study Bible (`nwtsty`) & Research Guide (`rsg`):** color-coded 66-book navigator, chapter audio playback, and clickable verse numbers opening a 3-section study drawer (*Study Notes*, *Research Guide — Verse*, and *Research Guide — Chapter*).
- **Meetings:** current-week *Life and Ministry Workbook* (`mwb`), *Watchtower Study* (`w`), plus essential meeting publications (`sjj`, `lmd`, `th`) with instant in-panel resolution of `jwpub://` scripture, song+MP3, video, and publication links.
- **Unified Library:** searchable JW v4 online publications catalog, categorized **Videos** & **Audio** with built-in players and offline `.mp4`/`.mp3` downloads, plus a unified **Downloaded** storage manager with language badges and filters.
- **Personal Study:** 5-color text highlighter, auto-saved study answer fields, personal notes, and `#tag` organization with instant search.
- **Multilingual & Proxy-Ready:** instant UI & content language switching (English default, Russian, Spanish, German, French, and more), Light/Dark themes, and built-in **HTTP / SOCKS5 proxy** support.

---

## 🛠 Запуск из исходников / Run from Source

```bash
python -m venv venv
# Windows: venv\Scripts\activate   |   macOS / Linux: source venv/bin/activate
pip install -r requirements.txt
python main.py
```
