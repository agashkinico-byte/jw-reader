// Command jw-reader runs the standalone pure-Go (CGO_ENABLED=0) JW Reader backend
// with embedded `/ui` assets, pure-Go SQLite (`modernc.org/sqlite`), HTTP/SOCKS5
// proxy support, and clean chromeless native app-window launch on Windows, macOS, and Linux.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"jw-reader/internal/db"
	"jw-reader/internal/paths"
	"jw-reader/internal/server"
)

func main() {
	webOnly := flag.Bool("web", false, "Run local HTTP server only without opening app window")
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

	// Guarantee HTTP server responds 200 OK before opening the desktop window
	// so users NEVER see "Can't connect to server" or a blank screen on startup.
	waitForServerReady(baseURL, 5*time.Second)

	if *webOnly {
		fmt.Printf("JW Reader running at %s\n", baseURL)
		<-ctx.Done()
	} else {
		launchAppWindow(ctx, stop, baseURL, appPaths.CacheDir)
	}

	log.Printf("Shutting down JW Reader...")
	shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(shutCtx)
}

func waitForServerReady(baseURL string, timeout time.Duration) {
	client := &http.Client{Timeout: 400 * time.Millisecond}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/api/health")
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(35 * time.Millisecond)
	}
}

func launchAppWindow(ctx context.Context, stop context.CancelFunc, targetURL, cacheDir string) {
	chromeProfile := filepath.Join(cacheDir, "browser_app_profile")
	firefoxProfile := filepath.Join(cacheDir, "firefox_app_profile")
	_ = os.MkdirAll(chromeProfile, 0o755)

	switch runtime.GOOS {
	case "windows":
		if bin := findWindowsChromium(); bin != "" {
			if runChromiumAppWindow(ctx, stop, bin, targetURL, chromeProfile) {
				return
			}
		}
		if ff := findWindowsFirefox(); ff != "" {
			if runFirefoxAppWindow(ctx, stop, ff, targetURL, firefoxProfile) {
				return
			}
		}
		log.Printf("Fallback: opening default Windows browser at %s", targetURL)
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", targetURL)
		configureHiddenCmd(cmd)
		_ = cmd.Start()
		<-ctx.Done()

	case "darwin":
		// 1. Prefer Chromium-family chromeless app mode (--app=...) — clean native-looking window, no tabs/URL bar
		if bin := findMacChromium(); bin != "" {
			if runChromiumAppWindow(ctx, stop, bin, targetURL, chromeProfile) {
				return
			}
		}
		// 2. Chromeless Firefox app window (hides tabs & address bar via dedicated userChrome.css profile)
		if ff := findMacFirefox(); ff != "" {
			if runFirefoxAppWindow(ctx, stop, ff, targetURL, firefoxProfile) {
				return
			}
		}
		// 3. Built-in macOS native Cocoa NSWindow + WKWebView (zero browser chrome, zero dependencies!)
		if runMacNativeWebView(ctx, stop, targetURL) {
			return
		}
		log.Printf("Fallback: opening default macOS browser at %s", targetURL)
		_ = exec.Command("open", targetURL).Start()
		<-ctx.Done()

	default: // Linux & BSD
		// 1. Prefer Chromium-family chromeless app mode (--app=...)
		if bin := findLinuxChromium(); bin != "" {
			if runChromiumAppWindow(ctx, stop, bin, targetURL, chromeProfile) {
				return
			}
		}
		// 2. Chromeless Firefox app window (essential for Linux Mint where Firefox is the default browser!)
		if ff := findLinuxFirefox(); ff != "" {
			if runFirefoxAppWindow(ctx, stop, ff, targetURL, firefoxProfile) {
				return
			}
		}
		// 3. Fallback xdg-open
		if xdg, err := exec.LookPath("xdg-open"); err == nil {
			log.Printf("Fallback: opening via xdg-open at %s", targetURL)
			_ = exec.Command(xdg, targetURL).Start()
		}
		<-ctx.Done()
	}
}

