// Package paths resolves portable data directories for JW Reader across Windows,
// macOS (including .app bundles), and Linux (including AppImage).
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// AppPaths holds all resolved writable data directories for JW Reader.
type AppPaths struct {
	AppBaseDir     string
	DataDir        string
	DBPath         string
	DownloadsDir   string
	CacheDir       string
	ImagesCacheDir string
	VideosDir      string
	AudioDir       string
	PlaylistsDir   string
	AppLogPath     string
}

func isWritableDir(target string) bool {
	if err := os.MkdirAll(target, 0o755); err != nil {
		return false
	}
	probe := filepath.Join(target, ".jw_write_probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o644); err != nil {
		return false
	}
	_ = os.Remove(probe)
	return true
}

// Resolve determines the base executable directory and writable `library/` data directory.
//
// Rules:
// - When running inside a macOS .app bundle (`*.app/Contents/MacOS/...`), uses
//   `~/Library/Application Support/JW_Reader/library` if the bundle directory or parent
//   is read-only (and prefers Application Support inside .app bundles to keep codesign intact).
// - When running inside a Linux AppImage (`APPIMAGE` env var set), prefers `library/`
//   next to the `.AppImage` file, falling back to `~/.local/share/JW_Reader/library`.
// - Otherwise uses `<executable_dir>/library` if writable (portable mode), with
//   fallback to standard OS user data directories.
func Resolve() AppPaths {
	exePath, err := os.Executable()
	var baseDir string
	if err == nil && exePath != "" {
		if resolved, rerr := filepath.EvalSymlinks(exePath); rerr == nil {
			exePath = resolved
		}
		baseDir = filepath.Dir(exePath)
	} else {
		baseDir, _ = os.Getwd()
	}

	// If launched via `go run` (temporary go-build directory), use current working directory
	// so development runs share `./library`.
	lowerBase := strings.ToLower(filepath.ToSlash(baseDir))
	if strings.Contains(lowerBase, "/go-build") || strings.Contains(lowerBase, "/temp/go-build") {
		if wd, werr := os.Getwd(); werr == nil {
			baseDir = wd
		}
	}

	dataDir := resolveDataDir(baseDir)

	p := AppPaths{
		AppBaseDir:     baseDir,
		DataDir:        dataDir,
		DBPath:         filepath.Join(dataDir, "library_index.db"),
		DownloadsDir:   filepath.Join(dataDir, "downloads"),
		CacheDir:       filepath.Join(dataDir, "cache"),
		ImagesCacheDir: filepath.Join(dataDir, "cache", "images"),
		VideosDir:      filepath.Join(dataDir, "videos"),
		AudioDir:       filepath.Join(dataDir, "audio"),
		PlaylistsDir:   filepath.Join(dataDir, "playlists"),
		AppLogPath:     filepath.Join(dataDir, "app.log"),
	}
	p.EnsureDirs()
	return p
}

func resolveDataDir(baseDir string) string {
	if custom := strings.TrimSpace(os.Getenv("JW_READER_DATA_DIR")); custom != "" {
		if abs, err := filepath.Abs(custom); err == nil {
			_ = os.MkdirAll(abs, 0o755)
			return abs
		}
	}
	slashBase := filepath.ToSlash(baseDir)
	homeDir, _ := os.UserHomeDir()

	// macOS .app bundle: never write inside JW_Reader.app/Contents/...
	if runtime.GOOS == "darwin" && strings.Contains(slashBase, ".app/Contents/") {
		// Check if parent folder of .app is writable? Prefer standard ~/Library/Application Support
		// when inside /Applications or read-only locations (and always inside .app to preserve codesign).
		appSupport := filepath.Join(homeDir, "Library", "Application Support", "JW_Reader", "library")
		_ = os.MkdirAll(appSupport, 0o755)
		return appSupport
	}

	// Linux AppImage: prefer portable `library/` next to the .AppImage binary
	if runtime.GOOS == "linux" {
		if appImage := os.Getenv("APPIMAGE"); appImage != "" {
			aiLib := filepath.Join(filepath.Dir(appImage), "library")
			if isWritableDir(aiLib) {
				return aiLib
			}
		}
	}

	// Default portable mode: `library/` right next to the executable
	portable := filepath.Join(baseDir, "library")
	if isWritableDir(portable) {
		return portable
	}

	// Read-only fallback per OS
	var fallback string
	switch runtime.GOOS {
	case "darwin":
		fallback = filepath.Join(homeDir, "Library", "Application Support", "JW_Reader", "library")
	case "windows":
		localApp := os.Getenv("LOCALAPPDATA")
		if localApp == "" {
			localApp = homeDir
		}
		fallback = filepath.Join(localApp, "JW_Reader", "library")
	default:
		xdg := os.Getenv("XDG_DATA_HOME")
		if xdg == "" {
			xdg = filepath.Join(homeDir, ".local", "share")
		}
		fallback = filepath.Join(xdg, "JW_Reader", "library")
	}
	_ = os.MkdirAll(fallback, 0o755)
	return fallback
}

// EnsureDirs creates all subdirectories under DataDir.
func (p AppPaths) EnsureDirs() {
	for _, d := range []string{
		p.DataDir,
		p.DownloadsDir,
		p.CacheDir,
		p.ImagesCacheDir,
		p.VideosDir,
		p.AudioDir,
		p.PlaylistsDir,
	} {
		_ = os.MkdirAll(d, 0o755)
	}
}
