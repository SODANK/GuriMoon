package db

// Hidden portrait options. The 3913 client ships finished face options (Caldari officer and
// lieutenant uniforms, police sets, cyber implants, police backdrops) that the RMR data dump never
// linked into the chrBL* tables, so the character creator never offered them. This file is the one
// list of them: MigrateHiddenAppearanceOptions links them for players. Generated faces are kept off
// them in two tiers:
//   - IsWithheldFromNPCs: every hidden option. NPC agent and CEO default portraits and the ESP
//     scramble never pick one, so linking them left existing NPC faces as they were.
//   - IsWithheldFromBots: the ones rolebots may not roll (botWithheldAppearance). Rolebots wear the rest.
//
// An option's Name is the client folder it loads, res:/Model/Face/<race>/<bloodline>/<gender>/face/
// <slot>/<Name>/default.blue (SceneOptions/Background/<Name> for a backdrop), matched without case.
// Every folder here was checked against the stock .stuff archives: each texture and model it names
// exists. Three hidden folders are left out because their textures are not in the client: the
// Gallente police helmets (male and female hair "police") and the Gallente male "concord" costume.
//
// The same rows are in the sql/chr*.sql dumps for fresh installs.

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const (
	blDeteis    int64 = 1
	blCivire    int64 = 2
	blSebiestor int64 = 3
	blBrutor    int64 = 4
	blAmarr     int64 = 5
	blNiKunni   int64 = 6
	blGallente  int64 = 7
	blIntaki    int64 = 8

	appFemale int64 = 0
	appMale   int64 = 1
)

// hiddenOption is one hidden option and the bloodline/gender pairs it is offered to. Links
// is nil for a backdrop, which the client offers to every bloodline.
type hiddenOption struct {
	Slot  string // ESPGetAllAppearanceOptions key: accessory, beard, costume, hair, makeup, skin, background
	ID    int64
	Name  string
	Links [][2]int64 // {bloodlineID, gender}
}

var hiddenAppearance = []hiddenOption{
	// Amarr female cyber implants.
	{"accessory", 22, "implant01", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 23, "implant02", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 24, "implant03", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 25, "implant04", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 26, "implant05", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 27, "implant06", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 28, "implant07", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 29, "implant08", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 30, "implant09", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 31, "implant10", [][2]int64{{blAmarr, appFemale}}},
	{"accessory", 32, "implant11", [][2]int64{{blAmarr, appFemale}}},
	// Civire and Sebiestor implants.
	{"accessory", 33, "implant", [][2]int64{{blCivire, appFemale}, {blSebiestor, appFemale}}},
	{"accessory", 34, "implant dark", [][2]int64{{blSebiestor, appFemale}}},
	{"accessory", 35, "cyberimplant", [][2]int64{{blCivire, appMale}, {blSebiestor, appMale}}},
	{"accessory", 36, "cyberimplant brushed bronze", [][2]int64{{blSebiestor, appMale}}},
	// Civire females had no accessory rows, so the creator hid the slot. Linking "implant" made it a
	// forced pick; the client's own Civire female "none" folder gives the slot its blank choice back.
	// Listed here so NPC faces stay without an accessory, as before.
	{"accessory", 1, "None", [][2]int64{{blCivire, appFemale}}},

	// Caldari (Deteis male) officer and lieutenant uniforms. The misspellings are CCP's folder names.
	{"costume", 284, "officer2", [][2]int64{{blDeteis, appMale}}},
	{"costume", 285, "officer3", [][2]int64{{blDeteis, appMale}}},
	{"costume", 286, "officer4", [][2]int64{{blDeteis, appMale}}},
	{"costume", 287, "0fficer3", [][2]int64{{blDeteis, appMale}}},
	{"costume", 288, "lautinant", [][2]int64{{blDeteis, appMale}}},
	{"costume", 289, "lautinant2", [][2]int64{{blDeteis, appMale}}},
	{"costume", 290, "lautinant3", [][2]int64{{blDeteis, appMale}}},
	{"costume", 291, "lautinant4", [][2]int64{{blDeteis, appMale}}},

	// Police sets. Costume 81 "police" already exists and was already offered to Deteis male; only the
	// links below are new, and only they are withheld.
	{"costume", 81, "police", [][2]int64{{blAmarr, appMale}, {blGallente, appFemale}, {blGallente, appMale}, {blBrutor, appMale}}},
	{"hair", 230, "police", [][2]int64{{blDeteis, appMale}}},
	{"accessory", 37, "police", [][2]int64{{blBrutor, appMale}}},
	{"beard", 38, "police", [][2]int64{{blBrutor, appMale}}},
	{"skin", 72, "police", [][2]int64{{blBrutor, appMale}}},

	// "Geen beams" is the folder CCP shipped for Deteis, Intaki and Civire females. Deteis and Intaki
	// get it through the makeup 51 fix in the migration and NPCs may be generated with it; the Civire
	// link is new.
	{"makeup", geenBeamsMakeupID, "Geen beams", [][2]int64{{blCivire, appFemale}}},

	// Police backdrops.
	{"background", 82, "police_amarr", nil},
	{"background", 83, "police_caldari", nil},
	{"background", 84, "police_concord", nil},
	{"background", 85, "police_gallente", nil},
	{"background", 86, "police_minmatar", nil},
}

