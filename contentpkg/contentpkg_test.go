package contentpkg

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	evedb "gurimoon/db"
)

func num(s string) json.Number { return json.Number(s) }

// samplePackage builds a package holding one of everything: a custom NPC type with loot, a
// dungeon with a room, two leashed objects, object loot and a trigger, a mission, a spawner, an
// offer with a reward and a cost line, and a prefab whose balls use the custom type.
func samplePackage() *Package {
	p := &Package{
		Types: []CustomType{{
			Type: Row{KeyField: "n100001", "typeName": "Test Rat", "groupID": int64(550), "description": "",
				"graphicID": nil, "radius": num("50"), "mass": num("1000"), "volume": num("10"),
				"capacity": num("0"), "raceID": nil, "published": int64(0)},
			Attributes: []Row{{"typeID": "@n100001", "attributeID": int64(481), "valueInt": nil, "valueFloat": num("12500")}},
			Loot: []Row{{KeyField: "e7", "npcTypeID": "@n100001", "npcGroupID": int64(0), "itemTypeID": int64(34),
				"dropChance": num("0.5"), "minQty": int64(1), "maxQty": int64(5), "requireRole": ""}},
		}},
		Dungeons: []Dungeon{{
			Dungeon: Row{KeyField: "d1", "dungeonVName": "Test Pocket", "factionID": int64(500010), "version": int64(1),
				"status": int64(4), "dedLevel": int64(2)},
			Rooms: []Row{{KeyField: "r2", "dungeonVID": "@d1", "roomName": "Entry", "roomOrder": int64(1), "naturalPhenomena": int64(1)}},
			Objects: []Row{
				{KeyField: "o3", "roomID": "@r2", "typeID": "@n100001", "x": num("100"), "y": num("0"), "z": num("-50.5"),
					"stance": "defensive", "leashObjectID": nil, "invulnerable": int64(0), "solid": nil},
				{KeyField: "o4", "roomID": "@r2", "typeID": "@n100001", "x": num("0"), "y": num("0"), "z": num("0"),
					"leashObjectID": "@o3", "invulnerable": int64(0)},
			},
			Loot: []Row{{KeyField: "l5", "objectID": "@o3", "itemTypeID": int64(34), "minQty": int64(1), "maxQty": int64(3),
				"dropChance": num("1")}},
			Triggers: []Row{{KeyField: "t6", "roomID": "@r2", "event": "roomEnter", "targetObjectID": nil,
				"action": "transmission", "header": "Hello", "body": "Line one\nLine two", "deferUntilLanded": int64(1),
				"onceOnly": int64(1), "delayMs": int64(0), "itemQty": int64(1)}},
		}},
		Missions: []Row{{KeyField: "m8", "missionName": "Clear the pocket", "missionType": "kill", "agentLevel": int64(1),
			"briefingText": "Go.", "dungeonVID": "@d1", "dungeonRoomIdx": int64(1), "baseRewardISK": int64(100000),
			"baseRewardLP": int64(250), "nextMissionID": nil}},
		Spawners: []Row{{KeyField: "s9", "name": "Pockets", "dungeonVID": "@d1", "regionIDs": "10000002",
			"maxPerSystem": int64(1), "targetActive": int64(3), "enabled": int64(1)}},
		Offers: []Offer{{
			Offer: Row{KeyField: "a10", "offerName": "Faction Ammo", "description": "Good ammo.\nCheap.",
				"corporationID": int64(1000125), "allowedFactions": "500001", "allowedDivisions": "22",
				"lpCost": int64(2400), "iskCost": int64(1500000), "minStanding": num("1.5"), "expiresDays": int64(0),
				"enabled": int64(1)},
			Items: []Row{
				{"offerID": "@a10", "role": "reward", "typeID": int64(34), "quantity": int64(5000), "extraInfo": nil},
				{"offerID": "@a10", "role": "cost", "typeID": int64(35), "quantity": int64(100), "extraInfo": "plain"},
			},
		}},
		Prefabs: []Prefab{{
			Prefab: Row{KeyField: "p11", "name": "Rat nest", "category": "Pirates"},
			Balls: []Row{
				{KeyField: "b1", "typeID": "@n100001", "x": num("-10"), "y": num("0"), "z": num("10"), "yaw": nil,
					"stance": nil, "leashObjectID": nil, "invulnerable": int64(0), "solid": int64(1),
					"typeName": "Test Rat", "categoryID": int64(11), "groupID": int64(550), "typeRadius": num("50")},
				{KeyField: "b2", "typeID": int64(34), "x": num("10"), "y": num("0"), "z": num("-10"),
					"leashObjectID": "@b1", "invulnerable": int64(1), "hpScale": num("2.5"),
					"typeName": "Tritanium", "categoryID": int64(4), "groupID": int64(18), "typeRadius": num("1")},
			},
			Loot: []Row{{"objectID": "@b1", "itemTypeID": int64(34), "minQty": int64(1), "maxQty": int64(2), "dropChance": num("0.25")}},
		}},
	}
	finish(p)
	return p
}

