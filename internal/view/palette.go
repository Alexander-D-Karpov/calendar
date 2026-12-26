package view

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// PeopleColors are handed out to friends in the order they became friends.
var PeopleColors = []string{"8f7bea", "2fa3dc", "e0607a", "e0b400", "2fae8a", "c765b5", "6f8df0", "e08a5a"}

// MutedColor paints the viewer's own events while others are laid over them.
const MutedColor = "8b929c"

type tone struct{ bg, fg, dim string }

// ColorCSS derives everything an event needs from the one colour a calendar
// has: a quiet tint for what repeats and a solid for a one-off, for both
// themes, each with text that stays readable on it. Working in OKLCH keeps the
// tints of different hues equally strong.
func ColorCSS(hex string) string {
	l, c, h := toOKLCH(hex)
	// Yellow and orange turn into brown when darkened, so they stay bright and
	// take dark text instead.
	warm := c > 0.05 && h > 45 && h < 115
	dark := tone{bg: okhex(0.42, min(c, 0.12), h), fg: "ffffff"}
	darkSolid := tone{bg: okhex(0.76, clamp(c, 0.02, 0.13), h), fg: okhex(0.2, min(c, 0.05), h)}
	light := tone{bg: okhex(0.88, min(c, 0.07), h), fg: okhex(0.28, min(c, 0.08), h)}
	lightSolid := tone{bg: okhex(0.47, clamp(c, 0.02, 0.19), h), fg: "ffffff"}
	if warm {
		dark = tone{bg: okhex(0.8, min(c, 0.13), h), fg: okhex(0.22, 0.04, h)}
		darkSolid = tone{bg: okhex(0.9, min(c, 0.17), h), fg: okhex(0.22, 0.04, h)}
		light = tone{bg: okhex(0.92, min(c, 0.09), h), fg: okhex(0.3, 0.06, h)}
		lightSolid = tone{bg: okhex(0.83, min(c, 0.17), h), fg: okhex(0.24, 0.05, h)}
	}
	for _, t := range []*tone{&dark, &darkSolid, &light, &lightSolid} {
		t.dim = mix(t.fg, t.bg, 0.84)
	}
	// The dot and the rail sit on the page itself, so they follow the theme too.
	markDark, markLight := okhex(clamp(l, 0.72, 0.85), c, h), okhex(clamp(l, 0.45, 0.58), c, h)
	if warm {
		markLight = okhex(0.68, min(c, 0.15), h)
	}
	pair := func(a, b string) string { return "light-dark(#" + a + ",#" + b + ")" }
	var b strings.Builder
	fmt.Fprintf(&b, ".hex-%s{--c:%s;", hex, pair(markLight, markDark))
	fmt.Fprintf(&b, "--t:%s;--tf:%s;--td:%s;", pair(light.bg, dark.bg), pair(light.fg, dark.fg), pair(light.dim, dark.dim))
	fmt.Fprintf(&b, "--s:%s;--sf:%s;--sd:%s}\n", pair(lightSolid.bg, darkSolid.bg), pair(lightSolid.fg, darkSolid.fg), pair(lightSolid.dim, darkSolid.dim))
	return b.String()
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

func rgbOf(hex string) [3]float64 {
	var out [3]float64
	for i := range out {
		n, _ := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
		out[i] = float64(n) / 255
	}
	return out
}

func linear(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func gamma(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

func toOKLCH(hex string) (l, c, h float64) {
	rgb := rgbOf(hex)
	r, g, b := linear(rgb[0]), linear(rgb[1]), linear(rgb[2])
	x := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	y := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	z := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	l = 0.2104542553*x + 0.7936177850*y - 0.0040720468*z
	a := 1.9779984951*x - 2.4285922050*y + 0.4505937099*z
	bb := 0.0259040371*x + 0.7827717662*y - 0.8086757660*z
	h = math.Atan2(bb, a) * 180 / math.Pi
	if h < 0 {
		h += 360
	}
	return l, math.Hypot(a, bb), h
}

// okhex gives up chroma until the colour exists in sRGB.
func okhex(l, c, h float64) string {
	for ; c > 0; c -= 0.004 {
		if rgb, ok := fromOKLCH(l, c, h); ok {
			return hexOf(rgb)
		}
	}
	rgb, _ := fromOKLCH(l, 0, h)
	return hexOf(rgb)
}

func fromOKLCH(l, c, h float64) ([3]float64, bool) {
	a, b := c*math.Cos(h*math.Pi/180), c*math.Sin(h*math.Pi/180)
	x := l + 0.3963377774*a + 0.2158037573*b
	y := l - 0.1055613458*a - 0.0638541728*b
	z := l - 0.0894841775*a - 1.2914855480*b
	x, y, z = x*x*x, y*y*y, z*z*z
	out := [3]float64{
		4.0767416621*x - 3.3077115913*y + 0.2309699292*z,
		-1.2684380046*x + 2.6097574011*y - 0.3413193965*z,
		-0.0041960863*x - 0.7034186147*y + 1.7076147010*z,
	}
	ok := true
	for i, v := range out {
		if v < -0.0005 || v > 1.0005 {
			ok = false
		}
		out[i] = gamma(clamp(v, 0, 1))
	}
	return out, ok
}

func hexOf(rgb [3]float64) string {
	return fmt.Sprintf("%02x%02x%02x", int(math.Round(rgb[0]*255)), int(math.Round(rgb[1]*255)), int(math.Round(rgb[2]*255)))
}

func mix(a, b string, share float64) string {
	x, y := rgbOf(a), rgbOf(b)
	for i := range x {
		x[i] = x[i]*share + y[i]*(1-share)
	}
	return hexOf(x)
}

func contrast(a, b string) float64 {
	lum := func(hex string) float64 {
		c := rgbOf(hex)
		return 0.2126*linear(c[0]) + 0.7152*linear(c[1]) + 0.0722*linear(c[2])
	}
	x, y := lum(a), lum(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}
