package areaarrows

import (
	"fmt"
	killstorage "main/lib/killstorage-duckdb"
	"math"
	"slices"
	"strings"
)

// Glyph draws the kills as filled petals and the deaths as outlined petals
func Glyph(directions *killstorage.AreaDirections) string {
	kills, deaths := smoothDirections(directions.Kills[:]), smoothDirections(directions.Deaths[:])
	top := max(slices.Max(kills), slices.Max(deaths))
	if top == 0 {
		return ""
	}
	k, d := petals(kills, top), petals(deaths, top)
	return fmt.Sprintf(`<svg viewBox="-104 -104 208 208" stroke-linejoin="round">`+
		`<title>North is up. Orange points to the victims of the area, and blue points to its killers.</title>`+
		`<polygon points="%s" fill="#ff8f14" stroke="#0a0a0d" stroke-width="5" paint-order="stroke"/>`+
		`<polygon points="%s" fill="none" stroke="#0a0a0d" stroke-width="6"/>`+
		`<polygon points="%s" fill="none" stroke="#388fff" stroke-width="3"/></svg>`, k, d, d)
}

func smoothDirections(counts []float64) []float64 {
	const sigma = 4
	const reach = 3 * sigma
	out := make([]float64, len(counts))
	for d := -reach; d <= reach; d++ {
		w := math.Exp(-float64(d*d) / (2 * sigma * sigma))
		for i := range out {
			out[i] += w * counts[(i+d+len(counts))%len(counts)]
		}
	}
	return out
}

// petals gives the points of a polygon with a radius of 100 or less. The cut
// puts at least 60% of the directions at the center, so the petals stay apart.
func petals(counts []float64, top float64) string {
	sorted := slices.Sorted(slices.Values(counts))
	peak := sorted[len(sorted)-1]
	cut := max(sorted[len(sorted)*6/10], peak/4)
	points := strings.Builder{}
	atCenter := false
	for i, n := range counts {
		if n <= cut {
			if !atCenter {
				points.WriteString("0,0 ")
			}
			atCenter = true
			continue
		}
		atCenter = false
		r := 100 * math.Sqrt(n/top) * math.Pow((n-cut)/(peak-cut), 0.4)
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(len(counts)))
		fmt.Fprintf(&points, "%.1f,%.1f ", r*sin, -r*cos)
	}
	return points.String()
}
