package main

// The live half of evedb.MarketCounterpartyHook. A trade's resting-order owners are
// told of their fills by market.NotifyCounterparties whoever placed the matching order:
// a player through marketProxy or a rolebot calling evedb directly. Before this hook only
// marketProxy pushed them, so a bot buying from a player's sell order left the player's
// neocom balance stale (the journal showed the sale, the wallet did not move).

import (
	"database/sql"

	evedb "gurimoon/db"
	"gurimoon/esp"
	"gurimoon/server/market"
	"gurimoon/tick"
)

func init() {
	moduleBootHooks = append(moduleBootHooks, installMarketCounterpartyHook)
}

func installMarketCounterpartyHook(_ *sql.DB, sessReg *esp.SessionRegistry, _ *tick.Manager) {
	evedb.MarketCounterpartyHook = func(bid bool, typeID int64, fills []evedb.MarketFill) {
		market.NotifyCounterparties(sessReg, bid, typeID, fills)
	}
}
