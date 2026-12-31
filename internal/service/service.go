// Package service implements the full domain orchestration for JW Reader in pure Go:
// 1. Streaming Catalog v4 sync (`catalog.db.gz`) + single-transaction `catalog_cache` update
// 2. Auto-downloading Daily Text (`es{YY}`) & Weekly Meetings (`mwb`, `w`, `sjj`, `lmd`, `th`)
// 3. Mediator v1 Video & Audio trees (with TTL cache, `VOXDramas`, `VOXDramaticBibleReading`)
// 4. Atomic `.part` downloads for `.jwpub`, `.mp4`, and `.mp3` with progress & context cancellation
// 5. Multilingual Study Bible (`nwtsty`) + 3-block Research Guide (`rsg`) & universal `jwpub://` resolver
package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"jw-reader/internal/db"
	"jw-reader/internal/downloader"
	"jw-reader/internal/jwpub"
	"jw-reader/internal/paths"

	_ "modernc.org/sqlite"
)

var (
	safeFileRe  = regexp.MustCompile(`[^A-Za-z0-9._-]+`)
	bibleHrefRe = regexp.MustCompile(`(?i)^(?:jwpub://)?b/([^/]+)/(\d+):(\d+)(?::(\d+))?(?:-(\d+):(\d+)(?::(\d+))?)?`)
	pubHrefRe   = regexp.MustCompile(`(?i)^(?:jwpub://)?p/([^:/]+):(\d+)(?::(\d+))?(?:/(\d+)(?::\d+)?(?:-(\d+)(?::\d+)?)?)?`)
)

var catalogTypeToCategory = map[int]string{
	1: "Bibles", 2: "Books", 4: "Brochures", 6: "Reference",
	7: "Workbooks", 10: "Brochures", 13: "Magazines", 14: "Magazines",
	17: "Guidelines", 22: "Reference", 30: "Workbooks", 31: "Brochures",
}

