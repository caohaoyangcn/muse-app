package subtitle

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
)

// sourceDiskKey maps a source video path to the volume whose read bandwidth
// audio extraction consumes. Two extractions on the same key run one after the
// other so a slow drive is not shared by two ffmpeg processes (which would
// each take about twice as long). Tasks still overlap in ASR and LLM, neither
// of which reads the source disk.
func sourceDiskKey(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	slash := filepath.ToSlash(path)
	// Windows drive letters are recognised on every platform so the key does
	// not depend on the build OS (and tests stay portable).
	if len(slash) >= 2 && slash[1] == ':' && isASCIILetter(slash[0]) {
		return strings.ToUpper(slash[:2])
	}
	if vol := strings.ToUpper(strings.TrimSpace(filepath.VolumeName(path))); vol != "" {
		return vol
	}
	// On macOS external volumes live under /Volumes/<name>; everything else
	// shares the root filesystem.
	if rest := strings.TrimPrefix(slash, "/Volumes/"); rest != slash {
		if i := strings.IndexByte(rest, '/'); i > 0 {
			return "/Volumes/" + rest[:i]
		}
		if rest != "" {
			return "/Volumes/" + rest
		}
	}
	return "/"
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// diskGates hands out one slot per source volume. A gate is a buffered channel
// of size one: sending acquires it, receiving releases it. Gates are never
// removed; the map only grows with the number of volumes the library uses.
type diskGates struct {
	mu    sync.Mutex
	gates map[string]chan struct{}
}

func newDiskGates() *diskGates {
	return &diskGates{gates: make(map[string]chan struct{})}
}

// acquire blocks until key is free or ctx ends. onWait, when non-nil, is
// called once before blocking so callers can report that the task is waiting
// on the disk. An empty key is not gated. The returned release must be called
// exactly once after a successful acquire.
func (g *diskGates) acquire(ctx context.Context, key string, onWait func()) (release func(), ok bool) {
	if key == "" {
		return func() {}, true
	}
	g.mu.Lock()
	ch := g.gates[key]
	if ch == nil {
		ch = make(chan struct{}, 1)
		g.gates[key] = ch
	}
	g.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, true
	default:
	}
	if onWait != nil {
		onWait()
	}
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, true
	case <-ctx.Done():
		return nil, false
	}
}
