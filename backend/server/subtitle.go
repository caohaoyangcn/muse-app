package server

import (
	"net/http"
	"strconv"
	"strings"

	"muse-app/backend/subtitle"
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

func (s *Server) handleEnqueueVideoSubtitleBackfill(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	state, err := s.lib.EnqueueVideoSubtitleBackfill(id)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleBackfillMissingSubtitles(w http.ResponseWriter, r *http.Request) {
	queued, err := s.lib.BackfillMissingSubtitles()
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]int{"queued": queued})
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

// handleSubtitleFile serves the generated Simplified Chinese WebVTT track to
// the LAN web client at /subtitles/<videoID>/zh.vtt. Only that fixed language
// name is accepted, so the route can never read caches or other files.
func (s *Server) handleSubtitleFile(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	file := strings.TrimSpace(r.PathValue("file"))
	lang := strings.TrimSuffix(file, ".vtt")
	if lang != "zh" || !strings.HasSuffix(file, ".vtt") {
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

func (s *Server) handleSubtitleSetup(w http.ResponseWriter, r *http.Request) {
	state, err := s.lib.SubtitleSetup()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleSetSubtitleConfig(w http.ResponseWriter, r *http.Request) {
	var body subtitle.Config
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "请求格式无效")
		return
	}
	if err := s.lib.SetSubtitleConfig(body); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleProbeSubtitleEnvironment(w http.ResponseWriter, r *http.Request) {
	force := true
	if r.ContentLength > 0 {
		var body struct {
			Force bool `json:"force"`
		}
		if err := decodeJSON(r, &body); err == nil {
			force = body.Force
		}
	}
	status, err := s.lib.ProbeSubtitleEnvironment(force)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, status)
}

func (s *Server) handleStartSubtitleModelDownload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &body); err != nil {
			httpError(w, http.StatusBadRequest, "请求格式无效")
			return
		}
	}
	state, err := s.lib.StartSubtitleModelDownload(r.PathValue("id"), body.Source)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleCancelSubtitleModelDownload(w http.ResponseWriter, r *http.Request) {
	state, err := s.lib.CancelSubtitleModelDownload(r.PathValue("id"))
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, state)
}

func (s *Server) handleDeleteSubtitleModel(w http.ResponseWriter, r *http.Request) {
	if err := s.lib.DeleteSubtitleModel(r.PathValue("id")); err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
