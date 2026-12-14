# Module seams

Overlay modules (`modules\<name>\`, built in with `go build -overlay` by `rebuild.ps1`) add files to
core packages. They never edit core files. Core gives them **seams**: package-level variables that
do nothing while left at their zero value, which a module sets or appends to from an `init()`.

Rules for every seam:

- **Nil or empty by default.** A module-free build (`rebuild.ps1 core`, or a module folder with a
  `.disabled` file) behaves exactly as stock.
- **Set from `init()`.** That runs before `main`, so the seam is in place before boot reads it.
- **Chain, don't overwrite**, when a seam is a single func that two modules might want. Keep the
  previous value and call it.
- **Prefix module file names** (`scc_*`, `paintshop_*`, ...). An overlay file whose name matches a
  core file silently replaces it.
- **Data outlives the module.** A module's tables stay when it is removed. Core must not depend on
  them, and the module must pick them up again when it comes back.

Each core variable's doc comment is the contract. This page is the index.

## Boot and RPC (`cmd/gurimoon`)

| Seam | File | What it does |
|---|---|---|
| `moduleBootHooks` | `modulehooks.go` | Called once at boot with the DB, session registry and tick manager. A hook logs and returns; it never stops boot. |
| `moduleServices` | `modulehooks.go` | Maps an RPC service name to a handler `func(*callCtx) error`. The service switch in `handlePacket` checks it only when no core case matches, just before it would answer "unhandled service". A module can add a service but cannot override a core one. |

A module service handler gets the same `callCtx` a bound call does (`cc.cs.Method`,
`cc.cs.ArgTuple`, `cc.charID`, `cc.stationID`, ...). It replies with `server.SendCallRsp` or
refuses with `refuseErr` / `server.SendCallException`. The client calls it with
`sm.RemoteSvc('<name>').<Method>(...)` and needs no service-list entry.

## Destiny (`destiny`)

| Seam | File | What it does |
|---|---|---|
| `SlimExtraKeys` | `notify.go` | Extra keys appended to every encoded slim item (SetState, AddBalls, OnSlimItemChange). Runs on hot paths, so no DB: read a cache. Must not repeat a core key. The client's SlimItem returns None for a missing key, so leaving a key out is always safe. |
| `CombatObserver` | `combatobserver.go` | Told about each hit and kill. |
| `StructureEntityFactory`, `StructureEntityRemoved` | `system.go` | Build and tear down module-owned structure entities. |
| `BumpsEnabled`, `BumpRestitution` | `collision.go` | Collision dials. |

To push a changed slim item to clients in range, call `broadcastSlimChange(ss, e.Slim)` (package
main) after the module's cache changes. Clients that load the ball later get the new keys from
SetState or AddBalls anyway.

## Client patches (`server/character`)

| Seam | File | What it does |
|---|---|---|
| `RegisterModuleClientPatch(name, source)` | `clientpatches.go` | Adds a Python patch that is pushed through `server.SendRemoteExecute` at the character list, after the embedded `clientpatches/*.py`. |

The source follows the embedded patches' rules:

- Python 2.3: no decorators, no generator expressions, no `with`, no conditional expressions.
- Spaces, not tabs.
- It defines `_gm_<name>()`, which returns 1 when it applied and 0 when the patch is already in
  place (relog in the same client process).

Overlays map only `.go` files, so a module keeps the Python in a Go raw string, and the Python
must not contain a backtick. server_settings `clientPatches.<name> = 0` stops the push for clients
that log in afterwards, the same as for embedded patches. A refused registration (bad name,
duplicate, no `_gm_<name>()`) is logged and returns false.

A module patch runs on every player's machine, and a module is Go code compiled into the server,
so only build in modules you trust. At startup the console lists any risky calls found in a
module patch's source (file writes, process or network modules, `exec`/`eval`) for a reviewer to
look at. Each login's `remote-exec` line in server.log names every patch sent, with a hash of its
code.

Do not send `OnRemoteExecute` yourself: `TestRemoteExecuteChokepoint` fails on any Go file, modules
included, that names it outside `server/remoteexec.go`.

## ESP admin panel (`esp`)

| Seam | File | What it does |
|---|---|---|
| `ModuleHandlers` | `esp.go` | Extra admin routes (path → handler), auth-wrapped. For modules outside package esp. |
| `ModuleNav` | `esp.go` | Sidebar sections. |
| `ModulePages` | `esp.go` | Page templates (`{{define "content"}}`) parsed with the panel layout. |
| `ModuleRender` | `esp.go` | Set by core: renders a `ModulePages` template. |
| `moduleServerRoutes` | `esp.go` | For modules that add files to package esp: reach `s.authMiddleware`, `s.render`, `s.db`. |

## IGB and Galnet (`esp`)

`moduleNewsRoutes`, `moduleGalnetTiles`, `moduleGalnetPanels`, `moduleCorpFacts`,
`moduleScopeStrips`, `moduleBillboardCaptions`, `CorpPortalSections`, `CorpPortalChartered`
(`igbmodule.go`, `galnet.go`). Each comment says where its output lands.

## Database and game rules (`db`, `server/...`)

Single-func hooks called by core when they are set. Each comment gives the contract.

- `db`: `CorpMembershipHook`, `IdentityChanged`, `LiveLocationHook`, `CorpRoleFilter`,
  `CorpRoleFilterApplies`, `RepackageCorpItemAllowed`, `ShareHolderRetireHook`, `SovChangeHook`,
  `SolarSystemRowChanged`, `AllianceRelationshipsChanged`, `GalnetPathTaken`,
  `MailboxSuppressed`, `SyntheticPilot`
- `server/gangsta`: `InstallModuleGang`, `ModuleGangCandidate`, `ModuleGangJoined`,
  `ModuleGangEvent`, `ModuleOwns`
- `server/lsc`: `ModuleChat`
- `server/slash`: `ModuleCommand`
- `server/posmgr`: `RunProcessCycle`, `ForcefieldChanged`
- `server/ram`: `StructureInRange`, `CorpHangarMayTake`
- `server/standing2`: `KillRightsProvider`

## Share market

The SCC exchange module (`modules\GM-SCCExchange-mod`) keeps open orders whose ISK and shares are in
escrow. It sets `db.ShareMarketInstalled = true` from `init()`. When it is false, boot runs
`db.ReleaseShareEscrow` (`db/shareescrow.go`): every open order is closed, ISK goes back to the
buyer (journal refType 42) and shares go back to the seller. Listings, trades and history stay
untouched for when the module returns.

## Paintshop

`modules\GM-Paintshop` uses `moduleBootHooks`, `moduleServices["paintshop"]`, `SlimExtraKeys`
(the `paint` key on ship slims), `RegisterModuleClientPatch("paintshop", ...)` and the ESP seams.
Without it, the station Paintshop service bit (131072) does nothing, as in the stock client. Its
`paintshop_jobs` table and the refType 1310 row stay in the DB.
