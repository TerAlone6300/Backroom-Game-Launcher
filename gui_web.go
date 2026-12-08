//go:build webui

package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"sync/atomic"
	"time"
)

// Browser mode for platforms the Wails window cannot target (32-bit Windows and
// Linux): the same UI and API are served on 127.0.0.1 and opened in the default
// browser. Build with: go build -tags webui (CGO_ENABLED=0 is enough).

const (
	webFirstVisit = 2 * time.Minute // quit if the browser never connects
	webIdleLimit  = 5 * time.Minute // quit when no page has talked to us for this long
)

// newWebHandler serves the UI and the API for exactly one origin (host) and one
// browser session. A random token in the first URL is exchanged for a
// SameSite=Strict cookie, and requests with any other Host header are refused,
// so other websites and local pages cannot drive the launcher (CSRF, DNS rebinding).
func newWebHandler(assets fs.FS, api http.Handler, host, token string, touch func(authed bool)) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/api/", http.StripPrefix("/api", api))
	mux.Handle("/", http.FileServer(http.FS(assets)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if q := r.URL.Query().Get("t"); q != "" && subtle.ConstantTimeCompare([]byte(q), []byte(token)) == 1 {
			http.SetCookie(w, &http.Cookie{Name: "launcher", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		c, err := r.Cookie("launcher")
		if err != nil || subtle.ConstantTimeCompare([]byte(c.Value), []byte(token)) != 1 {
			http.Error(w, "open the link printed by the launcher", http.StatusUnauthorized)
			return
		}
		touch(true)
		mux.ServeHTTP(w, r)
	})
}

func runWindow(assets fs.FS, api *LauncherHTTPService) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		log.Printf("random token: %v", err)
		return
	}
	token := hex.EncodeToString(buf)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Printf("listen: %v", err)
		return
	}
	host := ln.Addr().String()

	var last atomic.Int64
	var seen atomic.Bool
	last.Store(time.Now().UnixNano())
	touch := func(authed bool) {
		last.Store(time.Now().UnixNano())
		if authed {
			seen.Store(true)
		}
	}
	go func() { _ = http.Serve(ln, newWebHandler(assets, api, host, token, touch)) }()

	url := "http://" + host + "/?t=" + token
	fmt.Printf("Backrooms Game Launcher is open in your browser:\n  %s\nPress Ctrl+C or close this window to quit. It also quits after %v without the page open.\n", url, webIdleLimit)
	openBrowser(url)

	for {
		time.Sleep(10 * time.Second)
		api.mu.Lock()
		busy := api.running
		api.mu.Unlock()
		limit := webIdleLimit
		if !seen.Load() {
			limit = webFirstVisit
		}
		if !busy && time.Since(time.Unix(0, last.Load())) > limit {
			return
		}
	}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