func runChromiumAppWindow(ctx context.Context, stop context.CancelFunc, browserBin, targetURL, profileDir string) bool {
	args := []string{
		"--app=" + targetURL,
		"--window-size=1280,840",
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--disable-features=msEdgeSidebarV2",
	}
	if runtime.GOOS == "linux" {
		args = append(args, "--class=jw-reader")
	}

	log.Printf("Launching chromeless app window: %s --app=%s", browserBin, targetURL)
	cmd := exec.Command(browserBin, args...)
	configureHiddenCmd(cmd)
	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		log.Printf("Chromium app launch failed (%s): %v", browserBin, err)
		return false
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- cmd.Wait() }()

	select {
	case <-doneCh:
		// If the launcher process exited in < 4 seconds, it handed off to an existing
		// browser instance — keep the local server alive so the window never loses connection!
		if time.Since(startTime) < 4*time.Second {
			log.Printf("Browser process handed off quickly; keeping JW Reader server alive until Quit.")
			<-ctx.Done()
		} else {
			stop()
		}
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return true
}

// prepareChromelessFirefoxProfile creates a dedicated Firefox profile with userChrome.css
// that hides tabs, address bar, and toolbars so JW Reader looks like a clean native desktop app.
func prepareChromelessFirefoxProfile(profileDir string) error {
	chromeDir := filepath.Join(profileDir, "chrome")
	if err := os.MkdirAll(chromeDir, 0o755); err != nil {
		return err
	}

	userJS := `// Dedicated chromeless app-window profile for JW Reader
user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("datareporting.policy.firstRunURL", "");
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.rights.3.shown", true);
user_pref("browser.tabs.warnOnClose", false);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("trailhead.firstrun.didSeeAboutWelcome", true);
user_pref("dom.disable_open_during_load", false);
`
	if err := os.WriteFile(filepath.Join(profileDir, "user.js"), []byte(userJS), 0o644); err != nil {
		return err
	}

	userChrome := `/* Hide browser chrome so JW Reader opens as a clean native desktop app window */
#TabsToolbar,
#titlebar,
#nav-bar,
#PersonalToolbar,
#sidebar-box,
#statuspanel,
.titlebar-spacer {
  visibility: collapse !important;
  display: none !important;
}
#navigator-toolbox {
  border: none !important;
  min-height: 0 !important;
  max-height: 0 !important;
  overflow: hidden !important;
}
`
	return os.WriteFile(filepath.Join(chromeDir, "userChrome.css"), []byte(userChrome), 0o644)
}

func runFirefoxAppWindow(ctx context.Context, stop context.CancelFunc, ffBin, targetURL, profileDir string) bool {
	if err := prepareChromelessFirefoxProfile(profileDir); err != nil {
		log.Printf("Failed to prepare Firefox app profile: %v", err)
		return false
	}

	args := []string{
		"--no-remote",
		"--profile", profileDir,
		"--width", "1280",
		"--height", "840",
		"--new-window", targetURL,
	}
	if runtime.GOOS == "linux" {
		args = append([]string{"--class", "jw-reader"}, args...)
	}

	log.Printf("Launching chromeless Firefox app window: %s (%s)", ffBin, targetURL)
	cmd := exec.Command(ffBin, args...)
	configureHiddenCmd(cmd)
	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		log.Printf("Firefox app launch failed (%s): %v", ffBin, err)
		return false
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- cmd.Wait() }()

	select {
	case <-doneCh:
		if time.Since(startTime) < 4*time.Second {
			log.Printf("Firefox handed off quickly; keeping JW Reader server alive until Quit.")
			<-ctx.Done()
		} else {
			stop()
		}
	case <-ctx.Done():
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return true
}

