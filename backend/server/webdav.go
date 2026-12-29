package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/webdav"

	"muse-app/backend/api"
	"muse-app/backend/streaming"
)

// handleWebDAV serves a read-only, library-backed WebDAV view for native
// players such as Infuse. The virtual tree mirrors each local favorite's
// directory path, and next to every video it exposes Muse's subtitles: the
// untagged "<video>.ass" with the styled Chinese + Japanese bilingual script
// and the "<video>.srt" Simplified Chinese fallback. Japanese-only tracks are
// never exposed. That is the same naming rule the sidecar writer uses, so
// Infuse discovers the subtitles like normal files while video bytes are still
// served directly with HTTP Range support.
func (s *Server) handleWebDAV(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodOptions:
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PROPFIND")
		w.Header().Set("DAV", "1")
		w.Header().Set("MS-Author-Via", "DAV")
		w.WriteHeader(http.StatusOK)
		return
	}

	fs, err := newDAVFS(s.lib)
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch r.Method {
	case "PROPFIND":
		dav := &webdav.Handler{
			Prefix:     "/dav",
			FileSystem: fs,
			LockSystem: webdav.NewMemLS(),
		}
		dav.ServeHTTP(w, r)
	case http.MethodGet, http.MethodHead:
		s.handleWebDAVGet(w, r, fs)
	default:
		w.Header().Set("Allow", "OPTIONS, GET, HEAD, PROPFIND")
		http.Error(w, "WebDAV 为只读", http.StatusMethodNotAllowed)
	}
}

// handleWebDAVEntries returns the same local favorites the WebDAV tree
// exposes. The LAN web shell uses it to decide whether a one-click player URL
// can point at /dav/ and whether an external subtitle track should be passed
// alongside it.
func (s *Server) handleWebDAVEntries(w http.ResponseWriter, r *http.Request) {
	entries, err := s.lib.WebDAVEntries()
	if err != nil {
		httpError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, entries)
}

func (s *Server) handleWebDAVGet(w http.ResponseWriter, r *http.Request, fs *davFS) {
	node := fs.lookup(r.URL.Path)
	if node == nil {
		http.NotFound(w, r)
		return
	}
	if node.dir {
		http.Error(w, "不能直接读取目录", http.StatusMethodNotAllowed)
		return
	}
	if node.video != nil && node.subLang == "" {
		st, err := os.Stat(node.video.Path)
		if err != nil || st.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Last-Modified", st.ModTime().UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", fmt.Sprintf(`"%d-%d-%d"`, node.video.ID, st.Size(), st.ModTime().UnixNano()))
		streaming.ServeFile(w, r, node.video.Path, streaming.ContentTypeFor(node.video.FileName))
		return
	}

	data, err := fs.subtitleData(node)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	contentType := "application/x-subrip; charset=utf-8"
	if node.subFormat == "ass" {
		contentType = "text/x-ssa; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Disposition", "inline")
	if fi, err := fs.infoFor(node); err == nil {
		w.Header().Set("Last-Modified", fi.ModTime().UTC().Format(http.TimeFormat))
		w.Header().Set("ETag", fmt.Sprintf(`"%d-%d-%d"`, node.video.ID, fi.Size(), fi.ModTime().UnixNano()))
	}
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}

// davFS is one request's snapshot of the library as a virtual read-only
// filesystem. Building a fresh snapshot per request keeps listings consistent
// and means a favorite removed mid-browse simply stops appearing.
type davFS struct {
	lib  *api.Library
	root *davNode
}

type davNode struct {
	name     string
	dir      bool
	children map[string]*davNode
	video    *api.WebDAVEntry
	// subLang is non-empty for the virtual sidecar subtitle files; the bytes
	// come from the subtitle data dir, not necessarily from sidecars on disk.
	// subFormat is "ass" for the styled bilingual script and "srt" for the
	// Chinese fallback.
	subLang   string
	subFormat string
	subBytes  []byte
	subErr    error
	subLoaded bool
}

