/**
 * meeting_media.js — Meeting Multimedia Panel, "Sing Out Joyfully" Songs Picker,
 * Yeartext Editor, and Second-Display Projector Controller (BroadcastChannel + Go SSE fallback).
 */
(() => {
  "use strict";

  const MM_I18N = {
    en: {
      btn_projector: "Projector",
      btn_2nd_display: "🖥 2nd Display",
      btn_open_2nd: "🖥 Open 2nd Display",
      btn_multimedia: "Multimedia",
      btn_songs: "🎵 Songs",
      btn_other_songs: "🎵 Other Songs (sjj)",
      btn_meeting_media: "🎬 Meeting Media",
      btn_hide_media: "✕ Hide Media",
      btn_black_screen: "⬛ Black Screen",
      btn_black_short: "⬛ Black",
      btn_cc: "CC Subtitles",
      btn_cc_short: "CC",
      btn_media_short: "🎬 Media",
      btn_yeartext: "📜 Yeartext",
      btn_dl_all: "⬇ Download All Meeting Media",
      btn_all_downloaded: "✔ All Media Downloaded",
      btn_project: "▶ Show",
      btn_playing: "⏹ On Screen",
      btn_download: "⬇ Download",
      badge_downloaded: "✔ Offline",
      badge_on_screen: "ON SCREEN",
      sec_videos: "🎬 Videos & Songs",
      sec_images: "🖼 Images",
      empty_media: "No videos or songs linked to this article.",
      empty_images: "No images found in this article.",
      song_search_ph: "Song number (1–161) or title...",
      fmt_video: "🎬 Video with Lyrics",
      fmt_instrumental: "🎹 Instrumental",
      fmt_vocal: "🎤 Vocal",
      yt_lbl_text: "Yeartext Scripture",
      yt_lbl_cite: "Reference",
      yt_lbl_size: "Font Size",
      yt_reset: "↺ Auto (es)",
      yt_save: "✓ Save & Apply",
      yt_saved: "Yeartext updated on Second Display",
      mode_yeartext: "Second Display: Yeartext",
      mode_blackout: "Second Display: Black Screen",
      mode_image: "Showing Image",
      mode_video: "Playing Video",
      mode_audio: "Playing Audio",
      proj_opened_2nd: "Second Display opened on external monitor",
      proj_opened_fallback: "Second Display opened — drag to 2nd monitor & press F11 for Fullscreen",
      proj_popup_blocked: "Pop-up blocked — allow pop-ups or open /projector manually",
      dl_progress: "Downloading {cur}/{total}...",
      dl_done: "Downloaded {count} meeting media files",
      no_article: "Open a Watchtower or Life & Ministry article first",
    },
    ru: {
      btn_projector: "2-й монитор",
      btn_2nd_display: "🖥 2-й монитор",
      btn_open_2nd: "🖥 Открыть 2-й монитор",
      btn_multimedia: "Мультимедиа",
      btn_songs: "🎵 Песни",
      btn_other_songs: "🎵 Другие песни (sjj)",
      btn_meeting_media: "🎬 Медиа встречи",
      btn_hide_media: "✕ Скрыть медиа",
      btn_black_screen: "⬛ Чёрный экран",
      btn_black_short: "⬛ Чёрный",
      btn_cc: "CC Субтитры",
      btn_cc_short: "CC Субт.",
      btn_media_short: "🎬 Медиа",
      btn_yeartext: "📜 Годовой текст",
      btn_dl_all: "⬇ Скачать все медиа к встрече",
      btn_all_downloaded: "✔ Все медиа скачаны",
      btn_project: "▶ На экран",
      btn_playing: "⏹ На экране",
      btn_download: "⬇ Скачать",
      badge_downloaded: "✔ Скачан",
      badge_on_screen: "НА ЭКРАНЕ",
      sec_videos: "🎬 Видео и песни",
      sec_images: "🖼 Изображения",
      empty_media: "В этой статье нет связанных видео или песен.",
      empty_images: "В этой статье нет изображений.",
      song_search_ph: "Номер песни (1–161) или название...",
      fmt_video: "🎬 Видео с текстом",
      fmt_instrumental: "🎹 Инструментал",
      fmt_vocal: "🎤 Вокал",
      yt_lbl_text: "Годовой текст",
      yt_lbl_cite: "Ссылка на Библию",
      yt_lbl_size: "Размер шрифта",
      yt_reset: "↺ Авто (es)",
      yt_save: "✓ Сохранить и применить",
      yt_saved: "Годовой текст обновлён на втором мониторе",
      mode_yeartext: "2-й монитор: Годовой текст",
      mode_blackout: "2-й монитор: Чёрный экран",
      mode_image: "Фото на экране",
      mode_video: "Видео",
      mode_audio: "Аудио",
      proj_opened_2nd: "Второй монитор автоматически открыт на внешнем экране",
      proj_opened_fallback: "Окно проектора открыто — перетащите на 2-й монитор и нажмите F11",
      proj_popup_blocked: "Всплывающее окно заблокировано — откройте /projector вручную",
      dl_progress: "Скачивание {cur}/{total}...",
      dl_done: "Скачано медиафайлов к встрече: {count}",
      no_article: "Сначала откройте статью «Сторожевой башни» или «Жизнь и служение»",
    },
    es: {
      btn_projector: "Proyector",
      btn_2nd_display: "🖥 2.ª pantalla",
      btn_open_2nd: "🖥 Abrir 2.ª pantalla",
      btn_multimedia: "Multimedia",
      btn_songs: "🎵 Canciones",
      btn_other_songs: "🎵 Otras canciones (sjj)",
      btn_meeting_media: "🎬 Multimedia de reunión",
      btn_hide_media: "✕ Ocultar",
      btn_black_screen: "⬛ Pantalla negra",
      btn_black_short: "⬛ Negro",
      btn_cc: "CC Subtítulos",
      btn_cc_short: "CC",
      btn_media_short: "🎬 Media",
      btn_yeartext: "📜 Texto del año",
      btn_dl_all: "⬇ Descargar todo el contenido",
      btn_all_downloaded: "✔ Todo descargado",
      btn_project: "▶ Mostrar",
      btn_playing: "⏹ En pantalla",
      btn_download: "⬇ Descargar",
      badge_downloaded: "✔ Sin conexión",
      badge_on_screen: "EN PANTALLA",
      sec_videos: "🎬 Videos y canciones",
      sec_images: "🖼 Imágenes",
      empty_media: "No hay videos ni canciones en este artículo.",
      empty_images: "No hay imágenes en este artículo.",
      song_search_ph: "Número de canción (1–161) o título...",
      fmt_video: "🎬 Video con letra",
      fmt_instrumental: "🎹 Instrumental",
      fmt_vocal: "🎤 Vocal",
      yt_lbl_text: "Texto del año",
      yt_lbl_cite: "Cita bíblica",
      yt_lbl_size: "Tamaño de fuente",
      yt_reset: "↺ Automático",
      yt_save: "✓ Guardar y aplicar",
      yt_saved: "Texto del año actualizado",
      mode_yeartext: "2.ª pantalla: Texto del año",
      mode_blackout: "2.ª pantalla: Pantalla negra",
      mode_image: "Mostrando imagen",
      mode_video: "Reproduciendo video",
      mode_audio: "Reproduciendo audio",
      proj_opened_2nd: "Segunda pantalla abierta en monitor externo",
      proj_opened_fallback: "Ventana abierta — arrástrela al 2.º monitor y pulse F11",
      proj_popup_blocked: "Ventana emergente bloqueada — abra /projector manualmente",
      dl_progress: "Descargando {cur}/{total}...",
      dl_done: "Descargados {count} archivos multimedia",
      no_article: "Abra primero un artículo de La Atalaya o Vida y Ministerio",
    },
  };

  function uiLang() {
    const bridge = window.JW_APP_BRIDGE;
    const raw = (bridge && bridge.getUILang && bridge.getUILang()) || document.documentElement.lang || "en";
    return MM_I18N[raw] ? raw : "en";
  }

  function mt(key, params = {}) {
    const dict = MM_I18N[uiLang()] || MM_I18N.en;
    let str = dict[key] || MM_I18N.en[key] || key;
    for (const [k, v] of Object.entries(params)) {
      str = str.replace(`{${k}}`, String(v));
    }
    return str;
  }

  function toast(msg, isErr = false) {
    if (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.showToast) {
      window.JW_APP_BRIDGE.showToast(msg, isErr);
    }
  }

  function esc(s) {
    return String(s || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function fmtTime(sec) {
    if (!isFinite(sec) || sec < 0) return "0:00";
    const t = Math.floor(sec);
    const m = Math.floor(t / 60);
    const s = t % 60;
    return `${m}:${String(s).padStart(2, "0")}`;
  }

  // ==================== State ====================
  const mmState = {
    pubId: null,
    docId: null,
    docTitle: "",
    articleMedia: null,
    activeTab: "article", // "article" | "songs"
    songFormat: "video",  // "video" | "instrumental" | "vocal"
    songsCache: {},       // format|lang -> SongItem[]
    yeartext: null,
    projectorWin: null,
    projectorOnline: false,
    projectorState: {
      mode: "yeartext",
      title: "",
      src: "",
      media_guid: "",
      image_id: "",
      paused: false,
      current_time: 0,
      duration: 0,
      volume: 1,
      muted: false,
      subtitles_url: "",
      subtitles_enabled: false,
    },
    seeking: false,
  };

  // ==================== Dual-Channel Projector Sync (BroadcastChannel + Go SSE) ====================
  const bc = typeof BroadcastChannel !== "undefined"
    ? new BroadcastChannel("jw-reader-projector")
    : null;

  if (bc) {
    bc.onmessage = (ev) => {
      const msg = ev.data || {};
      if (msg.type === "projector_hello") {
        mmState.projectorOnline = true;
        updateProjectorIndicators();
      } else if (msg.type === "projector_bye") {
        mmState.projectorOnline = false;
        updateProjectorIndicators();
      } else if (msg.type === "projector_playback") {
        mmState.projectorState.paused = !!msg.paused;
        if (!mmState.seeking) {
          mmState.projectorState.current_time = msg.current_time || 0;
        }
        mmState.projectorState.duration = msg.duration || 0;
        updateRemoteDockPlayback();
      } else if (msg.type === "projector_event" && msg.action === "hide_media") {
        mmState.projectorState.mode = "yeartext";
        mmState.projectorState.src = "";
        mmState.projectorState.media_guid = "";
        mmState.projectorState.image_id = "";
        updateProjectorIndicators();
        refreshActiveCardsHighlight();
      }
    };
    bc.postMessage({ type: "operator_ping" });
  }

  function connectOperatorSSE() {
    try {
      const es = new EventSource("/api/projector/events?role=operator");
      es.onmessage = (ev) => {
        try {
          const st = JSON.parse(ev.data);
          mmState.projectorOnline = !!st.projector_online || (mmState.projectorWin && !mmState.projectorWin.closed);
          mmState.projectorState = { ...mmState.projectorState, ...st };
          updateProjectorIndicators();
          refreshActiveCardsHighlight();
        } catch (_) {}
      };
      es.onerror = () => {
        es.close();
        setTimeout(connectOperatorSSE, 3000);
      };
    } catch (_) {}
  }

  async function sendProjectorCommand(cmd) {
    // Direct low-latency hint over BroadcastChannel for seek/pause/volume/subtitles
    if (bc && ["seek", "pause", "resume", "volume", "mute", "subtitles"].includes(cmd.action)) {
      try { bc.postMessage({ type: "projector_direct", ...cmd }); } catch (_) {}
    }
    try {
      const res = await fetch("/api/projector/command", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...cmd, role: "operator" }),
      });
      if (res.ok) {
        const st = await res.json();
        mmState.projectorState = { ...mmState.projectorState, ...st };
        if (bc) {
          try { bc.postMessage({ type: "projector_state", state: st }); } catch (_) {}
        }
        updateProjectorIndicators();
        refreshActiveCardsHighlight();
      }
    } catch (err) {
      toast(err.message, true);
    }
  }

  // ==================== Open Second Display (window.getScreenDetails + Fallback) ====================
  async function openSecondDisplay() {
    if (mmState.projectorWin && !mmState.projectorWin.closed) {
      mmState.projectorWin.focus();
      return mmState.projectorWin;
    }

    let targetScreen = null;
    let features = "width=1280,height=720,left=120,top=80,menubar=no,toolbar=no,location=no,status=no,popup=yes";

    if ("getScreenDetails" in window) {
      try {
        const details = await window.getScreenDetails();
        if (details && Array.isArray(details.screens) && details.screens.length > 1) {
          targetScreen =
            details.screens.find((s) => s !== details.currentScreen) ||
            details.screens.find((s) => !s.isPrimary) ||
            null;
          if (targetScreen) {
            const left = Math.round(targetScreen.availLeft ?? targetScreen.left ?? 0);
            const top = Math.round(targetScreen.availTop ?? targetScreen.top ?? 0);
            const width = Math.round(targetScreen.availWidth ?? targetScreen.width ?? 1280);
            const height = Math.round(targetScreen.availHeight ?? targetScreen.height ?? 720);
            features = `left=${left},top=${top},width=${width},height=${height},menubar=no,toolbar=no,location=no,status=no,popup=yes`;
          }
        }
      } catch (_) {
        // User denied permission or unsupported OS/browser -> graceful fallback
      }
    }

    const win = window.open("/projector", "jw_reader_projector", features);
    if (!win) {
      toast(mt("proj_popup_blocked"), true);
      return null;
    }

    mmState.projectorWin = win;
    mmState.projectorOnline = true;
    updateProjectorIndicators();

    if (targetScreen) {
      toast(mt("proj_opened_2nd"));
      // Attempt native multi-screen fullscreen once loaded
      win.addEventListener("load", () => {
        try {
          if (win.document.documentElement.requestFullscreen) {
            win.document.documentElement.requestFullscreen({ screen: targetScreen }).catch(() => {});
          }
        } catch (_) {}
      });
    } else {
      toast(mt("proj_opened_fallback"));
    }

    const closeWatcher = setInterval(() => {
      if (!mmState.projectorWin || mmState.projectorWin.closed) {
        clearInterval(closeWatcher);
        mmState.projectorWin = null;
        mmState.projectorOnline = false;
        updateProjectorIndicators();
      }
    }, 1200);

    return win;
  }

  async function ensureProjectorOpen() {
    if (!mmState.projectorOnline && (!mmState.projectorWin || mmState.projectorWin.closed)) {
      await openSecondDisplay();
    }
  }

  // ==================== Projector UI Indicators & Remote Dock ====================
  function updateProjectorIndicators() {
    const online = mmState.projectorOnline || (mmState.projectorWin && !mmState.projectorWin.closed);
    const st = mmState.projectorState;
    const isMedia = st.mode === "image" || st.mode === "video" || st.mode === "audio";
    const isBlack = st.mode === "blackout";

    const topBtn = document.getElementById("btn-topbar-projector");
    const topDot = document.getElementById("topbar-proj-dot");
    if (topBtn && topDot) {
      topBtn.classList.toggle("active", online);
      topDot.classList.toggle("online", online);
    }

    const dock = document.getElementById("projector-remote-dock");
    const prdDot = document.getElementById("prd-dot");
    const modeLbl = document.getElementById("prd-mode-label");
    const pbRow = document.getElementById("prd-playback-row");
    const blackBtn1 = document.getElementById("prd-btn-blackout");
    const blackBtn2 = document.getElementById("btn-mm-blackout");
    const ccBtn1 = document.getElementById("prd-btn-cc");
    const ccBtn2 = document.getElementById("btn-mm-cc");

    if (blackBtn1) blackBtn1.classList.toggle("active", isBlack);
    if (blackBtn2) blackBtn2.classList.toggle("active", isBlack);
    if (ccBtn1) ccBtn1.classList.toggle("active", !!st.subtitles_enabled);
    if (ccBtn2) ccBtn2.classList.toggle("active", !!st.subtitles_enabled);

    if (dock) {
      dock.classList.toggle("hidden", !online && !isMedia && !isBlack);
      dock.classList.toggle("media-playing", isMedia);
    }
    if (prdDot) prdDot.classList.toggle("online", online);

    if (modeLbl) {
      if (isBlack) modeLbl.textContent = mt("mode_blackout");
      else if (st.mode === "image") modeLbl.textContent = `${mt("mode_image")}: ${st.title || ""}`.trim();
      else if (st.mode === "video") modeLbl.textContent = `${mt("mode_video")}: ${st.title || ""}`.trim();
      else if (st.mode === "audio") modeLbl.textContent = `${mt("mode_audio")}: ${st.title || ""}`.trim();
      else modeLbl.textContent = mt("mode_yeartext");
    }

    if (pbRow) {
      pbRow.classList.toggle("hidden", !(st.mode === "video" || st.mode === "audio"));
    }
    updateRemoteDockPlayback();
  }

  function updateRemoteDockPlayback() {
    const st = mmState.projectorState;
    const ppBtn = document.getElementById("prd-btn-playpause");
    const curEl = document.getElementById("prd-time-cur");
    const durEl = document.getElementById("prd-time-dur");
    const seekEl = document.getElementById("prd-seek");
    const muteBtn = document.getElementById("prd-btn-mute");
    const volEl = document.getElementById("prd-volume");

    if (ppBtn) ppBtn.textContent = st.paused ? "▶" : "⏸";
    if (curEl) curEl.textContent = fmtTime(st.current_time || 0);
    if (durEl) durEl.textContent = fmtTime(st.duration || 0);
    if (seekEl && !mmState.seeking) {
      seekEl.max = String(st.duration > 0 ? st.duration : 100);
      seekEl.value = String(st.current_time || 0);
    }
    if (muteBtn) muteBtn.textContent = st.muted ? "🔇" : "🔊";
    if (volEl && typeof st.volume === "number") {
      volEl.value = String(st.volume);
    }
  }

  function refreshActiveCardsHighlight() {
    const st = mmState.projectorState;
    document.querySelectorAll(".mm-img-card").forEach((el) => {
      const active = st.mode === "image" && el.dataset.imgId === st.image_id;
      el.classList.toggle("on-screen", active);
      const pill = el.querySelector(".mm-on-screen-pill");
      if (pill) pill.classList.toggle("hidden", !active);
    });
    document.querySelectorAll(".mm-media-card, .mm-song-row").forEach((el) => {
      const active = (st.mode === "video" || st.mode === "audio") && el.dataset.guid && el.dataset.guid === st.media_guid;
      el.classList.toggle("on-screen", active);
      const pill = el.querySelector(".mm-on-screen-pill");
      if (pill) pill.classList.toggle("hidden", !active);
    });
  }

  // ==================== Yeartext Loading & Editing ====================
  async function loadYeartext() {
    try {
      const res = await fetch("/api/yeartext");
      if (!res.ok) return;
      const yt = await res.json();
      mmState.yeartext = yt;
      populateYeartextEditor(yt);
    } catch (_) {}
  }

  function populateYeartextEditor(yt) {
    if (!yt) return;
    const txtIn = document.getElementById("mm-yt-text-input");
    const citeIn = document.getElementById("mm-yt-cite-input");
    const slider = document.getElementById("mm-yt-size-slider");
    const sizeVal = document.getElementById("mm-yt-size-val");
    const hint = document.getElementById("mm-yt-source-hint");

    if (txtIn) txtIn.value = yt.text || "";
    if (citeIn) citeIn.value = yt.citation || "";
    if (slider) slider.value = String(yt.font_size || 54);
    if (sizeVal) sizeVal.textContent = `${yt.font_size || 54}px`;
    if (hint) {
      hint.textContent = `${yt.year} · ${yt.langwritten} · source: ${yt.source}`;
    }
  }

  async function saveYeartext(reset = false) {
    const txt = document.getElementById("mm-yt-text-input")?.value.trim() || "";
    const cite = document.getElementById("mm-yt-cite-input")?.value.trim() || "";
    const fontSize = Number(document.getElementById("mm-yt-size-slider")?.value || 54);
    try {
      const res = await fetch("/api/yeartext", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          text: txt,
          citation: cite,
          font_size: fontSize,
          reset,
        }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const yt = await res.json();
      mmState.yeartext = yt;
      populateYeartextEditor(yt);
      if (bc) {
        bc.postMessage({
          type: "projector_state",
          state: {
            ...mmState.projectorState,
            yeartext_text: yt.text,
            yeartext_citation: yt.citation,
            yeartext_font_size: yt.font_size,
          },
        });
      }
      toast(mt("yt_saved"));
    } catch (err) {
      toast(err.message, true);
    }
  }

  // ==================== Meeting Multimedia Loading & Rendering ====================
  async function loadArticleMedia(pubId, docId, silent = false) {
    if (!pubId || docId === null || docId === undefined) return;
    mmState.pubId = pubId;
    mmState.docId = docId;

    const badge = document.getElementById("meeting-media-count");
    const loadingEl = document.getElementById("mm-article-loading");
    if (!silent && loadingEl) loadingEl.classList.remove("hidden");

    try {
      const res = await fetch(`/api/publications/${pubId}/documents/${docId}/media`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      // Ignore stale response if user navigated to another doc
      if (mmState.pubId !== pubId || mmState.docId !== docId) return;
      mmState.articleMedia = data;
      mmState.docTitle = data.title || "";

      const totalCount = (data.images || []).length + (data.media || []).length;
      if (badge) {
        badge.textContent = String(totalCount);
        badge.classList.toggle("hidden", totalCount === 0);
      }
      renderArticleMedia();
    } catch (err) {
      if (!silent) toast(err.message, true);
    } finally {
      if (loadingEl) loadingEl.classList.add("hidden");
    }
  }

  function pickBestFile(item) {
    const files = item.files || [];
    if (!files.length) return null;
    // Prefer 720p for crisp projection, fallback to highest available
    return files.find((f) => /720/i.test(f.label)) || files[0];
  }

  function renderArticleMedia() {
    const data = mmState.articleMedia;
    const subEl = document.getElementById("mm-modal-subtitle");
    const imgGrid = document.getElementById("mm-images-grid");
    const vidGrid = document.getElementById("mm-videos-grid");
    const dlAllBtn = document.getElementById("btn-mm-download-all");

    if (subEl) subEl.textContent = (data && data.title) || mmState.docTitle || "";
    if (!data) {
      if (vidGrid) vidGrid.innerHTML = `<div class="empty-state"><p>${esc(mt("no_article"))}</p></div>`;
      if (imgGrid) imgGrid.innerHTML = "";
      return;
    }

    const mediaList = data.media || [];
    const imgList = data.images || [];
    const st = mmState.projectorState;

    // Update "Download All Meeting Media" button state
    const downloadable = mediaList.filter((m) => !m.downloaded && pickBestFile(m));
    if (dlAllBtn) {
      if (mediaList.length === 0) {
        dlAllBtn.classList.add("hidden");
      } else {
        dlAllBtn.classList.remove("hidden");
        dlAllBtn.disabled = downloadable.length === 0;
        dlAllBtn.textContent = downloadable.length === 0
          ? mt("btn_all_downloaded")
          : `${mt("btn_dl_all")} (${downloadable.length})`;
      }
    }

    // Render Videos & Songs
    if (vidGrid) {
      if (!mediaList.length) {
        vidGrid.innerHTML = `<div class="muted" style="padding:8px 0;">${esc(mt("empty_media"))}</div>`;
      } else {
        vidGrid.innerHTML = mediaList.map((m, idx) => {
          const best = pickBestFile(m);
          const isOnScreen = (st.mode === "video" || st.mode === "audio") && st.media_guid === m.guid;
          const thumbHtml = m.thumbnail_proxy_url
            ? `<img src="${esc(m.thumbnail_proxy_url)}" alt="" loading="lazy" />`
            : `<div class="mm-media-thumb-placeholder">${m.is_song ? "🎵" : "🎬"}</div>`;
          const dlBadge = m.downloaded
            ? `<span class="status-badge-dl">${esc(mt("badge_downloaded"))}</span>`
            : (best ? `<button class="btn-secondary mm-btn-sm" data-mm-dl-idx="${idx}">${esc(mt("btn_download"))}</button>` : "");

          return `
            <div class="mm-media-card ${isOnScreen ? "on-screen" : ""}" data-guid="${esc(m.guid)}">
              <div class="mm-media-thumb" data-mm-play-idx="${idx}">
                ${thumbHtml}
                <span class="mm-on-screen-pill ${isOnScreen ? "" : "hidden"}">${esc(mt("badge_on_screen"))}</span>
                ${m.duration_formatted ? `<span class="mm-dur-pill">${esc(m.duration_formatted)}</span>` : ""}
              </div>
              <div class="mm-media-info">
                <div class="mm-media-title">${m.is_song ? "🎵 " : ""}${esc(m.title)}</div>
                <div class="mm-media-actions">
                  ${best || m.local_url ? `<button class="btn-primary mm-btn-sm" data-mm-play-idx="${idx}">${esc(mt("btn_project"))}</button>` : ""}
                  ${dlBadge}
                  ${best || m.local_url ? `<button class="btn-secondary mm-btn-sm" data-mm-add-pl-idx="${idx}" title="Add to Playlist">＋ 📋</button>` : ""}
                </div>
              </div>
            </div>
          `;
        }).join("");

        vidGrid.querySelectorAll("[data-mm-play-idx]").forEach((el) => {
          el.addEventListener("click", () => {
            const item = mediaList[Number(el.dataset.mmPlayIdx)];
            if (item) projectMediaItem(item);
          });
        });
        vidGrid.querySelectorAll("[data-mm-dl-idx]").forEach((btn) => {
          btn.addEventListener("click", async (e) => {
            e.stopPropagation();
            const item = mediaList[Number(btn.dataset.mmDlIdx)];
            if (!item) return;
            btn.disabled = true;
            btn.textContent = "⏳...";
            await downloadMediaItem(item);
            renderArticleMedia();
          });
        });
        vidGrid.querySelectorAll("[data-mm-add-pl-idx]").forEach((btn) => {
          btn.addEventListener("click", (e) => {
            e.stopPropagation();
            const item = mediaList[Number(btn.dataset.mmAddPlIdx)];
            if (!item || !window.JW_PLAYLISTS) return;
            const best = pickBestFile(item);
            window.JW_PLAYLISTS.promptAddItem({
              item_type: item.is_song ? "song" : (item.media_type === "audio" ? "audio" : "video"),
              title: item.title,
              src: item.local_url || (best && best.url) || "",
              thumbnail_url: item.thumbnail_proxy_url || "",
              subtitles_url: item.subtitles_proxy_url || "",
              duration_formatted: item.duration_formatted || "",
              song_number: item.song_number || 0,
              song_format: item.is_song ? (item.media_type === "audio" ? "instrumental" : "video") : "",
            });
          });
        });
      }
    }

    // Render Images
    if (imgGrid) {
      if (!imgList.length) {
        imgGrid.innerHTML = `<div class="muted" style="padding:8px 0;">${esc(mt("empty_images"))}</div>`;
      } else {
        imgGrid.innerHTML = imgList.map((img, idx) => {
          const isOnScreen = st.mode === "image" && st.image_id === img.id;
          const cap = img.caption || img.label || `Image ${idx + 1}`;
          return `
            <div class="mm-img-card ${isOnScreen ? "on-screen" : ""}" data-img-id="${esc(img.id)}" data-img-idx="${idx}">
              <span class="mm-on-screen-pill ${isOnScreen ? "" : "hidden"}">${esc(mt("badge_on_screen"))}</span>
              <button class="mm-img-add-pl" data-mm-img-pl-idx="${idx}" title="Add to Playlist">＋ 📋</button>
              <img src="${esc(img.url)}" alt="${esc(cap)}" loading="lazy" />
              <div class="mm-img-caption" title="${esc(cap)}">${esc(cap)}</div>
            </div>
          `;
        }).join("");

        imgGrid.querySelectorAll("[data-mm-img-pl-idx]").forEach((btn) => {
          btn.addEventListener("click", (e) => {
            e.stopPropagation();
            const img = imgList[Number(btn.dataset.mmImgPlIdx)];
            if (!img || !window.JW_PLAYLISTS) return;
            window.JW_PLAYLISTS.promptAddItem({
              item_type: "image",
              title: img.caption || img.label || "Image",
              src: img.url,
              thumbnail_url: img.url,
            });
          });
        });

        imgGrid.querySelectorAll(".mm-img-card").forEach((card) => {
          card.addEventListener("click", async () => {
            const img = imgList[Number(card.dataset.imgIdx)];
            if (!img) return;
            await ensureProjectorOpen();
            await sendProjectorCommand({
              action: "show_image",
              src: img.url,
              title: img.caption || img.label || `Image`,
              caption: img.caption || "",
              image_id: img.id,
            });
          });
        });
      }
    }
  }

  async function projectMediaItem(item) {
    const best = pickBestFile(item);
    const src = item.local_url || (best && best.url);
    if (!src) {
      toast("Media stream unavailable", true);
      return;
    }
    await ensureProjectorOpen();
    const isAudio = item.media_type === "audio" || (best && /audio/i.test(best.mimetype || ""));
    await sendProjectorCommand({
      action: isAudio ? "play_audio" : "play_video",
      src,
      title: item.title || "",
      media_guid: item.guid || "",
      subtitles_url: !isAudio ? (item.subtitles_proxy_url || "") : "",
      subtitles_enabled: !!mmState.projectorState.subtitles_enabled,
    });
    // Minimize modal so the operator immediately sees the main screen with the Always-On-Top Video Control Bar
    closeModal();
  }

  async function downloadMediaItem(item) {
    const best = pickBestFile(item);
    if (!best || !best.url) return false;
    const isAudio = item.media_type === "audio" || /audio/i.test(best.mimetype || "");
    const endpoint = isAudio ? "/api/media/audio/download" : "/api/media/videos/download";
    const body = isAudio
      ? {
          guid: item.guid,
          title: item.title,
          url: best.url,
          album_title: item.is_song ? "Sing Out Joyfully" : (mmState.docTitle || "Meeting"),
          duration_formatted: item.duration_formatted || "",
          thumbnail_url: item.thumbnail_url || "",
        }
      : {
          guid: item.guid,
          title: item.title,
          quality: best.label || "720p",
          url: best.url,
          duration_formatted: item.duration_formatted || "",
          thumbnail_url: item.thumbnail_url || "",
          subtitles_url: item.subtitles_url || "",
        };
    try {
      const res = await fetch(endpoint, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const saved = await res.json();
      item.downloaded = true;
      item.local_url = saved.local_url || item.local_url;
      if (saved.subtitles_proxy_url) item.subtitles_proxy_url = saved.subtitles_proxy_url;
      item.downloaded_quality = saved.quality || best.label;
      return true;
    } catch (err) {
      toast(`${item.title}: ${err.message}`, true);
      return false;
    }
  }

  async function downloadAllMeetingMedia() {
    const list = (mmState.articleMedia && mmState.articleMedia.media) || [];
    const pending = list.filter((m) => !m.downloaded && pickBestFile(m));
    if (!pending.length) return;

    const btn = document.getElementById("btn-mm-download-all");
    const progWrap = document.getElementById("mm-dl-progress-wrap");
    const progText = document.getElementById("mm-dl-progress-text");
    const barFill = document.getElementById("mm-dl-bar-fill");

    if (btn) btn.disabled = true;
    if (progWrap) progWrap.classList.remove("hidden");

    let okCount = 0;
    for (let i = 0; i < pending.length; i++) {
      if (progText) progText.textContent = mt("dl_progress", { cur: i + 1, total: pending.length });
      if (barFill) barFill.style.width = `${Math.round(((i + 0.5) / pending.length) * 100)}%`;
      const ok = await downloadMediaItem(pending[i]);
      if (ok) okCount++;
      if (barFill) barFill.style.width = `${Math.round(((i + 1) / pending.length) * 100)}%`;
      renderArticleMedia();
    }

    if (progWrap) progWrap.classList.add("hidden");
    toast(mt("dl_done", { count: okCount }));
    renderArticleMedia();
  }

  // ==================== "Other Songs" Picker (sjj / sjjm / sjjc) ====================
  async function loadSongs(format = mmState.songFormat) {
    mmState.songFormat = format;
    const lang = (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.getPubLang && window.JW_APP_BRIDGE.getPubLang()) || "E";
    const key = `${lang}|${format}`;
    const grid = document.getElementById("mm-songs-grid");

    if (!mmState.songsCache[key]) {
      if (grid) grid.innerHTML = `<div class="loading-box">⏳ Loading songs (${esc(format)})...</div>`;
      try {
        const res = await fetch(`/api/songs?format=${encodeURIComponent(format)}&lang=${encodeURIComponent(lang)}`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const data = await res.json();
        mmState.songsCache[key] = data.songs || [];
      } catch (err) {
        if (grid) grid.innerHTML = `<div class="loading-box">${esc(err.message)}</div>`;
        return;
      }
    }
    renderSongsGrid(mmState.songsCache[key]);
  }

  function renderSongsGrid(songs) {
    const grid = document.getElementById("mm-songs-grid");
    if (!grid) return;
    const q = (document.getElementById("mm-song-search")?.value || "").trim().toLowerCase();
    const isNumQuery = /^\d+$/.test(q);
    const numTarget = isNumQuery ? Number(q) : 0;

    const filtered = (songs || []).filter((s) => {
      if (!q) return true;
      if (isNumQuery) {
        return s.song_number === numTarget || String(s.song_number).startsWith(q);
      }
      return (s.title || "").toLowerCase().includes(q) || String(s.song_number).includes(q);
    });

    if (!filtered.length) {
      grid.innerHTML = `<div class="muted" style="padding:12px;">No songs matched "${esc(q)}".</div>`;
      return;
    }

    const st = mmState.projectorState;
    grid.innerHTML = filtered.map((s) => {
      const isOnScreen = (st.mode === "video" || st.mode === "audio") && st.media_guid === s.guid;
      const cleanTitle = (s.title || `Song ${s.song_number}`).replace(/^\d+\.\s*/, "");
      return `
        <div class="mm-song-row ${isOnScreen ? "on-screen" : ""}" data-guid="${esc(s.guid)}" data-song-num="${s.song_number}">
          <div class="mm-song-num">${s.song_number}</div>
          <div class="mm-song-meta">
            <div class="mm-song-title" title="${esc(s.title)}">${esc(cleanTitle)}</div>
            <div class="mm-song-sub">
              ${s.duration_formatted ? esc(s.duration_formatted) + " · " : ""}
              ${s.downloaded ? `<span style="color:var(--brand-success);font-weight:600;">${esc(mt("badge_downloaded"))}</span>` : esc(s.format)}
            </div>
          </div>
          <div class="mm-song-btns">
            <button class="btn-primary mm-btn-sm" data-song-play="${s.song_number}" title="${esc(mt("btn_project"))}">▶</button>
            <button class="btn-secondary mm-btn-sm" data-song-add-pl="${s.song_number}" title="Add to Playlist">＋📋</button>
            ${!s.downloaded ? `<button class="btn-secondary mm-btn-sm" data-song-dl="${s.song_number}" title="${esc(mt("btn_download"))}">⬇</button>` : ""}
          </div>
        </div>
      `;
    }).join("");

    const byNum = new Map(filtered.map((s) => [s.song_number, s]));
    grid.querySelectorAll("[data-song-play]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const sg = byNum.get(Number(btn.dataset.songPlay));
        if (sg) projectMediaItem({ ...sg, is_song: true });
      });
    });
    grid.querySelectorAll("[data-song-add-pl]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const sg = byNum.get(Number(btn.dataset.songAddPl));
        if (!sg || !window.JW_PLAYLISTS) return;
        const best = pickBestFile(sg);
        const src = sg.local_url || (best && best.url);
        if (!src) return;
        window.JW_PLAYLISTS.promptAddItem({
          item_type: "song",
          title: sg.title,
          src,
          thumbnail_url: sg.thumbnail_proxy_url || "",
          subtitles_url: sg.subtitles_proxy_url || "",
          duration_formatted: sg.duration_formatted || "",
          song_number: sg.song_number,
          song_format: sg.format,
        });
      });
    });
    grid.querySelectorAll("[data-song-dl]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const sg = byNum.get(Number(btn.dataset.songDl));
        if (!sg) return;
        btn.disabled = true;
        btn.textContent = "⏳";
        await downloadMediaItem({ ...sg, is_song: true });
        renderSongsGrid(songs);
      });
    });
  }

  // ==================== Modal Switching & Localized Labels ====================
  function openModal(tab = "article") {
    const modal = document.getElementById("meeting-media-modal");
    if (!modal) return;
    modal.classList.remove("hidden");
    switchModalTab(tab);
    loadYeartext();
    if (tab === "article") {
      const bridge = window.JW_APP_BRIDGE;
      const pub = bridge && bridge.getActivePub && bridge.getActivePub();
      const doc = bridge && bridge.getActiveDoc && bridge.getActiveDoc();
      if (pub && doc) {
        loadArticleMedia(pub.id, doc.document_id, false);
      } else {
        renderArticleMedia();
      }
    }
  }

  function closeModal() {
    document.getElementById("meeting-media-modal")?.classList.add("hidden");
  }

  function switchModalTab(tab) {
    mmState.activeTab = tab;
    const isSongs = tab === "songs";
    document.getElementById("btn-mm-tab-article")?.classList.toggle("active", !isSongs);
    document.getElementById("btn-mm-tab-songs")?.classList.toggle("active", isSongs);
    document.getElementById("mm-pane-article")?.classList.toggle("hidden", isSongs);
    document.getElementById("mm-pane-songs")?.classList.toggle("hidden", !isSongs);
    document.getElementById("mm-download-all-wrap")?.classList.toggle("hidden", isSongs);

    if (isSongs) {
      loadSongs(mmState.songFormat);
      setTimeout(() => document.getElementById("mm-song-search")?.focus(), 40);
    }
  }

  function applyLocalLabels() {
    const setText = (id, text) => {
      const el = document.getElementById(id);
      if (el) el.textContent = text;
    };
    setText("topbar-proj-label", mt("btn_projector"));
    setText("btn-meetings-songs", mt("btn_songs"));
    setText("btn-meetings-projector", mt("btn_2nd_display"));
    setText("btn-meeting-media-label", mt("btn_multimedia"));
    setText("mm-modal-title", mt("btn_multimedia"));
    setText("btn-mm-open-projector", mt("btn_open_2nd"));
    setText("btn-mm-cc", mt("btn_cc"));
    setText("btn-mm-hide-media", mt("btn_hide_media"));
    setText("btn-mm-blackout", mt("btn_black_screen"));
    setText("btn-mm-yeartext-toggle", mt("btn_yeartext"));
    setText("btn-mm-tab-article", mt("btn_meeting_media"));
    setText("btn-mm-tab-songs", mt("btn_other_songs"));
    setText("mm-videos-heading", mt("sec_videos"));
    setText("mm-images-heading", mt("sec_images"));
    setText("prd-btn-cc", mt("btn_cc_short"));
    setText("prd-btn-hide", mt("btn_hide_media"));
    setText("prd-btn-blackout", mt("btn_black_short"));
    setText("prd-btn-open-panel", mt("btn_media_short"));
    setText("mm-yt-lbl-text", mt("yt_lbl_text"));
    setText("mm-yt-lbl-cite", mt("yt_lbl_cite"));
    setText("btn-mm-yt-reset", mt("yt_reset"));
    setText("btn-mm-yt-save", mt("yt_save"));

    const searchEl = document.getElementById("mm-song-search");
    if (searchEl) searchEl.placeholder = mt("song_search_ph");

    document.querySelectorAll("#mm-song-format-pills [data-song-fmt]").forEach((btn) => {
      const f = btn.dataset.songFmt;
      btn.textContent = mt(`fmt_${f}`);
    });

    updateProjectorIndicators();
    if (mmState.articleMedia) renderArticleMedia();
  }

  // ==================== Event Wiring ====================
  document.getElementById("btn-topbar-projector")?.addEventListener("click", openSecondDisplay);
  document.getElementById("btn-meetings-projector")?.addEventListener("click", openSecondDisplay);
  document.getElementById("btn-meetings-songs")?.addEventListener("click", () => openModal("songs"));
  document.getElementById("btn-meeting-media")?.addEventListener("click", () => openModal("article"));
  document.getElementById("btn-close-mm-modal")?.addEventListener("click", closeModal);
  document.getElementById("meeting-media-modal")?.addEventListener("click", (e) => {
    if (e.target.id === "meeting-media-modal") closeModal();
  });

  function toggleProjectorSubtitles() {
    const next = !mmState.projectorState.subtitles_enabled;
    mmState.projectorState.subtitles_enabled = next;
    sendProjectorCommand({ action: "subtitles", subtitles_enabled: next });
    window.dispatchEvent(new CustomEvent("jw:subtitles-toggled", { detail: { enabled: next } }));
  }

  document.getElementById("btn-mm-open-projector")?.addEventListener("click", openSecondDisplay);
  document.getElementById("btn-mm-cc")?.addEventListener("click", toggleProjectorSubtitles);
  document.getElementById("btn-mm-hide-media")?.addEventListener("click", () => sendProjectorCommand({ action: "hide_media" }));
  document.getElementById("btn-mm-blackout")?.addEventListener("click", () => sendProjectorCommand({ action: "blackout" }));
  document.getElementById("btn-mm-yeartext-toggle")?.addEventListener("click", () => {
    document.getElementById("mm-yeartext-bar")?.classList.toggle("hidden");
    loadYeartext();
  });
  document.getElementById("btn-mm-tab-article")?.addEventListener("click", () => switchModalTab("article"));
  document.getElementById("btn-mm-tab-songs")?.addEventListener("click", () => switchModalTab("songs"));
  document.getElementById("btn-mm-download-all")?.addEventListener("click", downloadAllMeetingMedia);

  // Yeartext live font-size preview + save/reset
  document.getElementById("mm-yt-size-slider")?.addEventListener("input", (e) => {
    const sz = Number(e.target.value);
    const valEl = document.getElementById("mm-yt-size-val");
    if (valEl) valEl.textContent = `${sz}px`;
    if (bc) {
      bc.postMessage({
        type: "projector_state",
        state: {
          ...mmState.projectorState,
          yeartext_text: document.getElementById("mm-yt-text-input")?.value || mmState.yeartext?.text || "",
          yeartext_citation: document.getElementById("mm-yt-cite-input")?.value || mmState.yeartext?.citation || "",
          yeartext_font_size: sz,
        },
      });
    }
  });
  document.getElementById("btn-mm-yt-save")?.addEventListener("click", () => saveYeartext(false));
  document.getElementById("btn-mm-yt-reset")?.addEventListener("click", () => saveYeartext(true));

  // Songs search & format tabs
  document.getElementById("mm-song-search")?.addEventListener("input", () => {
    const lang = (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.getPubLang && window.JW_APP_BRIDGE.getPubLang()) || "E";
    const list = mmState.songsCache[`${lang}|${mmState.songFormat}`];
    if (list) renderSongsGrid(list);
  });
  document.getElementById("mm-song-search")?.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      const q = e.target.value.trim();
      if (/^\d+$/.test(q)) {
        const lang = (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.getPubLang && window.JW_APP_BRIDGE.getPubLang()) || "E";
        const list = mmState.songsCache[`${lang}|${mmState.songFormat}`] || [];
        const match = list.find((s) => s.song_number === Number(q));
        if (match) projectMediaItem({ ...match, is_song: true });
      }
    }
  });
  document.querySelectorAll("#mm-song-format-pills [data-song-fmt]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("#mm-song-format-pills [data-song-fmt]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      loadSongs(btn.dataset.songFmt);
    });
  });

  // Floating Always-On-Top Remote Dock controls
  document.getElementById("prd-btn-cc")?.addEventListener("click", toggleProjectorSubtitles);
  document.getElementById("prd-btn-hide")?.addEventListener("click", () => sendProjectorCommand({ action: "hide_media" }));
  document.getElementById("prd-btn-blackout")?.addEventListener("click", () => sendProjectorCommand({ action: "blackout" }));
  document.getElementById("prd-btn-open-panel")?.addEventListener("click", () => openModal(mmState.articleMedia ? "article" : "songs"));
  document.getElementById("prd-btn-playpause")?.addEventListener("click", () => {
    sendProjectorCommand({ action: mmState.projectorState.paused ? "resume" : "pause" });
  });
  document.getElementById("prd-btn-back10")?.addEventListener("click", () => {
    const nextTime = Math.max(0, (mmState.projectorState.current_time || 0) - 10);
    mmState.projectorState.current_time = nextTime;
    sendProjectorCommand({ action: "seek", current_time: nextTime });
  });
  document.getElementById("prd-btn-fwd10")?.addEventListener("click", () => {
    const dur = mmState.projectorState.duration || 0;
    const rawNext = (mmState.projectorState.current_time || 0) + 10;
    const nextTime = dur > 0 ? Math.min(dur, rawNext) : rawNext;
    mmState.projectorState.current_time = nextTime;
    sendProjectorCommand({ action: "seek", current_time: nextTime });
  });
  window.addEventListener("jw:subtitles-toggled", (ev) => {
    const en = !!(ev.detail && ev.detail.enabled);
    if (mmState.projectorState.subtitles_enabled !== en) {
      mmState.projectorState.subtitles_enabled = en;
      sendProjectorCommand({ action: "subtitles", subtitles_enabled: en });
    }
  });
  document.getElementById("prd-btn-mute")?.addEventListener("click", () => {
    sendProjectorCommand({ action: "mute", muted: !mmState.projectorState.muted });
  });
  document.getElementById("prd-volume")?.addEventListener("input", (e) => {
    sendProjectorCommand({ action: "volume", volume: Number(e.target.value) });
  });
  const seekEl = document.getElementById("prd-seek");
  if (seekEl) {
    seekEl.addEventListener("mousedown", () => { mmState.seeking = true; });
    seekEl.addEventListener("touchstart", () => { mmState.seeking = true; });
    seekEl.addEventListener("change", (e) => {
      mmState.seeking = false;
      sendProjectorCommand({ action: "seek", current_time: Number(e.target.value) });
    });
  }

  // Hook into article navigation & language switches from app.js
  window.addEventListener("jw:document-opened", (ev) => {
    const { pub, doc } = ev.detail || {};
    if (pub && doc) {
      mmState.articleMedia = null;
      loadArticleMedia(pub.id, doc.document_id, true);
    }
  });
  window.addEventListener("jw:language-changed", () => {
    mmState.songsCache = {};
    applyLocalLabels();
    loadYeartext();
  });

  // Expose shared Projector controller for playlists.js & external modules
  window.JW_PROJECTOR = {
    openSecondDisplay,
    ensureProjectorOpen,
    sendCommand: sendProjectorCommand,
    getState: () => mmState.projectorState,
    openModal,
  };

  // Boot
  applyLocalLabels();
  loadYeartext();
  connectOperatorSSE();
})();
