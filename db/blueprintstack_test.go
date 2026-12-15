package db

import (
	"context"
	"database/sql"
	"testing"
)

// These need a scratch copy of the game tables (invTypes, entity, invBlueprints,
// crpLockedItems) behind GURIMOON_TEST_DSN, and leave nothing behind.

const (
	stackTestOwner = 999000001
	stackTestPlace = 999000002
)

// blueprintTestDB returns the scratch database and a blueprint typeID, with the test
// owner's items cleared before and after.
func blueprintTestDB(t *testing.T) (*sql.DB, int64) {
	db := testDB(t)
	var typeID int64
	if err := db.QueryRow(`
		SELECT t.typeID FROM invTypes t
		  JOIN invGroups g ON g.groupID = t.groupID AND g.categoryID = 9
		  JOIN invBlueprintTypes b ON b.blueprintTypeID = t.typeID
		 ORDER BY t.typeID LIMIT 1`).Scan(&typeID); err != nil {
		t.Skipf("no blueprint types in the scratch database: %v", err)
	}
	clear := func() {
		db.Exec(`DELETE b FROM invBlueprints b JOIN entity e ON e.itemID = b.blueprintID WHERE e.ownerID = ?`, stackTestOwner)
		db.Exec(`DELETE FROM entity WHERE ownerID = ?`, stackTestOwner)
	}
	clear()
	t.Cleanup(clear)
	return db, typeID
}

func addPrint(t *testing.T, db *sql.DB, typeID, singleton, qty, me, copyFlag, runs int64) int64 {
	t.Helper()
	res, err := db.Exec(`
		INSERT INTO entity (itemName, typeID, ownerID, locationID, flag, contraband, singleton, quantity, x, y, z, customInfo)
		VALUES ('', ?, ?, ?, 4, 0, ?, ?, 0, 0, 0, NULL)`, typeID, stackTestOwner, stackTestPlace, singleton, qty)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	if _, err := db.Exec(`
		REPLACE INTO invBlueprints (blueprintID, materialLevel, productivityLevel, copy, licensedProductionRunsRemaining)
		VALUES (?, ?, 0, ?, ?)`, id, me, copyFlag, runs); err != nil {
		t.Fatal(err)
	}
	return id
}

func itemState(t *testing.T, db *sql.DB, id int64) (singleton, qty int64) {
	t.Helper()
	if err := db.QueryRow(`SELECT singleton, quantity FROM entity WHERE itemID = ?`, id).Scan(&singleton, &qty); err != nil {
		t.Fatalf("item %d: %v", id, err)
	}
	return
}

func TestIntegrationBlueprintsStackOnlyWhenBlank(t *testing.T) {
	db, typeID := blueprintTestDB(t)
	ctx := context.Background()
	blankA := addPrint(t, db, typeID, 1, 1, 0, 0, -1)
	blankB := addPrint(t, db, typeID, 1, 1, 0, 0, -1)
	researched := addPrint(t, db, typeID, 1, 1, 10, 0, -1)
	copied := addPrint(t, db, typeID, 1, 1, 0, 1, 5)
	for _, id := range []int64{blankA, blankB, researched, copied} {
		if err := UnfitModuleToHangar(ctx, db, id, stackTestPlace); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[int64]int64{blankA: 0, blankB: 0, researched: 1, copied: 1} {
		if s, _ := itemState(t, db, id); s != want {
			t.Errorf("item %d singleton = %d after the move, want %d", id, s, want)
		}
	}
	if m, err := MergeLandedStack(ctx, db, blankB); err != nil || m == nil || m.KeptItemID != blankA || m.NewQty != 2 {
		t.Fatalf("blank merge = %+v, %v; want two on %d", m, err, blankA)
	}
	// Even a wrongly packaged copy or researched print stays out of every merge.
	db.Exec(`UPDATE entity SET singleton = 0 WHERE itemID IN (?, ?)`, researched, copied)
	for _, id := range []int64{researched, copied} {
		if m, err := MergeLandedStack(ctx, db, id); err != nil || m != nil {
			t.Errorf("item %d merged: %+v, %v", id, m, err)
		}
	}
	if got, err := StackAllItems(ctx, db, stackTestOwner, stackTestPlace, 4); err != nil || len(got) != 0 {
		t.Errorf("StackAllItems = %+v, %v; want nothing left to merge", got, err)
	}
}

func TestIntegrationDeliverBlankBlueprintsAsOneStack(t *testing.T) {
	db, typeID := blueprintTestDB(t)
	ctx := context.Background()
	researched := addPrint(t, db, typeID, 0, 1, 10, 0, -1)
	acct := MarketAccount{OwnerID: stackTestOwner, HangarLoc: stackTestPlace}
	deliver := func(n int64) []ItemDelta {
		t.Helper()
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		d, err := deliverItem(ctx, tx, acct, typeID, n)
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		return d
	}
	first := deliver(3)
	second := deliver(2)
	if len(first) != 1 || len(second) != 1 || first[0].Row.ItemID != second[0].Row.ItemID {
		t.Fatalf("deliveries %+v then %+v; want one shared stack", first, second)
	}
	stackID := first[0].Row.ItemID
	if s, q := itemState(t, db, stackID); s != 0 || q != 5 {
		t.Fatalf("stack = singleton %d x%d, want packaged x5", s, q)
	}
	if _, q := itemState(t, db, researched); q != 1 {
		t.Fatalf("the researched print took the delivery: x%d", q)
	}
	var rows int
	db.QueryRow(`SELECT COUNT(*) FROM invBlueprints WHERE blueprintID = ?`, stackID).Scan(&rows)
	if rows != 1 {
		t.Fatal("the delivered stack has no blueprint row")
	}
	one, split, _, err := EnsureBlueprintSingleton(ctx, db, stackID)
	if err != nil || !split {
		t.Fatalf("EnsureBlueprintSingleton = %d, %v, %v; want one split off", one, split, err)
	}
	if s, q := itemState(t, db, one); s != 1 || q != 1 {
		t.Fatalf("split print = singleton %d x%d", s, q)
	}
}

func TestIntegrationRepairBlueprintSingletons(t *testing.T) {
	db, typeID := blueprintTestDB(t)
	ctx := context.Background()
	blank := addPrint(t, db, typeID, 0, 4, 0, 0, -1)
	stacked := addPrint(t, db, typeID, 0, 3, 0, 1, 5)
	if _, err := RepairBlueprintSingletons(ctx, db); err != nil {
		t.Fatal(err)
	}
	if s, q := itemState(t, db, blank); s != 0 || q != 4 {
		t.Errorf("blank stack changed: singleton %d x%d", s, q)
	}
	if s, q := itemState(t, db, stacked); s != 1 || q != 1 {
		t.Errorf("copy = singleton %d x%d, want one single item", s, q)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM entity e JOIN invBlueprints b ON b.blueprintID = e.itemID
		WHERE e.ownerID = ? AND e.singleton = 1 AND b.copy = 1 AND b.licensedProductionRunsRemaining = 5`, stackTestOwner).Scan(&n)
	if n != 3 {
		t.Errorf("%d single copies with 5 runs, want 3", n)
	}
}
