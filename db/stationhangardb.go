package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ---- Per-station hangar override ----
//
// The client renders the docked view from the hangarGraphicID that station.GetStationItemBits
// returns (eve.stationItem.hangarGraphicID, then cfg.evegraphics.Get(id).url3D in
// ui/station/base.py). Stock data ties it to the station type, so a station's hangar changes
// only with its model. staStationHangars pins a hangar to one station: GetStationItemBits
// reads COALESCE(staStationHangars.hangarGraphicID, staStationTypes.hangarGraphicID).
// No row means the type's hangar, as in stock data.
//
// The client's Setup does LoadScene(url3D) and then touches scene.models[0], so only a
// TriScene works as a hangar. ESPSetStationHangar accepts only graphics ESPListHangarScenes
// offers: res:/Scene/Hangar/* scenes, any graphic a station type already uses as its hangar,
// and the restored scenes below.

// RestoredHangarScene is a hangar scene that ships in the client with no eveGraphics row.
// EnsureStationHangarTables registers it under a fixed graphicID unless a row with the same
// url3D already exists.
type RestoredHangarScene struct {
	GraphicID   int64
	URL3D       string
	URLWeb      string
	Description string
}

// RestoredHangarScenes are TriScenes found in res.stuff that stock data never registered.
// Every texture, model and sound they reference is present in the client's archives.
var RestoredHangarScenes = []RestoredHangarScene{
	{39001, "res:/Scene/Hangar/DAmarr.blue", "DAmarrHangar",
		"Station hangar, Amarr docking bay (unused in stock data)"},
	{39002, "res:/Scene/Hangar/Minmatarsphere4.blue", "MinmatarSphereHangar",
		"Station hangar, Minmatar sphere (unused in stock data)"},
	{39003, "res:/Model/DockingBay/Gallente/gdb2/gdb2scene.blue", "GallenteDockingBayHangar",
		"Station hangar, Gallente docking bay (unused in stock data)"},
}

var ensureStationHangarTableGuard ensureGuard

func ensureStationHangarTable(ctx context.Context, db DBTX) error {
	return ensureStationHangarTableGuard.do(func() error {
		_, err := db.ExecContext(ctx, `
			CREATE TABLE IF NOT EXISTS staStationHangars (
			  stationID       INT UNSIGNED NOT NULL,
			  hangarGraphicID INT UNSIGNED NOT NULL,
			  PRIMARY KEY (stationID)
			) ENGINE=InnoDB DEFAULT CHARSET=utf8mb3`)
		if err != nil {
			return fmt.Errorf("ensureStationHangarTable: %w", err)
		}
		return nil
	})
}

