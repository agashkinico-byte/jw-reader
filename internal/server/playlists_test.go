package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"jw-reader/internal/db"
	"jw-reader/internal/paths"
)

func TestPlaylistsCRUDUploadAndProjector(t *testing.T) {
	tmp := t.TempDir()
	appPaths := paths.AppPaths{
		AppBaseDir:     tmp,
		DataDir:        tmp,
		DBPath:         filepath.Join(tmp, "library_index.db"),
		DownloadsDir:   filepath.Join(tmp, "downloads"),
		CacheDir:       filepath.Join(tmp, "cache"),
		ImagesCacheDir: filepath.Join(tmp, "cache", "images"),
		VideosDir:      filepath.Join(tmp, "videos"),
		AudioDir:       filepath.Join(tmp, "audio"),
		PlaylistsDir:   filepath.Join(tmp, "playlists"),
		AppLogPath:     filepath.Join(tmp, "app.log"),
	}
	appPaths.EnsureDirs()

	store, err := db.Open(appPaths.DBPath, appPaths.DataDir)
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer store.Close()

	srv, err := New(store, appPaths, false, nil)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 1. Create playlist
	resp, err := http.Post(ts.URL+"/api/playlists", "application/json", bytes.NewBufferString(`{"title":"Sunday Talk"}`))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("create playlist failed: err=%v status=%v", err, resp)
	}
	var pl db.Playlist
	_ = json.NewDecoder(resp.Body).Decode(&pl)
	resp.Body.Close()
	if pl.ID <= 0 || pl.Title != "Sunday Talk" {
		t.Fatalf("unexpected playlist: %+v", pl)
	}

	// 2. Add a song item
	songBody := `{"item_type":"song","title":"44. A Prayer of the Lowly One","src":"https://example.org/sjjm_E_044.mp4","song_number":44,"song_format":"video"}`
	resp, err = http.Post(ts.URL+"/api/playlists/"+itoa(pl.ID)+"/items", "application/json", bytes.NewBufferString(songBody))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("add song failed: %v", err)
	}
	var it1 db.PlaylistItem
	_ = json.NewDecoder(resp.Body).Decode(&it1)
	resp.Body.Close()

	// 3. Upload local PNG photo
	pngBytes, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	upReq, _ := http.NewRequest("POST", ts.URL+"/api/playlists/"+itoa(pl.ID)+"/upload", bytes.NewReader(pngBytes))
	upReq.Header.Set("X-Filename", url.QueryEscape("слайд_карта.png"))
	upReq.Header.Set("Content-Type", "image/png")
	resp, err = http.DefaultClient.Do(upReq)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("upload photo failed: err=%v", err)
	}
	var it2 db.PlaylistItem
	_ = json.NewDecoder(resp.Body).Decode(&it2)
	resp.Body.Close()
	if it2.ItemType != "image" || it2.LocalPath == "" {
		t.Fatalf("unexpected uploaded item: %+v", it2)
	}
	if _, err := os.Stat(it2.LocalPath); err != nil {
		t.Fatalf("uploaded file not on disk: %v", err)
	}

	// 4. Verify uploaded photo is served via /library-files/playlists/...
	imgResp, err := http.Get(ts.URL + it2.Src)
	if err != nil || imgResp.StatusCode != 200 {
		t.Fatalf("serve uploaded photo failed: err=%v", err)
	}
	imgResp.Body.Close()

	// 5. Reorder (photo first, song second)
	reBody, _ := json.Marshal(map[string]interface{}{"item_ids": []int{it2.ID, it1.ID}})
	resp, err = http.Post(ts.URL+"/api/playlists/"+itoa(pl.ID)+"/reorder", "application/json", bytes.NewReader(reBody))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("reorder failed: %v", err)
	}
	var rePl db.Playlist
	_ = json.NewDecoder(resp.Body).Decode(&rePl)
	resp.Body.Close()
	if len(rePl.Items) != 2 || rePl.Items[0].ID != it2.ID || rePl.Items[1].ID != it1.ID {
		t.Fatalf("reorder mismatch: %+v", rePl.Items)
	}

	// 6. Project photo onto Second Display
	pCmd, _ := json.Marshal(map[string]interface{}{"action": "show_image", "src": it2.Src, "title": it2.Title, "image_id": "pl-item"})
	resp, err = http.Post(ts.URL+"/api/projector/command", "application/json", bytes.NewReader(pCmd))
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("projector command failed: %v", err)
	}
	var pSt ProjectorState
	_ = json.NewDecoder(resp.Body).Decode(&pSt)
	resp.Body.Close()
	if pSt.Mode != "image" || pSt.Src != it2.Src {
		t.Fatalf("unexpected projector state: %+v", pSt)
	}

	// 7. Delete playlist and verify uploaded file is removed from disk
	delReq, _ := http.NewRequest("DELETE", ts.URL+"/api/playlists/"+itoa(pl.ID), nil)
	resp, err = http.DefaultClient.Do(delReq)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("delete playlist failed: %v", err)
	}
	resp.Body.Close()
	if _, err := os.Stat(it2.LocalPath); !os.IsNotExist(err) {
		t.Fatalf("uploaded file should have been removed on playlist deletion")
	}
}

func itoa(n int) string {
	return strconv.Itoa(n)
}
