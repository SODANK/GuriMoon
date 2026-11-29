package contentpkg

import (
	"fmt"
	"sort"
	"strconv"
)

// A package is self-contained: every mission and spawner rule points at a dungeon of the same
// package by key, install writes the dungeons first and rewrites those keys to the new dungeon
// IDs. DungeonLinks shows that wiring for the export preview and Check package; missionChecks
// lists missions that install but cannot run.

// DungeonLink is one dungeon of a package with the missions and spawner rules that use it.
type DungeonLink struct {
	Key      string
	Name     string
	Rooms    int
	Missions []MissionLink
	Spawners []SpawnerLink
}

// MissionLink is a mission template and the room of its dungeon it starts in.
type MissionLink struct {
	Key  string
	Name string
	Room int // 1-based dungeonRoomIdx
}

// SpawnerLink is a spawner rule summarised for the preview.
type SpawnerLink struct {
	Key       string
	Name      string
	Sites     int64  // live sites it keeps (targetActive)
	PerSystem int64  // maxPerSystem
	Where     string // "anywhere" or "N region(s)"
	Security  string // "-1.0 to 1.0"
	Placement string
	Enabled   bool
}

// Links is the dungeon wiring of a package.
type Links struct {
	Dungeons []DungeonLink
	// NoDungeon lists the missions that use no dungeon of the package.
	NoDungeon []MissionLink
}

// DungeonLinks maps every dungeon of the package to the missions and spawner rules using it.
func (p *Package) DungeonLinks() Links {
	var out Links
	idx := map[string]int{}
	for _, d := range p.Dungeons {
		idx[d.Dungeon.Key()] = len(out.Dungeons)
		out.Dungeons = append(out.Dungeons, DungeonLink{
			Key: d.Dungeon.Key(), Name: asString(d.Dungeon["dungeonVName"]), Rooms: len(d.Rooms),
		})
	}
	for _, m := range p.Missions {
		ml := MissionLink{Key: m.Key(), Name: asString(m["missionName"]), Room: missionRoom(m)}
		if i, ok := idx[refKey(m["dungeonVID"])]; ok {
			out.Dungeons[i].Missions = append(out.Dungeons[i].Missions, ml)
		} else {
			out.NoDungeon = append(out.NoDungeon, ml)
		}
	}
	for _, s := range p.Spawners {
		i, ok := idx[refKey(s["dungeonVID"])]
		if !ok {
			continue // validation rejects a spawner without a package dungeon
		}
		out.Dungeons[i].Spawners = append(out.Dungeons[i].Spawners, spawnerLink(s))
	}
	return out
}

// SpawnerCount is how many spawner rules the links hold.
func (l Links) SpawnerCount() int {
	n := 0
	for _, d := range l.Dungeons {
		n += len(d.Spawners)
	}
	return n
}

// MissionCount is how many missions use a dungeon of the package.
func (l Links) MissionCount() int {
	n := 0
	for _, d := range l.Dungeons {
		n += len(d.Missions)
	}
	return n
}

func missionRoom(m Row) int {
	if v, ok := m["dungeonRoomIdx"]; ok && v != nil && intOf(v) >= 1 {
		return int(intOf(v))
	}
	return 1 // the column default, and what the server uses for 0 or NULL
}

// spawnerLink summarises a spawner row, reading an absent column as its table default.
func spawnerLink(s Row) SpawnerLink {
	num := func(col string, def int64) int64 {
		if v, ok := s[col]; ok && v != nil {
			return intOf(v)
		}
		return def
	}
	flt := func(col string, def float64) float64 {
		if v, ok := s[col]; ok && v != nil {
			return floatOf(v)
		}
		return def
	}
	sl := SpawnerLink{
		Key: s.Key(), Name: asString(s["name"]),
		Sites: num("targetActive", 1), PerSystem: num("maxPerSystem", 1),
		Where:     "anywhere",
		Security:  fmt.Sprintf("%.1f to %.1f", flt("secMin", -1), flt("secMax", 1)),
		Placement: asString(s["placement"]),
		Enabled:   num("enabled", 1) != 0,
	}
	if n := len(splitIDs(asString(s["regionIDs"]))); n > 0 {
		sl.Where = strconv.Itoa(n) + " region(s)"
	}
	if sl.Placement == "" {
		sl.Placement = "planet"
	}
	return sl
}

// missionChecks lists missions the package installs that agents cannot run: a kill mission with
// no dungeon (agents skip it), a dungeon without rooms, and a killTarget mission whose target type
// no object of its dungeon places. They are warnings; the rows still install.
func missionChecks(p *Package) []string {
	dungeons := map[string]*Dungeon{}
	for i := range p.Dungeons {
		dungeons[p.Dungeons[i].Dungeon.Key()] = &p.Dungeons[i]
	}
	var out []string
	for _, m := range p.Missions {
		name := fmt.Sprintf("mission %q (%s)", asString(m["missionName"]), m.Key())
		kind := asString(m["missionType"])
		if kind == "" {
			kind = "kill" // the column default
		}
		d := dungeons[refKey(m["dungeonVID"])]
		if d == nil {
			if kind == "kill" {
				out = append(out, name+" is a kill mission with no dungeon; agents never offer it until one is set on the Missions page")
			}
			continue
		}
		dname := asString(d.Dungeon["dungeonVName"])
		if len(d.Rooms) == 0 {
			out = append(out, fmt.Sprintf("%s uses dungeon %q, which has no rooms; agents never offer it", name, dname))
			continue
		}
		if kind == "kill" && asString(m["completionType"]) == "killTarget" && m["targetTypeID"] != nil {
			target := asString(m["targetTypeID"])
			placed := false
			for _, o := range d.Objects {
				if asString(o["typeID"]) == target {
					placed = true
					break
				}
			}
			if !placed {
				out = append(out, fmt.Sprintf("%s must kill type %s, which no object of dungeon %q places; it cannot be completed",
					name, target, dname))
			}
		}
	}
	sort.Strings(out)
	return out
}