var monthsByUI = map[string][13]string{
	"en": {"", "January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
	"ru": {"", "января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"},
	"es": {"", "enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"},
	"de": {"", "Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"},
	"fr": {"", "janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"},
}

var weekdaysByUI = map[string][7]string{
	"en": {"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
	"ru": {"Воскресенье", "Понедельник", "Вторник", "Среда", "Четверг", "Пятница", "Суббота"},
	"es": {"Domingo", "Lunes", "Martes", "Miércoles", "Jueves", "Viernes", "Sábado"},
	"de": {"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"},
	"fr": {"Dimanche", "Lundi", "Mardi", "Mercredi", "Jeudi", "Vendredi", "Samedi"},
}

var bibleAbbrEN = map[int][2]string{
	1: {"Ge", "Genesis"}, 2: {"Ex", "Exodus"}, 3: {"Le", "Leviticus"}, 4: {"Nu", "Numbers"}, 5: {"De", "Deuteronomy"},
	6: {"Jos", "Joshua"}, 7: {"Jg", "Judges"}, 8: {"Ru", "Ruth"}, 9: {"1Sa", "1 Samuel"}, 10: {"2Sa", "2 Samuel"},
	11: {"1Ki", "1 Kings"}, 12: {"2Ki", "2 Kings"}, 13: {"1Ch", "1 Chronicles"}, 14: {"2Ch", "2 Chronicles"}, 15: {"Ezr", "Ezra"},
	16: {"Ne", "Nehemiah"}, 17: {"Es", "Esther"}, 18: {"Job", "Job"}, 19: {"Ps", "Psalms"}, 20: {"Pr", "Proverbs"},
	21: {"Ec", "Ecclesiastes"}, 22: {"Ca", "Song of Solomon"}, 23: {"Isa", "Isaiah"}, 24: {"Jer", "Jeremiah"},
	25: {"La", "Lamentations"}, 26: {"Eze", "Ezekiel"}, 27: {"Da", "Daniel"}, 28: {"Ho", "Hosea"}, 29: {"Joe", "Joel"},
	30: {"Am", "Amos"}, 31: {"Ob", "Obadiah"}, 32: {"Jon", "Jonah"}, 33: {"Mic", "Micah"}, 34: {"Na", "Nahum"},
	35: {"Hab", "Habakkuk"}, 36: {"Zep", "Zephaniah"}, 37: {"Hag", "Haggai"}, 38: {"Zec", "Zechariah"}, 39: {"Mal", "Malachi"},
	40: {"Mt", "Matthew"}, 41: {"Mr", "Mark"}, 42: {"Lu", "Luke"}, 43: {"Joh", "John"}, 44: {"Ac", "Acts"},
	45: {"Ro", "Romans"}, 46: {"1Co", "1 Corinthians"}, 47: {"2Co", "2 Corinthians"}, 48: {"Ga", "Galatians"}, 49: {"Eph", "Ephesians"},
	50: {"Php", "Philippians"}, 51: {"Col", "Colossians"}, 52: {"1Th", "1 Thessalonians"}, 53: {"2Th", "2 Thessalonians"},
	54: {"1Ti", "1 Timothy"}, 55: {"2Ti", "2 Timothy"}, 56: {"Tit", "Titus"}, 57: {"Phm", "Philemon"}, 58: {"Heb", "Hebrews"},
	59: {"Jas", "James"}, 60: {"1Pe", "1 Peter"}, 61: {"2Pe", "2 Peter"}, 62: {"1Jo", "1 John"}, 63: {"2Jo", "2 John"},
	64: {"3Jo", "3 John"}, 65: {"Jude", "Jude"}, 66: {"Re", "Revelation"},
}

var bibleAbbrRU = map[int][2]string{
	1: {"Быт", "Бытие"}, 2: {"Исх", "Исход"}, 3: {"Лев", "Левит"}, 4: {"Чис", "Числа"}, 5: {"Вт", "Второзаконие"},
	6: {"ИсН", "Иисус Навин"}, 7: {"Сд", "Судьи"}, 8: {"Рф", "Руфь"}, 9: {"1См", "1 Самуила"}, 10: {"2См", "2 Самуила"},
	11: {"1Цр", "1 Царей"}, 12: {"2Цр", "2 Царей"}, 13: {"1Лт", "1 Летопись"}, 14: {"2Лт", "2 Летопись"}, 15: {"Езд", "Ездра"},
	16: {"Не", "Неемия"}, 17: {"Эсф", "Эсфирь"}, 18: {"Иов", "Иов"}, 19: {"Пс", "Псалмы"}, 20: {"Пр", "Притчи"},
	21: {"Эк", "Экклезиаст"}, 22: {"Псн", "Песнь Соломона"}, 23: {"Ис", "Исаия"}, 24: {"Иер", "Иеремия"},
	25: {"Плч", "Плач Иеремии"}, 26: {"Иез", "Иезекииль"}, 27: {"Дан", "Даниил"}, 28: {"Ос", "Осия"}, 29: {"Ил", "Иоиль"},
	30: {"Ам", "Амос"}, 31: {"Авд", "Авдий"}, 32: {"Ион", "Иона"}, 33: {"Мих", "Михей"}, 34: {"На", "Наум"},
	35: {"Авв", "Аввакум"}, 36: {"Соф", "Софония"}, 37: {"Агг", "Аггей"}, 38: {"Зх", "Захария"}, 39: {"Мл", "Малахия"},
	40: {"Мф", "Матфея"}, 41: {"Мк", "Марка"}, 42: {"Лк", "Луки"}, 43: {"Ин", "Иоанна"}, 44: {"Деян", "Деяния"},
	45: {"Рим", "Римлянам"}, 46: {"1Кр", "1 Коринфянам"}, 47: {"2Кр", "2 Коринфянам"}, 48: {"Гл", "Галатам"}, 49: {"Эф", "Эфесянам"},
	50: {"Флп", "Филиппийцам"}, 51: {"Кл", "Колоссянам"}, 52: {"1Фс", "1 Фессалоникийцам"}, 53: {"2Фс", "2 Фессалоникийцам"},
	54: {"1Тм", "1 Тимофею"}, 55: {"2Тм", "2 Тимофею"}, 56: {"Тит", "Титу"}, 57: {"Фм", "Филимону"}, 58: {"Евр", "Евреям"},
	59: {"Иак", "Иакова"}, 60: {"1Пт", "1 Петра"}, 61: {"2Пт", "2 Петра"}, 62: {"1Ин", "1 Иоанна"}, 63: {"2Ин", "2 Иоанна"},
	64: {"3Ин", "3 Иоанна"}, 65: {"Иуд", "Иуды"}, 66: {"Отк", "Откровение"},
}

type cachedMediator struct {
	at  time.Time
	cat *downloader.MediatorCategory
}

type PubAudioTrack struct {
	GUID       string  `json:"guid"`
	Title      string  `json:"title"`
	Track      *int    `json:"track"`
	DocID      *int    `json:"docid"`
	Duration   float64 `json:"duration"`
	Filesize   int64   `json:"filesize"`
	URL        string  `json:"url"`
	Downloaded bool    `json:"downloaded"`
	LocalURL   string  `json:"local_url,omitempty"`
}

type cachedAudio struct {
	at     time.Time
	tracks []PubAudioTrack
}

// SongItem describes a single song from "Sing Out Joyfully" in video/instrumental/vocal format.
type SongItem struct {
	SongNumber        int                       `json:"song_number"`
	GUID              string                    `json:"guid"`
	Title             string                    `json:"title"`
	Format            string                    `json:"format"` // "video" | "instrumental" | "vocal"
	MediaType         string                    `json:"media_type"` // "video" | "audio"
	Duration          float64                   `json:"duration"`
	DurationFormatted string                    `json:"duration_formatted"`
	ThumbnailURL      string                    `json:"thumbnail_url,omitempty"`
	ThumbnailProxyURL string                    `json:"thumbnail_proxy_url,omitempty"`
	SubtitlesURL      string                    `json:"subtitles_url,omitempty"`
	SubtitlesProxyURL string                    `json:"subtitles_proxy_url,omitempty"`
	Files             []downloader.MediatorFile `json:"files"`
	Downloaded        bool                      `json:"downloaded"`
	LocalURL          string                    `json:"local_url,omitempty"`
	DownloadedQuality string                    `json:"downloaded_quality,omitempty"`
}

type cachedSongs struct {
	at    time.Time
	songs []SongItem
}

// MeetingMediaItem represents a resolved video/song/audio item belonging to an article/meeting.
type MeetingMediaItem struct {
	GUID              string                    `json:"guid"`
	Title             string                    `json:"title"`
	MediaType         string                    `json:"media_type"` // "video" | "audio"
	IsSong            bool                      `json:"is_song"`
	SongNumber        int                       `json:"song_number,omitempty"`
	KeySymbol         string                    `json:"key_symbol,omitempty"`
	Track             int                       `json:"track,omitempty"`
	Duration          float64                   `json:"duration"`
	DurationFormatted string                    `json:"duration_formatted"`
	ThumbnailURL      string                    `json:"thumbnail_url,omitempty"`
	ThumbnailProxyURL string                    `json:"thumbnail_proxy_url,omitempty"`
	SubtitlesURL      string                    `json:"subtitles_url,omitempty"`
	SubtitlesProxyURL string                    `json:"subtitles_proxy_url,omitempty"`
	Files             []downloader.MediatorFile `json:"files"`
	Downloaded        bool                      `json:"downloaded"`
	LocalURL          string                    `json:"local_url,omitempty"`
	DownloadedQuality string                    `json:"downloaded_quality,omitempty"`
	Error             string                    `json:"error,omitempty"`
}

// YeartextInfo holds the active Yeartext for the projector idle screen.
type YeartextInfo struct {
	Year        int    `json:"year"`
	LangWritten string `json:"langwritten"`
	Text        string `json:"text"`
	Citation    string `json:"citation"`
	FontSize    int    `json:"font_size"`
	IsCustom    bool   `json:"is_custom"`
	Source      string `json:"source"`
}

// Service coordinates Store, Downloader, JWPUB parser, and TTL caches.
type Service struct {
	Store    *db.Store
	Paths    paths.AppPaths
	Progress *downloader.ProgressTracker

	cacheMu           sync.RWMutex
	mediatorCache     map[string]cachedMediator
	pubAudioCache     map[string]cachedAudio
	songsCache        map[string]cachedSongs
	catalogDocIndexed bool
}

// New constructs a Service backed by Store and AppPaths.
func New(store *db.Store, appPaths paths.AppPaths) *Service {
	return &Service{
		Store:         store,
		Paths:         appPaths,
		Progress:      downloader.NewProgressTracker(),
		mediatorCache: map[string]cachedMediator{},
		pubAudioCache: map[string]cachedAudio{},
		songsCache:    map[string]cachedSongs{},
	}
}

// ClearCaches invalidates in-memory media/audio caches (e.g. after changing language or proxy).
func (s *Service) ClearCaches() {
	s.cacheMu.Lock()
	s.mediatorCache = map[string]cachedMediator{}
	s.pubAudioCache = map[string]cachedAudio{}
	s.songsCache = map[string]cachedSongs{}
	s.cacheMu.Unlock()
}

func (s *Service) makeDownloader() (*downloader.Client, error) {
	return downloader.NewClient(s.Paths.DownloadsDir, s.Store.GetProxyURL(), 45*time.Second)
}

func proxiedThumbStr(raw string) string {
	if raw == "" {
		return ""
	}
	return "/api/media/thumb?url=" + url.QueryEscape(raw)
}

func proxiedSubtitlesStr(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	return "/api/media/subtitles?url=" + url.QueryEscape(strings.TrimSpace(raw))
}

func localSidecarVTTURL(dataDir, localMP4Path string) string {
	if localMP4Path == "" {
		return ""
	}
	ext := filepath.Ext(localMP4Path)
	vttPath := strings.TrimSuffix(localMP4Path, ext) + ".vtt"
	if fi, err := os.Stat(vttPath); err == nil && fi.Size() > 0 {
		if rel, rerr := filepath.Rel(dataDir, vttPath); rerr == nil {
			return "/library-files/" + filepath.ToSlash(rel)
		}
	}
	return ""
}

func proxiedThumbPtr(raw *string) *string {
	if raw == nil || *raw == "" {
		return nil
	}
	v := proxiedThumbStr(*raw)
	return &v
}

func formatDateLocalized(d time.Time, uiLang string) string {
	lang := uiLang
	if _, ok := monthsByUI[lang]; !ok {
		lang = "en"
	}
	wd := weekdaysByUI[lang][d.Weekday()]
	mo := monthsByUI[lang][d.Month()]
	switch lang {
	case "en":
		return fmt.Sprintf("%s, %s %d, %d", wd, mo, d.Day(), d.Year())
	case "es":
		return fmt.Sprintf("%s, %d de %s de %d", wd, d.Day(), mo, d.Year())
	default:
		return fmt.Sprintf("%s, %d %s %d", wd, d.Day(), mo, d.Year())
	}
}

func formatWeekRangeLocalized(mon, sun time.Time, uiLang string) string {
	lang := uiLang
	if _, ok := monthsByUI[lang]; !ok {
		lang = "en"
	}
	m1 := monthsByUI[lang][mon.Month()]
	m2 := monthsByUI[lang][sun.Month()]
	if lang == "en" {
		if mon.Month() == sun.Month() {
			return fmt.Sprintf("%s %d–%d, %d", m1, mon.Day(), sun.Day(), sun.Year())
		}
		if mon.Year() == sun.Year() {
			return fmt.Sprintf("%s %d – %s %d, %d", m1, mon.Day(), m2, sun.Day(), sun.Year())
		}
		return fmt.Sprintf("%s %d, %d – %s %d, %d", m1, mon.Day(), mon.Year(), m2, sun.Day(), sun.Year())
	}
	if mon.Month() == sun.Month() {
		return fmt.Sprintf("%d–%d %s %d", mon.Day(), sun.Day(), m2, sun.Year())
	}
	if mon.Year() == sun.Year() {
		return fmt.Sprintf("%d %s — %d %s %d", mon.Day(), m1, sun.Day(), m2, sun.Year())
	}
	return fmt.Sprintf("%d %s %d — %d %s %d", mon.Day(), m1, mon.Year(), sun.Day(), m2, sun.Year())
}

// ==================== 1. Publication Download & Import ====================

func (s *Service) DownloadAndImportPublication(ctx context.Context, pub, issue, lang string) (*db.Publication, error) {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	apiPub := strings.TrimSpace(pub)
	if strings.EqualFold(apiPub, "rsg19") {
		apiPub = "rsg"
	}

	dl, err := s.makeDownloader()
	if err != nil {
		return nil, err
	}
	_, items, err := dl.GetAvailableFiles(ctx, downloader.MediaLinksQuery{
		Pub:         apiPub,
		LangWritten: lang,
		Issue:       issue,
		FileFormat:  "JWPUB",
	})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("JWPUB not found in API for pub=%s, issue=%s, lang=%s", apiPub, issue, lang)
	}

	dlID := fmt.Sprintf("pub:%s:%s:%s", apiPub, issue, lang)
	s.Progress.Start(dlID, items[0].Title)
	savedPath, err := dl.DownloadFile(ctx, items[0].URL, "", func(done, total int64) {
		s.Progress.Update(dlID, done, total)
	})
	s.Progress.Finish(dlID, err)
	if err != nil {
		return nil, err
	}
	return s.Store.ImportJwpub(savedPath)
}

func (s *Service) DownloadStudyBibleBundle(ctx context.Context, lang string) (map[string]interface{}, error) {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	bible := s.Store.FindBiblePublication(lang)
	if bible == nil {
		var err error
		bible, err = s.DownloadAndImportPublication(ctx, "nwtsty", "", lang)
		if err != nil {
			return nil, err
		}
	}
	rsg := s.Store.FindResearchGuide(lang)
	var rsgErr interface{}
	if rsg == nil {
		var err error
		rsg, err = s.DownloadAndImportPublication(ctx, "rsg", "", lang)
		if err != nil {
			rsgErr = err.Error()
		}
	}
	return map[string]interface{}{
		"bible":          bible,
		"research_guide": rsg,
		"rsg_error":      rsgErr,
	}, nil
}

// ==================== 2. Streaming Catalog v4 Sync & Query ====================

type CatalogSyncInfo struct {
	LangWritten string `json:"langwritten"`
	Revision    string `json:"revision"`
	Count       int    `json:"count"`
	UpdatedAt   string `json:"updated_at"`
	FromCache   bool   `json:"from_cache"`
}

// SyncCatalog verifies the remote manifest, streams catalog.db.gz decompression without
// loading it into RAM, and updates catalog_cache for the active language in ONE transaction.
func (s *Service) SyncCatalog(ctx context.Context, force bool) (*CatalogSyncInfo, error) {
	lang := s.Store.GetLanguage()
	mepsLangID := s.Store.GetMepsLanguageID(lang)
	meta := s.Store.GetCatalogMeta()
	existingRev := meta["rev_"+lang]

	totalExisting, sample := s.Store.QueryCatalog(lang, "", "", 1, 0)
	hasDates := len(sample) > 0 && (sample[0].CatalogedOn != "" || sample[0].LastModified != "")
	if !force && existingRev != "" && totalExisting > 0 && hasDates {
		return &CatalogSyncInfo{
			LangWritten: lang,
			Revision:    existingRev,
			Count:       totalExisting,
			UpdatedAt:   meta["updated_"+lang],
			FromCache:   true,
		}, nil
	}

	localCatDB := filepath.Join(s.Paths.CacheDir, "catalog.db")
	localRevFile := filepath.Join(s.Paths.CacheDir, "catalog.rev")

	var revision, catalogDBPath string
	if !force {
		if fi, err := os.Stat(localCatDB); err == nil && fi.Size() > 0 {
			if rb, rerr := os.ReadFile(localRevFile); rerr == nil && strings.TrimSpace(string(rb)) != "" {
				revision = strings.TrimSpace(string(rb))
				catalogDBPath = localCatDB
			}
		}
	}

	if catalogDBPath == "" {
		dl, err := s.makeDownloader()
		if err != nil {
			return nil, err
		}
		dlID := "catalog:v4"
		s.Progress.Start(dlID, "JW Catalog v4 (catalog.db.gz)")
		rev, dbp, derr := dl.DownloadCatalogDB(ctx, s.Paths.CacheDir, "", func(done, total int64) {
			s.Progress.Update(dlID, done, total)
		})
		s.Progress.Finish(dlID, derr)
		if derr != nil {
			if fi, serr := os.Stat(localCatDB); serr == nil && fi.Size() > 0 {
				revision = "local"
				if rb, rerr := os.ReadFile(localRevFile); rerr == nil && strings.TrimSpace(string(rb)) != "" {
					revision = strings.TrimSpace(string(rb))
				}
				catalogDBPath = localCatDB
			} else {
				return nil, derr
			}
		} else {
			revision = rev
			catalogDBPath = dbp
		}
	}

	// Read slice for active mepsLangID from catalog.db
	catConn, err := sql.Open("sqlite", catalogDBPath)
	if err != nil {
		return nil, err
	}
	defer catConn.Close()

	// 1. Best cover image per PublicationId
	type scoredImg struct {
		score int
		url   string
	}
	bestImg := map[int]scoredImg{}
	if rows, err := catConn.Query(`
		SELECT pa.PublicationId, COALESCE(ia.Width,0), COALESCE(ia.Height,0), COALESCE(ia.NameFragment,'')
		FROM Publication p
		JOIN PublicationAsset pa ON pa.PublicationId = p.Id
		JOIN PublicationAssetImageMap m ON m.PublicationAssetId = pa.Id
		JOIN ImageAsset ia ON ia.Id = m.ImageAssetId
		WHERE p.MepsLanguageId = ?`, mepsLangID); err == nil {
		for rows.Next() {
			var pid, w, h int
			var frag string
			if err := rows.Scan(&pid, &w, &h, &frag); err != nil || frag == "" {
				continue
			}
			diff := w - h
			if diff < 0 {
				diff = -diff
			}
			score := 0
			if diff <= 40 {
				score += 10000
			}
			if w >= 240 && w <= 650 {
				score += 5000
			}
			if w > 1200 {
				score += 1200
			} else {
				score += w
			}
			if prev, ok := bestImg[pid]; !ok || score > prev.score {
				bestImg[pid] = scoredImg{
					score: score,
					url:   downloader.CatalogImageBaseURL + strings.TrimLeft(frag, "/"),
				}
			}
		}
		rows.Close()
	}

	// 2. DatedText ranges
	type dateRange struct{ start, end string }
	datedMap := map[int]dateRange{}
	if rows, err := catConn.Query(`
		SELECT dt.PublicationId, MIN(dt.Start), MAX(dt.End)
		FROM DatedText dt
		JOIN Publication p ON p.Id = dt.PublicationId
		WHERE p.MepsLanguageId = ?
		GROUP BY dt.PublicationId`, mepsLangID); err == nil {
		for rows.Next() {
			var pid int
			var ds, de sql.NullString
			if err := rows.Scan(&pid, &ds, &de); err == nil && ds.Valid && de.Valid {
				datedMap[pid] = dateRange{ds.String, de.String}
			}
		}
		rows.Close()
	}

	// 3. Publications rows
	rows, err := catConn.Query(`
		SELECT p.Id, COALESCE(p.PublicationTypeId,0), COALESCE(p.IssueTagNumber,0), COALESCE(p.Year,0),
		       COALESCE(p.Symbol,''), COALESCE(p.KeySymbol,''), COALESCE(p.Title,''),
		       COALESCE(p.ShortTitle,''), COALESCE(p.IssueTitle,''), COALESCE(p.CoverTitle,''),
		       COALESCE(pa.Size,0), COALESCE(pa.CatalogedOn,''), COALESCE(pa.LastModified,'')
		FROM Publication p
		LEFT JOIN PublicationAsset pa ON pa.PublicationId = p.Id
		WHERE p.MepsLanguageId = ?
		ORDER BY p.Year DESC, p.IssueTagNumber DESC`, mepsLangID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entries []db.CatalogEntry
	seen := map[int]bool{}
	for rows.Next() {
		var pid, ptype, issueTag, yr int
		var sym, keySym, title, shortT, issueT, coverT, catOn, lastMod string
		var sz int64
		if err := rows.Scan(&pid, &ptype, &issueTag, &yr, &sym, &keySym, &title, &shortT, &issueT, &coverT, &sz, &catOn, &lastMod); err != nil {
			continue
		}
		if seen[pid] {
			continue
		}
		seen[pid] = true

		catName := catalogTypeToCategory[ptype]
		if catName == "" {
			catName = "Books"
		}
		displayTitle := firstStr(issueT, shortT, title, keySym, "Untitled")
		displayShort := firstStr(shortT, title, displayTitle)
		ks := firstStr(keySym, sym)
		sVal := firstStr(sym, keySym)

		var covPtr *string
		if bi, ok := bestImg[pid]; ok && bi.url != "" {
			u := bi.url
			covPtr = &u
		}
		var dsPtr, dePtr *string
		if dr, ok := datedMap[pid]; ok {
			s1, s2 := dr.start, dr.end
			dsPtr, dePtr = &s1, &s2
		}

		entries = append(entries, db.CatalogEntry{
			CatalogPubID: pid,
			LangWritten:  lang,
			MepsLangID:   mepsLangID,
			KeySymbol:    ks,
			Symbol:       sVal,
			IssueTag:     issueTag,
			Year:         yr,
			PubTypeID:    ptype,
			Category:     catName,
			Title:        displayTitle,
			ShortTitle:   displayShort,
			IssueTitle:   issueT,
			CoverTitle:   coverT,
			CoverURL:     covPtr,
			SizeBytes:    sz,
			DatedStart:   dsPtr,
			DatedEnd:     dePtr,
			CatalogedOn:  catOn,
			LastModified: lastMod,
		})
	}

	count, err := s.Store.ReplaceCatalogEntries(lang, entries, revision)
	if err != nil {
		return nil, err
	}
	return &CatalogSyncInfo{
		LangWritten: lang,
		Revision:    revision,
		Count:       count,
		UpdatedAt:   s.Store.GetCatalogMeta()["updated_"+lang],
		FromCache:   false,
	}, nil
}

func (s *Service) enrichCatalog(items []db.CatalogEntry, lang string) []db.CatalogEntry {
	mepsID := s.Store.GetMepsLanguageID(lang)
	allPubs, _ := s.Store.ListPublications("")
	byKeyIssue := map[string]db.Publication{}
	bySym := map[string]db.Publication{}
	for _, lp := range allPubs {
		if lp.MepsLanguageIndex != mepsID && !strings.EqualFold(lp.Language, lang) {
			continue
		}
		iss := lp.IssueTag
		if iss == "" {
			iss = "0"
		}
		if len(iss) == 6 && isAllDigits(iss) {
			iss += "00"
		}
		byKeyIssue[strings.ToLower(lp.UndatedSymbol)+"|"+iss] = lp
		byKeyIssue[strings.ToLower(lp.Symbol)+"|"+iss] = lp
		if iss == "0" {
			bySym[strings.ToLower(lp.Symbol)] = lp
			bySym[strings.ToLower(lp.UndatedSymbol)] = lp
		}
	}

	for i := range items {
		items[i].Category = db.NormalizeCategory(items[i].Category)
		iss := strconv.Itoa(items[i].IssueTag)
		var matched *db.Publication
		if lp, ok := byKeyIssue[strings.ToLower(items[i].KeySymbol)+"|"+iss]; ok {
			matched = &lp
		} else if lp, ok := byKeyIssue[strings.ToLower(items[i].Symbol)+"|"+iss]; ok {
			matched = &lp
		} else if iss == "0" {
			if lp, ok := bySym[strings.ToLower(items[i].Symbol)]; ok {
				matched = &lp
			}
		}
		if matched != nil {
			items[i].Downloaded = true
			id := matched.ID
			items[i].LocalPubID = &id
			if matched.CoverURL != nil {
				items[i].CoverProxyURL = matched.CoverURL
				continue
			}
		}
		items[i].CoverProxyURL = proxiedThumbPtr(items[i].CoverURL)
	}
	return items
}

func (s *Service) ListCatalog(ctx context.Context, category, search string, limit, offset int) (map[string]interface{}, error) {
	lang := s.Store.GetLanguage()
	syncInfo, err := s.SyncCatalog(ctx, false)
	if err != nil {
		return nil, err
	}
	total, items := s.Store.QueryCatalog(lang, category, search, limit, offset)
	items = s.enrichCatalog(items, lang)
	return map[string]interface{}{
		"total":       total,
		"limit":       limit,
		"offset":      offset,
		"revision":    syncInfo.Revision,
		"langwritten": lang,
		"items":       items,
	}, nil
}

func (s *Service) LatestCatalog(ctx context.Context, limit int) (map[string]interface{}, error) {
	lang := s.Store.GetLanguage()
	syncInfo, err := s.SyncCatalog(ctx, false)
	if err != nil {
		return nil, err
	}
	items := s.enrichCatalog(s.Store.QueryLatestCatalog(lang, limit), lang)
	return map[string]interface{}{
		"langwritten": lang,
		"revision":    syncInfo.Revision,
		"count":       len(items),
		"items":       items,
	}, nil
}

// ==================== 3. Daily Text & Meetings ====================

func (s *Service) GetDailyText(ctx context.Context, dateStr string, autoDownload bool) (map[string]interface{}, error) {
	target := time.Now()
	if strings.TrimSpace(dateStr) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(dateStr))
		if err != nil {
			return nil, fmt.Errorf("invalid date format: %w", err)
		}
		target = parsed
	}
	lang := s.Store.GetLanguage()
	uiLang := s.Store.GetUILanguage()
	esSym := fmt.Sprintf("es%02d", target.Year()%100)
	prev := target.AddDate(0, 0, -1).Format("2006-01-02")
	next := target.AddDate(0, 0, 1).Format("2006-01-02")
	todayISO := time.Now().Format("2006-01-02")
	dateLabel := formatDateLocalized(target, uiLang)

	pub := s.Store.FindLocalPublication(esSym, "", lang)
	autoDownloaded := false
	errMsg := ""
	if pub == nil && autoDownload {
		var err error
		pub, err = s.DownloadAndImportPublication(ctx, esSym, "", lang)
		if err != nil {
			errMsg = fmt.Sprintf("Could not download %s (%s): %v", esSym, lang, err)
		} else {
			autoDownloaded = true
		}
	}

	if pub == nil {
		if errMsg == "" {
			errMsg = fmt.Sprintf("Publication %s (%s) not found.", esSym, lang)
		}
		return map[string]interface{}{
			"available":   false,
			"date":        target.Format("2006-01-02"),
			"date_label":  dateLabel,
			"is_today":    target.Format("2006-01-02") == todayISO,
			"prev_date":   prev,
			"next_date":   next,
			"es_symbol":   esSym,
			"langwritten": lang,
			"error":       errMsg,
		}, nil
	}

	dated, err := jwpub.GetDatedText(pub.DBPath, target, pub.MediaURLPrefix)
	if err != nil {
		return map[string]interface{}{
			"available":   false,
			"date":        target.Format("2006-01-02"),
			"date_label":  dateLabel,
			"is_today":    target.Format("2006-01-02") == todayISO,
			"prev_date":   prev,
			"next_date":   next,
			"es_symbol":   esSym,
			"langwritten": lang,
			"pub_id":      pub.ID,
			"error":       fmt.Sprintf("No entry found in %s for %s.", pub.Title, target.Format("2006-01-02")),
		}, nil
	}

	return map[string]interface{}{
		"available":       true,
		"auto_downloaded": autoDownloaded,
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
	}, nil
}

