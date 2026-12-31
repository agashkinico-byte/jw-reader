// Package server implements the full JW Reader HTTP API in pure Go (`CGO_ENABLED=0`)
// and serves the embedded `/ui` frontend plus local `/library-files/` static assets.
package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	jwreader "jw-reader"
	"jw-reader/internal/db"
	"jw-reader/internal/downloader"
	"jw-reader/internal/jwpub"
	"jw-reader/internal/paths"
	"jw-reader/internal/service"
)

// Server binds the SQLite store, Service orchestration layer, portable paths,
// embedded UI, projector hub, and graceful shutdown hook.
type Server struct {
	Store     *db.Store
	Service   *service.Service
	Projector *ProjectorHub
	Paths     paths.AppPaths
	LiteMode  bool
	OnQuit    func()
	uiFS      fs.FS
	mux       *miniRouter
}

// New constructs and wires all HTTP routes matching the `/ui/app.js` contract.
func New(store *db.Store, appPaths paths.AppPaths, liteMode bool, onQuit func()) (*Server, error) {
	subUI, err := fs.Sub(jwreader.EmbeddedUI, "ui")
	if err != nil {
		return nil, fmt.Errorf("failed to open embedded ui fs: %w", err)
	}
	svc := service.New(store, appPaths)
	hub := NewProjectorHub()
	yt := svc.GetYeartext(context.Background(), "", 0)
	hub.SetYeartext(yt.Text, yt.Citation, yt.FontSize)
	if strings.EqualFold(store.GetSettings()["subtitles_enabled"], "true") {
		en := true
		hub.Apply(ProjectorCommand{Action: "subtitles", SubtitlesEnabled: &en})
	}

	s := &Server{
		Store:     store,
		Service:   svc,
		Projector: hub,
		Paths:     appPaths,
		LiteMode:  liteMode,
		OnQuit:    onQuit,
		uiFS:      subUI,
		mux:       newMiniRouter(),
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
	s.mux.HandleFunc("GET /projector", s.handleProjectorPage)
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(s.uiFS))))
	s.mux.Handle("GET /library-files/", http.StripPrefix("/library-files/", http.FileServer(http.Dir(s.Paths.DataDir))))

	// Health, downloads progress & lifecycle
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/downloads/progress", s.handleDownloadsProgress)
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
	s.mux.HandleFunc("GET /api/publications/{pub_id}/documents/{doc_id}/audio", s.handleDocumentAudio)
	s.mux.HandleFunc("GET /api/publications/{pub_id}/documents/{doc_id}/media", s.handleDocumentMedia)
	s.mux.HandleFunc("GET /api/library/downloaded", s.handleDownloadedManager)

	// Songs Picker (Sing Out Joyfully), Yeartext & Second-Display Projector
	s.mux.HandleFunc("GET /api/songs", s.handleListSongs)
	s.mux.HandleFunc("GET /api/songs/{song_num}", s.handleGetSong)
	s.mux.HandleFunc("GET /api/yeartext", s.handleGetYeartext)
	s.mux.HandleFunc("PUT /api/yeartext", s.handleSaveYeartext)
	s.mux.HandleFunc("GET /api/projector/state", s.handleProjectorState)
	s.mux.HandleFunc("POST /api/projector/command", s.handleProjectorCommand)
	s.mux.HandleFunc("GET /api/projector/events", s.Projector.ServeSSE)

	// Daily Text & Weekly Meetings
	s.mux.HandleFunc("GET /api/daily-text", s.handleDailyText)
	s.mux.HandleFunc("GET /api/meetings/current", s.handleCurrentMeetings)

	// Bible Navigator, Study Notes + 3-Block Research Guide & Audio
	s.mux.HandleFunc("GET /api/bible/status", s.handleBibleStatus)
	s.mux.HandleFunc("GET /api/bible/books", s.handleBibleStatus)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/chapters/{chapter_num}", s.handleBibleChapter)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/intro", s.handleBibleIntro)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/chapters/{chapter_num}/audio", s.handleBibleChapterAudio)
	s.mux.HandleFunc("GET /api/bible/books/{book_num}/chapters/{chapter_num}/verses/{verse_num}/study", s.handleBibleVerseStudy)
	s.mux.HandleFunc("POST /api/bible/download-bundle", s.handleBibleDownloadBundle)

	// Online Catalog v4
	s.mux.HandleFunc("GET /api/catalog", s.handleListCatalog)
	s.mux.HandleFunc("GET /api/catalog/latest", s.handleLatestCatalog)
	s.mux.HandleFunc("POST /api/catalog/sync", s.handleSyncCatalog)
	s.mux.HandleFunc("POST /api/catalog/download", s.handleDownloadCatalogPub)

	// Mediator Media (Videos, Audio, Offline Downloads, Thumbnails, Subtitles)
	s.mux.HandleFunc("GET /api/media/thumb", s.handleThumbProxy)
	s.mux.HandleFunc("GET /api/media/subtitles", s.handleSubtitlesProxy)
	s.mux.HandleFunc("GET /api/media/videos", s.handleLatestVideos)
	s.mux.HandleFunc("GET /api/media/category/{category_key}", s.handleMediaCategory)
	s.mux.HandleFunc("POST /api/media/videos/download", s.handleDownloadVideoMP4)
	s.mux.HandleFunc("POST /api/media/audio/download", s.handleDownloadAudioMP3)
	s.mux.HandleFunc("GET /api/media/downloaded", s.handleDownloadedMedia)
	s.mux.HandleFunc("DELETE /api/media/downloaded/{media_type}/{guid}", s.handleDeleteDownloadedMedia)
	s.mux.HandleFunc("GET /api/media/resolve", s.handleResolveArticleVideo)

	// Universal jwpub:// Link Resolver
	s.mux.HandleFunc("GET /api/links/resolve", s.handleResolveLink)

	// Personal Study: Tags, Highlights & Playlists
	s.mux.HandleFunc("GET /api/tags", s.handleListTags)
	s.mux.HandleFunc("GET /api/highlights", s.handleListHighlights)
	s.mux.HandleFunc("POST /api/highlights", s.handleCreateHighlight)
	s.mux.HandleFunc("PATCH /api/highlights/{highlight_id}", s.handleUpdateHighlight)
	s.mux.HandleFunc("DELETE /api/highlights/{highlight_id}", s.handleDeleteHighlight)

	s.mux.HandleFunc("GET /api/playlists", s.handleListPlaylists)
	s.mux.HandleFunc("POST /api/playlists", s.handleCreatePlaylist)
	s.mux.HandleFunc("GET /api/playlists/{playlist_id}", s.handleGetPlaylist)
	s.mux.HandleFunc("PATCH /api/playlists/{playlist_id}", s.handleUpdatePlaylist)
	s.mux.HandleFunc("DELETE /api/playlists/{playlist_id}", s.handleDeletePlaylist)
	s.mux.HandleFunc("POST /api/playlists/{playlist_id}/items", s.handleAddPlaylistItem)
	s.mux.HandleFunc("POST /api/playlists/{playlist_id}/upload", s.handleUploadPlaylistMedia)
	s.mux.HandleFunc("POST /api/playlists/{playlist_id}/reorder", s.handleReorderPlaylistItems)
	s.mux.HandleFunc("DELETE /api/playlists/{playlist_id}/items/{item_id}", s.handleDeletePlaylistItem)
}

