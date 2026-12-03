package main

// Server-side triggers for client audio that shipped but never played: the voice lines on
// eveMessages rows the server never raised (res:/Sound/ui/voc/*.ogg), and the effects2 FX
// classes whose animations carry their own sounds (jump.py, jettison.py, anchoring.py,
// structures.py). The client-side half is server/character/clientpatches/*sfx.py.

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"time"

	"gurimoon/destiny"
	"gurimoon/marshal"
	evenet "gurimoon/net"
)

// voiceCueGap is the shortest interval between two copies of one cue on one connection. A
// weapon group running dry, a rack of lasers on one rock, or a ball taking several locks with it
// would otherwise stack the same voice line.
const voiceCueGap = 2 * time.Second

type voiceCueKey struct {
	c   *evenet.Conn
	key string
}

var (
	voiceCueMu   sync.Mutex
	voiceCueLast = map[voiceCueKey]time.Time{}
)

// voiceCue pushes a client message key (pushRemoteMessage) unless the same key went to the same
// connection less than voiceCueGap ago. dict must carry every %(name)s the row's text uses.
// Reports whether it sent.
func voiceCue(c *evenet.Conn, accountID int64, key string, dict map[string]marshal.PyRep) bool {
	if c == nil || c.IsClosed() {
		return false
	}
	now := time.Now()
	k := voiceCueKey{c: c, key: key}
	voiceCueMu.Lock()
	if last, ok := voiceCueLast[k]; ok && now.Sub(last) < voiceCueGap {
		voiceCueMu.Unlock()
		return false
	}
	voiceCueLast[k] = now
	if len(voiceCueLast) > 4096 {
		for old, at := range voiceCueLast {
			if now.Sub(at) >= voiceCueGap || old.c.IsClosed() {
				delete(voiceCueLast, old)
			}
		}
	}
	voiceCueMu.Unlock()
	pushRemoteMessage(c, accountID, key, dict)
	return true
}

// voiceCueModule is voiceCue for a row whose text names a module (NoCharges' %(launcher)s,
// the mining rows' %(modulename)s).
func voiceCueModule(c *evenet.Conn, accountID int64, key, param string, sqldb *sql.DB, modTypeID int64) bool {
	name := "Module"
	if sqldb != nil && modTypeID != 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		name = typeNameOrID(ctx, sqldb, modTypeID)
		cancel()
	}
	return voiceCue(c, accountID, key, map[string]marshal.PyRep{param: marshal.PyString{Value: name}})
}

// ballFXArgs is the 10-parameter OnSpecialFX tuple for an effect on one ball with no module,
// target or charge. targetID must be None: fxSequencer drops a trigger whose targetID has no ball.
func ballFXArgs(ballID uint32, guid string) []marshal.PyRep {
	return []marshal.PyRep{
		marshal.PyInt{Value: uint64(ballID)},
		marshal.PyNone{}, marshal.PyNone{}, marshal.PyNone{}, marshal.PyNone{},
		marshal.PyList{},
		marshal.PyString{Value: guid},
		marshal.PyInt{Value: 0}, marshal.PyInt{Value: 1}, marshal.PyInt{Value: 0},
	}
}

// broadcastBallFX plays guid on ballID for every pilot in the system who holds that ball. For
// balls no ship owns (structures); a ship's own FX goes through broadcastFXAction.
func broadcastBallFX(ss *destiny.SolarSystem, ballID uint32, guid string) int {
	args := ballFXArgs(ballID, guid)
	return eachPlayer(ss, func(p *destiny.Entity) bool {
		if p.Conn.IsClosed() || !p.KnowsBall(ballID) {
			return false
		}
		p.SendFXStamped(func(stamp uint32) error {
			return destiny.SendSimpleAction(p.Conn, globalNodeID, p.AccountID, stamp, "OnSpecialFX", args...)
		})
		return true
	})
}

// posStateFX plays the anchoring/online animation, and with it the deployables sound, for a
// structure whose slim posState went from old to new. PlayerOwnedStructure animates (and plays
// CT/POS onlineb, offlineb, disassemblyb) only from these FX; a slim change alone redraws it
// silently. The client sends StructureOnlined itself for a slave it watched onlining, and
// OnlineAnimation is a no-op the second time, so a tower and a slave are treated alike.
//
//	1 anchored             -> 0 unanchoring countdown : effects.AnchorLift
//	2 onlining / 4 online / 3 reinforced -> 1 anchored : effects.StructureOffline
//	anything but 3 or 4    -> 4 online                 : effects.StructureOnlined
func posStateFX(ss *destiny.SolarSystem, ballID uint32, old, new *int64) {
	if ss == nil || old == nil || new == nil || *old == *new {
		return
	}
	var guid string
	switch {
	case *old == 1 && *new == 0:
		guid = "effects.AnchorLift"
	case *new == 1 && (*old == 2 || *old == 3 || *old == 4):
		guid = "effects.StructureOffline"
	case *new == 4 && *old != 3:
		guid = "effects.StructureOnlined"
	default:
		return
	}
	broadcastBallFX(ss, ballID, guid)
}

// oldPosState reads a structure's posState from the system's stored slim before it is replaced.
func oldPosState(ss *destiny.SolarSystem, ballID uint32) *int64 {
	if ss == nil {
		return nil
	}
	slim, ok := ss.GetStarbaseSlim(ballID)
	if !ok || slim.PosState == nil {
		return nil
	}
	v := *slim.PosState
	return &v
}

// dsVoiceCue is voiceCue for the pilot behind ds; a no-op with no ship entity.
func dsVoiceCue(ds *destinyConn, key string, dict map[string]marshal.PyRep) bool {
	if ds == nil || ds.entity == nil {
		return false
	}
	return voiceCue(ds.entity.Conn, int64(ds.entity.AccountID), key, dict)
}

// miningStopVoice speaks why a mining laser shut itself down, from miningCycleLoop's stop reason:
// the asteroid ran dry, or the hold filled. The rows name mining drones, but their text and voice
// fit any mining module (%(modulename)s).
func miningStopVoice(c *evenet.Conn, accountID int64, sqldb *sql.DB, modTypeID int64, reason string) {
	switch {
	case strings.HasPrefix(reason, "asteroid depleted"):
		voiceCueModule(c, accountID, "MiningDronesDeactivatedAsteroidEmpty", "modulename", sqldb, modTypeID)
	case strings.HasPrefix(reason, "cargo full"):
		voiceCueModule(c, accountID, "MiningDronesDeactivatedCargoHoldFull", "modulename", sqldb, modTypeID)
	}
}

// droneMiningVoice speaks a mining drone's reason for heading home to the pilot controlling it.
func droneMiningVoice(master *destiny.Entity, droneName, key string) {
	if master == nil || master.Conn == nil {
		return
	}
	if droneName == "" {
		droneName = "Mining drone"
	}
	voiceCue(master.Conn, int64(master.AccountID), key, map[string]marshal.PyRep{
		"modulename": marshal.PyString{Value: droneName}})
}
