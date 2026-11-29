package wt

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"

	"github.com/maxsupermanhd/wrpl-inspector/v3/wtcontent"
	"github.com/rs/zerolog/log"
)

type Vehicle struct {
	ID      string
	Name    string
	Country string
	Class   string
	Role    string
	Rank    int
	Premium bool
	Event   bool
}

type VehicleCatalog struct {
	Vehicles map[string]*Vehicle
	RankMax  int
}

func newVehicleCatalog(l *wtcontent.GameFilesLoader) (*VehicleCatalog, error) {
	wpcost, err := l.Blk("char.vromfs.bin", "config/wpcost.blk")
	if err != nil {
		return nil, err
	}
	shop, err := l.Blk("char.vromfs.bin", "config/shop.blk")
	if err != nil {
		return nil, err
	}

	c := &VehicleCatalog{Vehicles: map[string]*Vehicle{}}
	var errs []error
	for id, val := range wpcost {
		if id == "economicRankMax" {
			rankMax, ok := val.(int64)
			if !ok {
				return nil, fmt.Errorf("wpcost.blk: economicRankMax is %T", val)
			}
			c.RankMax = int(rankMax)
			continue
		}
		u, ok := val.(map[string]any)
		if !ok {
			if list, isList := val.([]any); isList && len(list) > 0 {
				if _, isBlock := list[0].(map[string]any); isBlock {
					log.Warn().Str("id", id).Int("count", len(list)).Msg("wpcost.blk: duplicate vehicle id, vehicle skipped")
				}
			}
			continue
		}
		rank, _ := u["economicRankHistorical"].(int64)
		costGold, _ := u["costGold"].(int64)
		event, _ := u["event"].(string)
		v := &Vehicle{
			ID:      id,
			Rank:    int(rank),
			Premium: costGold > 0,
			Event:   event != "",
		}
		v.Country, _ = u["country"].(string)
		v.Role, _ = u["unitClass"].(string)
		key := strings.ToLower(id)
		if prev, ok := c.Vehicles[key]; ok {
			errs = append(errs, fmt.Errorf("wpcost.blk: ids %q and %q have the same lower case", prev.ID, id))
		}
		c.Vehicles[key] = v
	}

	var walk func(country, class string, block map[string]any)
	walk = func(country, class string, block map[string]any) {
		for id, val := range block {
			children, ok := val.([]any)
			if !ok {
				children = []any{val}
			}
			for _, child := range children {
				b, ok := child.(map[string]any)
				if !ok {
					continue
				}
				if _, ok := b["rank"]; !ok {
					walk(country, class, b)
					continue
				}
				if v, ok := c.Vehicles[strings.ToLower(id)]; ok {
					v.Country = country
					v.Class = class
				}
			}
		}
	}
	for country, val := range shop {
		trees, ok := val.(map[string]any)
		if !ok {
			continue
		}
		for class, val := range trees {
			tree, ok := val.(map[string]any)
			if !ok {
				continue
			}
			walk(country, class, tree)
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	units, err := l.File("lang.vromfs.bin", "lang/units.csv")
	if err != nil {
		return nil, err
	}
	r := csv.NewReader(bytes.NewReader(units))
	r.Comma = ';'
	r.ReuseRecord = true
	for {
		row, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("lang.vromfs.bin: lang/units.csv: %w", err)
		}
		if len(row) < 2 {
			continue
		}
		id, ok := strings.CutSuffix(strings.ToLower(row[0]), "_shop")
		if !ok {
			continue
		}
		v, ok := c.Vehicles[id]
		if !ok {
			continue
		}
		// the game font draws nation and event markers from symbol and private use characters
		v.Name = strings.Clone(strings.TrimSpace(strings.Map(func(ch rune) rune {
			if unicode.In(ch, unicode.So, unicode.Co) || ch > unicode.MaxASCII && unicode.Is(unicode.Sm, ch) {
				return -1
			}
			return ch
		}, row[1])))
	}
	return c, nil
}

func (c *VehicleCatalog) Filter(rankMin, rankMax *int, class, country string) []string {
	ranged := rankMin != nil || rankMax != nil
	if !ranged && class == "" && country == "" {
		return nil
	}
	lo, hi := 0, c.RankMax
	if rankMin != nil && *rankMin >= 0 && *rankMin <= c.RankMax {
		lo = *rankMin
	}
	if rankMax != nil && *rankMax >= 0 && *rankMax <= c.RankMax {
		hi = *rankMax
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	ret := []string{}
	for id, v := range c.Vehicles {
		if ranged && (v.Rank < lo || v.Rank > hi) {
			continue
		}
		if class != "" && v.Class != class && v.Role != class {
			continue
		}
		if country != "" && v.Country != country {
			continue
		}
		ret = append(ret, id)
	}
	slices.Sort(ret)
	return ret
}
