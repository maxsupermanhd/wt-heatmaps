package killstorage

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/davecgh/go-spew/spew"
)

type QueryCondition struct {
	Cond      string
	Args      []any
	Arbitrary any
}

type QueryConditions map[string]*QueryCondition

func (q QueryConditions) Clone() QueryConditions {
	return maps.Clone(q)
}

func (q QueryConditions) Has(k string) bool {
	_, ok := q[k]
	return ok
}

func (q QueryConditions) HasAll(k ...string) bool {
	for _, k2 := range k {
		_, have := q[k2]
		if !have {
			return false
		}
	}
	return true
}

func (q QueryConditions) HasAny(k ...string) bool {
	for _, k2 := range k {
		_, have := q[k2]
		if have {
			return true
		}
	}
	return false
}

func (q QueryConditions) QueryWithLevel(level string) {
	q["level"] = &QueryCondition{
		Cond: "level = ?",
		Args: []any{level},
	}
}

func (q QueryConditions) QueryWithMission(mission string) {
	q["mission"] = &QueryCondition{
		Cond: "mission = ?",
		Args: []any{mission},
	}
}

func (q QueryConditions) QueryWithKillerVehicles(vehicles []string) {
	q["killer_vehicle"] = &QueryCondition{
		Cond: "killer_vehicle in ?",
		Args: []any{vehicles},
	}
}

func (q QueryConditions) QueryWithVictimVehicles(vehicles []string) {
	q["victim_vehicle"] = &QueryCondition{
		Cond: "victim_vehicle in ?",
		Args: []any{vehicles},
	}
}

func (q QueryConditions) QueryWithSessionTimeMin(tsFrom time.Time) {
	q["session_time_min"] = &QueryCondition{
		Cond: "session_time >= ?",
		Args: []any{tsFrom},
	}
}

func (q QueryConditions) QueryWithSessionTimeMax(tsTo time.Time) {
	q["session_time_max"] = &QueryCondition{
		Cond: "session_time < ?",
		Args: []any{tsTo},
	}
}

func (q QueryConditions) QueryWithTeam(team int) {
	q["team"] = &QueryCondition{
		Cond:      "",
		Args:      []any{},
		Arbitrary: team,
	}
}

func (q QueryConditions) QueryWithKillerTeam(team int) {
	q["killer_team"] = &QueryCondition{
		Cond: "killer_team = ?",
		Args: []any{team},
	}
}

func (q QueryConditions) QueryWithVictimTeam(team int) {
	q["victim_team"] = &QueryCondition{
		Cond: "victim_team = ?",
		Args: []any{team},
	}
}

func (q QueryConditions) QueryWithKillTimeMin(killTimeMin time.Duration) {
	q["kill_time_min"] = &QueryCondition{
		Cond: "kill_time >= ?",
		Args: []any{int(killTimeMin.Milliseconds())},
	}
}

func (q QueryConditions) QueryWithKillTimeMax(killTimeMax time.Duration) {
	q["kill_time_max"] = &QueryCondition{
		Cond: "kill_time <= ?",
		Args: []any{int(killTimeMax.Milliseconds())},
	}
}

func (q QueryConditions) QueryWithAreaRectangle(x0, z0, x1, z1 float64) {
	q["areaRectangle"] = &QueryCondition{
		Cond: "",
		Args: []any{min(x0, x1), max(x0, x1), min(z0, z1), max(z0, z1)},
	}
}

func (q QueryConditions) QueryWithAreaCircle(x, z, r float64) {
	q["areaCircle"] = &QueryCondition{
		Cond: "",
		Args: []any{x, z, r},
	}
}

func (q QueryConditions) QueryWithDirectWeapon() {
	q["weaponNotEmpty"] = &QueryCondition{
		Cond: "weapon <> ''",
		Args: []any{},
	}
	q["weaponNotArty"] = &QueryCondition{
		Cond: "weapon <> 'artillery'",
		Args: []any{},
	}
}

func (q QueryConditions) QueryWithArbitrary(name, cond string, args ...any) {
	q[name] = &QueryCondition{
		Cond: cond,
		Args: args,
	}
}

func (q QueryConditions) WhereCase(only ...string) string {
	if len(q) == 0 {
		return ""
	}
	t := []string{}
	if len(only) == 0 {
		for _, k := range slices.Sorted(maps.Keys(q)) {
			c := q[k]
			if c.Cond == "" {
				continue
			}
			t = append(t, c.Cond)
		}
	} else {
		for _, k := range only {
			c, ok := q[k]
			if !ok {
				continue
			}
			if c.Cond == "" {
				continue
			}
			t = append(t, c.Cond)
		}
	}
	return "WHERE " + strings.Join(t, " AND ")
}

