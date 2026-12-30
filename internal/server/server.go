// Package server implements the JW Reader HTTP API and serves the embedded `/ui` frontend
// plus local `/library-files/` static assets using Go 1.22+ standard `net/http`.
package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	jwreader "jw-reader"
	"jw-reader/internal/db"
	"jw-reader/internal/downloader"
	"jw-reader/internal/jwpub"
	"jw-reader/internal/paths"
)

var bibleHrefRe = regexp.MustCompile(`(?i)^(?:jwpub://)?b/([^/]+)/(\d+):(\d+)(?::(\d+))?(?:-(\d+):(\d+)(?::(\d+))?)?`)

// Server binds the SQLite store, portable paths, embedded UI, and shutdown hook.
type Server struct {
	Store    *db.Store
	Paths    paths.AppPaths
	LiteMode bool
	OnQuit   func()
	uiFS     fs.FS
	mux      *http.ServeMux
}

// New constructs and wires all HTTP routes matching the `/ui/app.js` contract.
func New(store *db.Store, appPaths paths.AppPaths, liteMode bool, onQuit func()) (*Server, error) {
	subUI, err := fs.Sub(jwreader.EmbeddedUI, "ui")
	if err != nil {
		return nil, fmt.Errorf("failed to open embedded ui fs: %w", err)
	}
	s := &Server{
		Store:    store,
		Paths:    appPaths,
		LiteMode: liteMode,
		OnQuit:   onQuit,
		uiFS:     subUI,
		mux:      http.NewServeMux(),
	}
	s.registerRoutes()
	return s, nil
}

// Handler returns the root http.Handler.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) registerRoutes() {
	// Static UI (embedded) & portable library files
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(s.uiFS))))
	s.mux.Handle("GET /library-files/", http.StripPrefix("/library-files/", http.FileServer(http.Dir(s.Paths.DataDir))))

	// Health & lifecycle
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("POST /api/shutdown", s.handleShutdown)

	// Languages & settings
	s.mux.HandleFunc("GET /api/languages", s.handleLanguages)
	s.mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	s.mux.HandleFunc("POST /api/settings", s.handleUpdateSettings)

	// Publications & JWPUB Reader
	s.mux.HandleFunc("GET /api/publications", s.handleListPublications)
	s.mux.HandleFunc("POST /api/publications/import-path", s.handleImportPath)
	s.mux.HandleFunc("POST /api/publications/import-upload", s.handleImportUpload)
	s.mux.HandleFunc("DELETE /api/publications/{pub_id}", s.handleDeletePublication)
	s.mux.HandleFunc("GET /api/publications/{pub_id}/toc", s.handleGetTOC)
	s.mux.HandleFunc("GET /api/publications/{pub_id}/documents/{doc_id}", s.handleGetDocument)
	s.mux.HandleFunc("GET /api/publications/{pub_id}/documents/{doc_id}/answers", s.handleGetAnswers)
	s.mux.HandleFunc("PUT /api/publications/{pub_id}/documents/{doc_id}/answers", s.handleSaveAnswer)
	s.mux.HandleFunc("GET /api/publications/{pub_id}/documents/{doc_id}/audio", s.handleEmptyAudio)
	s.mux.HandleFunc("GET /api/library/downloaded", s.handleDownloadedManager)

	// Daily Text & Meetings
	s.mux.HandleFunc("GET /api/daily-text", s.handleDailyText)
	s.mux.HandleFunc("GET /api/meetings/current", s.handleCurrentMeetings)

	// Bible Navigator & Reader
	s.mux.HandleFunc("GET /api/bible/status", s.handleBibleStatus)
	s.mux.HandleFunc("GET /api/bible/books", s.handleBibleStatus)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/chapters/{chapter_num}", s.handleBibleChapter)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/intro", s.handleBibleIntro)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/chapters/{chapter_num}/audio", s.handleEmptyAudio)

	// Catalog & Thumbnails
	s.mux.HandleFunc("GET /api/catalog", s.handleListCatalog)
	s.mux.HandleFunc("GET /api/catalog/latest", s.handleLatestCatalog)
	s.mux.HandleFunc("GET /api/media/thumb", s.handleThumbProxy)
	s.mux.HandleFunc("GET /api/media/videos", s.handleLatestVideos)
	s.mux.HandleFunc("GET /api/media/category/{category_key}", s.handleMediaCategory)
	s.mux.HandleFunc("GET /api/media/downloaded", s.handleDownloadedMedia)

	// Link resolver (Bible links directly from local nwtsty)
	s.mux.HandleFunc("GET /api/links/resolve", s.handleResolveLink)

	// Personal Study: Tags & Highlights
	s.mux.HandleFunc("GET /api/tags", s.handleListTags)
	s.mux.HandleFunc("GET /api/highlights", s.handleListHighlights)
	s.mux.HandleFunc("POST /api/highlights", s.handleCreateHighlight)
	s.mux.HandleFunc("PATCH /api/highlights/{highlight_id}", s.handleUpdateHighlight)
	s.mux.HandleFunc("DELETE /api/highlights/{highlight_id}", s.handleDeleteHighlight)
}

