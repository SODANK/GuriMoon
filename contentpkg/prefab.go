package contentpkg

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// The server stores a prefab as dunPrefabs.data: a JSON list of balls in the shape of
// db.PrefabItem (a dunObjects snapshot with its loot, plus the type facts the editor draws the
// ghost with). A package carries the balls as rows instead, so they pass the same checks as
// dungeon objects and their custom types can be remapped; these helpers convert between the two.

// prefabBlobItem mirrors db.PrefabItem. Only the fields a package carries are read.
type prefabBlobItem struct {
	Snapshot   map[string]json.RawMessage `json:"snapshot"`
	TypeName   string                     `json:"typeName"`
	CategoryID int64                      `json:"categoryID"`
	GroupID    int64                      `json:"groupID"`
	Radius     float64                    `json:"radius"`
}

// blobLoot mirrors db.DunLootSpec.
type blobLoot struct {
	ItemTypeID int64   `json:"itemTypeID"`
	MinQty     int64   `json:"minQty"`
	MaxQty     int64   `json:"maxQty"`
	DropChance float64 `json:"dropChance"`
}

// ballSnapshotCols are the snapshot fields that map one to one onto prefab ball columns, in the
// order db.DunObjectSnapshot declares them.
var ballSnapshotCols = []string{"typeID", "x", "y", "z", "yaw", "pitch", "roll", "radius", "aggressionRange",
	"stance", "orbitDistance", "followRange", "leashRange", "npcFactionID", "musicUrl", "leashObjectID",
	"description", "spawnWave", "ballName", "invulnerable", "hpScale", "solid", "lootMinDrops", "lootMaxDrops"}

// parsePrefabData reads dunPrefabs.data into ball rows and loot rows. Ball rows carry their
// snapshot objectID under "objectID" and the leash as that raw ID; the exporter turns both into
// keys. Loot rows point at their ball by the same raw objectID.
func parsePrefabData(data string) (balls, loot []Row, err error) {
	var items []prefabBlobItem
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&items); err != nil {
		return nil, nil, fmt.Errorf("prefab data: %w", err)
	}
	for _, it := range items {
		r := Row{}
		id, err := rawInt(it.Snapshot["objectID"])
		if err != nil || id == 0 {
			return nil, nil, fmt.Errorf("prefab data: a ball has no objectID")
		}
		r["objectID"] = id
		for _, col := range ballSnapshotCols {
			raw, ok := it.Snapshot[col]
			if !ok {
				continue
			}
			v, err := rawValue(raw)
			if err != nil {
				return nil, nil, fmt.Errorf("prefab data: ball %d %s: %w", id, col, err)
			}
			if v == "" && (col == "stance" || col == "musicUrl") {
				v = nil // an empty choice is the default, as on dunObjects
			}
			r[col] = v
		}
		if it.TypeName != "" {
			r["typeName"] = it.TypeName
		} else {
			r["typeName"] = nil
		}
		r["categoryID"], r["groupID"] = it.CategoryID, it.GroupID
		r["typeRadius"] = json.Number(strconv.FormatFloat(it.Radius, 'g', -1, 64))
		balls = append(balls, r)

		if raw, ok := it.Snapshot["loot"]; ok && string(raw) != "null" {
			var specs []blobLoot
			if err := json.Unmarshal(raw, &specs); err != nil {
				return nil, nil, fmt.Errorf("prefab data: ball %d loot: %w", id, err)
			}
			for _, l := range specs {
				loot = append(loot, Row{
					"objectID": id, "itemTypeID": l.ItemTypeID, "minQty": l.MinQty, "maxQty": l.MaxQty,
					"dropChance": json.Number(strconv.FormatFloat(l.DropChance, 'g', -1, 64)),
				})
			}
		}
	}
	return balls, loot, nil
}

// rawValue turns one snapshot JSON value into a row value: nil, int64, json.Number or string.
// Booleans become 0 or 1.
func rawValue(raw json.RawMessage) (any, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case nil, string:
		return x, nil
	case bool:
		if x {
			return int64(1), nil
		}
		return int64(0), nil
	case json.Number:
		if n, err := x.Int64(); err == nil && !strings.ContainsAny(string(x), ".eE") {
			return n, nil
		}
		return x, nil
	}
	return nil, fmt.Errorf("unexpected value %s", raw)
}

func rawInt(raw json.RawMessage) (int64, error) {
	v, err := rawValue(raw)
	if err != nil {
		return 0, err
	}
	n, ok := v.(int64)
	if !ok {
		return 0, fmt.Errorf("not an integer")
	}
	return n, nil
}