// botWithheldAppearance is the part of hiddenAppearance rolebots may not roll, by exact
// (bloodline, gender, slot, id): costume 81 is withheld from Amarr and Gallente males but not from
// Gallente females or Brutor males. A backdrop is global, so its key has bloodline and gender -1.
var botWithheldAppearance = func() []appearanceKey {
	keys := []appearanceKey{
		{blDeteis, appMale, "hair", 230},     // Deteis police helmet
		{blGallente, appMale, "costume", 81}, // Gallente male police uniform
		{blAmarr, appMale, "costume", 81},    // Amarr male police uniform
	}
	for id := int64(22); id <= 32; id++ { // Amarr female implant01..implant11
		keys = append(keys, appearanceKey{blAmarr, appFemale, "accessory", id})
	}
	for id := int64(82); id <= 86; id++ { // police backdrops
		keys = append(keys, appearanceKey{-1, -1, "background", id})
	}
	return keys
}()

const (
	geenBeamsMakeupID  int64 = 77
	greenBeamsMakeupID int64 = 51 // named for a folder only Gallente female has
	niKunniCaldariSkin int64 = 24 // no Ni-Kunni male folder by that name
)

// appearanceSlotTables maps an option slot to its master (ID, name) table and its chrBL* table.
var appearanceSlotTables = map[string]struct{ master, nameCol, bl, idCol string }{
	"accessory":  {"chrAccessories", "accessoryName", "chrBLAccessories", "accessoryID"},
	"beard":      {"chrBeards", "beardName", "chrBLBeards", "beardID"},
	"costume":    {"chrCostumes", "costumeName", "chrBLCostumes", "costumeID"},
	"hair":       {"chrHairs", "hairName", "chrBLHairs", "hairID"},
	"makeup":     {"chrMakeups", "makeupName", "chrBLMakeups", "makeupID"},
	"skin":       {"chrSkins", "skinName", "chrBLSkins", "skinID"},
	"background": {"chrBackgrounds", "backgroundName", "chrBLBackgrounds", "backgroundID"},
}

type appearanceKey struct {
	bloodlineID, gender int64
	slot                string
	id                  int64
}

// npcWithheldSet holds every hidden (bloodline, gender, slot, id). A backdrop is stored once with
// bloodline and gender -1, meaning any.
var npcWithheldSet = func() map[appearanceKey]bool {
	m := map[appearanceKey]bool{}
	for _, o := range hiddenAppearance {
		if o.Links == nil {
			m[appearanceKey{-1, -1, o.Slot, o.ID}] = true
			continue
		}
		for _, l := range o.Links {
			m[appearanceKey{l[0], l[1], o.Slot, o.ID}] = true
		}
	}
	return m
}()

var botWithheldSet = func() map[appearanceKey]bool {
	m := map[appearanceKey]bool{}
	for _, k := range botWithheldAppearance {
		m[k] = true
	}
	return m
}()

// IsWithheldFromNPCs reports whether an option is one of the hidden options, offered to players in
// the character creator but never picked for an NPC agent or CEO face (default portraits and the ESP
// scramble). Slot is an ESPGetAllAppearanceOptions key.
func IsWithheldFromNPCs(bloodlineID, gender int64, slot string, id int64) bool {
	return npcWithheldSet[appearanceKey{bloodlineID, gender, slot, id}] ||
		npcWithheldSet[appearanceKey{-1, -1, slot, id}]
}