// ==================== Helpers ====================

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func pathInt(r *http.Request, name string) (int, error) {
	return strconv.Atoi(r.PathValue(name))
}

func queryInt(r *http.Request, name string, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return v
}

func queryOptInt(r *http.Request, name string) *int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return nil
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return nil
	}
	return &v
}

func (s *Server) makeDownloader() (*downloader.Client, error) {
	return downloader.NewClient(s.Paths.DownloadsDir, s.Store.GetProxyURL(), 45*time.Second)
}

func proxiedThumb(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}
	v := "/api/media/thumb?url=" + url.QueryEscape(*raw)
	return &v
}

// ==================== Core Endpoints ====================

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.uiFS, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "embedded index.html missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	pubs, _ := s.Store.ListPublications("")
	writeJSON(w, http.StatusOK, map[string]any{
		"status":             "ok",
		"backend":            "go",
		"cgo":                false,
		"lite_mode":          s.LiteMode,
		"data_dir":           s.Paths.DataDir,
		"publications_count": len(pubs),
	})
}

func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "shutting_down"})
	if s.OnQuit != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			s.OnQuit()
		}()
	}
}

func (s *Server) handleLanguages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"current_pub_lang": s.Store.GetLanguage(),
		"current_ui_lang":  s.Store.GetUILanguage(),
		"languages":        db.SupportedLanguages,
		"ui_languages": []map[string]string{
			{"code": "en", "label": "English"},
			{"code": "ru", "label": "Русский"},
			{"code": "es", "label": "Español"},
			{"code": "de", "label": "Deutsch"},
			{"code": "fr", "label": "Français"},
		},
	})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.GetSettings())
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON settings payload")
		return
	}
	for k, v := range payload {
		_ = s.Store.SetSetting(k, fmt.Sprint(v))
	}
	writeJSON(w, http.StatusOK, s.Store.GetSettings())
}

// ==================== Publications & Reader ====================

func (s *Server) handleListPublications(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("category")
	pubs, err := s.Store.ListPublications(cat)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pubs)
}

func (s *Server) handleImportPath(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Path) == "" {
		writeError(w, http.StatusBadRequest, "missing path")
		return
	}
	pub, err := s.Store.ImportJwpub(req.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pub)
}

func (s *Server) handleImportUpload(w http.ResponseWriter, r *http.Request) {
	rawName, _ := url.QueryUnescape(r.Header.Get("X-Filename"))
	safeName := filepath.Base(rawName)
	if safeName == "" || safeName == "." {
		safeName = "upload.jwpub"
	}
	if !strings.HasSuffix(strings.ToLower(safeName), ".jwpub") {
		writeError(w, http.StatusBadRequest, "only .jwpub files are supported")
		return
	}
	dest := filepath.Join(s.Paths.DownloadsDir, safeName)
	f, err := os.Create(dest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, err := io.Copy(f, r.Body)
	_ = f.Close()
	if err != nil || n == 0 {
		_ = os.Remove(dest)
		writeError(w, http.StatusBadRequest, "empty or unreadable upload")
		return
	}
	pub, err := s.Store.ImportJwpub(dest)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pub)
}

