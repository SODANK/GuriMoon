package contentpkg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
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
}