// IsWithheldFromBots reports whether rolebots may not roll an option. Slot is an
// ESPGetAllAppearanceOptions key.
func IsWithheldFromBots(bloodlineID, gender int64, slot string, id int64) bool {
	return botWithheldSet[appearanceKey{bloodlineID, gender, slot, id}] ||
		botWithheldSet[appearanceKey{-1, -1, slot, id}]
}

// hiddenImplantSet holds the hidden accessory links whose folder is an implant (implant01..11,
// implant, implant dark, cyberimplant, cyberimplant brushed bronze; not the Brutor police accessory).
var hiddenImplantSet = func() map[appearanceKey]bool {
	m := map[appearanceKey]bool{}
	for _, o := range hiddenAppearance {
		if o.Slot != "accessory" || !strings.Contains(strings.ToLower(o.Name), "implant") {
			continue
		}
		for _, l := range o.Links {
			m[appearanceKey{l[0], l[1], o.Slot, o.ID}] = true
		}
	}
	return m
}()

// IsHiddenImplant reports whether an option is one of the hidden facial implants for that bloodline
// and gender. Rolebots roll these apart from the other accessories so only a minority wear one.
func IsHiddenImplant(bloodlineID, gender int64, slot string, id int64) bool {
	return hiddenImplantSet[appearanceKey{bloodlineID, gender, slot, id}]
}

// withoutNPCWithheld returns ids minus the hidden options for that bloodline, gender and slot,
// keeping order. NPC faces pick from this so they stay as they were before the hidden options were
// linked.
func withoutNPCWithheld(bloodlineID, gender int64, slot string, ids []int64) []int64 {
	out := ids[:0:0]
	for _, id := range ids {
		if !IsWithheldFromNPCs(bloodlineID, gender, slot, id) {
			out = append(out, id)
		}
	}
	return out
}

// MigrateHiddenAppearanceOptions links the hidden options for players and fixes two broken links:
// makeup 51 "Green beams" offered to Deteis and Intaki females, whose folder is "geen beams", and
// skin 24 "Caldari" offered to Ni-Kunni males, who have no such folder. Characters and portrait
// overrides wearing a broken option move to the working one. Runs once, guarded by server_migrations;
// it refuses to run, changing nothing, if one of its IDs already holds a different name. Returns the
// number of rows changed.
//
// Later additions to hiddenAppearance are linked by the v2 step, which re-inserts every link
// (INSERT IGNORE, so links already present are untouched).
func MigrateHiddenAppearanceOptions(ctx context.Context, db *sql.DB) (int64, error) {
	n, err := migrateHiddenAppearanceV1(ctx, db)
	if err != nil {
		return n, err
	}
	n2, err := migrateHiddenAppearanceLinks(ctx, db, "hidden-appearance-options-v2")
	return n + n2, err
}

