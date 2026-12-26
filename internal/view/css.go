package view

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
)

// xSteps is how finely a percent of the column is cut into classes.
const xSteps = 2

// GridCSS is every position a block can take. The pages carry no inline styles,
// the Content-Security-Policy does not allow them, so a position is a class.
func GridCSS() []byte {
	var b bytes.Buffer
	for i := 1; i <= SlotsPerDay; i++ {
		fmt.Fprintf(&b, ".gr-%d{grid-row-start:%d}\n", i, i)
	}
	for i := 1; i <= SlotsPerDay; i++ {
		fmt.Fprintf(&b, ".gs-%d{grid-row-end:span %d}\n", i, i)
	}
	for i := 0; i <= 96*xSteps; i++ {
		fmt.Fprintf(&b, ".x-%d{margin-left:%g%%}\n", i, float64(i)/xSteps)
	}
	for i := 4 * xSteps; i <= 100*xSteps; i++ {
		fmt.Fprintf(&b, ".w-%d{width:%g%%}\n", i, float64(i)/xSteps)
	}
	for i := 0; i <= latestWake; i++ {
		rows := i * SlotsPerHour
		hidden := ""
		if rows > 0 {
			hidden = fmt.Sprintf("repeat(%d,0)", rows)
		}
		fmt.Fprintf(&b, ".from-%d{--rows:%d;--day:%srepeat(%d,var(--slot))}\n", i, SlotsPerDay-rows, hidden, SlotsPerDay-rows)
	}
	for c := 1; c <= MaxCols; c++ {
		for k := 1; k <= MaxTrack; k++ {
			fmt.Fprintf(&b, ".t%d-%d{--k%d:%d;--t%d:minmax(%dpx,%dfr)}\n", c, k, c, k, c, k*TrackPx, k)
		}
	}
	for n := 1; n <= MaxCols; n++ {
		tracks, sum := make([]string, n), make([]string, n)
		for i := range n {
			tracks[i], sum[i] = fmt.Sprintf("var(--t%d)", i+1), fmt.Sprintf("var(--k%d)", i+1)
		}
		fmt.Fprintf(&b, ".cols-%d{--n:%d;--tracks:%s;--sum:calc((%s)*%dpx)}\n", n, n, strings.Join(tracks, " "), strings.Join(sum, " + "), TrackPx)
		fmt.Fprintf(&b, ".gcol-%d{grid-column-start:%d}\n.gspan-%d{grid-column-end:span %d}\n", n, n, n, n)
	}
	for i := 1; i <= MaxRows; i++ {
		fmt.Fprintf(&b, ".grow-%d{grid-row-start:%d}\n", i, i)
	}
	for i := 0; i <= MaxRows; i++ {
		fmt.Fprintf(&b, ".ad-%d{--allday:%d}\n.wk-%d{--bars:%d}\n", i, i, i, i)
	}
	for i := 0; i <= MaxPeople; i++ {
		fmt.Fprintf(&b, ".rails-%d{--rails:%s}\n", i, railWidth(i))
		if i > 0 {
			fmt.Fprintf(&b, ".rail-%d{right:%dpx}\n", i, 2+(i-1)*int(railPx))
		}
	}
	return b.Bytes()
}

func railWidth(n int) string {
	if n == 0 {
		return "0px"
	}
	return strconv.Itoa(n*int(railPx)+4) + "px"
}