func (s *Service) GetCurrentMeetings(ctx context.Context, dateStr string) (map[string]interface{}, error) {
	target := time.Now()
	if strings.TrimSpace(dateStr) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(dateStr))
		if err != nil {
			return nil, err
		}
		target = parsed
	}
	wd := int(target.Weekday())
	if wd == 0 {
		wd = 7
	}
	monday := target.AddDate(0, 0, -(wd - 1))
	sunday := monday.AddDate(0, 0, 6)
	dateISO := target.Format("2006-01-02")
	lang := s.Store.GetLanguage()
	uiLang := s.Store.GetUILanguage()

	// Warm catalog cache if available (non-fatal if offline)
	_, _ = s.SyncCatalog(ctx, false)

	mwbCat := s.Store.FindCatalogDatedPub(lang, "mwb", dateISO)
	wCat := s.Store.FindCatalogDatedPub(lang, "w", dateISO)

	var mwbIssue, wIssue string
	if mwbCat != nil && mwbCat.IssueTag != 0 {
		mwbIssue = strconv.Itoa(mwbCat.IssueTag)[:6]
	} else {
		oddMonth := int(target.Month())
		if oddMonth%2 == 0 {
			oddMonth--
		}
		mwbIssue = fmt.Sprintf("%04d%02d", target.Year(), oddMonth)
		issInt, _ := strconv.Atoi(mwbIssue + "00")
		mwbCat = s.Store.FindCatalogEntry(lang, "mwb", issInt)
	}

	if wCat != nil && wCat.IssueTag != 0 {
		wIssue = strconv.Itoa(wCat.IssueTag)[:6]
	} else {
		wDate := monday.AddDate(0, -2, 0)
		wIssue = fmt.Sprintf("%04d%02d", wDate.Year(), int(wDate.Month()))
		issInt, _ := strconv.Atoi(wIssue + "00")
		wCat = s.Store.FindCatalogEntry(lang, "w", issInt)
	}

	buildCard := func(kind, pubCode, issueYM, defaultTitle string, cat *db.CatalogEntry) map[string]interface{} {
		local := s.Store.FindLocalPublication(pubCode, issueYM, lang)
		var weekDoc *jwpub.WeekDocumentInfo
		if local != nil {
			weekDoc = jwpub.FindWeekDocument(local.DBPath, target)
		}
		var coverURL interface{}
		if local != nil && local.CoverURL != nil {
			coverURL = *local.CoverURL
		} else if cat != nil && cat.CoverURL != nil {
			coverURL = proxiedThumbStr(*cat.CoverURL)
		}
		title := defaultTitle
		if local != nil && local.Title != "" {
			title = local.Title
		} else if cat != nil {
			title = firstStr(cat.IssueTitle, cat.Title, defaultTitle)
		}
		var pubID, weekDocID interface{}
		weekArtTitle, weekCtxTitle := "", ""
		if local != nil {
			pubID = local.ID
		}
		if weekDoc != nil {
			weekDocID = weekDoc.DocumentID
			weekArtTitle = weekDoc.Title
			weekCtxTitle = weekDoc.ContextTitle
		}
		issTagInt, _ := strconv.Atoi(issueYM + "00")
		return map[string]interface{}{
			"kind":               kind,
			"pub_code":           pubCode,
			"langwritten":        lang,
			"issue":              issueYM,
			"issue_tag":          issTagInt,
			"title":              title,
			"cover_url":          coverURL,
			"downloaded":         local != nil,
			"pub_id":             pubID,
			"week_doc_id":        weekDocID,
			"week_article_title": weekArtTitle,
			"week_context_title": weekCtxTitle,
		}
	}

	mwbCard := buildCard("mwb", "mwb", mwbIssue, fmt.Sprintf("Life and Ministry Meeting Workbook (%s/%s)", mwbIssue[:4], mwbIssue[4:]), mwbCat)
	wCard := buildCard("w", "w", wIssue, fmt.Sprintf("The Watchtower (%s/%s)", wIssue[:4], wIssue[4:]), wCat)

	essential := []map[string]interface{}{}
	for _, spec := range [][3]string{
		{"sjj", "“Sing Out Joyfully” to Jehovah", "sjj / sjjm"},
		{"lmd", "Love People—Make Disciples", "lmd"},
		{"th", "Apply Yourself to Reading and Teaching", "th"},
	} {
		local := s.Store.FindLocalPublication(spec[0], "", lang)
		cat := s.Store.FindCatalogEntry(lang, spec[0], 0)
		var coverURL, pubID interface{}
		year := 0
		var sz int64
		title := spec[1]
		if local != nil {
			pubID = local.ID
			title = local.Title
			year = local.Year
			if local.CoverURL != nil {
				coverURL = *local.CoverURL
			}
		} else if cat != nil {
			title = firstStr(cat.Title, spec[1])
			year = cat.Year
			sz = cat.SizeBytes
			if cat.CoverURL != nil {
				coverURL = proxiedThumbStr(*cat.CoverURL)
			}
		}
		if cat != nil && sz == 0 {
			sz = cat.SizeBytes
		}
		essential = append(essential, map[string]interface{}{
			"symbol":      spec[0],
			"langwritten": lang,
			"title":       title,
			"subtitle":    spec[2],
			"year":        year,
			"size_bytes":  sz,
			"cover_url":   coverURL,
			"downloaded":  local != nil,
			"pub_id":      pubID,
		})
	}

	return map[string]interface{}{
		"date":                 dateISO,
		"langwritten":          lang,
		"week_start":           monday.Format("2006-01-02"),
		"week_end":             sunday.Format("2006-01-02"),
		"week_label":           formatWeekRangeLocalized(monday, sunday, uiLang),
		"prev_week_date":       target.AddDate(0, 0, -7).Format("2006-01-02"),
		"next_week_date":       target.AddDate(0, 0, 7).Format("2006-01-02"),
		"cards":                []interface{}{mwbCard, wCard},
		"meeting_publications": essential,
	}, nil
}

// ==================== 4. Mediator Video & Audio Categories + Offline Downloads ====================

func (s *Service) enrichMediaItem(m downloader.MediatorMediaItem, dlVids map[string]db.DownloadedVideo, dlAud map[string]db.DownloadedAudio) downloader.MediatorMediaItem {
	m.ThumbnailProxyURL = proxiedThumbStr(m.ThumbnailURL)
	if m.SubtitlesURL != "" {
		m.SubtitlesProxyURL = proxiedSubtitlesStr(m.SubtitlesURL)
	}
	if m.MediaType == "audio" {
		if info, ok := dlAud[m.GUID]; ok {
			m.Downloaded = true
			m.LocalURL = info.LocalURL
			m.DownloadedQuality = "MP3"
		}
	} else {
		if info, ok := dlVids[m.GUID]; ok {
			m.Downloaded = true
			m.LocalURL = info.LocalURL
			m.DownloadedQuality = info.Quality
			if localVTT := localSidecarVTTURL(s.Paths.DataDir, info.LocalPath); localVTT != "" {
				m.SubtitlesProxyURL = localVTT
			}
		}
	}
	return m
}

