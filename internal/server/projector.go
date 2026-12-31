package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// ProjectorState represents the live state of the second-display projector window.
type ProjectorState struct {
	Version          int64   `json:"version"`
	Mode             string  `json:"mode"` // "yeartext" | "image" | "video" | "audio" | "blackout"
	Title            string  `json:"title"`
	Caption          string  `json:"caption"`
	Src              string  `json:"src"`
	MediaGUID        string  `json:"media_guid,omitempty"`
	ImageID          string  `json:"image_id,omitempty"`
	Paused           bool    `json:"paused"`
	CurrentTime      float64 `json:"current_time"`
	Duration         float64 `json:"duration"`
	Volume           float64 `json:"volume"`
	Muted            bool    `json:"muted"`
	SubtitlesURL     string  `json:"subtitles_url,omitempty"`
	SubtitlesEnabled bool    `json:"subtitles_enabled"`
	YeartextText     string  `json:"yeartext_text"`
	YeartextCitation string  `json:"yeartext_citation"`
	YeartextFontSize int     `json:"yeartext_font_size"`
	ProjectorOnline  bool    `json:"projector_online"`
	UpdatedAt        int64   `json:"updated_at"`
}

// ProjectorCommand is sent by the operator UI (or projector playback updates).
type ProjectorCommand struct {
	Action           string   `json:"action"` // show_image, play_video, play_audio, hide_media, blackout, yeartext, pause, resume, seek, volume, mute, playback_status, update_yeartext, ping
	Title            string   `json:"title,omitempty"`
	Caption          string   `json:"caption,omitempty"`
	Src              string   `json:"src,omitempty"`
	MediaGUID        string   `json:"media_guid,omitempty"`
	ImageID          string   `json:"image_id,omitempty"`
	Paused           *bool    `json:"paused,omitempty"`
	CurrentTime      *float64 `json:"current_time,omitempty"`
	Duration         *float64 `json:"duration,omitempty"`
	Volume           *float64 `json:"volume,omitempty"`
	Muted            *bool    `json:"muted,omitempty"`
	SubtitlesURL     string   `json:"subtitles_url,omitempty"`
	SubtitlesEnabled *bool    `json:"subtitles_enabled,omitempty"`
	YeartextText     string   `json:"yeartext_text,omitempty"`
	YeartextCitation string   `json:"yeartext_citation,omitempty"`
	YeartextFontSize int      `json:"yeartext_font_size,omitempty"`
	Role             string   `json:"role,omitempty"` // "projector" | "operator"
}

// ProjectorHub coordinates real-time state & SSE broadcasting between operator and projector.
type ProjectorHub struct {
	mu      sync.RWMutex
	state   ProjectorState
	clients map[chan []byte]string // chan -> role ("projector"|"operator")
}

// NewProjectorHub creates a hub initialized to Yeartext idle mode.
func NewProjectorHub() *ProjectorHub {
	return &ProjectorHub{
		state: ProjectorState{
			Version:          1,
			Mode:             "yeartext",
			Volume:           1.0,
			YeartextFontSize: 54,
			UpdatedAt:        time.Now().UnixNano() / int64(time.Millisecond),
		},
		clients: map[chan []byte]string{},
	}
}

func (h *ProjectorHub) Snapshot() ProjectorState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	st := h.state
	st.ProjectorOnline = h.hasProjectorLocked()
	return st
}

func (h *ProjectorHub) hasProjectorLocked() bool {
	for _, role := range h.clients {
		if role == "projector" {
			return true
		}
	}
	return false
}

// SetYeartext updates the idle yeartext displayed on the projector and notifies all clients.
func (h *ProjectorHub) SetYeartext(text, citation string, fontSize int) ProjectorState {
	h.mu.Lock()
	if text != "" {
		h.state.YeartextText = text
	}
	h.state.YeartextCitation = citation
	if fontSize >= 24 && fontSize <= 120 {
		h.state.YeartextFontSize = fontSize
	}
	h.state.Version++
	h.state.UpdatedAt = time.Now().UnixNano() / int64(time.Millisecond)
	st := h.state
	st.ProjectorOnline = h.hasProjectorLocked()
	h.broadcastLocked(st)
	h.mu.Unlock()
	return st
}