func (s *Server) handleDeletePublication(w http.ResponseWriter, r *http.Request) {
	pubID, err := pathInt(r, "pub_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pub_id")
		return
	}
	if !s.Store.DeletePublication(pubID, true) {
		writeError(w, http.StatusNotFound, "publication not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleGetTOC(w http.ResponseWriter, r *http.Request) {
	pubID, err := pathInt(r, "pub_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pub_id")
		return
	}
	pub, err := s.Store.GetPublication(pubID)
	if err != nil {
		writeError(w, http.StatusNotFound, "publication not found")
		return
	}
	toc, err := jwpub.GetTOC(pub.DBPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"publication":    pub,
		"toc":            toc,
		"meps_to_doc_id": toc.MepsToDocID,
	})
}

func (s *Server) handleGetDocument(w http.ResponseWriter, r *http.Request) {
	pubID, err := pathInt(r, "pub_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pub_id")
		return
	}
	docID, err := pathInt(r, "doc_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid doc_id")
		return
	}
	pub, err := s.Store.GetPublication(pubID)
	if err != nil {
		writeError(w, http.StatusNotFound, "publication not found")
		return
	}
	doc, err := jwpub.GetDocument(pub.DBPath, docID, pub.MediaURLPrefix)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	pID := pubID
	dID := docID
	writeJSON(w, http.StatusOK, map[string]any{
		"document_id":      doc.DocumentID,
		"meps_document_id": doc.MepsDocumentID,
		"class":            doc.Class,
		"title":            doc.Title,
		"subtitle":         doc.Subtitle,
		"context_title":    doc.ContextTitle,
		"html":             doc.HTML,
		"footnotes":        doc.Footnotes,
		"prev_doc_id":      doc.PrevDocID,
		"next_doc_id":      doc.NextDocID,
		"highlights":       s.Store.ListHighlights("document", &pID, &dID, nil, nil, "", "", false),
		"study_answers":    s.Store.GetStudyAnswers(pubID, docID),
	})
}

func (s *Server) handleGetAnswers(w http.ResponseWriter, r *http.Request) {
	pubID, err := pathInt(r, "pub_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pub_id")
		return
	}
	docID, err := pathInt(r, "doc_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid doc_id")
		return
	}
	writeJSON(w, http.StatusOK, s.Store.GetStudyAnswers(pubID, docID))
}

