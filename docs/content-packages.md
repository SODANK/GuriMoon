# Content packages

A content package (`.gmpkg`) carries dungeons, mission templates, open-site spawners, agent
LP-store offers, dungeon editor prefabs and the custom NPC types they use from one server to
another. ESP **Admin > Content Packages**
(`/content/packages`, `esp/contentpkg.go`) and `cmd/contentpkg` both run package `contentpkg`.
The 3D editor has no export or import of its own: its **Export as package** and **Import
package** links open this page, as does **export as package** on an offer's page.

The pipeline covers the mission and offer layer and dungeon layouts with their logic, nothing
else. Anything an author can set on that content in ESP must travel in a package: a new column
or table there goes into `contentpkg/tables.go` (and, for a new kind of row, export, validate,
import, uninstall, `install.sql`, the review and the AUTO_INCREMENT list `counterTables` in
`contentpkg/ids.go`) in the same change. New text columns get the markup check by themselves.

## What a package holds

Picking a mission adds its dungeon and every template its `nextMissionID` chain reaches. Picking
a spawner adds its dungeon. Picking a dungeon also adds every spawner rule (`dunSpawners`) that
places it as an open site, unless **Bring each picked dungeon's spawner rules** is unticked
(`-dungeon-spawners=false`); a dungeon added only because a mission or spawner uses it brings no
rules. The catalog shows a dungeon's rule count, and the export preview names the rules that came
with the picked dungeons. A dungeon brings its rooms, objects (`dunObjects`), object loot
(`dunObjectLoot`) and Dungeon Logic triggers (`dunTriggers`). Every custom type (typeID 100000
and up) used by an object, loot row, trigger or mission comes along with its `invTypes` row,
`dgmTypeAttributes`, `dgmTypeEffects` and the NPC loot rows scoped to that type
(`npc_loot_entries`, `npc_loot_caps`), and so does any custom type that loot drops.

Picking an offer (`agtOffers`) brings its reward and cost lines (`agtOfferItems`). An offer names
no agent: who presents it is its corporation, faction and division allow-lists, which are base
data. The legacy `agtOffers.agentID` column is not carried.