func (s *Service) GetMediatorCategory(ctx context.Context, categoryKey string, forceRefresh bool) (*downloader.MediatorCategory, error) {
	lang := s.Store.GetLanguage()
	if categoryKey == "" {
		categoryKey = "VideoOnDemand"
	}
	ckey := lang + "|" + categoryKey

	var rawCat *downloader.MediatorCategory
	if !forceRefresh {
		s.cacheMu.RLock()
		if cached, ok := s.mediatorCache[ckey]; ok && time.Since(cached.at) < 10*time.Minute {
			rawCat = cached.cat
		}
		s.cacheMu.RUnlock()
	}

	if rawCat == nil {
		dl, err := s.makeDownloader()
		if err != nil {
			return nil, err
		}
		cat, err := dl.GetMediatorCategory(ctx, categoryKey, lang)
		if err != nil {
			return nil, err
		}

		// Enrich root `Audio` with JW Library's VOXDramas & VOXDramaticBibleReading
		if categoryKey == "Audio" {
			existing := map[string]bool{}
			for _, sc := range cat.Subcategories {
				existing[sc.Key] = true
			}
			for _, extra := range [][2]string{
				{"VOXDramas", "Audio Dramas"},
				{"VOXDramaticBibleReading", "Dramatic Bible Readings"},
			} {
				if existing[extra[0]] {
					continue
				}
				if ec, err := dl.GetMediatorCategory(ctx, extra[0], lang); err == nil && (len(ec.Media) > 0 || len(ec.Subcategories) > 0) {
					name := ec.Name
					if name == "" {
						name = extra[1]
					}
					cat.Subcategories = append(cat.Subcategories, downloader.MediatorSubcategory{
						Key:          extra[0],
						Name:         name,
						Type:         ec.Type,
						Description:  ec.Description,
						ThumbnailURL: ec.ThumbnailURL,
						MediaCount:   len(ec.Media),
					})
					s.cacheMu.Lock()
					s.mediatorCache[lang+"|"+extra[0]] = cachedMediator{at: time.Now(), cat: ec}
					s.cacheMu.Unlock()
				}
			}
		}

		s.cacheMu.Lock()
		s.mediatorCache[ckey] = cachedMediator{at: time.Now(), cat: cat}
		s.cacheMu.Unlock()
		rawCat = cat
	}

	dlVids := s.Store.GetDownloadedVideosMap()
	dlAud := s.Store.GetDownloadedAudioMap()

	subcats := make([]downloader.MediatorSubcategory, len(rawCat.Subcategories))
	for i, sc := range rawCat.Subcategories {
		sc.ThumbnailProxyURL = proxiedThumbStr(sc.ThumbnailURL)
		subcats[i] = sc
	}
	media := make([]downloader.MediatorMediaItem, len(rawCat.Media))
	for i, m := range rawCat.Media {
		media[i] = s.enrichMediaItem(m, dlVids, dlAud)
	}

	return &downloader.MediatorCategory{
		LangWritten:       lang,
		Key:               rawCat.Key,
		Name:              rawCat.Name,
		Type:              rawCat.Type,
		Description:       rawCat.Description,
		ThumbnailURL:      rawCat.ThumbnailURL,
		ThumbnailProxyURL: proxiedThumbStr(rawCat.ThumbnailURL),
		Subcategories:     subcats,
		Media:             media,
	}, nil
}

func (s *Service) GetLatestVideos(ctx context.Context, limit int, forceRefresh bool) ([]downloader.MediatorMediaItem, error) {
	cat, err := s.GetMediatorCategory(ctx, "LatestVideos", forceRefresh)
	if err != nil {
		return nil, err
	}
	if limit > 0 && len(cat.Media) > limit {
		return cat.Media[:limit], nil
	}
	return cat.Media, nil
}

func (s *Service) DownloadVideoMP4(ctx context.Context, guid, title, quality, rawURL, durFmt, thumbURL, subtitlesURL string) (map[string]interface{}, error) {
	safeGUID := safeFileRe.ReplaceAllString(firstStr(guid, "video"), "_")
	if len(safeGUID) > 40 {
		safeGUID = safeGUID[:40]
	}
	safeQ := safeFileRe.ReplaceAllString(firstStr(quality, "mp4"), "_")
	dest := filepath.Join(s.Paths.VideosDir, fmt.Sprintf("%s_%s.mp4", safeGUID, safeQ))

	dl, err := s.makeDownloader()
	if err != nil {
		return nil, err
	}
	dlID := "video:" + guid
	s.Progress.Start(dlID, title)
	saved, err := dl.DownloadFile(ctx, rawURL, dest, func(done, total int64) {
		s.Progress.Update(dlID, done, total)
	})
	s.Progress.Finish(dlID, err)
	if err != nil {
		return nil, err
	}
	// Also save offline .vtt subtitles sidecar next to the downloaded .mp4 if available
	localVTTURL := ""
	if strings.TrimSpace(subtitlesURL) != "" {
		vttDest := strings.TrimSuffix(saved, filepath.Ext(saved)) + ".vtt"
		if vttSaved, verr := dl.DownloadFile(ctx, subtitlesURL, vttDest, nil); verr == nil {
			if relVtt, rerr := filepath.Rel(s.Paths.DataDir, vttSaved); rerr == nil {
				localVTTURL = "/library-files/" + filepath.ToSlash(relVtt)
			}
		}
	}
	fi, _ := os.Stat(saved)
	var sz int64
	if fi != nil {
		sz = fi.Size()
	}
	if err := s.Store.RecordDownloadedVideo(db.DownloadedVideo{
		GUID:              guid,
		Title:             title,
		Quality:           quality,
		DurationFormatted: durFmt,
		ThumbnailURL:      thumbURL,
		LocalPath:         saved,
		Filesize:          sz,
		LangWritten:       s.Store.GetLanguage(),
	}); err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(s.Paths.DataDir, saved)
	return map[string]interface{}{
		"guid":                guid,
		"quality":             quality,
		"local_path":          saved,
		"local_url":           "/library-files/" + filepath.ToSlash(rel),
		"subtitles_proxy_url": localVTTURL,
		"filesize":            sz,
	}, nil
}

func (s *Service) DownloadAudioMP3(ctx context.Context, guid, title, rawURL, albumTitle, durFmt, thumbURL string) (map[string]interface{}, error) {
	safeGUID := safeFileRe.ReplaceAllString(firstStr(guid, "audio"), "_")
	if len(safeGUID) > 48 {
		safeGUID = safeGUID[:48]
	}
	dest := filepath.Join(s.Paths.AudioDir, safeGUID+".mp3")

	dl, err := s.makeDownloader()
	if err != nil {
		return nil, err
	}
	dlID := "audio:" + guid
	s.Progress.Start(dlID, title)
	saved, err := dl.DownloadFile(ctx, rawURL, dest, func(done, total int64) {
		s.Progress.Update(dlID, done, total)
	})
	s.Progress.Finish(dlID, err)
	if err != nil {
		return nil, err
	}
	fi, _ := os.Stat(saved)
	var sz int64
	if fi != nil {
		sz = fi.Size()
	}
	if err := s.Store.RecordDownloadedAudio(db.DownloadedAudio{
		GUID:              guid,
		Title:             title,
		AlbumTitle:        albumTitle,
		DurationFormatted: durFmt,
		ThumbnailURL:      thumbURL,
		LocalPath:         saved,
		Filesize:          sz,
		LangWritten:       s.Store.GetLanguage(),
	}); err != nil {
		return nil, err
	}
	rel, _ := filepath.Rel(s.Paths.DataDir, saved)
	return map[string]interface{}{
		"guid":       guid,
		"local_path": saved,
		"local_url":  "/library-files/" + filepath.ToSlash(rel),
		"filesize":   sz,
	}, nil
}

func (s *Service) GetDownloadedMedia() ([]downloader.MediatorMediaItem, []downloader.MediatorMediaItem) {
	vidsMap := s.Store.GetDownloadedVideosMap()
	audMap := s.Store.GetDownloadedAudioMap()

	videos := make([]downloader.MediatorMediaItem, 0, len(vidsMap))
	for _, v := range vidsMap {
		q := firstStr(v.Quality, "MP4")
		videos = append(videos, downloader.MediatorMediaItem{
			GUID:              v.GUID,
			MediaType:         "video",
			Title:             v.Title,
			DurationFormatted: v.DurationFormatted,
			ThumbnailURL:      v.ThumbnailURL,
			ThumbnailProxyURL: proxiedThumbStr(v.ThumbnailURL),
			SubtitlesProxyURL: localSidecarVTTURL(s.Paths.DataDir, v.LocalPath),
			Downloaded:        true,
			LocalURL:          v.LocalURL,
			DownloadedQuality: v.Quality,
			Filesize:          v.Filesize,
			LangWritten:       v.LangWritten,
			LangBadge:         v.LangBadge,
			Files: []downloader.MediatorFile{
				{Label: q, URL: v.LocalURL, Filesize: v.Filesize, Mimetype: "video/mp4"},
			},
		})
	}
	audio := make([]downloader.MediatorMediaItem, 0, len(audMap))
	for _, a := range audMap {
		audio = append(audio, downloader.MediatorMediaItem{
			GUID:              a.GUID,
			MediaType:         "audio",
			Title:             a.Title,
			AlbumTitle:        a.AlbumTitle,
			DurationFormatted: a.DurationFormatted,
			ThumbnailURL:      a.ThumbnailURL,
			ThumbnailProxyURL: proxiedThumbStr(a.ThumbnailURL),
			Downloaded:        true,
			LocalURL:          a.LocalURL,
			Filesize:          a.Filesize,
			LangWritten:       a.LangWritten,
			LangBadge:         a.LangBadge,
			Files: []downloader.MediatorFile{
				{Label: "MP3", URL: a.LocalURL, Filesize: a.Filesize, Mimetype: "audio/mpeg"},
			},
		})
	}
	return videos, audio
}

func (s *Service) GetAllDownloadedManager(langFilter string) map[string]interface{} {
	activeLang := s.Store.GetLanguage()
	activeMeps := s.Store.GetMepsLanguageID(activeLang)
	normFilter := "all"
	if strings.EqualFold(strings.TrimSpace(langFilter), "current") {
		normFilter = "current"
	}

	pubs, _ := s.Store.ListPublications("")
	pubsOut := make([]db.Publication, 0, len(pubs))
	var pubsBytes int64
	for _, p := range pubs {
		if normFilter == "current" && p.MepsLanguageIndex != activeMeps && !strings.EqualFold(p.Language, activeLang) {
			continue
		}
		p.DiskBytes = dirSizeBytes(p.ExtractedDir)
		pubsBytes += p.DiskBytes
		pubsOut = append(pubsOut, p)
	}

	allVids, allAud := s.GetDownloadedMedia()
	vidsOut := make([]downloader.MediatorMediaItem, 0, len(allVids))
	audOut := make([]downloader.MediatorMediaItem, 0, len(allAud))
	var vidBytes, audBytes int64
	for _, v := range allVids {
		if normFilter == "current" && !strings.EqualFold(v.LangWritten, activeLang) {
			continue
		}
		vidBytes += v.Filesize
		vidsOut = append(vidsOut, v)
	}
	for _, a := range allAud {
		if normFilter == "current" && !strings.EqualFold(a.LangWritten, activeLang) {
			continue
		}
		audBytes += a.Filesize
		audOut = append(audOut, a)
	}

	return map[string]interface{}{
		"active_lang":        activeLang,
		"active_lang_badge":  db.GetLangBadge(activeLang),
		"lang_filter":        normFilter,
		"total_bytes":        pubsBytes + vidBytes + audBytes,
		"publications_bytes": pubsBytes,
		"videos_bytes":       vidBytes,
		"audio_bytes":        audBytes,
		"publications":       pubsOut,
		"videos":             vidsOut,
		"audio":              audOut,
	}
}

// ==================== 5. Bible Navigator & 3-Block Verse Study (`nwtsty` + `rsg`) ====================

