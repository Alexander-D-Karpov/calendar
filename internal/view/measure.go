package view

import (
	"io/fs"
	"strings"
	"sync"

	"github.com/golang/freetype/truetype"
	"golang.org/x/image/math/fixed"

	webfs "github.com/Alexander-D-Karpov/calendar/web"
)

// Text sizes of a block, in CSS pixels. The stylesheet has the same numbers in
// components/event.css: the layout decides from these whether a title fits.
const (
	titleSize = 13
	timeSize  = 12
	lineH     = 17.0
	timeH     = 16.0
	padX      = 16.0
	padPhone  = 8.0
)

// pad is the space on both sides of the text of a block.
func (o Options) pad() float64 {
	if o.Phone {
		return padPhone
	}
	return padX
}

// typeface knows how wide text is, so the server can lay a week out without
// asking the browser. The browser draws with the same font files.
type typeface struct {
	mu     sync.RWMutex
	font   *truetype.Font
	widths map[rune]float64
}

var (
	loadFaces = sync.OnceValue(func() [2]*typeface {
		return [2]*typeface{openFace("Inter-Regular.ttf"), openFace("Inter-SemiBold.ttf")}
	})
)

func openFace(name string) *typeface {
	t := &typeface{widths: map[rune]float64{}}
	if b, err := fs.ReadFile(webfs.FS, "static/fonts/"+name); err == nil {
		t.font, _ = truetype.Parse(b)
	}
	return t
}

// em is the advance of a rune at font size 1.
func (t *typeface) em(r rune) float64 {
	t.mu.RLock()
	w, ok := t.widths[r]
	t.mu.RUnlock()
	if ok {
		return w
	}
	w = 0.62
	if t.font != nil {
		if i := t.font.Index(r); i != 0 {
			upm := t.font.FUnitsPerEm()
			w = float64(t.font.HMetric(fixed.Int26_6(upm), i).AdvanceWidth) / float64(upm)
		} else if r > 0x2e80 {
			w = 1.1 // CJK and emoji come from a system font, a full square wide
		}
	}
	t.mu.Lock()
	t.widths[r] = w
	t.mu.Unlock()
	return w
}

func (t *typeface) width(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		w += t.em(r)
	}
	return w * size
}

func titleWidth(s string) float64 { return loadFaces()[1].width(s, titleSize) }

func timeWidth(s string) float64 { return loadFaces()[0].width(s, timeSize) }

// linesIn is how many lines the text takes when it only breaks between words.
func linesIn(s string, width float64) int {
	n, x, space := 1, 0.0, titleWidth(" ")
	for word := range strings.FieldsSeq(s) {
		w := titleWidth(word)
		if x > 0 && x+space+w > width {
			n, x = n+1, w
			continue
		}
		if x > 0 {
			x += space
		}
		x += w
		if w > width && width > 0 { // a word longer than the line is broken by the browser
			n += int(w / width)
		}
	}
	return n
}

// widthFor is the narrowest width that keeps every word whole and fits the text
// in n lines.
func widthFor(s string, n int) float64 {
	w := 0.0
	for word := range strings.FieldsSeq(s) {
		w = max(w, titleWidth(word))
	}
	w = min(w, 220)
	for linesIn(s, w) > n && w < 600 {
		w += 4
	}
	return w
}
