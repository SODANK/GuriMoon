package main

import (
	"database/sql"

	"gurimoon/esp"
	"gurimoon/tick"
)

// moduleBootHooks is appended to from init() by files in package main, core features and overlay
// modules alike. runModuleBootHooks calls each once at boot, after the tick manager and session
// registry exist. A hook must not stop the boot: log and return.
var moduleBootHooks []func(sqldb *sql.DB, sessReg *esp.SessionRegistry, tickMgr *tick.Manager)

func runModuleBootHooks(sqldb *sql.DB, sessReg *esp.SessionRegistry, tickMgr *tick.Manager) {
	for _, start := range moduleBootHooks {
		start(sqldb, sessReg, tickMgr)
	}
}

// moduleServices maps an RPC service name to an overlay module's handler. The service switch in
// handlePacket consults it only for a name no core case claims, just before it would refuse the
// call as unhandled, so a module adds a service without a core case and cannot shadow one.
// Register from init(); the map is empty in a module-free build. See docs/module-seams.md.
var moduleServices = map[string]func(cc *callCtx) error{}