func makeBookAbbr(bookNum int, title, lang string) string {
	code := strings.ToUpper(strings.TrimSpace(lang))
	if code == "E" {
		if v, ok := bibleAbbrEN[bookNum]; ok {
			return v[0]
		}
	}
	if code == "U" || code == "K" {
		if v, ok := bibleAbbrRU[bookNum]; ok {
			return v[0]
		}
	}
	fields := strings.Fields(strings.TrimSpace(title))
	if len(fields) == 0 {
		return strconv.Itoa(bookNum)
	}
	if len(fields) >= 2 && isAllDigits(fields[0]) {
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

func (s *Service) GetBibleStatus() map[string]interface{} {
	lang := s.Store.GetLanguage()
	biblePub := s.Store.FindBiblePublication(lang)
	rsgInstalled := s.Store.FindResearchGuide(lang) != nil
	if biblePub == nil {
		return map[string]interface{}{
			"installed":                false,
			"langwritten":              lang,
			"lang_badge":               db.GetLangBadge(lang),
			"publication":              nil,
			"research_guide_installed": rsgInstalled,
			"books":                    []interface{}{},
		}
	}
	bibleLang := firstStr(biblePub.Language, lang)
	rawBooks, _ := jwpub.GetBibleBooks(biblePub.DBPath)
	out := make([]map[string]interface{}, 0, len(rawBooks))
	for _, b := range rawBooks {
		testament, group := bibleGroup(b.BookNumber)
		name := firstStr(b.ChapterTitle, b.DisplayTitle, bibleAbbrEN[b.BookNumber][1])
		out = append(out, map[string]interface{}{
			"book_number":    b.BookNumber,
			"display_title":  b.DisplayTitle,
			"chapter_title":  b.ChapterTitle,
			"chapter_count":  b.ChapterCount,
			"intro_doc_id":   b.IntroDocID,
			"outline_doc_id": b.OutlineDocID,
			"book_doc_id":    b.BookDocID,
			"abbr":           makeBookAbbr(b.BookNumber, name, bibleLang),
			"abbr_en":        bibleAbbrEN[b.BookNumber][0],
			"abbr_ru":        bibleAbbrRU[b.BookNumber][0],
			"name":           name,
			"name_en":        bibleAbbrEN[b.BookNumber][1],
			"name_ru":        bibleAbbrRU[b.BookNumber][1],
			"testament":      testament,
			"group":          group,
		})
	}
	return map[string]interface{}{
		"installed":                true,
		"langwritten":              bibleLang,
		"lang_badge":               db.GetLangBadge(bibleLang),
		"publication":              biblePub,
		"research_guide_installed": s.Store.FindResearchGuide(bibleLang) != nil,
		"books":                    out,
	}
}

func (s *Service) GetBibleChapter(bookNum, chapterNum int) (map[string]interface{}, error) {
	lang := s.Store.GetLanguage()
	biblePub := s.Store.FindBiblePublication(lang)
	if biblePub == nil {
		return nil, errors.New("Bible is not installed for the active language")
	}
	bibleLang := firstStr(biblePub.Language, lang)
	ch, err := jwpub.GetBibleChapter(biblePub.DBPath, bookNum, chapterNum, biblePub.MediaURLPrefix)
	if err != nil {
		return nil, err
	}
	testament, group := bibleGroup(bookNum)
	nativeName := firstStr(ch.ChapterTitle, ch.BookTitle, bibleAbbrEN[bookNum][1])
	pID := biblePub.ID
	return map[string]interface{}{
		"publication_id": biblePub.ID,
		"langwritten":    bibleLang,
		"book":           ch.Book,
		"chapter":        ch.Chapter,
		"book_title":     ch.BookTitle,
		"chapter_title":  ch.ChapterTitle,
		"book_name":      nativeName,
		"book_name_en":   bibleAbbrEN[bookNum][1],
		"book_name_ru":   bibleAbbrRU[bookNum][1],
		"book_abbr":      makeBookAbbr(bookNum, nativeName, bibleLang),
		"total_chapters": ch.TotalChapters,
		"intro_doc_id":   ch.IntroDocID,
		"html":           ch.HTML,
		"footnotes":      ch.Footnotes,
		"marginals":      ch.Marginals,
		"prev_chapter":   ch.PrevChapter,
		"next_chapter":   ch.NextChapter,
		"testament":      testament,
		"group":          group,
		"highlights":     s.Store.ListHighlights("bible", &pID, nil, &bookNum, &chapterNum, "", "", false),
	}, nil
}

func (s *Service) GetBibleVerseStudy(bookNum, chapterNum, verseNum int, lang string) (*jwpub.BibleVerseStudyData, error) {
	activeLang := s.Store.GetLanguage()
	reqLang := firstStr(lang, activeLang)
	biblePub := s.Store.FindBiblePublication(reqLang)
	if biblePub == nil && !strings.EqualFold(reqLang, activeLang) {
		biblePub = s.Store.FindBiblePublication(activeLang)
	}
	if biblePub == nil {
		return nil, errors.New("Bible is not installed for the active language")
	}
	resolvedLang := firstStr(biblePub.Language, reqLang)
	rsgPub := s.Store.FindResearchGuide(resolvedLang)
	if rsgPub == nil && !strings.EqualFold(resolvedLang, activeLang) {
		rsgPub = s.Store.FindResearchGuide(activeLang)
	}
	rsgPath := ""
	rsgTitle := "Research Guide (rsg)"
	if rsgPub != nil {
		rsgPath = rsgPub.DBPath
		rsgTitle = rsgPub.Title
	}
	data, err := jwpub.GetBibleVerseStudyData(biblePub.DBPath, bookNum, chapterNum, verseNum, biblePub.MediaURLPrefix, rsgPath)
	if err != nil {
		return nil, err
	}
	data.LangWritten = resolvedLang
	data.LangBadge = db.GetLangBadge(resolvedLang)
	data.BibleTitle = biblePub.Title
	data.RsgInstalled = rsgPub != nil
	data.RsgTitle = rsgTitle
	return data, nil
}

// ==================== 6. Publication, Bible & Song MP3 Audio Lookup ====================

func (s *Service) getPubMP3Tracks(ctx context.Context, pubCode, issue string, bookNum, track *int, lang string) []PubAudioTrack {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	bKey, tKey := 0, 0
	if bookNum != nil {
		bKey = *bookNum
	}
	if track != nil {
		tKey = *track
	}
	ckey := fmt.Sprintf("%s|%s|%s|%d|%d", lang, strings.ToLower(pubCode), issue, bKey, tKey)

	var raw []PubAudioTrack
	s.cacheMu.RLock()
	if cached, ok := s.pubAudioCache[ckey]; ok && time.Since(cached.at) < 15*time.Minute {
		raw = cached.tracks
	}
	s.cacheMu.RUnlock()

	if raw == nil {
		dl, err := s.makeDownloader()
		if err == nil {
			_, items, derr := dl.GetAvailableFiles(ctx, downloader.MediaLinksQuery{
				Pub:         pubCode,
				LangWritten: lang,
				Issue:       issue,
				FileFormat:  "MP3",
				BookNum:     bookNum,
				Track:       track,
			})
			if derr == nil {
				for idx, it := range items {
					trNum := idx
					if it.Track != nil {
						trNum = *it.Track
					}
					raw = append(raw, PubAudioTrack{
						GUID:     fmt.Sprintf("mp3_%s_%s_%s_%d_%d", lang, pubCode, issue, bKey, trNum),
						Title:    it.Title,
						Track:    it.Track,
						DocID:    it.DocID,
						Duration: it.Duration,
						Filesize: it.Filesize,
						URL:      it.URL,
					})
				}
			}
		}
		if raw == nil {
			raw = []PubAudioTrack{}
		}
		s.cacheMu.Lock()
		s.pubAudioCache[ckey] = cachedAudio{at: time.Now(), tracks: raw}
		s.cacheMu.Unlock()
	}

	dlAud := s.Store.GetDownloadedAudioMap()
	out := make([]PubAudioTrack, len(raw))
	for i, tr := range raw {
		if info, ok := dlAud[tr.GUID]; ok {
			tr.Downloaded = true
			tr.LocalURL = info.LocalURL
		}
		out[i] = tr
	}
	return out
}

func (s *Service) GetBibleChapterAudio(ctx context.Context, bookNum, chapterNum int) map[string]interface{} {
	bn := bookNum
	tracks := s.getPubMP3Tracks(ctx, "nwt", "", &bn, nil, s.Store.GetLanguage())
	var matched *PubAudioTrack
	for i := range tracks {
		if tracks[i].Track != nil && *tracks[i].Track == chapterNum {
			matched = &tracks[i]
			break
		}
	}
	if matched == nil && chapterNum >= 1 && chapterNum <= len(tracks) {
		matched = &tracks[chapterNum-1]
	}
	return map[string]interface{}{
		"available":        matched != nil,
		"track":            matched,
		"all_tracks_count": len(tracks),
	}
}

func (s *Service) GetSongAudio(ctx context.Context, songNum int, lang string) *PubAudioTrack {
	sn := songNum
	tracks := s.getPubMP3Tracks(ctx, "sjjm", "", nil, &sn, lang)
	if len(tracks) > 0 {
		return &tracks[0]
	}
	all := s.getPubMP3Tracks(ctx, "sjjm", "", nil, nil, lang)
	for i := range all {
		if all[i].Track != nil && *all[i].Track == songNum {
			return &all[i]
		}
	}
	return nil
}

func (s *Service) GetDocumentAudio(ctx context.Context, pubID, docID int) map[string]interface{} {
	pub, err := s.Store.GetPublication(pubID)
	if err != nil || pub == nil {
		return map[string]interface{}{"available": false, "track": nil}
	}
	conn, err := sql.Open("sqlite", pub.DBPath)
	if err != nil {
		return map[string]interface{}{"available": false, "track": nil}
	}
	defer conn.Close()

	var hasCh bool
	if rows, err := conn.Query(`PRAGMA table_info(Document)`); err == nil {
		for rows.Next() {
			var cid, nn, pk int
			var name, ct string
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &ct, &nn, &dflt, &pk); err == nil && name == "ChapterNumber" {
				hasCh = true
			}
		}
		rows.Close()
	}

	var mepsID, chNum sql.NullInt64
	if hasCh {
		err = conn.QueryRow(`SELECT MepsDocumentId, ChapterNumber FROM Document WHERE DocumentId = ?`, docID).Scan(&mepsID, &chNum)
	} else {
		err = conn.QueryRow(`SELECT MepsDocumentId FROM Document WHERE DocumentId = ?`, docID).Scan(&mepsID)
	}
	if err != nil {
		return map[string]interface{}{"available": false, "track": nil}
	}

	pubCode := firstStr(pub.UndatedSymbol, pub.Symbol)
	issue := pub.IssueTag
	if issue == "0" {
		issue = ""
	}
	pubLang := firstStr(pub.Language, s.Store.GetLanguage())

	if strings.EqualFold(pubCode, "sjj") && chNum.Valid && chNum.Int64 > 0 {
		tr := s.GetSongAudio(ctx, int(chNum.Int64), pubLang)
		return map[string]interface{}{"available": tr != nil, "track": tr}
	}

	tracks := s.getPubMP3Tracks(ctx, pubCode, issue, nil, nil, pubLang)
	var matched *PubAudioTrack
	for i := range tracks {
		if mepsID.Valid && tracks[i].DocID != nil && *tracks[i].DocID == int(mepsID.Int64) {
			matched = &tracks[i]
			break
		}
	}
	if matched == nil && chNum.Valid {
		for i := range tracks {
			if tracks[i].Track != nil && *tracks[i].Track == int(chNum.Int64) {
				matched = &tracks[i]
				break
			}
		}
	}
	return map[string]interface{}{
		"available":  matched != nil,
		"track":      matched,
		"all_tracks": tracks,
	}
}

// ==================== 7. Universal jwpub:// Link & Article Video Resolver ====================

func (s *Service) lookupCatalogByMepsDocID(mepsDocID int, lang string) map[string]interface{} {
	catDB := filepath.Join(s.Paths.CacheDir, "catalog.db")
	if fi, err := os.Stat(catDB); err != nil || fi.IsDir() {
		return nil
	}
	mepsLang := s.Store.GetMepsLanguageID(firstStr(lang, s.Store.GetLanguage()))
	conn, err := sql.Open("sqlite", catDB)
	if err != nil {
		return nil
	}
	defer conn.Close()

	s.cacheMu.Lock()
	if !s.catalogDocIndexed {
		_, _ = conn.Exec(`CREATE INDEX IF NOT EXISTS idx_pubdoc_docid ON PublicationDocument(DocumentId)`)
		s.catalogDocIndexed = true
	}
	s.cacheMu.Unlock()

	var id, issueTag, yr int
	var keySym, sym, title, shortT, issueT string
	err = conn.QueryRow(`
		SELECT p.Id, COALESCE(p.KeySymbol,''), COALESCE(p.Symbol,''), COALESCE(p.IssueTagNumber,0),
		       COALESCE(p.Year,0), COALESCE(p.Title,''), COALESCE(p.ShortTitle,''), COALESCE(p.IssueTitle,'')
		FROM PublicationDocument pd
		JOIN Publication p ON p.Id = pd.PublicationId
		WHERE pd.DocumentId = ? AND p.MepsLanguageId = ?
		ORDER BY p.Year DESC, p.IssueTagNumber DESC LIMIT 1`, mepsDocID, mepsLang).
		Scan(&id, &keySym, &sym, &issueTag, &yr, &title, &shortT, &issueT)
	if err != nil {
		return nil
	}
	return map[string]interface{}{
		"KeySymbol":      keySym,
		"Symbol":         sym,
		"IssueTagNumber": issueTag,
		"Year":           yr,
		"Title":          title,
		"ShortTitle":     shortT,
		"IssueTitle":     issueT,
	}
}

func (s *Service) findLocalDocByMepsID(mepsDocID int, currentPubID *int, lang string) (*db.Publication, *jwpub.DocumentResult) {
	pubs, _ := s.Store.ListPublications("")
	targetMeps := -1
	if lang != "" {
		targetMeps = s.Store.GetMepsLanguageID(lang)
	}
	sort.SliceStable(pubs, func(i, j int) bool {
		pi := currentPubID != nil && pubs[i].ID == *currentPubID
		pj := currentPubID != nil && pubs[j].ID == *currentPubID
		if pi != pj {
			return pi
		}
		li := targetMeps >= 0 && pubs[i].MepsLanguageIndex == targetMeps
		lj := targetMeps >= 0 && pubs[j].MepsLanguageIndex == targetMeps
		return li && !lj
	})
	for i := range pubs {
		p := pubs[i]
		if targetMeps >= 0 && p.MepsLanguageIndex != targetMeps && (currentPubID == nil || p.ID != *currentPubID) {
			continue
		}
		if fi, err := os.Stat(p.DBPath); err != nil || fi.IsDir() {
			continue
		}
		doc, err := jwpub.FindDocumentByMepsID(p.DBPath, mepsDocID, p.MediaURLPrefix)
		if err == nil && doc != nil {
			return &p, doc
		}
	}
	return nil, nil
}

func (s *Service) ResolveArticleVideo(ctx context.Context, href, dataVideo string) *downloader.MediatorMediaItem {
	lang := s.Store.GetLanguage()
	var lank, pub, issue string
	var track, docid *int

	for _, raw := range []string{href, dataVideo} {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if u, err := url.Parse(raw); err == nil {
			qs := u.Query()
			if lank == "" {
				lank = qs.Get("lank")
			}
			if pub == "" {
				pub = qs.Get("pub")
			}
			if issue == "" {
				issue = qs.Get("issue")
			}
			if track == nil && isAllDigits(qs.Get("track")) {
				v, _ := strconv.Atoi(qs.Get("track"))
				track = &v
			}
			if docid == nil && isAllDigits(qs.Get("docid")) {
				v, _ := strconv.Atoi(qs.Get("docid"))
				docid = &v
			}
			if lw := qs.Get("langwritten"); lw != "" {
				lang = lw
			} else if wl := qs.Get("wtlocale"); wl != "" {
				lang = wl
			}
		}
		if strings.HasPrefix(strings.ToLower(raw), "jwpub://v/") && lank == "" {
			tail := strings.Trim(raw[len("jwpub://v/"):], "/")
			parts := strings.Split(tail, "/")
			if len(parts) > 0 {
				lank = parts[len(parts)-1]
			}
		}
	}

	dl, err := s.makeDownloader()
	if err != nil {
		return nil
	}

	var vid *downloader.MediatorMediaItem
	if lank != "" {
		if item, err := dl.GetMediatorMediaItem(ctx, lank, lang); err == nil && item != nil {
			vid = item
		}
	}
	if vid == nil && (pub != "" || docid != nil) {
		pubName, items, err := dl.GetAvailableFiles(ctx, downloader.MediaLinksQuery{
			Pub:         pub,
			LangWritten: lang,
			Issue:       issue,
			FileFormat:  "MP4",
			Track:       track,
			DocID:       docid,
		})
		if err == nil && len(items) > 0 {
			files := make([]downloader.MediatorFile, 0, len(items))
			for _, it := range items {
				files = append(files, downloader.MediatorFile{
					Label:    firstStr(it.Label, "MP4"),
					URL:      it.URL,
					Filesize: it.Filesize,
					Mimetype: firstStr(it.Mimetype, "video/mp4"),
				})
			}
			sort.Slice(files, func(i, j int) bool { return qRank(files[i].Label) > qRank(files[j].Label) })
			durSec := int(items[0].Duration)
			durFmt := ""
			if durSec > 0 {
				durFmt = fmt.Sprintf("%d:%02d", durSec/60, durSec%60)
			}
			guid := firstStr(lank, fmt.Sprintf("vid_%s_%s_%s", lang, pub, issue))
			vid = &downloader.MediatorMediaItem{
				GUID:              guid,
				NaturalKey:        guid,
				MediaType:         "video",
				Title:             firstStr(items[0].Title, pubName, "Video"),
				Duration:          float64(durSec),
				DurationFormatted: durFmt,
				Files:             files,
			}
		}
	}
	if vid == nil {
		return nil
	}
	enriched := s.enrichMediaItem(*vid, s.Store.GetDownloadedVideosMap(), s.Store.GetDownloadedAudioMap())
	return &enriched
}

func (s *Service) ResolveJwpubLink(ctx context.Context, href, dataVideo string, currentPubID *int) map[string]interface{} {
	href = strings.TrimSpace(href)
	dataVideo = strings.TrimSpace(dataVideo)
	activeLang := s.Store.GetLanguage()
	pubLang := activeLang
	if currentPubID != nil {
		if cur, err := s.Store.GetPublication(*currentPubID); err == nil && cur != nil && cur.Language != "" {
			pubLang = cur.Language
		}
	}

	lowHref := strings.ToLower(href)
	isVideo := dataVideo != "" ||
		strings.HasPrefix(lowHref, "jwpub://v/") ||
		strings.HasPrefix(lowHref, "webpubvid://") ||
		(strings.Contains(lowHref, "jw.org/finder") && strings.Contains(lowHref, "lank=") && strings.Contains(lowHref, "_video"))

	if isVideo {
		if vid := s.ResolveArticleVideo(ctx, href, dataVideo); vid != nil {
			return map[string]interface{}{"kind": "video", "installed": true, "href": href, "data_video": dataVideo, "video": vid}
		}
		return map[string]interface{}{"kind": "unknown", "installed": false, "href": href, "data_video": dataVideo, "message": "Could not resolve MP4 video stream via jw.org API."}
	}

	// jw.org/finder publication links
	if strings.Contains(lowHref, "jw.org/finder") {
		if u, err := url.Parse(href); err == nil {
			qs := u.Query()
			fPub := qs.Get("pub")
			fDocID := qs.Get("docid")
			fIssue := qs.Get("issue")
			fLang := firstStr(qs.Get("wtlocale"), qs.Get("langwritten"), pubLang)
			if isAllDigits(fDocID) {
				href = fmt.Sprintf("jwpub://p/%s:%s/", fLang, fDocID)
			} else if fPub != "" {
				if local := s.Store.FindLocalPublication(fPub, fIssue, fLang); local != nil {
					if toc, err := jwpub.GetTOC(local.DBPath); err == nil && toc.DefaultDocID != nil {
						if doc, err := jwpub.GetDocument(local.DBPath, *toc.DefaultDocID, local.MediaURLPrefix); err == nil {
							return map[string]interface{}{
								"kind":                "publication",
								"installed":           true,
								"is_same_publication": currentPubID != nil && local.ID == *currentPubID,
								"href":                href,
								"langwritten":         firstStr(local.Language, fLang),
								"pub_id":              local.ID,
								"pub_title":           local.Title,
								"document_id":         doc.DocumentID,
								"title":               doc.Title,
								"html":                doc.HTML,
							}
						}
					}
				}
				issInt := 0
				if len(fIssue) == 6 && isAllDigits(fIssue) {
					issInt, _ = strconv.Atoi(fIssue + "00")
				}
				if cat := s.Store.FindCatalogEntry(fLang, fPub, issInt); cat != nil {
					return map[string]interface{}{
						"kind":            "publication",
						"installed":       false,
						"href":            href,
						"langwritten":     fLang,
						"key_symbol":      firstStr(cat.KeySymbol, fPub),
						"issue_tag":       cat.IssueTag,
						"title":           cat.Title,
						"year":            cat.Year,
						"cover_proxy_url": proxiedThumbPtr(cat.CoverURL),
					}
				}
			}
		}
	}

	// 1. Bible verse or range: jwpub://b/NWTR/19:23:1-19:23:4
	if m := bibleHrefRe.FindStringSubmatch(href); len(m) > 0 {
		version := m[1]
		b1, _ := strconv.Atoi(m[2])
		c1, _ := strconv.Atoi(m[3])
		var v1, v2 *int
		if m[4] != "" {
			v, _ := strconv.Atoi(m[4])
			v1 = &v
		}
		b2, c2 := b1, c1
		if m[5] != "" {
			b2, _ = strconv.Atoi(m[5])
		}
		if m[6] != "" {
			c2, _ = strconv.Atoi(m[6])
		}
		if m[7] != "" {
			v, _ := strconv.Atoi(m[7])
			v2 = &v
		} else {
			v2 = v1
		}

		fallbackBName := func(num int, tl string) string {
			if strings.EqualFold(tl, "U") || strings.EqualFold(tl, "K") {
				if v, ok := bibleAbbrRU[num]; ok {
					return v[1]
				}
			}
			if v, ok := bibleAbbrEN[num]; ok {
				return v[1]
			}
			return fmt.Sprintf("Book %d", num)
		}

		formatRef := func(n1, n2 string) string {
			if v1 == nil {
				return fmt.Sprintf("%s %d", n1, c1)
			}
			if b1 == b2 && c1 == c2 && (v2 == nil || *v1 == *v2) {
				return fmt.Sprintf("%s %d:%d", n1, c1, *v1)
			}
			if b1 == b2 && c1 == c2 {
				return fmt.Sprintf("%s %d:%d–%d", n1, c1, *v1, *v2)
			}
			if b1 == b2 {
				v2s := ""
				if v2 != nil {
					v2s = strconv.Itoa(*v2)
				}
				return fmt.Sprintf("%s %d:%d–%d:%s", n1, c1, *v1, c2, v2s)
			}
			v2s := ""
			if v2 != nil {
				v2s = strconv.Itoa(*v2)
			}
			return fmt.Sprintf("%s %d:%d — %s %d:%s", n1, c1, *v1, n2, c2, v2s)
		}

		biblePub := s.Store.FindBiblePublication(pubLang)
		if biblePub == nil && !strings.EqualFold(pubLang, activeLang) {
			biblePub = s.Store.FindBiblePublication(activeLang)
		}
		if biblePub == nil {
			return map[string]interface{}{
				"kind":            "bible",
				"installed":       false,
				"href":            href,
				"langwritten":     pubLang,
				"version":         version,
				"book":            b1,
				"chapter":         c1,
				"verse_start":     v1,
				"verse_end":       v2,
				"reference":       formatRef(fallbackBName(b1, pubLang), fallbackBName(b2, pubLang)),
				"download_symbol": "nwtsty",
			}
		}

		resolvedLang := firstStr(biblePub.Language, pubLang)
		var allVerses []jwpub.BibleVerse
		book1Name := ""
		if b1 == b2 && c1 == c2 {
			bn, vs, _ := jwpub.GetBibleVerses(biblePub.DBPath, b1, c1, v1, v2)
			book1Name = bn
			allVerses = append(allVerses, vs...)
		} else if b1 == b2 && c2 > c1 && (c2-c1) <= 3 {
			for chNum := c1; chNum <= c2; chNum++ {
				loVal, hiVal := 1, 999
				if chNum == c1 && v1 != nil {
					loVal = *v1
				}
				if chNum == c2 && v2 != nil {
					hiVal = *v2
				}
				bn, vs, _ := jwpub.GetBibleVerses(biblePub.DBPath, b1, chNum, &loVal, &hiVal)
				if book1Name == "" {
					book1Name = bn
				}
				allVerses = append(allVerses, vs...)
			}
		} else {
			bn, vs, _ := jwpub.GetBibleVerses(biblePub.DBPath, b1, c1, v1, v1)
			book1Name = bn
			allVerses = append(allVerses, vs...)
		}

		book2Name := book1Name
		if b2 != b1 {
			if books, err := jwpub.GetBibleBooks(biblePub.DBPath); err == nil {
				for _, bk := range books {
					if bk.BookNumber == b2 {
						book2Name = firstStr(bk.ChapterTitle, bk.DisplayTitle)
						break
					}
				}
			}
			if book2Name == "" {
				book2Name = fallbackBName(b2, resolvedLang)
			}
		}
		if book1Name == "" {
			book1Name = fallbackBName(b1, resolvedLang)
		}

		rsgPub := s.Store.FindResearchGuide(resolvedLang)
		if rsgPub == nil && !strings.EqualFold(resolvedLang, activeLang) {
			rsgPub = s.Store.FindResearchGuide(activeLang)
		}
		rsgEntries := []jwpub.RsgEntry{}
		studyNotesCount := 0
		if v1 != nil {
			rsgPath := ""
			if rsgPub != nil {
				rsgPath = rsgPub.DBPath
			}
			if st, err := jwpub.GetBibleVerseStudyData(biblePub.DBPath, b1, c1, *v1, biblePub.MediaURLPrefix, rsgPath); err == nil && st != nil {
				rsgEntries = st.RsgVerseEntries
				studyNotesCount = len(st.StudyNotes)
			}
		}
		rsgTitle := "Research Guide (rsg)"
		if rsgPub != nil {
			rsgTitle = rsgPub.Title
		}

		return map[string]interface{}{
			"kind":              "bible",
			"installed":         true,
			"href":              href,
			"langwritten":       resolvedLang,
			"lang_badge":        db.GetLangBadge(resolvedLang),
			"version":           version,
			"bible_pub_id":      biblePub.ID,
			"bible_title":       biblePub.Title,
			"book":              b1,
			"chapter":           c1,
			"verse_start":       v1,
			"verse_end":         v2,
			"book_name":         book1Name,
			"reference":         formatRef(book1Name, book2Name),
			"verses":            allVerses,
			"rsg_installed":     rsgPub != nil,
			"rsg_title":         rsgTitle,
			"rsg_verse_entries": rsgEntries,
			"study_notes_count": studyNotesCount,
		}
	}

	// 2. Publication or Song link: jwpub://p/E:<docId>[/<p1>-<p2>]
	if m := pubHrefRe.FindStringSubmatch(href); len(m) > 0 {
		targetLang := strings.ToUpper(firstStr(m[1], pubLang))
		idStr := m[2]
		if m[3] != "" {
			idStr = m[3]
		}
		mepsDocID, _ := strconv.Atoi(idStr)
		var paraStart, paraEnd *int
		if m[4] != "" {
			v, _ := strconv.Atoi(m[4])
			paraStart = &v
		}
		if m[5] != "" {
			v, _ := strconv.Atoi(m[5])
			paraEnd = &v
		} else {
			paraEnd = paraStart
		}

		catPub := s.lookupCatalogByMepsDocID(mepsDocID, targetLang)
		isSong := (mepsDocID >= 1102016801 && mepsDocID <= 1102017100)
		if !isSong && catPub != nil {
			ks := strings.ToLower(fmt.Sprint(catPub["KeySymbol"]))
			if ks == "sjj" || ks == "sjjm" {
				isSong = true
			}
		}

		if isSong {
			sjjPub := s.Store.FindLocalPublication("sjj", "", targetLang)
			var songDoc *jwpub.DocumentResult
			var songNum *int
			if mepsDocID >= 1102016801 && mepsDocID <= 1102017100 {
				sn := mepsDocID - 1102016800
				songNum = &sn
			}
			if sjjPub != nil {
				songDoc, _ = jwpub.FindDocumentByMepsID(sjjPub.DBPath, mepsDocID, sjjPub.MediaURLPrefix)
				if songDoc != nil && songDoc.ChapterNumber != nil {
					songNum = songDoc.ChapterNumber
				}
			}
			var audioTrack *PubAudioTrack
			if songNum != nil {
				audioTrack = s.GetSongAudio(ctx, *songNum, targetLang)
			}
			var pubID, docID interface{}
			pubTitle := "“Sing Out Joyfully” to Jehovah (sjj)"
			title := "Song"
			if songNum != nil {
				title = fmt.Sprintf("Song %d", *songNum)
			}
			htmlStr := ""
			if sjjPub != nil {
				pubID = sjjPub.ID
				pubTitle = sjjPub.Title
			}
			if songDoc != nil {
				docID = songDoc.DocumentID
				title = songDoc.Title
				htmlStr = songDoc.HTML
			}
			return map[string]interface{}{
				"kind":            "song",
				"installed":       sjjPub != nil && songDoc != nil,
				"href":            href,
				"langwritten":     targetLang,
				"song_number":     songNum,
				"download_symbol": "sjj",
				"pub_id":          pubID,
				"pub_title":       pubTitle,
				"document_id":     docID,
				"title":           title,
				"html":            htmlStr,
				"audio":           audioTrack,
			}
		}

		if localPub, doc := s.findLocalDocByMepsID(mepsDocID, currentPubID, targetLang); localPub != nil && doc != nil {
			return map[string]interface{}{
				"kind":                "publication",
				"installed":           true,
				"is_same_publication": currentPubID != nil && localPub.ID == *currentPubID,
				"href":                href,
				"langwritten":         targetLang,
				"meps_doc_id":         mepsDocID,
				"pub_id":              localPub.ID,
				"pub_title":           localPub.Title,
				"document_id":         doc.DocumentID,
				"title":               doc.Title,
				"html":                doc.HTML,
				"para_start":          paraStart,
				"para_end":            paraEnd,
			}
		}

		if catPub != nil {
			keySym := firstStr(fmt.Sprint(catPub["KeySymbol"]), fmt.Sprint(catPub["Symbol"]))
			issueTag, _ := catPub["IssueTagNumber"].(int)
			yr, _ := catPub["Year"].(int)
			cached := s.Store.FindCatalogEntry(targetLang, keySym, issueTag)
			var coverProxy *string
			if cached != nil && cached.CoverURL != nil {
				coverProxy = proxiedThumbPtr(cached.CoverURL)
			}
			title := firstStr(fmt.Sprint(catPub["IssueTitle"]), fmt.Sprint(catPub["ShortTitle"]), fmt.Sprint(catPub["Title"]))
			return map[string]interface{}{
				"kind":            "publication",
				"installed":       false,
				"href":            href,
				"langwritten":     targetLang,
				"meps_doc_id":     mepsDocID,
				"key_symbol":      keySym,
				"issue_tag":       issueTag,
				"title":           title,
				"year":            yr,
				"cover_proxy_url": coverProxy,
				"para_start":      paraStart,
				"para_end":        paraEnd,
			}
		}
	}

	return map[string]interface{}{
		"kind":       "unknown",
		"installed":  false,
		"href":       href,
		"data_video": dataVideo,
		"message":    "Could not recognize this link format automatically.",
	}
}

// ==================== Helpers ====================

func firstStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" && v != "<nil>" {
			return v
		}
	}
	return ""
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

