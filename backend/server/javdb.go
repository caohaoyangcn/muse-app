package server

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"muse-app/backend/javdb"
)

// handleVideoJavDB returns the extension-collected snapshot for the detail
// page. A favorite that has never been visited on JavDB yields JSON null,
// matching the existing JavDB metadata endpoint's "nothing yet" contract.
func (s *Server) handleVideoJavDB(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	snapshot, err := s.lib.JavDBSnapshot(id)
	if err != nil {
		httpError(w, http.StatusInternalServerError, "JavDB 快照不可用")
		return
	}
	writeJSON(w, snapshot)
}

// handleJavDBVisit accepts the rating and comment candidates parsed from the
// JavDB detail page the user has actually opened. Muse matches the 番号 against
// live favorites and queues a task only for a movie that still needs data or
// has an explicit refresh waiting.
func (s *Server) handleJavDBVisit(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	var visit javdb.Visit
	if err := decodeJSON(r, &visit); err != nil {
		httpError(w, http.StatusBadRequest, "无效的 JavDB 采集结果")
		return
	}
	updated, err := s.lib.RecordJavDBVisit(visit)
	if err != nil {
		httpError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, map[string]int{"updated": updated})
}

type javdbHeartbeatRequest struct {
	LoggedIn bool   `json:"loggedIn"`
	Version  string `json:"version"`
}

func (s *Server) handleJavDBHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var body javdbHeartbeatRequest
	if err := decodeJSON(r, &body); err != nil {
		httpError(w, http.StatusBadRequest, "无效的心跳")
		return
	}
	writeJSON(w, s.lib.JavDBHeartbeat(body.LoggedIn, body.Version))
}

// withPairedExtension guards the extension's JavDB endpoints. These routes are
// excluded from the LAN access-key gate only because they have a stricter,
// separate contract: loopback listener, loopback Host, extension-only Origin,
// and a per-install pairing bearer token. A LAN phone can therefore never use
// them, and a random web page cannot issue writes even if it learns the token.
func (s *Server) withPairedExtension() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := strings.TrimSpace(r.Header.Get("Origin"))
			if origin != "" && pairedExtensionOriginAllowed(origin) {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
			if !javdbLoopbackHostAllowed(r.Host) || !remoteAddrLoopback(r.RemoteAddr) {
				httpError(w, http.StatusForbidden, "仅允许本机浏览器扩展访问")
				return
			}
			if r.Method == http.MethodOptions {
				if origin == "" || !pairedExtensionOriginAllowed(origin) {
					httpError(w, http.StatusForbidden, "来源不被允许")
					return
				}
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "86400")
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if !pairedExtensionRequestAllowed(r, origin) {
				httpError(w, http.StatusForbidden, "仅允许本机浏览器扩展访问")
				return
			}
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !ok || !s.lib.VerifyJavDBPairingToken(strings.TrimSpace(token)) {
				httpError(w, http.StatusUnauthorized, "扩展配对令牌无效")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func pairedExtensionRequestAllowed(r *http.Request, origin string) bool {
	if !javdbLoopbackHostAllowed(r.Host) || !remoteAddrLoopback(r.RemoteAddr) {
		return false
	}
	return origin == "" || pairedExtensionOriginAllowed(origin)
}

func pairedExtensionOriginAllowed(origin string) bool {
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme != "chrome-extension" || parsed.Host == "" {
		return false
	}
	return true
}

func javdbLoopbackHostAllowed(hostport string) bool {
	host := hostport
	if parsed, _, err := net.SplitHostPort(hostport); err == nil {
		host = parsed
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func remoteAddrLoopback(remoteAddr string) bool {
	host := remoteAddr
	if parsed, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = parsed
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
