// Package downloader provides an HTTP/HTTPS and SOCKS5 proxy-aware client for jw.org APIs
// using Go standard net/http + golang.org/x/net/proxy (100% pure Go, CGO_ENABLED=0).
// Supports GETPUBMEDIALINKS, Mediator v1 Video/Audio API, Catalog v4 streaming gzip decompression,
// atomic `.part` file downloads with progress tracking, and context.Context cancellation.
package downloader

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/net/proxy"
)

const (
	GetPubMediaLinksURL  = "https://b.jw-cdn.org/apis/pub-media/GETPUBMEDIALINKS"
	MediatorCategoryURL  = "https://b.jw-cdn.org/apis/mediator/v1/categories/%s/%s?detailed=1"
	MediatorMediaItemURL = "https://b.jw-cdn.org/apis/mediator/v1/media-items/%s/%s"
	CatalogManifestURL   = "https://app.jw-cdn.org/catalogs/publications/v4/manifest.json"
	CatalogDBURLTemplate = "https://app.jw-cdn.org/catalogs/publications/v4/%s/catalog.db.gz"
	CatalogImageBaseURL  = "https://app.jw-cdn.org/catalogs/publications/"
	DefaultUserAgent     = "JW-Reader/1.0 (Go Cross-Platform Client)"
)

var allowedImageHosts = []string{"jw-cdn.org", "akamaihd.net", "jw.org"}

// ProgressCallback receives (downloadedBytes, totalBytes). totalBytes is -1 if unknown.
type ProgressCallback func(downloaded, total int64)

// DownloadStatus describes an active or recently completed download for UI progress display.
type DownloadStatus struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Downloaded int64   `json:"downloaded"`
	Total      int64   `json:"total"`
	Percent    float64 `json:"percent"`
	State      string  `json:"state"` // "downloading", "done", "error", "cancelled"
	Error      string  `json:"error,omitempty"`
	UpdatedAt  int64   `json:"updated_at"`
}

// ProgressTracker tracks concurrent download progress safely across goroutines.
type ProgressTracker struct {
	mu    sync.RWMutex
	items map[string]*DownloadStatus
}

// NewProgressTracker creates a thread-safe progress tracker.
func NewProgressTracker() *ProgressTracker {
	return &ProgressTracker{items: map[string]*DownloadStatus{}}
}

func (pt *ProgressTracker) Start(id, label string) {
	if pt == nil || id == "" {
		return
	}
	pt.mu.Lock()
	pt.items[id] = &DownloadStatus{
		ID:        id,
		Label:     label,
		State:     "downloading",
		UpdatedAt: time.Now().Unix(),
	}
	pt.mu.Unlock()
}

func (pt *ProgressTracker) Update(id string, downloaded, total int64) {
	if pt == nil || id == "" {
		return
	}
	pt.mu.Lock()
	if st, ok := pt.items[id]; ok {
		st.Downloaded = downloaded
		st.Total = total
		if total > 0 {
			st.Percent = float64(downloaded) * 100.0 / float64(total)
		}
		st.UpdatedAt = time.Now().Unix()
	}
	pt.mu.Unlock()
}

func (pt *ProgressTracker) Finish(id string, err error) {
	if pt == nil || id == "" {
		return
	}
	pt.mu.Lock()
	if st, ok := pt.items[id]; ok {
		if err == nil {
			st.State = "done"
			st.Percent = 100
		} else if errors.Is(err, context.Canceled) {
			st.State = "cancelled"
			st.Error = err.Error()
		} else {
			st.State = "error"
			st.Error = err.Error()
		}
		st.UpdatedAt = time.Now().Unix()
	}
	pt.mu.Unlock()
}