func qRank(label string) int {
	var b strings.Builder
	for _, r := range label {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	v, _ := strconv.Atoi(b.String())
	return v
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, ferr := d.Info(); ferr == nil {
				total += fi.Size()
			}
		}
		return nil
	})
	return total
}

func formatDurationSec(sec float64) string {
	if sec <= 0 {
		return ""
	}
	total := int(sec + 0.5)
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// ==================== 8. Meeting Multimedia, Songs Picker & Yeartext ====================

// GetDocumentMedia extracts all local images from the JWPUB document and resolves all
// referenced videos and songs concurrently with live downloaded status.
func (s *Service) GetDocumentMedia(ctx context.Context, pubID, docID int) (map[string]interface{}, error) {
	pub, err := s.Store.GetPublication(pubID)
	if err != nil {
		return nil, err
	}
	assets, err := jwpub.GetDocumentMediaAssets(pub.DBPath, docID, pub.MediaURLPrefix)
	if err != nil {
		return nil, err
	}

	lang := firstStr(pub.Language, s.Store.GetLanguage(), "E")
	dlVids := s.Store.GetDownloadedVideosMap()
	dlAud := s.Store.GetDownloadedAudioMap()

	// Pre-warm song catalog once if any song is referenced
	var songMap map[int]SongItem
	hasSongRef := false
	for _, ref := range assets.MediaRefs {
		if ref.IsSong && ref.SongNumber > 0 {
			hasSongRef = true
			break
		}
	}
	if hasSongRef {
		if songs, serr := s.ListSongs(ctx, "video", lang); serr == nil && len(songs) > 0 {
			songMap = make(map[int]SongItem, len(songs))
			for _, sg := range songs {
				songMap[sg.SongNumber] = sg
			}
		}
	}

	mediaItems := make([]MeetingMediaItem, len(assets.MediaRefs))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup

	for i, ref := range assets.MediaRefs {
		wg.Add(1)
		go func(idx int, r jwpub.DocumentMediaRef) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			mediaItems[idx] = s.resolveDocumentMediaRef(ctx, r, lang, songMap, dlVids, dlAud)
		}(i, ref)
	}
	wg.Wait()

	return map[string]interface{}{
		"publication_id": pubID,
		"document_id":    docID,
		"title":          assets.Title,
		"langwritten":    lang,
		"images":         assets.Images,
		"media":          mediaItems,
	}, nil
}

