package contentpkg

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// New rows get their IDs from each table's AUTO_INCREMENT counter, so a package lands right after
// the receiving server's own content: a server with 50 dungeons installs a 30-dungeon package as
// dungeons 51 to 80, in the order the author had them. Two things keep that neat:
//
//   - Rows install in source ID order (orderedPackage), whatever order the file lists them in.
//   - A dry run (Check package) or a failed install rolls back its rows, but InnoDB keeps the
//     counter it advanced. counterSnapshot and restore put it back, so the real install gets the
//     same IDs the check reported and leaves no gap. Counters are only ever put back to where
//     they stood before the transaction, never lowered past rows that exist, so no ID that was
//     ever committed is handed out twice.

// counterTables are the tables an install adds rows to through AUTO_INCREMENT.
var counterTables = []string{"dunDungeons", "dunRooms", "dunObjects", "dunObjectLoot", "dunTriggers",
	"missionTemplates", "dunSpawners", "npc_loot_entries", "agtOffers", "agtOfferItems", "dunPrefabs"}

// keyOrder splits a package key into its source ID and re-export suffix, for sorting.
func keyOrder(key string) (int64, int64) {
	if len(key) < 2 {
		return 0, 0
	}
	num, suffix, _ := strings.Cut(key[1:], "_")
	n, _ := strconv.ParseInt(num, 10, 64)
	s, _ := strconv.ParseInt(suffix, 10, 64)
	return n, s
}

func keyLess(a, b string) bool {
	an, as := keyOrder(a)
	bn, bs := keyOrder(b)
	if an != bn {
		return an < bn
	}
	return as < bs
}

// orderedPackage returns a copy of p whose items, and the objects, loot and triggers of each
// dungeon, are in source ID order. Rooms keep the package's order: it is their play order.
// Offer lines and prefab balls keep theirs too.
func orderedPackage(p *Package) *Package {
	q := *p
	q.Types = append([]CustomType(nil), p.Types...)
	sort.SliceStable(q.Types, func(i, j int) bool { return keyLess(q.Types[i].Type.Key(), q.Types[j].Type.Key()) })
	q.Dungeons = make([]Dungeon, len(p.Dungeons))
	for i, d := range p.Dungeons {
		d.Objects = sortedRows(d.Objects)
		d.Loot = sortedRows(d.Loot)
		d.Triggers = sortedRows(d.Triggers)
		q.Dungeons[i] = d
	}
	sort.SliceStable(q.Dungeons, func(i, j int) bool { return keyLess(q.Dungeons[i].Dungeon.Key(), q.Dungeons[j].Dungeon.Key()) })
	q.Missions = sortedRows(p.Missions)
	q.Spawners = sortedRows(p.Spawners)
	q.Offers = append([]Offer(nil), p.Offers...)
	sort.SliceStable(q.Offers, func(i, j int) bool { return keyLess(q.Offers[i].Offer.Key(), q.Offers[j].Offer.Key()) })
	q.Prefabs = append([]Prefab(nil), p.Prefabs...)
	sort.SliceStable(q.Prefabs, func(i, j int) bool { return keyLess(q.Prefabs[i].Prefab.Key(), q.Prefabs[j].Prefab.Key()) })
	return &q
}

func sortedRows(rows []Row) []Row {
	out := append([]Row(nil), rows...)
	sort.SliceStable(out, func(i, j int) bool { return keyLess(out[i].Key(), out[j].Key()) })
	return out
}

// counterSnapshot reads the next AUTO_INCREMENT value of every counter table.
func counterSnapshot(ctx context.Context, db *sql.DB) map[string]int64 {
	out := map[string]int64{}
	rows, err := db.QueryContext(ctx, `
		SELECT TABLE_NAME, AUTO_INCREMENT FROM information_schema.TABLES
		 WHERE TABLE_SCHEMA = DATABASE() AND AUTO_INCREMENT IS NOT NULL`)
	if err != nil {
		return out
	}
	defer rows.Close()
	want := map[string]string{}
	for _, t := range counterTables {
		want[strings.ToLower(t)] = t
	}
	for rows.Next() {
		var name string
		var next int64
		if rows.Scan(&name, &next) == nil {
			if t, ok := want[strings.ToLower(name)]; ok {
				out[t] = next
			}
		}
	}
	return out
}

// restoreCounters puts the counters back to a snapshot after a rolled-back install. InnoDB never
// sets a counter below the table's largest ID plus one, so rows another session committed
// meanwhile keep theirs.
func restoreCounters(ctx context.Context, db *sql.DB, before map[string]int64, rep *Report) {
	if len(before) == 0 {
		return
	}
	now := counterSnapshot(ctx, db)
	conn, err := db.Conn(ctx)
	if err != nil {
		return
	}
	defer conn.Close()
	// ALTER waits for open transactions on the table; a busy server just keeps the gap.
	_, _ = conn.ExecContext(ctx, `SET SESSION lock_wait_timeout = 5`)
	var failed []string
	for _, t := range counterTables {
		b, ok := before[t]
		if !ok || now[t] <= b {
			continue
		}
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s AUTO_INCREMENT = %d", t, b)); err != nil {
			failed = append(failed, t)
		}
	}
	if len(failed) > 0 && rep != nil {
		rep.warn("could not reset the ID counter of %s; the next rows there skip a few IDs", strings.Join(failed, ", "))
	}
}

// IDRanges describes the IDs the installed rows have on this server, per kind, with runs of
// consecutive IDs collapsed: "dungeons 51–80".
func (r *Report) IDRanges() []string {
	var out []string
	add := func(kind string, ids []int64) {
		if len(ids) == 0 {
			return
		}
		ids = append([]int64(nil), ids...)
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		var parts []string
		for i := 0; i < len(ids); {
			j := i
			for j+1 < len(ids) && ids[j+1] == ids[j]+1 {
				j++
			}
			if j == i {
				parts = append(parts, strconv.FormatInt(ids[i], 10))
			} else {
				parts = append(parts, fmt.Sprintf("%d–%d", ids[i], ids[j]))
			}
			i = j + 1
		}
		out = append(out, kind+" "+strings.Join(parts, ", "))
	}
	named := func(n []NamedID) []int64 {
		ids := make([]int64, len(n))
		for i, x := range n {
			ids[i] = x.ID
		}
		return ids
	}
	add("custom types", r.TypeIDs)
	add("dungeons", named(r.Dungeons))
	add("missions", named(r.Missions))
	add("spawners", named(r.Spawners))
	add("offers", named(r.Offers))
	add("prefabs", named(r.Prefabs))
	return out
}