func (q QueryConditions) Args(only ...string) []any {
	if len(q) == 0 {
		return []any{}
	}
	ret := []any{}
	if len(only) == 0 {
		for _, k := range slices.Sorted(maps.Keys(q)) {
			c := q[k]
			if c.Cond == "" {
				continue
			}
			ret = append(ret, c.Args...)
		}
	} else {
		for _, k := range only {
			c, ok := q[k]
			if !ok {
				continue
			}
			if c.Cond == "" {
				continue
			}
			ret = append(ret, c.Args...)
		}
	}
	return ret
}

func (q QueryConditions) Dump() string {
	return q.WhereCase() + " " + spew.Sdump(q)
}

func (q QueryConditions) SeparatedConds() (qKillerCond, qVictimCond string) {
	if condTeam := q["team"]; condTeam != nil {
		qKillerCond += ` and killer_team = ` + strconv.Itoa(condTeam.Arbitrary.(int)) + ` `
		qVictimCond += ` and victim_team = ` + strconv.Itoa(condTeam.Arbitrary.(int)) + ` `
	}
	if condArea := q["areaRectangle"]; condArea != nil {
		qKillerCond += fmt.Sprintf(` and round(killer_posx)::int between %v and %v and round(killer_posz)::int between %v and %v `,
			condArea.Args[0], condArea.Args[1], condArea.Args[2], condArea.Args[3])
		qVictimCond += fmt.Sprintf(` and round(victim_posx)::int between %v and %v and round(victim_posz)::int between %v and %v `,
			condArea.Args[0], condArea.Args[1], condArea.Args[2], condArea.Args[3])
	}
	if condArea := q["areaCircle"]; condArea != nil {
		qKillerCond += fmt.Sprintf(` and ST_Distance(ST_Point(%v, %v), ST_Point(killer_posx, killer_posz)) <= %v`,
			condArea.Args[0], condArea.Args[1], condArea.Args[2])
		qVictimCond += fmt.Sprintf(` and ST_Distance(ST_Point(%v, %v), ST_Point(victim_posx, victim_posz)) <= %v`,
			condArea.Args[0], condArea.Args[1], condArea.Args[2])
	}
	return
}

type KillTally struct {
	X, Z   int32
	Kills  uint32
	Deaths uint32
}

func (s *KillsStorage) GetKillCountsByCoord(ctx context.Context, conds QueryConditions) ([]KillTally, error) {
	if conds == nil {
		return nil, errors.ErrUnsupported
	}
	if !conds.HasAny("level", "mission") {
		return nil, errors.New("specify either level or mission")
	}
	qKillerCond, qVictimCond := conds.SeparatedConds()
	q := `
with unpacked as (
	select round(killer_posx)::int as px, round(killer_posz)::int as pz, 1 as iskill, 0 as isdeath
	from kills
	` + conds.WhereCase() + qKillerCond + `
	union all
	select round(victim_posx)::int as px, round(victim_posz)::int as pz, 0 as iskill, 1 as isdeath
	from kills
	` + conds.WhereCase() + qVictimCond + `
)
select px, pz, sum(iskill) as kills, sum(isdeath) as deaths
from unpacked
group by px, pz
order by px, pz`
	argsOnce := conds.Args()
	args := append(argsOnce, argsOnce...)
	// log.Info().Msg(q + "\n\n" + spew.Sdump(args))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return CollectRows(rows, func(row CollectableRow) (ret KillTally, err error) {
		err = row.Scan(&ret.X, &ret.Z, &ret.Kills, &ret.Deaths)
		return
	})
}

type VehicleAreaStat struct {
	Vehicle string
	Kills   int
	Deaths  int
}

// AreaTotals counts all vehicles in the area, not only the listed ones
type AreaTotals struct {
	Vehicles, Kills, Deaths int
}

