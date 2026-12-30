// Command jw-reader runs the standalone pure-Go (CGO_ENABLED=0) JW Reader backend
// with embedded `/ui` assets, pure-Go SQLite (`modernc.org/sqlite`), HTTP/SOCKS5
// proxy support, and automatic cross-platform browser app-window launch.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"jw-reader/internal/db"
	"jw-reader/internal/paths"
	"jw-reader/internal/server"
)

func setupLogging(logPath string) *os.File {
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	log.SetFlags(log.LstdFlags)
	return f
}

func main() {
	webOnly := flag.Bool("web", false, "Run local HTTP server only without opening browser")
	liteMode := flag.Bool("lite", false, "Enable lightweight Lite Mode for older PCs")
	portFlag := flag.Int("port", 0, "Local port to bind on 127.0.0.1 (0 = auto free port)")
	flag.Parse()

	appPaths := paths.Resolve()
	logFile := setupLogging(appPaths.AppLogPath)
	if logFile != nil {
		defer logFile.Close()
	}

	log.Printf("Starting JW Reader (Go, CGO_ENABLED=0, os=%s/%s, lite=%v, data_dir=%s)",
		runtime.GOOS, runtime.GOARCH, *liteMode, appPaths.DataDir)

	store, err := db.Open(appPaths.DBPath, appPaths.DataDir)
	if err != nil {
		log.Fatalf("Failed to open library database %s: %v", appPaths.DBPath, err)
	}
	defer store.Close()

	// Bind dynamic free local port on 127.0.0.1
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *portFlag))
	if err != nil {
		log.Fatalf("Failed to bind local port on 127.0.0.1:%d: %v", *portFlag, err)
	}
	addr := ln.Addr().String()
	baseURL := "http://" + addr
	log.Printf("JW Reader server listening at %s", baseURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := server.New(store, appPaths, *liteMode, stop)
	if err != nil {
		log.Fatalf("Failed to initialize HTTP server: %v", err)
	}

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 15 * time.Second,
	}

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
			stop()
		}
	}()

	if *webOnly {
		fmt.Printf("JW Reader running at %s\n", baseURL)
		<-ctx.Done()
	} else {
		launchBrowser(ctx, stop, baseURL, appPaths.CacheDir)
	}

	log.Printf("Shutting down JW Reader...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutCtx)
}

func launchBrowser(ctx context.Context, stop context.CancelFunc, targetURL, cacheDir string) {
	profileDir := filepath.Join(cacheDir, "browser_app_profile")
	_ = os.MkdirAll(profileDir, 0o755)

	switch runtime.GOOS {
	case "windows":
		if bin := findWindowsChromium(); bin != "" {
			if runAppWindow(ctx, stop, bin, targetURL, profileDir) {
				return
			}
		}
		log.Printf("Opening default Windows browser at %s", targetURL)
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL).Start()
		<-ctx.Done()

	case "darwin":
		if bin, isAppMode := findMacBrowser(); bin != "" {
			if isAppMode {
				if runAppWindow(ctx, stop, bin, targetURL, profileDir) {
					return
				}
			} else {
				log.Printf("Opening macOS browser %s at %s", bin, targetURL)
				_ = exec.Command("open", "-a", bin, targetURL).Start()
				<-ctx.Done()
				return
			}
		}
		log.Printf("Opening default macOS browser at %s", targetURL)
		_ = exec.Command("open", targetURL).Start()
		<-ctx.Done()

	default: // Linux & BSD
		if bin := findLinuxChromium(); bin != "" {
			if runAppWindow(ctx, stop, bin, targetURL, profileDir) {
				return
			}
		}
		for _, ff := range []string{"firefox", "firefox-esr"} {
			if p, err := exec.LookPath(ff); err == nil {
				log.Printf("Opening %s at %s", p, targetURL)
				_ = exec.Command(p, "--new-window", targetURL).Start()
				<-ctx.Done()
				return
			}
		}
		if xdg, err := exec.LookPath("xdg-open"); err == nil {
			log.Printf("Opening via xdg-open at %s", targetURL)
			_ = exec.Command(xdg, targetURL).Start()
		}
		<-ctx.Done()
	}
}

func runAppWindow(ctx context.Context, stop context.CancelFunc, browserBin, targetURL, profileDir string) bool {
	args := []string{
		"--app=" + targetURL,
		"--window-size=1200,800",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
	}
	log.Printf("Launching app window: %s --app=%s", browserBin, targetURL)
	cmd := exec.Command(browserBin, args...)
	if err := cmd.Start(); err != nil {
		log.Printf("Browser app launch failed (%s): %v", browserBin, err)
		return false
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- cmd.Wait() }()

	select {
	case <-doneCh:
		stop()
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return true
}

func findWindowsChromium() string {
	candidates := []string{
		filepath.Join(os.Getenv("PROGRAMFILES(X86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("PROGRAMFILES"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("PROGRAMFILES"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("PROGRAMFILES(X86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	for _, name := range []string{"msedge", "chrome", "brave"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func findMacBrowser() (string, bool) {
	home, _ := os.UserHomeDir()
	roots := []string{"/Applications", filepath.Join(home, "Applications")}
	type spec struct {
		app     string
		relBin  string
		appMode bool
	}
	specs := []spec{
		{"Firefox.app", "", false},
		{"Firefox ESR.app", "", false},
		{"Chromium.app", "Contents/MacOS/Chromium", true},
		{"Chromium Legacy.app", "Contents/MacOS/Chromium", true},
		{"Google Chrome.app", "Contents/MacOS/Google Chrome", true},
		{"Brave Browser.app", "Contents/MacOS/Brave Browser", true},
		{"Opera.app", "Contents/MacOS/Opera", true},
	}
	for _, sp := range specs {
		for _, r := range roots {
			bundle := filepath.Join(r, sp.app)
			if fi, err := os.Stat(bundle); err != nil || !fi.IsDir() {
				continue
			}
			if sp.appMode {
				bin := filepath.Join(bundle, sp.relBin)
				if bfi, err := os.Stat(bin); err == nil && !bfi.IsDir() {
					return bin, true
				}
			} else {
				return bundle, false
			}
		}
	}
	return "", false
}

func findLinuxChromium() string {
	for _, name := range []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"brave-browser",
		"microsoft-edge",
		"microsoft-edge-stable",
	} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}