// finish fills the manifest the way Export does.
func finish(p *Package) {
	m := &p.Manifest
	m.Format = formatFor(p)
	m.UUID = "0f8fad5b-d9cb-469f-a165-70867728950e"
	m.Name, m.Version, m.Author = "Test", "1.0", "tester"
	m.Created = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC).Format(time.RFC3339)
	m.Build = ServerBuild
	n := computeRequires(p)
	refs := func(set map[int64]bool) []BaseRef {
		var out []BaseRef
		for _, id := range sortedIDs(set) {
			out = append(out, BaseRef{ID: id})
		}
		return out
	}
	m.Requires = Requires{Types: refs(n.types), Groups: refs(n.groups), Factions: refs(n.factions),
		Stations: refs(n.stations), Regions: refs(n.regions), Corporations: refs(n.corporations),
		Divisions: refs(n.divisions)}
	assignFiles(p)
}

func mustWrite(t *testing.T, p *Package) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := Write(&buf, p); err != nil {
		t.Fatalf("Write: %v", err)
	}
	return buf.Bytes()
}

func TestSampleIsValid(t *testing.T) {
	if _, err := validate(samplePackage()); err != nil {
		t.Fatal(err)
	}
}

func TestRoundTrip(t *testing.T) {
	p := samplePackage()
	data := mustWrite(t, p)
	got, err := Read(data)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !reflect.DeepEqual(got.Counts(), p.Counts()) {
		t.Fatalf("counts %v, want %v", got.Counts(), p.Counts())
	}
	for _, pair := range [][2]any{
		{got.Manifest, p.Manifest}, {got.Offers, p.Offers}, {got.Prefabs, p.Prefabs}, {got.Dungeons, p.Dungeons},
	} {
		a, _ := json.Marshal(pair[0])
		b, _ := json.Marshal(pair[1])
		if !bytes.Equal(a, b) {
			t.Fatalf("round trip changed data:\n got %s\nwant %s", a, b)
		}
	}
	if got.Manifest.Format != 2 {
		t.Fatalf("format %d, want 2 for a package with offers", got.Manifest.Format)
	}
	// A second write of the read package is byte for byte the same install.sql.
	var s1, s2 bytes.Buffer
	if err := WriteSQL(&s1, p); err != nil {
		t.Fatal(err)
	}
	if err := WriteSQL(&s2, got); err != nil {
		t.Fatal(err)
	}
	if s1.String() != s2.String() {
		t.Fatal("install.sql differs after a round trip")
	}
}

func TestFormatVersion(t *testing.T) {
	p := samplePackage()
	if p.Manifest.Format != 2 {
		t.Fatalf("new packages are format %d, want 2", p.Manifest.Format)
	}
	q := samplePackage()
	q.Manifest.Format = 1
	if _, err := validate(q); err == nil || !strings.Contains(err.Error(), "cannot hold offers or prefabs") {
		t.Fatalf("format 1 with offers: %v", err)
	}
	q.Manifest.Format = 3
	if _, err := validate(q); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Fatalf("format 3: %v", err)
	}
}

