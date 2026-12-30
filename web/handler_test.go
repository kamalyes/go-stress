//go:build !slim

package web

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConsoleRoutes(t *testing.T) {
	index, err := fs.ReadFile(Dist(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	handler := ConsoleHandler()
	for _, path := range []string{"/distributed/", "/distributed/index.html", "/distributed/plans/new?kind=plan", "/distributed/cases/demo/debug?api=login", "/distributed/tasks/42"} {
		t.Run(path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
			if rec.Code != 200 || rec.Body.String() != string(index) || rec.Header().Get("Cache-Control") != "no-cache" {
				t.Fatalf("expected SPA entry, got %d %v", rec.Code, rec.Header())
			}
		})
	}
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/distributed/assets/missing.js", 404},
		{"GET", "/distributed/icons/missing.svg", 404},
		{"HEAD", "/distributed/tasks/42", 200},
		{"POST", "/distributed/plans", 405},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.status || (tc.method == "HEAD" && rec.Body.Len() != 0) {
			t.Errorf("%s %s: %d, %d bytes", tc.method, tc.path, rec.Code, rec.Body.Len())
		}
	}
}

func TestRedirectConsole(t *testing.T) {
	rec := httptest.NewRecorder()
	RedirectConsole(rec, httptest.NewRequest("GET", "/distributed?key=a%2Fb", nil))
	if rec.Code != 302 || rec.Header().Get("Location") != "/distributed/?key=a%2Fb" {
		t.Fatal(rec.Result())
	}
}
