package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"main/lib/killstorage-duckdb"
	"main/lib/wt"
	"math"
	"net/http"
	"time"

	"github.com/fogleman/gg"
	"github.com/rs/zerolog/log"
)

var heatPercentiles = map[string]int{
	"95":     95000,
	"99":     99000,
	"99.5":   99500,
	"99.9":   99900,
	"99.99":  99990,
	"99.999": 99999,
}

func serveHeat(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	scoreIntensity := int64(urlValueIntOr(q, "scoreIntensity", 0))
	countIntensity := int64(urlValueIntOr(q, "countIntensity", 0))
	if (scoreIntensity != 0 || countIntensity != 0) && !apiAuthorizedFor(w, r, "intensity") {
		return
	}
	percentile, ok := heatPercentiles[q.Get("percentile")]
	if !ok {
		percentile = heatPercentiles["99.9"]
	}
	kq := buildKillQuery(q)
	if kq == nil {
		w.WriteHeader(400)
		return
	}

	level := q.Get("level")
	levelOffsets, err := getLevelOffsets(level)
	if err != nil {
		log.Err(err).Msg("get level offsets")
		w.WriteHeader(500)
		return
	}

	var tally []killstorage.KillTally

	perf := time.Now()
	if isDefaultQuery(q) {
		err = cachedHeat.Access(level, func(a *cachedHeatAggregate) (*cachedHeatAggregate, error) {
			if a == nil {
				perf := time.Now()
				var err error
				a, err = cachedHeatInitAggregate(r.Context(), level)
				log.Info().Msgf("heat perf cache miss took %s", time.Since(perf).String())
				if err != nil {
					return nil, err
				}
			} else {
				log.Info().Msg("heat perf cache hit")
			}
			// a copy, as the render runs after the level lock is released
			for v := range a.Loop() {
				tally = append(tally, *v)
			}
			return a, nil
		})
	} else {
		// log.Info().Msg(kq.Dump())
		tally, err = ks.GetKillCountsByCoord(r.Context(), kq)
	}
	if err != nil {
		log.Err(err).Msg("get kills")
		w.WriteHeader(500)
		return
	}
	out, err := renderTally(levelOffsets, tally, scoreIntensity, countIntensity, percentile)
	if err != nil {
		log.Err(err).Msg("render heat")
		w.WriteHeader(500)
		return
	}
	log.Info().Msgf("heat perf total %s", time.Since(perf).String())

	w.Write(out)
}

func renderTally(levelOffsets wt.LevelCoords, tally []killstorage.KillTally, scoreIntensity, countIntensity int64, percentile int) ([]byte, error) {
	perf := time.Now()

	areaW := float32(math.Abs(float64(levelOffsets.TankMap0[0] - levelOffsets.TankMap1[0])))
	areaH := float32(math.Abs(float64(levelOffsets.TankMap0[1] - levelOffsets.TankMap1[1])))
	areaOffsetX := levelOffsets.TankMap0[0]
	areaOffsetZ := levelOffsets.TankMap0[1]
	outputW := int(areaW)
	outputH := int(areaH)
	// a level with no tank map area has no pixels, and the scaling below
	// would divide by zero
	if outputW == 0 || outputH == 0 {
		return nil, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, outputW, outputH))

	// log.Info().Msgf("scale %f %f area %f %f offsets %#v", scaleW, scaleH, areaW, areaH, levelOffsets)
	scaleW, scaleH := float64(outputW), float64(outputH)
	pixOffset := func(v *killstorage.KillTally) int {
		x := float64((float32(v.X)-areaOffsetX)/areaW)*scaleW + 0.5
		z := float64(1-(float32(v.Z)-areaOffsetZ)/areaH)*scaleH + 0.5
		if x > 0 && x < scaleW && z > 0 && z < scaleH {
			return (int(z)*outputW + int(x)) * 4
		}
		return -1
	}

	const limit = 1023
	var histCount, histDelta [limit + 1]uint32
	auto := scoreIntensity == 0 || countIntensity == 0
	if auto {
		for i := len(tally) - 1; i >= 0; i-- {
			v := &tally[i]
			o := pixOffset(v)
			if o < 0 || out.Pix[o] != 0 {
				continue
			}
			out.Pix[o] = 1
			vk, vd := int64(v.Kills), int64(v.Deaths)
			histCount[min(uint64(vk+vd), limit)]++
			histDelta[min(uint64(max(vk-vd, vd-vk)), limit)]++
		}
	}
	fullScale := func(hist *[limit + 1]uint32) float64 {
		total := 0
		for _, c := range hist[1:] {
			total += int(c)
		}
		full := 1
		for seen := int(hist[full]); seen*100000 < total*percentile; seen += int(hist[full]) {
			full++
		}
		return float64(full)
	}
	fullCount := fullScale(&histCount)
	fullDelta := fullScale(&histDelta)

	deltaStops := [5][3]float64{{0, 200, 255}, {0, 80, 255}, {0, 0, 0}, {255, 0, 0}, {255, 200, 0}}

	var alphas [limit + 1]uint32
	for i := range alphas {
		if countIntensity == 0 {
			alphas[i] = uint32(255 * math.Sqrt(min(float64(i)/fullCount, 1)))
		} else {
			alphas[i] = uint32(uint8(min(int64(i)*countIntensity, 255)))
		}
	}
	var colors [2*limit + 1][3]uint8
	for i := range colors {
		vdelta := int64(i - limit)
		if scoreIntensity == 0 {
			pos := (max(min(float64(vdelta)/fullDelta, 1), -1) + 1) * 2
			stop := min(int(pos), 3)
			for c := range 3 {
				from, to := deltaStops[stop][c], deltaStops[stop+1][c]
				colors[i][c] = uint8(math.Round(from + (to-from)*(pos-float64(stop))))
			}
		} else {
			colors[i][0] = uint8(max(min(vdelta*scoreIntensity, 255), 0))
			colors[i][1] = uint8(max(min(vdelta*vdelta, 255), 0) / 2)
			colors[i][2] = uint8(max(min(-vdelta*scoreIntensity, 255), 0))
		}
	}

	totalN := uint64(0)
	for i := range tally {
		v := &tally[i]
		o := pixOffset(v)
		if o < 0 {
			continue
		}
		totalN += uint64(v.Kills + v.Deaths)
		vk, vd := int64(v.Kills), int64(v.Deaths)
		c := &colors[max(min(vk-vd, limit), -limit)+limit]
		a := alphas[min(uint64(vk+vd), limit)]
		m := uint32(255)
		if auto {
			m = a
		}
		binary.LittleEndian.PutUint32(out.Pix[o:o+4], uint32(c[0])*m/255|uint32(c[1])*m/255<<8|uint32(c[2])*m/255<<16|a<<24)
	}

	ret := ggStrings(gg.NewContextForRGBA(out), 20, 20, color.RGBA{R: 255, G: 255, B: 255, A: 128}, color.RGBA{R: 0, G: 0, B: 0, A: 255},
		"Rendered by FlexCoral at thunder.nanachi.party",
		"Data provided by Lux",
		fmt.Sprintf("Data points: %d", totalN),
		"CC BY-NC-SA 4.0",
		time.Now().Round(0).String(),
	)

	log.Info().Msgf("heat perf render took %s", time.Since(perf).String())

	buf := &bytes.Buffer{}
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(buf, ret.Image()); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