func (s *KillsStorage) GetVehicleStatsByArea(ctx context.Context, conds QueryConditions, limit int) (stats []VehicleAreaStat, totals AreaTotals, err error) {
	if conds == nil {
		return nil, totals, errors.ErrUnsupported
	}
	if !conds.HasAny("level", "mission") {
		return nil, totals, errors.New("specify either level or mission")
	}
	qKillerCond, qVictimCond := conds.SeparatedConds()
	q := `
with unpacked as (
	select killer_vehicle as vehicle, count(*) as kills, 0 as deaths
	from kills
	` + conds.WhereCase() + qKillerCond + `
	group by vehicle
	union all
	select victim_vehicle as vehicle, 0 as kills, count(*) as deaths
	from kills
	` + conds.WhereCase() + qVictimCond + `
	group by vehicle
)
select vehicle, sum(kills), sum(deaths), count(*) over (), sum(sum(kills)) over (), sum(sum(deaths)) over ()
from unpacked
group by vehicle
order by sum(kills) + sum(deaths) desc`
	if limit > 0 {
		q += ` LIMIT ` + strconv.Itoa(limit) + `;`
	}
	argsOnce := conds.Args()
	args := append(argsOnce, argsOnce...)
	// log.Info().Msg(q + "\n\n" + spew.Sdump(args))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, totals, err
	}
	stats, err = CollectRows(rows, func(row CollectableRow) (ret VehicleAreaStat, err error) {
		err = row.Scan(&ret.Vehicle, &ret.Kills, &ret.Deaths, &totals.Vehicles, &totals.Kills, &totals.Deaths)
		return
	})
	return stats, totals, err
}

// AreaKill is a kill with one end in the area and the other end outside of it.
// The positions are whole meters from the corner of the map with the lowest
// coordinates.
type AreaKill struct {
	Inside, Outside [2]int16
	// Won is true when the killer is inside
	Won bool
}

// AreaDirections counts events by the direction to the enemy. Index 0 is
// centered on north, and the index grows clockwise.
type AreaDirections struct {
	Kills, Deaths [180]float64
}

