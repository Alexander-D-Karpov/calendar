package account

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Alexander-D-Karpov/calendar/internal/auth"
	"github.com/Alexander-D-Karpov/calendar/internal/config"
	"github.com/Alexander-D-Karpov/calendar/internal/web"
)

func accountRoutes(t *testing.T, env string) http.Handler {
	t.Helper()
	cfg := &config.Config{}
	cfg.App.Env = env
	cfg.App.BaseURL = &url.URL{Scheme: "http", Host: "localhost:8080"}
	cfg.Registration = config.Registration{Enabled: true, PasswordEnabled: true}
	site, err := web.New(web.Deps{Config: cfg, Guard: auth.NewGuard(&auth.Service{}, cfg.App.Origin(), nil)})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	New(site, nil, nil, nil).Routes(mux)
	return mux
}

func TestLocalAuthForms(t *testing.T) {
	dev := accountRoutes(t, config.EnvDevelopment)
	const alias = "http://127.0.0.1:8080"
	const origin = "http://localhost:8080"
	for _, path := range []string{"/login?next=%2Fcal%2Fweek%3Fa%3D1%26b%3D2", "/register", "/forgot", "/reset?token=abc"} {
		w := httptest.NewRecorder()
		dev.ServeHTTP(w, httptest.NewRequest(http.MethodGet, alias+path, nil))
		if w.Code != http.StatusFound || w.Header().Get("Location") != origin+path {
			t.Errorf("%s: got %d, location %q", path, w.Code, w.Header().Get("Location"))
		}
	}

	for _, tc := range []struct {
		h    http.Handler
		base string
	}{
		{dev, origin},
		{dev, "http://127.0.0.1:8081"},
		{dev, "http://example.test:8080"},
		{accountRoutes(t, config.EnvProduction), alias},
	} {
		w := httptest.NewRecorder()
		tc.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.base+"/login", nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET from %s: got %d", tc.base, w.Code)
		}
	}

	r := httptest.NewRequest(http.MethodPost, alias+"/login", nil)
	r.Header.Set("Origin", alias)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	dev.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Errorf("POST on alias: got %d, want 403", w.Code)
	}
}

func TestAuthNavigation(t *testing.T) {
	h := accountRoutes(t, config.EnvDevelopment)
	for page, other := range map[string]string{"/login": "/register", "/register": "/login"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, page+"?next=%2Ftodos", nil))
		body := w.Body.String()
		if strings.Contains(body, `href="`+page) {
			t.Errorf("%s links to itself", page)
		}
		if strings.Count(body, `href="`+other+`?next=%2ftodos"`) != 2 {
			t.Errorf("%s: both the header and the form must preserve next", page)
		}
	}
}