Picking a prefab (`dunPrefabs`) brings its balls and their loot. The server stores a prefab as
one row whose `data` column is a JSON list of ball snapshots (`db.PrefabItem`); a package carries
each ball as a row of the `dunObjects` format instead (without `roomID`, positions relative to
the prefab's centre), plus the type name, category, group and radius the editor draws its ghost
with. Install folds the balls back into `data`, numbering them 1..n. A custom type a ball places
or drops comes along like any other.

### Missions and their dungeons

A package is self-contained: a mission's `dungeonVID` and a spawner's `dungeonVID` hold the key
of a dungeon in the same package (`"@d12"`), never an ID, and validation rejects one that names
no dungeon of the package or a `dungeonRoomIdx` past its rooms. Install writes the dungeons first
(rooms get `roomOrder` 1..n in package order, so `dungeonRoomIdx` keeps pointing at the same
room), then rewrites each key to the new dungeon ID. It never binds a mission to a dungeon that
was on the server already, so on a fresh server the missions work as soon as they are enabled.

- When the receiving server already has a dungeon with the same name, rooms and objects (from
  another package, or authored there), Check package warns: the package still installs its own
  copy and its missions and spawner rules use that copy.
- A mission whose dungeon was deleted on the exporting server is exported without one, with a
  warning naming it. Export and Check package both warn about missions that install but cannot
  run (`contentpkg/links.go`): a kill mission with no dungeon (agents never offer it), a dungeon
  with no rooms, and a `killTarget` mission whose target type no object of its dungeon places.
- Export preview and Check package show a table of every dungeon with the missions (and their
  start room) and spawner rules (sites, per-system cap, regions, security band, placement) that
  use it.

Not carried, by design: custom celestials and stargates (`customCelestials`, `customStargates`,
placed in a solar system), NPC belt spawns (`npcSpawn*`), agents and their division mission
weights (server setup, not content), and runtime state (`dunOpenSites`, mission instances, offer
notices).

## File layout

The file is a zip:

| Entry | Content |
|---|---|
| `manifest.json` | format, package UUID, name, version, author, description, created, build, contents, requires |
| `npcs/<key>-<slug>.json` | one custom type: `type`, `attributes`, `effects`, `loot`, `lootCaps` |
| `dungeons/<key>-<slug>.json` | one dungeon: `dungeon`, `rooms`, `objects`, `loot`, `triggers` |
| `missions/<key>-<slug>.json` | one mission template row |
| `spawners/<key>-<slug>.json` | one spawner row |
| `offers/<key>-<slug>.json` | one offer: `offer`, `items` |
| `prefabs/<key>-<slug>.json` | one prefab: `prefab`, `balls`, `loot` |
| `README.md` | optional text the admin sees before installing |

A format 1 package (written before format 2) also holds `install.sql`; see Format versions.

Each row is a JSON object of column values. A row with its own primary key carries a `$key`
instead of the ID: the table's prefix letter and the row's ID on the exporting server (`d12`,
`r40`, `o206123`, `n100005`), with `_N` added when a re-export would repeat a key. A column that
points at another row holds `"@<key>"`. Base game data (item types, factions, stations, regions,
NPC corporations, divisions) stays a plain ID; `requires` in the manifest lists every such ID
with its name on the exporting server.

| Prefix | Table | Prefix | Table |
|---|---|---|---|
| `d` | `dunDungeons` | `t` | `dunTriggers` |
| `r` | `dunRooms` | `m` | `missionTemplates` |
| `o` | `dunObjects` | `s` | `dunSpawners` |
| `l` | `dunObjectLoot` | `n` | `invTypes` (custom type) |
| `e` | `npc_loot_entries` | `a` | `agtOffers` |
| `p` | `dunPrefabs` | `b` | prefab ball |

## Validation

A package must match the format exactly; any deviation rejects the whole file before anything
is written. The column list per table, with each column's kind, range and nullability, is
`contentpkg/tables.go`; the rules are `contentpkg/validate.go` and the zip checks
`contentpkg/zip.go`.

- **Zip.** Only the entries in the table above, each item file listed once in the manifest and
  holding the key the manifest names. No other file, no traversal paths, no encryption, no
  compression other than store and deflate. The file is at most 16 MB, one entry unpacks to at
  most 16 MB and all of them to at most 32 MB (Go's zip reader holds every entry to its declared
  size, so a zip bomb stops there). A package is decoded in memory inside the server process,
  so these stay far below what the row limits allow; a full real export of 12 dungeons with 267
  objects unpacks to 0.5 MB.
- **JSON.** Unknown fields, repeated keys, data after the value and deep nesting reject.
  Numbers are read exactly.
- **Rows.** A column the format does not list rejects, including primary keys and the columns
  packages never carry (`invTypes.basePrice`, `marketGroupID`, `portionSize`,
  `chanceOfDuplicating`, `dunSpawners.lastDespawnAt`). Every value has the kind its column
  expects: whole numbers in range, finite decimals in range, text of bounded length with no
  control characters (newlines only in long text), one of the allowed words for enums.
- **Text markup.** The client renders briefings, agent conversation, transmissions, popups,
  offer and Show Info text as HTML, and a link or form there can call client services
  (`localsvc:`) or open outside sites. Package text may use display markup (`<font>`, `<b>`,
  `<br>`, ...) and links to `showinfo:`, `showrouteto:` and `res:` only. It rejects `localsvc:`,
  `javascript:` and other script schemes, any web address (`http://`, `https://`, `ftp://`, ...;
  `res://` is fine), `<form>`, `<input>`, `<script>`, `<iframe>`, `<style>` and similar tags,
  `on...` handlers, styles that load something, and links to any other scheme (`joinChannel:`,
  `fleet:`, `evemailto:`, ...) or to no scheme. Text is checked after HTML entities are decoded,
  so `&#108;ocalsvc:` is caught too. Content authored on this server may use any markup, but
  export refuses text a package may not carry, naming the row and column
  (`contentpkg/markup.go`).
- **References.** A reference column takes a package key, never a raw ID, so a package cannot
  touch rows already on the server. A room points at its own dungeon, an object, loot row or
  trigger only at rows of the same dungeon, an attribute or NPC loot row only at its own type.
  An offer line points at its own offer; a prefab ball's leash and a prefab loot row only at a
  ball of the same prefab.
  A typeID column takes a base typeID below 100000 or a custom type key of the package. NPC loot
  is scoped to its type (`npcGroupID` 0), and its shares per role add up to at most 1.
- **Limits.** Spawners keep at most 500 sites and 20 per system; per package at most 100
  dungeons, 500 missions, 100 spawners, 500 offers, 200 prefabs and 200 custom types; per dungeon
  at most 50 rooms, 3000 objects, 5000 loot rows and 1000 triggers; per offer at most 100 lines;
  per prefab at most 1000 balls and 2000 loot rows.
- **Manifest.** Format 1 or 2 (see below), a lower-case UUID, a version of letters, digits and `._+-`. The
  contents list must name every item and nothing else; `requires` must list exactly the base IDs
  the rows use.
- **install.sql** may not be in a format 2 package. In a format 1 package it must be byte for
  byte what this server generates from the JSON, so no file passes with a script that differs
  from its content.
- **Base data** (at install, against this server): every base type, faction, station, region,
  NPC corporation (`crpNPCCorporations`), division (`crpNPCDivisions`), dogma attribute and
  effect, custom type graphic and transmission icon must exist, and a custom
  type's group must be an NPC group (category 11). A name that differs from the exporting
  server's is only a warning.

Export runs the same validation, so a server never writes a package another server would reject.
A new column on a packaged table is left out of exports (with a warning) until it is added to
`contentpkg/tables.go`.

The checks prove a file is well formed and safe to write, not that its content is fair. **Check
package** lists what it pays out (largest mission ISK and LP, highest custom NPC bounty, the
lowest offer prices and any offer that hands out items for nothing, every item it can hand out,
live sites its spawners keep) for the admin to read before installing.

### Format versions

Every package is written as format 2. It adds the `offers/` and `prefabs/` folders and the
`corporations` and `divisions` lists of `requires`, and it ships no SQL: a script inside a traded
file is one a person might run by hand, so the script is generated where it is used (see
install.sql). Format 1 packages (no offers or prefabs, always with `install.sql`) are still
read. A server older than format 2 refuses a format 2 package with a clear message.

## Install, upgrade, uninstall

**Check package** runs the whole install in a transaction and rolls it back; its report is what
**Install** will do, down to the IDs. Install writes custom types first
(new typeIDs from `MAX(typeID) + 1` in the custom band), then dungeons (rooms get `roomOrder`
1..n in package order, so `dungeonRoomIdx` keeps pointing at the same room), then missions,
spawners, offers (each with its lines rewritten) and prefabs, then the late links
(`leashObjectID`, `nextMissionID`). By default new missions, spawners and offers install
disabled.

### IDs

Installed rows never take an ID the receiving server already uses; references inside the
package are rewritten to the new IDs. New rows land right after the server's own content, in
the author's order: a server with 50 dungeons installs a 30-dungeon package as dungeons 51 to
80, its missions after the server's missions, and so on for every table (`contentpkg/ids.go`).

- Export lists every kind in source ID order, and install sorts by key as well, so a file
  written in any order installs in the author's order. Rooms keep their play order instead
  (`roomOrder` 1..n), and so do offer lines and prefab balls.
- A rolled-back install (Check package, or an install that fails) puts each table's
  AUTO_INCREMENT counter back to where it stood, so checking a package any number of times
  leaves no gap and Install gets the IDs the check reported. A counter is never set below the
  table's largest ID plus one, so no ID that was ever committed is handed out twice.
- The check report and the install result list the IDs per kind ("dungeons 51–80").
- IDs are consecutive unless another session adds a row to the same table during the install,
  or the server already had a gap (rows deleted from the top of a table keep their IDs used).
  An uninstall leaves its IDs unused for the same reason: mission history, offer notices and
  open sites may still name them.
- Custom types take the next free typeIDs in the custom band (100000 and up), in source order.

The registry tables `contentPackages` and `contentPackageRows` record each installed package
and the row ID every key got. Installing a package whose UUID is installed upgrades it: rows
keep their IDs and their `enabled` state, new keys are added, keys the new version dropped are
deleted. A child row is reused only while it still belongs to the same parent. The preview warns
when an upgrade's name or author differs from the installed package. A spawner rule an upgrade,
rollback or uninstall removes goes with its site rows (`dunOpenSites`), as on the Dungeon Spawners
page; while one of its sites is uncleared the install is refused.

Before an upgrade the installed version is exported, as it is live (edits made since install
included), under its own UUID into `contentPackageSnapshots`, with its key-to-row-ID registry.
It holds only the rows the package owns: spawner rules added by hand on its dungeons are not
bundled into it, so a rollback never installs a second copy of them.
The newest 5 restore points per package are kept. **Roll back** on the Installed tab (or
`cmd/contentpkg rollback <uuid>`) installs the newest one as an upgrade and uses it up: rows the
current version added are deleted, changed rows get their saved values and `enabled` state back,
and rows the upgrade deleted come back under their old IDs while those are free. The same live
dungeon check as uninstall applies. When the package's missions or spawners point at a dungeon it
does not own, the restore point carries a copy of it and the upgrade preview warns. A package
that owns only custom types gets no restore point. Uninstall deletes the package's restore points.

Uninstall deletes exactly the registry's rows (an offer with its lines), limited to the package's own dungeons and custom
types. It is refused while a dungeon of the package has a mission instance or an uncleared open
site. A custom type still used by other content (offer lines and stored
prefabs included) stays and is reported. Templates and spawners
outside the package that use one of its dungeons are reported; they lose their dungeon.

After an install or uninstall through ESP the panel drops the type caches for the custom types it
touched. After `cmd/contentpkg import` restart the server so it loads new custom types.

## install.sql

`go run ./cmd/contentpkg sql -o install.sql package.gmpkg` writes a MySQL script for a server
without ESP or the command. It checks the package first and builds the script from its JSON;
never run SQL that came inside a package file. Comment lines carry no backslashes, since the
`mysql` client reads backslash commands such as `\!` (shell) outside string literals.

The script inserts every row with new IDs through
`LAST_INSERT_ID()`, builds each prefab's `data` with `CONCAT` around the new IDs of the custom
types it uses, links the late references, and records the registry rows so the panel can
uninstall it later. It is a fresh install only (no upgrade) and does not run the base-data
checks. Table names are lower-case, as in the `sql/` dumps.

## Command line

`cmd/contentpkg` runs the same code as the panel.

```sh
go run ./cmd/contentpkg catalog
go run ./cmd/contentpkg export -o outposts.gmpkg -missions 12,13 -offers 4 -prefabs 2 -name "Outposts" -version 1.0
go run ./cmd/contentpkg check outposts.gmpkg
go run ./cmd/contentpkg import -disabled outposts.gmpkg
go run ./cmd/contentpkg list
go run ./cmd/contentpkg rollback <uuid>
go run ./cmd/contentpkg uninstall <uuid>
go run ./cmd/contentpkg sql -o install.sql outposts.gmpkg
```

`export` takes `-dungeons`, `-missions`, `-spawners`, `-offers` and `-prefabs` (comma-separated
IDs, as `catalog` lists them), `-dungeon-spawners` (default true), `-name`, `-version`, `-author`, `-description`, `-readme FILE` and
`-uuid` (an installed package's UUID, to publish an upgrade of it). `check` and `import` take
`-disabled`. `sql` needs no database. Every other command takes `-config`, the server config
(default `config.json`) for the database settings.

## Tests

`go test ./contentpkg` checks the format without a database: a round trip of a package holding
every kind, format selection, rejected tampering and malformed rows, and the prefab conversion
against the server's own `db.PrefabItem`. `TestBallColsCoverObjectCols` fails when a `dunObjects`
column or snapshot field is not carried by prefabs. With `GURIMOON_TEST_DSN` set to a disposable
copy of a GuriMoon database, `TestIntegrationOfferPrefabCycle` also exports, installs, upgrades,
rolls back a bad upgrade and uninstalls an offer and a prefab.
