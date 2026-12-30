/**
 * playlists.js — Personal Study Playlists (create playlists, add "Sing Out Joyfully" songs,
 * upload local photos/videos/audio from disk, add JW meeting media, reorder, and project
 * onto the Second Display with Prev/Next navigation on the Always-On-Top Operator Bar).
 */
(() => {
  "use strict";

  const PL_I18N = {
    en: {
      tab_notes: "📝 Highlights & Notes",
      tab_playlists: "🎬 Playlists",
      new_ph: "New playlist name (e.g. Sunday Talk, Family Worship)...",
      btn_create: "＋ Create Playlist",
      btn_2nd: "🖥 2nd Display",
      btn_back: "← Playlists",
      btn_present: "▶ Present on 2nd Display",
      btn_add_song: "🎵 Add Song (sjj)",
      btn_upload: "📁 Add Photo / Video",
      btn_project: "▶ Show",
      btn_add: "＋ Add",
      sp_title: "🎵 Add Song from “Sing Out Joyfully”",
      sp_ph: "Song number (1–164) or title...",
      fmt_video: "🎬 Video with Lyrics",
      fmt_instrumental: "🎹 Instrumental",
      fmt_vocal: "🎤 Vocal",
      type_song: "Song",
      type_video: "Video",
      type_image: "Photo",
      type_audio: "Audio",
      items_count: "{count} items",
      empty_playlists: "No playlists yet. Create one above to organize songs, photos, and videos for the Second Display!",
      empty_items: "This playlist is empty. Add Kingdom songs (sjj) or upload photos & videos from your computer.",
      created: "Playlist created: {title}",
      added_item: "Added to playlist: {title}",
      uploaded: "Uploaded {count} media file(s) to playlist",
      deleted_pl: "Playlist deleted",
      confirm_del_pl: "Delete playlist “{title}” and its uploaded files?",
      prompt_rename: "New playlist title:",
      choose_pl_prompt: "Enter playlist number to add “{title}”:\n{list}\n(or 0 to create a new playlist)",
      prompt_new_pl: "Name for new playlist:",
      on_screen: "ON SCREEN",
    },
    ru: {
      tab_notes: "📝 Заметки и выделения",
      tab_playlists: "🎬 Плейлисты",
      new_ph: "Название плейлиста (напр. Воскресная речь, Семейное поклонение)...",
      btn_create: "＋ Создать плейлист",
      btn_2nd: "🖥 2-й монитор",
      btn_back: "← К плейлистам",
      btn_present: "▶ Транслировать на 2-й экран",
      btn_add_song: "🎵 Добавить песню (sjj)",
      btn_upload: "📁 Добавить фото / видео",
      btn_project: "▶ На экран",
      btn_add: "＋ Добавить",
      sp_title: "🎵 Добавить песню из «Радостно пойте Иегове»",
      sp_ph: "Номер песни (1–164) или название...",
      fmt_video: "🎬 Видео с текстом",
      fmt_instrumental: "🎹 Инструментал",
      fmt_vocal: "🎤 Вокал",
      type_song: "Песня",
      type_video: "Видео",
      type_image: "Фото",
      type_audio: "Аудио",
      items_count: "Элементов: {count}",
      empty_playlists: "Плейлистов пока нет. Создайте плейлист, чтобы добавить песни общества, фото и видео для показа на втором экране.",
      empty_items: "Плейлист пуст. Добавьте песни «Радостно пойте Иегове» или загрузите фото и видео с компьютера.",
      created: "Плейлист создан: {title}",
      added_item: "Добавлено в плейлист: {title}",
      uploaded: "Загружено файлов в плейлист: {count}",
      deleted_pl: "Плейлист удалён",
      confirm_del_pl: "Удалить плейлист «{title}» и его загруженные файлы?",
      prompt_rename: "Новое название плейлиста:",
      choose_pl_prompt: "Введите номер плейлиста для «{title}»:\n{list}\n(или 0 — создать новый плейлист)",
      prompt_new_pl: "Название нового плейлиста:",
      on_screen: "НА ЭКРАНЕ",
    },
    es: {
      tab_notes: "📝 Notas y subrayados",
      tab_playlists: "🎬 Listas de reproducción",
      new_ph: "Nombre de la nueva lista...",
      btn_create: "＋ Crear lista",
      btn_2nd: "🖥 2.ª pantalla",
      btn_back: "← Listas",
      btn_present: "▶ Mostrar en 2.ª pantalla",
      btn_add_song: "🎵 Añadir canción (sjj)",
      btn_upload: "📁 Añadir foto / video",
      btn_project: "▶ Mostrar",
      btn_add: "＋ Añadir",
      sp_title: "🎵 Añadir canción de “Canten con gozo”",
      sp_ph: "Número (1–164) o título...",
      fmt_video: "🎬 Video con letra",
      fmt_instrumental: "🎹 Instrumental",
      fmt_vocal: "🎤 Vocal",
      type_song: "Canción",
      type_video: "Video",
      type_image: "Foto",
      type_audio: "Audio",
      items_count: "{count} elementos",
      empty_playlists: "Aún no hay listas. Cree una para organizar canciones, fotos y videos.",
      empty_items: "Esta lista está vacía. Añada canciones o archivos multimedia.",
      created: "Lista creada: {title}",
      added_item: "Añadido a la lista: {title}",
      uploaded: "Subidos {count} archivo(s)",
      deleted_pl: "Lista eliminada",
      confirm_del_pl: "¿Eliminar la lista “{title}”?",
      prompt_rename: "Nuevo nombre:",
      choose_pl_prompt: "Número de lista para “{title}”:\n{list}\n(0 para nueva lista)",
      prompt_new_pl: "Nombre de la nueva lista:",
      on_screen: "EN PANTALLA",
    },
  };

  function uiLang() {
    const b = window.JW_APP_BRIDGE;
    const raw = (b && b.getUILang && b.getUILang()) || document.documentElement.lang || "en";
    return PL_I18N[raw] ? raw : "en";
  }

  function pt(key, params = {}) {
    const dict = PL_I18N[uiLang()] || PL_I18N.en;
    let str = dict[key] || PL_I18N.en[key] || key;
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

  const plState = {
    activeSubTab: "notes", // "notes" | "playlists"
    playlists: [],
    currentPlaylist: null,
    songFormat: "video",
    songsCache: {},
    presentingPlaylist: null,
    presentingIndex: -1,
  };

  // ==================== Personal Study Sub-tab Switching ====================
  function switchStudyTab(tab) {
    plState.activeSubTab = tab;
    const isPl = tab === "playlists";
    document.getElementById("btn-study-tab-notes")?.classList.toggle("active", !isPl);
    document.getElementById("btn-study-tab-playlists")?.classList.toggle("active", isPl);
    document.getElementById("study-pane-notes")?.classList.toggle("hidden", isPl);
    document.getElementById("study-pane-playlists")?.classList.toggle("hidden", !isPl);
    if (isPl) {
      loadPlaylists();
    }
  }

  // ==================== Playlists API & Rendering ====================
  async function loadPlaylists() {
    try {
      const res = await fetch("/api/playlists");
      if (!res.ok) return;
      plState.playlists = await res.json();
      renderPlaylistsGrid();
    } catch (_) {}
  }

  function renderPlaylistsGrid() {
    const grid = document.getElementById("playlists-grid");
    if (!grid) return;
    if (!plState.playlists.length) {
      grid.innerHTML = `<div class="empty-state" style="grid-column:1/-1;"><div class="empty-icon">🎬</div><p>${esc(pt("empty_playlists"))}</p></div>`;
      return;
    }
    grid.innerHTML = plState.playlists.map((pl) => {
      const cover = pl.cover_url
        ? `<img src="${esc(pl.cover_url)}" alt="" loading="lazy" />`
        : `<div class="pl-card-cover-icon">🎬</div>`;
      return `
        <div class="pl-card" data-pl-open="${pl.id}">
          <div class="pl-card-cover">
            ${cover}
            <span class="pl-card-count-pill">${esc(pt("items_count", { count: pl.item_count }))}</span>
          </div>
          <div class="pl-card-body">
            <div class="pl-card-title">${esc(pl.title)}</div>
            <div class="pl-card-actions">
              <button class="btn-primary mm-btn-sm" data-pl-play="${pl.id}">${esc(pt("btn_project"))}</button>
              <button class="btn-danger mm-btn-sm" data-pl-del="${pl.id}" title="Delete">🗑</button>
            </div>
          </div>
        </div>
      `;
    }).join("");

    grid.querySelectorAll("[data-pl-open]").forEach((card) => {
      card.addEventListener("click", () => openPlaylist(Number(card.dataset.plOpen)));
    });
    grid.querySelectorAll("[data-pl-play]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const pl = await openPlaylist(Number(btn.dataset.plPlay));
        if (pl && pl.items && pl.items.length) {
          presentPlaylistItem(pl, 0);
        }
      });
    });
    grid.querySelectorAll("[data-pl-del]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const id = Number(btn.dataset.plDel);
        const target = plState.playlists.find((p) => p.id === id);
        if (!confirm(pt("confirm_del_pl", { title: target ? target.title : "" }))) return;
        await fetch(`/api/playlists/${id}`, { method: "DELETE" });
        toast(pt("deleted_pl"));
        loadPlaylists();
      });
    });
  }

  async function createPlaylistFromInput() {
    const inp = document.getElementById("pl-new-title-input");
    const title = (inp?.value || "").trim();
    if (!title) {
      inp?.focus();
      return;
    }
    const res = await fetch("/api/playlists", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title }),
    });
    if (!res.ok) return;
    const pl = await res.json();
    if (inp) inp.value = "";
    toast(pt("created", { title: pl.title }));
    await loadPlaylists();
    openPlaylist(pl.id);
  }

  async function openPlaylist(id) {
    const res = await fetch(`/api/playlists/${id}`);
    if (!res.ok) return null;
    const pl = await res.json();
    plState.currentPlaylist = pl;
    document.getElementById("playlists-list-view")?.classList.add("hidden");
    document.getElementById("playlist-detail-view")?.classList.remove("hidden");
    renderPlaylistDetail();
    return pl;
  }

  function closePlaylistDetail() {
    plState.currentPlaylist = null;
    document.getElementById("pl-song-picker")?.classList.add("hidden");
    document.getElementById("playlist-detail-view")?.classList.add("hidden");
    document.getElementById("playlists-list-view")?.classList.remove("hidden");
    loadPlaylists();
  }

  function renderPlaylistDetail() {
    const pl = plState.currentPlaylist;
    if (!pl) return;
    const titleEl = document.getElementById("pl-detail-title");
    const countEl = document.getElementById("pl-detail-count");
    const listEl = document.getElementById("pl-items-list");
    const items = pl.items || [];

    if (titleEl) titleEl.textContent = pl.title;
    if (countEl) countEl.textContent = pt("items_count", { count: items.length });
    if (!listEl) return;

    if (!items.length) {
      listEl.innerHTML = `<div class="empty-state"><div class="empty-icon">🎵</div><p>${esc(pt("empty_items"))}</p></div>`;
      return;
    }

    const projState = window.JW_PROJECTOR ? window.JW_PROJECTOR.getState() : {};
    listEl.innerHTML = items.map((it, idx) => {
      const guidKey = `pl-item-${it.id}`;
      const isOnScreen =
        (projState.mode === "image" && projState.image_id === guidKey) ||
        ((projState.mode === "video" || projState.mode === "audio") && projState.media_guid === guidKey);
      const typeLbl = pt(`type_${it.item_type}`) || it.item_type;
      const thumbHtml = it.thumbnail_url
        ? `<img src="${esc(it.thumbnail_url)}" alt="" loading="lazy" />`
        : it.item_type === "song"
          ? `🎵 ${it.song_number || ""}`
          : it.item_type === "image"
            ? `<img src="${esc(it.src)}" alt="" loading="lazy" />`
            : it.item_type === "audio"
              ? "🔊"
              : "🎬";

      return `
        <div class="pl-item-row ${isOnScreen ? "on-screen" : ""}" data-pl-item-id="${it.id}">
          <div class="pl-item-idx">${idx + 1}</div>
          <div class="pl-item-thumb" data-pl-show-idx="${idx}">${thumbHtml}</div>
          <div class="pl-item-info">
            <div class="pl-item-title">${esc(it.title)}</div>
            <div class="pl-item-meta">
              <span class="pl-type-pill">${esc(typeLbl)}</span>
              ${it.song_format ? `<span>${esc(it.song_format)}</span>` : ""}
              ${it.duration_formatted ? `<span>${esc(it.duration_formatted)}</span>` : ""}
              ${it.subtitle ? `<span>${esc(it.subtitle)}</span>` : ""}
              ${isOnScreen ? `<span style="color:#27ae60;font-weight:700;">● ${esc(pt("on_screen"))}</span>` : ""}
            </div>
          </div>
          <div class="pl-item-btns">
            <button class="btn-primary mm-btn-sm" data-pl-show-idx="${idx}">${esc(pt("btn_project"))}</button>
            <button class="tool-btn" data-pl-move="${idx}:-1" ${idx === 0 ? "disabled" : ""} title="Move Up">↑</button>
            <button class="tool-btn" data-pl-move="${idx}:1" ${idx === items.length - 1 ? "disabled" : ""} title="Move Down">↓</button>
            <button class="btn-danger mm-btn-sm" data-pl-del-item="${it.id}" title="Remove">🗑</button>
          </div>
        </div>
      `;
    }).join("");

    listEl.querySelectorAll("[data-pl-show-idx]").forEach((el) => {
      el.addEventListener("click", () => presentPlaylistItem(pl, Number(el.dataset.plShowIdx)));
    });
    listEl.querySelectorAll("[data-pl-move]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const [idxStr, deltaStr] = btn.dataset.plMove.split(":");
        const idx = Number(idxStr);
        const nextIdx = idx + Number(deltaStr);
        if (nextIdx < 0 || nextIdx >= items.length) return;
        const ids = items.map((x) => x.id);
        [ids[idx], ids[nextIdx]] = [ids[nextIdx], ids[idx]];
        const r = await fetch(`/api/playlists/${pl.id}/reorder`, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ item_ids: ids }),
        });
        if (r.ok) {
          plState.currentPlaylist = await r.json();
          renderPlaylistDetail();
        }
      });
    });
    listEl.querySelectorAll("[data-pl-del-item]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const itemId = Number(btn.dataset.plDelItem);
        await fetch(`/api/playlists/${pl.id}/items/${itemId}`, { method: "DELETE" });
        await openPlaylist(pl.id);
      });
    });
  }

  // ==================== Projecting Playlist Items onto Second Display ====================
  async function presentPlaylistItem(pl, idx) {
    const items = (pl && pl.items) || [];
    if (!items.length || idx < 0 || idx >= items.length) return;
    const item = items[idx];
    const proj = window.JW_PROJECTOR;
    if (!proj) return;

    plState.presentingPlaylist = pl;
    plState.presentingIndex = idx;
    updatePlaylistNavButtons();

    await proj.ensureProjectorOpen();
    const guidKey = `pl-item-${item.id}`;
    const label = `[${idx + 1}/${items.length}] ${item.title}`;

    if (item.item_type === "image") {
      await proj.sendCommand({
        action: "show_image",
        src: item.src,
        title: label,
        caption: item.title,
        image_id: guidKey,
      });
    } else if (item.item_type === "audio" || (item.item_type === "song" && (item.song_format === "instrumental" || item.song_format === "vocal"))) {
      await proj.sendCommand({
        action: "play_audio",
        src: item.src,
        title: label,
        media_guid: guidKey,
      });
    } else {
      await proj.sendCommand({
        action: "play_video",
        src: item.src,
        title: label,
        media_guid: guidKey,
        subtitles_url: item.subtitles_url || "",
      });
    }
    renderPlaylistDetail();
  }

  function updatePlaylistNavButtons() {
    const prevBtn = document.getElementById("prd-btn-pl-prev");
    const nextBtn = document.getElementById("prd-btn-pl-next");
    const active = plState.presentingPlaylist && (plState.presentingPlaylist.items || []).length > 1;
    if (prevBtn) {
      prevBtn.classList.toggle("hidden", !active);
      prevBtn.disabled = !active || plState.presentingIndex <= 0;
    }
    if (nextBtn) {
      nextBtn.classList.toggle("hidden", !active);
      nextBtn.disabled = !active || plState.presentingIndex >= (plState.presentingPlaylist?.items?.length || 1) - 1;
    }
  }

  // ==================== Inline Song Picker for Playlists ====================
  async function loadSongsForPicker(format = plState.songFormat) {
    plState.songFormat = format;
    const lang = (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.getPubLang && window.JW_APP_BRIDGE.getPubLang()) || "E";
    const key = `${lang}|${format}`;
    const grid = document.getElementById("pl-song-picker-grid");
    if (!plState.songsCache[key]) {
      if (grid) grid.innerHTML = `<div class="loading-box">⏳ Loading songs...</div>`;
      try {
        const res = await fetch(`/api/songs?format=${encodeURIComponent(format)}&lang=${encodeURIComponent(lang)}`);
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const data = await res.json();
        plState.songsCache[key] = data.songs || [];
      } catch (err) {
        if (grid) grid.innerHTML = `<div class="loading-box">${esc(err.message)}</div>`;
        return;
      }
    }
    renderSongPickerGrid(plState.songsCache[key]);
  }

  function renderSongPickerGrid(songs) {
    const grid = document.getElementById("pl-song-picker-grid");
    if (!grid) return;
    const q = (document.getElementById("pl-song-search")?.value || "").trim().toLowerCase();
    const isNum = /^\d+$/.test(q);
    const filtered = (songs || []).filter((s) => {
      if (!q) return true;
      if (isNum) return s.song_number === Number(q) || String(s.song_number).startsWith(q);
      return (s.title || "").toLowerCase().includes(q) || String(s.song_number).includes(q);
    });

    grid.innerHTML = filtered.map((s) => {
      const cleanTitle = (s.title || `Song ${s.song_number}`).replace(/^\d+\.\s*/, "");
      return `
        <div class="mm-song-row">
          <div class="mm-song-num">${s.song_number}</div>
          <div class="mm-song-meta">
            <div class="mm-song-title" title="${esc(s.title)}">${esc(cleanTitle)}</div>
            <div class="mm-song-sub">${esc(s.duration_formatted || s.format)}</div>
          </div>
          <button class="btn-primary mm-btn-sm" data-pl-add-song-num="${s.song_number}">${esc(pt("btn_add"))}</button>
        </div>
      `;
    }).join("");

    const byNum = new Map(filtered.map((s) => [s.song_number, s]));
    grid.querySelectorAll("[data-pl-add-song-num]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const pl = plState.currentPlaylist;
        const sg = byNum.get(Number(btn.dataset.plAddSongNum));
        if (!pl || !sg) return;
        const best = (sg.files || []).find((f) => /720/i.test(f.label)) || (sg.files || [])[0];
        const src = sg.local_url || (best && best.url);
        if (!src) return;
        btn.disabled = true;
        btn.textContent = "✓";
        await addItemToPlaylist(pl.id, {
          item_type: "song",
          title: sg.title,
          src,
          thumbnail_url: sg.thumbnail_proxy_url || "",
          subtitles_url: sg.subtitles_proxy_url || "",
          duration_formatted: sg.duration_formatted || "",
          song_number: sg.song_number,
          song_format: sg.format,
        });
        await openPlaylist(pl.id);
      });
    });
  }

  async function addItemToPlaylist(playlistId, payload) {
    const res = await fetch(`/api/playlists/${playlistId}/items`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      toast("Failed to add item", true);
      return null;
    }
    const added = await res.json();
    toast(pt("added_item", { title: added.title }));
    return added;
  }

  // ==================== Upload Local Photos / Videos / Audio from PC ====================
  async function uploadFilesToCurrentPlaylist(fileList) {
    const pl = plState.currentPlaylist;
    if (!pl || !fileList || !fileList.length) return;
    const btn = document.getElementById("btn-pl-upload-media");
    if (btn) btn.disabled = true;

    let okCount = 0;
    for (const file of Array.from(fileList)) {
      try {
        const res = await fetch(`/api/playlists/${pl.id}/upload`, {
          method: "POST",
          headers: {
            "X-Filename": encodeURIComponent(file.name),
            "Content-Type": file.type || "application/octet-stream",
          },
          body: file,
        });
        if (!res.ok) {
          const err = await res.json().catch(() => ({ detail: res.statusText }));
          throw new Error(err.detail || res.statusText);
        }
        okCount++;
      } catch (err) {
        toast(`${file.name}: ${err.message}`, true);
      }
    }
    if (btn) btn.disabled = false;
    if (okCount > 0) {
      toast(pt("uploaded", { count: okCount }));
      await openPlaylist(pl.id);
    }
  }

  // ==================== Quick Add from Meeting Multimedia Panel ====================
  async function promptAddItem(itemPayload) {
    if (!itemPayload || !itemPayload.src) return;
    await loadPlaylists();
    let targetId = null;

    if (!plState.playlists.length) {
      const name = prompt(pt("prompt_new_pl"), "Meeting Media");
      if (!name || !name.trim()) return;
      const res = await fetch("/api/playlists", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ title: name.trim() }),
      });
      if (!res.ok) return;
      const created = await res.json();
      targetId = created.id;
    } else if (plState.playlists.length === 1) {
      targetId = plState.playlists[0].id;
    } else {
      const listTxt = plState.playlists.map((p, i) => `${i + 1}. ${p.title}`).join("\n");
      const ans = prompt(pt("choose_pl_prompt", { title: itemPayload.title, list: listTxt }), "1");
      if (ans === null) return;
      const num = Number(ans.trim());
      if (num === 0) {
        const name = prompt(pt("prompt_new_pl"), "New Playlist");
        if (!name || !name.trim()) return;
        const res = await fetch("/api/playlists", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ title: name.trim() }),
        });
        if (!res.ok) return;
        targetId = (await res.json()).id;
      } else if (num >= 1 && num <= plState.playlists.length) {
        targetId = plState.playlists[num - 1].id;
      } else {
        return;
      }
    }

    if (targetId) {
      await addItemToPlaylist(targetId, itemPayload);
      if (plState.currentPlaylist && plState.currentPlaylist.id === targetId) {
        await openPlaylist(targetId);
      }
    }
  }

  // ==================== Labels & Event Wiring ====================
  function applyPlaylistLabels() {
    const set = (id, text) => {
      const el = document.getElementById(id);
      if (el) el.textContent = text;
    };
    set("btn-study-tab-notes", pt("tab_notes"));
    set("btn-study-tab-playlists", pt("tab_playlists"));
    set("btn-pl-create", pt("btn_create"));
    set("btn-pl-open-proj-top", pt("btn_2nd"));
    set("btn-pl-back", pt("btn_back"));
    set("btn-pl-play-all", pt("btn_present"));
    set("btn-pl-add-song", pt("btn_add_song"));
    set("btn-pl-upload-media", pt("btn_upload"));
    set("pl-sp-title", pt("sp_title"));

    const newIn = document.getElementById("pl-new-title-input");
    if (newIn) newIn.placeholder = pt("new_ph");
    const spIn = document.getElementById("pl-song-search");
    if (spIn) spIn.placeholder = pt("sp_ph");

    document.querySelectorAll("#pl-song-format-pills [data-pl-song-fmt]").forEach((btn) => {
      btn.textContent = pt(`fmt_${btn.dataset.plSongFmt}`);
    });
    renderPlaylistsGrid();
    if (plState.currentPlaylist) renderPlaylistDetail();
  }

  document.getElementById("btn-study-tab-notes")?.addEventListener("click", () => switchStudyTab("notes"));
  document.getElementById("btn-study-tab-playlists")?.addEventListener("click", () => switchStudyTab("playlists"));
  document.getElementById("btn-pl-create")?.addEventListener("click", createPlaylistFromInput);
  document.getElementById("pl-new-title-input")?.addEventListener("keydown", (e) => {
    if (e.key === "Enter") createPlaylistFromInput();
  });
  document.getElementById("btn-pl-open-proj-top")?.addEventListener("click", () => {
    if (window.JW_PROJECTOR) window.JW_PROJECTOR.openSecondDisplay();
  });
  document.getElementById("btn-pl-back")?.addEventListener("click", closePlaylistDetail);
  document.getElementById("btn-pl-play-all")?.addEventListener("click", () => {
    if (plState.currentPlaylist && (plState.currentPlaylist.items || []).length) {
      presentPlaylistItem(plState.currentPlaylist, 0);
    }
  });
  document.getElementById("btn-pl-rename")?.addEventListener("click", async () => {
    const pl = plState.currentPlaylist;
    if (!pl) return;
    const next = prompt(pt("prompt_rename"), pl.title);
    if (!next || !next.trim()) return;
    const res = await fetch(`/api/playlists/${pl.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ title: next.trim() }),
    });
    if (res.ok) {
      plState.currentPlaylist = await res.json();
      renderPlaylistDetail();
    }
  });
  document.getElementById("btn-pl-delete")?.addEventListener("click", async () => {
    const pl = plState.currentPlaylist;
    if (!pl) return;
    if (!confirm(pt("confirm_del_pl", { title: pl.title }))) return;
    await fetch(`/api/playlists/${pl.id}`, { method: "DELETE" });
    toast(pt("deleted_pl"));
    closePlaylistDetail();
  });

  // Song picker drawer controls
  document.getElementById("btn-pl-add-song")?.addEventListener("click", () => {
    const box = document.getElementById("pl-song-picker");
    if (!box) return;
    const opening = box.classList.contains("hidden");
    box.classList.toggle("hidden");
    if (opening) {
      loadSongsForPicker(plState.songFormat);
      setTimeout(() => document.getElementById("pl-song-search")?.focus(), 40);
    }
  });
  document.getElementById("btn-pl-sp-close")?.addEventListener("click", () => {
    document.getElementById("pl-song-picker")?.classList.add("hidden");
  });
  document.getElementById("pl-song-search")?.addEventListener("input", () => {
    const lang = (window.JW_APP_BRIDGE && window.JW_APP_BRIDGE.getPubLang && window.JW_APP_BRIDGE.getPubLang()) || "E";
    const list = plState.songsCache[`${lang}|${plState.songFormat}`];
    if (list) renderSongPickerGrid(list);
  });
  document.querySelectorAll("#pl-song-format-pills [data-pl-song-fmt]").forEach((btn) => {
    btn.addEventListener("click", () => {
      document.querySelectorAll("#pl-song-format-pills [data-pl-song-fmt]").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      loadSongsForPicker(btn.dataset.plSongFmt);
    });
  });

  // Local media file upload
  const fileInput = document.getElementById("pl-file-input");
  document.getElementById("btn-pl-upload-media")?.addEventListener("click", () => fileInput?.click());
  fileInput?.addEventListener("change", async () => {
    if (fileInput.files && fileInput.files.length) {
      await uploadFilesToCurrentPlaylist(fileInput.files);
      fileInput.value = "";
    }
  });

  // Prev / Next playlist item buttons on Always-On-Top Operator Bar
  document.getElementById("prd-btn-pl-prev")?.addEventListener("click", () => {
    if (plState.presentingPlaylist && plState.presentingIndex > 0) {
      presentPlaylistItem(plState.presentingPlaylist, plState.presentingIndex - 1);
    }
  });
  document.getElementById("prd-btn-pl-next")?.addEventListener("click", () => {
    const pl = plState.presentingPlaylist;
    if (pl && plState.presentingIndex < (pl.items || []).length - 1) {
      presentPlaylistItem(pl, plState.presentingIndex + 1);
    }
  });

  window.addEventListener("jw:language-changed", () => {
    plState.songsCache = {};
    applyPlaylistLabels();
  });

  window.JW_PLAYLISTS = {
    promptAddItem,
    loadPlaylists,
  };

  applyPlaylistLabels();
})();
