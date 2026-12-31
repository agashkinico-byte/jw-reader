(() => {
  const LANG_BADGE_MAP = {
    E: "EN", U: "RU", S: "ES", X: "DE", F: "FR", I: "IT", T: "PT",
    O: "NL", P: "PL", K: "UK", J: "JA", KO: "KO", CHS: "ZH",
    Z: "SV", FI: "FI", D: "DA", N: "NO", TG: "TL",
  };

  function getLangBadge(code) {
    const c = String(code || "E").trim().toUpperCase();
    return LANG_BADGE_MAP[c] || c || "EN";
  }

  const state = {
    section: "home",
    returnSection: "home",
    subFilter: "all",
    theme: "light",
    fontSize: 18,
    uiLang: "en",
    pubLang: "E",
    syncUiWithPubLang: true,
    downloadedLangFilter: "all",
    languages: [],
    uiLanguages: [],
    publications: [],
    dailyData: null,
    meetingsDate: null,
    meetingsData: null,
    videos: [],
    latestPubs: [],
    activeVideo: null,
    activeVideoQuality: null,
    libTab: "publications",
    mediaTab: "video",
    studyFilterTag: "",
    studySearch: "",
    allTags: [],
    mediaNav: {
      video: [{ key: "VideoOnDemand", name: "Videos" }],
      audio: [{ key: "Audio", name: "Audio" }],
    },
    mediaCurrentCategory: null,
    audioQueue: [],
    audioIndex: -1,
    audioAlbumTitle: "",
    audioSpeed: 1,
    catalog: {
      category: "All",
      search: "",
      items: [],
      total: 0,
      offset: 0,
      limit: 48,
      loaded: false,
    },
    activePub: null,
    activeToc: null,
    activeDoc: null,
    activeDocAudio: null,
    mepsToDocId: {},
    bible: {
      installed: false,
      publication: null,
      books: [],
      selectedBook: null,
      currentChapter: null,
      chapterAudio: null,
    },
    pendingSelection: null,
  };

  // ==================== i18n Localization ====================
  function t(key, fallback = "") {
    const dicts = window.JW_I18N || {};
    const cur = dicts[state.uiLang] || dicts.en || {};
    const en = dicts.en || {};
    return cur[key] || en[key] || fallback || key;
  }

  function tf(key, vars = {}) {
    let text = t(key);
    for (const [k, v] of Object.entries(vars)) {
      text = text.replaceAll(`{${k}}`, String(v ?? ""));
    }
    return text;
  }

  function translateCategory(cat) {
    const map = {
      "Библия": "Bibles", "Библии": "Bibles", "Bibles": "Bibles",
      "Книга": "Books", "Книги": "Books", "Books": "Books",
      "Брошюра": "Brochures", "Брошюры": "Brochures", "Brochures": "Brochures",
      "Журнал": "Magazines", "Журналы": "Magazines", "Magazines": "Magazines",
      "Встречи": "Workbooks", "Рабочие тетради": "Workbooks", "Workbooks": "Workbooks",
      "Справочник": "Reference", "Справочники": "Reference", "Reference": "Reference",
      "Указания": "Guidelines", "Guidelines": "Guidelines",
    };
    const canon = map[cat] || cat;
    return t(`cat_${canon}`, canon);
  }

  function applyTranslations() {
    document.documentElement.lang = state.uiLang || "en";
    document.querySelectorAll("[data-i18n]").forEach((el) => {
      const key = el.getAttribute("data-i18n");
      if (key) el.textContent = t(key, el.textContent);
    });
    const searchEl = document.getElementById("catalog-search");
    if (searchEl) searchEl.placeholder = t("catalog_search_placeholder");
    const studySearchEl = document.getElementById("study-search");
    if (studySearchEl) studySearchEl.placeholder = t("study_search_placeholder");
    const dlCurBtn = document.getElementById("btn-dl-lang-current");
    if (dlCurBtn) dlCurBtn.textContent = tf("dl_filter_current", { badge: getLangBadge(state.pubLang) });
    const quitBtn = document.getElementById("btn-quit-app");
    if (quitBtn) quitBtn.title = t("btn_quit_app");
    state.mediaNav.video[0].name = t("media_video_root");
    state.mediaNav.audio[0].name = t("media_audio_root");
  }

  async function deletePublicationById(pubId, title = "") {
    if (!confirm(`${t("confirm_delete_pub")}${title ? `\n\n${title}` : ""}`)) return false;
    const res = await fetch(`/api/publications/${pubId}`, { method: "DELETE" });
    if (!res.ok) {
      showToast(t("toast_delete_failed"), true);
      return false;
    }
    showToast(t("toast_deleted"));
    await loadPublications();
    // Sync downloaded flags across latestPubs & catalog immediately
    for (const arr of [state.latestPubs, state.catalog.items]) {
      for (const it of arr) {
        if (it.local_pub_id === pubId) {
          it.downloaded = false;
          it.local_pub_id = null;
        }
      }
    }
    renderLatestPublicationsStrip();
    if (state.catalog.loaded) renderCatalogGrid();
    if (state.section === "library" && state.libTab === "downloaded") loadUnifiedDownloadedLibrary();
    if (state.section === "meetings") loadMeetings(state.meetingsDate);
    if (state.section === "bible") loadBibleBooksScreen();
    return true;
  }

  async function deleteMediaFile(mediaType, guid) {
    if (!confirm(t("confirm_delete_file"))) return false;
    const res = await fetch(`/api/media/downloaded/${mediaType}/${encodeURIComponent(guid)}`, {
      method: "DELETE",
    });
    if (!res.ok) {
      showToast(t("toast_delete_failed"), true);
      return false;
    }
    showToast(t("toast_deleted"));
    // Update cached items in state
    for (const v of state.videos) {
      if (v.guid === guid) {
        v.downloaded = false;
        v.local_url = null;
        v.downloaded_quality = null;
      }
    }
    if (state.mediaCurrentCategory?.media) {
      for (const m of state.mediaCurrentCategory.media) {
        if (m.guid === guid) {
          m.downloaded = false;
          m.local_url = null;
          m.downloaded_quality = null;
        }
      }
    }
    renderVideosGrid("home-videos-strip", state.videos.slice(0, 6));
    if (state.section === "library") {
      if (state.libTab === "downloaded") loadUnifiedDownloadedLibrary();
      else if ((state.libTab === "videos" || state.libTab === "audio") && state.mediaCurrentCategory) {
        renderMediaCategoryStage(state.mediaCurrentCategory);
      }
    }
    return true;
  }

  // ==================== Helpers ====================
  function showToast(message, isError = false) {
    const container = document.getElementById("toast-container");
    const el = document.createElement("div");
    el.className = `toast${isError ? " error" : ""}`;
    el.textContent = message;
    container.appendChild(el);
    setTimeout(() => el.remove(), 4000);
  }

  function escapeHtml(str) {
    return String(str ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;");
  }

  function formatBytes(bytes) {
    if (!bytes) return "";
    const mb = bytes / (1024 * 1024);
    if (mb >= 1) return `${mb.toFixed(1)} MB`;
    return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  }

  function formatCount(n) {
    return `${n}`;
  }

  function applyTheme(theme) {
    state.theme = theme;
    document.documentElement.setAttribute("data-theme", theme);
  }

  function applyFontSize(size) {
    state.fontSize = Math.max(13, Math.min(30, Number(size) || 18));
    document.documentElement.style.setProperty("--reader-font-size", `${state.fontSize}px`);
    document.getElementById("font-size-label").textContent = `${state.fontSize}px`;
    const bibleLbl = document.getElementById("bible-font-size-label");
    if (bibleLbl) bibleLbl.textContent = `${state.fontSize}px`;
  }

  async function loadLanguages() {
    try {
      const res = await fetch("/api/languages");
      if (!res.ok) return;
      const data = await res.json();
      state.languages = data.languages || [];
      state.uiLanguages = data.ui_languages || [];

      const topSel = document.getElementById("topbar-lang-select");
      const setLang = document.getElementById("set-lang");
      const setUiLang = document.getElementById("set-ui-lang");

      const pubOptions = state.languages
        .map(
          (l) =>
            `<option value="${escapeHtml(l.code)}">${escapeHtml(l.vernacular)} (${escapeHtml(l.code)})</option>`
        )
        .join("");

      if (topSel) {
        topSel.innerHTML = state.languages
          .map((l) => `<option value="${escapeHtml(l.code)}">🌐 ${escapeHtml(l.vernacular)}</option>`)
          .join("");
        topSel.value = state.pubLang;
      }
      if (setLang) {
        setLang.innerHTML = pubOptions;
        setLang.value = state.pubLang;
      }
      if (setUiLang) {
        setUiLang.innerHTML = state.uiLanguages
          .map((l) => `<option value="${escapeHtml(l.code)}">${escapeHtml(l.label)}</option>`)
          .join("");
        setUiLang.value = state.uiLang;
      }
    } catch (err) {
      console.warn("Languages load error:", err);
    }
  }

  async function loadSettings() {
    try {
      const res = await fetch("/api/settings");
      if (!res.ok) return;
      const data = await res.json();
      applyTheme(data.theme || "light");
      applyFontSize(data.font_size || 18);
      state.pubLang = (data.langwritten || "E").trim() || "E";
      state.uiLang = (data.ui_lang || "en").trim().toLowerCase() || "en";
      state.syncUiWithPubLang = data.sync_ui_with_pub_lang !== "false";

      const topSel = document.getElementById("topbar-lang-select");
      if (topSel && topSel.options.length) topSel.value = state.pubLang;
      const setLang = document.getElementById("set-lang");
      if (setLang && setLang.options.length) setLang.value = state.pubLang;
      const setUiLang = document.getElementById("set-ui-lang");
      if (setUiLang && setUiLang.options.length) setUiLang.value = state.uiLang;

      document.getElementById("set-sync-lang").checked = state.syncUiWithPubLang;
      document.getElementById("set-proxy-enabled").checked = data.proxy_enabled === "true";
      document.getElementById("set-proxy-url").value = data.proxy_url || "";
      applyTranslations();
    } catch (err) {
      console.warn("Settings load error:", err);
    }
  }

  async function saveSettings(payload) {
    await fetch("/api/settings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
  }

  async function reloadAllLanguageContent() {
    state.dailyData = null;
    state.latestPubs = [];
    state.videos = [];
    state.meetingsData = null;
    state.catalog.loaded = false;
    state.bible.books = [];
    state.mediaNav.video = [{ key: "VideoOnDemand", name: t("media_video_root") }];
    state.mediaNav.audio = [{ key: "Audio", name: t("media_audio_root") }];

    applyTranslations();
    window.dispatchEvent(new CustomEvent("jw:language-changed", {
      detail: { pubLang: state.pubLang, uiLang: state.uiLang },
    }));
    await loadPublications();

    const bibleReaderVisible = !document.getElementById("view-bible-reader").classList.contains("hidden");
    const articleReaderVisible = !document.getElementById("view-reader").classList.contains("hidden");

    if (bibleReaderVisible && state.bible.currentChapter) {
      const prevBook = state.bible.currentChapter.book;
      const prevCh = state.bible.currentChapter.chapter;
      const stRes = await fetch("/api/bible/books");
      const st = stRes.ok ? await stRes.json() : { installed: false };
      if (st.installed) {
        state.bible.installed = true;
        state.bible.publication = st.publication;
        state.bible.books = st.books || [];
        await openBibleChapter(prevBook, prevCh);
      } else {
        switchSection("bible");
      }
      return;
    }

    if (articleReaderVisible && state.activePub) {
      renderTocHeader(state.activePub);
      if (state.activeDocAudio) {
        const audioBtn = document.getElementById("btn-doc-audio");
        if (audioBtn) {
          audioBtn.textContent = state.activeDocAudio.downloaded
            ? t("reader_audio_offline")
            : t("reader_audio");
        }
      }
      return;
    }

    if (state.section === "home") {
      loadDailyText();
      loadLatestPublications();
      loadVideos(true);
    } else if (state.section === "bible") {
      loadBibleBooksScreen();
    } else if (state.section === "library") {
      switchLibraryTab(state.libTab);
    } else if (state.section === "meetings") {
      loadMeetings(state.meetingsDate);
      renderMeetingsLocalGrid();
    } else if (state.section === "study") {
      loadPersonalStudy();
    }
  }

  // ==================== 5-Tab Navigation & Library Sub-tabs ====================
  const allViews = [
    "view-home",
    "view-bible",
    "view-bible-reader",
    "view-library",
    "view-meetings",
    "view-study",
    "view-reader",
  ];

  function showOnlyView(viewId) {
    allViews.forEach((id) => {
      const el = document.getElementById(id);
      if (el) el.classList.toggle("hidden", id !== viewId);
    });
  }

  function switchSection(section, options = {}) {
    state.section = section;
    state.returnSection = section;

    document.querySelectorAll(".nav-tab").forEach((btn) => {
      btn.classList.toggle("active", btn.dataset.section === section);
    });

    const subbar = document.getElementById("subbar");
    let hasSubbar = false;
    document.querySelectorAll(".subbar-tabs").forEach((group) => {
      const match = group.dataset.for === section;
      group.classList.toggle("hidden", !match);
      if (match) hasSubbar = true;
    });
    subbar.classList.toggle("hidden", !hasSubbar);

    if (section === "home") {
      showOnlyView("view-home");
      renderHomeLibraryStrip();
      if (!state.dailyData) loadDailyText();
      if (!state.latestPubs.length) loadLatestPublications();
      if (!state.videos.length) loadVideos(false);
    } else if (section === "bible") {
      showOnlyView("view-bible");
      loadBibleBooksScreen();
    } else if (section === "library") {
      showOnlyView("view-library");
      if (options.category) {
        state.catalog.category = options.category;
        document.querySelectorAll("#lib-pub-cat-pills .sub-tab").forEach((b) => {
          b.classList.toggle("active", b.dataset.catFilter === options.category);
        });
      }
      switchLibraryTab(options.libTab || state.libTab || "publications");
    } else if (section === "meetings") {
      showOnlyView("view-meetings");
      loadMeetings(state.meetingsDate);
      renderMeetingsLocalGrid();
    } else if (section === "study") {
      showOnlyView("view-study");
      loadPersonalStudy();
    }
  }

  function switchLibraryTab(tab) {
    state.libTab = tab;
    document.querySelectorAll('.subbar-tabs[data-for="library"] .sub-tab').forEach((b) => {
      b.classList.toggle("active", b.dataset.libTab === tab);
    });

    const panePubs = document.getElementById("lib-pane-publications");
    const paneMedia = document.getElementById("lib-pane-media");
    const paneDl = document.getElementById("lib-pane-downloaded");

    panePubs.classList.toggle("hidden", tab !== "publications");
    paneMedia.classList.toggle("hidden", tab !== "videos" && tab !== "audio");
    paneDl.classList.toggle("hidden", tab !== "downloaded");

    if (tab === "publications") {
      loadCatalog(true);
    } else if (tab === "videos") {
      state.mediaTab = "video";
      const stack = state.mediaNav.video;
      loadMediaCategory(stack[stack.length - 1].key, false);
    } else if (tab === "audio") {
      state.mediaTab = "audio";
      const stack = state.mediaNav.audio;
      loadMediaCategory(stack[stack.length - 1].key, false);
    } else if (tab === "downloaded") {
      loadUnifiedDownloadedLibrary();
    }
  }

  async function loadUnifiedDownloadedLibrary() {
    try {
      const langParam = state.downloadedLangFilter || "all";
      const dlCurBtn = document.getElementById("btn-dl-lang-current");
      if (dlCurBtn) dlCurBtn.textContent = tf("dl_filter_current", { badge: getLangBadge(state.pubLang) });
      document.querySelectorAll("#downloaded-lang-filter .sub-tab").forEach((b) => {
        b.classList.toggle("active", b.dataset.dlLang === langParam);
      });

      const res = await fetch(`/api/library/downloaded?lang=${encodeURIComponent(langParam)}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      const pubs = data.publications || [];
      const vids = data.videos || [];
      const auds = data.audio || [];

      document.getElementById("downloaded-disk-pill").textContent =
        `${t("disk_total")}: ${formatBytes(data.total_bytes || 0)}`;
      document.getElementById("dl-pubs-heading").textContent =
        `${t("disk_pubs")} (${pubs.length} · ${formatBytes(data.publications_bytes || 0)})`;
      document.getElementById("dl-videos-heading").textContent =
        `${t("media_dl_videos")} (${vids.length} · ${formatBytes(data.videos_bytes || 0)})`;
      document.getElementById("dl-audio-heading").textContent =
        `${t("media_dl_audio")} (${auds.length} · ${formatBytes(data.audio_bytes || 0)})`;

      renderPubCardsInto(
        "downloaded-pubs-grid",
        pubs,
        t("dl_empty_pubs"),
        true
      );
      renderVideosGrid("downloaded-videos-grid", vids, true);
      renderAudioTrackList("downloaded-audio-list", auds, t("media_dl_audio"), true);
      const dlShuffleBtn = document.getElementById("btn-shuffle-dl-audio");
      if (dlShuffleBtn) {
        dlShuffleBtn.classList.toggle("hidden", !auds.length);
        dlShuffleBtn.textContent = state.uiLang === "ru" ? "🔀 Слушать случайно" : "🔀 Shuffle Play";
        dlShuffleBtn.onclick = () => startShuffledAudio(auds, t("media_dl_audio"));
      }
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    }
  }

  // ==================== 5. Personal Study (Search + Tag Cloud + Highlights/Notes) ====================
  async function loadTagsAutocomplete() {
    try {
      const res = await fetch("/api/tags");
      if (!res.ok) return [];
      const tags = await res.json();
      state.allTags = tags;
      const dl = document.getElementById("existing-tags-datalist");
      if (dl) {
        dl.innerHTML = tags.map((x) => `<option value="${escapeHtml(x.tag)}"></option>`).join("");
      }
      return tags;
    } catch (_) {
      return [];
    }
  }

  async function loadPersonalStudy() {
    const list = document.getElementById("study-highlights-list");
    const cloud = document.getElementById("study-tag-cloud");
    const pill = document.getElementById("study-count-pill");
    try {
      const tags = await loadTagsAutocomplete();
      if (cloud) {
        cloud.innerHTML = `
          <button class="sub-tab${!state.studyFilterTag ? " active" : ""}" data-study-tag="">${escapeHtml(t("study_all_tags"))}</button>
          ${tags
            .map(
              (tg) =>
                `<button class="sub-tab${state.studyFilterTag === tg.tag ? " active" : ""}" data-study-tag="${escapeHtml(tg.tag)}">#${escapeHtml(tg.tag)} (${tg.count})</button>`
            )
            .join("")}`;
        cloud.querySelectorAll("[data-study-tag]").forEach((btn) => {
          btn.addEventListener("click", () => {
            state.studyFilterTag = btn.dataset.studyTag || "";
            loadPersonalStudy();
          });
        });
      }

      const params = new URLSearchParams();
      if (state.studyFilterTag) params.set("tag", state.studyFilterTag);
      if (state.studySearch.trim()) params.set("search", state.studySearch.trim());

      const res = await fetch(`/api/highlights?${params.toString()}`);
      const items = res.ok ? await res.json() : [];
      pill.textContent = `${items.length}`;
      if (!items.length) {
        list.innerHTML = `<div class="empty-state"><div class="empty-state-icon">📝</div><h3>${escapeHtml(t("study_title"))}</h3><p>${escapeHtml(t("study_empty"))}</p></div>`;
        return;
      }
      list.innerHTML = items
        .map((hl) => {
          const tagChips = (hl.tags || [])
            .map((tg) => `<span class="tag-chip" data-filter-tag="${escapeHtml(tg)}">#${escapeHtml(tg)}</span>`)
            .join("");
          return `
            <div class="study-hl-card">
              <div style="flex:1;min-width:0;">
                ${hl.source_title ? `<div class="study-source-meta">${escapeHtml(hl.source_title)}</div>` : ""}
                <div class="study-hl-quote hl-${escapeHtml(hl.color || "yellow")}">«${escapeHtml(hl.selected_text)}»</div>
                ${hl.note ? `<div class="study-hl-note">${escapeHtml(hl.note)}</div>` : ""}
                ${tagChips ? `<div class="tag-chips-row">${tagChips}</div>` : ""}
              </div>
              <div style="display:flex;gap:6px;flex-shrink:0;">
                <button class="tool-btn" data-edit-study-hl="${hl.id}">✎</button>
                <button class="tool-btn" data-jump-hl="${hl.id}">${escapeHtml(t("btn_open"))}</button>
                <button class="card-del-icon-btn" data-del-study-hl="${hl.id}" title="${escapeHtml(t("btn_delete"))}">🗑</button>
              </div>
            </div>`;
        })
        .join("");

      list.querySelectorAll("[data-filter-tag]").forEach((chip) => {
        chip.addEventListener("click", () => {
          state.studyFilterTag = chip.dataset.filterTag || "";
          loadPersonalStudy();
        });
      });

      list.querySelectorAll("[data-edit-study-hl]").forEach((btn) => {
        btn.addEventListener("click", () => openHighlightEditor(Number(btn.dataset.editStudyHl)));
      });

      list.querySelectorAll("[data-jump-hl]").forEach((btn) => {
        btn.addEventListener("click", () => {
          const hl = items.find((x) => x.id === Number(btn.dataset.jumpHl));
          if (!hl) return;
          if (hl.target_type === "bible" && hl.book_num && hl.chapter_num) {
            openBibleChapter(hl.book_num, hl.chapter_num);
          } else if (hl.publication_id && hl.document_id !== null) {
            const pnum = hl.paragraph_id && /^\d+$/.test(hl.paragraph_id.replace(/^p/, "")) ? Number(hl.paragraph_id.replace(/^p/, "")) : null;
            openPublication(hl.publication_id, hl.document_id, pnum);
          }
        });
      });

      list.querySelectorAll("[data-del-study-hl]").forEach((btn) => {
        btn.addEventListener("click", async () => {
          const res2 = await fetch(`/api/highlights/${btn.dataset.delStudyHl}`, { method: "DELETE" });
          if (res2.ok) {
            showToast(t("toast_deleted"));
            loadPersonalStudy();
          }
        });
      });
    } catch (err) {
      list.innerHTML = `<div class="loading-box">${escapeHtml(err.message)}</div>`;
    }
  }

  let studySearchTimer = null;
  document.getElementById("study-search").addEventListener("input", (e) => {
    clearTimeout(studySearchTimer);
    studySearchTimer = setTimeout(() => {
      state.studySearch = e.target.value;
      loadPersonalStudy();
    }, 220);
  });

  // ==================== 1. Daily Text ====================
  async function loadDailyText(dateStr = null) {
    const body = document.getElementById("daily-text-body");
    const dateLabel = document.getElementById("daily-date-label");
    body.innerHTML = `<p class="muted">${escapeHtml(t("daily_loading"))}</p>`;
    try {
      const qs = dateStr ? `?date=${encodeURIComponent(dateStr)}` : "";
      const res = await fetch(`/api/daily-text${qs}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.dailyData = data;
      dateLabel.textContent = data.date_label || data.date;

      if (data.auto_downloaded) {
        showToast(tf("daily_auto_downloaded", { title: data.pub_title || data.es_symbol }));
        loadPublications();
      }

      if (!data.available) {
        const isRu = state.uiLang === "ru";
        body.innerHTML = `
          <div style="display:flex;flex-direction:column;gap:10px;padding:6px 0;">
            <p class="muted" style="margin:0;">${escapeHtml(
              isRu
                ? "Подключитесь к интернету или укажите прокси в Настройках ⚙, чтобы автоматически загрузить Текст на день (или импортируйте .jwpub вручную)."
                : "Connect to the internet or configure a proxy in Settings ⚙ to automatically load the Daily Text (or import a .jwpub file manually)."
            )}</p>
            <div style="display:flex;gap:8px;flex-wrap:wrap;">
              <button class="tool-btn" id="btn-retry-daily">${isRu ? "↻ Повторить" : "↻ Retry"}</button>
              <button class="tool-btn" id="btn-daily-open-settings">⚙ ${escapeHtml(t("settings_title"))}</button>
            </div>
          </div>`;
        document.getElementById("btn-retry-daily")?.addEventListener("click", () => loadDailyText(dateStr));
        document.getElementById("btn-daily-open-settings")?.addEventListener("click", () => {
          document.getElementById("settings-modal")?.classList.remove("hidden");
        });
        return;
      }

      body.innerHTML = `
        ${data.html}
        <div class="daily-footer-meta">
          <span>${escapeHtml(data.pub_title || data.es_symbol)}</span>
          ${
            data.pub_id
              ? `<button class="link-btn" id="btn-open-es-pub">${escapeHtml(t("daily_open_full"))}</button>`
              : ""
          }
        </div>`;

      const openEsBtn = document.getElementById("btn-open-es-pub");
      if (openEsBtn && data.pub_id) {
        openEsBtn.addEventListener("click", () => openPublication(data.pub_id, data.document_id));
      }
    } catch (err) {
      const isRu = state.uiLang === "ru";
      dateLabel.textContent = new Date().toLocaleDateString(isRu ? "ru-RU" : "en-US", { weekday: "long", year: "numeric", month: "long", day: "numeric" });
      body.innerHTML = `
        <div style="display:flex;flex-direction:column;gap:10px;padding:6px 0;">
          <p class="muted" style="margin:0;">${escapeHtml(
            isRu
              ? "Офлайн-режим: проверьте подключение к сети или настройки прокси ⚙."
              : "Offline mode: check your internet connection or proxy settings ⚙."
          )}</p>
          <div style="display:flex;gap:8px;flex-wrap:wrap;">
            <button class="tool-btn" id="btn-retry-daily">${isRu ? "↻ Повторить" : "↻ Retry"}</button>
            <button class="tool-btn" id="btn-daily-open-settings">⚙ ${escapeHtml(t("settings_title"))}</button>
          </div>
        </div>`;
      document.getElementById("btn-retry-daily")?.addEventListener("click", () => loadDailyText(dateStr));
      document.getElementById("btn-daily-open-settings")?.addEventListener("click", () => {
        document.getElementById("settings-modal")?.classList.remove("hidden");
      });
    }
  }

  document.getElementById("btn-daily-prev").addEventListener("click", () => {
    if (state.dailyData?.prev_date) loadDailyText(state.dailyData.prev_date);
  });
  document.getElementById("btn-daily-today").addEventListener("click", () => loadDailyText(null));
  document.getElementById("btn-daily-next").addEventListener("click", () => {
    if (state.dailyData?.next_date) loadDailyText(state.dailyData.next_date);
  });

  // Clickable Bible verse links directly inside Daily Text card (pass Daily Text pub_id for language match!)
  document.getElementById("daily-text-body").addEventListener("click", (e) => {
    handleReferenceClick(e, state.dailyData?.pub_id || null);
  });

  // ==================== Home: Latest Publications Strip ====================
  async function loadLatestPublications() {
    const strip = document.getElementById("home-latest-pubs-strip");
    if (!strip) return;
    try {
      const res = await fetch("/api/catalog/latest?limit=10");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.latestPubs = data.items || [];
      renderLatestPublicationsStrip();
    } catch (_) {
      const isRu = state.uiLang === "ru";
      strip.innerHTML = `
        <div class="loading-box" style="display:flex;align-items:center;justify-content:center;gap:12px;flex-wrap:wrap;">
          <span>${escapeHtml(isRu ? "Каталог доступен при подключении к интернету (или через прокси ⚙)." : "Connect to the internet (or configure a proxy ⚙) to browse the latest publications.")}</span>
          <button class="tool-btn" id="btn-retry-latest-pubs">${isRu ? "↻ Обновить" : "↻ Retry"}</button>
        </div>`;
      document.getElementById("btn-retry-latest-pubs")?.addEventListener("click", loadLatestPublications);
    }
  }

  function renderLatestPublicationsStrip() {
    const strip = document.getElementById("home-latest-pubs-strip");
    if (!strip) return;
    if (!state.latestPubs.length) {
      strip.innerHTML = `<div class="loading-box">${escapeHtml(t("catalog_no_data"))}</div>`;
      return;
    }

    strip.innerHTML = state.latestPubs
      .map((item, idx) => {
        const coverHtml = item.cover_proxy_url
          ? `<img class="pub-cover-img" src="${escapeHtml(item.cover_proxy_url)}" alt="${escapeHtml(item.title)}" loading="lazy" />`
          : `<div class="pub-cover-fallback">${escapeHtml(item.key_symbol.toUpperCase())}</div>`;
        const issueStr = item.issue_tag ? String(item.issue_tag).slice(0, 6) : "";
        const meta = [item.key_symbol, issueStr || item.year || ""].filter(Boolean).join(" · ");
        const statusBadge = item.downloaded ? `<span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>` : "";
        const actionsHtml = item.downloaded
          ? `<div class="card-action-row">
               <button class="catalog-action-btn open" data-lp-idx="${idx}">${escapeHtml(t("btn_open"))}</button>
               <button class="card-del-icon-btn" data-lp-del="${idx}" title="${escapeHtml(t("btn_delete"))}">🗑</button>
             </div>`
          : `<div class="card-action-row">
               <button class="catalog-action-btn download" data-lp-idx="${idx}">${escapeHtml(t("btn_download"))}</button>
             </div>`;

        return `
          <article class="pub-card" data-lp-card="${idx}">
            <div class="pub-cover-wrap">
              ${coverHtml}
              <div class="pub-badge-row">
                <span class="pub-cat-badge">${escapeHtml(translateCategory(item.category))}</span>
                ${statusBadge}
              </div>
            </div>
            <div class="pub-card-body">
              <div class="pub-card-title">${escapeHtml(item.title)}</div>
              <div class="pub-card-footer"><span>${escapeHtml(meta)}</span></div>
              ${actionsHtml}
            </div>
          </article>`;
      })
      .join("");

    strip.querySelectorAll("[data-lp-idx]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const item = state.latestPubs[Number(btn.dataset.lpIdx)];
        if (!item) return;
        if (item.downloaded && item.local_pub_id) {
          openPublication(item.local_pub_id);
          return;
        }
        btn.disabled = true;
        btn.textContent = t("btn_downloading");
        try {
          const res = await fetch("/api/catalog/download", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              pub: item.key_symbol || item.symbol,
              issue: item.issue_tag ? String(item.issue_tag) : null,
              langwritten: item.langwritten,
            }),
          });
          if (!res.ok) {
            const err = await res.json().catch(() => ({ detail: res.statusText }));
            throw new Error(err.detail || res.statusText);
          }
          const imported = await res.json();
          item.downloaded = true;
          item.local_pub_id = imported.id;
          if (imported.cover_url) item.cover_proxy_url = imported.cover_url;
          showToast(`${t("toast_downloaded")}: ${imported.title}`);
          await loadPublications();
          renderLatestPublicationsStrip();
        } catch (err) {
          showToast(`Error: ${err.message}`, true);
          btn.disabled = false;
          btn.textContent = t("btn_download");
        }
      });
    });

    strip.querySelectorAll("[data-lp-del]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const item = state.latestPubs[Number(btn.dataset.lpDel)];
        if (item?.local_pub_id) await deletePublicationById(item.local_pub_id, item.title);
      });
    });

    strip.querySelectorAll("[data-lp-card]").forEach((card) => {
      card.addEventListener("click", (e) => {
        if (e.target.closest("button")) return;
        const item = state.latestPubs[Number(card.dataset.lpCard)];
        if (item?.downloaded && item.local_pub_id) openPublication(item.local_pub_id);
      });
    });
  }

  // ==================== 2. Weekly Meetings & Meeting Publications (sjj, lmd, th) ====================
  async function loadMeetings(dateStr = null) {
    const container = document.getElementById("meetings-cards");
    const essentialGrid = document.getElementById("meetings-essential-grid");
    const weekTitle = document.getElementById("meetings-week-title");
    try {
      const qs = dateStr ? `?date=${encodeURIComponent(dateStr)}` : "";
      const res = await fetch(`/api/meetings/current${qs}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.meetingsDate = data.date;
      state.meetingsData = data;
      weekTitle.textContent = `${t("meetings_current_week")}: ${data.week_label}`;

      container.innerHTML = data.cards
        .map((card) => {
          const kindLabel = card.kind === "mwb" ? t("meetings_midweek") : t("meetings_weekend");
          const coverHtml = card.cover_url
            ? `<img src="${escapeHtml(card.cover_url)}" alt="${escapeHtml(card.title)}" />`
            : `<span>${escapeHtml(card.pub_code.toUpperCase())}</span>`;
          const statusBadge = card.downloaded ? `<span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>` : "";
          const articleBox = card.downloaded && card.week_article_title
            ? `<div class="meeting-article-box">
                 <span class="meeting-article-label">${escapeHtml(t("meetings_for_week"))}</span>
                 <strong>${escapeHtml(card.week_article_title)}</strong>
               </div>`
            : `<div class="meeting-article-box">
                 <span class="meeting-article-label">${escapeHtml(card.issue)}</span>
                 <span>${escapeHtml(card.downloaded ? t("meetings_downloaded_hint") : t("meetings_not_downloaded"))}</span>
               </div>`;
          const actionsHtml = card.downloaded
            ? `<button class="btn-success btn-open-meeting" data-pub-id="${card.pub_id}" data-doc-id="${card.week_doc_id ?? ""}">${escapeHtml(t("meetings_open_program"))}</button>
               <button class="card-del-icon-btn btn-del-meeting" data-pub-id="${card.pub_id}" data-title="${escapeHtml(card.title)}" title="${escapeHtml(t("btn_delete"))}">🗑</button>`
            : `<button class="btn-primary btn-dl-meeting" data-pub="${escapeHtml(card.pub_code)}" data-issue="${escapeHtml(card.issue)}">${escapeHtml(t("btn_download"))} (${escapeHtml(card.issue)})</button>`;

          return `
            <article class="meeting-card">
              <div class="meeting-cover">${coverHtml}</div>
              <div class="meeting-info">
                <div style="display:flex;justify-content:space-between;align-items:center;gap:6px;">
                  <span class="meeting-kind-tag">${escapeHtml(kindLabel)}</span>
                  ${statusBadge}
                </div>
                <div class="meeting-title">${escapeHtml(card.title)}</div>
                ${articleBox}
                <div class="meeting-actions">${actionsHtml}</div>
              </div>
            </article>`;
        })
        .join("");

      container.querySelectorAll(".btn-open-meeting").forEach((btn) => {
        btn.addEventListener("click", () => {
          const pubId = Number(btn.dataset.pubId);
          const docId = btn.dataset.docId !== "" ? Number(btn.dataset.docId) : null;
          openPublication(pubId, docId);
        });
      });

      container.querySelectorAll(".btn-del-meeting").forEach((btn) => {
        btn.addEventListener("click", async () => {
          await deletePublicationById(Number(btn.dataset.pubId), btn.dataset.title || "");
        });
      });

      container.querySelectorAll(".btn-dl-meeting").forEach((btn) => {
        btn.addEventListener("click", async () => {
          btn.disabled = true;
          btn.textContent = t("btn_downloading");
          try {
            const r = await fetch("/api/catalog/download", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ pub: btn.dataset.pub, issue: btn.dataset.issue }),
            });
            if (!r.ok) {
              const err = await r.json().catch(() => ({ detail: r.statusText }));
              throw new Error(err.detail || r.statusText);
            }
            const imported = await r.json();
            showToast(`${t("toast_downloaded")}: ${imported.title}`);
            await loadPublications();
            await loadMeetings(state.meetingsDate);
            renderMeetingsLocalGrid();
          } catch (err) {
            showToast(`Error: ${err.message}`, true);
            btn.disabled = false;
            btn.textContent = `${t("btn_download")} (${btn.dataset.issue})`;
          }
        });
      });

      // Render Essential Meeting Publications (sjj, lmd, th)
      if (essentialGrid) {
        const pubs = data.meeting_publications || [];
        essentialGrid.innerHTML = pubs
          .map((mp, idx) => {
            const coverHtml = mp.cover_url
              ? `<img class="pub-cover-img" src="${escapeHtml(mp.cover_url)}" alt="${escapeHtml(mp.title)}" loading="lazy" />`
              : `<div class="pub-cover-fallback">${escapeHtml(mp.symbol.toUpperCase())}</div>`;
            const statusBadge = mp.downloaded ? `<span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>` : "";
            const actionsHtml = mp.downloaded
              ? `<div class="card-action-row">
                   <button class="catalog-action-btn open" data-mp-open="${mp.pub_id}">${escapeHtml(t("btn_open"))}</button>
                   <button class="card-del-icon-btn" data-mp-del="${mp.pub_id}" data-mp-title="${escapeHtml(mp.title)}" title="${escapeHtml(t("btn_delete"))}">🗑</button>
                 </div>`
              : `<div class="card-action-row">
                   <button class="catalog-action-btn download" data-mp-dl="${idx}">${escapeHtml(t("btn_download"))}</button>
                 </div>`;
            return `
              <article class="pub-card" data-mp-card="${idx}">
                <div class="pub-cover-wrap">
                  ${coverHtml}
                  <div class="pub-badge-row">
                    <span class="pub-cat-badge">${escapeHtml(mp.symbol.toUpperCase())}</span>
                    ${statusBadge}
                  </div>
                </div>
                <div class="pub-card-body">
                  <div class="pub-card-title">${escapeHtml(mp.title)}</div>
                  <div class="pub-card-meta">${escapeHtml(mp.subtitle)}</div>
                  <div class="pub-card-footer">
                    <span>${escapeHtml(mp.langwritten)}</span>
                    <span>${formatBytes(mp.size_bytes)}</span>
                  </div>
                  ${actionsHtml}
                </div>
              </article>`;
          })
          .join("");

        essentialGrid.querySelectorAll("[data-mp-open]").forEach((btn) => {
          btn.addEventListener("click", (e) => {
            e.stopPropagation();
            openPublication(Number(btn.dataset.mpOpen));
          });
        });

        essentialGrid.querySelectorAll("[data-mp-del]").forEach((btn) => {
          btn.addEventListener("click", async (e) => {
            e.stopPropagation();
            await deletePublicationById(Number(btn.dataset.mpDel), btn.dataset.mpTitle || "");
          });
        });

        essentialGrid.querySelectorAll("[data-mp-dl]").forEach((btn) => {
          btn.addEventListener("click", async (e) => {
            e.stopPropagation();
            const mp = pubs[Number(btn.dataset.mpDl)];
            if (!mp) return;
            btn.disabled = true;
            btn.textContent = t("btn_downloading");
            try {
              const r = await fetch("/api/catalog/download", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ pub: mp.symbol, langwritten: mp.langwritten }),
              });
              if (!r.ok) {
                const err = await r.json().catch(() => ({ detail: r.statusText }));
                throw new Error(err.detail || r.statusText);
              }
              const imported = await r.json();
              showToast(`${t("toast_downloaded")}: ${imported.title}`);
              await loadPublications();
              await loadMeetings(state.meetingsDate);
            } catch (err) {
              showToast(`Error: ${err.message}`, true);
              btn.disabled = false;
              btn.textContent = t("btn_download");
            }
          });
        });
      }
    } catch (err) {
      container.innerHTML = `<div class="loading-box">Error: ${escapeHtml(err.message)}</div>`;
    }
  }

  function renderMeetingsLocalGrid() {
    const meetingPubs = state.publications.filter(
      (p) => p.category === "Встречи" || p.is_meeting_pub === 1
    );
    renderPubCardsInto("meetings-local-grid", meetingPubs, t("dl_empty_meetings"));
  }

  document.getElementById("btn-week-prev").addEventListener("click", () => {
    if (state.meetingsData?.prev_week_date) loadMeetings(state.meetingsData.prev_week_date);
  });
  document.getElementById("btn-week-today").addEventListener("click", () => loadMeetings(null));
  document.getElementById("btn-week-next").addEventListener("click", () => {
    if (state.meetingsData?.next_week_date) loadMeetings(state.meetingsData.next_week_date);
  });

  // ==================== 3. Media Explorer (Video Tree / Audio Tree / Downloaded) & Players ====================
  async function loadVideos(forceRefresh = false) {
    try {
      const res = await fetch(`/api/media/videos?limit=12&refresh=${forceRefresh ? "true" : "false"}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.videos = data.videos || [];
      renderVideosGrid("home-videos-strip", state.videos.slice(0, 6));
    } catch (_) {
      const isRu = state.uiLang === "ru";
      const box = document.getElementById("home-videos-strip");
      if (box) {
        box.innerHTML = `
          <div class="loading-box" style="display:flex;align-items:center;justify-content:center;gap:12px;flex-wrap:wrap;">
            <span>${escapeHtml(isRu ? "Видео появятся при подключении к интернету (или после настройки прокси ⚙)." : "Videos will appear when connected to the internet (or after configuring a proxy ⚙).")}</span>
            <button class="tool-btn" id="btn-retry-home-videos">${isRu ? "↻ Обновить" : "↻ Retry"}</button>
          </div>`;
        document.getElementById("btn-retry-home-videos")?.addEventListener("click", () => loadVideos(true));
      }
    }
  }

  function switchMediaTab(tab) {
    switchLibraryTab(tab === "video" ? "videos" : tab);
  }

  function renderMediaBreadcrumbs() {
    const stack = state.mediaNav[state.mediaTab] || [];
    const nav = document.getElementById("media-breadcrumbs");
    nav.innerHTML = stack
      .map((item, idx) => {
        const isLast = idx === stack.length - 1;
        const sep = idx > 0 ? `<span class="crumb-sep">›</span>` : "";
        return `${sep}<button class="crumb-btn${isLast ? " current" : ""}" data-crumb-idx="${idx}">${escapeHtml(item.name)}</button>`;
      })
      .join("");

    nav.querySelectorAll(".crumb-btn:not(.current)").forEach((btn) => {
      btn.addEventListener("click", () => {
        const idx = Number(btn.dataset.crumbIdx);
        state.mediaNav[state.mediaTab] = stack.slice(0, idx + 1);
        const target = state.mediaNav[state.mediaTab][idx];
        loadMediaCategory(target.key, false);
      });
    });
  }

  async function loadMediaCategory(categoryKey, forceRefresh = false) {
    const stage = document.getElementById("media-stage");
    renderMediaBreadcrumbs();
    stage.innerHTML = `<div class="loading-box">${escapeHtml(t("loading_section"))}</div>`;

    try {
      const res = await fetch(
        `/api/media/category/${encodeURIComponent(categoryKey)}?refresh=${forceRefresh ? "true" : "false"}`
      );
      if (!res.ok) {
        const err = await res.json().catch(() => ({ detail: res.statusText }));
        throw new Error(err.detail || res.statusText);
      }
      const cat = await res.json();
      state.mediaCurrentCategory = cat;

      // Keep breadcrumb name in sync if loaded dynamically
      const stack = state.mediaNav[state.mediaTab];
      if (stack && stack.length > 1 && stack[stack.length - 1].key === cat.key && cat.name) {
        stack[stack.length - 1].name = cat.name;
        renderMediaBreadcrumbs();
      }

      renderMediaCategoryStage(cat);
    } catch (err) {
      stage.innerHTML = `<div class="loading-box">${escapeHtml(tf("error_prefix", { err: err.message }))}</div>`;
    }
  }

  function renderMediaCategoryStage(cat) {
    const stage = document.getElementById("media-stage");
    const subcats = cat.subcategories || [];
    const media = cat.media || [];
    const isAudioTab = state.mediaTab === "audio" || (media.length > 0 && media[0].media_type === "audio");

    let html = "";

    // Subcategories tiles (folders / albums)
    if (subcats.length) {
      const heading =
        cat.key === "VideoOnDemand"
          ? t("media_video_cats")
          : cat.key === "Audio"
            ? t("media_audio_cats")
            : t("media_sections");
      html += `
        <div class="block-header">
          <div>
            <h2>${escapeHtml(heading)}</h2>
            ${cat.description ? `<p class="section-subtitle">${escapeHtml(cat.description)}</p>` : ""}
          </div>
        </div>
        <div class="media-cat-grid">
          ${subcats
            .map((sc, idx) => {
              const thumb = sc.thumbnail_proxy_url || sc.thumbnail_url;
              const fallbackIcon = isAudioTab ? "🎵" : "🎬";
              const countBadge = sc.media_count ? `<span class="media-cat-count">${sc.media_count}</span>` : "";
              return `
                <article class="media-cat-tile" data-subcat-idx="${idx}">
                  <div class="media-cat-cover">
                    ${thumb ? `<img src="${escapeHtml(thumb)}" alt="${escapeHtml(sc.name)}" loading="lazy" />` : fallbackIcon}
                    ${countBadge}
                  </div>
                  <div class="media-cat-body">
                    <div class="media-cat-name">${escapeHtml(sc.name)}</div>
                    ${sc.description ? `<div class="media-cat-desc">${escapeHtml(sc.description)}</div>` : ""}
                  </div>
                </article>`;
            })
            .join("")}
        </div>`;
    }

    // At VideoOnDemand root, also show the "Latest Videos" block!
    if (cat.key === "VideoOnDemand") {
      html += `
        <div class="home-block">
          <div class="block-header">
            <div>
              <h2>${escapeHtml(t("home_latest_videos"))}</h2>
              <p class="section-subtitle">${escapeHtml(t("home_latest_videos_sub"))}</p>
            </div>
            <button id="btn-open-latest-cat" class="link-btn">${escapeHtml(t("media_open_all_latest"))}</button>
          </div>
          <div id="media-latest-videos-strip" class="videos-grid"></div>
        </div>`;
    }

    // Audio tracks album list
    if (media.length && isAudioTab) {
      const albumCover = cat.thumbnail_proxy_url || cat.thumbnail_url || media[0]?.thumbnail_proxy_url;
      const shuffleLabel = state.uiLang === "ru" ? "🔀 Слушать случайно" : "🔀 Shuffle Play";
      html += `
        <div class="audio-album-header">
          <div class="audio-album-cover">
            ${albumCover ? `<img class="audio-album-cover" src="${escapeHtml(albumCover)}" alt="" />` : "🎵"}
          </div>
          <div class="audio-album-info">
            <h2>${escapeHtml(cat.name)}</h2>
            <div class="audio-album-meta">${escapeHtml(tf("media_audio_album_meta", { count: media.length }))}</div>
            <div class="audio-album-actions">
              <button id="btn-play-album-all" class="btn-primary">${escapeHtml(t("media_play_album"))}</button>
              <button id="btn-shuffle-album-all" class="btn-secondary">${escapeHtml(shuffleLabel)}</button>
            </div>
          </div>
        </div>
        <div id="media-audio-tracklist" class="audio-track-list"></div>`;
    } else if (media.length) {
      // Video items grid
      html += `
        <div class="block-header">
          <div>
            <h2>${escapeHtml(cat.name)}</h2>
            <p class="section-subtitle">${escapeHtml(tf("media_videos_count", { count: media.length }))}</p>
          </div>
        </div>
        <div id="media-category-videos" class="videos-grid"></div>`;
    } else if (!subcats.length) {
      html += `<div class="empty-state"><div class="empty-state-icon">📂</div><h3>${escapeHtml(t("media_empty_title"))}</h3><p>${escapeHtml(t("media_empty_desc"))}</p></div>`;
    }

    stage.innerHTML = html;

    // Bind subcategory clicks (drill down with breadcrumb push)
    stage.querySelectorAll(".media-cat-tile").forEach((tile) => {
      tile.addEventListener("click", () => {
        const sc = subcats[Number(tile.dataset.subcatIdx)];
        if (!sc) return;
        state.mediaNav[state.mediaTab].push({ key: sc.key, name: sc.name });
        loadMediaCategory(sc.key, false);
      });
    });

    if (cat.key === "VideoOnDemand") {
      const latestBtn = document.getElementById("btn-open-latest-cat");
      if (latestBtn) {
        latestBtn.addEventListener("click", () => {
          state.mediaNav.video.push({ key: "LatestVideos", name: t("home_latest_videos") });
          loadMediaCategory("LatestVideos", false);
        });
      }
      if (state.videos.length) {
        renderVideosGrid("media-latest-videos-strip", state.videos);
      } else {
        loadVideos(false).then(() => {
          if (document.getElementById("media-latest-videos-strip")) {
            renderVideosGrid("media-latest-videos-strip", state.videos);
          }
        });
      }
    }

    if (media.length && isAudioTab) {
      renderAudioTrackList("media-audio-tracklist", media, cat.name, false);
      const playAll = document.getElementById("btn-play-album-all");
      if (playAll) {
        playAll.addEventListener("click", () => {
          state.audioShuffle = false;
          updateShuffleButtonUI();
          playAudioFromQueue(media, 0, cat.name);
        });
      }
      const shuffleAll = document.getElementById("btn-shuffle-album-all");
      if (shuffleAll) {
        shuffleAll.addEventListener("click", () => startShuffledAudio(media, cat.name));
      }
    } else if (media.length) {
      renderVideosGrid("media-category-videos", media);
    }
  }

  function renderVideosGrid(containerId, videos, allowDelete = false) {
    const grid = document.getElementById(containerId);
    if (!grid) return;
    if (!videos.length) {
      grid.innerHTML = `<div class="empty-state"><div class="empty-state-icon">🎬</div><h3>${escapeHtml(t("media_no_videos"))}</h3><p>${escapeHtml(t("media_no_videos_desc"))}</p></div>`;
      return;
    }
    grid.innerHTML = videos
      .map((v, idx) => {
        const thumb = v.thumbnail_proxy_url || v.thumbnail_url || "";
        const qualities = (v.files || []).map((f) => f.label).join(" · ");
        const showDelete = allowDelete || v.downloaded;
        const langBadgeHtml = allowDelete && (v.lang_badge || v.langwritten)
          ? `<span class="lang-badge">[${escapeHtml(v.lang_badge || getLangBadge(v.langwritten))}]</span> `
          : "";
        const addPlLabel = state.uiLang === "ru" ? "Добавить в плейлист" : "Add to Playlist";
        return `
          <article class="video-card" data-v-idx="${idx}">
            <div class="video-thumb-wrap">
              ${thumb ? `<img class="video-thumb-img" src="${escapeHtml(thumb)}" alt="${escapeHtml(v.title)}" loading="lazy" />` : ""}
              <div class="video-play-badge"><div class="video-play-circle">▶</div></div>
              ${v.downloaded ? `<span class="video-offline-tag">${escapeHtml(t("badge_downloaded"))}</span>` : ""}
              ${v.duration_formatted ? `<span class="video-duration-tag">${escapeHtml(v.duration_formatted)}</span>` : ""}
              <button class="video-add-pl-btn" data-add-pl-video="${idx}" title="${escapeHtml(addPlLabel)}">＋ 📋</button>
              ${showDelete ? `<button class="pub-delete-btn" data-del-video="${escapeHtml(v.guid)}" style="position:absolute;top:8px;right:8px;opacity:1;" title="${escapeHtml(t("btn_delete"))}">🗑</button>` : ""}
            </div>
            <div class="video-card-body">
              <div class="video-card-title">${langBadgeHtml}${escapeHtml(v.title)}</div>
              <div class="video-card-meta">${escapeHtml(qualities)}${v.filesize ? ` · ${formatBytes(v.filesize)}` : ""}</div>
            </div>
          </article>`;
      })
      .join("");

    grid.querySelectorAll(".video-card").forEach((card) => {
      card.addEventListener("click", (e) => {
        if (e.target.closest("[data-del-video]") || e.target.closest("[data-add-pl-video]")) return;
        const v = videos[Number(card.dataset.vIdx)];
        if (v) openVideoPlayer(v);
      });
    });

    grid.querySelectorAll("[data-add-pl-video]").forEach((btn) => {
      btn.addEventListener("click", (e) => {
        e.stopPropagation();
        const v = videos[Number(btn.dataset.addPlVideo)];
        if (v) addVideoObjectToPlaylist(v);
      });
    });

    grid.querySelectorAll("[data-del-video]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        await deleteMediaFile("video", btn.dataset.delVideo);
      });
    });
  }

  function addVideoObjectToPlaylist(video) {
    if (!video || !window.JW_PLAYLISTS) return;
    const files = video.files || [];
    const best = files.find((f) => /720/i.test(f.label)) || files[0];
    const src = (video.downloaded && video.local_url) || (best && best.url) || "";
    if (!src) {
      showToast("Video stream unavailable", true);
      return;
    }
    window.JW_PLAYLISTS.promptAddItem({
      item_type: "video",
      title: video.title || "Video",
      src,
      thumbnail_url: video.thumbnail_proxy_url || video.thumbnail_url || "",
      subtitles_url: video.subtitles_proxy_url || "",
      duration_formatted: video.duration_formatted || "",
    });
  }

  function renderAudioTrackList(containerId, tracks, albumTitle, allowDelete = false) {
    const list = document.getElementById(containerId);
    if (!list) return;
    if (!tracks.length) {
      list.innerHTML = `<div class="empty-state"><div class="empty-state-icon">🎵</div><h3>${escapeHtml(t("media_no_audio"))}</h3><p>${escapeHtml(t("media_no_audio_desc"))}</p></div>`;
      return;
    }

    const activeGuid = state.audioQueue[state.audioIndex]?.guid;
    list.innerHTML = tracks
      .map((tItem, idx) => {
        const isPlaying = activeGuid && activeGuid === tItem.guid;
        const mp3File = (tItem.files || [])[0];
        const sizeTxt = formatBytes(mp3File?.filesize || tItem.filesize || 0);
        const subText = [tItem.album_title || albumTitle, sizeTxt, tItem.downloaded ? t("badge_offline") : ""]
          .filter(Boolean)
          .join(" · ");
        const langBadgeHtml = allowDelete && (tItem.lang_badge || tItem.langwritten)
          ? `<span class="lang-badge">[${escapeHtml(tItem.lang_badge || getLangBadge(tItem.langwritten))}]</span> `
          : "";
        const rightControls = tItem.downloaded
          ? `<span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>
             <button class="track-del-btn" data-del-audio="${escapeHtml(tItem.guid)}" title="${escapeHtml(t("btn_delete"))}">🗑</button>`
          : `<button class="track-dl-btn" data-dl-idx="${idx}">${escapeHtml(t("btn_download"))} MP3</button>`;
        return `
          <div class="audio-track-row${isPlaying ? " playing" : ""}" data-t-idx="${idx}">
            <span class="track-num">${idx + 1}</span>
            <button class="track-play-btn" data-play-idx="${idx}" title="${escapeHtml(t("play_btn_title"))}">${isPlaying ? "❚❚" : "▶"}</button>
            <div class="track-info">
              <div class="track-title">${langBadgeHtml}${escapeHtml(tItem.title)}</div>
              <div class="track-sub">${escapeHtml(subText)}</div>
            </div>
            <span class="track-duration">${escapeHtml(tItem.duration_formatted || "")}</span>
            ${rightControls}
          </div>`;
      })
      .join("");

    list.querySelectorAll("[data-play-idx]").forEach((btn) => {
      btn.addEventListener("click", () => {
        playAudioFromQueue(tracks, Number(btn.dataset.playIdx), albumTitle);
      });
    });

    list.querySelectorAll("[data-dl-idx]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const idx = Number(btn.dataset.dlIdx);
        const track = tracks[idx];
        const mp3 = track?.files?.[0];
        if (!track || !mp3) return;
        btn.disabled = true;
        btn.textContent = t("btn_downloading");
        try {
          const res = await fetch("/api/media/audio/download", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              guid: track.guid,
              title: track.title,
              url: mp3.url,
              album_title: albumTitle || "",
              duration_formatted: track.duration_formatted || "",
              thumbnail_url: track.thumbnail_url || "",
            }),
          });
          if (!res.ok) {
            const err = await res.json().catch(() => ({ detail: res.statusText }));
            throw new Error(err.detail || res.statusText);
          }
          const saved = await res.json();
          track.downloaded = true;
          track.local_url = saved.local_url;
          showToast(`${t("toast_downloaded")} (${formatBytes(saved.filesize)})`);
          renderAudioTrackList(containerId, tracks, albumTitle, allowDelete);
        } catch (err) {
          showToast(`Error: ${err.message}`, true);
          btn.disabled = false;
          btn.textContent = `${t("btn_download")} MP3`;
        }
      });
    });

    list.querySelectorAll("[data-del-audio]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const ok = await deleteMediaFile("audio", btn.dataset.delAudio);
        if (ok) renderAudioTrackList(containerId, tracks, albumTitle, allowDelete);
      });
    });
  }

  // ==================== Global Bottom Audio Player (Queue + Shuffle + Auto-Next + Speed) ====================
  function shuffleCopy(arr) {
    const out = arr.slice();
    for (let i = out.length - 1; i > 0; i--) {
      const j = Math.floor(Math.random() * (i + 1));
      [out[i], out[j]] = [out[j], out[i]];
    }
    return out;
  }

  function updateShuffleButtonUI() {
    const btn = document.getElementById("btn-audio-shuffle");
    if (btn) {
      btn.classList.toggle("active", !!state.audioShuffle);
      btn.title = state.uiLang === "ru"
        ? (state.audioShuffle ? "Случайный порядок: ВКЛ" : "Случайный порядок: ВЫКЛ")
        : (state.audioShuffle ? "Shuffle: ON" : "Shuffle: OFF");
    }
  }

  function startShuffledAudio(tracks, albumTitle = "") {
    if (!tracks || !tracks.length) return;
    state.audioOriginalQueue = tracks.slice();
    state.audioShuffle = true;
    updateShuffleButtonUI();
    const shuffled = shuffleCopy(tracks);
    playAudioFromQueue(shuffled, 0, albumTitle, true);
  }

  function playAudioFromQueue(queue, index, albumTitle = "", keepOriginal = false) {
    if (!queue.length || index < 0 || index >= queue.length) return;
    if (!keepOriginal) {
      state.audioOriginalQueue = queue.slice();
    }
    state.audioQueue = queue;
    state.audioIndex = index;
    state.audioAlbumTitle = albumTitle;
    updateShuffleButtonUI();

    const track = queue[index];
    const srcUrl = track.downloaded && track.local_url ? track.local_url : track.files?.[0]?.url;
    if (!srcUrl) {
      showToast(t("media_audio_unavailable"), true);
      return;
    }

    const bar = document.getElementById("audio-bar");
    const player = document.getElementById("audio-player");
    const cover = document.getElementById("audio-cover");

    bar.classList.remove("hidden");
    document.getElementById("audio-title").textContent = track.title;
    const modeLabel = track.downloaded ? t("media_audio_offline") : t("media_audio_stream");
    const sub = [track.album_title || albumTitle, `${index + 1} / ${queue.length}`, modeLabel]
      .filter(Boolean)
      .join(" · ");
    document.getElementById("audio-subtitle").textContent = sub;

    const thumb = track.thumbnail_proxy_url || track.thumbnail_url;
    if (thumb) {
      cover.src = thumb;
      cover.classList.remove("hidden");
    } else {
      cover.classList.add("hidden");
    }

    player.src = srcUrl;
    player.playbackRate = state.audioSpeed;
    player.play().catch(() => {});

    // Show offline MP3 download button in audio bar if currently streaming remote MP3
    const dlBtn = document.getElementById("btn-audio-dl-current");
    if (dlBtn) {
      if (!track.downloaded && track.files?.[0]?.url) {
        dlBtn.classList.remove("hidden");
        dlBtn.disabled = false;
        dlBtn.textContent = "⬇ MP3";
      } else {
        dlBtn.classList.add("hidden");
      }
    }

    // Refresh active highlight in visible tracklists
    if (document.getElementById("media-audio-tracklist") && state.mediaCurrentCategory) {
      renderAudioTrackList(
        "media-audio-tracklist",
        state.mediaCurrentCategory.media || [],
        state.mediaCurrentCategory.name,
        false
      );
    }
  }

  document.getElementById("btn-audio-dl-current").addEventListener("click", async () => {
    const track = state.audioQueue[state.audioIndex];
    const mp3Url = track?.files?.[0]?.url || track?.url;
    if (!track || !mp3Url) return;
    const btn = document.getElementById("btn-audio-dl-current");
    btn.disabled = true;
    btn.textContent = "⏳...";
    try {
      const res = await fetch("/api/media/audio/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          guid: track.guid,
          title: track.title,
          url: mp3Url,
          album_title: state.audioAlbumTitle || "",
          duration_formatted: track.duration_formatted || "",
          thumbnail_url: track.thumbnail_url || "",
        }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const saved = await res.json();
      track.downloaded = true;
      track.local_url = saved.local_url;
      btn.classList.add("hidden");
      showToast(tf("media_audio_saved", { size: formatBytes(saved.filesize) }));
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
      btn.disabled = false;
      btn.textContent = "⬇ MP3";
    }
  });

  const audioPlayerEl = document.getElementById("audio-player");
  audioPlayerEl.addEventListener("ended", () => {
    if (state.audioIndex >= 0 && state.audioIndex + 1 < state.audioQueue.length) {
      playAudioFromQueue(state.audioQueue, state.audioIndex + 1, state.audioAlbumTitle, true);
    } else if (state.audioShuffle && state.audioOriginalQueue?.length > 1) {
      // Loop seamlessly in a fresh random order when shuffle is active
      startShuffledAudio(state.audioOriginalQueue, state.audioAlbumTitle);
    }
  });
  audioPlayerEl.addEventListener("loadedmetadata", () => {
    audioPlayerEl.playbackRate = state.audioSpeed;
  });

  document.getElementById("btn-audio-shuffle")?.addEventListener("click", () => {
    state.audioShuffle = !state.audioShuffle;
    updateShuffleButtonUI();
    const cur = state.audioQueue[state.audioIndex];
    if (!state.audioQueue.length) return;
    if (state.audioShuffle) {
      const rest = state.audioQueue.filter((_, i) => i !== state.audioIndex);
      state.audioQueue = cur ? [cur, ...shuffleCopy(rest)] : shuffleCopy(state.audioQueue);
      state.audioIndex = 0;
      showToast(state.uiLang === "ru" ? "🔀 Случайный порядок включён" : "🔀 Shuffle enabled");
    } else if (state.audioOriginalQueue?.length) {
      state.audioQueue = state.audioOriginalQueue.slice();
      const idx = cur ? state.audioQueue.findIndex((tItem) => tItem.guid === cur.guid) : 0;
      state.audioIndex = idx >= 0 ? idx : 0;
      showToast(state.uiLang === "ru" ? "Последовательный порядок" : "Sequential order");
    }
  });

  document.getElementById("btn-audio-prev").addEventListener("click", () => {
    if (state.audioIndex > 0) {
      playAudioFromQueue(state.audioQueue, state.audioIndex - 1, state.audioAlbumTitle, true);
    }
  });
  document.getElementById("btn-audio-next").addEventListener("click", () => {
    if (state.audioIndex + 1 < state.audioQueue.length) {
      playAudioFromQueue(state.audioQueue, state.audioIndex + 1, state.audioAlbumTitle, true);
    } else if (state.audioShuffle && state.audioOriginalQueue?.length > 1) {
      startShuffledAudio(state.audioOriginalQueue, state.audioAlbumTitle);
    }
  });
  document.getElementById("btn-audio-close").addEventListener("click", () => {
    audioPlayerEl.pause();
    audioPlayerEl.removeAttribute("src");
    audioPlayerEl.load();
    state.audioIndex = -1;
    document.getElementById("audio-bar").classList.add("hidden");
  });

  document.querySelectorAll(".speed-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      state.audioSpeed = Number(btn.dataset.speed) || 1;
      audioPlayerEl.playbackRate = state.audioSpeed;
      document.querySelectorAll(".speed-btn").forEach((b) => b.classList.toggle("active", b === btn));
    });
  });

  // ==================== Downloaded Media Alias ====================
  async function loadDownloadedMedia() {
    await loadUnifiedDownloadedLibrary();
  }

  function openVideoPlayer(video) {
    state.activeVideo = video;
    const modal = document.getElementById("video-modal");
    const player = document.getElementById("video-player");
    document.getElementById("video-modal-title").textContent = video.title;
    document.getElementById("video-modal-duration").textContent = video.duration_formatted || "";
    document.getElementById("video-modal-desc").textContent = video.description || "";

    // Pause background audio if playing
    if (!audioPlayerEl.paused) audioPlayerEl.pause();

    let initialSource = null;
    if (video.downloaded && video.local_url) {
      initialSource = { label: tf("media_offline_label", { q: video.downloaded_quality }), url: video.local_url, isOffline: true };
    } else {
      initialSource =
        video.files.find((f) => f.label === "480p") ||
        video.files.find((f) => f.label === "720p") ||
        video.files[0];
    }

    state.activeVideoQuality = initialSource;
    renderVideoQualityPills(video);

    player.src = initialSource.url;
    setupLocalVideoSubtitles(player, video);
    const addPlBtn = document.getElementById("btn-video-add-playlist");
    if (addPlBtn) {
      addPlBtn.textContent = state.uiLang === "ru" ? "＋ 📋 В плейлист" : "＋ 📋 Add to Playlist";
      addPlBtn.onclick = () => addVideoObjectToPlaylist(video);
    }
    modal.classList.remove("hidden");
    player.play().catch(() => {});
    updateVideoDownloadButton(video);
  }

  function setupLocalVideoSubtitles(player, video) {
    player.querySelectorAll("track").forEach((tr) => tr.remove());
    const ccBtn = document.getElementById("btn-video-cc");
    const subUrl = video.subtitles_proxy_url || "";
    const enabled = String(state.settings?.subtitles_enabled || "false").toLowerCase() === "true";

    if (!subUrl) {
      if (ccBtn) ccBtn.classList.add("hidden");
      return;
    }

    const tr = document.createElement("track");
    tr.kind = "subtitles";
    tr.label = "Subtitles";
    tr.srclang = "auto";
    tr.src = subUrl;
    tr.default = enabled;
    player.appendChild(tr);

    const applyMode = (on) => {
      const tracks = player.textTracks;
      if (tracks) {
        for (let i = 0; i < tracks.length; i++) {
          tracks[i].mode = on ? "showing" : "hidden";
        }
      }
      if (ccBtn) ccBtn.classList.toggle("active", on);
    };

    tr.addEventListener("load", () => applyMode(String(state.settings?.subtitles_enabled || "false").toLowerCase() === "true"));
    applyMode(enabled);

    if (ccBtn) {
      ccBtn.classList.remove("hidden");
      ccBtn.textContent = state.uiLang === "ru" ? "CC Субтитры" : "CC Subtitles";
      ccBtn.onclick = async () => {
        const next = !(String(state.settings?.subtitles_enabled || "false").toLowerCase() === "true");
        state.settings.subtitles_enabled = next ? "true" : "false";
        applyMode(next);
        await saveSettings({ subtitles_enabled: next ? "true" : "false" });
        window.dispatchEvent(new CustomEvent("jw:subtitles-toggled", { detail: { enabled: next } }));
      };
    }
  }

  function renderVideoQualityPills(video) {
    const wrap = document.getElementById("video-quality-pills");
    const options = [];
    if (video.downloaded && video.local_url) {
      options.push({
        label: tf("media_offline_label", { q: video.downloaded_quality }),
        url: video.local_url,
        filesize: 0,
        isOffline: true,
      });
    }
    for (const f of video.files || []) {
      if (f.url && f.url !== video.local_url) {
        options.push({ ...f, isOffline: false });
      }
    }

    wrap.innerHTML = options
      .map((opt, idx) => {
        const isActive = state.activeVideoQuality?.url === opt.url;
        const sizeLabel = opt.filesize ? ` (${formatBytes(opt.filesize)})` : "";
        return `<button class="quality-pill${opt.isOffline ? " offline-pill" : ""}${isActive ? " active" : ""}" data-idx="${idx}">${escapeHtml(opt.label)}${escapeHtml(sizeLabel)}</button>`;
      })
      .join("");

    wrap.querySelectorAll(".quality-pill").forEach((btn) => {
      btn.addEventListener("click", () => {
        const opt = options[Number(btn.dataset.idx)];
        if (!opt || opt.url === state.activeVideoQuality?.url) return;
        const player = document.getElementById("video-player");
        const prevTime = player.currentTime || 0;
        const wasPlaying = !player.paused;
        state.activeVideoQuality = opt;
        renderVideoQualityPills(video);
        updateVideoDownloadButton(video);
        player.src = opt.url;
        player.addEventListener(
          "loadedmetadata",
          () => {
            if (prevTime > 0 && prevTime < player.duration) player.currentTime = prevTime;
            if (wasPlaying) player.play().catch(() => {});
          },
          { once: true }
        );
      });
    });
  }

  function updateVideoDownloadButton(video) {
    const btn = document.getElementById("btn-download-mp4");
    const delBtn = document.getElementById("btn-delete-mp4");
    btn.disabled = false;
    if (video.downloaded) {
      btn.textContent = `${t("badge_downloaded")} (${video.downloaded_quality})`;
      if (delBtn) delBtn.classList.remove("hidden");
    } else {
      const q = state.activeVideoQuality?.label || "MP4";
      btn.textContent = `${t("video_dl_mp4")} (${q})`;
      if (delBtn) delBtn.classList.add("hidden");
    }
  }

  document.getElementById("btn-delete-mp4").addEventListener("click", async () => {
    const video = state.activeVideo;
    if (!video) return;
    const ok = await deleteMediaFile("video", video.guid);
    if (ok) {
      video.downloaded = false;
      video.local_url = null;
      video.downloaded_quality = null;
      renderVideoQualityPills(video);
      updateVideoDownloadButton(video);
    }
  });

  document.getElementById("btn-download-mp4").addEventListener("click", async () => {
    const video = state.activeVideo;
    if (!video) return;
    const chosen = state.activeVideoQuality?.isOffline
      ? video.files[0]
      : state.activeVideoQuality || video.files[0];
    if (!chosen) return;

    const btn = document.getElementById("btn-download-mp4");
    btn.disabled = true;
    btn.textContent = tf("media_downloading_quality", { q: chosen.label });
    try {
      const res = await fetch("/api/media/videos/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          guid: video.guid,
          title: video.title,
          quality: chosen.label,
          url: chosen.url,
          duration_formatted: video.duration_formatted || "",
          thumbnail_url: video.thumbnail_url || "",
          subtitles_url: video.subtitles_url || "",
        }),
      });
      if (!res.ok) {
        const err = await res.json().catch(() => ({ detail: res.statusText }));
        throw new Error(err.detail || res.statusText);
      }
      const saved = await res.json();
      video.downloaded = true;
      video.local_url = saved.local_url;
      video.downloaded_quality = saved.quality;
      showToast(tf("media_video_saved", { q: saved.quality, size: formatBytes(saved.filesize) }));
      renderVideoQualityPills(video);
      updateVideoDownloadButton(video);
      renderVideosGrid("home-videos-strip", state.videos.slice(0, 6));
      if (state.section === "library" && state.libTab === "downloaded") loadUnifiedDownloadedLibrary();
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
      updateVideoDownloadButton(video);
    }
  });

  function closeVideoPlayer() {
    const player = document.getElementById("video-player");
    player.pause();
    player.removeAttribute("src");
    player.load();
    document.getElementById("video-modal").classList.add("hidden");
  }

  document.getElementById("btn-close-video").addEventListener("click", closeVideoPlayer);
  document.getElementById("video-modal").addEventListener("click", (e) => {
    if (e.target.id === "video-modal") closeVideoPlayer();
  });
  document.getElementById("btn-refresh-media").addEventListener("click", () => {
    const stack = state.mediaNav[state.mediaTab];
    if (stack?.length) loadMediaCategory(stack[stack.length - 1].key, true);
  });

  // ==================== 4. Online Catalog v4 ====================
  async function loadCatalog(reset = true) {
    const grid = document.getElementById("catalog-grid");
    const sub = document.getElementById("catalog-meta-subtitle");
    const loadMoreWrap = document.getElementById("catalog-load-more-wrap");

    if (reset) {
      state.catalog.offset = 0;
      state.catalog.items = [];
      grid.innerHTML = `<div class="loading-box">${escapeHtml(t("catalog_loading"))}</div>`;
      loadMoreWrap.classList.add("hidden");
    }

    try {
      const params = new URLSearchParams({
        limit: String(state.catalog.limit),
        offset: String(state.catalog.offset),
      });
      if (state.catalog.category && state.catalog.category !== "All" && state.catalog.category !== "Все") {
        params.set("category", state.catalog.category);
      }
      if (state.catalog.search.trim()) {
        params.set("search", state.catalog.search.trim());
      }

      const res = await fetch(`/api/catalog?${params.toString()}`);
      if (!res.ok) {
        const err = await res.json().catch(() => ({ detail: res.statusText }));
        throw new Error(err.detail || res.statusText);
      }
      const data = await res.json();
      state.catalog.total = data.total;
      state.catalog.items = reset ? data.items : state.catalog.items.concat(data.items);
      state.catalog.offset = state.catalog.items.length;
      state.catalog.loaded = true;

      sub.textContent = `${data.total} · ${data.langwritten} · Catalog v4`;
      renderCatalogGrid();
      loadMoreWrap.classList.toggle("hidden", state.catalog.items.length >= state.catalog.total);
    } catch (err) {
      grid.innerHTML = `<div class="loading-box">Error: ${escapeHtml(err.message)}</div>`;
    }
  }

  function renderCatalogGrid() {
    const grid = document.getElementById("catalog-grid");
    if (!state.catalog.items.length) {
      grid.innerHTML = `
        <div class="empty-state">
          <div class="empty-state-icon">🔍</div>
          <h3>${escapeHtml(t("catalog_no_results"))}</h3>
          <p>${escapeHtml(t("catalog_no_results_desc"))}</p>
        </div>`;
      return;
    }

    grid.innerHTML = state.catalog.items
      .map((item, idx) => {
        const coverHtml = item.cover_proxy_url
          ? `<img class="pub-cover-img" src="${escapeHtml(item.cover_proxy_url)}" alt="${escapeHtml(item.title)}" loading="lazy" />`
          : `<div class="pub-cover-fallback">${escapeHtml(item.key_symbol.toUpperCase())}</div>`;
        const issueStr = item.issue_tag ? String(item.issue_tag).slice(0, 6) : "";
        const metaLine = [item.key_symbol, issueStr || item.year || "", formatBytes(item.size_bytes)]
          .filter(Boolean)
          .join(" · ");
        const statusBadge = item.downloaded ? `<span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>` : "";
        const actionsHtml = item.downloaded
          ? `<div class="card-action-row">
               <button class="catalog-action-btn open" data-idx="${idx}">${escapeHtml(t("btn_open"))}</button>
               <button class="card-del-icon-btn" data-cat-del="${idx}" title="${escapeHtml(t("btn_delete"))}">🗑</button>
             </div>`
          : `<div class="card-action-row">
               <button class="catalog-action-btn download" data-idx="${idx}">${escapeHtml(t("btn_download"))}</button>
             </div>`;

        return `
          <article class="pub-card catalog-card" data-idx="${idx}">
            <div class="pub-cover-wrap">
              ${coverHtml}
              <div class="pub-badge-row">
                <span class="pub-cat-badge">${escapeHtml(translateCategory(item.category))}</span>
                ${statusBadge}
              </div>
            </div>
            <div class="pub-card-body">
              <div class="pub-card-title">${escapeHtml(item.title)}</div>
              ${item.cover_title ? `<div class="pub-card-meta">${escapeHtml(item.cover_title)}</div>` : ""}
              <div class="pub-card-footer"><span>${escapeHtml(metaLine)}</span></div>
              ${actionsHtml}
            </div>
          </article>`;
      })
      .join("");

    grid.querySelectorAll(".catalog-action-btn").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const item = state.catalog.items[Number(btn.dataset.idx)];
        if (!item) return;

        if (item.downloaded && item.local_pub_id) {
          openPublication(item.local_pub_id);
          return;
        }

        btn.disabled = true;
        btn.textContent = t("btn_downloading");
        try {
          const issueParam = item.issue_tag ? String(item.issue_tag) : null;
          const res = await fetch("/api/catalog/download", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              pub: item.key_symbol || item.symbol,
              issue: issueParam,
              langwritten: item.langwritten,
            }),
          });
          if (!res.ok) {
            const err = await res.json().catch(() => ({ detail: res.statusText }));
            throw new Error(err.detail || res.statusText);
          }
          const imported = await res.json();
          item.downloaded = true;
          item.local_pub_id = imported.id;
          if (imported.cover_url) item.cover_proxy_url = imported.cover_url;
          showToast(`${t("toast_downloaded")}: ${imported.title}`);
          await loadPublications();
          renderCatalogGrid();
        } catch (err) {
          showToast(`Error: ${err.message}`, true);
          btn.disabled = false;
          btn.textContent = t("btn_download");
        }
      });
    });

    grid.querySelectorAll("[data-cat-del]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const item = state.catalog.items[Number(btn.dataset.catDel)];
        if (item?.local_pub_id) await deletePublicationById(item.local_pub_id, item.title);
      });
    });
  }

  let catalogSearchTimer = null;
  document.getElementById("catalog-search").addEventListener("input", (e) => {
    clearTimeout(catalogSearchTimer);
    catalogSearchTimer = setTimeout(() => {
      state.catalog.search = e.target.value;
      loadCatalog(true);
    }, 260);
  });

  document.getElementById("btn-sync-catalog").addEventListener("click", async () => {
    const btn = document.getElementById("btn-sync-catalog");
    btn.disabled = true;
    btn.textContent = t("catalog_syncing");
    try {
      const res = await fetch("/api/catalog/sync", { method: "POST" });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const info = await res.json();
      showToast(tf("catalog_synced", { count: info.count }));
      await loadCatalog(true);
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    } finally {
      btn.disabled = false;
      btn.textContent = t("catalog_sync");
    }
  });

  document.getElementById("btn-catalog-more").addEventListener("click", () => loadCatalog(false));

  // ==================== Local Library Rendering ====================
  async function loadPublications() {
    try {
      const res = await fetch("/api/publications");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      state.publications = await res.json();
      renderHomeLibraryStrip();
      if (state.section === "meetings") renderMeetingsLocalGrid();
      if (state.section === "library" && state.libTab === "downloaded") loadUnifiedDownloadedLibrary();
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    }
  }

  function renderHomeLibraryStrip() {
    renderPubCardsInto(
      "home-library-strip",
      state.publications.slice(0, 8),
      t("dl_empty_home")
    );
  }

  function renderPubCardsInto(containerId, pubs, emptyText, showDiskSize = false) {
    const grid = document.getElementById(containerId);
    if (!grid) return;
    if (!pubs.length) {
      grid.innerHTML = `
        <div class="empty-state">
          <div class="empty-state-icon">📚</div>
          <h3>${escapeHtml(t("empty_title"))}</h3>
          <p>${escapeHtml(emptyText)}</p>
        </div>`;
      return;
    }

    grid.innerHTML = pubs
      .map((pub) => {
        const coverHtml = pub.cover_url
          ? `<img class="pub-cover-img" src="${escapeHtml(pub.cover_url)}" alt="${escapeHtml(pub.title)}" loading="lazy" />`
          : `<div class="pub-cover-fallback">${escapeHtml(pub.symbol.toUpperCase())}</div>`;
        const issueLabel = pub.year ? `${pub.symbol} · ${pub.year}` : pub.symbol;
        const langBadge = pub.lang_badge || getLangBadge(pub.language);
        const rightMeta = showDiskSize && pub.disk_bytes
          ? `<span class="lang-badge">[${escapeHtml(langBadge)}]</span> ${escapeHtml(formatBytes(pub.disk_bytes))}`
          : `<span class="lang-badge">[${escapeHtml(langBadge)}]</span>`;
        return `
          <article class="pub-card" data-pub-id="${pub.id}">
            <div class="pub-cover-wrap">
              ${coverHtml}
              <div class="pub-badge-row">
                <span class="pub-cat-badge">${escapeHtml(translateCategory(pub.category))}</span>
                <span class="dl-status-badge">${escapeHtml(t("badge_downloaded"))}</span>
              </div>
            </div>
            <div class="pub-card-body">
              <div class="pub-card-title">${escapeHtml(pub.title)}</div>
              ${pub.cover_title ? `<div class="pub-card-meta">${escapeHtml(pub.cover_title)}</div>` : ""}
              <div class="pub-card-footer">
                <span>${escapeHtml(issueLabel)}</span>
                <span>${rightMeta}</span>
              </div>
              <div class="card-action-row">
                <button class="catalog-action-btn open" data-open-pub="${pub.id}">${escapeHtml(t("btn_open"))}</button>
                <button class="card-del-icon-btn" data-delete-id="${pub.id}" title="${escapeHtml(t("btn_delete"))}">🗑</button>
              </div>
            </div>
          </article>`;
      })
      .join("");

    grid.querySelectorAll(".pub-card").forEach((card) => {
      card.addEventListener("click", (e) => {
        if (e.target.closest("[data-delete-id]")) return;
        openPublication(Number(card.dataset.pubId));
      });
    });

    grid.querySelectorAll("[data-delete-id]").forEach((btn) => {
      btn.addEventListener("click", async (e) => {
        e.stopPropagation();
        const pubId = Number(btn.dataset.deleteId);
        const pub = state.publications.find((p) => p.id === pubId);
        await deletePublicationById(pubId, pub?.title || "");
      });
    });
  }

  // ==================== Reader & TOC ====================
  async function openPublication(pubId, initialDocId = null, focusPara = null) {
    const localPub = state.publications.find((p) => p.id === pubId);
    if (localPub && localPub.category === "Библия" && initialDocId === null) {
      switchSection("bible");
      return;
    }
    try {
      const res = await fetch(`/api/publications/${pubId}/toc`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.activePub = data.publication;
      state.activeToc = data.toc;
      state.mepsToDocId = data.meps_to_doc_id || {};

      document.getElementById("subbar").classList.add("hidden");
      showOnlyView("view-reader");
      document.getElementById("toc-drawer").classList.remove("collapsed");
      document.getElementById("bible-drawer").classList.add("collapsed");

      renderTocHeader(state.activePub);
      renderTocTree(state.activeToc.items || []);

      const targetDoc =
        initialDocId !== null && initialDocId !== undefined
          ? initialDocId
          : state.activeToc.default_doc_id;
      if (targetDoc !== null && targetDoc !== undefined) {
        await openDocument(targetDoc, focusPara);
      } else {
        document.getElementById("reader-content").innerHTML = `<p>${escapeHtml(t("ref_no_docs"))}</p>`;
      }
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    }
  }

  function renderTocHeader(pub) {
    const el = document.getElementById("toc-pub-card");
    const thumb = pub.cover_url
      ? `<img class="toc-pub-thumb" src="${escapeHtml(pub.cover_url)}" alt="" />`
      : `<div class="toc-pub-thumb"></div>`;
    el.innerHTML = `
      ${thumb}
      <div class="toc-pub-info">
        <div class="toc-pub-title">${escapeHtml(pub.title)}</div>
        <div class="toc-pub-sub">${escapeHtml(translateCategory(pub.category))} · ${escapeHtml(pub.symbol)} · [${escapeHtml(pub.lang_badge || getLangBadge(pub.language))}]</div>
      </div>`;
  }

  function buildTocListHtml(items) {
    if (!items || !items.length) return "";
    return `<ul class="toc-list">${items
      .map((item) => {
        const hasDoc = item.document_id !== null && item.document_id !== undefined;
        const btnClass = hasDoc ? "toc-item-btn" : "toc-item-btn group-label";
        const dataAttr = hasDoc ? `data-doc-id="${item.document_id}"` : "";
        const ctx = item.context_title
          ? `<span class="toc-item-context">${escapeHtml(item.context_title)}</span>`
          : "";
        return `
          <li>
            <button class="${btnClass}" ${dataAttr}>
              ${ctx}
              <span>${escapeHtml(item.title)}</span>
            </button>
            ${buildTocListHtml(item.children)}
          </li>`;
      })
      .join("")}</ul>`;
  }

  function renderTocTree(items) {
    const container = document.getElementById("toc-tree");
    container.innerHTML = buildTocListHtml(items);
    container.querySelectorAll(".toc-item-btn[data-doc-id]").forEach((btn) => {
      btn.addEventListener("click", () => openDocument(Number(btn.dataset.docId)));
    });
  }

  async function openDocument(docId, focusPara = null) {
    if (!state.activePub) return;
    try {
      const res = await fetch(`/api/publications/${state.activePub.id}/documents/${docId}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const doc = await res.json();
      state.activeDoc = doc;

      document.querySelectorAll("#toc-tree .toc-item-btn").forEach((btn) => {
        btn.classList.toggle("active", Number(btn.dataset.docId) === doc.document_id);
      });

      document.getElementById("reader-breadcrumb").textContent =
        `${state.activePub.title}  /  ${doc.title}`;

      const contentEl = document.getElementById("reader-content");
      contentEl.innerHTML = doc.html || `<p>${escapeHtml(t("ref_empty_doc"))}</p>`;
      applyHighlightsToContainer(contentEl, doc.highlights || []);
      wireStudyAnswerFields(contentEl, state.activePub.id, doc.document_id, doc.study_answers || {});
      document.getElementById("reader-scroll").scrollTop = 0;

      if (focusPara) {
        const pEl = contentEl.querySelector(`[data-pid="${focusPara}"], #p${focusPara}`);
        if (pEl) {
          pEl.classList.add("para-target-flash");
          pEl.scrollIntoView({ behavior: "smooth", block: "center" });
        }
      }

      const pager = document.getElementById("reader-pager");
      const prevBtn = document.getElementById("btn-prev-doc");
      const nextBtn = document.getElementById("btn-next-doc");
      pager.classList.remove("hidden");
      prevBtn.disabled = doc.prev_doc_id === null;
      nextBtn.disabled = doc.next_doc_id === null;
      prevBtn.onclick = () => doc.prev_doc_id !== null && openDocument(doc.prev_doc_id);
      nextBtn.onclick = () => doc.next_doc_id !== null && openDocument(doc.next_doc_id);

      // Asynchronously check MP3 audio for this document
      loadDocumentAudio(state.activePub.id, doc.document_id, state.activePub.title);
      window.dispatchEvent(new CustomEvent("jw:document-opened", {
        detail: { pub: state.activePub, doc },
      }));
    } catch (err) {
      showToast(`Error loading article: ${err.message}`, true);
    }
  }

  function wireStudyAnswerFields(container, pubId, docId, savedAnswers) {
    const statusPill = document.getElementById("answer-save-status");
    let hideTimer = null;
    const flashSaved = () => {
      if (!statusPill) return;
      statusPill.classList.remove("hidden");
      clearTimeout(hideTimer);
      hideTimer = setTimeout(() => statusPill.classList.add("hidden"), 1800);
    };

    const textareas = container.querySelectorAll(".gen-field textarea, textarea");
    textareas.forEach((ta, idx) => {
      const fieldId = ta.id || ta.name || `field_${idx}`;
      if (savedAnswers && savedAnswers[fieldId] !== undefined) {
        ta.value = savedAnswers[fieldId];
      }
      let debounceTimer = null;
      const persist = async () => {
        try {
          await fetch(`/api/publications/${pubId}/documents/${docId}/answers`, {
            method: "PUT",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ field_id: fieldId, answer_text: ta.value }),
          });
          if (state.activeDoc) {
            state.activeDoc.study_answers = state.activeDoc.study_answers || {};
            state.activeDoc.study_answers[fieldId] = ta.value;
          }
          flashSaved();
        } catch (_) {}
      };
      ta.addEventListener("input", () => {
        clearTimeout(debounceTimer);
        debounceTimer = setTimeout(persist, 450);
      });
      ta.addEventListener("blur", () => {
        clearTimeout(debounceTimer);
        persist();
      });
    });
  }

  async function loadDocumentAudio(pubId, docId, pubTitle) {
    const audioBtn = document.getElementById("btn-doc-audio");
    state.activeDocAudio = null;
    audioBtn.classList.add("hidden");
    try {
      const res = await fetch(`/api/publications/${pubId}/documents/${docId}/audio`);
      if (!res.ok) return;
      const data = await res.json();
      if (data.available && data.track) {
        state.activeDocAudio = {
          guid: data.track.guid,
          title: data.track.title || state.activeDoc?.title || t("media_audio_root"),
          album_title: pubTitle,
          downloaded: data.track.downloaded,
          local_url: data.track.local_url,
          files: [{ label: "MP3", url: data.track.url, filesize: data.track.filesize || 0 }],
        };
        audioBtn.classList.remove("hidden");
        audioBtn.textContent = data.track.downloaded ? t("reader_audio_offline") : t("reader_audio");
      }
    } catch (_) {}
  }

  document.getElementById("btn-doc-audio").addEventListener("click", () => {
    if (state.activeDocAudio) {
      playAudioFromQueue([state.activeDocAudio], 0, state.activeDocAudio.album_title);
    }
  });

  // ==================== 5. JW Library Bible Navigator (Books -> Chapters -> Reader) ====================
  async function loadBibleBooksScreen() {
    const stage = document.getElementById("bible-stage");
    stage.innerHTML = `<div class="loading-box">${escapeHtml(t("loading_bible"))}</div>`;
    try {
      const res = await fetch("/api/bible/books");
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      state.bible.installed = data.installed;
      state.bible.publication = data.publication;
      state.bible.books = data.books || [];

      const hint = document.getElementById("bible-edition-hint");
      if (hint) {
        hint.textContent = data.installed ? data.publication.title : t("bible_not_installed");
      }
      const dlRsgBtn = document.getElementById("btn-bible-dl-rsg");
      if (dlRsgBtn) {
        dlRsgBtn.classList.toggle("hidden", !data.installed || Boolean(data.research_guide_installed));
      }

      if (!data.installed) {
        stage.innerHTML = `
          <div class="bible-download-hero">
            <div class="bible-download-icon">📖</div>
            <h2>${escapeHtml(t("bible_download_title"))} (${escapeHtml(data.langwritten || state.pubLang)})</h2>
            <p>${escapeHtml(t("bible_download_desc"))}</p>
            <button id="btn-download-nwtsty" class="btn-primary bible-dl-big-btn">${escapeHtml(t("bible_dl_bundle"))}</button>
          </div>`;
        document.getElementById("btn-download-nwtsty").addEventListener("click", async (e) => {
          const btn = e.currentTarget;
          btn.disabled = true;
          btn.textContent = t("btn_downloading");
          try {
            const r = await fetch(`/api/bible/download-bundle?langwritten=${encodeURIComponent(state.pubLang)}`, {
              method: "POST",
            });
            if (!r.ok) {
              const err = await r.json().catch(() => ({ detail: r.statusText }));
              throw new Error(err.detail || r.statusText);
            }
            showToast(`${t("toast_downloaded")}: nwtsty + rsg`);
            await loadPublications();
            await loadBibleBooksScreen();
          } catch (err) {
            showToast(`Error: ${err.message}`, true);
            btn.disabled = false;
            btn.textContent = t("bible_dl_bundle");
          }
        });
        return;
      }

      renderBibleBooksGrid();
    } catch (err) {
      stage.innerHTML = `<div class="loading-box">Error: ${escapeHtml(err.message)}</div>`;
    }
  }

  function renderBibleBooksGrid() {
    const stage = document.getElementById("bible-stage");
    const hebrew = state.bible.books.filter((b) => b.testament === "hebrew");
    const greek = state.bible.books.filter((b) => b.testament === "greek");

    const renderGroup = (list) =>
      list
        .map(
          (b) => `
        <button class="bible-book-tile bg-${escapeHtml(b.group)}" data-book-num="${b.book_number}" title="${escapeHtml(b.name || b.name_en)} (${b.chapter_count})">
          <span class="bible-book-abbr">${escapeHtml(b.abbr)}</span>
          <span class="bible-book-sub">${escapeHtml(b.name || b.name_en)}</span>
        </button>`
        )
        .join("");

    stage.innerHTML = `
      <div class="bible-testament-block">
        <div class="bible-testament-title">${escapeHtml(t("bible_hebrew"))}</div>
        <div class="bible-books-grid">${renderGroup(hebrew)}</div>
      </div>
      <div class="bible-testament-block">
        <div class="bible-testament-title">${escapeHtml(t("bible_greek"))}</div>
        <div class="bible-books-grid">${renderGroup(greek)}</div>
      </div>`;

    stage.querySelectorAll(".bible-book-tile").forEach((btn) => {
      btn.addEventListener("click", () => {
        const bnum = Number(btn.dataset.bookNum);
        const book = state.bible.books.find((x) => x.book_number === bnum);
        if (book) renderBibleChaptersGrid(book);
      });
    });
  }

  function renderBibleChaptersGrid(book) {
    state.bible.selectedBook = book;
    const stage = document.getElementById("bible-stage");
    const chapters = Array.from({ length: book.chapter_count }, (_, i) => i + 1);

    stage.innerHTML = `
      <div class="bible-chapters-header">
        <div class="bible-chapters-header-left">
          <button id="btn-back-to-books" class="tool-btn">${escapeHtml(t("bible_all_books"))}</button>
          <h1>${escapeHtml(book.name || book.name_en)}</h1>
        </div>
        ${
          book.intro_doc_id || book.outline_doc_id
            ? `<button id="btn-book-intro" class="btn-secondary">${escapeHtml(t("bible_intro"))}</button>`
            : ""
        }
      </div>
      <div class="bible-chapters-grid">
        ${chapters
          .map((ch) => `<button class="bible-chapter-tile" data-ch="${ch}">${ch}</button>`)
          .join("")}
      </div>`;

    document.getElementById("btn-back-to-books").addEventListener("click", renderBibleBooksGrid);
    const introBtn = document.getElementById("btn-book-intro");
    if (introBtn) {
      introBtn.addEventListener("click", () => openBibleBookIntro(book.book_number));
    }
    stage.querySelectorAll(".bible-chapter-tile").forEach((btn) => {
      btn.addEventListener("click", () => openBibleChapter(book.book_number, Number(btn.dataset.ch)));
    });
  }

  async function openBibleBookIntro(bookNum) {
    try {
      const res = await fetch(`/api/bible/books/${bookNum}/intro`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const doc = await res.json();
      openReferenceDrawerHtml({
        typeLabel: t("bible_intro"),
        heading: doc.book_title || doc.title,
        bodyHtml: `<div class="ref-article-html">${doc.html}</div>`,
      });
    } catch (err) {
      showToast(`Error: ${err.message}`, true);
    }
  }

  function populateBibleSelectors(bookNum, chapterNum, totalChapters) {
    const bookSel = document.getElementById("bible-book-select");
    const chSel = document.getElementById("bible-chapter-select");

    bookSel.innerHTML = state.bible.books
      .map(
        (b) =>
          `<option value="${b.book_number}" ${b.book_number === bookNum ? "selected" : ""}>${escapeHtml(b.name || b.name_en)}</option>`
      )
      .join("");

    chSel.innerHTML = Array.from({ length: totalChapters }, (_, i) => i + 1)
      .map(
        (c) => `<option value="${c}" ${c === chapterNum ? "selected" : ""}>${escapeHtml(t("bible_chapter"))} ${c}</option>`
      )
      .join("");
  }

  async function openBibleChapter(bookNum, chapterNum, highlightVerse = null) {
    try {
      if (!state.bible.books.length) {
        const st = await (await fetch("/api/bible/status")).json();
        state.bible.installed = st.installed;
        state.bible.publication = st.publication;
        state.bible.books = st.books || [];
      }

      const res = await fetch(`/api/bible/books/${bookNum}/chapters/${chapterNum}`);
      if (!res.ok) {
        const err = await res.json().catch(() => ({ detail: res.statusText }));
        throw new Error(err.detail || res.statusText);
      }
      const ch = await res.json();
      state.bible.currentChapter = ch;

      // Highlight Библия nav tab
      state.section = "bible";
      document.querySelectorAll(".nav-tab").forEach((btn) => {
        btn.classList.toggle("active", btn.dataset.section === "bible");
      });
      document.getElementById("subbar").classList.add("hidden");
      showOnlyView("view-bible-reader");

      populateBibleSelectors(ch.book, ch.chapter, ch.total_chapters);

      const contentEl = document.getElementById("bible-chapter-content");
      contentEl.innerHTML = `
        <header>
          <h1>${escapeHtml(ch.book_name || ch.book_name_en || ch.book_name_ru)} ${ch.chapter}</h1>
        </header>
        ${ch.html}`;

      applyHighlightsToContainer(contentEl, ch.highlights || []);
      document.getElementById("bible-reader-scroll").scrollTop = 0;

      // Scroll to & flash target verse if navigated from a link
      if (highlightVerse) {
        const vEl = contentEl.querySelector(`[id^="v${ch.book}-${ch.chapter}-${highlightVerse}-"], #v${ch.book}-${ch.chapter}-${highlightVerse}`);
        if (vEl) {
          vEl.classList.add("verse-target-flash");
          vEl.scrollIntoView({ behavior: "smooth", block: "center" });
        }
      }

      // Pager
      const pager = document.getElementById("bible-reader-pager");
      const prevBtn = document.getElementById("btn-bible-prev-ch");
      const nextBtn = document.getElementById("btn-bible-next-ch");
      pager.classList.remove("hidden");
      prevBtn.disabled = !ch.prev_chapter;
      nextBtn.disabled = !ch.next_chapter;
      prevBtn.onclick = () => ch.prev_chapter && openBibleChapter(ch.prev_chapter.book, ch.prev_chapter.chapter);
      nextBtn.onclick = () => ch.next_chapter && openBibleChapter(ch.next_chapter.book, ch.next_chapter.chapter);

      // Load MP3 audio for this chapter
      loadBibleChapterAudio(ch.book, ch.chapter, `${ch.book_name} ${ch.chapter}`);
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    }
  }

  async function loadBibleChapterAudio(bookNum, chapterNum, label) {
    const btn = document.getElementById("btn-bible-chapter-audio");
    state.bible.chapterAudio = null;
    btn.classList.add("hidden");
    try {
      const res = await fetch(`/api/bible/books/${bookNum}/chapters/${chapterNum}/audio`);
      if (!res.ok) return;
      const data = await res.json();
      if (data.available && data.track) {
        state.bible.chapterAudio = {
          guid: data.track.guid,
          title: data.track.title || label,
          album_title: t("bible_nwt_album"),
          downloaded: data.track.downloaded,
          local_url: data.track.local_url,
          files: [{ label: "MP3", url: data.track.url, filesize: data.track.filesize || 0 }],
        };
        btn.classList.remove("hidden");
        btn.textContent = data.track.downloaded ? t("reader_audio_offline") : t("bible_chapter_audio");
      }
    } catch (_) {}
  }

  document.getElementById("btn-bible-chapter-audio").addEventListener("click", () => {
    if (state.bible.chapterAudio) {
      playAudioFromQueue([state.bible.chapterAudio], 0, state.bible.chapterAudio.album_title);
    }
  });
  document.getElementById("btn-bible-back-books").addEventListener("click", () => switchSection("bible"));
  document.getElementById("btn-bible-books-tab").addEventListener("click", () => {
    if (state.bible.installed) renderBibleBooksGrid();
    else loadBibleBooksScreen();
  });
  document.getElementById("bible-book-select").addEventListener("change", (e) => {
    openBibleChapter(Number(e.target.value), 1);
  });
  document.getElementById("bible-chapter-select").addEventListener("change", (e) => {
    const b = Number(document.getElementById("bible-book-select").value);
    openBibleChapter(b, Number(e.target.value));
  });
  document.getElementById("btn-bible-font-inc").addEventListener("click", async () => {
    applyFontSize(state.fontSize + 2);
    await saveSettings({ font_size: state.fontSize });
  });
  document.getElementById("btn-bible-font-dec").addEventListener("click", async () => {
    applyFontSize(state.fontSize - 2);
    await saveSettings({ font_size: state.fontSize });
  });
  document.getElementById("btn-bible-toggle-pane").addEventListener("click", () => {
    document.getElementById("bible-drawer").classList.toggle("collapsed");
  });

  // ==================== 6. Universal jwpub:// Link & Reference Drawer ====================
  function openReferenceDrawerHtml({ typeLabel, heading, bodyHtml }) {
    const drawer = document.getElementById("bible-drawer");
    const body = document.getElementById("bible-pane-body");
    drawer.classList.remove("collapsed");
    body.innerHTML = `
      <div class="ref-card">
        <span class="ref-type-badge">${escapeHtml(typeLabel)}</span>
        <div class="ref-heading">${escapeHtml(heading)}</div>
        ${bodyHtml}
      </div>`;
  }

  async function resolveAndDisplayLink(href, linkText = "", dataVideo = "", elemAttrs = null, sourcePubId = null) {
    const drawer = document.getElementById("bible-drawer");
    const body = document.getElementById("bible-pane-body");

    // For video links, show quick toast while fetching MP4 stream, then open HTML5 Video Player directly!
    const looksLikeVideo =
      Boolean(dataVideo) ||
      href.toLowerCase().startsWith("jwpub://v/") ||
      href.toLowerCase().startsWith("webpubvid://") ||
      (href.toLowerCase().includes("jw.org/finder") && href.toLowerCase().includes("_video"));

    if (looksLikeVideo) {
      showToast(t("loading_video_toast"));
    } else {
      drawer.classList.remove("collapsed");
      body.innerHTML = `<div class="ref-card"><div class="muted">${escapeHtml(t("loading_link"))}</div></div>`;
    }

    try {
      const params = new URLSearchParams({ href });
      const resolvedPubId = sourcePubId || state.activePub?.id || state.bible.publication?.id || null;
      if (resolvedPubId) params.set("current_pub_id", String(resolvedPubId));
      if (dataVideo) params.set("data_video", dataVideo);

      const res = await fetch(`/api/links/resolve?${params.toString()}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();

      // CASE 0: Video inside article -> open directly in built-in HTML5 Video Player!
      if (data.kind === "video" && data.video) {
        openVideoPlayer(data.video);
        return;
      }

      // CASE 1: Bible verse / range (opened in publication's language + Research Guide links!)
      if (data.kind === "bible") {
        if (!data.installed) {
          openReferenceDrawerHtml({
            typeLabel: `${t("ref_bible")} (${data.langwritten || state.pubLang})`,
            heading: data.reference,
            bodyHtml: `
              <p class="muted">${escapeHtml(tf("ref_bible_missing", { symbol: "nwtsty" }))}</p>
              <div class="ref-actions-row">
                <button id="btn-ref-dl-bible" class="btn-primary">${escapeHtml(t("ref_dl_bible"))}</button>
              </div>`,
          });
          document.getElementById("btn-ref-dl-bible").addEventListener("click", async (ev) => {
            ev.currentTarget.disabled = true;
            ev.currentTarget.textContent = t("btn_downloading");
            try {
              const dr = await fetch(`/api/bible/download-bundle?langwritten=${encodeURIComponent(data.langwritten || state.pubLang)}`, {
                method: "POST",
              });
              if (!dr.ok) throw new Error(`HTTP ${dr.status}`);
              showToast(`${t("toast_downloaded")}: nwtsty + rsg`);
              await loadPublications();
              await resolveAndDisplayLink(href, linkText, dataVideo, elemAttrs, sourcePubId);
            } catch (err) {
              showToast(tf("error_prefix", { err: err.message }), true);
              ev.currentTarget.disabled = false;
              ev.currentTarget.textContent = t("ref_dl_bible");
            }
          });
          return;
        }

        const versesHtml = (data.verses || [])
          .map((v) => `<div class="ref-verse-item"><sup>${v.verse}</sup>${v.html}</div>`)
          .join("");
        const rsgEntries = data.rsg_verse_entries || [];
        const rsgBlockHtml = rsgEntries.length
          ? `<details class="verse-study-section" open>
               <summary><span>🔍 ${escapeHtml(t("study_rsg_verse_block"))}</span><span>(${rsgEntries.length})</span></summary>
               <div class="verse-study-body">${rsgEntries.map((e) => `<div class="rsg-verse-block">${e.html}</div>`).join("")}</div>
             </details>`
          : "";
        const studyBtnHtml = data.verse_start
          ? `<button id="btn-ref-verse-study" class="btn-secondary">${escapeHtml(t("study_open_verse_study"))}</button>`
          : "";

        openReferenceDrawerHtml({
          typeLabel: `${data.bible_title || t("ref_bible")} [${data.lang_badge || getLangBadge(data.langwritten)}]`,
          heading: data.reference,
          bodyHtml: `
            <div class="ref-verses-list">${versesHtml || `<p class="muted">${escapeHtml(t("bible_verses_not_found"))}</p>`}</div>
            ${rsgBlockHtml}
            <div class="ref-actions-row">
              <button id="btn-ref-open-chapter" class="ref-action-btn">${escapeHtml(t("bible_open_chapter"))}</button>
              ${studyBtnHtml}
            </div>`,
        });
        document.getElementById("btn-ref-open-chapter").addEventListener("click", () => {
          openBibleChapter(data.book, data.chapter, data.verse_start);
        });
        const studyBtn = document.getElementById("btn-ref-verse-study");
        if (studyBtn) {
          studyBtn.addEventListener("click", () => {
            openBibleVerseStudy(data.book, data.chapter, data.verse_start, data.langwritten);
          });
        }
        return;
      }

      // CASE 2: Song (sjj lyrics + sjjm MP3)
      if (data.kind === "song") {
        const audioBtnHtml = data.audio
          ? `<button id="btn-ref-play-song" class="btn-success">${escapeHtml(tf("ref_play_song", { num: data.song_number || "" }))}</button>`
          : "";
        const lyricsHtml = data.installed
          ? `<div class="ref-article-html">${data.html}</div>`
          : `<p class="muted">${escapeHtml(t("ref_songbook_missing"))}</p>
             <button id="btn-ref-dl-sjj" class="btn-primary">${escapeHtml(t("ref_dl_songbook"))}</button>`;

        openReferenceDrawerHtml({
          typeLabel: `${t("ref_song")} ${data.song_number || ""}`.trim(),
          heading: data.title || linkText || t("ref_song"),
          bodyHtml: `
            <div class="ref-actions-row">
              ${audioBtnHtml}
              ${data.installed && data.pub_id ? `<button id="btn-ref-open-song" class="btn-secondary">${escapeHtml(t("ref_open_songbook"))}</button>` : ""}
            </div>
            ${lyricsHtml}`,
        });

        const playSongBtn = document.getElementById("btn-ref-play-song");
        if (playSongBtn && data.audio) {
          playSongBtn.addEventListener("click", () => {
            playAudioFromQueue(
              [
                {
                  guid: data.audio.guid,
                  title: data.audio.title || `${t("ref_song")} ${data.song_number}: ${data.title}`,
                  album_title: data.pub_title || t("ref_song"),
                  downloaded: data.audio.downloaded,
                  local_url: data.audio.local_url,
                  files: [{ label: "MP3", url: data.audio.url, filesize: data.audio.filesize || 0 }],
                },
              ],
              0,
              data.pub_title || t("ref_song")
            );
          });
        }

        const dlSjjBtn = document.getElementById("btn-ref-dl-sjj");
        if (dlSjjBtn) {
          dlSjjBtn.addEventListener("click", async () => {
            dlSjjBtn.disabled = true;
            dlSjjBtn.textContent = t("btn_downloading");
            try {
              const dr = await fetch("/api/catalog/download", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({ pub: "sjj", langwritten: data.langwritten || state.pubLang }),
              });
              if (!dr.ok) throw new Error(`HTTP ${dr.status}`);
              showToast(`${t("toast_downloaded")}: sjj`);
              await loadPublications();
              await resolveAndDisplayLink(href, linkText, dataVideo, elemAttrs, sourcePubId);
            } catch (err) {
              showToast(tf("error_prefix", { err: err.message }), true);
              dlSjjBtn.disabled = false;
              dlSjjBtn.textContent = t("ref_dl_songbook");
            }
          });
        }

        const openSongBtn = document.getElementById("btn-ref-open-song");
        if (openSongBtn && data.pub_id) {
          openSongBtn.addEventListener("click", () => openPublication(data.pub_id, data.document_id));
        }
        return;
      }

      // CASE 3: Other Publication (local or downloadable from catalog with cover!)
      if (data.kind === "publication") {
        if (!data.installed) {
          const coverHtml = data.cover_proxy_url
            ? `<img class="ref-pub-cover" src="${escapeHtml(data.cover_proxy_url)}" alt="" />`
            : "";
          const metaSub = [data.key_symbol, data.year || ""].filter(Boolean).join(" · ");
          openReferenceDrawerHtml({
            typeLabel: `${t("ref_pub")} (${data.key_symbol || ""})`,
            heading: data.title || linkText || t("ref_pub"),
            bodyHtml: `
              <div class="ref-pub-preview-header">
                ${coverHtml}
                <div>
                  <p class="muted">${escapeHtml(t("ref_pub_missing"))}</p>
                  ${metaSub ? `<div class="muted" style="font-size:12px;margin-top:4px;">${escapeHtml(metaSub)}</div>` : ""}
                </div>
              </div>
              <div class="ref-raw-url">${escapeHtml(href)}</div>
              <div class="ref-actions-row">
                <button id="btn-ref-dl-pub" class="btn-primary">${escapeHtml(t("ref_dl_and_open"))}</button>
              </div>`,
          });
          document.getElementById("btn-ref-dl-pub").addEventListener("click", async (ev) => {
            const btn = ev.currentTarget;
            btn.disabled = true;
            btn.textContent = t("btn_downloading");
            try {
              const dr = await fetch("/api/catalog/download", {
                method: "POST",
                headers: { "Content-Type": "application/json" },
                body: JSON.stringify({
                  pub: data.key_symbol,
                  issue: data.issue_tag ? String(data.issue_tag) : null,
                  langwritten: data.langwritten || state.pubLang,
                }),
              });
              if (!dr.ok) {
                const err = await dr.json().catch(() => ({ detail: dr.statusText }));
                throw new Error(err.detail || dr.statusText);
              }
              showToast(`${t("toast_downloaded")}: ${data.title}`);
              await loadPublications();
              await resolveAndDisplayLink(href, linkText, dataVideo, elemAttrs, sourcePubId);
            } catch (err) {
              showToast(tf("error_prefix", { err: err.message }), true);
              btn.disabled = false;
              btn.textContent = t("ref_dl_and_open");
            }
          });
          return;
        }

        const openBtnLabel = data.is_same_publication
          ? t("ref_go_chapter")
          : t("ref_open_reader");

        openReferenceDrawerHtml({
          typeLabel: data.pub_title || t("ref_pub"),
          heading: data.title || linkText,
          bodyHtml: `
            <div class="ref-actions-row">
              <button id="btn-ref-open-pub" class="ref-action-btn">${escapeHtml(openBtnLabel)}</button>
            </div>
            <div id="ref-pub-html-box" class="ref-article-html">${data.html}</div>`,
        });

        document.getElementById("btn-ref-open-pub").addEventListener("click", () => {
          if (data.is_same_publication && state.activePub?.id === data.pub_id) {
            openDocument(data.document_id, data.para_start || null);
          } else {
            openPublication(data.pub_id, data.document_id, data.para_start || null);
          }
        });

        if (data.para_start) {
          const box = document.getElementById("ref-pub-html-box");
          const endP = data.para_end || data.para_start;
          let firstEl = null;
          for (let p = data.para_start; p <= endP; p++) {
            const el = box.querySelector(`[data-pid="${p}"]`);
            if (el) {
              el.classList.add("para-focus");
              if (!firstEl) firstEl = el;
            }
          }
          if (firstEl) firstEl.scrollIntoView({ behavior: "smooth", block: "start" });
        }
        return;
      }

      // CASE 4: Full diagnostic info for rare/unrecognized links (never an empty panel!)
      const diagInfo = {
        uri: href || "(empty href)",
        ...(dataVideo ? { "data-video": dataVideo } : {}),
        ...(elemAttrs || {}),
      };
      openReferenceDrawerHtml({
        typeLabel: t("ref_diag_title"),
        heading: linkText || t("ref_diag_heading"),
        bodyHtml: `
          <p class="muted">${escapeHtml(data.message || t("ref_diag_msg"))}</p>
          <div class="ref-raw-url">${escapeHtml(href || dataVideo || "(no URI)")}</div>
          <div style="font-size:12px;color:var(--text-secondary);font-weight:600;">${escapeHtml(t("ref_diag_attrs"))}</div>
          <pre class="ref-diag-pre">${escapeHtml(JSON.stringify(diagInfo, null, 2))}</pre>`,
      });
    } catch (err) {
      const diagInfo = { uri: href, "data-video": dataVideo, ...(elemAttrs || {}) };
      openReferenceDrawerHtml({
        typeLabel: t("ref_error_title"),
        heading: linkText || t("ref_error_title"),
        bodyHtml: `
          <p class="muted">${escapeHtml(tf("ref_error_msg", { err: err.message }))}</p>
          <div class="ref-raw-url">${escapeHtml(href || dataVideo)}</div>
          <pre class="ref-diag-pre">${escapeHtml(JSON.stringify(diagInfo, null, 2))}</pre>`,
      });
    }
  }

  function extractElementAttrs(el) {
    const out = { tag: el.tagName.toLowerCase() };
    for (const attr of Array.from(el.attributes || [])) {
      out[attr.name] = attr.value;
    }
    return out;
  }

  function handleReferenceClick(e, sourcePubId = null) {
    // 0. Click on existing highlight mark -> open note editor in right drawer
    const hlMark = e.target.closest("mark.jw-hl[data-hl-id]");
    if (hlMark) {
      e.stopPropagation();
      openHighlightEditor(Number(hlMark.dataset.hlId));
      return;
    }

    // 1. Click on any <a href="..."> or [data-video] element
    const link = e.target.closest("a[href], [data-video]");
    if (link) {
      e.preventDefault();
      const href = link.getAttribute("href") || "";
      const dataVideo = link.getAttribute("data-video") || "";
      const linkText = link.textContent.trim() || link.querySelector("img")?.getAttribute("alt") || "";
      const attrs = extractElementAttrs(link);
      resolveAndDisplayLink(href, linkText, dataVideo, attrs, sourcePubId);
      return;
    }

    // 2. Click on Bible marginal parallel reference <span data-mid="398" class="m">
    const marg = e.target.closest(".m[data-mid]");
    if (marg && state.bible.currentChapter?.marginals) {
      const mid = marg.getAttribute("data-mid");
      const refs = state.bible.currentChapter.marginals[mid];
      if (refs && refs.length) {
        const cardsHtml = refs
          .map(
            (r, idx) => `
            <div class="ref-marginal-card">
              <div class="ref-marginal-title" data-marg-idx="${idx}">${escapeHtml(r.label)} →</div>
              <div class="ref-verses-list">
                ${r.verses.map((v) => `<div class="ref-verse-item"><sup>${v.verse}</sup>${v.html}</div>`).join("")}
              </div>
            </div>`
          )
          .join("");
        openReferenceDrawerHtml({
          typeLabel: t("ref_parallel"),
          heading: `${state.bible.currentChapter.book_name} ${state.bible.currentChapter.chapter}`,
          bodyHtml: `<div class="ref-marginal-group">${cardsHtml}</div>`,
        });
        document.querySelectorAll("#bible-pane-body .ref-marginal-title").forEach((el) => {
          el.addEventListener("click", () => {
            const r = refs[Number(el.dataset.margIdx)];
            if (r) openBibleChapter(r.book, r.chapter, r.verse_start);
          });
        });
        return;
      }
    }

    // 3. Click on Bible verse number (.vl or .cl) inside Bible Chapter -> 3-block Study Notes + Research Guide panel!
    const verseNumEl = e.target.closest(".vl, .cl");
    if (verseNumEl && state.bible.currentChapter && document.getElementById("bible-chapter-content").contains(verseNumEl)) {
      e.stopPropagation();
      const vSpan = verseNumEl.closest('[id^="v"]');
      let vNum = 1;
      if (vSpan) {
        const m = /^v\d+-\d+-(\d+)/.exec(vSpan.id);
        if (m) vNum = Number(m[1]);
      } else {
        const parsed = parseInt(verseNumEl.textContent.trim(), 10);
        if (!Number.isNaN(parsed) && verseNumEl.classList.contains("vl")) vNum = parsed;
      }
      openBibleVerseStudy(state.bible.currentChapter.book, state.bible.currentChapter.chapter, vNum);
      return;
    }

    // 4. Click on footnote <span data-fnid="...">
    const fn = e.target.closest(".fn[data-fnid]");
    if (fn) {
      const fnId = fn.getAttribute("data-fnid");
      const fnHtml =
        state.bible.currentChapter?.footnotes?.[fnId] ||
        state.activeDoc?.footnotes?.[fnId];
      if (fnHtml) {
        openReferenceDrawerHtml({
          typeLabel: t("ref_footnote"),
          heading: `#${fnId}`,
          bodyHtml: `<div class="ref-footnote-html">${fnHtml}</div>`,
        });
      }
    }
  }

  async function openBibleVerseStudy(bookNum, chapterNum, verseNum, targetLang = null) {
    const drawer = document.getElementById("bible-drawer");
    const body = document.getElementById("bible-pane-body");
    drawer.classList.remove("collapsed");
    body.innerHTML = `<div class="ref-card"><div class="muted">${escapeHtml(t("loading_study_notes"))}</div></div>`;

    try {
      const langQs = targetLang ? `?lang=${encodeURIComponent(targetLang)}` : "";
      const res = await fetch(`/api/bible/books/${bookNum}/chapters/${chapterNum}/verses/${verseNum}/study${langQs}`);
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();

      // Block 1: Study Notes (nwtsty) + Footnotes + Parallel verses
      const notesParts = [];
      for (const n of data.study_notes || []) {
        notesParts.push(`<div class="rsg-verse-block">${n.html}</div>`);
      }
      for (const fn of data.footnotes || []) {
        notesParts.push(`<div class="rsg-verse-block"><strong>${escapeHtml(t("ref_footnote"))}:</strong> ${fn}</div>`);
      }
      if (data.parallel_refs?.length) {
        notesParts.push(
          `<div class="ref-marginal-group">${data.parallel_refs
            .map(
              (r, idx) => `
              <div class="ref-marginal-card">
                <div class="ref-marginal-title" data-p-idx="${idx}">${escapeHtml(r.label)} →</div>
                <div class="ref-verses-list">${r.verses.map((v) => `<div class="ref-verse-item"><sup>${v.verse}</sup>${v.html}</div>`).join("")}</div>
              </div>`
            )
            .join("")}</div>`
        );
      }
      const block1Html = notesParts.length
        ? notesParts.join("")
        : `<p class="muted">${escapeHtml(t("study_no_notes"))}</p>`;

      // Block 2: Research Guide — Current Verse
      let block2Html = "";
      if (!data.rsg_installed) {
        block2Html = `
          <p class="muted">${escapeHtml(tf("ref_rsg_missing", { lang: data.langwritten }))}</p>
          <button id="btn-panel-dl-rsg" class="btn-primary">${escapeHtml(t("study_dl_rsg"))}</button>`;
      } else if (data.rsg_verse_entries?.length) {
        block2Html = data.rsg_verse_entries
          .map((e) => `<div class="rsg-verse-block">${e.html}</div>`)
          .join("");
      } else {
        block2Html = `<p class="muted">${escapeHtml(t("study_no_rsg_verse"))}</p>`;
      }

      // Block 3: Research Guide — Whole Chapter
      let block3Html = "";
      if (!data.rsg_installed) {
        block3Html = `<p class="muted">${escapeHtml(t("ref_rsg_chapter_hint"))}</p>`;
      } else if (data.rsg_chapter_entries?.length) {
        block3Html = data.rsg_chapter_entries
          .map(
            (e) => `
            <div class="rsg-verse-block">
              <span class="rsg-verse-badge">${escapeHtml(e.label)}</span>
              <div>${e.html}</div>
            </div>`
          )
          .join("");
      } else {
        block3Html = `<p class="muted">${escapeHtml(t("ref_rsg_no_chapter"))}</p>`;
      }

      openReferenceDrawerHtml({
        typeLabel: `${data.bible_title || t("ref_bible")} [${data.lang_badge || getLangBadge(data.langwritten)}]`,
        heading: data.reference,
        bodyHtml: `
          <div class="ref-raw-url">${data.verse_html}</div>

          <details class="verse-study-section" open>
            <summary><span>📘 ${escapeHtml(t("study_notes_block"))}</span><span>(${(data.study_notes?.length || 0) + (data.parallel_refs?.length || 0)})</span></summary>
            <div class="verse-study-body">${block1Html}</div>
          </details>

          <details class="verse-study-section" open>
            <summary><span>🔍 ${escapeHtml(t("study_rsg_verse_block"))}</span><span>(${data.rsg_verse_entries?.length || 0})</span></summary>
            <div class="verse-study-body">${block2Html}</div>
          </details>

          <details class="verse-study-section">
            <summary><span>📚 ${escapeHtml(t("study_rsg_chapter_block"))}</span><span>(${data.rsg_chapter_entries?.length || 0})</span></summary>
            <div class="verse-study-body">${block3Html}</div>
          </details>`,
      });

      document.querySelectorAll("#bible-pane-body .ref-marginal-title").forEach((el) => {
        el.addEventListener("click", () => {
          const r = data.parallel_refs[Number(el.dataset.pIdx)];
          if (r) openBibleChapter(r.book, r.chapter, r.verse_start);
        });
      });

      const dlRsgBtn = document.getElementById("btn-panel-dl-rsg");
      if (dlRsgBtn) {
        dlRsgBtn.addEventListener("click", async () => {
          dlRsgBtn.disabled = true;
          dlRsgBtn.textContent = t("btn_downloading");
          try {
            const dr = await fetch("/api/catalog/download", {
              method: "POST",
              headers: { "Content-Type": "application/json" },
              body: JSON.stringify({ pub: "rsg", langwritten: data.langwritten }),
            });
            if (!dr.ok) throw new Error(`HTTP ${dr.status}`);
            showToast(`${t("toast_downloaded")}: rsg`);
            await loadPublications();
            await openBibleVerseStudy(bookNum, chapterNum, verseNum, data.langwritten);
          } catch (err) {
            showToast(tf("error_prefix", { err: err.message }), true);
            dlRsgBtn.disabled = false;
            dlRsgBtn.textContent = t("study_dl_rsg");
          }
        });
      }
    } catch (err) {
      openReferenceDrawerHtml({
        typeLabel: t("ref_bible"),
        heading: `${bookNum}:${chapterNum}:${verseNum}`,
        bodyHtml: `<p class="muted">${escapeHtml(tf("error_prefix", { err: err.message }))}</p>`,
      });
    }
  }

  document.getElementById("reader-content").addEventListener("click", handleReferenceClick);
  document.getElementById("bible-chapter-content").addEventListener("click", handleReferenceClick);
  document.getElementById("bible-pane-body").addEventListener("click", (e) => {
    const link = e.target.closest("a[href], [data-video]");
    if (link) {
      e.preventDefault();
      resolveAndDisplayLink(
        link.getAttribute("href") || "",
        link.textContent.trim(),
        link.getAttribute("data-video") || "",
        extractElementAttrs(link)
      );
    }
  });

  // ==================== 7. Text Highlighter & Personal Notes ====================
  const hlPopover = document.getElementById("highlight-popover");

  function hideHighlightPopover() {
    hlPopover.classList.add("hidden");
    state.pendingSelection = null;
  }

  function applyHighlightsToContainer(container, highlights) {
    if (!container || !highlights?.length) return;
    for (const hl of highlights) {
      const scope = (hl.paragraph_id && container.querySelector(`#${CSS.escape(hl.paragraph_id)}`)) || container;
      wrapFirstMatchingText(scope, hl.selected_text, hl.color, hl.id);
    }
  }

  function wrapFirstMatchingText(root, needle, color, hlId) {
    if (!needle || needle.length < 2) return;
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    let node;
    while ((node = walker.nextNode())) {
      if (node.parentElement?.closest("mark.jw-hl")) continue;
      const idx = node.nodeValue.indexOf(needle);
      if (idx !== -1) {
        const range = document.createRange();
        range.setStart(node, idx);
        range.setEnd(node, idx + needle.length);
        const mark = document.createElement("mark");
        mark.className = `jw-hl hl-${color || "yellow"}`;
        mark.dataset.hlId = String(hlId);
        try {
          range.surroundContents(mark);
        } catch (_) {}
        return;
      }
    }
  }

  function handleSelectionMouseUp(targetType, container) {
    setTimeout(() => {
      const sel = window.getSelection();
      if (!sel || sel.isCollapsed) {
        hideHighlightPopover();
        return;
      }
      const text = sel.toString().trim();
      if (text.length < 2 || !container.contains(sel.anchorNode)) {
        hideHighlightPopover();
        return;
      }
      const range = sel.getRangeAt(0);
      const rect = range.getBoundingClientRect();
      const paraEl = (sel.anchorNode.nodeType === 1 ? sel.anchorNode : sel.anchorNode.parentElement)?.closest("[id]");
      const sourceTitle =
        targetType === "bible" && state.bible.currentChapter
          ? `${state.bible.currentChapter.book_name || state.bible.currentChapter.book_name_en} ${state.bible.currentChapter.chapter}`
          : `${state.activePub?.title || ""}${state.activeDoc?.title ? ` — ${state.activeDoc.title}` : ""}`;
      state.pendingSelection = {
        target_type: targetType,
        publication_id: targetType === "document" ? state.activePub?.id : state.bible.publication?.id,
        document_id: targetType === "document" ? state.activeDoc?.document_id : null,
        book_num: targetType === "bible" ? state.bible.currentChapter?.book : null,
        chapter_num: targetType === "bible" ? state.bible.currentChapter?.chapter : null,
        paragraph_id: paraEl?.id || "",
        selected_text: text.slice(0, 400),
        source_title: sourceTitle,
      };

      hlPopover.classList.remove("hidden");
      const popW = hlPopover.offsetWidth || 220;
      const left = Math.max(12, Math.min(window.innerWidth - popW - 12, rect.left + rect.width / 2 - popW / 2));
      const top = Math.max(60, rect.top - 46);
      hlPopover.style.left = `${left}px`;
      hlPopover.style.top = `${top}px`;
    }, 20);
  }

  document.getElementById("reader-content").addEventListener("mouseup", () =>
    handleSelectionMouseUp("document", document.getElementById("reader-content"))
  );
  document.getElementById("bible-chapter-content").addEventListener("mouseup", () =>
    handleSelectionMouseUp("bible", document.getElementById("bible-chapter-content"))
  );
  document.addEventListener("mousedown", (e) => {
    if (!e.target.closest("#highlight-popover")) hideHighlightPopover();
  });

  async function saveCurrentHighlight(color, openNoteAfter = false) {
    const sel = state.pendingSelection;
    if (!sel) return;
    try {
      const res = await fetch("/api/highlights", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ...sel, color, note: "" }),
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const created = await res.json();
      const container =
        sel.target_type === "bible"
          ? document.getElementById("bible-chapter-content")
          : document.getElementById("reader-content");
      applyHighlightsToContainer(container, [created]);
      if (sel.target_type === "bible" && state.bible.currentChapter) {
        state.bible.currentChapter.highlights = [created, ...(state.bible.currentChapter.highlights || [])];
      } else if (state.activeDoc) {
        state.activeDoc.highlights = [created, ...(state.activeDoc.highlights || [])];
      }
      window.getSelection()?.removeAllRanges();
      hideHighlightPopover();
      showToast(t("hl_saved"));
      if (openNoteAfter) openHighlightEditor(created.id);
    } catch (err) {
      showToast(tf("error_prefix", { err: err.message }), true);
    }
  }

  hlPopover.querySelectorAll(".hl-dot").forEach((dot) => {
    dot.addEventListener("click", () => saveCurrentHighlight(dot.dataset.hlColor, false));
  });
  document.getElementById("btn-hl-save-study").addEventListener("click", () => saveCurrentHighlight("yellow", true));

  async function openHighlightEditor(hlId) {
    await loadTagsAutocomplete();
    const list = [
      ...(state.activeDoc?.highlights || []),
      ...(state.bible.currentChapter?.highlights || []),
    ];
    let hl = list.find((x) => x.id === hlId);
    if (!hl) {
      const all = await (await fetch("/api/highlights")).json();
      hl = all.find((x) => x.id === hlId);
    }
    if (!hl) return;

    let draftColor = hl.color || "yellow";
    let draftTags = [...(hl.tags || [])];

    const renderTagChips = () => {
      const row = document.getElementById("hl-edit-tags-row");
      if (!row) return;
      row.innerHTML = draftTags
        .map(
          (tg) =>
            `<span class="tag-chip" data-rm-tag="${escapeHtml(tg)}">#${escapeHtml(tg)} ✕</span>`
        )
        .join("");
      row.querySelectorAll("[data-rm-tag]").forEach((el) => {
        el.addEventListener("click", () => {
          draftTags = draftTags.filter((x) => x !== el.dataset.rmTag);
          renderTagChips();
        });
      });
    };

    openReferenceDrawerHtml({
      typeLabel: t("nav_study"),
      heading: hl.source_title || t("hl_editor_heading"),
      bodyHtml: `
        <div class="study-hl-quote hl-${escapeHtml(draftColor)}" id="hl-edit-quote">«${escapeHtml(hl.selected_text)}»</div>
        <div class="hl-color-picker-row">
          ${["yellow", "green", "pink", "blue", "purple"]
            .map((c) => `<button class="hl-dot hl-dot-${c}" data-pick-color="${c}" title="${c}"></button>`)
            .join("")}
        </div>
        <label class="field">
          <span>${escapeHtml(t("study_tags_label"))}</span>
          <input type="text" id="hl-tag-input" class="hl-tag-input" list="existing-tags-datalist" placeholder="faith, prayer, ministry" />
        </label>
        <div id="hl-edit-tags-row" class="tag-chips-row"></div>
        <textarea id="hl-note-textarea" class="hl-note-editor" placeholder="${escapeHtml(t("hl_note_placeholder"))}">${escapeHtml(hl.note || "")}</textarea>
        <div class="ref-actions-row">
          <button id="btn-save-hl-note" class="btn-primary">${escapeHtml(t("btn_save"))}</button>
          <button id="btn-del-hl" class="btn-secondary">${escapeHtml(t("btn_delete"))}</button>
        </div>`,
    });

    renderTagChips();

    document.querySelectorAll("#bible-pane-body [data-pick-color]").forEach((btn) => {
      btn.addEventListener("click", () => {
        draftColor = btn.dataset.pickColor;
        const q = document.getElementById("hl-edit-quote");
        if (q) q.className = `study-hl-quote hl-${draftColor}`;
      });
    });

    const tagInput = document.getElementById("hl-tag-input");
    const addTagsFromInput = () => {
      const raw = tagInput.value.trim();
      if (!raw) return;
      for (const part of raw.split(/[,\s]+/)) {
        const clean = part.trim().replace(/^#+/, "").toLowerCase();
        if (clean && !draftTags.includes(clean)) draftTags.push(clean);
      }
      tagInput.value = "";
      renderTagChips();
    };
    tagInput.addEventListener("keydown", (ev) => {
      if (ev.key === "Enter" || ev.key === ",") {
        ev.preventDefault();
        addTagsFromInput();
      }
    });
    tagInput.addEventListener("blur", addTagsFromInput);

    document.getElementById("btn-save-hl-note").addEventListener("click", async () => {
      addTagsFromInput();
      const noteText = document.getElementById("hl-note-textarea").value;
      const r = await fetch(`/api/highlights/${hl.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ color: draftColor, note: noteText, tags: draftTags, saved_to_study: true }),
      });
      if (r.ok) {
        const updated = await r.json();
        hl.color = updated.color;
        hl.note = updated.note;
        hl.tags = updated.tags;
        document.querySelectorAll(`mark.jw-hl[data-hl-id="${hl.id}"]`).forEach((m) => {
          m.className = `jw-hl hl-${updated.color}`;
        });
        showToast(t("toast_saved_settings"));
        if (state.section === "study") loadPersonalStudy();
      }
    });

    document.getElementById("btn-del-hl").addEventListener("click", async () => {
      const r = await fetch(`/api/highlights/${hl.id}`, { method: "DELETE" });
      if (r.ok) {
        document.querySelectorAll(`mark.jw-hl[data-hl-id="${hl.id}"]`).forEach((m) => {
          m.replaceWith(document.createTextNode(m.textContent));
        });
        document.getElementById("bible-drawer").classList.add("collapsed");
        showToast(t("toast_deleted"));
        if (state.section === "study") loadPersonalStudy();
      }
    });
  }

  // ==================== Import .jwpub ====================
  async function handleAddJwpub() {
    if (window.pywebview?.api?.open_jwpub_dialog) {
      try {
        const result = await window.pywebview.api.open_jwpub_dialog();
        if (!result || result.cancelled) return;
        if (result.errors?.length) showToast(tf("import_error", { err: result.errors.join("; ") }), true);
        if (result.imported?.length) {
          showToast(tf("import_done", { names: result.imported.map((p) => p.title).join(", ") }));
          await loadPublications();
        }
      } catch (err) {
        showToast(tf("import_error", { err }), true);
      }
      return;
    }
    document.getElementById("fallback-file-input").click();
  }

  document.getElementById("fallback-file-input").addEventListener("change", async (e) => {
    const files = Array.from(e.target.files || []);
    e.target.value = "";
    for (const file of files) {
      try {
        const res = await fetch("/api/publications/import-upload", {
          method: "POST",
          headers: {
            "Content-Type": "application/octet-stream",
            "X-Filename": encodeURIComponent(file.name),
          },
          body: await file.arrayBuffer(),
        });
        if (!res.ok) throw new Error((await res.json().catch(() => ({}))).detail || res.statusText);
        const pub = await res.json();
        showToast(tf("import_done", { names: pub.title }));
      } catch (err) {
        showToast(tf("import_error", { err: `${file.name}: ${err.message}` }), true);
      }
    }
    await loadPublications();
  });

  // ==================== Event Bindings ====================
  document.getElementById("brand-home").addEventListener("click", () => switchSection("home"));
  document.getElementById("btn-add-jwpub").addEventListener("click", handleAddJwpub);
  document.getElementById("btn-home-all-videos").addEventListener("click", () =>
    switchSection("library", { libTab: "videos" })
  );
  document.getElementById("btn-home-all-catalog").addEventListener("click", () =>
    switchSection("library", { libTab: "publications" })
  );
  document.getElementById("btn-home-open-downloaded").addEventListener("click", () =>
    switchSection("library", { libTab: "downloaded" })
  );
  document.getElementById("btn-find-bibles").addEventListener("click", () =>
    switchSection("library", { libTab: "publications", category: "Bibles" })
  );
  document.getElementById("btn-bible-dl-rsg").addEventListener("click", async (e) => {
    const btn = e.currentTarget;
    btn.disabled = true;
    btn.textContent = t("btn_downloading");
    try {
      const r = await fetch("/api/catalog/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pub: "rsg", langwritten: state.pubLang }),
      });
      if (!r.ok) throw new Error(`HTTP ${r.status}`);
      showToast(`${t("toast_downloaded")}: Research Guide (rsg)`);
      btn.classList.add("hidden");
      await loadPublications();
    } catch (err) {
      showToast(`Error: ${err.message}`, true);
      btn.disabled = false;
      btn.textContent = t("study_dl_rsg");
    }
  });

  // Top-bar quick language switcher
  document.getElementById("topbar-lang-select").addEventListener("change", async (e) => {
    const newPubLang = e.target.value || "E";
    state.pubLang = newPubLang;
    const payload = { langwritten: newPubLang };

    if (state.syncUiWithPubLang) {
      const langObj = state.languages.find((l) => l.code === newPubLang);
      const nextUi = langObj?.ui_lang || "en";
      state.uiLang = nextUi;
      payload.ui_lang = nextUi;
      const setUi = document.getElementById("set-ui-lang");
      if (setUi) setUi.value = nextUi;
    }
    const setLang = document.getElementById("set-lang");
    if (setLang) setLang.value = newPubLang;

    await saveSettings(payload);
    showToast(`${t("toast_saved_settings")} (${newPubLang})`);
    await reloadAllLanguageContent();
  });

  document.querySelectorAll(".nav-tab").forEach((btn) => {
    btn.addEventListener("click", () => switchSection(btn.dataset.section));
  });

  document.querySelectorAll('.subbar-tabs[data-for="library"] .sub-tab').forEach((btn) => {
    btn.addEventListener("click", () => {
      switchLibraryTab(btn.dataset.libTab || "publications");
    });
  });

  document.querySelectorAll("#lib-pub-cat-pills .sub-tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      btn.parentElement.querySelectorAll(".sub-tab").forEach((b) => b.classList.remove("active"));
      btn.classList.add("active");
      state.catalog.category = btn.dataset.catFilter || "All";
      loadCatalog(true);
    });
  });

  document.querySelectorAll("#downloaded-lang-filter .sub-tab").forEach((btn) => {
    btn.addEventListener("click", () => {
      state.downloadedLangFilter = btn.dataset.dlLang || "all";
      loadUnifiedDownloadedLibrary();
    });
  });

  document.getElementById("btn-theme").addEventListener("click", async () => {
    const next = state.theme === "dark" ? "light" : "dark";
    applyTheme(next);
    await saveSettings({ theme: next });
  });

  const quitAppBtn = document.getElementById("btn-quit-app");
  if (quitAppBtn) {
    quitAppBtn.addEventListener("click", async () => {
      if (!confirm(t("confirm_quit_app"))) return;
      try {
        await fetch("/api/shutdown", { method: "POST" });
      } catch (_) {}
      document.body.innerHTML = `
        <div style="display:flex;flex-direction:column;align-items:center;justify-content:center;height:100vh;text-align:center;padding:24px;font-family:system-ui,sans-serif;background:var(--bg-app);color:var(--text-primary);">
          <div style="font-size:48px;margin-bottom:14px;">⏻</div>
          <h2 style="margin:0 0 8px;">${escapeHtml(t("app_stopped_title"))}</h2>
          <p style="margin:0;color:var(--text-secondary);max-width:420px;">${escapeHtml(t("app_stopped_desc"))}</p>
        </div>`;
      setTimeout(() => {
        try {
          window.close();
        } catch (_) {}
      }, 250);
    });
  }

  const modal = document.getElementById("settings-modal");
  document.getElementById("btn-settings").addEventListener("click", () => modal.classList.remove("hidden"));
  document.getElementById("btn-close-settings").addEventListener("click", () => modal.classList.add("hidden"));
  document.getElementById("btn-cancel-settings").addEventListener("click", () => modal.classList.add("hidden"));
  modal.addEventListener("click", (e) => {
    if (e.target === modal) modal.classList.add("hidden");
  });

  document.getElementById("settings-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const pubLang = document.getElementById("set-lang").value || "E";
    const uiLang = document.getElementById("set-ui-lang").value || "en";
    const syncUi = document.getElementById("set-sync-lang").checked;

    state.pubLang = pubLang;
    state.uiLang = uiLang;
    state.syncUiWithPubLang = syncUi;

    const topSel = document.getElementById("topbar-lang-select");
    if (topSel) topSel.value = pubLang;

    await saveSettings({
      langwritten: pubLang,
      ui_lang: uiLang,
      sync_ui_with_pub_lang: syncUi ? "true" : "false",
      proxy_enabled: document.getElementById("set-proxy-enabled").checked ? "true" : "false",
      proxy_url: document.getElementById("set-proxy-url").value.trim(),
    });
    modal.classList.add("hidden");
    showToast(t("toast_saved_settings"));
    await reloadAllLanguageContent();
  });

  // Reader toolbar controls
  document.getElementById("btn-back-library").addEventListener("click", () =>
    switchSection(state.returnSection || "library")
  );
  document.getElementById("btn-toggle-toc").addEventListener("click", () => {
    document.getElementById("toc-drawer").classList.toggle("collapsed");
  });
  document.getElementById("btn-close-toc").addEventListener("click", () => {
    document.getElementById("toc-drawer").classList.add("collapsed");
  });
  document.getElementById("btn-toggle-bible-pane").addEventListener("click", () => {
    document.getElementById("bible-drawer").classList.toggle("collapsed");
  });
  document.getElementById("btn-close-bible").addEventListener("click", () => {
    document.getElementById("bible-drawer").classList.add("collapsed");
  });
  document.getElementById("btn-font-inc").addEventListener("click", async () => {
    applyFontSize(state.fontSize + 2);
    await saveSettings({ font_size: state.fontSize });
  });
  document.getElementById("btn-font-dec").addEventListener("click", async () => {
    applyFontSize(state.fontSize - 2);
    await saveSettings({ font_size: state.fontSize });
  });

  // ==================== Boot ====================
  (async () => {
    try {
      const hRes = await fetch("/api/health");
      if (hRes.ok) {
        const h = await hRes.json();
        if (h.lite_mode) {
          document.documentElement.setAttribute("data-lite", "true");
          state.catalog.limit = 24;
        }
      }
    } catch (_) {}
    await loadSettings();
    await loadLanguages();
    window.JW_APP_BRIDGE = {
      t,
      showToast,
      getActivePub: () => state.activePub,
      getActiveDoc: () => state.activeDoc,
      getPubLang: () => state.pubLang,
      getUILang: () => state.uiLang,
    };
    window.dispatchEvent(new CustomEvent("jw:language-changed", {
      detail: { pubLang: state.pubLang, uiLang: state.uiLang },
    }));
    await loadPublications();
    switchSection("home");
  })();
})();
