package contentpkg

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Selection names the top-level rows to export. Everything they depend on is added.
type Selection struct {
	Dungeons []int64
	Missions []int64
	Spawners []int64
	Offers   []int64
	Prefabs  []int64
	// DungeonSpawners also exports every spawner rule (dunSpawners) that places one of Dungeons.
	// Only the picked dungeons bring their rules; a dungeon added because a mission or spawner
	// uses it brings none.
	DungeonSpawners bool
}

// Empty reports whether nothing is selected.
func (s Selection) Empty() bool {
	return len(s.Dungeons) == 0 && len(s.Missions) == 0 && len(s.Spawners) == 0 &&
		len(s.Offers) == 0 && len(s.Prefabs) == 0
}

// ExportOptions are the manifest fields of a new package. A UUID of an installed package keeps
// that package's identity and row keys, so the file installs as an upgrade.
type ExportOptions struct {
	UUID        string
	Name        string
	Version     string
	Author      string
	Description string
	Readme      string
}

type exporter struct {
	ctx      context.Context
	q        queryer
	keys     map[*tableSpec]map[int64]string // table -> row ID -> key
	used     map[string]bool
	reverse  map[string]map[int64]string // registry: table name -> row ID -> key
	custom   map[int64]bool              // custom typeIDs carried in the package
	unknown  map[string]bool             // table.column already warned about
	missing  map[string]bool             // "prefix id" of referenced rows that no longer exist
	warnings []string
}