func (s *Service) resolveDocumentMediaRef(
	ctx context.Context,
	ref jwpub.DocumentMediaRef,
	lang string,
	songMap map[int]SongItem,
	dlVids map[string]db.DownloadedVideo,
	dlAud map[string]db.DownloadedAudio,
) MeetingMediaItem {
	// 1. Song reference (prefer cached sjjm MP4 video with lyrics)
	if ref.IsSong && ref.SongNumber > 0 {
		if sg, ok := songMap[ref.SongNumber]; ok {
			return MeetingMediaItem{
				GUID:              sg.GUID,
				Title:             sg.Title,
				MediaType:         sg.MediaType,
				IsSong:            true,
				SongNumber:        sg.SongNumber,
				KeySymbol:         "sjjm",
				Track:             sg.SongNumber,
				Duration:          sg.Duration,
				DurationFormatted: sg.DurationFormatted,
				ThumbnailURL:      sg.ThumbnailURL,
				ThumbnailProxyURL: sg.ThumbnailProxyURL,
				SubtitlesURL:      sg.SubtitlesURL,
				SubtitlesProxyURL: sg.SubtitlesProxyURL,
				Files:             sg.Files,
				Downloaded:        sg.Downloaded,
				LocalURL:          sg.LocalURL,
				DownloadedQuality: sg.DownloadedQuality,
			}
		}
		// Fallback to instrumental MP3 if lyrics video unavailable
		if tr := s.GetSongAudio(ctx, ref.SongNumber, lang); tr != nil {
			item := MeetingMediaItem{
				GUID:              fmt.Sprintf("song-inst-%s-%03d", lang, ref.SongNumber),
				Title:             firstStr(tr.Title, fmt.Sprintf("Song %d", ref.SongNumber)),
				MediaType:         "audio",
				IsSong:            true,
				SongNumber:        ref.SongNumber,
				KeySymbol:         "sjjm",
				Track:             ref.SongNumber,
				Duration:          tr.Duration,
				DurationFormatted: formatDurationSec(tr.Duration),
				Files:             []downloader.MediatorFile{{Label: "MP3", URL: tr.URL, Filesize: tr.Filesize, Mimetype: "audio/mpeg"}},
			}
			if da, ok := dlAud[item.GUID]; ok {
				item.Downloaded = true
				item.LocalURL = da.LocalURL
			}
			return item
		}
	}

	dl, err := s.makeDownloader()
	if err != nil {
		return MeetingMediaItem{
			GUID:      fmt.Sprintf("ref-%s-%d", ref.KeySymbol, ref.Track),
			Title:     firstStr(ref.Label, ref.Caption, ref.KeySymbol, "Video"),
			MediaType: "video",
			Error:     err.Error(),
		}
	}

	// 2. Try Mediator by lank first if present
	if ref.Lank != "" {
		if med, merr := dl.GetMediatorMediaItem(ctx, ref.Lank, lang); merr == nil && med != nil && len(med.Files) > 0 {
			enriched := s.enrichMediaItem(*med, dlVids, dlAud)
			return MeetingMediaItem{
				GUID:              enriched.GUID,
				Title:             firstStr(enriched.Title, ref.Label, ref.Lank),
				MediaType:         firstStr(enriched.MediaType, "video"),
				KeySymbol:         ref.KeySymbol,
				Track:             ref.Track,
				Duration:          enriched.Duration,
				DurationFormatted: enriched.DurationFormatted,
				ThumbnailURL:      enriched.ThumbnailURL,
				ThumbnailProxyURL: enriched.ThumbnailProxyURL,
				SubtitlesURL:      enriched.SubtitlesURL,
				SubtitlesProxyURL: enriched.SubtitlesProxyURL,
				Files:             enriched.Files,
				Downloaded:        enriched.Downloaded,
				LocalURL:          enriched.LocalURL,
				DownloadedQuality: enriched.DownloadedQuality,
			}
		}
	}

	// 3. Query GETPUBMEDIALINKS by KeySymbol + Issue + Track or MepsDocumentId
	wantAudio := strings.HasPrefix(strings.ToLower(ref.MimeType), "audio/")
	fmtCode := "MP4"
	if wantAudio {
		fmtCode = "MP3"
	}
	q := downloader.MediaLinksQuery{
		Pub:         ref.KeySymbol,
		LangWritten: lang,
		FileFormat:  fmtCode,
	}
	if ref.IssueTagNumber > 0 {
		q.Issue = strconv.Itoa(ref.IssueTagNumber)
	}
	if ref.Track > 0 {
		t := ref.Track
		q.Track = &t
	}
	if ref.MepsDocumentID > 0 && q.Pub == "" {
		d := ref.MepsDocumentID
		q.DocID = &d
	}

	_, items, gerr := dl.GetAvailableFiles(ctx, q)
	if (gerr != nil || len(items) == 0) && q.Issue != "" {
		// Retry without issue tag (some videos are undated)
		q.Issue = ""
		_, items, gerr = dl.GetAvailableFiles(ctx, q)
	}
	if gerr == nil && len(items) > 0 {
		var files []downloader.MediatorFile
		var title, thumb, subURL string
		var dur float64
		for _, it := range items {
			if it.URL == "" {
				continue
			}
			if title == "" {
				title = it.Title
			}
			if thumb == "" {
				thumb = it.ThumbnailURL
			}
			if subURL == "" && it.SubtitlesURL != "" {
				subURL = it.SubtitlesURL
			}
			if dur == 0 {
				dur = it.Duration
			}
			lbl := firstStr(it.Label, fmtCode)
			if lbl == "0p" {
				lbl = fmtCode
			}
			mime := "video/mp4"
			if wantAudio {
				mime = "audio/mpeg"
			}
			files = append(files, downloader.MediatorFile{
				Label:    lbl,
				URL:      it.URL,
				Filesize: it.Filesize,
				Mimetype: mime,
			})
		}
		sort.Slice(files, func(i, j int) bool { return qRank(files[i].Label) > qRank(files[j].Label) })

		// Deduplicate labels (prefer non-subtitled/first per resolution)
		dedup := make([]downloader.MediatorFile, 0, len(files))
		seenLbl := map[string]bool{}
		for _, f := range files {
			if seenLbl[f.Label] {
				continue
			}
			seenLbl[f.Label] = true
			dedup = append(dedup, f)
		}

		// Also try to enrich thumbnail via Mediator lank constructed from pub+issue+track if thumb empty
		if thumb == "" && ref.KeySymbol != "" && ref.Track > 0 {
			lank := fmt.Sprintf("pub-%s_%d_VIDEO", ref.KeySymbol, ref.Track)
			if ref.IssueTagNumber > 0 {
				iss := strings.TrimSuffix(strconv.Itoa(ref.IssueTagNumber), "00")
				lank = fmt.Sprintf("pub-%s_%s_%d_VIDEO", ref.KeySymbol, iss, ref.Track)
			}
			if med, merr := dl.GetMediatorMediaItem(ctx, lank, lang); merr == nil && med != nil {
				if med.ThumbnailURL != "" {
					thumb = med.ThumbnailURL
				}
				if title == "" && med.Title != "" {
					title = med.Title
				}
			}
		}

		guid := fmt.Sprintf("pub-%s-%d-%d-%s", strings.ToLower(ref.KeySymbol), ref.IssueTagNumber, ref.Track, lang)
		if ref.MepsDocumentID > 0 && ref.KeySymbol == "" {
			guid = fmt.Sprintf("doc-%d-%s", ref.MepsDocumentID, lang)
		}
		mediaType := "video"
		if wantAudio {
			mediaType = "audio"
		}
		res := MeetingMediaItem{
			GUID:              guid,
			Title:             firstStr(title, ref.Label, ref.Caption, fmt.Sprintf("%s #%d", ref.KeySymbol, ref.Track)),
			MediaType:         mediaType,
			KeySymbol:         ref.KeySymbol,
			Track:             ref.Track,
			Duration:          dur,
			DurationFormatted: formatDurationSec(dur),
			ThumbnailURL:      thumb,
			ThumbnailProxyURL: proxiedThumbStr(thumb),
			SubtitlesURL:      subURL,
			SubtitlesProxyURL: proxiedSubtitlesStr(subURL),
			Files:             dedup,
		}
		if wantAudio {
			if da, ok := dlAud[guid]; ok {
				res.Downloaded = true
				res.LocalURL = da.LocalURL
			}
		} else {
			if dv, ok := dlVids[guid]; ok {
				res.Downloaded = true
				res.LocalURL = dv.LocalURL
				res.DownloadedQuality = dv.Quality
				if lv := localSidecarVTTURL(s.Paths.DataDir, dv.LocalPath); lv != "" {
					res.SubtitlesProxyURL = lv
				}
			}
		}
		return res
	}

	// 4. Fallback via ResolveArticleVideo if SourceHref was captured
	if ref.SourceHref != "" {
		if med := s.ResolveArticleVideo(ctx, ref.SourceHref, ref.SourceHref); med != nil {
			return MeetingMediaItem{
				GUID:              med.GUID,
				Title:             firstStr(med.Title, ref.Label, "Video"),
				MediaType:         firstStr(med.MediaType, "video"),
				KeySymbol:         ref.KeySymbol,
				Track:             ref.Track,
				Duration:          med.Duration,
				DurationFormatted: med.DurationFormatted,
				ThumbnailURL:      med.ThumbnailURL,
				ThumbnailProxyURL: med.ThumbnailProxyURL,
				SubtitlesURL:      med.SubtitlesURL,
				SubtitlesProxyURL: med.SubtitlesProxyURL,
				Files:             med.Files,
				Downloaded:        med.Downloaded,
				LocalURL:          med.LocalURL,
				DownloadedQuality: med.DownloadedQuality,
			}
		}
	}

	errMsg := "Media not found online"
	if gerr != nil {
		errMsg = gerr.Error()
	}
	return MeetingMediaItem{
		GUID:      fmt.Sprintf("unresolved-%s-%d-%d", ref.KeySymbol, ref.IssueTagNumber, ref.Track),
		Title:     firstStr(ref.Label, ref.Caption, ref.KeySymbol, ref.Lank, "Video"),
		MediaType: "video",
		KeySymbol: ref.KeySymbol,
		Track:     ref.Track,
		Error:     errMsg,
	}
}

