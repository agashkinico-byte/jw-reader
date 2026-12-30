// Package downloader provides an HTTP/HTTPS and SOCKS5 proxy-aware client for jw.org APIs
// using Go standard net/http + golang.org/x/net/proxy (100% pure Go, CGO_ENABLED=0).
package downloader

import (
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
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

const (
	GetPubMediaLinksURL   = "https://b.jw-cdn.org/apis/pub-media/GETPUBMEDIALINKS"
	MediatorCategoryURL   = "https://b.jw-cdn.org/apis/mediator/v1/categories/%s/%s?detailed=1"
	MediatorMediaItemURL  = "https://b.jw-cdn.org/apis/mediator/v1/media-items/%s/%s"
	CatalogManifestURL    = "https://app.jw-cdn.org/catalogs/publications/v4/manifest.json"
	CatalogDBURLTemplate  = "https://app.jw-cdn.org/catalogs/publications/v4/%s/catalog.db.gz"
	CatalogImageBaseURL   = "https://app.jw-cdn.org/catalogs/publications/"
	DefaultUserAgent      = "JW-Reader/1.0 (Go Cross-Platform Client)"
)

var allowedImageHosts = []string{"jw-cdn.org", "akamaihd.net", "jw.org"}

// Client wraps net/http.Client with transparent HTTP/HTTPS and SOCKS5 proxy routing.
type Client struct {
	DownloadDir string
	ProxyURL    string
	HTTP        *http.Client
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

// GetJSON performs an HTTP GET and decodes the JSON response into dst.
func (c *Client) GetJSON(ctx context.Context, targetURL string, dst any) error {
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

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", DefaultUserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("thumbnail HTTP %d", resp.StatusCode)
	}

	tmpPath := cachedPath + ".part"
	f, err := os.Create(tmpPath)
	if err != nil {
		return "", "", err
	}
	_, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return "", "", closeErr
	}
	if err := os.Rename(tmpPath, cachedPath); err != nil {
		return "", "", err
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		mimeType = strings.Split(ct, ";")[0]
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