// ==================== Helpers ====================

func writeJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func pathInt(r *http.Request, name string) (int, error) {
	return strconv.Atoi(pathParam(r, name))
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

func queryBool(r *http.Request, name string, fallback bool) bool {
	raw := strings.ToLower(strings.TrimSpace(r.URL.Query().Get(name)))
	switch raw {
	case "":
		return fallback
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func stringifyIssue(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x == 0 {
			return ""
		}
		return strconv.FormatInt(int64(x), 10)
	case int:
		if x == 0 {
			return ""
		}
		return strconv.Itoa(x)
	case int64:
		if x == 0 {
			return ""
		}
		return strconv.FormatInt(x, 10)
	default:
		s := strings.TrimSpace(fmt.Sprint(v))
		if s == "0" || s == "<nil>" {
			return ""
		}
		return s
	}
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

func (s *Server) handleProjectorPage(w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(s.uiFS, "projector.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "embedded projector.html missing")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	pubs, _ := s.Store.ListPublications("")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"status":             "ok",
		"backend":            "go",
		"cgo":                false,
		"lite_mode":          s.LiteMode,
		"data_dir":           s.Paths.DataDir,
		"publications_count": len(pubs),
	})
}

func (s *Server) handleDownloadsProgress(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"downloads": s.Service.Progress.Snapshot(),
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
	writeJSON(w, http.StatusOK, map[string]interface{}{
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
	var payload map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON settings payload")
		return
	}
	for k, v := range payload {
		_ = s.Store.SetSetting(k, fmt.Sprint(v))
	}
	s.Service.ClearCaches()
	// Refresh projector yeartext in case active language changed
	yt := s.Service.GetYeartext(r.Context(), "", 0)
	s.Projector.SetYeartext(yt.Text, yt.Citation, yt.FontSize)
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
	part := dest + ".part"
	f, err := os.Create(part)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, err := io.Copy(f, r.Body)
	_ = f.Close()
	if err != nil || n == 0 {
		_ = os.Remove(part)
		writeError(w, http.StatusBadRequest, "empty or unreadable upload")
		return
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(dest)
		if err2 := os.Rename(part, dest); err2 != nil {
			_ = os.Remove(part)
			writeError(w, http.StatusInternalServerError, err2.Error())
			return
		}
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
	writeJSON(w, http.StatusOK, map[string]interface{}{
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
	writeJSON(w, http.StatusOK, map[string]interface{}{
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
	writeJSON(w, http.StatusOK, map[string]interface{}{"saved": true, "field_id": req.FieldID})
}

func (s *Server) handleDocumentAudio(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, s.Service.GetDocumentAudio(r.Context(), pubID, docID))
}

func (s *Server) handleDocumentMedia(w http.ResponseWriter, r *http.Request) {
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
	res, err := s.Service.GetDocumentMedia(r.Context(), pubID, docID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListSongs(w http.ResponseWriter, r *http.Request) {
	format := r.URL.Query().Get("format")
	lang := r.URL.Query().Get("lang")
	songs, err := s.Service.ListSongs(r.Context(), format, lang)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if lang == "" {
		lang = s.Store.GetLanguage()
	}
	if format == "" {
		format = "video"
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"langwritten": lang,
		"format":      format,
		"count":       len(songs),
		"songs":       songs,
	})
}

func (s *Server) handleGetSong(w http.ResponseWriter, r *http.Request) {
	songNum, err := pathInt(r, "song_num")
	if err != nil || songNum <= 0 {
		writeError(w, http.StatusBadRequest, "invalid song_num")
		return
	}
	format := r.URL.Query().Get("format")
	lang := r.URL.Query().Get("lang")
	song, err := s.Service.GetSong(r.Context(), songNum, format, lang)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, song)
}

func (s *Server) handleGetYeartext(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	year := queryInt(r, "year", 0)
	yt := s.Service.GetYeartext(r.Context(), lang, year)
	writeJSON(w, http.StatusOK, yt)
}

func (s *Server) handleSaveYeartext(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Lang     string `json:"lang"`
		Year     int    `json:"year"`
		Text     string `json:"text"`
		Citation string `json:"citation"`
		FontSize int    `json:"font_size"`
		Reset    bool   `json:"reset"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	yt := s.Service.SaveYeartext(r.Context(), req.Lang, req.Year, req.Text, req.Citation, req.FontSize, req.Reset)
	s.Projector.SetYeartext(yt.Text, yt.Citation, yt.FontSize)
	writeJSON(w, http.StatusOK, yt)
}

func (s *Server) handleProjectorState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Projector.Snapshot())
}

func (s *Server) handleProjectorCommand(w http.ResponseWriter, r *http.Request) {
	var cmd ProjectorCommand
	if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON command")
		return
	}
	st := s.Projector.Apply(cmd)
	if cmd.Action == "subtitles" {
		val := "false"
		if st.SubtitlesEnabled {
			val = "true"
		}
		_ = s.Store.SetSetting("subtitles_enabled", val)
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleDownloadedManager(w http.ResponseWriter, r *http.Request) {
	langFilter := r.URL.Query().Get("lang")
	writeJSON(w, http.StatusOK, s.Service.GetAllDownloadedManager(langFilter))
}

// ==================== Daily Text & Meetings ====================

func (s *Server) handleDailyText(w http.ResponseWriter, r *http.Request) {
	dateStr := strings.TrimSpace(r.URL.Query().Get("date"))
	autoDownload := queryBool(r, "auto_download", true)
	res, err := s.Service.GetDailyText(r.Context(), dateStr, autoDownload)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleCurrentMeetings(w http.ResponseWriter, r *http.Request) {
	dateStr := strings.TrimSpace(r.URL.Query().Get("date"))
	res, err := s.Service.GetCurrentMeetings(r.Context(), dateStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ==================== Bible & 3-Block Research Guide ====================

func (s *Server) handleBibleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Service.GetBibleStatus())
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
	res, err := s.Service.GetBibleChapter(bNum, cNum)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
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
			writeJSON(w, http.StatusOK, map[string]interface{}{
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

func (s *Server) handleBibleChapterAudio(w http.ResponseWriter, r *http.Request) {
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
	writeJSON(w, http.StatusOK, s.Service.GetBibleChapterAudio(r.Context(), bNum, cNum))
}

func (s *Server) handleBibleVerseStudy(w http.ResponseWriter, r *http.Request) {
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
	vNum, err := pathInt(r, "verse_num")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid verse_num")
		return
	}
	lang := strings.TrimSpace(r.URL.Query().Get("lang"))
	res, err := s.Service.GetBibleVerseStudy(bNum, cNum, vNum, lang)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleBibleDownloadBundle(w http.ResponseWriter, r *http.Request) {
	lang := strings.TrimSpace(r.URL.Query().Get("langwritten"))
	res, err := s.Service.DownloadStudyBibleBundle(r.Context(), lang)
	if err != nil {
		writeError(w, http.StatusBadGateway, "Download failed: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ==================== Online Catalog v4 ====================

func (s *Server) handleListCatalog(w http.ResponseWriter, r *http.Request) {
	cat := r.URL.Query().Get("category")
	search := r.URL.Query().Get("search")
	limit := queryInt(r, "limit", 60)
	if limit < 1 {
		limit = 60
	} else if limit > 200 {
		limit = 200
	}
	offset := queryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	res, err := s.Service.ListCatalog(r.Context(), cat, search, limit, offset)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleLatestCatalog(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 10)
	if limit < 1 {
		limit = 10
	} else if limit > 30 {
		limit = 30
	}
	res, err := s.Service.LatestCatalog(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleSyncCatalog(w http.ResponseWriter, r *http.Request) {
	info, err := s.Service.SyncCatalog(r.Context(), true)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleDownloadCatalogPub(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pub         string `json:"pub"`
		Issue       interface{}    `json:"issue"`
		LangWritten string `json:"langwritten"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Pub) == "" {
		writeError(w, http.StatusBadRequest, "missing pub symbol")
		return
	}
	pub, err := s.Service.DownloadAndImportPublication(
		r.Context(),
		req.Pub,
		stringifyIssue(req.Issue),
		req.LangWritten,
	)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pub)
}

// ==================== Mediator Media & Offline Downloads ====================

func (s *Server) handleThumbProxy(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	client, err := downloader.NewClient(s.Paths.DownloadsDir, s.Store.GetProxyURL(), 30*time.Second)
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

func (s *Server) handleSubtitlesProxy(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	client, err := downloader.NewClient(s.Paths.DownloadsDir, s.Store.GetProxyURL(), 30*time.Second)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	subCacheDir := filepath.Join(s.Paths.CacheDir, "subtitles")
	cachedPath, err := client.FetchCachedSubtitles(r.Context(), rawURL, subCacheDir)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	http.ServeFile(w, r, cachedPath)
}

func (s *Server) handleLatestVideos(w http.ResponseWriter, r *http.Request) {
	limit := queryInt(r, "limit", 20)
	if limit < 1 {
		limit = 20
	} else if limit > 50 {
		limit = 50
	}
	refresh := queryBool(r, "refresh", false)
	videos, err := s.Service.GetLatestVideos(r.Context(), limit, refresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"langwritten": s.Store.GetLanguage(),
		"count":       len(videos),
		"videos":      videos,
	})
}

func (s *Server) handleMediaCategory(w http.ResponseWriter, r *http.Request) {
	key := pathParam(r, "category_key")
	refresh := queryBool(r, "refresh", false)
	cat, err := s.Service.GetMediatorCategory(r.Context(), key, refresh)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cat)
}

func (s *Server) handleDownloadVideoMP4(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GUID              string `json:"guid"`
		Title             string `json:"title"`
		Quality           string `json:"quality"`
		URL               string `json:"url"`
		DurationFormatted string `json:"duration_formatted"`
		ThumbnailURL      string `json:"thumbnail_url"`
		SubtitlesURL      string `json:"subtitles_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeError(w, http.StatusBadRequest, "missing video download parameters")
		return
	}
	res, err := s.Service.DownloadVideoMP4(
		r.Context(),
		req.GUID, req.Title, req.Quality, req.URL, req.DurationFormatted, req.ThumbnailURL, req.SubtitlesURL,
	)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDownloadAudioMP3(w http.ResponseWriter, r *http.Request) {
	var req struct {
		GUID              string `json:"guid"`
		Title             string `json:"title"`
		URL               string `json:"url"`
		AlbumTitle        string `json:"album_title"`
		DurationFormatted string `json:"duration_formatted"`
		ThumbnailURL      string `json:"thumbnail_url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeError(w, http.StatusBadRequest, "missing audio download parameters")
		return
	}
	res, err := s.Service.DownloadAudioMP3(
		r.Context(),
		req.GUID, req.Title, req.URL, req.AlbumTitle, req.DurationFormatted, req.ThumbnailURL,
	)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDownloadedMedia(w http.ResponseWriter, r *http.Request) {
	videos, audio := s.Service.GetDownloadedMedia()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"videos": videos,
		"audio":  audio,
	})
}

func (s *Server) handleDeleteDownloadedMedia(w http.ResponseWriter, r *http.Request) {
	mediaType := strings.ToLower(strings.TrimSpace(pathParam(r, "media_type")))
	guid := pathParam(r, "guid")
	var ok bool
	switch mediaType {
	case "video":
		ok = s.Store.DeleteDownloadedVideo(guid)
	case "audio":
		ok = s.Store.DeleteDownloadedAudio(guid)
	default:
		writeError(w, http.StatusBadRequest, "invalid media_type")
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "media item not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleResolveArticleVideo(w http.ResponseWriter, r *http.Request) {
	href := r.URL.Query().Get("href")
	dataVideo := r.URL.Query().Get("data_video")
	vid := s.Service.ResolveArticleVideo(r.Context(), href, dataVideo)
	if vid == nil {
		writeError(w, http.StatusNotFound, "video not found")
		return
	}
	writeJSON(w, http.StatusOK, vid)
}

// ==================== Universal jwpub:// Link Resolver ====================

func (s *Server) handleResolveLink(w http.ResponseWriter, r *http.Request) {
	href := strings.TrimSpace(r.URL.Query().Get("href"))
	dataVideo := strings.TrimSpace(r.URL.Query().Get("data_video"))
	curPubID := queryOptInt(r, "current_pub_id")
	res := s.Service.ResolveJwpubLink(r.Context(), href, dataVideo, curPubID)
	writeJSON(w, http.StatusOK, res)
}

// ==================== Personal Study (Tags & Highlights) ====================

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.ListAllTags())
}

func (s *Server) handleListHighlights(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	savedOnly := queryBool(r, "saved_only", false)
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

// ==================== Personal Study Playlists ====================

func (s *Server) handleListPlaylists(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Store.ListPlaylists())
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	pl, err := s.Store.CreatePlaylist(req.Title, req.Description)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (s *Server) handleGetPlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	pl, err := s.Store.GetPlaylist(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (s *Server) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	var req struct {
		Title       *string `json:"title"`
		Description *string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	pl, err := s.Store.UpdatePlaylist(id, req.Title, req.Description)
	if err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	if !s.Store.DeletePlaylist(id) {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleAddPlaylistItem(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	if _, err := s.Store.GetPlaylist(id); err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	var req db.PlaylistItem
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	req.PlaylistID = id
	added, err := s.Store.AddPlaylistItem(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, added)
}

func detectPlaylistMediaType(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".bmp", ".svg":
		return "image"
	case ".mp4", ".webm", ".mov", ".m4v", ".ogv":
		return "video"
	case ".mp3", ".m4a", ".wav", ".ogg", ".flac", ".aac":
		return "audio"
	default:
		return ""
	}
}

func sanitizeMediaFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "media"
	}
	return out
}

func (s *Server) handleUploadPlaylistMedia(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	if _, err := s.Store.GetPlaylist(id); err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	rawName, _ := url.QueryUnescape(r.Header.Get("X-Filename"))
	baseName := filepath.Base(strings.TrimSpace(rawName))
	if baseName == "" || baseName == "." {
		writeError(w, http.StatusBadRequest, "missing X-Filename header")
		return
	}
	ext := strings.ToLower(filepath.Ext(baseName))
	itemType := detectPlaylistMediaType(ext)
	if itemType == "" {
		writeError(w, http.StatusBadRequest, "unsupported media type (use JPG/PNG/WEBP/GIF, MP4/WEBM/MOV, or MP3/M4A/WAV)")
		return
	}

	_ = os.MkdirAll(s.Paths.PlaylistsDir, 0o755)
	stem := strings.TrimSuffix(baseName, filepath.Ext(baseName))
	storedName := fmt.Sprintf("pl%d_%d_%s%s", id, time.Now().UnixNano(), sanitizeMediaFilename(stem), ext)
	dest := filepath.Join(s.Paths.PlaylistsDir, storedName)
	part := dest + ".part"

	f, err := os.Create(part)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, copyErr := io.Copy(f, r.Body)
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil || n == 0 {
		_ = os.Remove(part)
		writeError(w, http.StatusBadRequest, "empty or unreadable media file")
		return
	}
	if err := os.Rename(part, dest); err != nil {
		_ = os.Remove(dest)
		if err2 := os.Rename(part, dest); err2 != nil {
			_ = os.Remove(part)
			writeError(w, http.StatusInternalServerError, err2.Error())
			return
		}
	}

	mediaURL := "/library-files/playlists/" + storedName
	thumb := ""
	if itemType == "image" {
		thumb = mediaURL
	}
	added, err := s.Store.AddPlaylistItem(db.PlaylistItem{
		PlaylistID:   id,
		ItemType:     itemType,
		Title:        strings.TrimSpace(stem),
		Subtitle:     strings.ToUpper(strings.TrimPrefix(ext, ".")),
		Src:          mediaURL,
		LocalPath:    dest,
		ThumbnailURL: thumb,
		EndAction:    "yeartext",
	})
	if err != nil {
		_ = os.Remove(dest)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, added)
}

func (s *Server) handleReorderPlaylistItems(w http.ResponseWriter, r *http.Request) {
	id, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	var req struct {
		ItemIDs []int `json:"item_ids"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.Store.ReorderPlaylistItems(id, req.ItemIDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	pl, err := s.Store.GetPlaylist(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "playlist not found")
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (s *Server) handleDeletePlaylistItem(w http.ResponseWriter, r *http.Request) {
	plID, err := pathInt(r, "playlist_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid playlist_id")
		return
	}
	itemID, err := pathInt(r, "item_id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid item_id")
		return
	}
	if !s.Store.DeletePlaylistItem(plID, itemID) {
		writeError(w, http.StatusNotFound, "playlist item not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
