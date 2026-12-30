====================================================================
JW Reader — Инструкция для macOS Sierra (10.12) / High Sierra (10.13)
====================================================================

[РУССКИЙ]

Этот комплект специально подготовлен для старых компьютеров Mac на
процессорах Intel (macOS 10.12 Sierra, 10.13 High Sierra и новее).

ШАГ 1. Установите Python 3.9.13 (если ещё не установлен)
  1) В этой же папке лежит официальный офлайн-установщик:
       python-3.9.13-macos11.pkg
     (поддерживает macOS 10.9 Mavericks, 10.12 Sierra, 10.13 High Sierra и выше).
  2) Дважды кликните по файлу python-3.9.13-macos11.pkg и пройдите установку.

ШАГ 2. Установите современный браузер (рекомендуется для Sierra / High Sierra)
  Встроенный Safari 10/11 в macOS Sierra слишком стар для современного
  интерфейса, поэтому JW Reader автоматически открывается в стороннем
  браузере, если он установлен в /Applications:
    • Firefox 115 ESR (лучший и самый стабильный вариант для Sierra 10.12)
      https://www.mozilla.org/firefox/all/desktop-esr/
    • или Chromium Legacy (для macOS 10.7–10.13)
      https://github.com/blueboxd/chromium-legacy/releases
  Приоритет автовыбора: Firefox -> Chromium -> Chrome -> Brave -> Opera.
  В Chromium/Chrome приложение открывается в отдельном окне без вкладок (--app).

ШАГ 3. Первый запуск (обход блокировки Gatekeeper для .command)
  1) Нажмите ПРАВОЙ кнопкой мыши (или Control + клик) по файлу:
       Start_JW_Reader.command
  2) В меню выберите «Открыть» (Open) -> подтвердите «Открыть» в окне предупреждения.
     (Это нужно сделать только один раз — далее можно запускать двойным кликом.)
  3) Если macOS всё равно пишет, что файл «повреждён» или заблокирован,
     откройте «Терминал», перейдите в эту папку и выполните:
       chmod +x Start_JW_Reader.command
       xattr -dr com.apple.quarantine .
  4) При первом запуске скрипт автоматически создаст папку venv и установит
     нужные библиотеки Python (потребуется доступ в интернет на 1–2 минуты).
     Все последующие запуски будут мгновенными!

ХРАНЕНИЕ ДАННЫХ:
  Все скачанные публикации, Библии, видео, аудио, выделения и заметки
  сохраняются в папке library/ рядом со скриптом (или в
  ~/Library/Application Support/JW_Reader/library, если папка защищена от записи).


====================================================================
[ENGLISH]

This bundle is specifically designed for older Intel Macs running
macOS Sierra (10.12), High Sierra (10.13), and newer versions.

STEP 1. Install Python 3.9.13 (if not already installed)
  1) Open the official offline installer included in this folder:
       python-3.9.13-macos11.pkg
     (supports macOS 10.9+ including 10.12 Sierra & 10.13 High Sierra).
  2) Double-click python-3.9.13-macos11.pkg and complete installation.

STEP 2. Install a modern browser (recommended on Sierra / High Sierra)
  Built-in Safari 10/11 on macOS Sierra lacks modern CSS/JS support.
  JW Reader automatically detects and launches a modern browser from
  /Applications or ~/Applications:
    • Firefox 115 ESR (recommended for macOS 10.12 Sierra)
      https://www.mozilla.org/firefox/all/desktop-esr/
    • or Chromium Legacy (for macOS 10.7–10.13)
      https://github.com/blueboxd/chromium-legacy/releases
  Auto-detection order: Firefox -> Chromium -> Chrome -> Brave -> Opera.
  Chromium/Chrome launches in clean standalone app-window mode (--app).

STEP 3. First launch (allowing .command past macOS Gatekeeper)
  1) Right-click (or Control-click) on:
       Start_JW_Reader.command
  2) Choose "Open" -> click "Open" in the Gatekeeper confirmation dialog.
     (Only required once; after that, double-click works directly.)
  3) If macOS blocks the script with a quarantine warning, run in Terminal
     inside this folder:
       chmod +x Start_JW_Reader.command
       xattr -dr com.apple.quarantine .
  4) On first launch, the script automatically creates a local `venv` and
     installs Python dependencies (takes ~1-2 minutes with internet access).
     Subsequent launches start immediately!

DATA STORAGE:
  All downloaded publications, Bibles, media, highlights, and notes are stored
  in `library/` inside this folder (or in `~/Library/Application Support/JW_Reader/library`
  if the current folder is read-only).