// Apply mutates projector state according to cmd and broadcasts the updated snapshot.
func (h *ProjectorHub) Apply(cmd ProjectorCommand) ProjectorState {
	h.mu.Lock()
	switch cmd.Action {
	case "show_image":
		h.state.Mode = "image"
		h.state.Src = cmd.Src
		h.state.Title = cmd.Title
		h.state.Caption = cmd.Caption
		h.state.ImageID = cmd.ImageID
		h.state.MediaGUID = ""
		h.state.Paused = false
		h.state.CurrentTime = 0
		h.state.Duration = 0
	case "play_video":
		h.state.Mode = "video"
		h.state.Src = cmd.Src
		h.state.Title = cmd.Title
		h.state.Caption = cmd.Caption
		h.state.MediaGUID = cmd.MediaGUID
		h.state.ImageID = ""
		h.state.SubtitlesURL = cmd.SubtitlesURL
		if cmd.SubtitlesEnabled != nil {
			h.state.SubtitlesEnabled = *cmd.SubtitlesEnabled
		}
		h.state.Paused = false
		h.state.CurrentTime = 0
		h.state.Duration = 0
	case "play_audio":
		h.state.Mode = "audio"
		h.state.Src = cmd.Src
		h.state.Title = cmd.Title
		h.state.Caption = cmd.Caption
		h.state.MediaGUID = cmd.MediaGUID
		h.state.ImageID = ""
		h.state.SubtitlesURL = ""
		h.state.Paused = false
		h.state.CurrentTime = 0
		h.state.Duration = 0
	case "hide_media", "yeartext":
		h.state.Mode = "yeartext"
		h.state.Src = ""
		h.state.Title = ""
		h.state.Caption = ""
		h.state.MediaGUID = ""
		h.state.ImageID = ""
		h.state.SubtitlesURL = ""
		h.state.Paused = false
		h.state.CurrentTime = 0
		h.state.Duration = 0
	case "blackout":
		if h.state.Mode == "blackout" {
			h.state.Mode = "yeartext"
		} else {
			h.state.Mode = "blackout"
			h.state.Src = ""
			h.state.Title = ""
			h.state.Caption = ""
			h.state.MediaGUID = ""
			h.state.ImageID = ""
			h.state.SubtitlesURL = ""
			h.state.Paused = false
		}
	case "subtitles":
		if cmd.SubtitlesEnabled != nil {
			h.state.SubtitlesEnabled = *cmd.SubtitlesEnabled
		} else {
			h.state.SubtitlesEnabled = !h.state.SubtitlesEnabled
		}
		if cmd.SubtitlesURL != "" {
			h.state.SubtitlesURL = cmd.SubtitlesURL
		}
	case "pause":
		h.state.Paused = true
	case "resume":
		h.state.Paused = false
	case "seek":
		if cmd.CurrentTime != nil {
			h.state.CurrentTime = *cmd.CurrentTime
		}
	case "volume":
		if cmd.Volume != nil {
			v := *cmd.Volume
			if v < 0 {
				v = 0
			} else if v > 1 {
				v = 1
			}
			h.state.Volume = v
		}
	case "mute":
		if cmd.Muted != nil {
			h.state.Muted = *cmd.Muted
		} else {
			h.state.Muted = !h.state.Muted
		}
	case "playback_status":
		if cmd.Paused != nil {
			h.state.Paused = *cmd.Paused
		}
		if cmd.CurrentTime != nil {
			h.state.CurrentTime = *cmd.CurrentTime
		}
		if cmd.Duration != nil {
			h.state.Duration = *cmd.Duration
		}
	case "update_yeartext":
		if cmd.YeartextText != "" {
			h.state.YeartextText = cmd.YeartextText
		}
		h.state.YeartextCitation = cmd.YeartextCitation
		if cmd.YeartextFontSize >= 24 && cmd.YeartextFontSize <= 120 {
			h.state.YeartextFontSize = cmd.YeartextFontSize
		}
	}
	h.state.Version++
	h.state.UpdatedAt = time.Now().UnixNano() / int64(time.Millisecond)
	st := h.state
	st.ProjectorOnline = h.hasProjectorLocked()
	h.broadcastLocked(st)
	h.mu.Unlock()
	return st
}

func (h *ProjectorHub) broadcastLocked(st ProjectorState) {
	payload, err := json.Marshal(st)
	if err != nil {
		return
	}
	for ch := range h.clients {
		select {
		case ch <- payload:
		default:
			// Drop oldest queued message to keep stream fresh
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- payload:
			default:
			}
		}
	}
}

func (h *ProjectorHub) ServeSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	role := r.URL.Query().Get("role")
	if role != "projector" {
		role = "operator"
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan []byte, 8)
	h.mu.Lock()
	h.clients[ch] = role
	initState := h.state
	initState.ProjectorOnline = h.hasProjectorLocked()
	if role == "projector" {
		h.broadcastLocked(initState)
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		if role == "projector" {
			st := h.state
			st.ProjectorOnline = h.hasProjectorLocked()
			h.broadcastLocked(st)
		}
		h.mu.Unlock()
	}()

	// Send immediate initial state snapshot
	if b, err := json.Marshal(initState); err == nil {
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		flusher.Flush()
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = fmt.Fprintf(w, "data: %s\n\n", msg)
			flusher.Flush()
		case <-ticker.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
