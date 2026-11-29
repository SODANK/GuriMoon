// Command contentpkg exports, checks, installs and uninstalls content packages (.gmpkg) from the
// command line, for servers without ESP or for scripted installs. It runs package contentpkg,
// the same code as ESP Admin > Content Packages. See docs/content-packages.md.
//
//	go run ./cmd/contentpkg catalog
//	go run ./cmd/contentpkg export -o outposts.gmpkg -missions 12,13 -offers 4 -name "Outposts" -version 1.0
//	go run ./cmd/contentpkg check outposts.gmpkg
//	go run ./cmd/contentpkg import -disabled outposts.gmpkg
//	go run ./cmd/contentpkg list
//	go run ./cmd/contentpkg rollback <uuid>
//	go run ./cmd/contentpkg uninstall <uuid>
//	go run ./cmd/contentpkg sql -o install.sql outposts.gmpkg
//
// Every command takes -config (default config.json) for the database settings.
package main

import (
	"bytes"
	"context"
	"database/sql"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"gurimoon/config"
	"gurimoon/contentpkg"
	evedb "gurimoon/db"
)

const usage = `usage: contentpkg <command> [flags] [args]

commands:
  catalog                     list what this server can export
  export -o FILE [selection]  write a package of the selected rows and their dependencies
  check FILE                  validate a package and dry-run its install
  import FILE                 install or upgrade a package
  list                        list installed packages
  rollback UUID               return an upgraded package to its newest restore point
  uninstall UUID              remove an installed package
  sql -o FILE PACKAGE         generate install SQL from a checked package (no database needed)

export selection (comma-separated IDs): -dungeons -missions -spawners -offers -prefabs
(-dungeon-spawners=false leaves the picked dungeons' spawner rules out)
run "contentpkg <command> -h" for a command's flags
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "catalog":
		err = runCatalog(args)
	case "export":
		err = runExport(args)
	case "check":
		err = runImport(args, true)
	case "import":
		err = runImport(args, false)
	case "list":
		err = runList(args)
	case "rollback":
		err = runRollback(args)
	case "uninstall":
		err = runUninstall(args)
	case "sql":
		err = runSQL(args)
	case "-h", "-help", "--help", "help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "contentpkg:", err)
		os.Exit(1)
	}
}

// newFlags returns a flag set with the shared -config flag.
func newFlags(name string) (*flag.FlagSet, *string) {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	cfg := fs.String("config", "config.json", "server config file with the database settings")
	return fs, cfg
}

func openDB(cfgPath string) (*sql.DB, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", cfgPath, err)
	}
	return evedb.OpenPool(cfg.Database.DSN(), evedb.PoolOptions{MaxOpen: 4, MaxIdle: 4,
		MaxLifetime: 10 * time.Minute, MaxIdleTime: time.Minute})
}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Minute)
}

func runCatalog(args []string) error {
	fs, cfg := newFlags("catalog")
	fs.Parse(args)
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	cat, err := contentpkg.LoadCatalog(c, db)
	if err != nil {
		return err
	}
	for _, sec := range []struct {
		title, flag string
		items       []contentpkg.CatalogItem
	}{
		{"Dungeons", "-dungeons", cat.Dungeons},
		{"Mission templates", "-missions", cat.Missions},
		{"Spawners", "-spawners", cat.Spawners},
		{"Agent offers", "-offers", cat.Offers},
		{"Prefabs", "-prefabs", cat.Prefabs},
	} {
		fmt.Printf("%s (%s), %d\n", sec.title, sec.flag, len(sec.items))
		for _, it := range sec.items {
			var tags []string
			if !it.Enabled {
				tags = append(tags, "off")
			}
			if it.Package != "" {
				tags = append(tags, "from "+it.Package)
			}
			tag := ""
			if len(tags) > 0 {
				tag = " [" + strings.Join(tags, ", ") + "]"
			}
			fmt.Printf("  %6d  %s%s  · %s\n", it.ID, it.Name, tag, it.Detail)
		}
		fmt.Println()
	}
	return nil
}

func parseIDList(s string) ([]int64, error) {
	var out []int64
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("%q is not an ID", part)
		}
		out = append(out, id)
	}
	return out, nil
}

func runExport(args []string) error {
	fs, cfg := newFlags("export")
	out := fs.String("o", "", "output .gmpkg file (required)")
	dungeons := fs.String("dungeons", "", "dungeon IDs")
	dunSpawners := fs.Bool("dungeon-spawners", true, "bring the spawner rules that place each -dungeons dungeon")
	missions := fs.String("missions", "", "mission template IDs (their dungeons and chains come along)")
	spawners := fs.String("spawners", "", "spawner IDs (their dungeons come along)")
	offers := fs.String("offers", "", "agent offer IDs")
	prefabs := fs.String("prefabs", "", "dungeon editor prefab IDs")
	name := fs.String("name", "", "package name (default: the first item)")
	version := fs.String("version", "1.0", "package version")
	author := fs.String("author", "", "author")
	desc := fs.String("description", "", "description")
	readme := fs.String("readme", "", "text file to ship as README.md")
	uuid := fs.String("uuid", "", "UUID of an installed package, to publish an upgrade of it")
	fs.Parse(args)
	if *out == "" {
		return fmt.Errorf("export needs -o FILE")
	}
	var sel contentpkg.Selection
	for _, f := range []struct {
		val string
		dst *[]int64
	}{
		{*dungeons, &sel.Dungeons}, {*missions, &sel.Missions}, {*spawners, &sel.Spawners},
		{*offers, &sel.Offers}, {*prefabs, &sel.Prefabs},
	} {
		ids, err := parseIDList(f.val)
		if err != nil {
			return err
		}
		*f.dst = ids
	}
	if sel.Empty() {
		return fmt.Errorf("nothing selected: pass -dungeons, -missions, -spawners, -offers or -prefabs")
	}
	sel.DungeonSpawners = *dunSpawners
	opt := contentpkg.ExportOptions{UUID: *uuid, Name: *name, Version: *version, Author: *author, Description: *desc}
	if *readme != "" {
		b, err := os.ReadFile(*readme)
		if err != nil {
			return err
		}
		opt.Readme = string(b)
	}
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	pkg, warnings, err := contentpkg.Export(c, db, sel, opt)
	for _, w := range warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := contentpkg.Write(&buf, pkg); err != nil {
		return err
	}
	if err := os.WriteFile(*out, buf.Bytes(), 0o644); err != nil {
		return err
	}
	m := pkg.Manifest
	fmt.Printf("wrote %s: %s %s (format %d, uuid %s)\n", *out, m.Name, m.Version, m.Format, m.UUID)
	printCounts(pkg.Counts())
	if sel.DungeonSpawners {
		ids, err := contentpkg.DungeonSpawnerIDs(c, db, sel.Dungeons)
		if err != nil {
			return err
		}
		picked := map[int64]bool{}
		for _, id := range sel.Spawners {
			picked[id] = true
		}
		var came []string
		for _, id := range ids {
			if !picked[id] {
				came = append(came, strconv.FormatInt(id, 10))
			}
		}
		if len(came) > 0 {
			fmt.Printf("spawner rules with the picked dungeons: %s\n", strings.Join(came, ", "))
		}
	}
	printLinks(pkg)
	return nil
}

// printLinks lists each dungeon with the missions and spawner rules that use it.
func printLinks(pkg *contentpkg.Package) {
	l := pkg.DungeonLinks()
	if len(l.Dungeons) == 0 && len(l.NoDungeon) == 0 {
		return
	}
	fmt.Println("dungeons and what uses them:")
	for _, d := range l.Dungeons {
		fmt.Printf("  %s %s (%d room(s))\n", d.Key, d.Name, d.Rooms)
		for _, m := range d.Missions {
			fmt.Printf("    mission %s %s, starts in room %d\n", m.Key, m.Name, m.Room)
		}
		for _, s := range d.Spawners {
			state := ""
			if !s.Enabled {
				state = " [off]"
			}
			fmt.Printf("    spawner %s %s%s: up to %d site(s), %d per system, %s, sec %s, %s\n",
				s.Key, s.Name, state, s.Sites, s.PerSystem, s.Where, s.Security, s.Placement)
		}
	}
	for _, m := range l.NoDungeon {
		fmt.Printf("  no dungeon: mission %s %s\n", m.Key, m.Name)
	}
}

func printCounts(c map[string]int) {
	keys := make([]string, 0, len(c))
	for k, n := range c {
		if n > 0 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Printf("  %-11s %d\n", k, c[k])
	}
}

func readPackage(path string) (*contentpkg.Package, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, contentpkg.MaxPackageBytes+1))
	if err != nil {
		return nil, err
	}
	pkg, err := contentpkg.Read(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return pkg, nil
}

func runImport(args []string, dryRun bool) error {
	name := "import"
	if dryRun {
		name = "check"
	}
	fs, cfg := newFlags(name)
	disabled := fs.Bool("disabled", false, "install new missions, spawners and offers disabled")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("%s needs one package file", name)
	}
	pkg, err := readPackage(fs.Arg(0))
	if err != nil {
		return err
	}
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	rep, err := contentpkg.Import(c, db, pkg, contentpkg.ImportOptions{DryRun: dryRun, Disabled: *disabled})
	if err != nil {
		return err
	}
	verb := "installed"
	switch {
	case dryRun && rep.Upgrade:
		verb = "would upgrade " + rep.PrevVersion + " to"
	case dryRun:
		verb = "would install"
	case rep.Upgrade:
		verb = "upgraded " + rep.PrevVersion + " to"
	}
	fmt.Printf("%s %s %s (%s)\n", verb, rep.Name, rep.Version, rep.UUID)
	if rep.RestorePoint != "" {
		fmt.Println(rep.RestorePoint)
	}
	printLinks(pkg)
	printReport(rep)
	if !dryRun && len(rep.TypeIDs) > 0 {
		fmt.Println("custom NPC types changed: restart the server so it loads them")
	}
	return nil
}

func printReport(rep *contentpkg.Report) {
	for _, r := range rep.IDRanges() {
		fmt.Println("  ids:", r)
	}
	tables := map[string]bool{}
	for _, m := range []map[string]int{rep.Created, rep.Updated, rep.Removed} {
		for t, n := range m {
			if n != 0 {
				tables[t] = true
			}
		}
	}
	names := make([]string, 0, len(tables))
	for t := range tables {
		names = append(names, t)
	}
	sort.Strings(names)
	if len(names) > 0 {
		fmt.Printf("  %-20s %7s %8s %7s\n", "table", "added", "replaced", "removed")
	}
	for _, t := range names {
		fmt.Printf("  %-20s %7d %8d %7d\n", t, rep.Created[t], rep.Updated[t], rep.Removed[t])
	}
	if len(rep.Review) > 0 {
		fmt.Println("review:")
		for _, r := range rep.Review {
			fmt.Println("  -", r)
		}
	}
	for _, w := range rep.Warnings {
		fmt.Println("warning:", w)
	}
}

func runList(args []string) error {
	fs, cfg := newFlags("list")
	fs.Parse(args)
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	list, err := contentpkg.List(c, db)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Println("no packages installed")
		return nil
	}
	for _, p := range list {
		fmt.Printf("%s  %s %s", p.UUID, p.Name, p.Version)
		if p.Author != "" {
			fmt.Printf(" by %s", p.Author)
		}
		fmt.Printf("  (updated %s)\n", p.UpdatedAt.Format("2006-01-02 15:04"))
		fmt.Printf("    %d dungeon(s), %d mission(s), %d spawner(s), %d offer(s), %d prefab(s), %d NPC type(s)\n",
			p.RowCount("dunDungeons"), p.RowCount("missionTemplates"), p.RowCount("dunSpawners"),
			p.RowCount("agtOffers"), p.RowCount("dunPrefabs"), p.RowCount("invTypes"))
		if p.Rollback != nil {
			fmt.Printf("    restore point: %s, saved %s\n", p.Rollback.Version, p.Rollback.CreatedAt.Format("2006-01-02 15:04"))
		}
	}
	return nil
}

func runRollback(args []string) error {
	fs, cfg := newFlags("rollback")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("rollback needs a package UUID (see contentpkg list)")
	}
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	rep, err := contentpkg.Rollback(c, db, fs.Arg(0))
	if err != nil {
		return err
	}
	fmt.Printf("rolled back %s to %s: %d row(s) restored, %d added back, %d removed\n", rep.Name, rep.Version,
		contentpkg.Total(rep.Updated), contentpkg.Total(rep.Created), contentpkg.Total(rep.Removed))
	printReport(rep)
	if len(rep.TypeIDs) > 0 {
		fmt.Println("custom NPC types changed: restart the server")
	}
	return nil
}

func runUninstall(args []string) error {
	fs, cfg := newFlags("uninstall")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("uninstall needs a package UUID (see contentpkg list)")
	}
	db, err := openDB(*cfg)
	if err != nil {
		return err
	}
	defer db.Close()
	c, cancel := ctx()
	defer cancel()
	rep, err := contentpkg.Uninstall(c, db, fs.Arg(0))
	if err != nil {
		return err
	}
	fmt.Printf("uninstalled %s %s: %d row(s) removed\n", rep.Name, rep.Version, contentpkg.Total(rep.Removed))
	printReport(rep)
	if len(rep.TypeIDs) > 0 {
		fmt.Println("custom NPC types changed: restart the server")
	}
	return nil
}

func runSQL(args []string) error {
	fs, _ := newFlags("sql")
	out := fs.String("o", "", "output .sql file (default: stdout)")
	fs.Parse(args)
	if fs.NArg() != 1 {
		return fmt.Errorf("sql needs one package file")
	}
	pkg, err := readPackage(fs.Arg(0))
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := contentpkg.WriteSQL(&buf, pkg); err != nil {
		return err
	}
	if *out == "" {
		_, err = os.Stdout.Write(buf.Bytes())
		return err
	}
	return os.WriteFile(*out, buf.Bytes(), 0o644)
}
