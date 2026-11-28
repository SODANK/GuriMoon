package contentpkg

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
)

// Limits on a package file.
const (
	// A package is decoded in memory inside the server process, so these stay far below what
	// the row limits would allow. A full real export (12 dungeons, 267 objects) unpacks to 0.5 MB.
	MaxPackageBytes = 16 << 20 // the .gmpkg file
	maxUnpacked     = 32 << 20 // all entries uncompressed
	maxEntryBytes   = 16 << 20 // one entry uncompressed
	maxEntries      = maxDungeons + maxMissions + maxSpawners + maxOffers + maxPrefabs + maxTypes + 10
	maxReadmeBytes  = 64 << 10
	maxJSONDepth    = 6
)

// encodeJSON renders a value as indented JSON with a trailing newline.
func encodeJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// assignFiles gives every item its file name in the zip and lists it in the manifest, in the
// order NPC types, dungeons, missions, spawners, offers, prefabs.
func assignFiles(p *Package) {
	p.Manifest.Contents = p.Manifest.Contents[:0]
	used := map[string]bool{}
	add := func(kind, key, name string) {
		e := entry(kind, key, name)
		base := strings.TrimSuffix(e.File, ".json")
		for n := 2; used[e.File]; n++ {
			e.File = fmt.Sprintf("%s-%d.json", base, n)
		}
		used[e.File] = true
		p.Manifest.Contents = append(p.Manifest.Contents, e)
	}
	for _, ct := range p.Types {
		add("npc", ct.Type.Key(), asString(ct.Type["typeName"]))
	}
	for _, d := range p.Dungeons {
		add("dungeon", d.Dungeon.Key(), asString(d.Dungeon["dungeonVName"]))
	}
	for _, m := range p.Missions {
		add("mission", m.Key(), asString(m["missionName"]))
	}
	for _, s := range p.Spawners {
		add("spawner", s.Key(), asString(s["name"]))
	}
	for _, o := range p.Offers {
		add("offer", o.Offer.Key(), asString(o.Offer["offerName"]))
	}
	for _, pf := range p.Prefabs {
		add("prefab", pf.Prefab.Key(), asString(pf.Prefab["name"]))
	}
}

