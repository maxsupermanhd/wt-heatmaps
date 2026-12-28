attach 'host=127.0.0.1 dbname=thunder user=thunder password=warthunder_analytics_or_something' as pgdb (type postgres, schema 'public', read_only);

.timer on

create table kills as select
	session,
	session_time,
	kill_time,
	ln.name as level,
	mn.name as mission,
	killer_id,
	killer_team,
	kvn.name as killer_vehicle,
	killer_posx,
	killer_posz,
	vn.name as weapon,
	victim_id,
	victim_team,
	vvn.name as victim_vehicle,
	victim_posx,
	victim_posz
from pgdb.kills as k
left join pgdb.level_names as ln on k.level = ln.id
left join pgdb.mission_names as mn on k.mission = mn.id
left join pgdb.weapon_names as vn on k.weapon = vn.id
left join pgdb.vehicle_names as kvn on k.killer_vehicle = kvn.id
left join pgdb.vehicle_names as vvn on k.victim_vehicle = vvn.id;

alter table kills alter column session set not null;
alter table kills alter column session_time set not null;
alter table kills alter column kill_time set not null;
alter table kills alter column level set not null;
alter table kills alter column mission set not null;
alter table kills alter column killer_id set not null;
alter table kills alter column killer_team set not null;
alter table kills alter column killer_vehicle set not null;
alter table kills alter column killer_posx set not null;
alter table kills alter column killer_posz set not null;
alter table kills alter column weapon set not null;
alter table kills alter column victim_id set not null;
alter table kills alter column victim_team set not null;
alter table kills alter column victim_vehicle set not null;
alter table kills alter column victim_posx set not null;
alter table kills alter column victim_posz set not null;

select
	vn.name, sum(p.seen) as s
from kills k
cross join lateral (
	values
		(k.killer_vehicle, 1),
		(k.victim_vehicle, 1)
) as p(vehicle, seen)
left join vehicle_names as vn on vn.id = p.vehicle
group by vn.name
order by s desc


.mode duckbox
.maxrows -1
create temp table r as
with m as (
  select unnest(map_values(content::json::map(varchar, struct(
    "ID" varchar, "Name" varchar, "Country" varchar, "Class" varchar,
    "Role" varchar, "Rank" int, "Premium" bool, "Event" bool)))) e
  from read_text('vehicles.json')
), k as (
  select session, killer_team t, count(*) c from kills
  where killer_team > 0 and victim_team > 0 and killer_team <> victim_team
  group by all
), p as (
  select distinct session, killer_team t, killer_vehicle v from kills where killer_team > 0
  union
  select session, victim_team, victim_vehicle from kills where victim_team > 0
), s as (select session, sum(c) total from k group by 1)
select v, e.Name, e.Country, round(e.Rank / 3 + 1, 1) br, e.Premium, e.Event,
  count(*) n, avg(coalesce(c, 0) / total) - .5 bias
from p join s using (session) left join k using (session, t)
left join m on 'tankmodels/' || e.ID = v
group by all having n >= 1000
order by bias desc;
copy r to 'bias-kills.csv' (header);
.output bias-kills.txt
select * from r order by bias desc;
.output


.mode duckbox
.maxrows -1
create temp table r as
with m as (
  select unnest(map_values(content::json::map(varchar, struct(
    "ID" varchar, "Name" varchar, "Country" varchar, "Class" varchar,
    "Role" varchar, "Rank" int, "Premium" bool, "Event" bool)))) e
  from read_text('vehicles.json')
), k as (
  select session, killer_team t, count(*) c from kills
  where killer_team > 0 and victim_team > 0 and killer_team <> victim_team
  group by all
), p as (
  select distinct session, killer_team t, killer_vehicle v from kills where killer_team > 0
  union
  select session, victim_team, victim_vehicle from kills where victim_team > 0
), s as (select session, sum(c) total from k group by 1),
w as (
  select v, coalesce(c, 0) / total sh
  from p join s using (session) left join k using (session, t)
)
select v, e.Name, e.Country, round(e.Rank / 3 + 1, 1) br, e.Premium, e.Event,
  count(*) n,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5), 2) winrate_pct,
  round(avg(abs(2 * sh - 1)), 3) confidence
from w left join m on 'tankmodels/' || e.ID = v
group by all having n >= 1000
order by winrate_pct desc;
copy r to 'bias-winrate.csv' (header);
.output bias-winrate.txt
select * from r order by winrate_pct desc;
.output

.mode duckbox
.maxrows -1
create temp table r as
with m as (
  select unnest(map_values(content::json::map(varchar, struct(
    "ID" varchar, "Name" varchar, "Country" varchar, "Class" varchar,
    "Role" varchar, "Rank" int, "Premium" bool, "Event" bool)))) e
  from read_text('vehicles.json')
), k as (
  select session, killer_team t, count(*) c from kills
  where killer_team > 0 and victim_team > 0 and killer_team <> victim_team
  group by all
), p as (
  select session, killer_team t, killer_vehicle v, killer_id id from kills where killer_team > 0
  union
  select session, victim_team, victim_vehicle, victim_id from kills where victim_team > 0
), d as (
  select session, t, v, least(count(*), 6) b from p group by all
), s as (select session, sum(c) total from k group by 1),
w as (
  select v, b, coalesce(c, 0) / total sh
  from d join s using (session) left join k using (session, t)
)
select v, e.Name, e.Country, round(e.Rank / 3 + 1, 1) br, e.Premium, e.Event,
  count(*) n,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5), 2) winrate_pct,
  round(avg(abs(2 * sh - 1)), 3) confidence,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 1), 2) wr_1,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 2), 2) wr_2,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 3), 2) wr_3,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 4), 2) wr_4,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 5), 2) wr_5,
  round(100 * avg((sh > .5)::int) filter (where sh <> .5 and b = 6), 2) wr_6plus,
  count(*) filter (where b = 1) n_1,
  count(*) filter (where b = 2) n_2,
  count(*) filter (where b = 3) n_3,
  count(*) filter (where b = 4) n_4,
  count(*) filter (where b = 5) n_5,
  count(*) filter (where b = 6) n_6plus
from w left join m on 'tankmodels/' || e.ID = v
group by all having n >= 1000
order by winrate_pct desc;
copy r to 'bias-winrate-bynum.csv' (header);
.output bias-winrate-bynum.txt
select * from r order by winrate_pct desc;
.output