// Export reads the selected rows and their dependencies into a Package. The returned warnings
// list references that could not be followed (a mission whose dungeon was deleted, for example).
func Export(ctx context.Context, db *sql.DB, sel Selection, opt ExportOptions) (*Package, []string, error) {
	if sel.Empty() {
		return nil, nil, fmt.Errorf("nothing selected")
	}
	if opt.UUID != "" && !validUUID(opt.UUID) {
		return nil, nil, fmt.Errorf("invalid package uuid %q", opt.UUID)
	}
	e := &exporter{
		ctx: ctx, q: db,
		keys:    map[*tableSpec]map[int64]string{},
		used:    map[string]bool{},
		reverse: map[string]map[int64]string{},
		custom:  map[int64]bool{},
		unknown: map[string]bool{},
		missing: map[string]bool{},
	}
	if opt.UUID != "" {
		if err := e.loadReverse(opt.UUID); err != nil {
			return nil, nil, err
		}
	}

	// Missions, following each nextMissionID chain.
	var missions []Row
	dungeonIDs := []int64{}
	dungeonSeen := map[int64]bool{}
	dungeonUsers := map[int64][]string{} // dungeon -> the missions and spawners that use it
	addDungeon := func(v any, user string) {
		id, ok := asInt(v)
		if !ok || id <= 0 {
			return
		}
		if user != "" {
			dungeonUsers[id] = append(dungeonUsers[id], user)
		}
		if !dungeonSeen[id] {
			dungeonSeen[id] = true
			dungeonIDs = append(dungeonIDs, id)
		}
	}
	for _, id := range sel.Dungeons {
		addDungeon(id, "")
	}
	explicit := map[int64]bool{}
	for _, id := range sel.Missions {
		explicit[id] = true
	}
	missionSeen := map[int64]bool{}
	queue := append([]int64(nil), sel.Missions...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if missionSeen[id] {
			continue
		}
		missionSeen[id] = true
		rows, err := readRows(ctx, db, tMission, "templateID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			if explicit[id] {
				return nil, nil, fmt.Errorf("mission template %d not found", id)
			}
			e.warn("a mission chain points at template %d, which no longer exists; the link is dropped", id)
			continue
		}
		missions = append(missions, rows[0])
		addDungeon(rows[0]["dungeonVID"], fmt.Sprintf("mission %q (template %d)", asString(rows[0]["missionName"]), id))
		if next, ok := asInt(rows[0]["nextMissionID"]); ok && next > 0 {
			queue = append(queue, next)
		}
	}

	// Every kind is kept in source ID order, so install hands out new IDs in the same order.
	byID := func(rows []Row, col string) {
		sort.SliceStable(rows, func(i, j int) bool { return intOf(rows[i][col]) < intOf(rows[j][col]) })
	}
	byID(missions, "templateID")

	// Spawners: the picked ones, then the rules of the picked dungeons.
	var spawners []Row
	spawnerSeen := map[int64]bool{}
	for _, id := range sortedUnique(sel.Spawners) {
		rows, err := readRows(ctx, db, tSpawner, "spawnerID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			return nil, nil, fmt.Errorf("spawner %d not found", id)
		}
		spawners = append(spawners, rows[0])
		spawnerSeen[id] = true
		addDungeon(rows[0]["dungeonVID"], fmt.Sprintf("spawner %q (%d)", asString(rows[0]["name"]), id))
	}
	if sel.DungeonSpawners && len(sel.Dungeons) > 0 && tableExists(ctx, db, tSpawner.name) {
		rows, err := readRows(ctx, db, tSpawner,
			"dungeonVID IN ("+idList(sortedUnique(sel.Dungeons))+") ORDER BY spawnerID")
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			if id := intOf(r["spawnerID"]); !spawnerSeen[id] {
				spawnerSeen[id] = true
				spawners = append(spawners, r)
			}
		}
	}
	byID(spawners, "spawnerID")

	// Offers with their reward and cost lines.
	type rawOffer struct {
		offer Row
		items []Row
	}
	var offers []rawOffer
	for _, id := range sortedUnique(sel.Offers) {
		rows, err := readRows(ctx, db, tOffer, "offerID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			return nil, nil, fmt.Errorf("offer %d not found", id)
		}
		o := rawOffer{offer: rows[0]}
		if o.items, err = readRows(ctx, db, tOfferItem, "offerID = ? ORDER BY entryID", id); err != nil {
			return nil, nil, err
		}
		offers = append(offers, o)
	}

	// Prefabs, their stored ball list unpacked into rows.
	type rawPrefab struct {
		prefab      Row
		balls, loot []Row
	}
	var prefabs []rawPrefab
	for _, id := range sortedUnique(sel.Prefabs) {
		rows, err := readRows(ctx, db, tPrefab, "prefabID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			return nil, nil, fmt.Errorf("prefab %d not found", id)
		}
		pf := rawPrefab{prefab: rows[0]}
		if pf.balls, pf.loot, err = parsePrefabData(asString(rows[0]["data"])); err != nil {
			return nil, nil, fmt.Errorf("prefab %d: %w", id, err)
		}
		prefabs = append(prefabs, pf)
	}

	// Dungeons with every room, ball, ball loot row and trigger.
	dungeonIDs = sortedUnique(dungeonIDs)
	type rawDungeon struct {
		dungeon                        Row
		rooms, objects, loot, triggers []Row
	}
	var dungeons []rawDungeon
	explicitDungeon := map[int64]bool{}
	for _, id := range sel.Dungeons {
		explicitDungeon[id] = true
	}
	for _, id := range dungeonIDs {
		rows, err := readRows(ctx, db, tDungeon, "dungeonVID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			if explicitDungeon[id] {
				return nil, nil, fmt.Errorf("dungeon %d not found", id)
			}
			e.missing[tDungeon.prefix+" "+strconv.FormatInt(id, 10)] = true
			e.warn("%s use dungeon %d, which no longer exists; they are exported without a dungeon",
				strings.Join(dungeonUsers[id], ", "), id)
			continue
		}
		d := rawDungeon{dungeon: rows[0]}
		if d.rooms, err = readRows(ctx, db, tRoom,
			"dungeonVID = ? ORDER BY COALESCE(roomOrder, roomID), roomID", id); err != nil {
			return nil, nil, err
		}
		roomIDs := rowIDs(d.rooms, "roomID")
		if len(roomIDs) > 0 {
			if d.objects, err = readRows(ctx, db, tObject,
				"roomID IN ("+idList(roomIDs)+") ORDER BY objectID"); err != nil {
				return nil, nil, err
			}
			if d.triggers, err = readRows(ctx, db, tTrigger,
				"roomID IN ("+idList(roomIDs)+") ORDER BY triggerID"); err != nil {
				return nil, nil, err
			}
		}
		if objIDs := rowIDs(d.objects, "objectID"); len(objIDs) > 0 {
			if d.loot, err = readRows(ctx, db, tObjLoot,
				"objectID IN ("+idList(objIDs)+") ORDER BY lootID"); err != nil {
				return nil, nil, err
			}
		}
		dungeons = append(dungeons, d)
	}

	// Custom NPC types used anywhere above, and custom types their loot drops.
	typeQueue := []int64{}
	collect := func(t *tableSpec, rows []Row) {
		for _, r := range rows {
			for _, col := range t.typeCols() {
				if id, ok := asInt(r[col]); ok && id >= CustomTypeFloor {
					typeQueue = append(typeQueue, id)
				}
			}
		}
	}
	for _, d := range dungeons {
		collect(tObject, d.objects)
		collect(tObjLoot, d.loot)
		collect(tTrigger, d.triggers)
	}
	collect(tMission, missions)
	for _, o := range offers {
		collect(tOfferItem, o.items)
	}
	for _, pf := range prefabs {
		collect(tBall, pf.balls)
		collect(tPrefabLoot, pf.loot)
	}

	type rawType struct {
		typ                        Row
		attrs, effects, loot, caps []Row
	}
	var types []rawType
	hasEffects := tableExists(ctx, db, tEffect.name)
	typeSeen := map[int64]bool{}
	for len(typeQueue) > 0 {
		id := typeQueue[0]
		typeQueue = typeQueue[1:]
		if typeSeen[id] {
			continue
		}
		typeSeen[id] = true
		rows, err := readRows(ctx, db, tType, "typeID = ?", id)
		if err != nil {
			return nil, nil, err
		}
		if len(rows) == 0 {
			e.warn("custom type %d is referenced but has no invTypes row; it is left as a plain typeID", id)
			continue
		}
		rt := rawType{typ: rows[0]}
		if rt.attrs, err = readRows(ctx, db, tAttr, "typeID = ? ORDER BY attributeID", id); err != nil {
			return nil, nil, err
		}
		if hasEffects {
			if rt.effects, err = readRows(ctx, db, tEffect, "typeID = ? ORDER BY effectID", id); err != nil {
				return nil, nil, err
			}
		}
		if tableExists(ctx, db, tNPCLoot.name) {
			if rt.loot, err = readRows(ctx, db, tNPCLoot, "npcTypeID = ? ORDER BY entryID", id); err != nil {
				return nil, nil, err
			}
			if rt.caps, err = readRows(ctx, db, tNPCCap, "npcTypeID = ? AND npcGroupID = 0", id); err != nil {
				return nil, nil, err
			}
		}
		collect(tNPCLoot, rt.loot)
		types = append(types, rt)
		e.custom[id] = true
	}
	sort.SliceStable(types, func(i, j int) bool { return intOf(types[i].typ["typeID"]) < intOf(types[j].typ["typeID"]) })

	// Keys for every keyed row, before any row is encoded.
	for _, t := range types {
		e.assign(tType, t.typ)
		for _, r := range t.loot {
			e.assign(tNPCLoot, r)
		}
	}
	for _, d := range dungeons {
		e.assign(tDungeon, d.dungeon)
		for _, r := range d.rooms {
			e.assign(tRoom, r)
		}
		for _, r := range d.objects {
			e.assign(tObject, r)
		}
		for _, r := range d.loot {
			e.assign(tObjLoot, r)
		}
		for _, r := range d.triggers {
			e.assign(tTrigger, r)
		}
	}
	for _, r := range missions {
		e.assign(tMission, r)
	}
	for _, r := range spawners {
		e.assign(tSpawner, r)
	}
	for _, o := range offers {
		e.assign(tOffer, o.offer)
	}
	for _, pf := range prefabs {
		e.assign(tPrefab, pf.prefab)
	}

	// Encode.
	pkg := &Package{}
	m := &pkg.Manifest
	for _, t := range types {
		ct := CustomType{Type: e.encode(tType, t.typ)}
		ct.Attributes = e.encodeAll(tAttr, t.attrs)
		ct.Effects = e.encodeAll(tEffect, t.effects)
		ct.Loot = e.encodeAll(tNPCLoot, t.loot)
		ct.LootCaps = e.encodeAll(tNPCCap, t.caps)
		pkg.Types = append(pkg.Types, ct)
		m.Contents = append(m.Contents, entry("npc", ct.Type.Key(), asString(t.typ["typeName"])))
	}
	for _, d := range dungeons {
		pd := Dungeon{
			Dungeon:  e.encode(tDungeon, d.dungeon),
			Rooms:    e.encodeAll(tRoom, d.rooms),
			Objects:  e.encodeAll(tObject, d.objects),
			Loot:     e.encodeAll(tObjLoot, d.loot),
			Triggers: e.encodeAll(tTrigger, d.triggers),
		}
		pkg.Dungeons = append(pkg.Dungeons, pd)
		m.Contents = append(m.Contents, entry("dungeon", pd.Dungeon.Key(), asString(d.dungeon["dungeonVName"])))
	}
	for _, r := range missions {
		row := e.encode(tMission, r)
		pkg.Missions = append(pkg.Missions, row)
		m.Contents = append(m.Contents, entry("mission", row.Key(), asString(r["missionName"])))
	}
	for _, r := range spawners {
		row := e.encode(tSpawner, r)
		pkg.Spawners = append(pkg.Spawners, row)
		m.Contents = append(m.Contents, entry("spawner", row.Key(), asString(r["name"])))
	}

	for _, o := range offers {
		po := Offer{Offer: e.encode(tOffer, o.offer), Items: e.encodeAll(tOfferItem, o.items)}
		pkg.Offers = append(pkg.Offers, po)
		m.Contents = append(m.Contents, entry("offer", po.Offer.Key(), asString(o.offer["offerName"])))
	}
	for _, pf := range prefabs {
		pp := e.encodePrefab(pf.prefab, pf.balls, pf.loot)
		pkg.Prefabs = append(pkg.Prefabs, pp)
		m.Contents = append(m.Contents, entry("prefab", pp.Prefab.Key(), asString(pf.prefab["name"])))
	}

	// Manifest.
	m.Format = formatFor(pkg)
	m.UUID = opt.UUID
	if m.UUID == "" {
		m.UUID = NewUUID()
	}
	m.Name = opt.Name
	if m.Name == "" && len(m.Contents) > len(types) {
		m.Name = m.Contents[len(types)].Name
	}
	m.Version = opt.Version
	if m.Version == "" {
		m.Version = "1.0"
	}
	m.Author = opt.Author
	m.Description = opt.Description
	m.Created = time.Now().UTC().Format(time.RFC3339)
	m.Build = ServerBuild
	pkg.Readme = opt.Readme
	m.Requires = e.requires(pkg)
	assignFiles(pkg)
	e.warnings = append(e.warnings, missionChecks(pkg)...)
	// A package that would be rejected on import is not exported.
	if _, err := validate(pkg); err != nil {
		return nil, e.warnings, err
	}
	return pkg, e.warnings, nil
}

