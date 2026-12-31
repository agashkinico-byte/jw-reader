// Package db manages the local SQLite index (`library_index.db`) via pure-Go `modernc.org/sqlite`.
// Its schema is 100% compatible with the existing JW Reader database (publications, catalog_cache,
// downloaded_videos, downloaded_audio, audio_tracks, bookmarks, notes, highlights, study_answers, settings).
package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"jw-reader/internal/jwpub"

	_ "modernc.org/sqlite"
)

// LanguageInfo describes a supported JW MEPS language.
type LanguageInfo struct {
	Code       string `json:"code"`
	MepsID     int    `json:"meps_id"`
	Name       string `json:"name"`
	Vernacular string `json:"vernacular"`
	UILang     string `json:"ui_lang"`
}

// SupportedLanguages mirrors the verified JW MEPS language IDs from catalog.db v4.
var SupportedLanguages = []LanguageInfo{
	{Code: "E", MepsID: 0, Name: "English", Vernacular: "English", UILang: "en"},
	{Code: "U", MepsID: 207, Name: "Russian", Vernacular: "Русский", UILang: "ru"},
	{Code: "S", MepsID: 1, Name: "Spanish", Vernacular: "Español", UILang: "es"},
	{Code: "X", MepsID: 2, Name: "German", Vernacular: "Deutsch", UILang: "de"},
	{Code: "F", MepsID: 3, Name: "French", Vernacular: "Français", UILang: "fr"},
	{Code: "I", MepsID: 4, Name: "Italian", Vernacular: "Italiano", UILang: "en"},
	{Code: "T", MepsID: 5, Name: "Portuguese (Brazil)", Vernacular: "Português", UILang: "en"},
	{Code: "O", MepsID: 6, Name: "Dutch", Vernacular: "Nederlands", UILang: "en"},
	{Code: "P", MepsID: 198, Name: "Polish", Vernacular: "Polski", UILang: "en"},
	{Code: "K", MepsID: 253, Name: "Ukrainian", Vernacular: "Українська", UILang: "ru"},
	{Code: "J", MepsID: 7, Name: "Japanese", Vernacular: "日本語", UILang: "en"},
	{Code: "KO", MepsID: 129, Name: "Korean", Vernacular: "한국어", UILang: "en"},
	{Code: "CHS", MepsID: 279, Name: "Chinese (Simplified)", Vernacular: "中文（简体）", UILang: "en"},
	{Code: "Z", MepsID: 230, Name: "Swedish", Vernacular: "Svenska", UILang: "en"},
	{Code: "FI", MepsID: 67, Name: "Finnish", Vernacular: "Suomi", UILang: "en"},
	{Code: "D", MepsID: 54, Name: "Danish", Vernacular: "Dansk", UILang: "en"},
	{Code: "N", MepsID: 184, Name: "Norwegian", Vernacular: "Norsk", UILang: "en"},
	{Code: "TG", MepsID: 231, Name: "Tagalog", Vernacular: "Tagalog", UILang: "en"},
}

var defaultSettings = map[string]string{
	"theme":                 "light",
	"font_size":             "18",
	"ui_lang":               "en",
	"langwritten":           "E",
	"sync_ui_with_pub_lang": "true",
	"proxy_enabled":         "false",
	"proxy_url":             "",
}

var langBadgeMap = map[string]string{
	"E": "EN", "U": "RU", "S": "ES", "X": "DE", "F": "FR", "I": "IT",
	"T": "PT", "O": "NL", "P": "PL", "K": "UK", "J": "JA", "KO": "KO",
	"CHS": "ZH", "Z": "SV", "FI": "FI", "D": "DA", "N": "NO", "TG": "TL",
}

// GetLangBadge converts a MEPS language symbol into a crisp UI badge (E -> EN, U -> RU).
func GetLangBadge(code string) string {
	c := strings.ToUpper(strings.TrimSpace(code))
	if b, ok := langBadgeMap[c]; ok {
		return b
	}
	if c == "" {
		return "EN"
	}
	return c
}

// Publication represents an imported .jwpub record in `publications`.
type Publication struct {
	ID                int     `json:"id"`
	Symbol            string  `json:"symbol"`
	UndatedSymbol     string  `json:"undated_symbol"`
	IssueTag          string  `json:"issue_tag"`
	IssueNumber       int     `json:"issue_number"`
	Language          string  `json:"language"`
	LangBadge         string  `json:"lang_badge"`
	MepsLanguageIndex int     `json:"meps_language_index"`
	Title             string  `json:"title"`
	ShortTitle        string  `json:"short_title"`
	CoverTitle        string  `json:"cover_title"`
	Category          string  `json:"category"`
	PublicationType   string  `json:"publication_type"`
	IsMeetingPub      int     `json:"is_meeting_pub"`
	Year              int     `json:"year"`
	FolderName        string  `json:"folder_name"`
	ExtractedDir      string  `json:"extracted_dir"`
	DBPath            string  `json:"db_path"`
	CoverPath         *string `json:"cover_path"`
	CoverURL          *string `json:"cover_url"`
	MediaURLPrefix    string  `json:"media_url_prefix"`
	DiskBytes         int64   `json:"disk_bytes,omitempty"`
}

// CatalogEntry represents a cached entry from `catalog_cache`.
type CatalogEntry struct {
	ID            int     `json:"id"`
	CatalogPubID  int     `json:"catalog_pub_id"`
	LangWritten   string  `json:"langwritten"`
	MepsLangID    int     `json:"meps_language_id"`
	KeySymbol     string  `json:"key_symbol"`
	Symbol        string  `json:"symbol"`
	IssueTag      int     `json:"issue_tag"`
	Year          int     `json:"year"`
	PubTypeID     int     `json:"pub_type_id"`
	Category      string  `json:"category"`
	Title         string  `json:"title"`
	ShortTitle    string  `json:"short_title"`
	IssueTitle    string  `json:"issue_title"`
	CoverTitle    string  `json:"cover_title"`
	CoverURL      *string `json:"cover_url"`
	CoverProxyURL *string `json:"cover_proxy_url"`
	SizeBytes     int64   `json:"size_bytes"`
	DatedStart    *string `json:"dated_start,omitempty"`
	DatedEnd      *string `json:"dated_end,omitempty"`
	CatalogedOn   string  `json:"cataloged_on"`
	LastModified  string  `json:"last_modified"`
	Downloaded    bool    `json:"downloaded"`
	LocalPubID    *int    `json:"local_pub_id"`
}

// DownloadedVideo represents an offline MP4 file tracked in `downloaded_videos`.
type DownloadedVideo struct {
	GUID              string `json:"guid"`
	Title             string `json:"title"`
	Quality           string `json:"quality"`
	DurationFormatted string `json:"duration_formatted"`
	ThumbnailURL      string `json:"thumbnail_url"`
	LocalPath         string `json:"local_path"`
	LocalURL          string `json:"local_url"`
	Filesize          int64  `json:"filesize"`
	LangWritten       string `json:"langwritten"`
	LangBadge         string `json:"lang_badge"`
}

// DownloadedAudio represents an offline MP3 file tracked in `downloaded_audio`.
type DownloadedAudio struct {
	GUID              string `json:"guid"`
	Title             string `json:"title"`
	AlbumTitle        string `json:"album_title"`
	DurationFormatted string `json:"duration_formatted"`
	ThumbnailURL      string `json:"thumbnail_url"`
	LocalPath         string `json:"local_path"`
	LocalURL          string `json:"local_url"`
	Filesize          int64  `json:"filesize"`
	LangWritten       string `json:"langwritten"`
	LangBadge         string `json:"lang_badge"`
}

