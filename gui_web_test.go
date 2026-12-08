//go:build webui

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestWebHandler(t *testing.T) {
	assets := fstest.MapFS{"index.html": {Data: []byte("<h1>ui</h1>")}}
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("api:" + r.URL.Path)) })
	touched := 0
	h := newWebHandler(assets, api, "127.0.0.1:5000", "secret", func(bool) { touched++ })

	do := func(host, path, cookie string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = host
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "launcher", Value: cookie})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	if rec := do("evil.example:5000", "/", "secret"); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong Host should be refused, got %d", rec.Code)
	}
	if rec := do("127.0.0.1:5000", "/api/status", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no cookie should be refused, got %d", rec.Code)
	}
	if rec := do("127.0.0.1:5000", "/api/status", "wrong"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad cookie should be refused, got %d", rec.Code)
	}
	rec := do("127.0.0.1:5000", "/?t=secret", "")
	if rec.Code != http.StatusSeeOther || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("token exchange failed: %d %v", rec.Code, rec.Result().Cookies())
	}
	if c := rec.Result().Cookies()[0]; !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Fatalf("cookie must be HttpOnly + SameSite=Strict: %+v", c)
	}
	if rec := do("127.0.0.1:5000", "/?t=nope", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad token should be refused, got %d", rec.Code)
	}
	if rec := do("127.0.0.1:5000", "/api/status", "secret"); rec.Code != 200 || rec.Body.String() != "api:/status" {
		t.Fatalf("api passthrough: %d %q", rec.Code, rec.Body.String())
	}
	if rec := do("127.0.0.1:5000", "/", "secret"); rec.Code != 200 || rec.Body.String() != "<h1>ui</h1>" {
		t.Fatalf("static file: %d %q", rec.Code, rec.Body.String())
	}
	if touched != 2 {
		t.Fatalf("activity should only count for authenticated requests, got %d", touched)
	}
}