// legacyPackage writes a format 1 package as servers before format 2 did: with install.sql.
func legacyPackage(t *testing.T) (*Package, []byte) {
	t.Helper()
	p := samplePackage()
	p.Offers, p.Prefabs = nil, nil
	finish(p)
	p.Manifest.Format = 1
	var sqlBuf bytes.Buffer
	if err := writeSQL(&sqlBuf, p, true); err != nil {
		t.Fatal(err)
	}
	return p, rezip(t, mustWrite(t, p), map[string][]byte{"install.sql": sqlBuf.Bytes()})
}

func TestNoShippedSQL(t *testing.T) {
	p := samplePackage()
	data := mustWrite(t, p)
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range zr.File {
		if f.Name == "install.sql" {
			t.Fatal("Write shipped install.sql")
		}
	}
	// A format 2 file carrying a script was not made by an export: reject it, whatever it holds.
	var sqlBuf bytes.Buffer
	WriteSQL(&sqlBuf, p)
	if _, err := Read(rezip(t, data, map[string][]byte{"install.sql": sqlBuf.Bytes()})); err == nil ||
		!strings.Contains(err.Error(), "ship no SQL") {
		t.Fatalf("format 2 with install.sql: %v", err)
	}
	// Generated SQL warns against running shipped SQL and keeps backslashes out of comments.
	p.Manifest.Name = `Evil \! calc.exe`
	sqlBuf.Reset()
	if err := WriteSQL(&sqlBuf, p); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(sqlBuf.String(), "\n") {
		if strings.HasPrefix(line, "--") && strings.Contains(line, `\`) {
			t.Fatalf("comment line keeps a backslash: %s", line)
		}
	}
	if !strings.Contains(sqlBuf.String(), "Never run SQL that came inside a package file") {
		t.Fatal("generated SQL lacks its warning")
	}
}

func TestLegacyFormat1(t *testing.T) {
	p, data := legacyPackage(t)
	got, err := Read(data)
	if err != nil {
		t.Fatalf("format 1 package with its install.sql: %v", err)
	}
	if len(got.Dungeons) != len(p.Dungeons) || len(got.Missions) != len(p.Missions) {
		t.Fatal("format 1 package read short")
	}
	var sqlBuf bytes.Buffer
	writeSQL(&sqlBuf, p, true)
	bad := strings.Replace(sqlBuf.String(), "Clear the pocket", "Clear the pocket', 'x", 1)
	if _, err := Read(rezip(t, data, map[string][]byte{"install.sql": []byte(bad)})); err == nil ||
		!strings.Contains(err.Error(), "install.sql does not match") {
		t.Fatalf("changed install.sql: %v", err)
	}
	if _, err := Read(rezip(t, data, map[string][]byte{"install.sql": nil})); err == nil {
		t.Fatal("format 1 package without install.sql passed")
	}
}

// rezip copies a package zip, replacing the named entries and adding those it lacks. A nil
// value drops the entry.
func rezip(t *testing.T, data []byte, replace map[string][]byte) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	done := map[string]bool{}
	for _, f := range zr.File {
		b, ok := replace[f.Name]
		done[f.Name] = true
		if ok && b == nil {
			continue
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			w.Write(b)
			continue
		}
		rc, _ := f.Open()
		io.Copy(w, rc)
		rc.Close()
	}
	for name, b := range replace {
		if !done[name] && b != nil {
			w, _ := zw.Create(name)
			w.Write(b)
		}
	}
	zw.Close()
	return out.Bytes()
}

func TestTamperedPackageRejects(t *testing.T) {
	p := samplePackage()
	data := mustWrite(t, p)
	var offerFile string
	for _, c := range p.Manifest.Contents {
		if c.Kind == "offer" {
			offerFile = c.File
		}
	}
	extra := []byte(`{"offer":{"$key":"a10","offerName":"Faction Ammo","agentID":5},"items":[]}`)
	if _, err := Read(rezip(t, data, map[string][]byte{offerFile: extra})); err == nil {
		t.Fatal("offer with an unknown column passed")
	}
	if _, err := Read(rezip(t, data, map[string][]byte{"evil.exe": []byte("MZ")})); err == nil {
		t.Fatal("package with an extra file passed")
	}
	if _, err := Read(rezip(t, data, map[string][]byte{"../../etc/passwd": []byte("x")})); err == nil {
		t.Fatal("package with a traversal path passed")
	}
}

func TestMarkup(t *testing.T) {
	ok := []string{
		"Plain text, with a colon: fine.",
		`<font color="#ff0000">Red</font> <b>bold</b><br>`,
		`<a href="showinfo:587//1000125">the station</a>`,
		`<url=showinfo:5//30000142>Jita</url>`,
		`<a href=showrouteto:30000142>route</a>`,
		`<img src="res:/ui/texture/icons/7_64_1.png">`,
		`Music res://Sound/Music/a.ogg`,
		`<a href="#">nothing</a>`,
		`5 < 6 and 7 > 3`,
	}
	bad := map[string]string{
		`<a href="localsvc:service=agents&method=DoAction">x</a>`: "localsvc",
		`<a href="&#108;ocalsvc:service=x">x</a>`:                 "localsvc",
		`<a href="&amp;#108;ocalsvc:x">x</a>`:                     "localsvc",
		`<a href="http://evil.example/">x</a>`:                    "web address",
		`see https://evil.example now`:                            "web address",
		`<img src="HTTPS://evil.example/p.png">`:                  "web address",
		`<form action="x"><input type="submit"></form>`:           "<form>",
		`<input name="actionID">`:                                 "<input>",
		`<script>x()</script>`:                                    "<script>",
		`<a href="javascript:alert(1)">x</a>`:                     "javascript",
		`<a href="joinChannel:-1">x</a>`:                          "joinchannel: link",
		`<url=fleet:123>join</url>`:                               "fleet: link",
		`<a href=evemailto:1>x</a>`:                               "evemailto: link",
		`<a href="page.html">x</a>`:                               "without a showinfo",
		`<b onclick="x()">x</b>`:                                  "onclick",
		`<span style="background:url(res:/x.png)">x</span>`:       "style",
		`<iframe src="res:/x">`:                                   "<iframe>",
	}
	for _, s := range ok {
		if msg := markupProblem(s); msg != "" {
			t.Errorf("%q rejected: %s", s, msg)
		}
	}
	for s, want := range bad {
		if msg := markupProblem(s); !strings.Contains(msg, want) {
			t.Errorf("%q: got %q, want a problem with %q", s, msg, want)
		}
	}
	// The check runs on every text column, so a package with such a briefing does not pass.
	p := samplePackage()
	p.Missions[0]["briefingText"] = `Click <a href="localsvc:service=x">here</a>.`
	if _, err := validate(p); err == nil || !strings.Contains(err.Error(), "briefingText holds localsvc") {
		t.Fatalf("briefing with localsvc: %v", err)
	}
	p = samplePackage()
	p.Offers[0].Items[1]["extraInfo"] = "http://x.example"
	if _, err := validate(p); err == nil {
		t.Fatal("offer line with a web address passed")
	}
}

func TestInstallOrder(t *testing.T) {
	p := samplePackage()
	p.Dungeons = append([]Dungeon{{Dungeon: Row{KeyField: "d40"}}, {Dungeon: Row{KeyField: "d3_2"}}}, p.Dungeons...)
	p.Dungeons = append(p.Dungeons, Dungeon{Dungeon: Row{KeyField: "d3"}})
	p.Missions = []Row{{KeyField: "m9"}, {KeyField: "m10"}, {KeyField: "m2"}}
	p.Dungeons[2].Rooms = []Row{{KeyField: "r9"}, {KeyField: "r2"}}
	p.Dungeons[2].Objects = []Row{{KeyField: "o30"}, {KeyField: "o4"}}
	q := orderedPackage(p)
	var got []string
	for _, d := range q.Dungeons {
		got = append(got, d.Dungeon.Key())
	}
	for _, m := range q.Missions {
		got = append(got, m.Key())
	}
	for _, d := range q.Dungeons {
		if d.Dungeon.Key() == "d1" {
			for _, r := range d.Rooms {
				got = append(got, r.Key())
			}
			for _, o := range d.Objects {
				got = append(got, o.Key())
			}
		}
	}
	want := "d1 d3 d3_2 d40 m2 m9 m10 r9 r2 o4 o30"
	if strings.Join(got, " ") != want {
		t.Fatalf("order %s, want %s (rooms keep play order)", strings.Join(got, " "), want)
	}
	if p.Missions[0].Key() != "m9" || p.Dungeons[2].Objects[0].Key() != "o30" {
		t.Fatal("orderedPackage changed its argument")
	}
}

func TestCounterTablesCoverKeyedTables(t *testing.T) {
	// A keyed table gets new rows through AUTO_INCREMENT, so a rolled-back check must put its
	// counter back. invTypes takes explicit typeIDs; prefab balls are not a table.
	have := map[string]bool{}
	for _, c := range counterTables {
		have[c] = true
	}
	for _, kt := range append(keyedTables, tOfferItem) {
		if kt == tType || kt == tBall {
			continue
		}
		if !have[kt.name] {
			t.Errorf("%s is not in counterTables", kt.name)
		}
	}
}

func TestIDRanges(t *testing.T) {
	r := &Report{TypeIDs: []int64{100007},
		Dungeons: []NamedID{{ID: 53}, {ID: 51}, {ID: 52}, {ID: 60}},
		Offers:   []NamedID{{ID: 4}, {ID: 5}}}
	got := strings.Join(r.IDRanges(), "; ")
	want := "custom types 100007; dungeons 51–53, 60; offers 4–5"
	if got != want {
		t.Fatalf("IDRanges %q, want %q", got, want)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := []struct {
		name string
		edit func(p *Package)
		want string
	}{
		{"offer item at another key", func(p *Package) { p.Offers[0].Items[0]["offerID"] = "@a99" }, "not a agtOffers key"},
		{"offer item with raw ID", func(p *Package) { p.Offers[0].Items[0]["offerID"] = int64(10) }, "raw IDs"},
		{"offer item role", func(p *Package) { p.Offers[0].Items[0]["role"] = "gift" }, "not one of"},
		{"offer item quantity", func(p *Package) { p.Offers[0].Items[0]["quantity"] = int64(0) }, "outside"},
		{"offer item raw custom type", func(p *Package) { p.Offers[0].Items[0]["typeID"] = int64(100001) }, "base typeID"},
		{"offer standing", func(p *Package) { p.Offers[0].Offer["minStanding"] = num("11") }, "outside"},
		{"offer division list", func(p *Package) { p.Offers[0].Offer["allowedDivisions"] = "22,x" }, "comma-separated"},
		{"offer agentID", func(p *Package) { p.Offers[0].Offer["agentID"] = int64(3) }, "not part of the format"},
		{"offer without name", func(p *Package) { delete(p.Offers[0].Offer, "offerName") }, "offerName is missing"},
		{"prefab ball keyless", func(p *Package) { delete(p.Prefabs[0].Balls[0], KeyField) }, "has no $key"},
		{"prefab without balls", func(p *Package) { p.Prefabs[0].Balls, p.Prefabs[0].Loot = nil, nil }, "has no balls"},
		{"prefab ball self leash", func(p *Package) { p.Prefabs[0].Balls[0]["leashObjectID"] = "@b1" }, "leashed to itself"},
		{"prefab ball room", func(p *Package) { p.Prefabs[0].Balls[0]["roomID"] = "@r2" }, "not part of the format"},
		{"prefab ball stance", func(p *Package) { p.Prefabs[0].Balls[0]["stance"] = "berserk" }, "not one of"},
		{"prefab leash to a dungeon object", func(p *Package) { p.Prefabs[0].Balls[1]["leashObjectID"] = "@o3" }, "not a prefabBalls key"},
		{"prefab loot twice", func(p *Package) {
			p.Prefabs[0].Loot = append(p.Prefabs[0].Loot, Row{"objectID": "@b1", "itemTypeID": int64(34)})
		}, "twice"},
		{"prefab ball of another prefab", func(p *Package) {
			p.Prefabs = append(p.Prefabs, Prefab{Prefab: Row{KeyField: "p12", "name": "Other"},
				Balls: []Row{{KeyField: "b3", "typeID": int64(34), "leashObjectID": "@b1"}}})
		}, "belongs to another"},
		{"requires misses corporation", func(p *Package) { p.Manifest.Requires.Corporations = nil }, "corporation 1000125"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := samplePackage()
			c.edit(p)
			if c.name != "requires misses corporation" {
				m := p.Manifest
				finish(p)
				p.Manifest.UUID = m.UUID
			}
			_, err := validate(p)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
		})
	}
}

func f64(f float64) *float64 { return &f }
func i64(n int64) *int64     { return &n }
func str(s string) *string   { return &s }

// TestPrefabDataMatchesServer checks the prefab conversion against the server's own types: data
// written by db.CreatePrefabFromObjects reads into package rows, and the data install writes
// from them decodes into the same db.PrefabItem list, IDs renumbered.
func TestPrefabDataMatchesServer(t *testing.T) {
	solid := false
	orig := []evedb.PrefabItem{
		{Snapshot: evedb.DunObjectSnapshot{ObjectID: 9001, RoomID: 77, TypeID: 100001, X: -12.5, Y: 0, Z: 3,
			Yaw: f64(90), Radius: f64(40), AggressionRange: f64(25000), Stance: str("defensive"),
			OrbitDistance: f64(5000), NPCFactionID: i64(500010), Description: str("Guard"), SpawnWave: i64(2),
			BallName: str("Nest guard"), HPScale: f64(1.5), LootMinDrops: i64(1), LootMaxDrops: i64(2),
			Loot: []evedb.DunLootSpec{{ItemTypeID: 34, MinQty: 1, MaxQty: 9, DropChance: 0.75},
				{ItemTypeID: 100001, MinQty: 1, MaxQty: 1, DropChance: 0.01}}},
			TypeName: "Test Rat", CategoryID: 11, GroupID: 550, Radius: 50},
		{Snapshot: evedb.DunObjectSnapshot{ObjectID: 9005, RoomID: 77, TypeID: 34, X: 12.5, Y: 1e-3, Z: -3,
			LeashObjectID: i64(9001), Invulnerable: true, Solid: &solid, MusicUrl: str("res:/Sound/Music/a.ogg")},
			TypeName: "Tritanium", CategoryID: 4, GroupID: 18, Radius: 1},
	}
	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	balls, loot, err := parsePrefabData(string(data))
	if err != nil {
		t.Fatal(err)
	}
	e := &exporter{used: map[string]bool{}, custom: map[int64]bool{100001: true},
		keys: map[*tableSpec]map[int64]string{tType: {100001: "n100001"}, tPrefab: {5: "p5"}}}
	pf := e.encodePrefab(Row{"prefabID": int64(5), "name": "Nest", "category": ""}, balls, loot)
	if len(e.warnings) > 0 {
		t.Fatalf("warnings: %v", e.warnings)
	}
	if got := refKey(pf.Balls[1]["leashObjectID"]); got != pf.Balls[0].Key() {
		t.Fatalf("leash became %q, want %q", got, pf.Balls[0].Key())
	}

	p := samplePackage()
	p.Prefabs = []Prefab{pf}
	finish(p)
	if _, err := validate(p); err != nil {
		t.Fatalf("converted prefab does not validate: %v", err)
	}

	var sb strings.Builder
	for _, part := range prefabBlob(pf) {
		if part.key != "" {
			sb.WriteString("200042") // the custom type's new ID on the installing server
			continue
		}
		sb.WriteString(part.lit)
	}
	var back []evedb.PrefabItem
	if err := json.Unmarshal([]byte(sb.String()), &back); err != nil {
		t.Fatalf("generated data is not a prefab list: %v\n%s", err, sb.String())
	}
	want := orig
	want[0].Snapshot.ObjectID, want[1].Snapshot.ObjectID = 1, 2
	want[0].Snapshot.RoomID, want[1].Snapshot.RoomID = 0, 0
	want[0].Snapshot.TypeID = 200042
	want[0].Snapshot.Loot[1].ItemTypeID = 200042
	want[1].Snapshot.LeashObjectID = i64(1)
	want[1].Snapshot.Loot = []evedb.DunLootSpec{}
	if !reflect.DeepEqual(back, want) {
		a, _ := json.Marshal(back)
		b, _ := json.Marshal(want)
		t.Fatalf("prefab data changed:\n got %s\nwant %s", a, b)
	}
}

func TestPrefabSQLUsesTypeVariable(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteSQL(&buf, samplePackage()); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	var line string
	for _, l := range strings.Split(s, "\n") {
		if strings.HasPrefix(l, "INSERT INTO dunprefabs") {
			line = l
		}
	}
	if !strings.Contains(line, "CONCAT(") || !strings.Contains(line, "@k_n100001") {
		t.Fatalf("prefab insert does not splice the custom type's new ID: %s", line)
	}
	for _, want := range []string{"INSERT INTO agtoffers", "INSERT INTO agtofferitems", "`offerID`", "@k_a10"} {
		if !strings.Contains(s, want) {
			t.Fatalf("install.sql lacks %q", want)
		}
	}
}

func TestPrefabUsesType(t *testing.T) {
	data := `[{"snapshot":{"typeID":100012,"loot":[{"itemTypeID":100020}]}}]`
	for id, want := range map[int64]bool{100012: true, 100020: true, 10001: false, 1000120: false, 100: false} {
		if got := prefabUsesType(data, id); got != want {
			t.Errorf("prefabUsesType(%d) = %v, want %v", id, got, want)
		}
	}
}

func TestReviewMentionsOffers(t *testing.T) {
	p := samplePackage()
	p.Offers = append(p.Offers, Offer{Offer: Row{KeyField: "a20", "offerName": "Gift", "lpCost": int64(0),
		"iskCost": int64(0)}, Items: []Row{{"offerID": "@a20", "role": "reward", "typeID": int64(34), "quantity": int64(1)}}})
	p.Offers = append(p.Offers, Offer{Offer: Row{KeyField: "a21", "offerName": "Empty", "lpCost": int64(0),
		"iskCost": int64(0)}})
	finish(p)
	got := strings.Join(review(context.Background(), nopQueryer{}, p), "\n")
	if strings.Contains(got, "Empty") {
		t.Errorf("an offer that hands out nothing is listed as free:\n%s", got)
	}
	for _, want := range []string{"3 offer(s); the lowest prices are 0 LP and 0 ISK", "for nothing", "Gift", "×5,000"} {
		if !strings.Contains(got, want) {
			t.Errorf("review lacks %q:\n%s", want, got)
		}
	}
}

func TestBallColsCoverObjectCols(t *testing.T) {
	// Every dunObjects column but its room must be a prefab ball column, so a field added to
	// dungeon objects reaches prefabs too.
	for _, c := range tObject.cols {
		if c.name == "roomID" {
			continue
		}
		if _, ok := tBall.col(c.name); !ok {
			t.Errorf("prefab balls lack dunObjects column %s", c.name)
		}
	}
	// And every snapshot field the server stores must be carried.
	snap := reflect.TypeOf(evedb.DunObjectSnapshot{})
	for i := 0; i < snap.NumField(); i++ {
		tag := strings.Split(snap.Field(i).Tag.Get("json"), ",")[0]
		switch tag {
		case "objectID", "roomID", "loot":
			continue
		}
		found := false
		for _, c := range ballSnapshotCols {
			found = found || c == tag
		}
		if !found {
			t.Errorf("db.DunObjectSnapshot field %s is not carried by prefabs (ballSnapshotCols)", tag)
		}
	}
}

// nopQueryer is a database with nothing in it: every query fails.
type nopQueryer struct{}

func (nopQueryer) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("no database")
}
func (nopQueryer) QueryRowContext(context.Context, string, ...any) *sql.Row { return nil }
func (nopQueryer) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return nil, errors.New("no database")
}