// runMacNativeWebView launches a native macOS Cocoa NSWindow + WKWebView via built-in JXA
// (zero external dependencies, zero browser chrome — used when neither Chrome nor Firefox is installed).
func runMacNativeWebView(ctx context.Context, stop context.CancelFunc, targetURL string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	jxa := fmt.Sprintf(`
ObjC.import("Cocoa");
ObjC.import("WebKit");

var app = $.NSApplication.sharedApplication;
app.setActivationPolicy($.NSApplicationActivationPolicyRegular);

var rect = $.NSMakeRect(0, 0, 1280, 840);
var style = $.NSWindowStyleMaskTitled | $.NSWindowStyleMaskClosable | $.NSWindowStyleMaskMiniaturizable | $.NSWindowStyleMaskResizable;
var win = $.NSWindow.alloc.initWithContentRectStyleMaskBackingDefer(rect, style, $.NSBackingStoreBuffered, false);
win.setTitle($("JW Reader"));
win.center;

var cfg = $.WKWebViewConfiguration.alloc.init;
cfg.preferences.setValueForKey(true, $("javaScriptCanOpenWindowsAutomatically"));
var web = $.WKWebView.alloc.initWithFrameConfiguration(win.contentView.bounds, cfg);
web.setAutoresizingMask($.NSViewWidthSizable | $.NSViewHeightSizable);
win.contentView.addSubview(web);

var req = $.NSURLRequest.requestWithURL($.NSURL.URLWithString($(%q)));
web.loadRequest(req);

ObjC.registerSubclass({
  name: "JWWindowDelegate",
  superclass: "NSObject",
  protocols: ["NSWindowDelegate"],
  methods: {
    "windowWillClose:": {
      types: ["void", ["id"]],
      implementation: function() { $.NSApplication.sharedApplication.terminate(null); }
    }
  }
});
var del = $.JWWindowDelegate.alloc.init;
win.setDelegate(del);

win.makeKeyAndOrderFront(null);
app.activateIgnoringOtherApps(true);
app.run;
`, targetURL)

	log.Printf("Launching native macOS Cocoa WKWebView window at %s", targetURL)
	cmd := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", jxa)
	startTime := time.Now()
	if err := cmd.Start(); err != nil {
		log.Printf("macOS native WebView failed to start: %v", err)
		return false
	}

	doneCh := make(chan error, 1)
	go func() { doneCh <- cmd.Wait() }()

	select {
	case err := <-doneCh:
		if err != nil && time.Since(startTime) < 3*time.Second {
			log.Printf("macOS native WebView exited early (%v); falling back", err)
			return false
		}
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
		if p != "" {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	for _, name := range []string{"msedge", "chrome", "brave"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func findWindowsFirefox() string {
	candidates := []string{
		filepath.Join(os.Getenv("PROGRAMFILES"), "Mozilla Firefox", "firefox.exe"),
		filepath.Join(os.Getenv("PROGRAMFILES(X86)"), "Mozilla Firefox", "firefox.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p
			}
		}
	}
	if p, err := exec.LookPath("firefox"); err == nil {
		return p
	}
	return ""
}

func findMacChromium() string {
	home, _ := os.UserHomeDir()
	roots := []string{"/Applications", filepath.Join(home, "Applications")}
	specs := [][2]string{
		{"Google Chrome.app", "Contents/MacOS/Google Chrome"},
		{"Chromium.app", "Contents/MacOS/Chromium"},
		{"Chromium Legacy.app", "Contents/MacOS/Chromium"},
		{"Brave Browser.app", "Contents/MacOS/Brave Browser"},
		{"Microsoft Edge.app", "Contents/MacOS/Microsoft Edge"},
		{"Vivaldi.app", "Contents/MacOS/Vivaldi"},
		{"Opera.app", "Contents/MacOS/Opera"},
	}
	for _, sp := range specs {
		for _, r := range roots {
			bin := filepath.Join(r, sp[0], sp[1])
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				return bin
			}
		}
	}
	return ""
}

func findMacFirefox() string {
	home, _ := os.UserHomeDir()
	roots := []string{"/Applications", filepath.Join(home, "Applications")}
	for _, app := range []string{"Firefox.app", "Firefox ESR.app"} {
		for _, r := range roots {
			bin := filepath.Join(r, app, "Contents", "MacOS", "firefox")
			if fi, err := os.Stat(bin); err == nil && !fi.IsDir() {
				return bin
			}
		}
	}
	return ""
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
		"vivaldi",
		"vivaldi-stable",
		"opera",
	} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func findLinuxFirefox() string {
	for _, name := range []string{"firefox", "firefox-esr"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	for _, p := range []string{"/usr/bin/firefox", "/usr/bin/firefox-esr", "/snap/bin/firefox"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && strings.HasPrefix(p, "/") {
			return p
		}
	}
	return ""
}