// blobPart is a piece of generated dunPrefabs.data: literal JSON text, or the key of a package
// custom type whose new typeID goes there.
type blobPart struct {
	lit string
	key string
}

// prefabBlob builds dunPrefabs.data from a validated prefab. Balls get objectIDs 1..n in package
// order and leashes follow them; a custom type reference becomes a part the caller fills with
// the type's new ID. The text is the same on every run, so install.sql stays reproducible.
func prefabBlob(pf Prefab) []blobPart {
	local := map[string]int{}
	for i, b := range pf.Balls {
		local[b.Key()] = i + 1
	}
	lootOf := map[string][]Row{}
	for _, l := range pf.Loot {
		k := refKey(l["objectID"])
		lootOf[k] = append(lootOf[k], l)
	}
	var parts []blobPart
	var sb strings.Builder
	flush := func() {
		if sb.Len() > 0 {
			parts = append(parts, blobPart{lit: sb.String()})
			sb.Reset()
		}
	}
	typeVal := func(v any) {
		if k := refKey(v); k != "" {
			flush()
			parts = append(parts, blobPart{key: k})
			return
		}
		sb.WriteString(jsonScalar(v))
	}
	sb.WriteByte('[')
	for i, b := range pf.Balls {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(`{"snapshot":{"objectID":`)
		sb.WriteString(strconv.Itoa(i + 1))
		sb.WriteString(`,"roomID":0`)
		for _, col := range ballSnapshotCols {
			v, present := b[col]
			switch col {
			case "x", "y", "z":
				if !present {
					v = int64(0)
				}
			case "invulnerable":
				if !present {
					v = int64(0)
				}
				sb.WriteString(`,"invulnerable":`)
				sb.WriteString(strconv.FormatBool(intOf(v) != 0))
				continue
			case "solid":
				// omitempty in db.DunObjectSnapshot: absent means the type's default.
				if v == nil {
					continue
				}
				sb.WriteString(`,"solid":`)
				sb.WriteString(strconv.FormatBool(intOf(v) != 0))
				continue
			case "leashObjectID":
				if n := local[refKey(v)]; n > 0 {
					v = int64(n)
				} else {
					v = nil
				}
			}
			sb.WriteString(`,"` + col + `":`)
			if col == "typeID" {
				typeVal(v)
			} else {
				sb.WriteString(jsonScalar(v))
			}
		}
		sb.WriteString(`,"loot":[`)
		for j, l := range lootOf[b.Key()] {
			if j > 0 {
				sb.WriteByte(',')
			}
			sb.WriteString(`{"itemTypeID":`)
			typeVal(l["itemTypeID"])
			sb.WriteString(`,"minQty":` + jsonScalar(orDefault(l["minQty"], int64(1))))
			sb.WriteString(`,"maxQty":` + jsonScalar(orDefault(l["maxQty"], int64(1))))
			sb.WriteString(`,"dropChance":` + jsonScalar(orDefault(l["dropChance"], int64(1))) + `}`)
		}
		sb.WriteString(`]},"typeName":`)
		sb.WriteString(jsonScalar(orDefault(b["typeName"], "")))
		sb.WriteString(`,"categoryID":` + jsonScalar(orDefault(b["categoryID"], int64(0))))
		sb.WriteString(`,"groupID":` + jsonScalar(orDefault(b["groupID"], int64(0))))
		sb.WriteString(`,"radius":` + jsonScalar(orDefault(b["typeRadius"], int64(0))) + `}`)
	}
	sb.WriteByte(']')
	flush()
	return parts
}

func orDefault(v, def any) any {
	if v == nil {
		return def
	}
	return v
}

// jsonScalar renders a validated row value as JSON.
func jsonScalar(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	case string:
		b, _ := json.Marshal(x)
		return string(b)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// prefabUsesType reports whether stored prefab data places or drops typeID, for the custom-type
// in-use check.
func prefabUsesType(data string, typeID int64) bool {
	id := strconv.FormatInt(typeID, 10)
	for _, f := range []string{`"typeID":`, `"itemTypeID":`} {
		for rest := data; ; {
			i := strings.Index(rest, f+id)
			if i < 0 {
				break
			}
			end := i + len(f) + len(id)
			if end == len(rest) || !strings.ContainsRune("0123456789.eE", rune(rest[end])) {
				return true
			}
			rest = rest[end:]
		}
	}
	return false
}