func newDAVFS(lib *api.Library) (*davFS, error) {
	if lib == nil {
		return nil, errors.New("WebDAV 服务未初始化")
	}
	entries, err := lib.WebDAVEntries()
	if err != nil {
		return nil, err
	}
	root := &davNode{dir: true, children: make(map[string]*davNode)}
	for i := range entries {
		entry := entries[i]
		segs := virtualPathSegments(entry.Path)
		if len(segs) == 0 {
			continue
		}
		dir := root
		conflict := false
		for _, seg := range segs[:len(segs)-1] {
			child := dir.children[seg]
			if child == nil {
				child = &davNode{name: seg, dir: true, children: make(map[string]*davNode)}
				dir.children[seg] = child
			} else if !child.dir {
				conflict = true
				break
			}
			dir = child
		}
		if conflict {
			continue
		}
		name := segs[len(segs)-1]
		if _, exists := dir.children[name]; exists {
			continue
		}
		video := entry
		dir.children[name] = &davNode{name: name, video: &video}

		ext := filepath.Ext(name)
		if ext == "" {
			ext = filepath.Ext(video.FileName)
		}
		base := strings.TrimSuffix(name, ext)
		addSubtitle := func(subName, lang, format string) {
			if subName == name {
				return
			}
			if _, exists := dir.children[subName]; exists {
				return
			}
			dir.children[subName] = &davNode{name: subName, video: &video, subLang: lang, subFormat: format}
		}
		if video.HasZh {
			addSubtitle(base+".srt", "zh", "srt")
		}
		if video.HasAss {
			addSubtitle(base+".ass", "zh", "ass")
		}
	}
	return &davFS{lib: lib, root: root}, nil
}

func (fs *davFS) lookup(urlPath string) *davNode {
	reqPath := strings.TrimPrefix(urlPath, "/dav")
	segs, ok := splitDAVPath(reqPath)
	if !ok {
		return nil
	}
	node := fs.root
	for _, seg := range segs {
		if !node.dir {
			return nil
		}
		node = node.children[seg]
		if node == nil {
			return nil
		}
	}
	return node
}

func splitDAVPath(raw string) ([]string, bool) {
	if raw == "" || raw == "/" {
		return nil, true
	}
	if strings.ContainsAny(raw, "\\\x00") {
		return nil, false
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." || seg == "." {
			return nil, false
		}
	}
	trimmed := strings.Trim(raw, "/")
	if trimmed == "" {
		return nil, true
	}
	parts := strings.Split(trimmed, "/")
	for _, seg := range parts {
		if seg == "" {
			return nil, false
		}
	}
	return parts, true
}

