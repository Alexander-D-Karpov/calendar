package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestColorsCSS(t *testing.T) {
	rec := httptest.NewRecorder()
	colorsCSS(rec, httptest.NewRequest(http.MethodGet, colorsHref([]string{"3b6ea5", "aa3355"}), nil))
	if body := rec.Body.String(); rec.Code != 200 || strings.Count(body, "\n") != 2 || !strings.HasPrefix(body, ".hex-3b6ea5{--c:light-dark(#") || !strings.Contains(body, "\n.hex-aa3355{") {
		t.Fatalf("css = %d %q", rec.Code, rec.Body)
	}
	for _, bad := range []string{"/colors.css?c=red", "/colors.css?c=3B6EA5", "/colors.css?c=3b6ea5;x", "/colors.css"} {
		rec := httptest.NewRecorder()
		colorsCSS(rec, httptest.NewRequest(http.MethodGet, bad, nil))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", bad, rec.Code)
		}
	}
}
