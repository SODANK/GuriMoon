package contentpkg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	evedb "gurimoon/db"
)

// TestIntegrationOfferPrefabCycle exports an offer and a prefab, installs them as a new package,
// upgrades it in place and uninstalls it. It needs a disposable copy of a GuriMoon database
// (base SDE data included) in GURIMOON_TEST_DSN, and cleans up the rows it makes.
func TestIntegrationOfferPrefabCycle(t *testing.T) {
	dsn := os.Getenv("GURIMOON_TEST_DSN")
	if dsn == "" {
		t.Skip("GURIMOON_TEST_DSN not set")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, ensure := range []func(context.Context, *sql.DB) error{
		evedb.EnsureMissionTables, evedb.EnsureDungeonPrefabTable,
	} {
		if err := ensure(ctx, db); err != nil {
			t.Fatal(err)
		}
	}

	// Source content: an offer with two lines and a two-ball prefab with loot and a leash.
	offerID, err := evedb.CreateOffer(ctx, db, "contentpkg test offer")
	if err != nil {
		t.Fatal(err)
	}
	defer evedb.DeleteOffer(ctx, db, offerID)
	if err := evedb.UpdateOffer(ctx, db, &evedb.AgentOffer{OfferID: offerID, OfferName: "contentpkg test offer",
		Description: "two lines", LPCost: 1200, ISKCost: 5000000, MinStanding: 2, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := evedb.AddOfferItem(ctx, db, offerID, "reward", 34, 1000, ""); err != nil {
		t.Fatal(err)
	}
	if err := evedb.AddOfferItem(ctx, db, offerID, "cost", 35, 10, "note"); err != nil {
		t.Fatal(err)
	}
	items := []evedb.PrefabItem{
		{Snapshot: evedb.DunObjectSnapshot{ObjectID: 50, TypeID: 34, X: 1, Loot: []evedb.DunLootSpec{{ItemTypeID: 35, MinQty: 1, MaxQty: 2, DropChance: 0.5}}},
			TypeName: "Tritanium", CategoryID: 4, GroupID: 18, Radius: 1},
		{Snapshot: evedb.DunObjectSnapshot{ObjectID: 51, TypeID: 35, X: -1, LeashObjectID: func() *int64 { n := int64(50); return &n }()},
			TypeName: "Pyerite", CategoryID: 4, GroupID: 18, Radius: 1},
	}
	blob, _ := json.Marshal(items)
	res, err := db.ExecContext(ctx, `INSERT INTO dunPrefabs (name, category, ballCount, data) VALUES (?, '', 2, ?)`,
		"contentpkg test prefab", string(blob))
	if err != nil {
		t.Fatal(err)
	}
	prefabID, _ := res.LastInsertId()
	defer evedb.DeletePrefab(ctx, db, prefabID)

	roundTrip := func(sel Selection, uuid string) *Package {
		t.Helper()
		pkg, warnings, err := Export(ctx, db, sel, ExportOptions{UUID: uuid, Name: "contentpkg test", Version: "1.0"})
		if err != nil {
			t.Fatalf("export: %v (warnings %v)", err, warnings)
		}
		var buf bytes.Buffer
		if err := Write(&buf, pkg); err != nil {
			t.Fatal(err)
		}
		back, err := Read(buf.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		return back
	}

	pkg := roundTrip(Selection{Offers: []int64{offerID}, Prefabs: []int64{prefabID}}, "")
	// Two checks in a row and then the install all get the same IDs: a dry run leaves no gap.
	var dryOffer int64
	for i := 0; i < 2; i++ {
		dry, err := Import(ctx, db, pkg, ImportOptions{DryRun: true})
		if err != nil || dry.Upgrade || len(dry.Offers) != 1 {
			t.Fatalf("dry run: %v %+v", err, dry)
		}
		if i > 0 && dry.Offers[0].ID != dryOffer {
			t.Fatalf("second check got offer ID %d, first %d: the check left a gap", dry.Offers[0].ID, dryOffer)
		}
		dryOffer = dry.Offers[0].ID
	}
	var maxOffer int64
	db.QueryRowContext(ctx, `SELECT MAX(offerID) FROM agtOffers`).Scan(&maxOffer)
	rep, err := Import(ctx, db, pkg, ImportOptions{Disabled: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	defer Uninstall(ctx, db, pkg.Manifest.UUID)
	if len(rep.Offers) != 1 || len(rep.Prefabs) != 1 {
		t.Fatalf("installed %+v", rep)
	}
	if rep.Offers[0].ID != dryOffer || rep.Offers[0].ID != maxOffer+1 {
		t.Fatalf("installed offer ID %d; the check said %d and the server's highest was %d", rep.Offers[0].ID, dryOffer, maxOffer)
	}
	newOffer, newPrefab := rep.Offers[0].ID, rep.Prefabs[0].ID
	if newOffer == offerID || newPrefab == prefabID {
		t.Fatal("install reused the source rows")
	}
	o, err := evedb.GetOfferByID(ctx, db, newOffer)
	if err != nil || o == nil {
		t.Fatalf("installed offer: %v", err)
	}
	if o.Enabled || o.LPCost != 1200 || o.ISKCost != 5000000 || len(o.Rewards) != 1 || len(o.Costs) != 1 ||
		o.Costs[0].ExtraInfo != "note" {
		t.Fatalf("installed offer %+v", o)
	}
	pf, err := evedb.GetPrefab(ctx, db, newPrefab)
	if err != nil {
		t.Fatal(err)
	}
	if pf.BallCount != 2 || len(pf.Items) != 2 || pf.Items[1].Snapshot.LeashObjectID == nil ||
		*pf.Items[1].Snapshot.LeashObjectID != pf.Items[0].Snapshot.ObjectID || len(pf.Items[0].Snapshot.Loot) != 1 {
		t.Fatalf("installed prefab %+v", pf)
	}

	// Re-export the installed rows under the same UUID: the install upgrades in place.
	up := roundTrip(Selection{Offers: []int64{newOffer}, Prefabs: []int64{newPrefab}}, pkg.Manifest.UUID)
	rep2, err := Import(ctx, db, up, ImportOptions{})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	if !rep2.Upgrade || rep2.Offers[0].ID != newOffer || rep2.Prefabs[0].ID != newPrefab {
		t.Fatalf("upgrade did not keep IDs: %+v", rep2)
	}
	if o, _ := evedb.GetOfferByID(ctx, db, newOffer); o == nil || o.Enabled {
		t.Fatal("upgrade changed the offer's enabled state")
	}
	snapshots := func() int {
		var n int
		db.QueryRowContext(ctx, `SELECT COUNT(*) FROM contentPackageSnapshots WHERE pkgUUID = ?`, pkg.Manifest.UUID).Scan(&n)
		return n
	}
	if rep2.RestorePoint == "" || snapshots() != 1 {
		t.Fatalf("upgrade saved no restore point: %q, %d stored", rep2.RestorePoint, snapshots())
	}

	// A bad upgrade: the offer costs more and the prefab is gone. Rollback undoes both and gives
	// the deleted prefab its old ID back.
	bad, _, err := Export(ctx, db, Selection{Offers: []int64{newOffer}},
		ExportOptions{UUID: pkg.Manifest.UUID, Name: "contentpkg test", Version: "3.0"})
	if err != nil {
		t.Fatal(err)
	}
	bad.Offers[0].Offer["lpCost"] = json.Number("7777")
	rep3, err := Import(ctx, db, bad, ImportOptions{})
	if err != nil {
		t.Fatalf("bad upgrade: %v", err)
	}
	if rep3.Removed["dunPrefabs"] != 1 || snapshots() != 2 {
		t.Fatalf("bad upgrade removed %v, %d restore point(s)", rep3.Removed, snapshots())
	}
	if o, _ := evedb.GetOfferByID(ctx, db, newOffer); o == nil || o.LPCost != 7777 {
		t.Fatalf("bad upgrade offer %+v", o)
	}
	list, err := List(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		if p.UUID == pkg.Manifest.UUID && (p.Rollback == nil || p.Rollback.Version != "1.0") {
			t.Fatalf("installed list restore point %+v", p.Rollback)
		}
	}
	rb, err := Rollback(ctx, db, pkg.Manifest.UUID)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if !rb.Rollback || rb.Version != "1.0" || snapshots() != 1 {
		t.Fatalf("rollback %+v, %d restore point(s) left", rb, snapshots())
	}
	if o, _ := evedb.GetOfferByID(ctx, db, newOffer); o == nil || o.LPCost != 1200 || o.Enabled || len(o.Rewards) != 1 {
		t.Fatalf("rolled back offer %+v", o)
	}
	if len(rb.Prefabs) != 1 || rb.Prefabs[0].ID != newPrefab {
		t.Fatalf("rollback restored prefab %+v, want ID %d", rb.Prefabs, newPrefab)
	}
	if pf, err := evedb.GetPrefab(ctx, db, newPrefab); err != nil || pf.BallCount != 2 || len(pf.Items[0].Snapshot.Loot) != 1 {
		t.Fatalf("rolled back prefab %+v: %v", pf, err)
	}

	if _, err := Uninstall(ctx, db, pkg.Manifest.UUID); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	var n int
	db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM agtOffers WHERE offerID = ?) +
		(SELECT COUNT(*) FROM agtOfferItems WHERE offerID = ?) + (SELECT COUNT(*) FROM dunPrefabs WHERE prefabID = ?)`,
		newOffer, newOffer, newPrefab).Scan(&n)
	if n != 0 {
		t.Fatalf("uninstall left %d row(s)", n)
	}
	if snapshots() != 0 {
		t.Fatalf("uninstall left %d restore point(s)", snapshots())
	}
}

// TestIntegrationDungeonSpawnerBundle checks that a picked dungeon brings its spawner rules, that
// installed missions and rules point at the package's own dungeon copy, that a restore point
// leaves out rules added by hand, and that a rule with a live site is not removed. It needs
// GURIMOON_TEST_DSN like TestIntegrationOfferPrefabCycle and cleans up the rows it makes.
func TestIntegrationDungeonSpawnerBundle(t *testing.T) {
	dsn := os.Getenv("GURIMOON_TEST_DSN")
	if dsn == "" {
		t.Skip("GURIMOON_TEST_DSN not set")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	for _, ensure := range []func(context.Context, *sql.DB) error{
		evedb.EnsureMissionTables, evedb.EnsureDungeonSpawnerTables,
	} {
		if err := ensure(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) int64 {
		t.Helper()
		res, err := db.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	one := func(q string, args ...any) int64 {
		t.Helper()
		var n int64
		if err := db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}

	// Source: a two-room dungeon, two spawner rules on it and a kill mission starting in room 2.
	const name = "contentpkg spawner bundle test"
	dun := exec(`INSERT INTO dunDungeons (dungeonVName, factionID) VALUES (?, 500010)`, name)
	r1 := exec(`INSERT INTO dunRooms (dungeonVID, roomName, roomOrder) VALUES (?, 'Gate', 1)`, dun)
	r2 := exec(`INSERT INTO dunRooms (dungeonVID, roomName, roomOrder) VALUES (?, 'Inner', 2)`, dun)
	exec(`INSERT INTO dunObjects (roomID, typeID) VALUES (?, 34)`, r2)
	sp1 := exec(`INSERT INTO dunSpawners (name, dungeonVID, targetActive) VALUES ('bundle a', ?, 2)`, dun)
	sp2 := exec(`INSERT INTO dunSpawners (name, dungeonVID, regionIDs, enabled) VALUES ('bundle b', ?, '10000002', 0)`, dun)
	mis := exec(`INSERT INTO missionTemplates (missionName, missionType, agentLevel, briefingText, dungeonVID, dungeonRoomIdx)
		VALUES ('bundle mission', 'kill', 1, 'Go.', ?, 2)`, dun)
	defer func() {
		c := context.WithoutCancel(ctx)
		db.ExecContext(c, `DELETE FROM missionTemplates WHERE templateID = ?`, mis)
		db.ExecContext(c, `DELETE FROM dunSpawners WHERE spawnerID IN (?, ?)`, sp1, sp2)
		db.ExecContext(c, `DELETE FROM dunObjects WHERE roomID IN (?, ?)`, r1, r2)
		db.ExecContext(c, `DELETE FROM dunRooms WHERE dungeonVID = ?`, dun)
		db.ExecContext(c, `DELETE FROM dunDungeons WHERE dungeonVID = ?`, dun)
	}()

	export := func(sel Selection, uuid, version string) *Package {
		t.Helper()
		pkg, warnings, err := Export(ctx, db, sel, ExportOptions{UUID: uuid, Name: "contentpkg bundle test", Version: version})
		if err != nil {
			t.Fatalf("export %+v: %v (warnings %v)", sel, err, warnings)
		}
		return pkg
	}
	if p := export(Selection{Dungeons: []int64{dun}, DungeonSpawners: true}, "", "1.0"); len(p.Spawners) != 2 {
		t.Fatalf("picked dungeon brought %d spawner rule(s), want 2", len(p.Spawners))
	}
	if p := export(Selection{Dungeons: []int64{dun}}, "", "1.0"); len(p.Spawners) != 0 {
		t.Fatalf("switch off still brought %d spawner rule(s)", len(p.Spawners))
	}
	if p := export(Selection{Missions: []int64{mis}, DungeonSpawners: true}, "", "1.0"); len(p.Dungeons) != 1 || len(p.Spawners) != 0 {
		t.Fatalf("mission-pulled dungeon: %d dungeon(s), %d spawner rule(s)", len(p.Dungeons), len(p.Spawners))
	}
	if ids, err := DungeonSpawnerIDs(ctx, db, []int64{dun}); err != nil || len(ids) != 2 || ids[0] != sp1 || ids[1] != sp2 {
		t.Fatalf("DungeonSpawnerIDs %v %v", ids, err)
	}

	pkg := export(Selection{Dungeons: []int64{dun}, Missions: []int64{mis}, DungeonSpawners: true}, "", "1.0")
	if l := pkg.DungeonLinks(); len(l.Dungeons) != 1 || l.MissionCount() != 1 || l.SpawnerCount() != 2 {
		t.Fatalf("links %+v", l)
	}
	rep, err := Import(ctx, db, pkg, ImportOptions{Disabled: true})
	if err != nil {
		t.Fatalf("install: %v", err)
	}
	uuid := pkg.Manifest.UUID
	defer Uninstall(context.WithoutCancel(ctx), db, uuid)
	lookalike := false
	for _, w := range rep.Warnings {
		if strings.Contains(w, "looks like dungeon") {
			lookalike = true
		}
	}
	if !lookalike {
		t.Fatalf("no lookalike warning: %v", rep.Warnings)
	}
	if len(rep.Dungeons) != 1 || len(rep.Missions) != 1 || len(rep.Spawners) != 2 {
		t.Fatalf("installed %+v", rep)
	}
	newDun, newMis := rep.Dungeons[0].ID, rep.Missions[0].ID
	if newDun == dun {
		t.Fatal("install reused the source dungeon")
	}
	if got := one(`SELECT dungeonVID FROM missionTemplates WHERE templateID = ?`, newMis); got != newDun {
		t.Fatalf("installed mission uses dungeon %d, want the installed copy %d", got, newDun)
	}
	if n := one(`SELECT COUNT(*) FROM dunSpawners WHERE dungeonVID = ? AND enabled = 0`, newDun); n != 2 {
		t.Fatalf("%d disabled spawner rule(s) on the installed dungeon, want 2", n)
	}
	var room string
	if err := db.QueryRowContext(ctx, `SELECT roomName FROM dunRooms WHERE dungeonVID = ?
		ORDER BY roomOrder LIMIT 1 OFFSET 1`, newDun).Scan(&room); err != nil || room != "Inner" {
		t.Fatalf("room 2 of the installed dungeon is %q (%v), want Inner", room, err)
	}

	// A rule added by hand on the installed dungeon stays out of the restore point.
	local := exec(`INSERT INTO dunSpawners (name, dungeonVID) VALUES ('local rule', ?)`, newDun)
	defer db.ExecContext(context.WithoutCancel(ctx), `DELETE FROM dunSpawners WHERE spawnerID = ?`, local)
	keep, drop := rep.Spawners[0].ID, rep.Spawners[1].ID
	up := export(Selection{Dungeons: []int64{newDun}, Missions: []int64{newMis}, Spawners: []int64{keep, drop}}, uuid, "1.1")
	rep2, err := Import(ctx, db, up, ImportOptions{})
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	for _, w := range rep2.Warnings {
		if strings.Contains(w, "does not own") {
			t.Fatalf("restore point took in a rule the package does not own: %s", w)
		}
	}
	if n := one(`SELECT COUNT(*) FROM dunSpawners WHERE dungeonVID = ?`, newDun); n != 3 {
		t.Fatalf("%d spawner rule(s) after the upgrade, want 3", n)
	}

	// An upgrade that drops a rule with an uncleared site is refused; once cleared it goes with its site.
	site := exec(`INSERT INTO dunOpenSites (spawnerID, dungeonVID, solarSystemID, x, y, z, createdAt)
		VALUES (?, ?, 30000142, 0, 0, 0, 1)`, drop, newDun)
	defer db.ExecContext(context.WithoutCancel(ctx), `DELETE FROM dunOpenSites WHERE siteID = ?`, site)
	smaller := export(Selection{Dungeons: []int64{newDun}, Missions: []int64{newMis}, Spawners: []int64{keep}}, uuid, "1.2")
	if _, err := Import(ctx, db, smaller, ImportOptions{}); err == nil || !strings.Contains(err.Error(), "open site") {
		t.Fatalf("dropping a rule with a live site: %v", err)
	}
	exec(`UPDATE dunOpenSites SET clearedAt = 2 WHERE siteID = ?`, site)
	if _, err := Import(ctx, db, smaller, ImportOptions{}); err != nil {
		t.Fatalf("dropping a rule with a cleared site: %v", err)
	}
	if n := one(`SELECT COUNT(*) FROM dunOpenSites WHERE siteID = ?`, site) +
		one(`SELECT COUNT(*) FROM dunSpawners WHERE spawnerID = ?`, drop); n != 0 {
		t.Fatalf("the dropped rule left %d row(s)", n)
	}

	if _, err := Uninstall(ctx, db, uuid); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if n := one(`SELECT COUNT(*) FROM dunDungeons WHERE dungeonVID = ?`, newDun); n != 0 {
		t.Fatal("uninstall left the dungeon")
	}
}
