package contentpkg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// EnsureTables creates the install registry: one contentPackages row per installed package, one
// contentPackageRows row per package key, naming the row it became on this server, and the
// restore points upgrades save in contentPackageSnapshots.
func EnsureTables(ctx context.Context, db *sql.DB) error {
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS contentPackages (
			pkgUUID     CHAR(36) NOT NULL PRIMARY KEY,
			name        VARCHAR(255) NOT NULL,
			version     VARCHAR(64) NOT NULL DEFAULT '',
			author      VARCHAR(255) NOT NULL DEFAULT '',
			description TEXT,
			manifest    MEDIUMTEXT,
			installedAt DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			updatedAt   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS contentPackageRows (
			pkgUUID   CHAR(36) NOT NULL,
			pkgKey    VARCHAR(64) NOT NULL,
			tableName VARCHAR(64) NOT NULL,
			rowID     BIGINT NOT NULL,
			PRIMARY KEY (pkgUUID, pkgKey),
			INDEX idx_cpr_row (tableName, rowID)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
		`CREATE TABLE IF NOT EXISTS contentPackageSnapshots (
			snapID    BIGINT NOT NULL AUTO_INCREMENT PRIMARY KEY,
			pkgUUID   CHAR(36) NOT NULL,
			name      VARCHAR(255) NOT NULL,
			version   VARCHAR(64) NOT NULL DEFAULT '',
			createdAt DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			data      MEDIUMBLOB NOT NULL,
			registry  MEDIUMTEXT,
			INDEX idx_cps_pkg (pkgUUID, snapID)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("contentpkg.EnsureTables: %w", err)
		}
	}
	return nil
}

// Installed is one installed package.
type Installed struct {
	UUID        string
	Name        string
	Version     string
	Author      string
	Description string
	InstalledAt time.Time
	UpdatedAt   time.Time
	Rows        map[string]int // table -> rows owned
	// Rollback is the newest restore point, or nil when the package has none.
	Rollback *Snapshot
}

// Snapshot is a restore point: the package as it was live just before an upgrade.
type Snapshot struct {
	ID        int64
	Version   string
	CreatedAt time.Time
}

// RowCount sums the rows a package owns in the given tables.
func (p Installed) RowCount(tables ...string) int {
	n := 0
	for _, t := range tables {
		n += p.Rows[t]
	}
	return n
}

// List returns the installed packages, newest first.
func List(ctx context.Context, db *sql.DB) ([]Installed, error) {
	if !tableExists(ctx, db, "contentPackages") {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, `
		SELECT pkgUUID, name, version, author, COALESCE(description, ''),
		       DATE_FORMAT(installedAt, '%Y-%m-%d %H:%i:%s'), DATE_FORMAT(updatedAt, '%Y-%m-%d %H:%i:%s')
		  FROM contentPackages ORDER BY updatedAt DESC, name`)
	if err != nil {
		return nil, fmt.Errorf("list packages: %w", err)
	}
	defer rows.Close()
	var out []Installed
	index := map[string]int{}
	for rows.Next() {
		var p Installed
		var inst, upd string
		if err := rows.Scan(&p.UUID, &p.Name, &p.Version, &p.Author, &p.Description, &inst, &upd); err != nil {
			return nil, err
		}
		p.InstalledAt, _ = time.Parse("2006-01-02 15:04:05", inst)
		p.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", upd)
		p.Rows = map[string]int{}
		index[p.UUID] = len(out)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	counts, err := db.QueryContext(ctx,
		`SELECT pkgUUID, tableName, COUNT(*) FROM contentPackageRows GROUP BY pkgUUID, tableName`)
	if err != nil {
		return nil, err
	}
	defer counts.Close()
	for counts.Next() {
		var uuid, table string
		var n int
		if err := counts.Scan(&uuid, &table, &n); err != nil {
			return nil, err
		}
		if i, ok := index[uuid]; ok {
			if t := specByName(table); t != nil {
				table = t.name
			}
			out[i].Rows[table] = n
		}
	}
	if err := counts.Err(); err != nil {
		return nil, err
	}
	if !tableExists(ctx, db, "contentPackageSnapshots") {
		return out, nil
	}
	snaps, err := db.QueryContext(ctx, `
		SELECT s.pkgUUID, s.snapID, s.version, DATE_FORMAT(s.createdAt, '%Y-%m-%d %H:%i:%s')
		  FROM contentPackageSnapshots s
		  JOIN (SELECT MAX(snapID) AS snapID FROM contentPackageSnapshots GROUP BY pkgUUID) n
		    ON n.snapID = s.snapID`)
	if err != nil {
		return nil, err
	}
	defer snaps.Close()
	for snaps.Next() {
		var uuid, created string
		var sn Snapshot
		if err := snaps.Scan(&uuid, &sn.ID, &sn.Version, &created); err != nil {
			return nil, err
		}
		sn.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
		if i, ok := index[uuid]; ok {
			out[i].Rollback = &sn
		}
	}
	return out, snaps.Err()
}

// loadPackageRows reads the key -> row map of an installed package. A missing registry reads as
// nothing installed.
func loadPackageRows(ctx context.Context, q queryer, uuid string) (map[string]prevRow, error) {
	out := map[string]prevRow{}
	rows, err := q.QueryContext(ctx,
		`SELECT pkgKey, tableName, rowID FROM contentPackageRows WHERE pkgUUID = ?`, uuid)
	if err != nil {
		if strings.Contains(err.Error(), "doesn't exist") {
			return out, nil
		}
		return nil, fmt.Errorf("read package rows: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, table string
		var id int64
		if err := rows.Scan(&key, &table, &id); err != nil {
			return nil, err
		}
		out[key] = prevRow{table: table, id: id}
	}
	return out, rows.Err()
}

// Uninstall deletes every row an installed package owns, then the package's registry entry.
// Validates the UUID first; only rows the registry lists, inside the package's own dungeons and
// custom types, are deleted.
// A dungeon with a live mission instance or open site blocks it. A custom type still used by
// other content stays.
func Uninstall(ctx context.Context, db *sql.DB, uuid string) (*Report, error) {
	if err := EnsureTables(ctx, db); err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if !validUUID(uuid) {
		return nil, fmt.Errorf("%q is not a package ID", uuid)
	}
	rep := newReport()
	rep.UUID = uuid
	if err := tx.QueryRowContext(ctx, `SELECT name, version FROM contentPackages WHERE pkgUUID = ?`, uuid).
		Scan(&rep.Name, &rep.Version); err == sql.ErrNoRows {
		return nil, fmt.Errorf("package %s is not installed", uuid)
	} else if err != nil {
		return nil, err
	}
	owned, err := loadPackageRows(ctx, tx, uuid)
	if err != nil {
		return nil, err
	}
	dungeons := idsOf(owned, tDungeon)
	if err := liveDungeonUse(ctx, tx, dungeons); err != nil {
		return nil, err
	}
	if err := liveSpawnerUse(ctx, tx, idsOf(owned, tSpawner)); err != nil {
		return nil, err
	}
	warnOutsideUse(ctx, tx, owned, dungeons, rep)
	types, err := deleteRows(ctx, tx, owned, ownedScope(owned), rep)
	if err != nil {
		return nil, err
	}
	if err := dropUnusedTypes(ctx, tx, types, rep); err != nil {
		return nil, err
	}
	for _, q := range []string{
		`DELETE FROM contentPackageRows WHERE pkgUUID = ?`,
		`DELETE FROM contentPackageSnapshots WHERE pkgUUID = ?`,
		`DELETE FROM contentPackages WHERE pkgUUID = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, uuid); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return rep, nil
}

// maxSnapshots is how many restore points a package keeps; older ones are dropped.
const maxSnapshots = 5

// snapshot is a restore point taken before an upgrade, not yet stored. rows is the registry of
// the saved version, so a rollback gives rows the upgrade deleted their old IDs back.
type snapshot struct {
	name, version string
	data          []byte
	rows          map[string]prevRow
}

// snapRow is one registry entry as a restore point stores it.
type snapRow struct {
	Table string `json:"t"`
	ID    int64  `json:"id"`
}

func encodeSnapRows(rows map[string]prevRow) (string, error) {
	out := make(map[string]snapRow, len(rows))
	for k, p := range rows {
		out[k] = snapRow{Table: p.table, ID: p.id}
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func decodeSnapRows(s string) (map[string]prevRow, error) {
	if s == "" {
		return nil, nil
	}
	var in map[string]snapRow
	if err := json.Unmarshal([]byte(s), &in); err != nil {
		return nil, err
	}
	out := make(map[string]prevRow, len(in))
	for k, r := range in {
		out[k] = prevRow{table: r.Table, id: r.ID}
	}
	return out, nil
}

// snapshotPackage exports what an installed package owns right now, under its own UUID so the
// rows keep their keys, as a restore point. Rows edited since install are saved as edited. It
// returns nil when the package is not installed or owns nothing exportable (only NPC types).
func snapshotPackage(ctx context.Context, db *sql.DB, uuid string, rep *Report) (*snapshot, error) {
	var name, version, author, description string
	err := db.QueryRowContext(ctx, `SELECT name, version, author, COALESCE(description, '')
		FROM contentPackages WHERE pkgUUID = ?`, uuid).Scan(&name, &version, &author, &description)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	owned, err := loadPackageRows(ctx, db, uuid)
	if err != nil {
		return nil, err
	}
	// Rows deleted by hand since install stay in the registry; Export refuses a missing row.
	live := func(t *tableSpec) ([]int64, error) {
		ids := idsOf(owned, t)
		if len(ids) == 0 || !tableExists(ctx, db, t.name) {
			return nil, nil
		}
		have, err := existing(ctx, db, t.name, t.pk, ids, "")
		if err != nil {
			return nil, err
		}
		var out []int64
		for _, id := range ids {
			if have[id] {
				out = append(out, id)
			}
		}
		return out, nil
	}
	var sel Selection
	for _, p := range []struct {
		t   *tableSpec
		dst *[]int64
	}{{tDungeon, &sel.Dungeons}, {tMission, &sel.Missions}, {tSpawner, &sel.Spawners},
		{tOffer, &sel.Offers}, {tPrefab, &sel.Prefabs}} {
		if *p.dst, err = live(p.t); err != nil {
			return nil, err
		}
	}
	if sel.Empty() {
		rep.warn("the installed version owns no dungeons, missions, spawners, offers or prefabs; no restore point is saved")
		return nil, nil
	}
	// sel.DungeonSpawners stays off: a restore point holds only the rows the package owns. A spawner
	// rule added here by hand on one of its dungeons would otherwise come back as a second copy on
	// rollback, doubling the live sites.
	pkg, _, err := Export(ctx, db, sel, ExportOptions{
		UUID: uuid, Name: name, Version: version, Author: author, Description: description,
	})
	if err != nil {
		return nil, fmt.Errorf("cannot save a restore point of the installed version: %w", err)
	}
	var foreign []string
	for _, e := range pkg.Manifest.Contents {
		if _, ok := owned[e.Key]; !ok {
			foreign = append(foreign, fmt.Sprintf("%s %q", e.Kind, e.Name))
		}
	}
	if len(foreign) > 0 {
		rep.warn("the restore point also holds %s, which the package uses but does not own; rolling back installs a copy",
			strings.Join(foreign, ", "))
	}
	var buf bytes.Buffer
	if err := Write(&buf, pkg); err != nil {
		return nil, fmt.Errorf("cannot save a restore point of the installed version: %w", err)
	}
	return &snapshot{name: name, version: version, data: buf.Bytes(), rows: owned}, nil
}

// saveSnapshot stores a restore point and drops all but the newest maxSnapshots.
func saveSnapshot(ctx context.Context, tx *sql.Tx, uuid string, s *snapshot) error {
	reg, err := encodeSnapRows(s.rows)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO contentPackageSnapshots (pkgUUID, name, version, data, registry)
		VALUES (?, ?, ?, ?, ?)`, uuid, s.name, s.version, s.data, reg); err != nil {
		return fmt.Errorf("save restore point: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT snapID FROM contentPackageSnapshots WHERE pkgUUID = ?
		ORDER BY snapID DESC`, uuid)
	if err != nil {
		return err
	}
	var old []int64
	for n := 0; rows.Next(); n++ {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		if n >= maxSnapshots {
			old = append(old, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(old) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM contentPackageSnapshots WHERE snapID IN (`+idList(old)+`)`); err != nil {
			return err
		}
	}
	return nil
}

// Rollback restores an installed package to its newest restore point: rows the current version
// added are deleted, rows it changed get their saved values back, and the restore point is used
// up. It installs like an upgrade, so the same checks apply (a dungeon with players in it blocks).
func Rollback(ctx context.Context, db *sql.DB, uuid string) (*Report, error) {
	if !validUUID(uuid) {
		return nil, fmt.Errorf("%q is not a package ID", uuid)
	}
	if err := EnsureTables(ctx, db); err != nil {
		return nil, err
	}
	var snapID int64
	var data []byte
	var reg sql.NullString
	err := db.QueryRowContext(ctx, `SELECT snapID, data, registry FROM contentPackageSnapshots WHERE pkgUUID = ?
		ORDER BY snapID DESC LIMIT 1`, uuid).Scan(&snapID, &data, &reg)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("package %s has no restore point", uuid)
	}
	if err != nil {
		return nil, err
	}
	pkg, err := Read(data)
	if err != nil {
		return nil, fmt.Errorf("restore point %d is unreadable: %w", snapID, err)
	}
	if pkg.Manifest.UUID != uuid {
		return nil, fmt.Errorf("restore point %d belongs to package %s", snapID, pkg.Manifest.UUID)
	}
	ids, err := decodeSnapRows(reg.String)
	if err != nil {
		return nil, fmt.Errorf("restore point %d has an unreadable registry: %w", snapID, err)
	}
	return Import(ctx, db, pkg, ImportOptions{restoreSnap: snapID, restoreIDs: ids})
}

// warnOutsideUse reports mission templates and spawners outside the package that use one of its
// dungeons; they lose their dungeon on uninstall.
func warnOutsideUse(ctx context.Context, q queryer, owned map[string]prevRow, dungeons []int64, rep *Report) {
	if len(dungeons) == 0 {
		return
	}
	mine := map[string]map[int64]bool{}
	for _, p := range owned {
		if mine[strings.ToLower(p.table)] == nil {
			mine[strings.ToLower(p.table)] = map[int64]bool{}
		}
		mine[strings.ToLower(p.table)][p.id] = true
	}
	for _, t := range []*tableSpec{tMission, tSpawner} {
		rows, err := q.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM %s WHERE dungeonVID IN (%s)",
			t.pk, t.name, idList(dungeons)))
		if err != nil {
			continue
		}
		var outside []int64
		for rows.Next() {
			var id int64
			if rows.Scan(&id) == nil && !mine[strings.ToLower(t.name)][id] {
				outside = append(outside, id)
			}
		}
		rows.Close()
		if len(outside) > 0 {
			rep.warn("%s %s use a dungeon of this package and no longer have one", t.name, idList(outside))
		}
	}
}
