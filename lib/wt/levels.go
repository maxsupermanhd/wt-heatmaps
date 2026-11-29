package wt

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"strings"

	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
)

type LevelCoords struct {
	Map0     [2]float32 `json:"mapCoord0"`
	Map1     [2]float32 `json:"mapCoord1"`
	TankMap0 [2]float32 `json:"tankMapCoord0"`
	TankMap1 [2]float32 `json:"tankMapCoord1"`
}

// TankMapAreaToWorld turns a box given as fractions of the tank map view into
// world meters. It inverts the transform that the heatmap is painted with, so
// the z axis grows upwards while the view grows downwards. A fraction outside
// 0 to 1 is clamped to the edge of the map.
//
// A fraction of the view names the edge between two heatmap pixels, but a
// heatmap pixel holds the kills that round to its own whole meter. The edge
// therefore sits half a meter below the center of the pixel on x, and half a
// meter above it on z, which the flipped axis reverses. The half meter here
// keeps the box the browser drew and the box the query counts the same.
func (c LevelCoords) TankMapAreaToWorld(box [4]float64) (x0, z0, x1, z1 float64) {
	for i, v := range box {
		box[i] = min(max(v, 0), 1)
	}
	originX := float64(c.TankMap0[0]) - 0.5
	originZ := float64(c.TankMap0[1]) + 0.5
	areaW := math.Abs(float64(c.TankMap0[0] - c.TankMap1[0]))
	areaH := math.Abs(float64(c.TankMap0[1] - c.TankMap1[1]))
	return originX + box[0]*areaW,
		originZ + (1-box[1])*areaH,
		originX + box[2]*areaW,
		originZ + (1-box[3])*areaH
}

func newLevelCoords(l *wtcontent.GameFilesLoader) (map[string]LevelCoords, error) {
	paths, err := l.Paths("aces.vromfs.bin")
	if err != nil {
		return nil, err
	}
	ret := map[string]LevelCoords{}
	for _, p := range paths {
		name, ok := strings.CutPrefix(p, "levels/")
		if !ok || strings.Contains(name, "/") || !strings.HasSuffix(name, ".blk") {
			continue
		}
		level, err := l.Blk("aces.vromfs.bin", p)
		if err != nil {
			return nil, err
		}
		if _, ok := level["tankMapCoord0"]; !ok {
			continue
		}
		var c LevelCoords
		for _, f := range []struct {
			key string
			dst *[2]float32
		}{
			{"mapCoord0", &c.Map0},
			{"mapCoord1", &c.Map1},
			{"tankMapCoord0", &c.TankMap0},
			{"tankMapCoord1", &c.TankMap1},
		} {
			v, ok := level[f.key].([]any)
			// a repeated key gives a list of all its values, take the first
			if len(v) > 0 {
				if first, isList := v[0].([]any); isList {
					v = first
				}
			}
			if !ok || len(v) != 2 {
				return nil, fmt.Errorf("aces.vromfs.bin: %s: %s is %v", p, f.key, level[f.key])
			}
			for i := range v {
				x, ok := v[i].(float64)
				if !ok {
					return nil, fmt.Errorf("aces.vromfs.bin: %s: %s is %v", p, f.key, level[f.key])
				}
				f.dst[i] = float32(x)
			}
		}
		ret["levels/"+strings.TrimSuffix(name, ".blk")+".bin"] = c
	}
	return ret, nil
}

func newLevelNames(l *wtcontent.GameFilesLoader) (map[string]string, error) {
	data, err := l.File("lang.vromfs.bin", "lang/missions_locations.csv")
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.Comma = ';'
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("lang.vromfs.bin: lang/missions_locations.csv: %w", err)
	}
	ret := map[string]string{}
	for i := 1; i < len(rows)-1; i++ {
		row := rows[i]
		if len(row) < 2 || !strings.HasPrefix(row[0], "location/") {
			continue
		}
		// the fields of a csv row share one string, a clone frees the other languages
		ret[strings.Clone(row[0])] = strings.Clone(row[1])
	}
	return ret, nil
}
