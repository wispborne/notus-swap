package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandlerServesPagesAndFiles(t *testing.T) {
	root := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app</html>")},
		"favicon.svg":     {Data: []byte("<svg/>")},
		"assets/app-1.js": {Data: []byte("js")},
	}
	h := handler(root)
	for _, c := range []struct {
		path, want string
		code       int
	}{
		{"/notus/", "app", 200},
		{"/notus/requests", "app", 200},
		{"/notus/models/qwen", "app", 200},
		// A model ID with a dot looks like a file name.
		{"/notus/models/qwen3.5-27b", "app", 200},
		{"/notus/models/gpt-oss-120b.gguf", "app", 200},
		{"/notus/favicon.svg", "<svg/>", 200},
		{"/notus/assets/app-1.js", "js", 200},
		{"/notus/assets/gone-2.js", "", 404},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: got %d %q, want %d containing %q", c.path, rec.Code, rec.Body.String(), c.code, c.want)
		}
	}
}