// virtualPathSegments turns a local path into WebDAV path segments. A Windows
// drive becomes a top-level virtual folder ("E:\video\a.mp4" -> ["E","video",
// "a.mp4"]); UNC shares and Unix paths split the same way without exposing
// anything outside the paths the library actually owns.
func virtualPathSegments(fullPath string) []string {
	clean := filepath.Clean(fullPath)
	vol := filepath.VolumeName(clean)
	rest := strings.TrimPrefix(clean, vol)
	rest = strings.TrimLeft(rest, `/\`)
	var segs []string
	if vol != "" {
		v := strings.TrimSuffix(vol, ":")
		v = strings.Trim(v, `\/`)
		for _, part := range strings.FieldsFunc(v, isPathSeparator) {
			if part != "" && part != "." && part != ".." {
				segs = append(segs, part)
			}
		}
	}
	for _, part := range strings.FieldsFunc(rest, isPathSeparator) {
		if part != "" && part != "." && part != ".." {
			segs = append(segs, part)
		}
	}
	return segs
}

func isPathSeparator(r rune) bool { return r == '/' || r == '\\' }

func (fs *davFS) subtitleData(node *davNode) ([]byte, error) {
	if node.video == nil || node.subLang == "" {
		return nil, os.ErrNotExist
	}
	if node.subLoaded {
		return node.subBytes, node.subErr
	}
	node.subLoaded = true
	if node.subFormat == "ass" {
		node.subBytes, node.subErr = fs.lib.SubtitleASS(node.video.ID)
	} else {
		node.subBytes, node.subErr = fs.lib.SubtitleSRT(node.video.ID, node.subLang)
	}
	return node.subBytes, node.subErr
}

func (fs *davFS) infoFor(node *davNode) (os.FileInfo, error) {
	if node.dir {
		return davFileInfo{name: node.name, dir: true, modTime: time.Unix(0, 0).UTC()}, nil
	}
	if node.subLang != "" {
		data, err := fs.subtitleData(node)
		if err != nil {
			return nil, err
		}
		modTime := time.Unix(0, 0).UTC()
		if node.video.SubtitleUpdatedAt > 0 {
			modTime = time.UnixMilli(node.video.SubtitleUpdatedAt).UTC()
		}
		return davFileInfo{name: node.name, size: int64(len(data)), modTime: modTime}, nil
	}
	st, err := os.Stat(node.video.Path)
	if err != nil {
		if node.video.FileSize > 0 {
			return davFileInfo{
				name:    node.name,
				size:    node.video.FileSize,
				modTime: time.UnixMilli(node.video.UpdatedAt).UTC(),
			}, nil
		}
		return nil, err
	}
	return davFileInfo{name: node.name, size: st.Size(), modTime: st.ModTime()}, nil
}

// ---- webdav.FileSystem (read-only) ----

func (fs *davFS) Mkdir(context.Context, string, os.FileMode) error {
	return os.ErrPermission
}

func (fs *davFS) RemoveAll(context.Context, string) error {
	return os.ErrPermission
}

func (fs *davFS) Rename(context.Context, string, string) error {
	return os.ErrPermission
}

func (fs *davFS) Stat(_ context.Context, name string) (os.FileInfo, error) {
	segs, ok := splitDAVPath(name)
	if !ok {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	node := fs.root
	for _, seg := range segs {
		if !node.dir {
			node = nil
			break
		}
		node = node.children[seg]
		if node == nil {
			break
		}
	}
	if node == nil {
		return nil, &os.PathError{Op: "stat", Path: name, Err: os.ErrNotExist}
	}
	fi, err := fs.infoFor(node)
	if err != nil {
		return nil, &os.PathError{Op: "stat", Path: name, Err: err}
	}
	return fi, nil
}

func (fs *davFS) OpenFile(_ context.Context, name string, flag int, _ os.FileMode) (webdav.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR|os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrPermission}
	}
	segs, ok := splitDAVPath(name)
	if !ok {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	node := fs.root
	for _, seg := range segs {
		if !node.dir {
			node = nil
			break
		}
		node = node.children[seg]
		if node == nil {
			break
		}
	}
	if node == nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	if node.dir {
		return &davDirFile{fs: fs, node: node}, nil
	}
	if node.subLang != "" {
		data, err := fs.subtitleData(node)
		if err != nil {
			return nil, &os.PathError{Op: "open", Path: name, Err: err}
		}
		fi, err := fs.infoFor(node)
		if err != nil {
			return nil, &os.PathError{Op: "open", Path: name, Err: err}
		}
		return &davSubtitleFile{Reader: bytes.NewReader(data), info: fi}, nil
	}
	file, err := os.Open(node.video.Path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	st, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	if st.IsDir() {
		_ = file.Close()
		return nil, &os.PathError{Op: "open", Path: name, Err: os.ErrNotExist}
	}
	return &davVideoFile{
		File: file,
		info: davFileInfo{name: node.name, size: st.Size(), modTime: st.ModTime()},
	}, nil
}

type davFileInfo struct {
	name    string
	size    int64
	modTime time.Time
	dir     bool
}

func (fi davFileInfo) Name() string       { return fi.name }
func (fi davFileInfo) Size() int64        { return fi.size }
func (fi davFileInfo) ModTime() time.Time { return fi.modTime }
func (fi davFileInfo) IsDir() bool        { return fi.dir }
func (fi davFileInfo) Sys() any           { return nil }
func (fi davFileInfo) Mode() fs.FileMode {
	if fi.dir {
		return fs.ModeDir | 0o555
	}
	return 0o444
}

type davDirFile struct {
	fs      *davFS
	node    *davNode
	entries []os.FileInfo
	offset  int
	loaded  bool
}

func (f *davDirFile) Read([]byte) (int, error) {
	return 0, errors.New("is a directory")
}

func (f *davDirFile) Seek(int64, int) (int64, error) {
	return 0, errors.New("is a directory")
}

func (f *davDirFile) Close() error { return nil }

func (f *davDirFile) Write([]byte) (int, error) { return 0, os.ErrPermission }

func (f *davDirFile) Stat() (os.FileInfo, error) { return f.fs.infoFor(f.node) }

func (f *davDirFile) Readdir(count int) ([]os.FileInfo, error) {
	if !f.loaded {
		names := make([]string, 0, len(f.node.children))
		for name := range f.node.children {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			fi, err := f.fs.infoFor(f.node.children[name])
			if err != nil {
				continue
			}
			f.entries = append(f.entries, fi)
		}
		f.loaded = true
	}
	if count <= 0 {
		rest := f.entries[f.offset:]
		f.offset = len(f.entries)
		return rest, nil
	}
	if f.offset >= len(f.entries) {
		return nil, io.EOF
	}
	end := f.offset + count
	if end > len(f.entries) {
		end = len(f.entries)
	}
	out := f.entries[f.offset:end]
	f.offset = end
	return out, nil
}

type davVideoFile struct {
	*os.File
	info os.FileInfo
}

func (f *davVideoFile) Stat() (os.FileInfo, error) { return f.info, nil }

func (f *davVideoFile) Write([]byte) (int, error) { return 0, os.ErrPermission }

type davSubtitleFile struct {
	*bytes.Reader
	info os.FileInfo
}

func (f *davSubtitleFile) Close() error { return nil }

func (f *davSubtitleFile) Stat() (os.FileInfo, error) { return f.info, nil }

func (f *davSubtitleFile) Write([]byte) (int, error) { return 0, os.ErrPermission }

func (f *davSubtitleFile) Readdir(int) ([]os.FileInfo, error) {
	return nil, errors.New("not a directory")
}