// Highlight represents a user highlight/note/tag entry in `highlights`.
type Highlight struct {
	ID            int      `json:"id"`
	TargetType    string   `json:"target_type"`
	PublicationID *int     `json:"publication_id"`
	DocumentID    *int     `json:"document_id"`
	BookNum       *int     `json:"book_num"`
	ChapterNum    *int     `json:"chapter_num"`
	ParagraphID   string   `json:"paragraph_id"`
	SelectedText  string   `json:"selected_text"`
	Color         string   `json:"color"`
	Note          string   `json:"note"`
	Tags          []string `json:"tags"`
	SavedToStudy  bool     `json:"saved_to_study"`
	SourceTitle   string   `json:"source_title"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
}

// TagCount summarizes personal study tag counts.
type TagCount struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

// Playlist represents a user-created Personal Study media playlist.
type Playlist struct {
	ID            int            `json:"id"`
	Title         string         `json:"title"`
	Description   string         `json:"description"`
	ItemCount     int            `json:"item_count"`
	CoverURL      string         `json:"cover_url,omitempty"`
	CreatedAt     string         `json:"created_at"`
	UpdatedAt     string         `json:"updated_at"`
	Items         []PlaylistItem `json:"items,omitempty"`
}

// PlaylistItem represents a single song, video, photo, or audio item in a playlist.
type PlaylistItem struct {
	ID                int    `json:"id"`
	PlaylistID        int    `json:"playlist_id"`
	Position          int    `json:"position"`
	ItemType          string `json:"item_type"` // "song" | "video" | "image" | "audio"
	Title             string `json:"title"`
	Subtitle          string `json:"subtitle"`
	Src               string `json:"src"`
	LocalPath         string `json:"local_path,omitempty"`
	ThumbnailURL      string `json:"thumbnail_url,omitempty"`
	SubtitlesURL      string `json:"subtitles_url,omitempty"`
	DurationFormatted string `json:"duration_formatted,omitempty"`
	SongNumber        int    `json:"song_number,omitempty"`
	SongFormat        string `json:"song_format,omitempty"`
	EndAction         string `json:"end_action"` // "yeartext" | "next" | "pause"
	CreatedAt         string `json:"created_at"`
}

// Store encapsulates the SQLite connection and library directory root.
type Store struct {
	DB          *sql.DB
	DBPath      string
	LibraryRoot string
}

// Open initializes library_index.db and runs all idempotent schema migrations.
func Open(dbPath, libraryRoot string) (*Store, error) {
	if err := os.MkdirAll(libraryRoot, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, err
	}
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(1) // SQLite serializes writes cleanly

	s := &Store{
		DB:          conn,
		DBPath:      dbPath,
		LibraryRoot: libraryRoot,
	}
	if err := s.initSchema(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s.DB == nil {
		return nil
	}
	return s.DB.Close()
}

func (s *Store) initSchema() error {
	schema := `
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS publications (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	symbol TEXT NOT NULL,
	undated_symbol TEXT NOT NULL DEFAULT '',
	issue_tag TEXT NOT NULL DEFAULT '0',
	issue_number INTEGER NOT NULL DEFAULT 0,
	language TEXT NOT NULL DEFAULT 'U',
	meps_language_index INTEGER,
	title TEXT NOT NULL,
	short_title TEXT,
	cover_title TEXT,
	category TEXT NOT NULL DEFAULT 'Книга',
	publication_type TEXT,
	is_meeting_pub INTEGER NOT NULL DEFAULT 0,
	year INTEGER NOT NULL DEFAULT 0,
	folder_name TEXT NOT NULL,
	extracted_dir TEXT NOT NULL,
	db_path TEXT NOT NULL,
	cover_path TEXT,
	source_jwpub TEXT,
	schema_version INTEGER,
	imported_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(symbol, issue_tag, meps_language_index)
);

CREATE TABLE IF NOT EXISTS catalog_meta (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS catalog_cache (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	catalog_pub_id INTEGER NOT NULL,
	langwritten TEXT NOT NULL,
	meps_language_id INTEGER NOT NULL,
	key_symbol TEXT NOT NULL,
	symbol TEXT NOT NULL,
	issue_tag INTEGER NOT NULL DEFAULT 0,
	year INTEGER NOT NULL DEFAULT 0,
	pub_type_id INTEGER NOT NULL DEFAULT 0,
	category TEXT NOT NULL,
	title TEXT NOT NULL,
	short_title TEXT,
	issue_title TEXT,
	cover_title TEXT,
	cover_url TEXT,
	size_bytes INTEGER DEFAULT 0,
	dated_start TEXT,
	dated_end TEXT,
	cataloged_on TEXT DEFAULT '',
	last_modified TEXT DEFAULT '',
	UNIQUE(langwritten, catalog_pub_id)
);

CREATE INDEX IF NOT EXISTS idx_catalog_lang_cat
	ON catalog_cache(langwritten, category, year DESC, issue_tag DESC);

CREATE TABLE IF NOT EXISTS downloaded_videos (
	guid TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	quality TEXT NOT NULL,
	duration_formatted TEXT DEFAULT '',
	thumbnail_url TEXT DEFAULT '',
	local_path TEXT NOT NULL,
	filesize INTEGER DEFAULT 0,
	langwritten TEXT NOT NULL DEFAULT 'E',
	downloaded_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS downloaded_audio (
	guid TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	album_title TEXT DEFAULT '',
	duration_formatted TEXT DEFAULT '',
	thumbnail_url TEXT DEFAULT '',
	local_path TEXT NOT NULL,
	filesize INTEGER DEFAULT 0,
	langwritten TEXT NOT NULL DEFAULT 'E',
	downloaded_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS playlists (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	title TEXT NOT NULL,
	description TEXT DEFAULT '',
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS playlist_items (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	playlist_id INTEGER NOT NULL,
	position INTEGER NOT NULL DEFAULT 0,
	item_type TEXT NOT NULL,
	title TEXT NOT NULL,
	subtitle TEXT DEFAULT '',
	src TEXT NOT NULL,
	local_path TEXT DEFAULT '',
	thumbnail_url TEXT DEFAULT '',
	subtitles_url TEXT DEFAULT '',
	duration_formatted TEXT DEFAULT '',
	song_number INTEGER DEFAULT 0,
	song_format TEXT DEFAULT '',
	end_action TEXT DEFAULT 'yeartext',
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (playlist_id) REFERENCES playlists(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_playlist_items_pos
	ON playlist_items(playlist_id, position ASC, id ASC);

CREATE TABLE IF NOT EXISTS audio_tracks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	publication_id INTEGER NOT NULL,
	track_number INTEGER NOT NULL,
	document_id INTEGER,
	title TEXT,
	duration_seconds REAL,
	remote_url TEXT,
	local_path TEXT,
	FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE CASCADE,
	UNIQUE(publication_id, track_number)
);

CREATE TABLE IF NOT EXISTS bookmarks (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	publication_id INTEGER NOT NULL,
	document_id INTEGER NOT NULL,
	paragraph_id INTEGER,
	title TEXT NOT NULL,
	snippet TEXT,
	slot INTEGER,
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS notes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	publication_id INTEGER,
	document_id INTEGER,
	paragraph_id INTEGER,
	title TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL,
	color TEXT DEFAULT 'yellow',
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	FOREIGN KEY (publication_id) REFERENCES publications(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS highlights (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	target_type TEXT NOT NULL DEFAULT 'document',
	publication_id INTEGER,
	document_id INTEGER,
	book_num INTEGER,
	chapter_num INTEGER,
	paragraph_id TEXT DEFAULT '',
	selected_text TEXT NOT NULL,
	color TEXT NOT NULL DEFAULT 'yellow',
	note TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	saved_to_study INTEGER NOT NULL DEFAULT 1,
	source_title TEXT NOT NULL DEFAULT '',
	created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_highlights_target
	ON highlights(target_type, publication_id, document_id, book_num, chapter_num);

CREATE TABLE IF NOT EXISTS study_answers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	publication_id INTEGER NOT NULL,
	document_id INTEGER NOT NULL,
	field_id TEXT NOT NULL,
	answer_text TEXT NOT NULL DEFAULT '',
	updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(publication_id, document_id, field_id)
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`

	if _, err := s.DB.Exec(schema); err != nil {
		return err
	}

	for k, v := range defaultSettings {
		if _, err := s.DB.Exec(`INSERT OR IGNORE INTO settings (key, value) VALUES (?, ?)`, k, v); err != nil {
			return err
		}
	}

	// Safe column migrations for older DBs
	migrations := []struct {
		table string
		col   string
		ddl   string
	}{
		{"downloaded_videos", "duration_formatted", "ALTER TABLE downloaded_videos ADD COLUMN duration_formatted TEXT DEFAULT ''"},
		{"downloaded_videos", "thumbnail_url", "ALTER TABLE downloaded_videos ADD COLUMN thumbnail_url TEXT DEFAULT ''"},
		{"downloaded_videos", "langwritten", "ALTER TABLE downloaded_videos ADD COLUMN langwritten TEXT NOT NULL DEFAULT 'E'"},
		{"downloaded_audio", "langwritten", "ALTER TABLE downloaded_audio ADD COLUMN langwritten TEXT NOT NULL DEFAULT 'E'"},
		{"catalog_cache", "cataloged_on", "ALTER TABLE catalog_cache ADD COLUMN cataloged_on TEXT DEFAULT ''"},
		{"catalog_cache", "last_modified", "ALTER TABLE catalog_cache ADD COLUMN last_modified TEXT DEFAULT ''"},
		{"highlights", "tags", "ALTER TABLE highlights ADD COLUMN tags TEXT NOT NULL DEFAULT '[]'"},
		{"highlights", "saved_to_study", "ALTER TABLE highlights ADD COLUMN saved_to_study INTEGER NOT NULL DEFAULT 1"},
		{"highlights", "source_title", "ALTER TABLE highlights ADD COLUMN source_title TEXT NOT NULL DEFAULT ''"},
	}
	for _, m := range migrations {
		if !s.hasColumn(m.table, m.col) {
			_, _ = s.DB.Exec(m.ddl)
		}
	}
	return nil
}

func (s *Store) hasColumn(table, col string) bool {
	rows, err := s.DB.Query(fmt.Sprintf(`PRAGMA table_info("%s")`, table))
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil && name == col {
			return true
		}
	}
	return false
}

// ==================== Settings ====================

func (s *Store) GetSettings() map[string]string {
	res := make(map[string]string, len(defaultSettings))
	for k, v := range defaultSettings {
		res[k] = v
	}
	rows, err := s.DB.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return res
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			res[k] = v
		}
	}
	return res
}

func (s *Store) SetSetting(key, value string) error {
	_, err := s.DB.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}

func (s *Store) GetLanguage() string {
	v := strings.TrimSpace(s.GetSettings()["langwritten"])
	if v == "" {
		return "E"
	}
	return v
}

func (s *Store) GetUILanguage() string {
	v := strings.ToLower(strings.TrimSpace(s.GetSettings()["ui_lang"]))
	if v == "" {
		return "en"
	}
	return v
}

func (s *Store) GetProxyURL() string {
	st := s.GetSettings()
	if strings.EqualFold(st["proxy_enabled"], "true") {
		return strings.TrimSpace(st["proxy_url"])
	}
	return ""
}

func (s *Store) GetMepsLanguageID(langCode string) int {
	c := strings.ToUpper(strings.TrimSpace(langCode))
	for _, l := range SupportedLanguages {
		if strings.EqualFold(l.Code, c) {
			return l.MepsID
		}
	}
	return 0
}

func codeByMepsID(mepsID int) string {
	for _, l := range SupportedLanguages {
		if l.MepsID == mepsID {
			return l.Code
		}
	}
	return ""
}

// ==================== Publications & JWPUB Import ====================

func (s *Store) ImportJwpub(jwpubPath string) (*Publication, error) {
	pkg, err := jwpub.Extract(jwpubPath, s.LibraryRoot)
	if err != nil {
		return nil, err
	}

	// Read Publication metadata row from internal DB
	pConn, err := sql.Open("sqlite", pkg.DBPath)
	if err != nil {
		return nil, err
	}
	defer pConn.Close()

	var dbSym, dbUndated, dbTitle, dbShort, dbDisplay, dbUndatedRef, dbPubType, dbCatSym sql.NullString
	var dbIssueTag, dbIssueNum, dbYear, dbLangIdx, dbVer sql.NullInt64
	_ = pConn.QueryRow(`
		SELECT Symbol, UndatedSymbol, IssueTagNumber, IssueNumber, Year, MepsLanguageIndex,
		       Title, ShortTitle, DisplayTitle, UndatedReferenceTitle, PublicationType,
		       PublicationCategorySymbol, VersionNumber
		FROM Publication LIMIT 1`,
	).Scan(
		&dbSym, &dbUndated, &dbIssueTag, &dbIssueNum, &dbYear, &dbLangIdx,
		&dbTitle, &dbShort, &dbDisplay, &dbUndatedRef, &dbPubType, &dbCatSym, &dbVer,
	)

	pm := pkg.Manifest.Publication
	symbol := firstNonEmpty(dbSym.String, pm.Symbol, strings.TrimSuffix(filepath.Base(jwpubPath), filepath.Ext(jwpubPath)))
	undated := firstNonEmpty(dbUndated.String, pm.UndatedSymbol, symbol)

	issueTag := "0"
	if dbIssueTag.Valid && dbIssueTag.Int64 != 0 {
		issueTag = strconv.FormatInt(dbIssueTag.Int64, 10)
	} else if pm.IssueID != 0 {
		issueTag = strconv.Itoa(pm.IssueID)
	}

	issueNum := int(dbIssueNum.Int64)
	if issueNum == 0 {
		issueNum = pm.IssueNumber
	}
	year := int(dbYear.Int64)
	if year == 0 {
		year = pm.Year
	}
	mepsLang := int(dbLangIdx.Int64)
	if !dbLangIdx.Valid {
		mepsLang = pm.Language
	}
	langCode := codeByMepsID(mepsLang)
	if langCode == "" {
		langCode = s.GetLanguage()
	}

	issueTitle := ""
	coverTitle := ""
	if pm.IssueProperties != nil {
		if v, ok := pm.IssueProperties["title"].(string); ok {
			issueTitle = v
		}
		if v, ok := pm.IssueProperties["coverTitle"].(string); ok {
			coverTitle = v
		}
	}
	title := firstNonEmpty(issueTitle, dbDisplay.String, dbShort.String, dbTitle.String, pm.Title, symbol)
	shortTitle := firstNonEmpty(dbShort.String, pm.ShortTitle, title)
	coverTitle = firstNonEmpty(coverTitle, dbUndatedRef.String)
	pubType := firstNonEmpty(dbPubType.String, pm.PublicationType)

	category, isMeeting := classifyCategory(pm, dbCatSym.String, pubType, undated, title)

	var coverRel *string
	if pkg.CoverPath != "" {
		if rel, err := filepath.Rel(s.LibraryRoot, pkg.CoverPath); err == nil {
			sl := filepath.ToSlash(rel)
			coverRel = &sl
		}
	}

	_, err = s.DB.Exec(`
		INSERT INTO publications (
			symbol, undated_symbol, issue_tag, issue_number, language, meps_language_index,
			title, short_title, cover_title, category, publication_type, is_meeting_pub, year,
			folder_name, extracted_dir, db_path, cover_path, source_jwpub, schema_version
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(symbol, issue_tag, meps_language_index) DO UPDATE SET
			undated_symbol = excluded.undated_symbol,
			issue_number = excluded.issue_number,
			language = excluded.language,
			title = excluded.title,
			short_title = excluded.short_title,
			cover_title = excluded.cover_title,
			category = excluded.category,
			publication_type = excluded.publication_type,
			is_meeting_pub = excluded.is_meeting_pub,
			year = excluded.year,
			folder_name = excluded.folder_name,
			extracted_dir = excluded.extracted_dir,
			db_path = excluded.db_path,
			cover_path = excluded.cover_path,
			source_jwpub = excluded.source_jwpub,
			schema_version = excluded.schema_version,
			imported_at = CURRENT_TIMESTAMP`,
		symbol, undated, issueTag, issueNum, langCode, mepsLang,
		title, shortTitle, coverTitle, category, pubType, boolToInt(isMeeting), year,
		pkg.FolderName, pkg.ExtractedDir, pkg.DBPath, coverRel, jwpubPath, pm.SchemaVersion,
	)
	if err != nil {
		return nil, err
	}

	var id int
	err = s.DB.QueryRow(
		`SELECT id FROM publications WHERE symbol = ? AND issue_tag = ? AND meps_language_index = ?`,
		symbol, issueTag, mepsLang,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetPublication(id)
}

func classifyCategory(pm jwpub.ManifestPublication, catSym, pubType, undated, title string) (string, bool) {
	cs := strings.ToLower(catSym)
	pt := strings.ToLower(pubType)
	un := strings.ToLower(undated)
	tl := strings.ToLower(title)

	hasCat := func(target string) bool {
		for _, c := range pm.Categories {
			if strings.EqualFold(c, target) {
				return true
			}
		}
		return false
	}

	if cs == "bi" || hasCat("bi") || strings.Contains(pt, "bible") || un == "nwt" || un == "nwtsty" || un == "bi12" {
		return "Библия", false
	}
	if cs == "mwb" || hasCat("mwb") || un == "mwb" || strings.Contains(pt, "meeting") {
		return "Встречи", true
	}
	if cs == "w" || cs == "wp" || cs == "g" || hasCat("w") || hasCat("wp") || hasCat("g") || strings.Contains(pt, "watchtower") || strings.Contains(pt, "awake") {
		isStudy := (un == "w" || hasCat("w")) && (strings.Contains(tl, "study") || strings.Contains(tl, "для изучения") || containsStrFold(pm.Attributes, "study") || containsStrFold(pm.IssueAttributes, "study"))
		return "Журнал", isStudy
	}
	if cs == "brch" || cs == "bklt" || cs == "es" || hasCat("brch") || hasCat("bklt") || hasCat("es") || strings.Contains(pt, "brochure") || strings.HasPrefix(un, "es") {
		return "Брошюра", false
	}
	if cs == "it" || cs == "dx" || cs == "gloss" || cs == "rs" || strings.Contains(pt, "insight") || strings.Contains(pt, "index") || strings.HasPrefix(un, "rsg") {
		return "Справочник", false
	}
	return "Книга", false
}

func (s *Store) scanPublication(scanner interface{ Scan(...interface{}) error }) (*Publication, error) {
	var p Publication
	var shortT, coverT, pubType, coverPath sql.NullString
	var mepsLang sql.NullInt64
	if err := scanner.Scan(
		&p.ID, &p.Symbol, &p.UndatedSymbol, &p.IssueTag, &p.IssueNumber,
		&p.Language, &mepsLang, &p.Title, &shortT, &coverT,
		&p.Category, &pubType, &p.IsMeetingPub, &p.Year,
		&p.FolderName, &p.ExtractedDir, &p.DBPath, &coverPath,
	); err != nil {
		return nil, err
	}
	p.MepsLanguageIndex = int(mepsLang.Int64)
	p.ShortTitle = shortT.String
	p.CoverTitle = coverT.String
	p.PublicationType = pubType.String
	p.LangBadge = GetLangBadge(p.Language)
	p.MediaURLPrefix = "/library-files/" + p.FolderName + "/contents_unpacked"
	if coverPath.Valid && coverPath.String != "" {
		cp := coverPath.String
		url := "/library-files/" + cp
		p.CoverPath = &cp
		p.CoverURL = &url
	}
	return &p, nil
}

const pubSelectCols = `id, symbol, undated_symbol, issue_tag, issue_number, language, meps_language_index,
	title, short_title, cover_title, category, publication_type, is_meeting_pub, year,
	folder_name, extracted_dir, db_path, cover_path`

func (s *Store) ListPublications(category string) ([]Publication, error) {
	var rows *sql.Rows
	var err error
	if category == "Встречи" {
		rows, err = s.DB.Query(`SELECT ` + pubSelectCols + ` FROM publications WHERE category = 'Встречи' OR is_meeting_pub = 1 ORDER BY year DESC, issue_tag DESC, title ASC`)
	} else if category != "" {
		rows, err = s.DB.Query(`SELECT `+pubSelectCols+` FROM publications WHERE category = ? ORDER BY year DESC, issue_tag DESC, title ASC`, category)
	} else {
		rows, err = s.DB.Query(`SELECT ` + pubSelectCols + ` FROM publications ORDER BY year DESC, issue_tag DESC, imported_at DESC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Publication{}
	for rows.Next() {
		p, err := s.scanPublication(rows)
		if err == nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (s *Store) GetPublication(id int) (*Publication, error) {
	row := s.DB.QueryRow(`SELECT `+pubSelectCols+` FROM publications WHERE id = ?`, id)
	return s.scanPublication(row)
}

func (s *Store) FindLocalPublication(keySymbol, issueTag, lang string) *Publication {
	mepsID := s.GetMepsLanguageID(lang)
	normIssue := strings.TrimSpace(issueTag)
	if normIssue == "" || normIssue == "0" {
		row := s.DB.QueryRow(`
			SELECT `+pubSelectCols+` FROM publications
			WHERE (LOWER(symbol) = LOWER(?) OR LOWER(undated_symbol) = LOWER(?))
			  AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
			ORDER BY year DESC, issue_tag DESC LIMIT 1`,
			keySymbol, keySymbol, mepsID, lang,
		)
		if p, err := s.scanPublication(row); err == nil {
			return p
		}
		return nil
	}
	norm8 := normIssue
	if len(normIssue) == 6 {
		norm8 = normIssue + "00"
	}
	row := s.DB.QueryRow(`
		SELECT `+pubSelectCols+` FROM publications
		WHERE (LOWER(undated_symbol) = LOWER(?) OR LOWER(symbol) = LOWER(?))
		  AND (issue_tag = ? OR issue_tag = ?)
		  AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
		LIMIT 1`,
		keySymbol, keySymbol, normIssue, norm8, mepsID, lang,
	)
	if p, err := s.scanPublication(row); err == nil {
		return p
	}
	return nil
}

func (s *Store) FindBiblePublication(lang string) *Publication {
	if lang == "" {
		lang = s.GetLanguage()
	}
	mepsID := s.GetMepsLanguageID(lang)
	for _, sym := range []string{"nwtsty", "nwt", "bi12"} {
		row := s.DB.QueryRow(`
			SELECT `+pubSelectCols+` FROM publications
			WHERE (LOWER(symbol) = ? OR LOWER(undated_symbol) = ?)
			  AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
			LIMIT 1`, sym, sym, mepsID, lang)
		if p, err := s.scanPublication(row); err == nil {
			return p
		}
	}
	row := s.DB.QueryRow(`
		SELECT `+pubSelectCols+` FROM publications
		WHERE category = 'Библия' AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
		ORDER BY year DESC LIMIT 1`, mepsID, lang)
	if p, err := s.scanPublication(row); err == nil {
		return p
	}
	return nil
}

func (s *Store) FindResearchGuide(lang string) *Publication {
	if lang == "" {
		lang = s.GetLanguage()
	}
	mepsID := s.GetMepsLanguageID(lang)
	row := s.DB.QueryRow(`
		SELECT `+pubSelectCols+` FROM publications
		WHERE (LOWER(undated_symbol) IN ('rsg', 'rsg19') OR LOWER(symbol) LIKE 'rsg%')
		  AND (meps_language_index = ? OR UPPER(language) = UPPER(?))
		ORDER BY year DESC LIMIT 1`, mepsID, lang)
	if p, err := s.scanPublication(row); err == nil {
		return p
	}
	return nil
}

func (s *Store) DeletePublication(id int, removeFiles bool) bool {
	pub, err := s.GetPublication(id)
	if err != nil || pub == nil {
		return false
	}
	_, _ = s.DB.Exec(`DELETE FROM publications WHERE id = ?`, id)
	if removeFiles && pub.ExtractedDir != "" {
		cleanRoot := filepath.Clean(s.LibraryRoot) + string(os.PathSeparator)
		cleanTarget := filepath.Clean(pub.ExtractedDir)
		if strings.HasPrefix(cleanTarget, cleanRoot) {
			_ = os.RemoveAll(cleanTarget)
		}
	}
	return true
}

// ==================== Catalog Cache Queries & Transactional Updates ====================

var categoryAliases = map[string]string{
	"все": "All", "all": "All",
	"библия": "Bibles", "библии": "Bibles", "bibles": "Bibles", "bible": "Bibles",
	"книга": "Books", "книги": "Books", "books": "Books", "book": "Books",
	"брошюра": "Brochures", "брошюры": "Brochures", "brochures": "Brochures", "brochure": "Brochures",
	"журнал": "Magazines", "журналы": "Magazines", "magazines": "Magazines", "magazine": "Magazines",
	"встречи": "Workbooks", "рабочие тетради": "Workbooks", "workbooks": "Workbooks", "workbook": "Workbooks",
	"справочник": "Reference", "справочники": "Reference", "reference": "Reference",
	"указания": "Guidelines", "guidelines": "Guidelines",
}

// NormalizeCategory maps Russian/English category names to canonical English names.
func NormalizeCategory(cat string) string {
	low := strings.ToLower(strings.TrimSpace(cat))
	if low == "" {
		return ""
	}
	if canon, ok := categoryAliases[low]; ok {
		return canon
	}
	return strings.TrimSpace(cat)
}

func (s *Store) GetCatalogMeta() map[string]string {
	out := map[string]string{}
	rows, err := s.DB.Query(`SELECT key, value FROM catalog_meta`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			out[k] = v
		}
	}
	return out
}

// ReplaceCatalogEntries atomically replaces all catalog_cache entries for langwritten in ONE SQLite transaction.
func (s *Store) ReplaceCatalogEntries(langwritten string, entries []CatalogEntry, revision string) (int, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()

	if _, err = tx.Exec(`DELETE FROM catalog_cache WHERE langwritten = ?`, langwritten); err != nil {
		return 0, err
	}

	stmt, err := tx.Prepare(`
		INSERT OR REPLACE INTO catalog_cache (
			catalog_pub_id, langwritten, meps_language_id,
			key_symbol, symbol, issue_tag, year, pub_type_id,
			category, title, short_title, issue_title, cover_title,
			cover_url, size_bytes, dated_start, dated_end,
			cataloged_on, last_modified
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	for _, e := range entries {
		if _, err = stmt.Exec(
			e.CatalogPubID, e.LangWritten, e.MepsLangID,
			e.KeySymbol, e.Symbol, e.IssueTag, e.Year, e.PubTypeID,
			e.Category, e.Title, e.ShortTitle, e.IssueTitle, e.CoverTitle,
			e.CoverURL, e.SizeBytes, e.DatedStart, e.DatedEnd,
			e.CatalogedOn, e.LastModified,
		); err != nil {
			return 0, err
		}
	}

	if _, err = tx.Exec(
		`INSERT INTO catalog_meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		"rev_"+langwritten, revision,
	); err != nil {
		return 0, err
	}
	if _, err = tx.Exec(
		`INSERT INTO catalog_meta (key, value) VALUES (?, CURRENT_TIMESTAMP) ON CONFLICT(key) DO UPDATE SET value = CURRENT_TIMESTAMP`,
		"updated_"+langwritten,
	); err != nil {
		return 0, err
	}

	if err = tx.Commit(); err != nil {
		return 0, err
	}
	return len(entries), nil
}

func (s *Store) FindCatalogDatedPub(lang, keySymbol, dateISO string) *CatalogEntry {
	rows, err := s.DB.Query(`
		SELECT id, catalog_pub_id, langwritten, meps_language_id, key_symbol, symbol,
		       issue_tag, year, pub_type_id, category, title, COALESCE(short_title,''),
		       COALESCE(issue_title,''), COALESCE(cover_title,''), cover_url, COALESCE(size_bytes,0),
		       COALESCE(cataloged_on,''), COALESCE(last_modified,'')
		FROM catalog_cache
		WHERE langwritten = ? AND LOWER(key_symbol) = LOWER(?)
		  AND dated_start IS NOT NULL AND dated_end IS NOT NULL
		  AND dated_start <= ? AND dated_end >= ?
		ORDER BY issue_tag DESC LIMIT 1`, lang, keySymbol, dateISO, dateISO)
	if err != nil {
		return nil
	}
	defer rows.Close()
	items := s.scanCatalogRows(rows)
	if len(items) == 0 {
		return nil
	}
	return &items[0]
}

func (s *Store) FindCatalogEntry(lang, keySymbol string, issueTag int) *CatalogEntry {
	var rows *sql.Rows
	var err error
	if issueTag != 0 {
		rows, err = s.DB.Query(`
			SELECT id, catalog_pub_id, langwritten, meps_language_id, key_symbol, symbol,
			       issue_tag, year, pub_type_id, category, title, COALESCE(short_title,''),
			       COALESCE(issue_title,''), COALESCE(cover_title,''), cover_url, COALESCE(size_bytes,0),
			       COALESCE(cataloged_on,''), COALESCE(last_modified,'')
			FROM catalog_cache
			WHERE langwritten = ? AND LOWER(key_symbol) = LOWER(?) AND issue_tag = ?
			LIMIT 1`, lang, keySymbol, issueTag)
	} else {
		rows, err = s.DB.Query(`
			SELECT id, catalog_pub_id, langwritten, meps_language_id, key_symbol, symbol,
			       issue_tag, year, pub_type_id, category, title, COALESCE(short_title,''),
			       COALESCE(issue_title,''), COALESCE(cover_title,''), cover_url, COALESCE(size_bytes,0),
			       COALESCE(cataloged_on,''), COALESCE(last_modified,'')
			FROM catalog_cache
			WHERE langwritten = ? AND (LOWER(key_symbol) = LOWER(?) OR LOWER(symbol) = LOWER(?))
			ORDER BY year DESC, issue_tag DESC LIMIT 1`, lang, keySymbol, keySymbol)
	}
	if err != nil {
		return nil
	}
	defer rows.Close()
	items := s.scanCatalogRows(rows)
	if len(items) == 0 {
		return nil
	}
	return &items[0]
}

func (s *Store) QueryCatalog(lang, category, search string, limit, offset int) (int, []CatalogEntry) {
	where := []string{"langwritten = ?"}
	args := []interface{}{lang}

	normCat := NormalizeCategory(category)
	if normCat != "" && normCat != "All" {
		var placeholders []string
		for k, v := range categoryAliases {
			if v == normCat {
				placeholders = append(placeholders, "?")
				args = append(args, k)
			}
		}
		if len(placeholders) > 0 {
			where = append(where, fmt.Sprintf("LOWER(category) IN (%s)", strings.Join(placeholders, ",")))
		} else {
			where = append(where, "LOWER(category) = LOWER(?)")
			args = append(args, normCat)
		}
	}
	if strings.TrimSpace(search) != "" {
		q := "%" + strings.TrimSpace(search) + "%"
		where = append(where, "(title LIKE ? OR short_title LIKE ? OR issue_title LIKE ? OR key_symbol LIKE ? OR symbol LIKE ?)")
		args = append(args, q, q, q, q, q)
	}

	whereSQL := strings.Join(where, " AND ")
	var total int
	_ = s.DB.QueryRow(`SELECT COUNT(*) FROM catalog_cache WHERE `+whereSQL, args...).Scan(&total)

	qArgs := append(append([]interface{}{}, args...), limit, offset)
	rows, err := s.DB.Query(`
		SELECT id, catalog_pub_id, langwritten, meps_language_id, key_symbol, symbol,
		       issue_tag, year, pub_type_id, category, title, COALESCE(short_title,''),
		       COALESCE(issue_title,''), COALESCE(cover_title,''), cover_url, COALESCE(size_bytes,0),
		       COALESCE(cataloged_on,''), COALESCE(last_modified,'')
		FROM catalog_cache
		WHERE `+whereSQL+`
		ORDER BY year DESC, issue_tag DESC, title ASC
		LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return total, []CatalogEntry{}
	}
	defer rows.Close()

	return total, s.scanCatalogRows(rows)
}

// ==================== Downloaded Videos & Audio ====================

func (s *Store) RecordDownloadedVideo(v DownloadedVideo) error {
	if v.LangWritten == "" {
		v.LangWritten = "E"
	}
	_, err := s.DB.Exec(`
		INSERT INTO downloaded_videos (guid, title, quality, duration_formatted, thumbnail_url, local_path, filesize, langwritten)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(guid) DO UPDATE SET
			title = excluded.title,
			quality = excluded.quality,
			duration_formatted = excluded.duration_formatted,
			thumbnail_url = excluded.thumbnail_url,
			local_path = excluded.local_path,
			filesize = excluded.filesize,
			langwritten = excluded.langwritten,
			downloaded_at = CURRENT_TIMESTAMP`,
		v.GUID, v.Title, v.Quality, v.DurationFormatted, v.ThumbnailURL, v.LocalPath, v.Filesize, v.LangWritten,
	)
	return err
}

func (s *Store) GetDownloadedVideosMap() map[string]DownloadedVideo {
	out := map[string]DownloadedVideo{}
	rows, err := s.DB.Query(`
		SELECT guid, title, quality, COALESCE(duration_formatted,''), COALESCE(thumbnail_url,''),
		       local_path, COALESCE(filesize,0), COALESCE(langwritten,'E')
		FROM downloaded_videos ORDER BY downloaded_at DESC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var v DownloadedVideo
		if err := rows.Scan(&v.GUID, &v.Title, &v.Quality, &v.DurationFormatted, &v.ThumbnailURL, &v.LocalPath, &v.Filesize, &v.LangWritten); err != nil {
			continue
		}
		if fi, err := os.Stat(v.LocalPath); err != nil || fi.IsDir() {
			continue
		}
		if rel, err := filepath.Rel(s.LibraryRoot, v.LocalPath); err == nil {
			v.LocalURL = "/library-files/" + filepath.ToSlash(rel)
		}
		v.LangBadge = GetLangBadge(v.LangWritten)
		out[v.GUID] = v
	}
	return out
}

func (s *Store) DeleteDownloadedVideo(guid string) bool {
	var lp string
	if err := s.DB.QueryRow(`SELECT local_path FROM downloaded_videos WHERE guid = ?`, guid).Scan(&lp); err != nil {
		return false
	}
	_, _ = s.DB.Exec(`DELETE FROM downloaded_videos WHERE guid = ?`, guid)
	cleanRoot := filepath.Clean(s.LibraryRoot) + string(os.PathSeparator)
	cleanTarget := filepath.Clean(lp)
	if strings.HasPrefix(cleanTarget, cleanRoot) {
		_ = os.Remove(cleanTarget)
	}
	return true
}

func (s *Store) RecordDownloadedAudio(a DownloadedAudio) error {
	if a.LangWritten == "" {
		a.LangWritten = "E"
	}
	_, err := s.DB.Exec(`
		INSERT INTO downloaded_audio (guid, title, album_title, duration_formatted, thumbnail_url, local_path, filesize, langwritten)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(guid) DO UPDATE SET
			title = excluded.title,
			album_title = excluded.album_title,
			duration_formatted = excluded.duration_formatted,
			thumbnail_url = excluded.thumbnail_url,
			local_path = excluded.local_path,
			filesize = excluded.filesize,
			langwritten = excluded.langwritten,
			downloaded_at = CURRENT_TIMESTAMP`,
		a.GUID, a.Title, a.AlbumTitle, a.DurationFormatted, a.ThumbnailURL, a.LocalPath, a.Filesize, a.LangWritten,
	)
	return err
}

func (s *Store) GetDownloadedAudioMap() map[string]DownloadedAudio {
	out := map[string]DownloadedAudio{}
	rows, err := s.DB.Query(`
		SELECT guid, title, COALESCE(album_title,''), COALESCE(duration_formatted,''),
		       COALESCE(thumbnail_url,''), local_path, COALESCE(filesize,0), COALESCE(langwritten,'E')
		FROM downloaded_audio ORDER BY downloaded_at DESC`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a DownloadedAudio
		if err := rows.Scan(&a.GUID, &a.Title, &a.AlbumTitle, &a.DurationFormatted, &a.ThumbnailURL, &a.LocalPath, &a.Filesize, &a.LangWritten); err != nil {
			continue
		}
		if fi, err := os.Stat(a.LocalPath); err != nil || fi.IsDir() {
			continue
		}
		if rel, err := filepath.Rel(s.LibraryRoot, a.LocalPath); err == nil {
			a.LocalURL = "/library-files/" + filepath.ToSlash(rel)
		}
		a.LangBadge = GetLangBadge(a.LangWritten)
		out[a.GUID] = a
	}
	return out
}

func (s *Store) DeleteDownloadedAudio(guid string) bool {
	var lp string
	if err := s.DB.QueryRow(`SELECT local_path FROM downloaded_audio WHERE guid = ?`, guid).Scan(&lp); err != nil {
		return false
	}
	_, _ = s.DB.Exec(`DELETE FROM downloaded_audio WHERE guid = ?`, guid)
	cleanRoot := filepath.Clean(s.LibraryRoot) + string(os.PathSeparator)
	cleanTarget := filepath.Clean(lp)
	if strings.HasPrefix(cleanTarget, cleanRoot) {
		_ = os.Remove(cleanTarget)
	}
	return true
}

func (s *Store) QueryLatestCatalog(lang string, limit int) []CatalogEntry {
	rows, err := s.DB.Query(`
		SELECT id, catalog_pub_id, langwritten, meps_language_id, key_symbol, symbol,
		       issue_tag, year, pub_type_id, category, title, COALESCE(short_title,''),
		       COALESCE(issue_title,''), COALESCE(cover_title,''), cover_url, COALESCE(size_bytes,0),
		       COALESCE(cataloged_on,''), COALESCE(last_modified,'')
		FROM catalog_cache
		WHERE langwritten = ? AND pub_type_id IN (2, 4, 13, 14, 30)
		ORDER BY CASE WHEN cataloged_on != '' THEN cataloged_on ELSE last_modified END DESC,
		         year DESC, issue_tag DESC
		LIMIT ?`, lang, limit)
	if err != nil {
		return []CatalogEntry{}
	}
	defer rows.Close()
	return s.scanCatalogRows(rows)
}

func (s *Store) scanCatalogRows(rows *sql.Rows) []CatalogEntry {
	out := []CatalogEntry{}
	for rows.Next() {
		var c CatalogEntry
		var coverURL sql.NullString
		if err := rows.Scan(
			&c.ID, &c.CatalogPubID, &c.LangWritten, &c.MepsLangID, &c.KeySymbol, &c.Symbol,
			&c.IssueTag, &c.Year, &c.PubTypeID, &c.Category, &c.Title, &c.ShortTitle,
			&c.IssueTitle, &c.CoverTitle, &coverURL, &c.SizeBytes,
			&c.CatalogedOn, &c.LastModified,
		); err == nil {
			if coverURL.Valid && coverURL.String != "" {
				u := coverURL.String
				c.CoverURL = &u
			}
			out = append(out, c)
		}
	}
	return out
}

// ==================== Study Answers ====================

func (s *Store) GetStudyAnswers(pubID, docID int) map[string]string {
	out := map[string]string{}
	rows, err := s.DB.Query(`SELECT field_id, answer_text FROM study_answers WHERE publication_id = ? AND document_id = ?`, pubID, docID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err == nil {
			out[k] = v
		}
	}
	return out
}

func (s *Store) UpsertStudyAnswer(pubID, docID int, fieldID, text string) error {
	_, err := s.DB.Exec(`
		INSERT INTO study_answers (publication_id, document_id, field_id, answer_text)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(publication_id, document_id, field_id) DO UPDATE SET
			answer_text = excluded.answer_text,
			updated_at = CURRENT_TIMESTAMP`,
		pubID, docID, fieldID, text,
	)
	return err
}

// ==================== Highlights & Tags ====================

func normalizeTags(raw []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range raw {
		v := strings.ToLower(strings.TrimLeft(strings.TrimSpace(t), "#"))
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func parseTagsJSON(raw string) []string {
	var arr []string
	if err := json.Unmarshal([]byte(raw), &arr); err == nil {
		return normalizeTags(arr)
	}
	return []string{}
}

func (s *Store) ListHighlights(targetType string, pubID, docID, bookNum, chNum *int, tag, search string, savedOnly bool) []Highlight {
	var where []string
	var args []interface{}
	if targetType != "" {
		where = append(where, "target_type = ?")
		args = append(args, targetType)
	}
	if pubID != nil {
		where = append(where, "publication_id = ?")
		args = append(args, *pubID)
	}
	if docID != nil {
		where = append(where, "document_id = ?")
		args = append(args, *docID)
	}
	if bookNum != nil {
		where = append(where, "book_num = ?")
		args = append(args, *bookNum)
	}
	if chNum != nil {
		where = append(where, "chapter_num = ?")
		args = append(args, *chNum)
	}
	if savedOnly {
		where = append(where, "saved_to_study = 1")
	}
	if strings.TrimSpace(search) != "" {
		q := "%" + strings.TrimSpace(search) + "%"
		where = append(where, "(selected_text LIKE ? OR note LIKE ? OR source_title LIKE ? OR tags LIKE ?)")
		args = append(args, q, q, q, q)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = "WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.DB.Query(`
		SELECT id, target_type, publication_id, document_id, book_num, chapter_num,
		       COALESCE(paragraph_id,''), selected_text, color, COALESCE(note,''),
		       COALESCE(tags,'[]'), COALESCE(saved_to_study,1), COALESCE(source_title,''),
		       COALESCE(created_at,''), COALESCE(updated_at,'')
		FROM highlights `+whereSQL+` ORDER BY updated_at DESC, created_at DESC`, args...)
	if err != nil {
		return []Highlight{}
	}
	defer rows.Close()

	normTag := strings.ToLower(strings.TrimLeft(strings.TrimSpace(tag), "#"))
	out := []Highlight{}
	for rows.Next() {
		var h Highlight
		var pID, dID, bNum, cNum sql.NullInt64
		var tagsRaw string
		var savedInt int
		if err := rows.Scan(
			&h.ID, &h.TargetType, &pID, &dID, &bNum, &cNum,
			&h.ParagraphID, &h.SelectedText, &h.Color, &h.Note,
			&tagsRaw, &savedInt, &h.SourceTitle, &h.CreatedAt, &h.UpdatedAt,
		); err != nil {
			continue
		}
		h.PublicationID = nullInt(pID)
		h.DocumentID = nullInt(dID)
		h.BookNum = nullInt(bNum)
		h.ChapterNum = nullInt(cNum)
		h.Tags = parseTagsJSON(tagsRaw)
		h.SavedToStudy = savedInt != 0
		if normTag != "" {
			found := false
			for _, tg := range h.Tags {
				if tg == normTag {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		out = append(out, h)
	}
	return out
}

func (s *Store) ListAllTags() []TagCount {
	counts := map[string]int{}
	rows, err := s.DB.Query(`SELECT COALESCE(tags, '[]') FROM highlights`)
	if err != nil {
		return []TagCount{}
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err == nil {
			for _, tg := range parseTagsJSON(raw) {
				counts[tg]++
			}
		}
	}
	out := make([]TagCount, 0, len(counts))
	for k, v := range counts {
		out = append(out, TagCount{Tag: k, Count: v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Tag < out[j].Tag
	})
	return out
}

func (s *Store) AddHighlight(h Highlight) (*Highlight, error) {
	if h.TargetType == "" {
		h.TargetType = "document"
	}
	if h.Color == "" {
		h.Color = "yellow"
	}
	tagsJSON, _ := json.Marshal(normalizeTags(h.Tags))
	res, err := s.DB.Exec(`
		INSERT INTO highlights (
			target_type, publication_id, document_id, book_num, chapter_num,
			paragraph_id, selected_text, color, note, tags, saved_to_study, source_title
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		h.TargetType, h.PublicationID, h.DocumentID, h.BookNum, h.ChapterNum,
		h.ParagraphID, h.SelectedText, h.Color, h.Note, string(tagsJSON), boolToInt(h.SavedToStudy), h.SourceTitle,
	)
	if err != nil {
		return nil, err
	}
	lastID, _ := res.LastInsertId()
	items := s.ListHighlights("", nil, nil, nil, nil, "", "", false)
	for i := range items {
		if items[i].ID == int(lastID) {
			return &items[i], nil
		}
	}
	h.ID = int(lastID)
	h.Tags = normalizeTags(h.Tags)
	return &h, nil
}

func (s *Store) UpdateHighlight(id int, color, note *string, tags *[]string, saved *bool) (*Highlight, error) {
	var curColor, curNote, curTags string
	var curSaved int
	if err := s.DB.QueryRow(`SELECT color, COALESCE(note,''), COALESCE(tags,'[]'), COALESCE(saved_to_study,1) FROM highlights WHERE id = ?`, id).
		Scan(&curColor, &curNote, &curTags, &curSaved); err != nil {
		return nil, err
	}
	if color != nil {
		curColor = *color
	}
	if note != nil {
		curNote = *note
	}
	if tags != nil {
		b, _ := json.Marshal(normalizeTags(*tags))
		curTags = string(b)
	}
	if saved != nil {
		curSaved = boolToInt(*saved)
	}
	if _, err := s.DB.Exec(
		`UPDATE highlights SET color = ?, note = ?, tags = ?, saved_to_study = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`,
		curColor, curNote, curTags, curSaved, id,
	); err != nil {
		return nil, err
	}
	for _, item := range s.ListHighlights("", nil, nil, nil, nil, "", "", false) {
		if item.ID == id {
			it := item
			return &it, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (s *Store) DeleteHighlight(id int) bool {
	res, err := s.DB.Exec(`DELETE FROM highlights WHERE id = ?`, id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n > 0
}

// ==================== Personal Study Playlists ====================

func (s *Store) ListPlaylists() []Playlist {
	rows, err := s.DB.Query(`
		SELECT p.id, p.title, COALESCE(p.description,''), p.created_at, p.updated_at,
		       COUNT(pi.id) AS item_count,
		       COALESCE((SELECT CASE WHEN thumbnail_url != '' THEN thumbnail_url WHEN item_type = 'image' THEN src ELSE '' END
		                 FROM playlist_items WHERE playlist_id = p.id ORDER BY position ASC, id ASC LIMIT 1), '') AS cover_url
		FROM playlists p
		LEFT JOIN playlist_items pi ON pi.playlist_id = p.id
		GROUP BY p.id
		ORDER BY p.updated_at DESC, p.id DESC`)
	if err != nil {
		return []Playlist{}
	}
	defer rows.Close()
	out := []Playlist{}
	for rows.Next() {
		var pl Playlist
		if err := rows.Scan(&pl.ID, &pl.Title, &pl.Description, &pl.CreatedAt, &pl.UpdatedAt, &pl.ItemCount, &pl.CoverURL); err == nil {
			out = append(out, pl)
		}
	}
	return out
}

func (s *Store) GetPlaylist(id int) (*Playlist, error) {
	var pl Playlist
	err := s.DB.QueryRow(
		`SELECT id, title, COALESCE(description,''), created_at, updated_at FROM playlists WHERE id = ?`, id,
	).Scan(&pl.ID, &pl.Title, &pl.Description, &pl.CreatedAt, &pl.UpdatedAt)
	if err != nil {
		return nil, err
	}
	pl.Items = s.ListPlaylistItems(id)
	pl.ItemCount = len(pl.Items)
	for _, it := range pl.Items {
		if it.ThumbnailURL != "" {
			pl.CoverURL = it.ThumbnailURL
			break
		}
		if it.ItemType == "image" && it.Src != "" {
			pl.CoverURL = it.Src
			break
		}
	}
	return &pl, nil
}

func (s *Store) CreatePlaylist(title, description string) (*Playlist, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		cleanTitle = "Untitled Playlist"
	}
	res, err := s.DB.Exec(`INSERT INTO playlists (title, description) VALUES (?, ?)`, cleanTitle, strings.TrimSpace(description))
	if err != nil {
		return nil, err
	}
	id64, _ := res.LastInsertId()
	return s.GetPlaylist(int(id64))
}

func (s *Store) UpdatePlaylist(id int, title, description *string) (*Playlist, error) {
	pl, err := s.GetPlaylist(id)
	if err != nil {
		return nil, err
	}
	t := pl.Title
	d := pl.Description
	if title != nil && strings.TrimSpace(*title) != "" {
		t = strings.TrimSpace(*title)
	}
	if description != nil {
		d = strings.TrimSpace(*description)
	}
	if _, err := s.DB.Exec(`UPDATE playlists SET title = ?, description = ?, updated_at = CURRENT_TIMESTAMP WHERE id = ?`, t, d, id); err != nil {
		return nil, err
	}
	return s.GetPlaylist(id)
}

func (s *Store) DeletePlaylist(id int) bool {
	items := s.ListPlaylistItems(id)
	res, err := s.DB.Exec(`DELETE FROM playlists WHERE id = ?`, id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false
	}
	// Clean up any local files uploaded specifically into library/playlists/
	playlistsRoot := filepath.Clean(filepath.Join(s.LibraryRoot, "playlists")) + string(os.PathSeparator)
	for _, it := range items {
		if it.LocalPath != "" {
			cleanTarget := filepath.Clean(it.LocalPath)
			if strings.HasPrefix(cleanTarget, playlistsRoot) {
				_ = os.Remove(cleanTarget)
			}
		}
	}
	return true
}

func (s *Store) ListPlaylistItems(playlistID int) []PlaylistItem {
	rows, err := s.DB.Query(`
		SELECT id, playlist_id, position, item_type, title, COALESCE(subtitle,''), src,
		       COALESCE(local_path,''), COALESCE(thumbnail_url,''), COALESCE(subtitles_url,''),
		       COALESCE(duration_formatted,''), COALESCE(song_number,0), COALESCE(song_format,''),
		       COALESCE(end_action,'yeartext'), created_at
		FROM playlist_items
		WHERE playlist_id = ?
		ORDER BY position ASC, id ASC`, playlistID)
	if err != nil {
		return []PlaylistItem{}
	}
	defer rows.Close()
	out := []PlaylistItem{}
	for rows.Next() {
		var it PlaylistItem
		if err := rows.Scan(
			&it.ID, &it.PlaylistID, &it.Position, &it.ItemType, &it.Title, &it.Subtitle, &it.Src,
			&it.LocalPath, &it.ThumbnailURL, &it.SubtitlesURL,
			&it.DurationFormatted, &it.SongNumber, &it.SongFormat,
			&it.EndAction, &it.CreatedAt,
		); err == nil {
			out = append(out, it)
		}
	}
	return out
}

func (s *Store) AddPlaylistItem(item PlaylistItem) (*PlaylistItem, error) {
	if item.PlaylistID <= 0 || strings.TrimSpace(item.Src) == "" {
		return nil, errors.New("playlist_id and src are required")
	}
	var maxPos int
	_ = s.DB.QueryRow(`SELECT COALESCE(MAX(position), -1) FROM playlist_items WHERE playlist_id = ?`, item.PlaylistID).Scan(&maxPos)
	pos := maxPos + 1
	endAct := strings.TrimSpace(item.EndAction)
	if endAct != "next" && endAct != "pause" {
		endAct = "yeartext"
	}
	if strings.TrimSpace(item.Title) == "" {
		item.Title = "Media Item"
	}
	if strings.TrimSpace(item.ItemType) == "" {
		item.ItemType = "video"
	}
	res, err := s.DB.Exec(`
		INSERT INTO playlist_items (
			playlist_id, position, item_type, title, subtitle, src, local_path,
			thumbnail_url, subtitles_url, duration_formatted, song_number, song_format, end_action
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.PlaylistID, pos, item.ItemType, strings.TrimSpace(item.Title), strings.TrimSpace(item.Subtitle),
		item.Src, item.LocalPath, item.ThumbnailURL, item.SubtitlesURL, item.DurationFormatted,
		item.SongNumber, item.SongFormat, endAct,
	)
	if err != nil {
		return nil, err
	}
	_, _ = s.DB.Exec(`UPDATE playlists SET updated_at = CURRENT_TIMESTAMP WHERE id = ?`, item.PlaylistID)
	id64, _ := res.LastInsertId()
	for _, it := range s.ListPlaylistItems(item.PlaylistID) {
		if it.ID == int(id64) {
			found := it
			return &found, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (s *Store) ReorderPlaylistItems(playlistID int, itemIDs []int) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	for pos, id := range itemIDs {
		if _, err = tx.Exec(`UPDATE playlist_items SET position = ? WHERE id = ? AND playlist_id = ?`, pos, id, playlistID); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`UPDATE playlists SET updated_at = CURRENT_TIMESTAMP WHERE id = ?`, playlistID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeletePlaylistItem(playlistID, itemID int) bool {
	var localPath string
	_ = s.DB.QueryRow(`SELECT COALESCE(local_path,'') FROM playlist_items WHERE id = ? AND playlist_id = ?`, itemID, playlistID).Scan(&localPath)
	res, err := s.DB.Exec(`DELETE FROM playlist_items WHERE id = ? AND playlist_id = ?`, itemID, playlistID)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return false
	}
	_, _ = s.DB.Exec(`UPDATE playlists SET updated_at = CURRENT_TIMESTAMP WHERE id = ?`, playlistID)
	if localPath != "" {
		playlistsRoot := filepath.Clean(filepath.Join(s.LibraryRoot, "playlists")) + string(os.PathSeparator)
		cleanTarget := filepath.Clean(localPath)
		if strings.HasPrefix(cleanTarget, playlistsRoot) {
			_ = os.Remove(cleanTarget)
		}
	}
	return true
}

// ==================== Helpers ====================

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func containsStrFold(list []string, target string) bool {
	for _, s := range list {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullInt(n sql.NullInt64) *int {
	if !n.Valid {
		return nil
	}
	v := int(n.Int64)
	return &v
}
