package server

import (
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) handleSubtitlePipeline(w http.ResponseWriter, r *http.Request) {
	state, err := s.lib.SubtitlePipelineState()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handlePauseSubtitlePipeline(w http.ResponseWriter, r *http.Request) {
	state, err := s.lib.PauseSubtitlePipeline()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleResumeSubtitlePipeline(w http.ResponseWriter, r *http.Request) {
	state, err := s.lib.ResumeSubtitlePipeline()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleVideoSubtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	state, err := s.lib.VideoSubtitle(id)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleEnqueueVideoSubtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		Force bool `json:"force"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &body); err != nil {
			httpError(w, http.StatusBadRequest, "请求格式无效")
			return
		}
	}
	state, err := s.lib.EnqueueVideoSubtitle(id, body.Force)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleCancelVideoSubtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.CancelVideoSubtitle(id); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDeleteVideoSubtitle(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.DeleteVideoSubtitle(id); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSubtitleFile serves generated WebVTT tracks to the LAN web client at
// /subtitles/<videoID>/<lang>.vtt. Only the two fixed language names are
// accepted, so the route can never read caches or other files.
func (s *Server) handleSubtitleFile(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	file := strings.TrimSpace(r.PathValue("file"))
	lang := strings.TrimSuffix(file, ".vtt")
	if lang != "ja" && lang != "zh" || !strings.HasSuffix(file, ".vtt") {
		http.NotFound(w, r)
		return
	}
	body, err := s.lib.SubtitleVTT(id, lang)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(body)
}
