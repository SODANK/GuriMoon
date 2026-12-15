package db

import (
	"context"
	"database/sql"
	"fmt"
)

// Blueprints that may not share a stack.
//
// A blank original is interchangeable with every other blank original of its type,
// so it packages and stacks like any other good. A copy, a researched original and a
// print the corporation has locked down are each their own thing: the levels, the
// runs and the lock belong to that itemID, and a merge keeps only the surviving
// row's. Every path that packages or merges items asks here first.

// uniqueBlueprintWhere is the invBlueprints test (aliased ub) for a print carrying
// research or a run limit.
const uniqueBlueprintWhere = `(COALESCE(ub.copy, 0) <> 0
	OR COALESCE(ub.materialLevel, 0) <> 0
	OR COALESCE(ub.productivityLevel, 0) <> 0
	OR COALESCE(ub.licensedProductionRunsRemaining, -1) <> -1)`

// notUniqueBlueprintSQL is an AND clause for an entity aliased `alias` excluding
// copies, researched originals and locked-down prints.
func notUniqueBlueprintSQL(alias string) string {
	return ` AND NOT EXISTS (SELECT 1 FROM invBlueprints ub WHERE ub.blueprintID = ` + alias +
		`.itemID AND ` + uniqueBlueprintWhere + `)
		AND NOT EXISTS (SELECT 1 FROM crpLockedItems ul WHERE ul.itemID = ` + alias + `.itemID)`
}

// isUniqueBlueprint reports whether itemID is a blueprint that must stay a single
// item. Anything that is not a blueprint reads false.
func isUniqueBlueprint(ctx context.Context, db DBTX, itemID int64) bool {
	var n int
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM invBlueprints ub WHERE ub.blueprintID = ? AND `+uniqueBlueprintWhere+`)
		    OR EXISTS (SELECT 1 FROM crpLockedItems ul WHERE ul.itemID = ?)`, itemID, itemID).Scan(&n)
	return err == nil && n != 0
}

// dropBlueprintRow clears the invBlueprints row of a print merged into another stack.
func dropBlueprintRow(ctx context.Context, db DBTX, categoryID, itemID int64) {
	if categoryID != categoryBlueprint {
		return
	}
	_, _ = db.ExecContext(ctx, `DELETE FROM invBlueprints WHERE blueprintID = ?`, itemID)
}

// RepairBlueprintSingletons makes every stackable copy or researched original a
// single item again. A drag to a personal hangar used to package them, which let the
// next merge discard their levels or runs. A stack becomes that many single prints,
// each with the surviving row's levels: what the others held before the merge is not
// recorded anywhere. Run once at boot. Returns the prints made single.
func RepairBlueprintSingletons(ctx context.Context, db *sql.DB) (int64, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT e.itemID, e.quantity
		  FROM entity e
		  JOIN invBlueprints ub ON ub.blueprintID = e.itemID
		 WHERE e.singleton = 0 AND e.quantity >= 1 AND `+uniqueBlueprintWhere)
	if err != nil {
		return 0, fmt.Errorf("RepairBlueprintSingletons: %w", err)
	}
	type stack struct{ itemID, qty int64 }
	var stacks []stack
	for rows.Next() {
		var s stack
		if err := rows.Scan(&s.itemID, &s.qty); err != nil {
			rows.Close()
			return 0, fmt.Errorf("RepairBlueprintSingletons scan: %w", err)
		}
		stacks = append(stacks, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("RepairBlueprintSingletons rows: %w", err)
	}

	var fixed int64
	for _, s := range stacks {
		if err := splitUniqueStack(ctx, db, s.itemID, s.qty); err != nil {
			return fixed, err
		}
		fixed += s.qty
	}
	return fixed, nil
}

// splitUniqueStack turns one stack of a unique print into qty single prints.
func splitUniqueStack(ctx context.Context, db *sql.DB, itemID, qty int64) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("splitUniqueStack begin: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`UPDATE entity SET singleton = 1, quantity = 1 WHERE itemID = ?`, itemID); err != nil {
		return fmt.Errorf("splitUniqueStack %d: %w", itemID, err)
	}
	for i := int64(1); i < qty; i++ {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO entity
			  (itemName, typeID, ownerID, locationID, flag, contraband, singleton, quantity, x, y, z, customInfo)
			SELECT itemName, typeID, ownerID, locationID, flag, contraband, 1, 1, 0, 0, 0, NULL
			  FROM entity WHERE itemID = ?`, itemID)
		if err != nil {
			return fmt.Errorf("splitUniqueStack %d copy: %w", itemID, err)
		}
		newID, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("splitUniqueStack %d id: %w", itemID, err)
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO invBlueprints
			  (blueprintID, materialLevel, productivityLevel, copy, licensedProductionRunsRemaining)
			SELECT ?, materialLevel, productivityLevel, copy, licensedProductionRunsRemaining
			  FROM invBlueprints WHERE blueprintID = ?`, newID, itemID); err != nil {
			return fmt.Errorf("splitUniqueStack %d levels: %w", itemID, err)
		}
	}
	return tx.Commit()
}
