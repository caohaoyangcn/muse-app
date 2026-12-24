package server

import (
	"net/http"
	"strconv"

	"muse-app/backend/playlist"
)

// parsePlaylistID accepts the built-in 稍后再看 playlist as ID 0 for the read
// and membership routes, while create/rename/delete still require a custom id.
func parsePlaylistID(w http.ResponseWriter, raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		httpError(w, http.StatusBadRequest, "无效的片单 ID")
		return 0, false
	}
	return id, true
}

func playlistError(w http.ResponseWriter, status int, err error) {
	httpError(w, status, playlist.UserMessage(err))
}

func (s *Server) handleListPlaylists(w http.ResponseWriter, r *http.Request) {
	list, err := s.lib.ListPlaylists()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, list)
}

func (s *Server) handlePlaylistVideos(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePlaylistID(w, r.PathValue("id"))
	if !ok {
		return
	}
	videos, err := s.lib.PlaylistVideos(id)
	if err != nil {
		playlistError(w, http.StatusNotFound, err)
		return
	}
	writeJSON(w, videos)
}

func (s *Server) handlePlaylistsForVideo(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	ids, err := s.lib.PlaylistsForVideo(id)
	if err != nil {
		playlistError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, ids)
}

func (s *Server) handleCreatePlaylist(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	created, err := s.lib.CreatePlaylist(body.Name)
	if err != nil {
		playlistError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, created)
}

func (s *Server) handleRenamePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	updated, err := s.lib.RenamePlaylist(id, body.Name)
	if err != nil {
		playlistError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, updated)
}

func (s *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	if err := s.lib.DeletePlaylist(id); err != nil {
		playlistError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetPlaylistMembership(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePlaylistID(w, r.PathValue("id"))
	if !ok {
		return
	}
	var body struct {
		VideoIDs []int64 `json:"videoIds"`
		Member   bool    `json:"member"`
	}
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的请求体")
		return
	}
	if err := s.lib.SetPlaylistMembership(id, body.VideoIDs, body.Member); err != nil {
		playlistError(w, http.StatusBadRequest, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