// GetAreaKills gives the kills between the area and the rest of the map, and the
// directions of all kills and deaths in the area. One query gives both, because
// the scan of the kills is the slow part.
func (s *KillsStorage) GetAreaKills(ctx context.Context, conds QueryConditions, mapX0, mapZ0, mapX1, mapZ1 float64) ([]AreaKill, *AreaDirections, error) {
	if conds == nil {
		return nil, nil, errors.ErrUnsupported
	}
	if !conds.HasAny("level", "mission") {
		return nil, nil, errors.New("specify either level or mission")
	}
	if !conds.Has("areaRectangle") {
		return nil, nil, errors.New("no rectangle area specified")
	}
	qKillerCond, qVictimCond := conds.SeparatedConds()
	qKillerIn, qVictimIn := QueryConditions{"areaRectangle": conds["areaRectangle"]}.SeparatedConds()
	// the database driver makes an allocation for each row, so all the kills come
	// in one text. Each kill is one integer, 4 times 15 bits and the won bit.
	q := `
with hits as materialized (
	select killer_posx, killer_posz, victim_posx, victim_posz,
		(true` + qKillerCond + `) as iskill, (true` + qVictimCond + `) as isdeath,
		(true` + qKillerCond + `) and not (true` + qVictimIn + `) as won,
		(true` + qVictimCond + `) and not (true` + qKillerIn + `) as lost,
		round(degrees(ST_Azimuth(ST_Point(killer_posx, killer_posz), ST_Point(victim_posx, victim_posz))) / 2)::int % 180 as direction
	from kills
	` + conds.WhereCase() + ` and ((true` + qKillerCond + `) or (true` + qVictimCond + `))
), pixels as (
	select won, floor(round(killer_posx) - $X)::bigint as kx, floor(round(killer_posz) - $Z)::bigint as kz,
		floor(round(victim_posx) - $X)::bigint as vx, floor(round(victim_posz) - $Z)::bigint as vz
	from hits
	where won or lost
)
select direction, null, count(*) filter (iskill), count(*) filter (isdeath)
from hits
where direction is not null
group by direction
union all
select null, string_agg((kx << 46) + (kz << 31) + (vx << 16) + (vz << 1) + won::bigint, ' '), count(*), 0
from pixels
where least(kx, kz, vx, vz) >= 0 and greatest(kx, vx) < $W and greatest(kz, vz) < $H`
	const maxSize = 1 << 15
	q = strings.NewReplacer(
		"$X", fmt.Sprint(mapX0), "$Z", fmt.Sprint(mapZ0),
		"$W", fmt.Sprint(min(mapX1-mapX0, maxSize)), "$H", fmt.Sprint(min(mapZ1-mapZ0, maxSize)),
	).Replace(q)
	rows, err := s.db.QueryContext(ctx, q, conds.Args()...)
	if err != nil {
		return nil, nil, fmt.Errorf("query area kills: %w", err)
	}
	areaKills, directions := []AreaKill{}, &AreaDirections{}
	var direction sql.NullInt32
	var packed sql.NullString
	var kills, deaths int
	err = ForEachRow(rows, []any{&direction, &packed, &kills, &deaths}, func() error {
		if direction.Valid {
			directions.Kills[direction.Int32] = float64(kills)
			// the killer is on the other side of the victim
			directions.Deaths[(direction.Int32+90)%180] = float64(deaths)
			return nil
		}
		if !packed.Valid {
			return nil
		}
		areaKills = make([]AreaKill, 0, kills)
		for text := range strings.SplitSeq(packed.String, " ") {
			kill, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return fmt.Errorf("parse kill: %w", err)
			}
			killer := [2]int16{int16(kill >> 46), int16(kill >> 31 & (maxSize - 1))}
			victim := [2]int16{int16(kill >> 16 & (maxSize - 1)), int16(kill >> 1 & (maxSize - 1))}
			if kill&1 == 1 {
				areaKills = append(areaKills, AreaKill{Inside: killer, Outside: victim, Won: true})
			} else {
				areaKills = append(areaKills, AreaKill{Inside: victim, Outside: killer})
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, fmt.Errorf("read area kills: %w", err)
	}
	return areaKills, directions, nil
}

type PosStat struct {
	Tally struct {
		Kills, Deaths int
	}
	Angles struct {
		ToKills, DeathsFrom AngleCountTallySlice
	}
}

type AngleCountTally struct {
	Angle uint16
	Count uint64
}

type AngleCountTallySlice []AngleCountTally

func (a AngleCountTallySlice) MarshalJSON() ([]byte, error) {
	ret := &bytes.Buffer{}
	ret.WriteString("\"Angle,Count;")
	for _, v := range a {
		fmt.Fprintf(ret, "%d,%d;", v.Angle, v.Count)
	}
	ret.WriteString("\"")
	return ret.Bytes(), nil
}

func (s *KillsStorage) GetPosStat(ctx context.Context, conds QueryConditions) (*PosStat, error) {
	if conds == nil {
		return nil, errors.ErrUnsupported
	}
	if !conds.HasAny("level", "mission") {
		return nil, errors.New("specify either level or mission")
	}
	if !conds.HasAny("areaCircle") {
		return nil, errors.New("no circle area specified")
	}
	areaHeat, err := s.GetKillCountsByCoord(ctx, conds)
	if err != nil {
		return nil, err
	}

	areaKills, areaDeaths := 0, 0
	for _, v := range areaHeat {
		areaKills += int(v.Kills)
		areaDeaths += int(v.Deaths)
	}
	ret := &PosStat{
		Tally: struct {
			Kills, Deaths int
		}{
			Kills:  areaKills,
			Deaths: areaDeaths,
		},
		Angles: struct {
			ToKills, DeathsFrom AngleCountTallySlice
		}{},
	}

	qKillerCond, qVictimCond := conds.SeparatedConds()
	q := `
select round(degrees(
		ST_Azimuth(
		ST_Point(round(killer_posx), round(killer_posz)),
		ST_Point(round(victim_posx), round(victim_posz)))
	)) as angle, count(*)
from kills
` + conds.WhereCase() + qKillerCond + `
group by 1
having angle is not null
order by 2 desc`
	args := conds.Args()
	// log.Info().Msg(q + "\n\n" + spew.Sdump(args))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	ret.Angles.ToKills, err = CollectRows(rows, func(row CollectableRow) (ret AngleCountTally, err error) {
		err = row.Scan(&ret.Angle, &ret.Count)
		return
	})
	if err != nil {
		return nil, err
	}

	q = `
select round(degrees(
		ST_Azimuth(
		ST_Point(round(victim_posx), round(victim_posz)),
		ST_Point(round(killer_posx), round(killer_posz)))
	)) as angle, count(*)
from kills
` + conds.WhereCase() + qVictimCond + `
group by 1
having angle is not null
order by 2 desc`
	// log.Info().Msg(q + "\n\n" + spew.Sdump(args))
	rows, err = s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	ret.Angles.DeathsFrom, err = CollectRows(rows, func(row CollectableRow) (ret AngleCountTally, err error) {
		err = row.Scan(&ret.Angle, &ret.Count)
		return
	})
	if err != nil {
		return nil, err
	}
	return ret, nil
}