// migrateHiddenAppearanceLinks inserts every hiddenAppearance link that is missing, once per
// migration name. The master rows already exist: v1 inserted them, and IDs linked later (accessory
// 1 "None") are stock rows.
func migrateHiddenAppearanceLinks(ctx context.Context, db *sql.DB, migrationName string) (int64, error) {
	var done int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM server_migrations WHERE name = ?`, migrationName).Scan(&done)
	if done > 0 {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions %s begin: %w", migrationName, err)
	}
	defer tx.Rollback()

	var changed int64
	for _, o := range hiddenAppearance {
		t := appearanceSlotTables[o.Slot]
		var have string
		err := tx.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT %s FROM %s WHERE %s = ?`, t.nameCol, t.master, t.idCol), o.ID).Scan(&have)
		if err != nil || !strings.EqualFold(have, o.Name) {
			return 0, fmt.Errorf("MigrateHiddenAppearanceOptions %s: %s %d is %q (%v), expected %q; nothing changed",
				migrationName, t.master, o.ID, have, err, o.Name)
		}
		var q string
		var args [][]any
		if o.Links == nil {
			q = fmt.Sprintf(`INSERT IGNORE INTO %s (%s, %s) VALUES (?, ?)`, t.bl, t.idCol, t.nameCol)
			args = [][]any{{o.ID, o.Name}}
		} else {
			q = fmt.Sprintf(`INSERT IGNORE INTO %s (bloodlineID, gender, %s, npc) VALUES (?, ?, ?, 0)`, t.bl, t.idCol)
			for _, l := range o.Links {
				args = append(args, []any{l[0], l[1], o.ID})
			}
		}
		for _, a := range args {
			res, err := tx.ExecContext(ctx, q, a...)
			if err != nil {
				return 0, fmt.Errorf("MigrateHiddenAppearanceOptions %s link %s: %w", migrationName, o.Name, err)
			}
			n, _ := res.RowsAffected()
			changed += n
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO server_migrations (name, applied) VALUES (?, ?)`,
		migrationName, win32TimeNow()); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions %s mark applied: %w", migrationName, err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions %s commit: %w", migrationName, err)
	}
	return changed, nil
}

func migrateHiddenAppearanceV1(ctx context.Context, db *sql.DB) (int64, error) {
	const migrationName = "hidden-appearance-options-v1"
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS server_migrations (
			name    VARCHAR(64) NOT NULL,
			applied BIGINT NOT NULL,
			PRIMARY KEY (name)
		)`); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions meta table: %w", err)
	}
	var done int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM server_migrations WHERE name = ?`, migrationName).Scan(&done)
	if done > 0 {
		return 0, nil
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions begin: %w", err)
	}
	defer tx.Rollback()

	var changed int64
	exec := func(what, q string, args ...any) error {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			return fmt.Errorf("MigrateHiddenAppearanceOptions %s: %w", what, err)
		}
		n, _ := res.RowsAffected()
		changed += n
		return nil
	}

	// Every ID must be free or already hold the same name. Checked before any write.
	type nameRow struct {
		slot, name string
		id         int64
	}
	names := []nameRow{{"makeup", "Geen beams", geenBeamsMakeupID}}
	for _, o := range hiddenAppearance {
		if o.ID != geenBeamsMakeupID || o.Slot != "makeup" {
			names = append(names, nameRow{o.Slot, o.Name, o.ID})
		}
	}
	for _, n := range names {
		t := appearanceSlotTables[n.slot]
		var have string
		err := tx.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT %s FROM %s WHERE %s = ?`, t.nameCol, t.master, t.idCol), n.id).Scan(&have)
		if err == nil && !strings.EqualFold(have, n.name) {
			return 0, fmt.Errorf("MigrateHiddenAppearanceOptions: %s %d is %q, expected %q; nothing changed",
				t.master, n.id, have, n.name)
		}
		if err != nil && err != sql.ErrNoRows {
			return 0, fmt.Errorf("MigrateHiddenAppearanceOptions check %s %d: %w", t.master, n.id, err)
		}
	}

	// The Ni-Kunni male skin that broken skin 24 moves to.
	var normalSkin int64
	if err := tx.QueryRowContext(ctx, `
		SELECT bl.skinID FROM chrBLSkins bl JOIN chrSkins s ON s.skinID = bl.skinID
		WHERE bl.bloodlineID = ? AND bl.gender = ? AND s.skinName = 'normal'`,
		blNiKunni, appMale).Scan(&normalSkin); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions: Ni-Kunni male 'normal' skin: %w", err)
	}

	// Master rows, then the creator's links.
	for _, n := range names {
		t := appearanceSlotTables[n.slot]
		if err := exec("insert "+t.master, fmt.Sprintf(
			`INSERT IGNORE INTO %s (%s, %s) VALUES (?, ?)`, t.master, t.idCol, t.nameCol), n.id, n.name); err != nil {
			return 0, err
		}
	}
	for _, o := range hiddenAppearance {
		t := appearanceSlotTables[o.Slot]
		if o.Links == nil {
			// chrBLBackgrounds is (backgroundID, backgroundName) with no bloodline.
			if err := exec("link "+o.Name, fmt.Sprintf(
				`INSERT IGNORE INTO %s (%s, %s) VALUES (?, ?)`, t.bl, t.idCol, t.nameCol), o.ID, o.Name); err != nil {
				return 0, err
			}
			continue
		}
		for _, l := range o.Links {
			if err := exec("link "+o.Name, fmt.Sprintf(
				`INSERT IGNORE INTO %s (bloodlineID, gender, %s, npc) VALUES (?, ?, ?, 0)`, t.bl, t.idCol),
				l[0], l[1], o.ID); err != nil {
				return 0, err
			}
		}
	}

	// Makeup fix: Deteis and Intaki females trade 51 for 77. Gallente female keeps 51.
	// Static NPC characters (CEOs) have no agtAgents row: their bloodline is the eveStaticOwners
	// character type (charTypeBloodlines) and their gender is ownerID % 2, as getNPCAppearance reads it.
	const staticOwner = `agentID IN (SELECT ownerID FROM eveStaticOwners WHERE typeID IN (%s) AND ownerID %% 2 = %d)
		AND agentID NOT IN (SELECT agentID FROM agtAgents)`
	for _, bl := range []int64{blDeteis, blIntaki} {
		if err := exec("makeup link", `INSERT IGNORE INTO chrBLMakeups (bloodlineID, gender, makeupID, npc) VALUES (?, ?, ?, 0)`,
			bl, appFemale, geenBeamsMakeupID); err != nil {
			return 0, err
		}
		if err := exec("makeup unlink", `DELETE FROM chrBLMakeups WHERE bloodlineID = ? AND gender = ? AND makeupID = ?`,
			bl, appFemale, greenBeamsMakeupID); err != nil {
			return 0, err
		}
	}
	if err := exec("makeup characters", `UPDATE character_ SET makeupID = ?
		WHERE makeupID = ? AND gender = ? AND bloodlineID IN (?, ?)`,
		geenBeamsMakeupID, greenBeamsMakeupID, appFemale, blDeteis, blIntaki); err != nil {
		return 0, err
	}
	if err := exec("makeup agents", `UPDATE agtAppearance o JOIN agtAgents a ON a.agentID = o.agentID
		SET o.makeupID = ? WHERE o.makeupID = ? AND a.gender = ? AND a.bloodlineID IN (?, ?)`,
		geenBeamsMakeupID, greenBeamsMakeupID, appFemale, blDeteis, blIntaki); err != nil {
		return 0, err
	}
	if err := exec("makeup static NPCs", `UPDATE agtAppearance SET makeupID = ? WHERE makeupID = ? AND `+
		fmt.Sprintf(staticOwner, typeListFor(blDeteis, blIntaki), appFemale),
		geenBeamsMakeupID, greenBeamsMakeupID); err != nil {
		return 0, err
	}

	// Skin fix: Ni-Kunni males lose skin 24 and wear "normal".
	if err := exec("skin unlink", `DELETE FROM chrBLSkins WHERE bloodlineID = ? AND gender = ? AND skinID = ?`,
		blNiKunni, appMale, niKunniCaldariSkin); err != nil {
		return 0, err
	}
	if err := exec("skin characters", `UPDATE character_ SET skinID = ? WHERE skinID = ? AND bloodlineID = ? AND gender = ?`,
		normalSkin, niKunniCaldariSkin, blNiKunni, appMale); err != nil {
		return 0, err
	}
	if err := exec("skin agents", `UPDATE agtAppearance o JOIN agtAgents a ON a.agentID = o.agentID
		SET o.skinID = ? WHERE o.skinID = ? AND a.bloodlineID = ? AND a.gender = ?`,
		normalSkin, niKunniCaldariSkin, blNiKunni, appMale); err != nil {
		return 0, err
	}
	if err := exec("skin static NPCs", `UPDATE agtAppearance SET skinID = ? WHERE skinID = ? AND `+
		fmt.Sprintf(staticOwner, typeListFor(blNiKunni), appMale),
		normalSkin, niKunniCaldariSkin); err != nil {
		return 0, err
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO server_migrations (name, applied) VALUES (?, ?)`,
		migrationName, win32TimeNow()); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions mark applied: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("MigrateHiddenAppearanceOptions commit: %w", err)
	}
	return changed, nil
}

// typeListFor returns the comma-separated character typeIDs for the given bloodlines, from
// charTypeBloodlines.
func typeListFor(bloodlines ...int64) string {
	var ids []string
	for typeID, bl := range charTypeBloodlines {
		for _, want := range bloodlines {
			if bl[0] == want {
				ids = append(ids, fmt.Sprint(typeID))
			}
		}
	}
	return strings.Join(ids, ",")
}
