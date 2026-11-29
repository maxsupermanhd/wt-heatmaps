package main

import (
	"main/lib/killstorage-duckdb"
	"net/url"
	"time"

	"github.com/rs/zerolog/log"
)

func isDefaultQuery(vals url.Values) bool {
	d := map[string]string{
		"mission":               "",
		"team":                  "",
		"killTimeMin":           "",
		"killTimeMax":           "",
		"killerBattleRatingMin": "",
		"killerBattleRatingMax": "",
		"killerVehicleClass":    "",
		"killerVehicleCountry":  "",
		"victimBattleRatingMin": "",
		"victimBattleRatingMax": "",
		"victimVehicleClass":    "",
		"victimVehicleCountry":  "",
		"sessionTimeMin":        "",
		"sessionTimeMax":        "",
		"sessionAgeDays":        "",
		"x":                     "",
		"z":                     "",
		"r":                     "",
	}
	for k, v := range vals {
		dv, ok := d[k]
		if !ok {
			continue
		}
		if len(v) != 1 {
			continue
		}
		if dv != v[0] {
			return false
		}
	}
	return true
}

func buildKillQuery(q url.Values) killstorage.QueryConditions {
	kq := killstorage.QueryConditions{}
	if val := q.Get("level"); val != "" {
		kq.QueryWithLevel(val)
	}
	if val := q.Get("mission"); val != "" {
		kq.QueryWithMission(val)
	}
	if len(kq) == 0 {
		return nil
	}
	kq.QueryWithDirectWeapon()
	if val := urlValueInt(q, "team"); val != nil {
		kq.QueryWithTeam(*val)
	}
	if val := urlValueInt(q, "killTimeMin"); val != nil {
		kq.QueryWithKillTimeMin(time.Duration(*val) * time.Second)
	}
	if val := urlValueInt(q, "killTimeMax"); val != nil {
		kq.QueryWithKillTimeMax(time.Duration(*val) * time.Second)
	}
	killerVehicles := vehicleEconomyCatalog.GetAllInRange(urlValueInt(q, "killerBattleRatingMin"), urlValueInt(q, "killerBattleRatingMax"))
	if val := q.Get("killerVehicleClass"); val != "" {
		log.Info().Str("killerVehicleClass", val).Msg("killerVehicleClass")
		if killerVehicles == nil {
			killerVehicles = []string{}
			for k, v := range vehicleEconomyCatalog.Vehicles {
				if v.UnitClass == val {
					killerVehicles = append(killerVehicles, k)
				}
			}
		} else {
			filtered := []string{}
			for _, v := range killerVehicles {
				if vehicleEconomyCatalog.Vehicles[v].UnitClass == val {
					filtered = append(filtered, v)
				}
			}
			killerVehicles = filtered
		}
	}
	if val := q.Get("killerVehicleCountry"); val != "" {
		if killerVehicles == nil {
			killerVehicles = []string{}
			for k, v := range vehicleEconomyCatalog.Vehicles {
				if v.Country == val {
					killerVehicles = append(killerVehicles, k)
				}
			}
		} else {
			filtered := []string{}
			for _, v := range killerVehicles {
				if vehicleEconomyCatalog.Vehicles[v].Country == val {
					filtered = append(filtered, v)
				}
			}
			killerVehicles = filtered
		}
	}
	// nil means no vehicle filter, empty means a filter that matches no vehicle
	if killerVehicles != nil && len(killerVehicles) == 0 {
		kq.QueryWithArbitrary("killer_vehicle", "false")
	} else if killerVehicles != nil {
		for i := range killerVehicles {
			killerVehicles[i] = "tankmodels/" + killerVehicles[i]
		}
		kq.QueryWithKillerVehicles(killerVehicles)
	}
	victimVehicles := vehicleEconomyCatalog.GetAllInRange(urlValueInt(q, "victimBattleRatingMin"), urlValueInt(q, "victimBattleRatingMax"))
	if val := q.Get("victimVehicleClass"); val != "" {
		if victimVehicles == nil {
			victimVehicles = []string{}
			for k, v := range vehicleEconomyCatalog.Vehicles {
				if v.UnitClass == val {
					victimVehicles = append(victimVehicles, k)
				}
			}
		} else {
			filtered := []string{}
			for _, v := range victimVehicles {
				if vehicleEconomyCatalog.Vehicles[v].UnitClass == val {
					filtered = append(filtered, v)
				}
			}
			victimVehicles = filtered
		}
	}
	if val := q.Get("victimVehicleCountry"); val != "" {
		if victimVehicles == nil {
			victimVehicles = []string{}
			for k, v := range vehicleEconomyCatalog.Vehicles {
				if v.Country == val {
					victimVehicles = append(victimVehicles, k)
				}
			}
		} else {
			filtered := []string{}
			for _, v := range victimVehicles {
				if vehicleEconomyCatalog.Vehicles[v].Country == val {
					filtered = append(filtered, v)
				}
			}
			victimVehicles = filtered
		}
	}
	// nil means no vehicle filter, empty means a filter that matches no vehicle
	if victimVehicles != nil && len(victimVehicles) == 0 {
		kq.QueryWithArbitrary("victim_vehicle", "false")
	} else if victimVehicles != nil {
		for i := range victimVehicles {
			victimVehicles[i] = "tankmodels/" + victimVehicles[i]
		}
		kq.QueryWithVictimVehicles(victimVehicles)
	}
	var sessionTimeMin time.Time
	if val := urlValueInt(q, "sessionTimeMin"); val != nil {
		sessionTimeMin = time.Unix(int64(*val), 0)
	}
	if val := urlValueInt(q, "sessionAgeDays"); val != nil && *val > 0 {
		if from := time.Now().AddDate(0, 0, -*val); from.After(sessionTimeMin) {
			sessionTimeMin = from
		}
	}
	if !sessionTimeMin.IsZero() {
		kq.QueryWithSessionTimeMin(sessionTimeMin)
	}
	if val := urlValueInt(q, "sessionTimeMax"); val != nil {
		kq.QueryWithSessionTimeMax(time.Unix(int64(*val), 0))
	}
	if x := urlValueInt(q, "x"); x != nil {
		if z := urlValueInt(q, "z"); z != nil {
			if r := urlValueInt(q, "r"); r != nil {
				kq.QueryWithAreaCircle(float64(*x), float64(*z), float64(*r))
			}
		}
	}
	return kq
}
