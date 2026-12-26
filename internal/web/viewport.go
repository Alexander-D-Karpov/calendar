package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Alexander-D-Karpov/calendar/internal/domain"
)

const (
	viewportCookie = "vp"
	phoneBelow     = 720
	zoneCookie     = "tz"
)

// Viewport is the size of the browser window. The server lays the calendar out
// itself, so it needs to know how much room there is. The script keeps the
// cookie current and asks for the page again when the guess was off.
type Viewport struct {
	W, H int
}

func ViewportOf(r *http.Request) Viewport {
	if c, err := r.Cookie(viewportCookie); err == nil {
		w, h, _ := strings.Cut(c.Value, "x")
		wi, werr := strconv.Atoi(w)
		hi, herr := strconv.Atoi(h)
		if werr == nil && herr == nil {
			return Viewport{W: min(max(wi, 320), 5120), H: min(max(hi, 400), 3000)}
		}
	}
	if strings.Contains(r.UserAgent(), "Mobi") {
		return Viewport{W: 390, H: 760}
	}
	return Viewport{W: 1440, H: 900}
}

// ZoneOf is the timezone the browser reported, for a visitor without an account.
func ZoneOf(r *http.Request) (*time.Location, bool) {
	c, err := r.Cookie(zoneCookie)
	if err != nil {
		return nil, false
	}
	name, err := url.QueryUnescape(c.Value)
	if err != nil || !domain.ValidTimezone(name) {
		return nil, false
	}
	loc, err := time.LoadLocation(name)
	return loc, err == nil
}

func (v Viewport) Phone() bool {
	return v.W < phoneBelow
}

func (v Viewport) String() string {
	return strconv.Itoa(v.W) + "x" + strconv.Itoa(v.H)
}