// ListSongs returns the "Sing Out Joyfully" song catalog (1..161+) in the requested format:
//   - "video":        sjjm MP4 (Video with Lyrics)
//   - "instrumental": sjjm MP3 (Meeting Instrumental)
//   - "vocal":        sjjc MP3 (Vocal / Chorus, supplemented by Mediator `Vocal`)
func (s *Service) ListSongs(ctx context.Context, format, lang string) ([]SongItem, error) {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	fmtNorm := strings.ToLower(strings.TrimSpace(format))
	if fmtNorm != "instrumental" && fmtNorm != "vocal" {
		fmtNorm = "video"
	}

	cacheKey := lang + "|" + fmtNorm
	s.cacheMu.RLock()
	cached, ok := s.songsCache[cacheKey]
	s.cacheMu.RUnlock()

	var baseSongs []SongItem
	if ok && time.Since(cached.at) < 30*time.Minute && len(cached.songs) > 0 {
		baseSongs = make([]SongItem, len(cached.songs))
		copy(baseSongs, cached.songs)
	} else {
		dl, err := s.makeDownloader()
		if err != nil {
			return nil, err
		}
		pubCode := "sjjm"
		fileFmt := "MP4"
		mediaType := "video"
		mime := "video/mp4"
		switch fmtNorm {
		case "instrumental":
			pubCode = "sjjm"
			fileFmt = "MP3"
			mediaType = "audio"
			mime = "audio/mpeg"
		case "vocal":
			pubCode = "sjjc"
			fileFmt = "MP3"
			mediaType = "audio"
			mime = "audio/mpeg"
		}

		_, items, gerr := dl.GetAvailableFiles(ctx, downloader.MediaLinksQuery{
			Pub:         pubCode,
			LangWritten: lang,
			FileFormat:  fileFmt,
		})
		if gerr != nil && fmtNorm != "vocal" {
			return nil, gerr
		}

		byTrack := map[int]*SongItem{}
		seenLblByTrack := map[int]map[string]bool{}
		for _, it := range items {
			if it.Track == nil || *it.Track <= 0 || *it.Track >= 500 || it.URL == "" {
				continue
			}
			num := *it.Track
			sg, exists := byTrack[num]
			if !exists {
				sg = &SongItem{
					SongNumber:        num,
					GUID:              fmt.Sprintf("song-%s-%s-%03d", fmtNorm, lang, num),
					Title:             firstStr(it.Title, fmt.Sprintf("Song %d", num)),
					Format:            fmtNorm,
					MediaType:         mediaType,
					Duration:          it.Duration,
					DurationFormatted: formatDurationSec(it.Duration),
					ThumbnailURL:      it.ThumbnailURL,
					ThumbnailProxyURL: proxiedThumbStr(it.ThumbnailURL),
					SubtitlesURL:      it.SubtitlesURL,
					SubtitlesProxyURL: proxiedSubtitlesStr(it.SubtitlesURL),
				}
				byTrack[num] = sg
				seenLblByTrack[num] = map[string]bool{}
			}
			lbl := firstStr(it.Label, fileFmt)
			if lbl == "0p" {
				lbl = fileFmt
			}
			if !seenLblByTrack[num][lbl] {
				seenLblByTrack[num][lbl] = true
				sg.Files = append(sg.Files, downloader.MediatorFile{
					Label:    lbl,
					URL:      it.URL,
					Filesize: it.Filesize,
					Mimetype: mime,
				})
			}
		}

		// For vocal format, supplement missing songs from Mediator `Vocal` category
		if fmtNorm == "vocal" {
			if vocCat, verr := dl.GetMediatorCategory(ctx, "Vocal", lang); verr == nil && vocCat != nil {
				for _, m := range vocCat.Media {
					if len(m.Files) == 0 {
						continue
					}
					num := parseLeadingSongNum(m.Title)
					if num <= 0 {
						continue
					}
					if _, exists := byTrack[num]; !exists {
						byTrack[num] = &SongItem{
							SongNumber:        num,
							GUID:              fmt.Sprintf("song-vocal-%s-%03d", lang, num),
							Title:             m.Title,
							Format:            "vocal",
							MediaType:         "audio",
							Duration:          m.Duration,
							DurationFormatted: m.DurationFormatted,
							ThumbnailURL:      m.ThumbnailURL,
							ThumbnailProxyURL: proxiedThumbStr(m.ThumbnailURL),
							Files:             m.Files,
						}
					}
				}
			}
		}

		baseSongs = make([]SongItem, 0, len(byTrack))
		for _, sg := range byTrack {
			sort.Slice(sg.Files, func(i, j int) bool { return qRank(sg.Files[i].Label) > qRank(sg.Files[j].Label) })
			baseSongs = append(baseSongs, *sg)
		}
		sort.Slice(baseSongs, func(i, j int) bool { return baseSongs[i].SongNumber < baseSongs[j].SongNumber })

		s.cacheMu.Lock()
		s.songsCache[cacheKey] = cachedSongs{at: time.Now(), songs: baseSongs}
		s.cacheMu.Unlock()
	}

	// Overlay live offline downloaded status
	dlVids := s.Store.GetDownloadedVideosMap()
	dlAud := s.Store.GetDownloadedAudioMap()
	out := make([]SongItem, len(baseSongs))
	for i, sg := range baseSongs {
		if sg.MediaType == "video" {
			if dv, ok := dlVids[sg.GUID]; ok {
				sg.Downloaded = true
				sg.LocalURL = dv.LocalURL
				sg.DownloadedQuality = dv.Quality
			}
		} else {
			if da, ok := dlAud[sg.GUID]; ok {
				sg.Downloaded = true
				sg.LocalURL = da.LocalURL
			}
		}
		out[i] = sg
	}
	return out, nil
}

func parseLeadingSongNum(title string) int {
	t := strings.TrimSpace(title)
	var digits strings.Builder
	for _, r := range t {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		} else {
			break
		}
	}
	if digits.Len() == 0 {
		return 0
	}
	v, _ := strconv.Atoi(digits.String())
	if v > 300 {
		return 0
	}
	return v
}

// GetSong fetches a single song by number (1..161+) in the requested format.
func (s *Service) GetSong(ctx context.Context, songNum int, format, lang string) (*SongItem, error) {
	songs, err := s.ListSongs(ctx, format, lang)
	if err != nil {
		return nil, err
	}
	for i := range songs {
		if songs[i].SongNumber == songNum {
			return &songs[i], nil
		}
	}
	return nil, fmt.Errorf("song %d not found in format %s", songNum, format)
}

// GetYeartext resolves the current year's Yeartext from settings override, local `es{YY}`,
// or built-in defaults for the active language.
func (s *Service) GetYeartext(ctx context.Context, lang string, year int) YeartextInfo {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	if year <= 0 {
		year = time.Now().Year()
	}
	settings := s.Store.GetSettings()
	fontSize := 54
	if fs, err := strconv.Atoi(strings.TrimSpace(settings["yeartext_font_size"])); err == nil && fs >= 24 && fs <= 120 {
		fontSize = fs
	}

	customTextKey := fmt.Sprintf("yeartext_custom_text_%s_%d", lang, year)
	customCiteKey := fmt.Sprintf("yeartext_custom_citation_%s_%d", lang, year)
	if ct := strings.TrimSpace(settings[customTextKey]); ct != "" {
		return YeartextInfo{
			Year:        year,
			LangWritten: lang,
			Text:        ct,
			Citation:    strings.TrimSpace(settings[customCiteKey]),
			FontSize:    fontSize,
			IsCustom:    true,
			Source:      "custom",
		}
	}

	// Auto-extract from local `es{YY}`
	esSym := fmt.Sprintf("es%02d", year%100)
	if pub := s.Store.FindLocalPublication(esSym, "", lang); pub != nil {
		if txt, cite, err := jwpub.ExtractYeartextFromES(pub.DBPath); err == nil && txt != "" {
			return YeartextInfo{
				Year:        year,
				LangWritten: lang,
				Text:        txt,
				Citation:    cite,
				FontSize:    fontSize,
				IsCustom:    false,
				Source:      esSym,
			}
		}
	}

	// Built-in defaults if es{YY} is not yet downloaded
	txt, cite := defaultYeartext(lang, year)
	return YeartextInfo{
		Year:        year,
		LangWritten: lang,
		Text:        txt,
		Citation:    cite,
		FontSize:    fontSize,
		IsCustom:    false,
		Source:      "default",
	}
}

func defaultYeartext(lang string, year int) (string, string) {
	code := strings.ToUpper(strings.TrimSpace(lang))
	if year == 2025 {
		if code == "U" {
			return "«Воздайте Иегове славу, достойную его имени»", "Псалом 96:8"
		}
		return "“Give Jehovah the glory due his name.”", "Psalm 96:8"
	}
	// 2026 default
	switch code {
	case "U":
		return "«Счастливы те, кто стремится утолить свой духовный голод»", "Матфея 5:3"
	case "S":
		return "“Felices los que reconocen sus necesidades espirituales”", "Mateo 5:3"
	case "X":
		return "„Glücklich sind die, denen bewusst ist, dass sie Gott brauchen“", "Matthäus 5:3"
	case "F":
		return "« Heureux ceux qui sont conscients de leurs besoins spirituels »", "Matthieu 5:3"
	default:
		return "“Happy are those conscious of their spiritual need.”", "Matthew 5:3"
	}
}

// SaveYeartext persists a custom Yeartext override (or resets to auto) and font size in settings.
func (s *Service) SaveYeartext(ctx context.Context, lang string, year int, text, citation string, fontSize int, reset bool) YeartextInfo {
	if strings.TrimSpace(lang) == "" {
		lang = s.Store.GetLanguage()
	}
	if year <= 0 {
		year = time.Now().Year()
	}
	customTextKey := fmt.Sprintf("yeartext_custom_text_%s_%d", lang, year)
	customCiteKey := fmt.Sprintf("yeartext_custom_citation_%s_%d", lang, year)

	if reset {
		_ = s.Store.SetSetting(customTextKey, "")
		_ = s.Store.SetSetting(customCiteKey, "")
	} else {
		if strings.TrimSpace(text) != "" {
			_ = s.Store.SetSetting(customTextKey, strings.TrimSpace(text))
			_ = s.Store.SetSetting(customCiteKey, strings.TrimSpace(citation))
		}
	}
	if fontSize >= 24 && fontSize <= 120 {
		_ = s.Store.SetSetting("yeartext_font_size", strconv.Itoa(fontSize))
	}
	return s.GetYeartext(ctx, lang, year)
}
