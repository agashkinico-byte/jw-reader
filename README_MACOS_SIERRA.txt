====================================================================
JW Reader — Инструкция для macOS Sierra (10.12) / High Sierra (10.13)
====================================================================

[РУССКИЙ]

Автономное приложение JW_Reader.app уже содержит встроенный Python и
все необходимые библиотеки — устанавливать Python или дополнительные
программы на Mac НЕ НУЖНО!

ШАГ 1. Установка
  1) Откройте образ JW_Reader_macOS_Sierra.dmg.
  2) Перетащите иконку JW_Reader.app в папку Applications (Программы).

ШАГ 2. Рекомендуемый браузер для macOS Sierra (10.12) / High Sierra (10.13)
  Встроенный Safari 10/11 в Sierra слишком стар для современного интерфейса,
  поэтому JW Reader автоматически откроется в стороннем браузере, если он
  установлен в /Applications:
    • Firefox 115 ESR (лучший и самый стабильный вариант для Sierra 10.12)
      https://www.mozilla.org/firefox/all/desktop-esr/
    • или Chromium Legacy (для macOS 10.7–10.13)
      https://github.com/blueboxd/chromium-legacy/releases
  Приоритет автовыбора: Firefox -> Chromium -> Chrome -> Brave -> Opera.
  В Chromium/Chrome приложение открывается в отдельном окне без вкладок (--app).

ШАГ 3. Первый запуск (обход Gatekeeper)
  1) В папке Applications нажмите ПРАВОЙ кнопкой мыши (или Control + клик)
     по JW_Reader.app -> «Открыть» (Open) -> подтвердите «Открыть».
     (Нужно сделать только один раз — далее запускается обычным двойным кликом.)
  2) Если macOS всё равно блокирует запуск, выполните в Терминале:
       xattr -dr com.apple.quarantine /Applications/JW_Reader.app

ХРАНЕНИЕ ДАННЫХ:
  Все скачанные публикации, Библии, видео, аудио, выделения и заметки
  надёжно сохраняются в пользовательской папке:
    ~/Library/Application Support/JW_Reader/library


====================================================================
[ENGLISH]

JW_Reader.app is completely self-contained with an embedded Python
runtime and all dependencies — NO Python installation is required!

STEP 1. Install
  1) Open JW_Reader_macOS_Sierra.dmg.
  2) Drag JW_Reader.app into the Applications folder.

STEP 2. Recommended browser on macOS Sierra (10.12) / High Sierra (10.13)
  Built-in Safari 10/11 on Sierra lacks modern CSS/JS support. JW Reader
  automatically launches in a modern browser if installed in /Applications:
    • Firefox 115 ESR (recommended for macOS 10.12 Sierra)
      https://www.mozilla.org/firefox/all/desktop-esr/
    • or Chromium Legacy (for macOS 10.7–10.13)
      https://github.com/blueboxd/chromium-legacy/releases
  Auto-detection order: Firefox -> Chromium -> Chrome -> Brave -> Opera.
  Chromium/Chrome launches in standalone app-window mode (--app).

STEP 3. First launch (allowing past Gatekeeper)
  1) In Applications, Right-click (or Control-click) JW_Reader.app -> Open -> Open.
     (Required only once; subsequent launches work with a normal double-click.)
  2) If macOS still shows a quarantine warning, run in Terminal:
       xattr -dr com.apple.quarantine /Applications/JW_Reader.app

DATA STORAGE:
  All downloaded publications, Bibles, media, highlights, and notes are saved in:
    ~/Library/Application Support/JW_Reader/library
