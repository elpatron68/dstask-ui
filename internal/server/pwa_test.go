package server

import (
	"bytes"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPWAFilesWithoutLogin(t *testing.T) {
	h := newTestServer(t).Handler()
	get := func(path, contentType string) []byte {
		t.Helper()
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusOK || !strings.HasPrefix(rr.Header().Get("Content-Type"), contentType) {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Header().Get("Content-Type"))
		}
		return rr.Body.Bytes()
	}
	var m struct {
		StartURL string `json:"start_url"`
		Icons    []struct{ Src, Sizes, Type string }
	}
	if err := json.Unmarshal(get("/manifest.webmanifest", "application/manifest+json"), &m); err != nil || m.StartURL != "/now" || len(m.Icons) != 3 {
		t.Fatalf("manifest: %v %+v", err, m)
	}
	for _, icon := range m.Icons {
		img, err := png.Decode(bytes.NewReader(get(icon.Src, icon.Type)))
		if err != nil {
			t.Fatal(err)
		}
		size := img.Bounds().Dx()
		if want := strings.Split(icon.Sizes, "x")[0]; want != "192" && want != "512" || want == "192" != (size == 192) {
			t.Errorf("%s has size %d, want %s", icon.Src, size, icon.Sizes)
		}
		_, _, _, corner := img.At(0, 0).RGBA()
		if maskable := strings.Contains(icon.Src, "maskable"); (corner == 0xffff) != maskable {
			t.Errorf("%s: opacity of the corner %x", icon.Src, corner)
		}
		// The check mark is white, the background blue
		if r, _, _, _ := img.At(size*26/64, size*40/64).RGBA(); r != 0xffff {
			t.Errorf("%s: no check mark", icon.Src)
		}
	}
	get("/apple-touch-icon.png", "image/png")
	get("/favicon.svg", "image/svg+xml")
	if sw := string(get("/sw.js", "text/javascript")); strings.Count(sw, "`") != 2 || strings.ContainsAny(offlinePage, "\\`") || strings.Contains(offlinePage, "${") {
		t.Error("offline page breaks the service worker")
	}
}