func TestSnapRowsRoundTrip(t *testing.T) {
	in := map[string]prevRow{"d12": {table: "dunDungeons", id: 900}, "t3": {table: "invTypes", id: 100004}}
	s, err := encodeSnapRows(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := decodeSnapRows(s)
	if err != nil || len(out) != 2 || out["d12"] != in["d12"] || out["t3"] != in["t3"] {
		t.Fatalf("round trip %v -> %s -> %v (%v)", in, s, out, err)
	}
	if out, err := decodeSnapRows(""); err != nil || out != nil {
		t.Fatalf("empty registry: %v %v", out, err)
	}
}

func TestDungeonLinks(t *testing.T) {
	l := samplePackage().DungeonLinks()
	if len(l.Dungeons) != 1 || len(l.NoDungeon) != 0 {
		t.Fatalf("links %+v", l)
	}
	d := l.Dungeons[0]
	if d.Key != "d1" || d.Rooms != 1 || len(d.Missions) != 1 || d.Missions[0].Key != "m8" || d.Missions[0].Room != 1 {
		t.Fatalf("dungeon link %+v", d)
	}
	if len(d.Spawners) != 1 {
		t.Fatalf("spawner links %+v", d.Spawners)
	}
	s := d.Spawners[0]
	if s.Key != "s9" || s.Sites != 3 || s.PerSystem != 1 || s.Where != "1 region(s)" || s.Security != "-1.0 to 1.0" ||
		s.Placement != "planet" || !s.Enabled {
		t.Fatalf("spawner link %+v", s)
	}
	if l.MissionCount() != 1 || l.SpawnerCount() != 1 {
		t.Fatalf("counts %d %d", l.MissionCount(), l.SpawnerCount())
	}
}

func TestMissionChecks(t *testing.T) {
	if w := missionChecks(samplePackage()); len(w) != 0 {
		t.Fatalf("sample warns: %v", w)
	}
	cases := []struct {
		name string
		edit func(p *Package)
		want string
	}{
		{"no dungeon", func(p *Package) { p.Missions[0]["dungeonVID"] = nil }, "kill mission with no dungeon"},
		{"no rooms", func(p *Package) { p.Dungeons[0].Rooms = nil }, "has no rooms"},
		{"target not placed", func(p *Package) {
			p.Missions[0]["completionType"] = "killTarget"
			p.Missions[0]["targetTypeID"] = int64(34)
		}, "cannot be completed"},
	}
	for _, c := range cases {
		p := samplePackage()
		c.edit(p)
		w := missionChecks(p)
		if len(w) != 1 || !strings.Contains(w[0], c.want) {
			t.Errorf("%s: %v", c.name, w)
		}
		if c.name == "no dungeon" && len(p.DungeonLinks().NoDungeon) != 1 {
			t.Errorf("no dungeon: links do not list the mission")
		}
	}
	// A placed target is fine, by base typeID or by custom type key.
	p := samplePackage()
	p.Missions[0]["completionType"] = "killTarget"
	p.Missions[0]["targetTypeID"] = "@n100001"
	if w := missionChecks(p); len(w) != 0 {
		t.Fatalf("placed target warns: %v", w)
	}
}