func (s *Server) handleSaveAnswer(w http.ResponseWriter, r *http.Request) {
	pubID, err := pathInt(r, "pub_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pub_id")
		return
	}
	docID, err := pathInt(r, "doc_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid doc_id")
		return
	}
	var req struct {
		FieldID    string `json:"field_id"`
		AnswerText string `json:"answer_text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.Store.UpsertStudyAnswer(pubID, docID, req.FieldID, req.AnswerText); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"saved": true, "field_id": req.FieldID})
}

func (s *Server) handleEmptyAudio(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"available": false, "track": nil})
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, ferr := d.Info(); ferr == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

func (s *Server) handleDownloadedManager(w http.ResponseWriter, r *http.Request) {
	activeLang := s.Store.GetLanguage()
	activeMeps := s.Store.GetMepsLanguageID(activeLang)
	langFilter := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
	if langFilter != "current" {
		langFilter = "all"
	}

	pubs, _ := s.Store.ListPublications("")
	filtered := make([]db.Publication, 0, len(pubs))
	var pubBytes int64
	for _, p := range pubs {
		if langFilter == "current" && p.MepsLanguageIndex != activeMeps && !strings.EqualFold(p.Language, activeLang) {
			continue
		}
		p.DiskBytes = dirSizeBytes(p.ExtractedDir)
		pubBytes += p.DiskBytes
		filtered = append(filtered, p)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"active_lang":        activeLang,
		"active_lang_badge":  db.GetLangBadge(activeLang),
		"lang_filter":        langFilter,
		"total_bytes":        pubBytes,
		"publications_bytes": pubBytes,
		"videos_bytes":       0,
		"audio_bytes":        0,
		"publications":       filtered,
		"videos":             []any{},
		"audio":              []any{},
	})
}

// ==================== Daily Text & Meetings ====================

func (s *Server) handleDailyText(w http.ResponseWriter, r *http.Request) {
	target := time.Now()
	if raw := strings.TrimSpace(r.URL.Query().Get("date")); raw != "" {
		parsed, err := time.Parse("2006-01-02", raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid date format (expected YYYY-MM-DD)")
			return
		}
		target = parsed
	}
	lang := s.Store.GetLanguage()
	esSym := fmt.Sprintf("es%02d", target.Year()%100)
	prev := target.AddDate(0, 0, -1).Format("2006-01-02")
	next := target.AddDate(0, 0, 1).Format("2006-01-02")
	todayISO := time.Now().Format("2006-01-02")
	dateLabel := target.Format("Monday, January 2, 2006")

	pub := s.Store.FindLocalPublication(esSym, "", lang)
	if pub == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available":   false,
			"date":        target.Format("2006-01-02"),
			"date_label":  dateLabel,
			"is_today":    target.Format("2006-01-02") == todayISO,
			"prev_date":   prev,
			"next_date":   next,
			"es_symbol":   esSym,
			"langwritten": lang,
			"error":       fmt.Sprintf("Local %s (%s) not yet downloaded.", esSym, lang),
		})
		return
	}
	dated, err := jwpub.GetDatedText(pub.DBPath, target, pub.MediaURLPrefix)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"available":   false,
			"date":        target.Format("2006-01-02"),
			"date_label":  dateLabel,
			"prev_date":   prev,
			"next_date":   next,
			"es_symbol":   esSym,
			"langwritten": lang,
			"pub_id":      pub.ID,
			"error":       err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"available":       true,
		"auto_downloaded": false,
		"date":            target.Format("2006-01-02"),
		"date_label":      dateLabel,
		"is_today":        target.Format("2006-01-02") == todayISO,
		"prev_date":       prev,
		"next_date":       next,
		"es_symbol":       esSym,
		"langwritten":     lang,
		"pub_id":          pub.ID,
		"pub_title":       pub.Title,
		"document_id":     dated.DocumentID,
		"caption":         dated.Caption,
		"html":            dated.HTML,
	})
}

func (s *Server) handleCurrentMeetings(w http.ResponseWriter, r *http.Request) {
	target := time.Now()
	if raw := strings.TrimSpace(r.URL.Query().Get("date")); raw != "" {
		if parsed, err := time.Parse("2006-01-02", raw); err == nil {
			target = parsed
		}
	}
	wd := int(target.Weekday())
	if wd == 0 {
		wd = 7
	}
	monday := target.AddDate(0, 0, -(wd - 1))
	sunday := monday.AddDate(0, 0, 6)
	lang := s.Store.GetLanguage()

	oddMonth := int(target.Month())
	if oddMonth%2 == 0 {
		oddMonth--
	}
	mwbIssue := fmt.Sprintf("%04d%02d", target.Year(), oddMonth)

	wDate := monday.AddDate(0, -2, 0)
	wIssue := fmt.Sprintf("%04d%02d", wDate.Year(), int(wDate.Month()))

	buildCard := func(kind, sym, issue, fallbackTitle string) map[string]any {
		local := s.Store.FindLocalPublication(sym, issue, lang)
		var pubID any
		var coverURL any
		title := fallbackTitle
		if local != nil {
			pubID = local.ID
			title = local.Title
			coverURL = local.CoverURL
		}
		return map[string]any{
			"kind":               kind,
			"pub_code":           sym,
			"langwritten":        lang,
			"issue":              issue,
			"title":              title,
			"cover_url":          coverURL,
			"downloaded":         local != nil,
			"pub_id":             pubID,
			"week_doc_id":        nil,
			"week_article_title": "",
		}
	}

	essential := []map[string]any{}
	for _, spec := range [][3]string{
		{"sjj", "“Sing Out Joyfully” to Jehovah", "sjj / sjjm"},
		{"lmd", "Love People—Make Disciples", "lmd"},
		{"th", "Apply Yourself to Reading and Teaching", "th"},
	} {
		local := s.Store.FindLocalPublication(spec[0], "", lang)
		var pubID any
		var coverURL any
		title := spec[1]
		if local != nil {
			pubID = local.ID
			title = local.Title
			coverURL = local.CoverURL
		}
		essential = append(essential, map[string]any{
			"symbol":      spec[0],
			"langwritten": lang,
			"title":       title,
			"subtitle":    spec[2],
			"cover_url":   coverURL,
			"downloaded":  local != nil,
			"pub_id":      pubID,
			"size_bytes":  0,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"date":                 target.Format("2006-01-02"),
		"langwritten":          lang,
		"week_start":           monday.Format("2006-01-02"),
		"week_end":             sunday.Format("2006-01-02"),
		"week_label":           fmt.Sprintf("%s – %s", monday.Format("January 2"), sunday.Format("January 2, 2006")),
		"prev_week_date":       target.AddDate(0, 0, -7).Format("2006-01-02"),
		"next_week_date":       target.AddDate(0, 0, 7).Format("2006-01-02"),
		"cards":                []any{buildCard("mwb", "mwb", mwbIssue, "Life and Ministry Meeting Workbook"), buildCard("w", "w", wIssue, "The Watchtower")},
		"meeting_publications": essential,
	})
}

// ==================== Bible ====================

func bibleGroup(bookNum int) (string, string) {
	switch {
	case bookNum <= 5:
		return "hebrew", "pentateuch"
	case bookNum <= 17:
		return "hebrew", "historical"
	case bookNum <= 22:
		return "hebrew", "poetic"
	case bookNum <= 39:
		return "hebrew", "prophetic"
	case bookNum <= 43:
		return "greek", "gospels"
	case bookNum == 44:
		return "greek", "acts"
	case bookNum <= 65:
		return "greek", "letters"
	default:
		return "greek", "revelation"
	}
}

func makeAbbr(title string, num int) string {
	fields := strings.Fields(strings.TrimSpace(title))
	if len(fields) == 0 {
		return strconv.Itoa(num)
	}
	if len(fields) >= 2 && len(fields[0]) == 1 && fields[0][0] >= '1' && fields[0][0] <= '3' {
		r := []rune(fields[1])
		if len(r) > 2 {
			r = r[:2]
		}
		return fields[0] + string(r)
	}
	r := []rune(fields[0])
	if len(r) > 3 {
		r = r[:3]
	}
	return string(r)
}

func (s *Server) handleBibleStatus(w http.ResponseWriter, r *http.Request) {
	lang := s.Store.GetLanguage()
	biblePub := s.Store.FindBiblePublication(lang)
	rsgInstalled := s.Store.FindResearchGuide(lang) != nil
	if biblePub == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"installed":                false,
			"langwritten":              lang,
			"lang_badge":               db.GetLangBadge(lang),
			"publication":              nil,
			"research_guide_installed": rsgInstalled,
			"books":                    []any{},
		})
		return
	}
	rawBooks, _ := jwpub.GetBibleBooks(biblePub.DBPath)
	out := make([]map[string]any, 0, len(rawBooks))
	for _, b := range rawBooks {
		testament, group := bibleGroup(b.BookNumber)
		name := b.ChapterTitle
		if name == "" {
			name = b.DisplayTitle
		}
		out = append(out, map[string]any{
			"book_number":   b.BookNumber,
			"display_title": b.DisplayTitle,
			"chapter_title": b.ChapterTitle,
			"chapter_count": b.ChapterCount,
			"intro_doc_id":  b.IntroDocID,
			"outline_doc_id": b.OutlineDocID,
			"book_doc_id":   b.BookDocID,
			"abbr":          makeAbbr(name, b.BookNumber),
			"name":          name,
			"testament":     testament,
			"group":         group,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"installed":                true,
		"langwritten":              biblePub.Language,
		"lang_badge":               db.GetLangBadge(biblePub.Language),
		"publication":              biblePub,
		"research_guide_installed": rsgInstalled,
		"books":                    out,
	})
}

func (s *Server) handleBibleChapter(w http.ResponseWriter, r *http.Request) {
	bNum, err := pathInt(r, "book_num")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid book_num")
		return
	}
	cNum, err := pathInt(r, "chapter_num")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid chapter_num")
		return
	}
	biblePub := s.Store.FindBiblePublication(s.Store.GetLanguage())
	if biblePub == nil {
		writeError(w, http.StatusNotFound, "Bible is not installed for the active language")
		return
	}
	ch, err := jwpub.GetBibleChapter(biblePub.DBPath, bNum, cNum, biblePub.MediaURLPrefix)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	testament, group := bibleGroup(bNum)
	pID := biblePub.ID
	writeJSON(w, http.StatusOK, map[string]any{
		"publication_id": biblePub.ID,
		"langwritten":    biblePub.Language,
		"book":           ch.Book,
		"chapter":        ch.Chapter,
		"book_title":     ch.BookTitle,
		"chapter_title":  ch.ChapterTitle,
		"book_name":      ch.ChapterTitle,
		"book_abbr":      makeAbbr(ch.ChapterTitle, bNum),
		"total_chapters": ch.TotalChapters,
		"intro_doc_id":   ch.IntroDocID,
		"html":           ch.HTML,
		"footnotes":      ch.Footnotes,
		"marginals":      map[string]any{},
		"prev_chapter":   ch.PrevChapter,
		"next_chapter":   ch.NextChapter,
		"testament":      testament,
		"group":          group,
		"highlights":     s.Store.ListHighlights("bible", &pID, nil, &bNum, &cNum, "", "", false),
	})
}

func (s *Server) handleBibleIntro(w http.ResponseWriter, r *http.Request) {
	bNum, err := pathInt(r, "book_num")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid book_num")
		return
	}
	biblePub := s.Store.FindBiblePublication(s.Store.GetLanguage())
	if biblePub == nil {
		writeError(w, http.StatusNotFound, "Bible not installed")
		return
	}
	books, _ := jwpub.GetBibleBooks(biblePub.DBPath)
	for _, b := range books {
		if b.BookNumber == bNum {
			docPtr := b.IntroDocID
			if docPtr == nil {
				docPtr = b.OutlineDocID
			}
			if docPtr == nil {
				docPtr = b.BookDocID
			}
			if docPtr == nil {
				writeError(w, http.StatusNotFound, "book intro not available")
				return
			}
			doc, err := jwpub.GetDocument(biblePub.DBPath, *docPtr, biblePub.MediaURLPrefix)
			if err != nil {
				writeError(w, http.StatusNotFound, err.Error())
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"publication_id": biblePub.ID,
				"book":           bNum,
				"book_title":     b.DisplayTitle,
				"title":          doc.Title,
				"html":           doc.HTML,
			})
			return
		}
	}
	writeError(w, http.StatusNotFound, "book not found")
}

// ==================== Catalog & Media ====================

func (s *Server) enrichCatalog(items []db.CatalogEntry, lang string) []db.CatalogEntry {
	for i := range items {
		issueStr := ""
		if items[i].IssueTag != 0 {
			issueStr = strconv.Itoa(items[i].IssueTag)
		}
		if local := s.Store.FindLocalPublication(items[i].KeySymbol, issueStr, lang); local != nil {
			items[i].Downloaded = true
			id := local.ID
			items[i].LocalPubID = &id
			if local.CoverURL != nil {
				items[i].CoverProxyURL = local.CoverURL
				continue
			}
		}
		items[i].CoverProxyURL = proxiedThumb(items[i].CoverURL)
	}
	return items
}

func (s *Server) handleListCatalog(w http.ResponseWriter, r *http.Request) {
	lang := s.Store.GetLanguage()
	cat := r.URL.Query().Get("category")
	search := r.URL.Query().Get("search")
	limit := queryInt(r, "limit", 60)
	offset := queryInt(r, "offset", 0)

	total, items := s.Store.QueryCatalog(lang, cat, search, limit, offset)
	items = s.enrichCatalog(items, lang)
	writeJSON(w, http.StatusOK, map[string]any{
		"total":       total,
		"limit":       limit,
		"offset":      offset,
		"revision":    "cached",
		"langwritten": lang,
		"items":       items,
	})
}

func (s *Server) handleLatestCatalog(w http.ResponseWriter, r *http.Request) {
	lang := s.Store.GetLanguage()
	limit := queryInt(r, "limit", 10)
	items := s.enrichCatalog(s.Store.QueryLatestCatalog(lang, limit), lang)
	writeJSON(w, http.StatusOK, map[string]any{
		"langwritten": lang,
		"revision":    "cached",
		"count":       len(items),
		"items":       items,
	})
}

func (s *Server) handleThumbProxy(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	client, err := s.makeDownloader()
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	cachedPath, mimeType, err := client.FetchCachedImage(r.Context(), rawURL, s.Paths.ImagesCacheDir)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", mimeType)
	http.ServeFile(w, r, cachedPath)
}

func (s *Server) handleLatestVideos(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"langwritten": s.Store.GetLanguage(),
		"count":       0,
		"videos":      []any{},
	})
}

func (s *Server) handleMediaCategory(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("category_key")
	writeJSON(w, http.StatusOK, map[string]any{
		"langwritten":   s.Store.GetLanguage(),
		"key":           key,
		"name":          key,
		"type":          "container",
		"subcategories": []any{},
		"media":         []any{},
	})
}

func (s *Server) handleDownloadedMedia(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"videos": []any{}, "audio": []any{}})
}

// ==================== Link Resolver (Bible Verses) ====================

func (s *Server) handleResolveLink(w http.ResponseWriter, r *http.Request) {
	href := strings.TrimSpace(r.URL.Query().Get("href"))
	lang := s.Store.GetLanguage()
	if curPubID := queryOptInt(r, "current_pub_id"); curPubID != nil {
		if pub, err := s.Store.GetPublication(*curPubID); err == nil && pub.Language != "" {
			lang = pub.Language
		}
	}

	if m := bibleHrefRe.FindStringSubmatch(href); len(m) > 0 {
		b1, _ := strconv.Atoi(m[2])
		c1, _ := strconv.Atoi(m[3])
		var v1, v2 *int
		if m[4] != "" {
			v, _ := strconv.Atoi(m[4])
			v1 = &v
		}
		if m[7] != "" {
			v, _ := strconv.Atoi(m[7])
			v2 = &v
		} else {
			v2 = v1
		}

		biblePub := s.Store.FindBiblePublication(lang)
		if biblePub == nil {
			biblePub = s.Store.FindBiblePublication(s.Store.GetLanguage())
		}
		if biblePub == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"kind":            "bible",
				"installed":       false,
				"href":            href,
				"langwritten":     lang,
				"book":            b1,
				"chapter":         c1,
				"verse_start":     v1,
				"verse_end":       v2,
				"reference":       fmt.Sprintf("Book %d %d", b1, c1),
				"download_symbol": "nwtsty",
			})
			return
		}
		bookName, verses, _ := jwpub.GetBibleVerses(biblePub.DBPath, b1, c1, v1, v2)
		ref := fmt.Sprintf("%s %d", bookName, c1)
		if v1 != nil && v2 != nil && *v1 != *v2 {
			ref = fmt.Sprintf("%s %d:%d–%d", bookName, c1, *v1, *v2)
		} else if v1 != nil {
			ref = fmt.Sprintf("%s %d:%d", bookName, c1, *v1)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"kind":              "bible",
			"installed":         true,
			"href":              href,
			"langwritten":       biblePub.Language,
			"lang_badge":        db.GetLangBadge(biblePub.Language),
			"bible_pub_id":      biblePub.ID,
			"bible_title":       biblePub.Title,
			"book":              b1,
			"chapter":           c1,
			"verse_start":       v1,
			"verse_end":         v2,
			"reference":         ref,
			"verses":            verses,
			"rsg_installed":     s.Store.FindResearchGuide(biblePub.Language) != nil,
			"rsg_verse_entries": []any{},
		})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"kind":      "unknown",
		"installed": false,
		"href":      href,
		"message":   "Link resolution for this URI will be completed in Step 2 of the Go migration.",
	})
}

// ==================== Personal Study (Tags & Highlights) ====================

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.ListAllTags())
}

func (s *Server) handleListHighlights(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	savedOnly := strings.EqualFold(q.Get("saved_only"), "true")
	items := s.Store.ListHighlights(
		q.Get("target_type"),
		queryOptInt(r, "publication_id"),
		queryOptInt(r, "document_id"),
		queryOptInt(r, "book_num"),
		queryOptInt(r, "chapter_num"),
		q.Get("tag"),
		q.Get("search"),
		savedOnly,
	)
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateHighlight(w http.ResponseWriter, r *http.Request) {
	var req db.Highlight
	req.SavedToStudy = true
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if strings.TrimSpace(req.SelectedText) == "" {
		writeError(w, http.StatusBadRequest, "selected_text cannot be empty")
		return
	}
	created, err := s.Store.AddHighlight(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleUpdateHighlight(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "highlight_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid highlight_id")
		return
	}
	var req struct {
		Color        *string   `json:"color"`
		Note         *string   `json:"note"`
		Tags         *[]string `json:"tags"`
		SavedToStudy *bool     `json:"saved_to_study"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	updated, err := s.Store.UpdateHighlight(id, req.Color, req.Note, req.Tags, req.SavedToStudy)
	if err != nil {
		writeError(w, http.StatusNotFound, "highlight not found")
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteHighlight(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "highlight_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid highlight_id")
		return
	}
	if !s.Store.DeleteHighlight(id) {
		writeError(w, http.StatusNotFound, "highlight not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