// Write writes the package as a .gmpkg zip: manifest.json, one JSON file per item and README.md
// when there is one. It ships no SQL: see FormatVersion.
func Write(w io.Writer, p *Package) error {
	assignFiles(p)
	if _, err := validate(p); err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	now := time.Now()
	put := func(name string, data []byte) error {
		f, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	write := func(name string, v any) error {
		data, err := encodeJSON(v)
		if err != nil {
			return err
		}
		return put(name, data)
	}
	if err := write("manifest.json", p.Manifest); err != nil {
		return err
	}
	i := 0
	next := func() string { i++; return p.Manifest.Contents[i-1].File }
	for _, ct := range p.Types {
		if err := write(next(), ct); err != nil {
			return err
		}
	}
	for _, d := range p.Dungeons {
		if err := write(next(), d); err != nil {
			return err
		}
	}
	for _, m := range p.Missions {
		if err := write(next(), m); err != nil {
			return err
		}
	}
	for _, s := range p.Spawners {
		if err := write(next(), s); err != nil {
			return err
		}
	}
	for _, o := range p.Offers {
		if err := write(next(), o); err != nil {
			return err
		}
	}
	for _, pf := range p.Prefabs {
		if err := write(next(), pf); err != nil {
			return err
		}
	}
	if p.Readme != "" {
		if err := put("README.md", []byte(p.Readme)); err != nil {
			return err
		}
	}
	return zw.Close()
}

// Read decodes and validates a .gmpkg file. The zip may hold manifest.json, README.md, the
// folders and exactly the item files the manifest lists; anything else rejects the file. A format
// 1 package also carries install.sql, which must be exactly what this server generates from the
// JSON, so no file passes with a script that differs from its content; a format 2 package that
// carries one is rejected.
func Read(data []byte) (*Package, error) {
	if len(data) > MaxPackageBytes {
		return nil, fmt.Errorf("package is larger than %d MB", MaxPackageBytes>>20)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("not a package file: %w", err)
	}
	if len(zr.File) > maxEntries {
		return nil, fmt.Errorf("package has %d files, more than %d", len(zr.File), maxEntries)
	}
	if zr.Comment != "" {
		return nil, errors.New("package zip carries a comment")
	}
	files := map[string]*zip.File{}
	var total uint64
	for _, f := range zr.File {
		name := f.Name
		if files[name] != nil {
			return nil, fmt.Errorf("package holds %s twice", name)
		}
		switch {
		case name == "dungeons/" || name == "missions/" || name == "spawners/" || name == "npcs/" ||
			name == "offers/" || name == "prefabs/":
			if !f.FileInfo().IsDir() {
				return nil, fmt.Errorf("package entry %s is not a folder", name)
			}
		case name == "manifest.json" || name == "install.sql" || name == "README.md" || filePattern.MatchString(name):
			if !f.Mode().IsRegular() {
				return nil, fmt.Errorf("package entry %s is not a plain file", name)
			}
		default:
			return nil, fmt.Errorf("package entry %q is not part of the format", name)
		}
		if f.Method != zip.Store && f.Method != zip.Deflate {
			return nil, fmt.Errorf("package entry %s uses compression method %d", name, f.Method)
		}
		if f.Flags&0x1 != 0 {
			return nil, fmt.Errorf("package entry %s is encrypted", name)
		}
		if f.UncompressedSize64 > maxEntryBytes {
			return nil, fmt.Errorf("package entry %s is larger than %d MB", name, maxEntryBytes>>20)
		}
		total += f.UncompressedSize64
		if total > maxUnpacked {
			return nil, fmt.Errorf("package unpacks to more than %d MB", maxUnpacked>>20)
		}
		files[name] = f
	}

	p := &Package{}
	mf := files["manifest.json"]
	if mf == nil {
		return nil, errors.New("package has no manifest.json")
	}
	if err := decodeEntry(mf, &p.Manifest); err != nil {
		return nil, err
	}
	used := map[string]bool{"manifest.json": true}
	for _, c := range p.Manifest.Contents {
		if !filePattern.MatchString(c.File) || kindFolder[c.Kind] == "" || !strings.HasPrefix(c.File, kindFolder[c.Kind]+"/") {
			return nil, fmt.Errorf("manifest file name %q for %s %s is not allowed", c.File, c.Kind, c.Key)
		}
		f := files[c.File]
		if f == nil {
			return nil, fmt.Errorf("manifest lists %s but the package does not hold it", c.File)
		}
		if used[c.File] {
			return nil, fmt.Errorf("manifest lists %s twice", c.File)
		}
		used[c.File] = true
		var key string
		switch c.Kind {
		case "npc":
			var ct CustomType
			if err := decodeEntry(f, &ct); err != nil {
				return nil, err
			}
			p.Types = append(p.Types, ct)
			key = ct.Type.Key()
		case "dungeon":
			var d Dungeon
			if err := decodeEntry(f, &d); err != nil {
				return nil, err
			}
			p.Dungeons = append(p.Dungeons, d)
			key = d.Dungeon.Key()
		case "mission":
			var r Row
			if err := decodeEntry(f, &r); err != nil {
				return nil, err
			}
			p.Missions = append(p.Missions, r)
			key = r.Key()
		case "spawner":
			var r Row
			if err := decodeEntry(f, &r); err != nil {
				return nil, err
			}
			p.Spawners = append(p.Spawners, r)
			key = r.Key()
		case "offer":
			var o Offer
			if err := decodeEntry(f, &o); err != nil {
				return nil, err
			}
			p.Offers = append(p.Offers, o)
			key = o.Offer.Key()
		case "prefab":
			var pf Prefab
			if err := decodeEntry(f, &pf); err != nil {
				return nil, err
			}
			p.Prefabs = append(p.Prefabs, pf)
			key = pf.Prefab.Key()
		}
		if key != c.Key {
			return nil, fmt.Errorf("%s holds key %q but the manifest says %q", c.File, key, c.Key)
		}
	}
	if f := files["README.md"]; f != nil {
		used["README.md"] = true
		if f.UncompressedSize64 > maxReadmeBytes {
			return nil, fmt.Errorf("README.md is larger than %d KB", maxReadmeBytes>>10)
		}
		b, err := readEntry(f, maxReadmeBytes)
		if err != nil {
			return nil, err
		}
		if len(b) == 0 {
			return nil, errors.New("README.md is empty")
		}
		p.Readme = string(b)
	}
	sqlFile := files["install.sql"]
	switch {
	case p.Manifest.Format >= 2 && sqlFile != nil:
		return nil, errors.New("package carries install.sql; format 2 packages ship no SQL, so this file was not made by a content package export")
	case p.Manifest.Format < 2 && sqlFile == nil:
		return nil, errors.New("format 1 package has no install.sql")
	}
	used["install.sql"] = true
	for name, f := range files {
		if !used[name] && !f.FileInfo().IsDir() {
			return nil, fmt.Errorf("package holds %s, which the manifest does not list", name)
		}
	}
	if _, err := validate(p); err != nil {
		return nil, err
	}
	if sqlFile != nil {
		got, err := readEntry(sqlFile, maxEntryBytes)
		if err != nil {
			return nil, err
		}
		var want bytes.Buffer
		if err := writeSQL(&want, p, true); err != nil {
			return nil, err
		}
		if !bytes.Equal(got, want.Bytes()) {
			return nil, errors.New("install.sql does not match the package data; the file was changed after export")
		}
	}
	return p, nil
}

func readEntry(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", f.Name, err)
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is too large", f.Name)
	}
	return b, nil
}

// decodeEntry reads one JSON entry strictly: no unknown fields, no repeated keys, nothing after
// the value, numbers kept exact.
func decodeEntry(f *zip.File, target any) error {
	b, err := readEntry(f, maxEntryBytes)
	if err != nil {
		return err
	}
	if err := checkJSON(b); err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	if err := dec.Decode(target); err != nil {
		return fmt.Errorf("%s: %w", f.Name, err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("%s: data after the JSON value", f.Name)
	}
	return nil
}

// checkJSON walks a JSON document and rejects repeated object keys and nesting deeper than the
// format uses.
func checkJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	type frame struct {
		object bool
		keys   map[string]bool
		key    bool // the next token in this object is a key
	}
	var stack []*frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.object && top.key {
			if d, ok := tok.(json.Delim); ok && d == '}' {
				stack = stack[:len(stack)-1]
				continue
			}
			k := tok.(string)
			if top.keys[k] {
				return fmt.Errorf("key %q appears twice in one object", k)
			}
			top.keys[k] = true
			top.key = false
			continue
		}
		if top != nil && top.object {
			top.key = true
		}
		if d, ok := tok.(json.Delim); ok {
			switch d {
			case '{':
				stack = append(stack, &frame{object: true, keys: map[string]bool{}, key: true})
			case '[':
				stack = append(stack, &frame{})
			case ']':
				stack = stack[:len(stack)-1]
			}
			if len(stack) > maxJSONDepth {
				return errors.New("JSON nests deeper than the format allows")
			}
		}
	}
}