// EnsureStationHangarTables creates staStationHangars and registers RestoredHangarScenes.
// Called at boot before the cachables are primed, so config.BulkData.graphics carries the
// new rows. GetStationItemBits joins the table, so boot must not continue without it.
func EnsureStationHangarTables(ctx context.Context, db *sql.DB) error {
	if err := ensureStationHangarTable(ctx, db); err != nil {
		return err
	}
	for _, sc := range RestoredHangarScenes {
		var n int
		if err := db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM eveGraphics WHERE LOWER(url3D) = LOWER(?)`, sc.URL3D).Scan(&n); err != nil {
			return fmt.Errorf("EnsureStationHangarTables lookup %s: %w", sc.URL3D, err)
		}
		if n > 0 {
			continue
		}
		// INSERT IGNORE: if the fixed ID is taken by an unrelated row, keep that row and skip.
		if _, err := db.ExecContext(ctx, `
			INSERT IGNORE INTO eveGraphics
			  (graphicID, url3D, urlWeb, description, published, obsolete, icon, urlSound, explosionID)
			VALUES (?, ?, ?, ?, 1, 0, '', '', NULL)`,
			sc.GraphicID, sc.URL3D, sc.URLWeb, sc.Description); err != nil {
			return fmt.Errorf("EnsureStationHangarTables insert %s: %w", sc.URL3D, err)
		}
	}
	return nil
}

// ESPHangarOption is one hangar scene the ESP station page offers.
type ESPHangarOption struct {
	GraphicID   int64
	URL3D       string
	Name        string // file name without .blue: "Amarr", "DAmarr", "gdb2scene"
	Description string
	TypesUsing  int64 // station types whose default hangar this is
	Pinned      int64 // stations with this hangar pinned in staStationHangars
	Restored    bool  // one of RestoredHangarScenes
}

// hangarSceneWhere selects the graphics a station may use as its hangar. Kept in one place so
// the list and the setter cannot disagree.
func hangarSceneWhere() (string, []any) {
	ids := make([]string, len(RestoredHangarScenes))
	args := []any{}
	for i, sc := range RestoredHangarScenes {
		ids[i] = "?"
		args = append(args, sc.GraphicID)
	}
	return `(g.url3D LIKE 'res:/Scene/Hangar/%'
	         OR g.graphicID IN (SELECT hangarGraphicID FROM staStationTypes WHERE hangarGraphicID IS NOT NULL)
	         OR g.graphicID IN (` + strings.Join(ids, ",") + `))`, args
}

// ESPListHangarScenes returns every graphic a station's hangar can be set to.
func ESPListHangarScenes(ctx context.Context, db *sql.DB) ([]ESPHangarOption, error) {
	if err := ensureStationHangarTable(ctx, db); err != nil {
		return nil, err
	}
	where, args := hangarSceneWhere()
	rows, err := db.QueryContext(ctx, `
		SELECT g.graphicID, COALESCE(g.url3D, ''), COALESCE(g.description, ''),
		       COALESCE(t.cnt, 0), COALESCE(p.cnt, 0)
		FROM eveGraphics g
		LEFT JOIN (SELECT hangarGraphicID, COUNT(*) cnt FROM staStationTypes
		           GROUP BY hangarGraphicID) t ON t.hangarGraphicID = g.graphicID
		LEFT JOIN (SELECT hangarGraphicID, COUNT(*) cnt FROM staStationHangars
		           GROUP BY hangarGraphicID) p ON p.hangarGraphicID = g.graphicID
		WHERE `+where+`
		ORDER BY g.url3D`, args...)
	if err != nil {
		return nil, fmt.Errorf("ESPListHangarScenes: %w", err)
	}
	defer rows.Close()
	restored := map[int64]bool{}
	for _, sc := range RestoredHangarScenes {
		restored[sc.GraphicID] = true
	}
	var out []ESPHangarOption
	for rows.Next() {
		var o ESPHangarOption
		if err := rows.Scan(&o.GraphicID, &o.URL3D, &o.Description, &o.TypesUsing, &o.Pinned); err != nil {
			return nil, fmt.Errorf("ESPListHangarScenes scan: %w", err)
		}
		o.Name = HangarSceneName(o.URL3D)
		o.Restored = restored[o.GraphicID]
		out = append(out, o)
	}
	return out, rows.Err()
}

// HangarSceneName is a hangar url3D's file name without the extension.
func HangarSceneName(url3D string) string {
	p := strings.ReplaceAll(url3D, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		p = p[i+1:]
	}
	return strings.TrimSuffix(strings.TrimSuffix(p, ".blue"), ".BLUE")
}

// ESPGetStationHangar returns the hangar pinned to a station, or 0 when it follows its type.
func ESPGetStationHangar(ctx context.Context, db *sql.DB, stationID int64) (int64, error) {
	if err := ensureStationHangarTable(ctx, db); err != nil {
		return 0, err
	}
	var id int64
	err := db.QueryRowContext(ctx,
		`SELECT hangarGraphicID FROM staStationHangars WHERE stationID = ?`, stationID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("ESPGetStationHangar: %w", err)
	}
	return id, nil
}

// ESPSetStationHangar pins graphicID as a station's hangar. 0 removes the pin, so the station
// follows its type again. A graphic ESPListHangarScenes would not offer is refused, since a
// non-scene url3D leaves the client on a black screen at dock.
func ESPSetStationHangar(ctx context.Context, db *sql.DB, stationID, graphicID int64) error {
	if err := ensureStationHangarTable(ctx, db); err != nil {
		return err
	}
	var found int
	if err := db.QueryRowContext(ctx,
		`SELECT 1 FROM staStations WHERE stationID = ?`, stationID).Scan(&found); err != nil {
		return fmt.Errorf("station %d not found", stationID)
	}
	if graphicID == 0 {
		// A station type with no hangar of its own cannot lose its pin: the station would be
		// undockable.
		var typeHangar sql.NullInt64
		if err := db.QueryRowContext(ctx, `
			SELECT st.hangarGraphicID FROM staStations s
			LEFT JOIN staStationTypes st ON st.stationTypeID = s.stationTypeID
			WHERE s.stationID = ?`, stationID).Scan(&typeHangar); err != nil {
			return fmt.Errorf("ESPSetStationHangar type lookup: %w", err)
		}
		if !typeHangar.Valid || typeHangar.Int64 == 0 {
			return fmt.Errorf("this station's model has no hangar of its own, so it needs a pinned hangar")
		}
		if _, err := db.ExecContext(ctx,
			`DELETE FROM staStationHangars WHERE stationID = ?`, stationID); err != nil {
			return fmt.Errorf("ESPSetStationHangar delete: %w", err)
		}
		return nil
	}
	where, args := hangarSceneWhere()
	var ok int
	err := db.QueryRowContext(ctx,
		`SELECT 1 FROM eveGraphics g WHERE g.graphicID = ? AND `+where,
		append([]any{graphicID}, args...)...).Scan(&ok)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("graphic %d is not a hangar scene", graphicID)
	}
	if err != nil {
		return fmt.Errorf("ESPSetStationHangar lookup: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO staStationHangars (stationID, hangarGraphicID) VALUES (?, ?)
		ON DUPLICATE KEY UPDATE hangarGraphicID = VALUES(hangarGraphicID)`,
		stationID, graphicID); err != nil {
		return fmt.Errorf("ESPSetStationHangar write: %w", err)
	}
	return nil
}
