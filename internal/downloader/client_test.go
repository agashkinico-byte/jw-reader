package downloader

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDownloadFileAtomicAndCancel(t *testing.T) {
	tmp := t.TempDir()

	// 1. Atomic write + progress callback
	payload := strings.Repeat("JW-READER-STREAM-CHUNK-", 4096) // ~94 KB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	cl, err := NewClient(tmp, "", 10*time.Second)
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	dest := filepath.Join(tmp, "sample.bin")
	var lastDone, lastTotal int64
	got, err := cl.DownloadFile(context.Background(), srv.URL+"/sample.bin", dest, func(done, total int64) {
		lastDone, lastTotal = done, total
	})
	if err != nil {
		t.Fatalf("DownloadFile failed: %v", err)
	}
	if got != dest {
		t.Fatalf("unexpected dest: %s", got)
	}
	if lastDone != int64(len(payload)) || lastTotal != int64(len(payload)) {
		t.Fatalf("progress mismatch: done=%d total=%d want=%d", lastDone, lastTotal, len(payload))
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatalf(".part file should not remain after rename")
	}
	b, err := os.ReadFile(dest)
	if err != nil || string(b) != payload {
		t.Fatalf("downloaded content mismatch")
	}

	// 2. Context cancellation mid-stream removes .part and leaves no final file
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1048576")
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 50; i++ {
			select {
			case <-r.Context().Done():
				return
			default:
				_, _ = w.Write(make([]byte, 8192))
				if flusher != nil {
					flusher.Flush()
				}
				time.Sleep(25 * time.Millisecond)
			}
		}
	}))
	defer slowSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Millisecond)
	defer cancel()
	cancelDest := filepath.Join(tmp, "cancelled.bin")
	_, err = cl.DownloadFile(ctx, slowSrv.URL+"/cancelled.bin", cancelDest, nil)
	if err == nil {
		t.Fatalf("expected cancellation error, got nil")
	}
	if _, statErr := os.Stat(cancelDest); !os.IsNotExist(statErr) {
		t.Fatalf("cancelled target file should not exist")
	}
	if _, statErr := os.Stat(cancelDest + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("cancelled .part file should be cleaned up")
	}
}

func TestProxyTransportConfig(t *testing.T) {
	tmp := t.TempDir()
	// HTTP proxy
	if _, err := NewClient(tmp, "http://127.0.0.1:8080", 5*time.Second); err != nil {
		t.Fatalf("HTTP proxy NewClient failed: %v", err)
	}
	// SOCKS5 proxy
	if _, err := NewClient(tmp, "socks5://127.0.0.1:1080", 5*time.Second); err != nil {
		t.Fatalf("SOCKS5 proxy NewClient failed: %v", err)
	}
	// SOCKS5h proxy alias
	if _, err := NewClient(tmp, "socks5h://127.0.0.1:1080", 5*time.Second); err != nil {
		t.Fatalf("SOCKS5h proxy NewClient failed: %v", err)
	}
}