// Snapshot returns active downloads and recently finished entries (within 60s).
func (pt *ProgressTracker) Snapshot() []DownloadStatus {
	if pt == nil {
		return []DownloadStatus{}
	}
	now := time.Now().Unix()
	pt.mu.Lock()
	defer pt.mu.Unlock()
	out := make([]DownloadStatus, 0, len(pt.items))
	for k, v := range pt.items {
		if v.State != "downloading" && now-v.UpdatedAt > 60 {
			delete(pt.items, k)
			continue
		}
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out
}

// MediaLinksQuery holds parameters for GETPUBMEDIALINKS.
type MediaLinksQuery struct {
	Pub         string
	LangWritten string
	Issue       string
	FileFormat  string
	BookNum     *int
	Track       *int
	DocID       *int
}

// MediaFileItem represents a single file returned by GETPUBMEDIALINKS.
type MediaFileItem struct {
	Title        string  `json:"title"`
	FileFormat   string  `json:"file_format"`
	URL          string  `json:"url"`
	Filesize     int64   `json:"filesize"`
	Checksum     string  `json:"checksum"`
	Mimetype     string  `json:"mimetype"`
	Track        *int    `json:"track"`
	Duration     float64 `json:"duration"`
	DocID        *int    `json:"docid"`
	Label        string  `json:"label"`
	ThumbnailURL string  `json:"thumbnail_url,omitempty"`
	SubtitlesURL string  `json:"subtitles_url,omitempty"`
}

// MediatorFile represents a single progressive MP4/MP3 stream in Mediator v1.
type MediatorFile struct {
	Label    string `json:"label"`
	URL      string `json:"url"`
	Filesize int64  `json:"filesize"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
	Mimetype string `json:"mimetype"`
}

// MediatorMediaItem represents a normalized video or audio item from Mediator v1.
type MediatorMediaItem struct {
	GUID              string         `json:"guid"`
	NaturalKey        string         `json:"natural_key"`
	MediaType         string         `json:"media_type"`
	Title             string         `json:"title"`
	Description       string         `json:"description"`
	Duration          float64        `json:"duration"`
	DurationFormatted string         `json:"duration_formatted"`
	FirstPublished    string         `json:"first_published"`
	ThumbnailURL      string         `json:"thumbnail_url"`
	ThumbnailProxyURL string         `json:"thumbnail_proxy_url,omitempty"`
	SubtitlesURL      string         `json:"subtitles_url,omitempty"`
	SubtitlesProxyURL string         `json:"subtitles_proxy_url,omitempty"`
	Files             []MediatorFile `json:"files"`
	Downloaded        bool           `json:"downloaded"`
	LocalURL          string         `json:"local_url,omitempty"`
	DownloadedQuality string         `json:"downloaded_quality,omitempty"`
	AlbumTitle        string         `json:"album_title,omitempty"`
	Filesize          int64          `json:"filesize,omitempty"`
	LangWritten       string         `json:"langwritten,omitempty"`
	LangBadge         string         `json:"lang_badge,omitempty"`
}

// MediatorSubcategory represents a subcategory folder/album tile in Mediator v1.
type MediatorSubcategory struct {
	Key               string `json:"key"`
	Name              string `json:"name"`
	Type              string `json:"type"`
	Description       string `json:"description"`
	ThumbnailURL      string `json:"thumbnail_url"`
	ThumbnailProxyURL string `json:"thumbnail_proxy_url,omitempty"`
	MediaCount        int    `json:"media_count"`
}

// MediatorCategory represents a normalized category response from Mediator v1.
type MediatorCategory struct {
	LangWritten       string                `json:"langwritten,omitempty"`
	Key               string                `json:"key"`
	Name              string                `json:"name"`
	Type              string                `json:"type"`
	Description       string                `json:"description"`
	ThumbnailURL      string                `json:"thumbnail_url"`
	ThumbnailProxyURL string                `json:"thumbnail_proxy_url,omitempty"`
	Subcategories     []MediatorSubcategory `json:"subcategories"`
	Media             []MediatorMediaItem   `json:"media"`
}

// Client wraps net/http.Client with transparent HTTP/HTTPS and SOCKS5 proxy routing.
type Client struct {
	DownloadDir string
	ProxyURL    string
	HTTP        *http.Client
	StreamHTTP  *http.Client
}

// NewClient constructs a proxy-aware HTTP client supporting http://, https://, socks5://, and socks5h://.
func NewClient(downloadDir, proxyURL string, timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	if downloadDir != "" {
		_ = os.MkdirAll(downloadDir, 0o755)
	}

	transport, err := buildTransport(strings.TrimSpace(proxyURL))
	if err != nil {
		return nil, err
	}

	return &Client{
		DownloadDir: downloadDir,
		ProxyURL:    strings.TrimSpace(proxyURL),
		HTTP: &http.Client{
			Transport: transport,
			Timeout:   timeout,
		},
		// StreamHTTP has no overall deadline so large files rely on context cancellation
		StreamHTTP: &http.Client{
			Transport: transport,
			Timeout:   0,
		},
	}, nil
}

func buildTransport(rawProxy string) (*http.Transport, error) {
	dialer := &net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}

	if rawProxy == "" {
		tr.Proxy = http.ProxyFromEnvironment
		return tr, nil
	}

	u, err := url.Parse(rawProxy)
	if err != nil {
		return nil, fmt.Errorf("invalid proxy URL %q: %w", rawProxy, err)
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https":
		tr.Proxy = http.ProxyURL(u)
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if u.User != nil {
			pw, _ := u.User.Password()
			auth = &proxy.Auth{
				User:     u.User.Username(),
				Password: pw,
			}
		}
		socksDialer, err := proxy.SOCKS5("tcp", u.Host, auth, dialer)
		if err != nil {
			return nil, fmt.Errorf("failed to initialize SOCKS5 proxy %q: %w", rawProxy, err)
		}
		if ctxDialer, ok := socksDialer.(proxy.ContextDialer); ok {
			tr.DialContext = ctxDialer.DialContext
		} else {
			tr.DialContext = func(_ context.Context, network, addr string) (net.Conn, error) {
				return socksDialer.Dial(network, addr)
			}
		}
		tr.Proxy = nil
	default:
		return nil, fmt.Errorf("unsupported proxy scheme %q (use http://, https://, or socks5://)", scheme)
	}

	return tr, nil
}

// GetJSON performs an HTTP GET and decodes JSON into dst.
func (c *Client) GetJSON(ctx context.Context, targetURL string, dst interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, targetURL, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// DownloadFile streams rawURL to `<destPath>.part`, reports progress, honors ctx cancellation,
// and atomically renames to destPath upon completion.
func (c *Client) DownloadFile(ctx context.Context, rawURL, destPath string, onProgress ProgressCallback) (string, error) {
	if destPath == "" {
		u, _ := url.Parse(rawURL)
		fname := "download.bin"
		if u != nil {
			base := filepath.Base(u.Path)
			if base != "" && base != "/" && base != "." {
				fname = base
			}
		}
		destPath = filepath.Join(c.DownloadDir, fname)
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return "", err
	}

	partPath := destPath + ".part"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)

	resp, err := c.StreamHTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("download HTTP %d for %s", resp.StatusCode, rawURL)
	}

	f, err := os.Create(partPath)
	if err != nil {
		return "", err
	}

	buf := make([]byte, 64*1024)
	var downloaded int64
	total := resp.ContentLength
	var copyErr error

	for {
		if err := ctx.Err(); err != nil {
			copyErr = err
			break
		}
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			wn, werr := f.Write(buf[:n])
			downloaded += int64(wn)
			if onProgress != nil {
				onProgress(downloaded, total)
			}
			if werr != nil {
				copyErr = werr
				break
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			copyErr = rerr
			break
		}
	}

	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(partPath)
		return "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(partPath)
		return "", closeErr
	}

	// Atomic replace (on Windows remove target first if rename encounters existing file)
	if err := os.Rename(partPath, destPath); err != nil {
		_ = os.Remove(destPath)
		if err2 := os.Rename(partPath, destPath); err2 != nil {
			_ = os.Remove(partPath)
			return "", err2
		}
	}
	return destPath, nil
}

// ==================== GETPUBMEDIALINKS ====================

// GetAvailableFiles queries GETPUBMEDIALINKS and returns parsed MediaFileItem objects + pubName.
func (c *Client) GetAvailableFiles(ctx context.Context, q MediaLinksQuery) (string, []MediaFileItem, error) {
	lang := strings.TrimSpace(q.LangWritten)
	if lang == "" {
		lang = "E"
	}
	params := url.Values{}
	params.Set("output", "json")
	params.Set("langwritten", lang)
	params.Set("alllangs", "0")
	params.Set("txtCMSLang", lang)
	if strings.TrimSpace(q.Pub) != "" {
		params.Set("pub", strings.TrimSpace(q.Pub))
	}
	if q.DocID != nil {
		params.Set("docid", strconv.Itoa(*q.DocID))
	}
	if issue := strings.TrimSpace(q.Issue); issue != "" && issue != "0" {
		if len(issue) == 8 && strings.HasSuffix(issue, "00") {
			issue = issue[:6]
		}
		params.Set("issue", issue)
	}
	if strings.TrimSpace(q.FileFormat) != "" {
		params.Set("fileformat", strings.ToUpper(strings.TrimSpace(q.FileFormat)))
	}
	if q.BookNum != nil {
		params.Set("booknum", strconv.Itoa(*q.BookNum))
	}
	if q.Track != nil {
		params.Set("track", strconv.Itoa(*q.Track))
	}

	targetURL := GetPubMediaLinksURL + "?" + params.Encode()
	var payload map[string]interface{}
	if err := c.GetJSON(ctx, targetURL, &payload); err != nil {
		return "", nil, err
	}

	pubName, _ := payload["pubName"].(string)
	filesRoot, _ := payload["files"].(map[string]interface{})
	if len(filesRoot) == 0 {
		return pubName, nil, nil
	}

	var langBlock map[string]interface{}
	if lb, ok := filesRoot[lang].(map[string]interface{}); ok {
		langBlock = lb
	} else {
		for _, v := range filesRoot {
			if lb, ok := v.(map[string]interface{}); ok {
				langBlock = lb
				break
			}
		}
	}
	if langBlock == nil {
		return pubName, nil, nil
	}

	targetFmt := strings.ToUpper(strings.TrimSpace(q.FileFormat))
	var items []MediaFileItem

	for fmtName, rawEntries := range langBlock {
		if targetFmt != "" && !strings.EqualFold(fmtName, targetFmt) {
			continue
		}
		entries, ok := rawEntries.([]interface{})
		if !ok {
			continue
		}
		for _, rawEntry := range entries {
			entry, ok := rawEntry.(map[string]interface{})
			if !ok {
				continue
			}
			fileInfo, _ := entry["file"].(map[string]interface{})
			fileURL, _ := fileInfo["url"].(string)
			if fileURL == "" {
				continue
			}
			title, _ := entry["title"].(string)
			if title == "" {
				title = pubName
			}
			if title == "" {
				title = "Untitled"
			}
			checksum, _ := fileInfo["checksum"].(string)
			mime, _ := entry["mimetype"].(string)
			label, _ := entry["label"].(string)
			thumbURL := ""
			if ti, ok := entry["trackImage"].(map[string]interface{}); ok {
				thumbURL, _ = ti["url"].(string)
			}
			if thumbURL == "" {
				if pi, ok := payload["pubImage"].(map[string]interface{}); ok {
					thumbURL, _ = pi["url"].(string)
				}
			}
			subURL := ""
			if subMap, ok := entry["subtitles"].(map[string]interface{}); ok {
				subURL, _ = subMap["url"].(string)
			}

			items = append(items, MediaFileItem{
				Title:        title,
				FileFormat:   strings.ToUpper(fmtName),
				URL:          fileURL,
				Filesize:     jsonInt64(entry["filesize"]),
				Checksum:     checksum,
				Mimetype:     mime,
				Track:        jsonOptInt(entry["track"]),
				Duration:     jsonFloat64(entry["duration"]),
				DocID:        jsonOptInt(entry["docid"]),
				Label:        label,
				ThumbnailURL: thumbURL,
				SubtitlesURL: subURL,
			})
		}
	}
	return pubName, items, nil
}

// ==================== Mediator v1 Video / Audio API ====================

func pickBestMediaThumb(images map[string]interface{}) string {
	if images == nil {
		return ""
	}
	for _, aspect := range []string{"wss", "wsr", "lsr", "sqr", "sqs", "pnr"} {
		grp, ok := images[aspect].(map[string]interface{})
		if !ok {
			continue
		}
		for _, sz := range []string{"md", "lg", "sm", "xs"} {
			if u, ok := grp[sz].(string); ok && u != "" {
				return u
			}
		}
	}
	return ""
}

func qualityRank(label string) int {
	var digits strings.Builder
	for _, r := range label {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		}
	}
	if digits.Len() == 0 {
		return 0
	}
	v, _ := strconv.Atoi(digits.String())
	return v
}

func normalizeMediatorItem(raw map[string]interface{}) *MediatorMediaItem {
	rawFiles, _ := raw["files"].([]interface{})
	mType := strings.ToLower(jsonString(raw["type"]))
	if mType == "" {
		mType = "video"
	}
	isAudio := mType == "audio"

	var filesOut []MediatorFile
	subtitlesURL := ""
	seen := map[string]bool{}
	for _, rf := range rawFiles {
		f, ok := rf.(map[string]interface{})
		if !ok {
			continue
		}
		if subtitlesURL == "" {
			if subMap, ok := f["subtitles"].(map[string]interface{}); ok {
				subtitlesURL = strings.TrimSpace(jsonString(subMap["url"]))
			}
		}
		progURL := jsonString(f["progressiveDownloadURL"])
		if progURL == "" {
			continue
		}
		mime := jsonString(f["mimetype"])
		if mime == "" {
			if isAudio {
				mime = "audio/mpeg"
			} else {
				mime = "video/mp4"
			}
		}
		if strings.Contains(strings.ToLower(mime), "audio") {
			isAudio = true
		}
		label := strings.TrimSpace(jsonString(f["label"]))
		if label == "" {
			if isAudio {
				label = "MP3"
			} else {
				label = "MP4"
			}
		}
		dedup := label
		if isAudio {
			dedup = label + ":" + progURL
		}
		if seen[dedup] {
			continue
		}
		seen[dedup] = true
		filesOut = append(filesOut, MediatorFile{
			Label:    label,
			URL:      progURL,
			Filesize: jsonInt64(f["filesize"]),
			Width:    int(jsonInt64(f["frameWidth"])),
			Height:   int(jsonInt64(f["frameHeight"])),
			Mimetype: mime,
		})
	}
	if len(filesOut) == 0 {
		return nil
	}
	if !isAudio {
		sort.Slice(filesOut, func(i, j int) bool {
			return qualityRank(filesOut[i].Label) > qualityRank(filesOut[j].Label)
		})
	}

	guid := jsonString(raw["guid"])
	nk := jsonString(raw["naturalKey"])
	if guid == "" {
		guid = nk
	}
	title := jsonString(raw["title"])
	if title == "" {
		if isAudio {
			title = "Audio"
		} else {
			title = "Video"
		}
	}
	durFmt := jsonString(raw["durationFormattedHHMM"])
	if durFmt == "" {
		durFmt = jsonString(raw["durationFormattedMinSec"])
	}
	imgs, _ := raw["images"].(map[string]interface{})
	mt := "video"
	if isAudio {
		mt = "audio"
	}

	return &MediatorMediaItem{
		GUID:              guid,
		NaturalKey:        nk,
		MediaType:         mt,
		Title:             title,
		Description:       jsonString(raw["description"]),
		Duration:          jsonFloat64(raw["duration"]),
		DurationFormatted: durFmt,
		FirstPublished:    jsonString(raw["firstPublished"]),
		ThumbnailURL:      pickBestMediaThumb(imgs),
		SubtitlesURL:      subtitlesURL,
		Files:             filesOut,
	}
}

// GetMediatorCategory fetches a Mediator v1 Video or Audio category tree.
func (c *Client) GetMediatorCategory(ctx context.Context, categoryKey, lang string) (*MediatorCategory, error) {
	if strings.TrimSpace(lang) == "" {
		lang = "E"
	}
	if strings.TrimSpace(categoryKey) == "" {
		categoryKey = "VideoOnDemand"
	}
	targetURL := fmt.Sprintf(MediatorCategoryURL, url.PathEscape(lang), url.PathEscape(categoryKey))
	var payload map[string]interface{}
	if err := c.GetJSON(ctx, targetURL, &payload); err != nil {
		return nil, err
	}

	cat, _ := payload["category"].(map[string]interface{})
	if cat == nil {
		cat = map[string]interface{}{}
	}

	mediaItems := []MediatorMediaItem{}
	if rawMedia, ok := cat["media"].([]interface{}); ok {
		for _, rm := range rawMedia {
			if m, ok := rm.(map[string]interface{}); ok {
				if norm := normalizeMediatorItem(m); norm != nil {
					mediaItems = append(mediaItems, *norm)
				}
			}
		}
	}

	subcats := []MediatorSubcategory{}
	if rawSubs, ok := cat["subcategories"].([]interface{}); ok {
		for _, rs := range rawSubs {
			sc, ok := rs.(map[string]interface{})
			if !ok {
				continue
			}
			scImgs, _ := sc["images"].(map[string]interface{})
			scThumb := pickBestMediaThumb(scImgs)
			scMedia, _ := sc["media"].([]interface{})
			if scThumb == "" && len(scMedia) > 0 {
				if firstM, ok := scMedia[0].(map[string]interface{}); ok {
					fiImgs, _ := firstM["images"].(map[string]interface{})
					scThumb = pickBestMediaThumb(fiImgs)
				}
			}
			scKey := jsonString(sc["key"])
			scName := jsonString(sc["name"])
			if scName == "" {
				scName = scKey
			}
			scType := jsonString(sc["type"])
			if scType == "" {
				scType = "container"
			}
			subcats = append(subcats, MediatorSubcategory{
				Key:          scKey,
				Name:         scName,
				Type:         scType,
				Description:  jsonString(sc["description"]),
				ThumbnailURL: scThumb,
				MediaCount:   len(scMedia),
			})
		}
	}

	catImgs, _ := cat["images"].(map[string]interface{})
	catThumb := pickBestMediaThumb(catImgs)
	if catThumb == "" && len(mediaItems) > 0 {
		catThumb = mediaItems[0].ThumbnailURL
	}
	catKey := jsonString(cat["key"])
	if catKey == "" {
		catKey = categoryKey
	}
	catName := jsonString(cat["name"])
	if catName == "" {
		catName = categoryKey
	}
	catType := jsonString(cat["type"])
	if catType == "" {
		catType = "container"
	}

	return &MediatorCategory{
		LangWritten:   lang,
		Key:           catKey,
		Name:          catName,
		Type:          catType,
		Description:   jsonString(cat["description"]),
		ThumbnailURL:  catThumb,
		Subcategories: subcats,
		Media:         mediaItems,
	}, nil
}

// GetMediatorMediaItem fetches a single media item by languageAgnosticNaturalKey (`lank`).
func (c *Client) GetMediatorMediaItem(ctx context.Context, lank, lang string) (*MediatorMediaItem, error) {
	if strings.TrimSpace(lang) == "" {
		lang = "E"
	}
	targetURL := fmt.Sprintf(MediatorMediaItemURL, url.PathEscape(lang), url.PathEscape(strings.TrimSpace(lank)))
	var payload map[string]interface{}
	if err := c.GetJSON(ctx, targetURL, &payload); err != nil {
		return nil, err
	}
	list, _ := payload["media"].([]interface{})
	if len(list) == 0 {
		return nil, nil
	}
	if first, ok := list[0].(map[string]interface{}); ok {
		return normalizeMediatorItem(first), nil
	}
	return nil, nil
}

// ==================== Catalog v4 Manifest & Streaming Gzip Decompression ====================

// FetchCatalogManifest retrieves the current catalog v4 revision hash.
func (c *Client) FetchCatalogManifest(ctx context.Context) (string, error) {
	var manifest struct {
		Current string `json:"current"`
	}
	if err := c.GetJSON(ctx, CatalogManifestURL, &manifest); err != nil {
		return "", err
	}
	if strings.TrimSpace(manifest.Current) == "" {
		return "", errors.New("empty current revision in catalog manifest")
	}
	return strings.TrimSpace(manifest.Current), nil
}

// DownloadCatalogDB downloads `catalog.db.gz` and streams gzip decompression into a temporary
// file (never loading the archive into RAM), then atomically replaces `cacheDir/catalog.db`.
func (c *Client) DownloadCatalogDB(ctx context.Context, cacheDir, revision string, onProgress ProgressCallback) (string, string, error) {
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", "", err
	}
	if revision == "" {
		var err error
		revision, err = c.FetchCatalogManifest(ctx)
		if err != nil {
			return "", "", err
		}
	}

	dbPath := filepath.Join(cacheDir, "catalog.db")
	revFile := filepath.Join(cacheDir, "catalog.rev")
	if fi, err := os.Stat(dbPath); err == nil && fi.Size() > 0 {
		if b, rerr := os.ReadFile(revFile); rerr == nil && strings.TrimSpace(string(b)) == revision {
			return revision, dbPath, nil
		}
	}

	gzURL := fmt.Sprintf(CatalogDBURLTemplate, revision)
	gzPath := filepath.Join(cacheDir, "catalog.db.gz")
	if _, err := c.DownloadFile(ctx, gzURL, gzPath, onProgress); err != nil {
		return "", "", err
	}
	defer os.Remove(gzPath)

	srcFile, err := os.Open(gzPath)
	if err != nil {
		return "", "", err
	}
	defer srcFile.Close()

	gzReader, err := gzip.NewReader(srcFile)
	if err != nil {
		return "", "", fmt.Errorf("gzip open failed: %w", err)
	}
	defer gzReader.Close()

	tmpDB := filepath.Join(cacheDir, "catalog.db.tmp")
	dstFile, err := os.Create(tmpDB)
	if err != nil {
		return "", "", err
	}

	// Stream decompress in 1 MB chunks without loading archive into memory
	buf := make([]byte, 1024*1024)
	var copyErr error
	for {
		if err := ctx.Err(); err != nil {
			copyErr = err
			break
		}
		n, rerr := gzReader.Read(buf)
		if n > 0 {
			if _, werr := dstFile.Write(buf[:n]); werr != nil {
				copyErr = werr
				break
			}
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			copyErr = rerr
			break
		}
	}
	closeErr := dstFile.Close()
	if copyErr != nil {
		_ = os.Remove(tmpDB)
		return "", "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpDB)
		return "", "", closeErr
	}

	if err := os.Rename(tmpDB, dbPath); err != nil {
		_ = os.Remove(dbPath)
		if err2 := os.Rename(tmpDB, dbPath); err2 != nil {
			_ = os.Remove(tmpDB)
			return "", "", err2
		}
	}
	_ = os.WriteFile(revFile, []byte(revision), 0o644)
	return revision, dbPath, nil
}

// FetchCachedImage downloads a CDN thumbnail from allowed JW hosts and caches it on disk.
func (c *Client) FetchCachedImage(ctx context.Context, rawURL, cacheDir string) (string, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", "", errors.New("invalid thumbnail URL")
	}
	host := strings.ToLower(u.Hostname())
	allowed := false
	for _, suffix := range allowedImageHosts {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", "", fmt.Errorf("disallowed thumbnail host: %s", host)
	}

	_ = os.MkdirAll(cacheDir, 0o755)
	sum := sha256.Sum256([]byte(rawURL))
	hashHex := hex.EncodeToString(sum[:16])

	ext := strings.ToLower(filepath.Ext(u.Path))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		ext = ".jpg"
	}
	cachedPath := filepath.Join(cacheDir, hashHex+ext)
	mimeType := mimeByExt(ext)

	if fi, err := os.Stat(cachedPath); err == nil && fi.Size() > 0 {
		return cachedPath, mimeType, nil
	}

	if _, err := c.DownloadFile(ctx, rawURL, cachedPath, nil); err != nil {
		return "", "", err
	}
	return cachedPath, mimeType, nil
}

func mimeByExt(ext string) string {
	switch ext {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	default:
		return "image/jpeg"
	}
}

// FetchCachedSubtitles fetches and caches a WebVTT (.vtt) subtitle track from allowed JW hosts.
func (c *Client) FetchCachedSubtitles(ctx context.Context, rawURL, cacheDir string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid subtitles URL")
	}
	host := strings.ToLower(u.Hostname())
	allowed := false
	for _, h := range allowedImageHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			allowed = true
			break
		}
	}
	if !allowed {
		return "", fmt.Errorf("subtitles host not allowed: %s", host)
	}
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(rawURL))
	target := filepath.Join(cacheDir, hex.EncodeToString(sum[:16])+".vtt")
	if fi, err := os.Stat(target); err == nil && fi.Size() > 0 {
		return target, nil
	}
	saved, err := c.DownloadFile(ctx, rawURL, target, nil)
	if err != nil {
		return "", err
	}
	return saved, nil
}

func jsonString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func jsonInt64(v interface{}) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

func jsonFloat64(v interface{}) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case json.Number:
		n, _ := x.Float64()
		return n
	default:
		return 0
	}
}

func jsonOptInt(v interface{}) *int {
	if v == nil {
		return nil
	}
	n := int(jsonInt64(v))
	if n == 0 {
		switch x := v.(type) {
		case float64:
			if x == 0 {
				return &n
			}
		case int:
			if x == 0 {
				return &n
			}
		default:
			return nil
		}
	}
	return &n
}
