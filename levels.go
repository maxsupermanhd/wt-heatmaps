package main

import (
	"context"
	"fmt"
	"main/frontend"
	"main/lib/imagecolorsort"
	"main/lib/killstorage-duckdb"
	"main/lib/wt"
	"slices"
	"strings"

	"github.com/rs/zerolog/log"
)

var levelByColorSorter *imagecolorsort.ImageColorSort[string]

func getSortedLevelStats(ctx context.Context) ([]frontend.LevelStat, error) {
	levelAmounts, err := cachedKSAmountsByLevel.Get(ctx)
	if err != nil {
		return nil, err
	}
	levelNames := make([]string, len(levelAmounts))
	for i, v := range levelAmounts {
		levelNames[i] = v.LevelName
	}
	// a level with no sort value stays in the list
	err = levelByColorSorter.Sort(levelNames)
	if err != nil {
		log.Err(err).Msg("sort levels by tankmap color")
	}
	levels := make([]frontend.LevelStat, 0, len(levelAmounts))
	for _, levelName := range levelNames {
		levels = append(levels, frontend.LevelStat{
			Level:        levelName,
			LevelDisplay: levelToLocalized(levelName),
			Samples: levelAmounts[slices.IndexFunc(levelAmounts, func(val killstorage.AmountsByLevelRow) bool {
				return val.LevelName == levelName
			})].Count,
			Minimap:      minimapURL(levelName, "2048"),
			MinimapSmall: minimapURL(levelName, "128"),
		})
	}
	return levels, nil
}

func getLevelOffsets(level string) (wt.LevelCoords, error) {
	c, ok := gameResources.Levels[level]
	if !ok {
		return c, fmt.Errorf("no coordinates for level %q", level)
	}
	return c, nil
}

func levelToLocalized(n string) string {
	k := strings.TrimPrefix(n, "levels/")
	k = strings.TrimSuffix(k, ".bin")
	base, isWinter := strings.CutSuffix(k, "_snow")
	name, ok := gameResources.LevelNames["location/"+base]
	if isWinter {
		winterName, hasWinterName := gameResources.LevelNames["location/"+k]
		if hasWinterName && winterName != name {
			return strings.TrimSuffix(winterName, " - tank battle")
		}
	}
	if !ok {
		log.Warn().Str("level", n).Str("k", base).Msg("unmatched locale name")
		return n
	}
	name = strings.TrimSuffix(name, " - tank battle")
	if isWinter {
		name += " (winter)"
	}
	return name
}