func entry(kind, key, name string) ContentEntry {
	file := kindFolder[kind] + "/" + key
	if s := slug(name); s != "" {
		file += "-" + s
	}
	return ContentEntry{Kind: kind, Key: key, Name: name, File: file + ".json"}
}

func (e *exporter) warn(format string, args ...any) {
	e.warnings = append(e.warnings, fmt.Sprintf(format, args...))
}

// loadReverse reads an installed package's key map so re-exported rows keep their keys.
func (e *exporter) loadReverse(uuid string) error {
	if !tableExists(e.ctx, e.q, "contentPackageRows") {
		return nil
	}
	rows, err := e.q.QueryContext(e.ctx,
		`SELECT tableName, rowID, pkgKey FROM contentPackageRows WHERE pkgUUID = ?`, uuid)
	if err != nil {
		return fmt.Errorf("read package rows: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var table, key string
		var id int64
		if err := rows.Scan(&table, &id, &key); err != nil {
			return err
		}
		if t := specByName(table); t != nil {
			if e.reverse[t.name] == nil {
				e.reverse[t.name] = map[int64]string{}
			}
			e.reverse[t.name][id] = key
			e.used[key] = true
		}
	}
	return rows.Err()
}

// assign gives a keyed row its package key.
func (e *exporter) assign(t *tableSpec, r Row) {
	id, _ := asInt(r[t.pk])
	if e.keys[t] == nil {
		e.keys[t] = map[int64]string{}
	}
	if _, done := e.keys[t][id]; done {
		return
	}
	key, ok := e.reverse[t.name][id]
	if !ok {
		key = t.prefix + strconv.FormatInt(id, 10)
		for n := 2; e.used[key]; n++ {
			key = t.prefix + strconv.FormatInt(id, 10) + "_" + strconv.Itoa(n)
		}
	}
	e.used[key] = true
	e.keys[t][id] = key
}

// encode turns a database row into a package row: the primary key becomes the row's key, columns
// pointing at other package rows hold their keys, and only the format's columns are kept.
func (e *exporter) encode(t *tableSpec, raw Row) Row {
	out := Row{}
	if t.pk != "" {
		id, _ := asInt(raw[t.pk])
		out[KeyField] = e.keys[t][id]
	}
	for col := range raw {
		if _, ok := t.col(col); !ok && col != t.pk && !t.isIgnored(col) && !e.unknown[t.name+"."+col] {
			e.unknown[t.name+"."+col] = true
			e.warn("%s.%s is not part of the package format and is left out", t.name, col)
		}
	}
	for _, c := range t.cols {
		v, ok := raw[c.name]
		if !ok {
			continue
		}
		switch c.kind {
		case kRef:
			v = e.ref(t, c, v)
		case kType:
			if id, ok := asInt(v); ok && e.custom[id] {
				v = refValue(e.keys[tType][id])
			}
		case kBool:
			if n, ok := v.(int64); ok && n != 0 {
				v = int64(1)
			}
		}
		out[c.name] = v
	}
	return out
}

func (e *exporter) encodeAll(t *tableSpec, rows []Row) []Row {
	if len(rows) == 0 {
		return nil
	}
	out := make([]Row, len(rows))
	for i, r := range rows {
		out[i] = e.encode(t, r)
	}
	return out
}

// ref encodes a reference column. NULL and 0 stay as they are; a reference to a row outside the
// package becomes NULL.
func (e *exporter) ref(t *tableSpec, c colDef, v any) any {
	id, ok := asInt(v)
	if !ok || id == 0 {
		return v
	}
	if key, ok := e.keys[prefixSpec(c.ref)][id]; ok {
		return refValue(key)
	}
	if e.missing[c.ref+" "+strconv.FormatInt(id, 10)] {
		return nil // already reported, naming the rows that use it
	}
	e.warn("%s.%s points at %d, which is not in the package; it is exported as NULL", t.name, c.name, id)
	return nil
}

// encodePrefab encodes a prefab and its balls. Ball keys are made here rather than by assign:
// the IDs in a prefab's stored data are only unique within that prefab.
func (e *exporter) encodePrefab(prefab Row, balls, loot []Row) Prefab {
	out := Prefab{Prefab: e.encode(tPrefab, prefab)}
	local := map[int64]string{}
	for _, b := range balls {
		id, _ := asInt(b["objectID"])
		key := tBall.prefix + strconv.FormatInt(id, 10)
		for n := 2; e.used[key]; n++ {
			key = tBall.prefix + strconv.FormatInt(id, 10) + "_" + strconv.Itoa(n)
		}
		e.used[key] = true
		local[id] = key
	}
	ref := func(v any) any {
		if id, ok := asInt(v); ok && id != 0 {
			if k, ok := local[id]; ok {
				return refValue(k)
			}
			e.warn("prefab %s: a leash points at ball %d, which is not in the prefab; it is dropped", out.Prefab.Key(), id)
			return nil
		}
		return v
	}
	conv := func(t *tableSpec, raw Row) Row {
		r := Row{}
		for _, c := range t.cols {
			v, ok := raw[c.name]
			if !ok {
				continue
			}
			switch c.kind {
			case kRef:
				v = ref(v)
			case kType:
				if id, ok := asInt(v); ok && e.custom[id] {
					v = refValue(e.keys[tType][id])
				}
			}
			r[c.name] = v
		}
		return r
	}
	for _, b := range balls {
		r := conv(tBall, b)
		id, _ := asInt(b["objectID"])
		r[KeyField] = local[id]
		out.Balls = append(out.Balls, r)
	}
	for _, l := range loot {
		out.Loot = append(out.Loot, conv(tPrefabLoot, l))
	}
	return out
}

// requires lists the base data the package refers to, with names from this server.
func (e *exporter) requires(p *Package) Requires {
	n := computeRequires(p)
	return Requires{
		Types:        e.named(n.types, "invTypes", "typeID", "typeName"),
		Groups:       e.named(n.groups, "invGroups", "groupID", "groupName"),
		Factions:     e.named(n.factions, "chrFactions", "factionID", "factionName"),
		Stations:     e.named(n.stations, "staStations", "stationID", "stationName"),
		Regions:      e.named(n.regions, "mapRegions", "regionID", "regionName"),
		Corporations: e.named(n.corporations, "eveNames", "itemID", "itemName"),
		Divisions:    e.named(n.divisions, "crpNPCDivisions", "divisionID", "divisionName"),
	}
}

// named returns the IDs sorted, each with its name from table.
func (e *exporter) named(set map[int64]bool, table, idCol, nameCol string) []BaseRef {
	if len(set) == 0 {
		return nil
	}
	ids := sortedIDs(set)
	names := lookupNames(e.ctx, e.q, table, idCol, nameCol, ids)
	out := make([]BaseRef, len(ids))
	for i, id := range ids {
		out[i] = BaseRef{ID: id, Name: names[id]}
	}
	return out
}

// lookupNames reads id -> name for the given IDs. A missing table yields an empty map.
func lookupNames(ctx context.Context, q queryer, table, idCol, nameCol string, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := q.QueryContext(ctx, fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IN (%s)",
		idCol, nameCol, table, idCol, idList(ids)))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name sql.NullString
		if rows.Scan(&id, &name) == nil {
			out[id] = name.String
		}
	}
	return out
}

// DungeonSpawnerIDs lists, ascending, the spawner rules that place one of the given dungeons:
// what Export adds for picked dungeons when Selection.DungeonSpawners is set.
func DungeonSpawnerIDs(ctx context.Context, q queryer, dungeonIDs []int64) ([]int64, error) {
	if len(dungeonIDs) == 0 || !tableExists(ctx, q, tSpawner.name) {
		return nil, nil
	}
	rows, err := q.QueryContext(ctx, "SELECT spawnerID FROM dunSpawners WHERE dungeonVID IN ("+
		idList(sortedUnique(dungeonIDs))+") ORDER BY spawnerID")
	if err != nil {
		return nil, fmt.Errorf("read dunSpawners: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// sortedUnique returns ids ascending without repeats.
func sortedUnique(ids []int64) []int64 {
	set := map[int64]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return sortedIDs(set)
}

// rowIDs collects the integer values of one column.
func rowIDs(rows []Row, col string) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		if id, ok := asInt(r[col]); ok {
			out = append(out, id)
		}
	}
	return out
}
