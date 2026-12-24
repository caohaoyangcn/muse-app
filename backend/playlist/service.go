package playlist

import (
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Service validates and persists custom playlists. The pinned 稍后再看 playlist
// is not stored here; api.Library combines this service with the video queue.
type Service struct {
	repo Repository
	emit func(name string, data ...any)
	now  func() int64
	// mu serializes name validation with the write so two concurrent creates
	// cannot both pass the duplicate check.
	mu sync.Mutex
}

// NewService builds the playlist service over its repository. emit may be nil
// (tests and headless callers have no event sink).
func NewService(repo Repository, emit func(name string, data ...any)) *Service {
	return &Service{
		repo: repo,
		emit: emit,
		now:  func() int64 { return time.Now().UnixMilli() },
	}
}

func (s *Service) announce(action string, id int64) {
	if s.emit != nil {
		s.emit("playlist:updated", map[string]any{"action": action, "id": id})
	}
}

// normalizeName trims whitespace and enforces the shared name rules. The
// built-in name is reserved so the rail can never show two 稍后再看 rows.
func normalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", ErrNameEmpty
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return "", ErrNameTooLong
	}
	return name, nil
}

func sameName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// List returns custom playlists in creation order.
func (s *Service) List() ([]Playlist, error) {
	return s.repo.List()
}

// Get returns one custom playlist summary.
func (s *Service) Get(id int64) (*Playlist, error) {
	if id == WatchLaterID {
		return nil, ErrBuiltIn
	}
	return s.repo.Get(id)
}

// Create validates and inserts a custom playlist.
func (s *Service) Create(rawName string) (*Playlist, error) {
	name, err := normalizeName(rawName)
	if err != nil {
		return nil, err
	}
	if sameName(name, WatchLaterName) {
		return nil, ErrNameDuplicate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.repo.List()
	if err != nil {
		return nil, err
	}
	for _, p := range existing {
		if sameName(p.Name, name) {
			return nil, ErrNameDuplicate
		}
	}
	created, err := s.repo.Create(name, s.now())
	if err != nil {
		return nil, err
	}
	s.announce("create", created.ID)
	return created, nil
}

// Rename validates and updates one custom playlist's name.
func (s *Service) Rename(id int64, rawName string) (*Playlist, error) {
	if id == WatchLaterID {
		return nil, ErrBuiltIn
	}
	name, err := normalizeName(rawName)
	if err != nil {
		return nil, err
	}
	if sameName(name, WatchLaterName) {
		return nil, ErrNameDuplicate
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.repo.List()
	if err != nil {
		return nil, err
	}
	for _, p := range existing {
		if p.ID != id && sameName(p.Name, name) {
			return nil, ErrNameDuplicate
		}
	}
	updated, err := s.repo.Rename(id, name, s.now())
	if err != nil {
		return nil, err
	}
	s.announce("rename", id)
	return updated, nil
}

// Delete removes a custom playlist and its memberships. The library videos
// themselves are untouched.
func (s *Service) Delete(id int64) error {
	if id == WatchLaterID {
		return ErrBuiltIn
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repo.Delete(id); err != nil {
		return err
	}
	s.announce("delete", id)
	return nil
}

// VideoIDs returns the active video ids in one custom playlist, newest added
// first. A missing playlist is an error so the UI can show the empty state of
// a deleted playlist instead of silently pretending it exists.
func (s *Service) VideoIDs(id int64) ([]int64, error) {
	if id == WatchLaterID {
		return nil, ErrBuiltIn
	}
	if _, err := s.repo.Get(id); err != nil {
		return nil, err
	}
	return s.repo.VideoIDs(id)
}

// AddVideos adds active library videos to a custom playlist. Duplicate
// memberships keep their original added_at timestamp, so re-adding never jumps
// the order; the caller has already filtered trashed/unknown ids.
func (s *Service) AddVideos(id int64, videoIDs []int64) error {
	if id == WatchLaterID {
		return ErrBuiltIn
	}
	if len(videoIDs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.repo.Get(id); err != nil {
		return err
	}
	if err := s.repo.AddVideos(id, uniqueIDs(videoIDs), s.now()); err != nil {
		return err
	}
	s.announce("membership", id)
	return nil
}

// RemoveVideos removes memberships from a custom playlist. Removing a video
// that is not a member is a no-op.
func (s *Service) RemoveVideos(id int64, videoIDs []int64) error {
	if id == WatchLaterID {
		return ErrBuiltIn
	}
	if len(videoIDs) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.repo.Get(id); err != nil {
		return err
	}
	if err := s.repo.RemoveVideos(id, uniqueIDs(videoIDs)); err != nil {
		return err
	}
	s.announce("membership", id)
	return nil
}

// PlaylistIDsForVideo returns the custom playlist ids containing a video.
func (s *Service) PlaylistIDsForVideo(videoID int64) ([]int64, error) {
	return s.repo.PlaylistIDsForVideo(videoID)
}

// RemoveVideoFromAll is called when a favorite is permanently deleted so no
// stale membership rows remain. It never touches playlists themselves.
func (s *Service) RemoveVideoFromAll(videoID int64) error {
	return s.repo.RemoveVideoFromAll(videoID)
}

func uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}
