package main

// Applying a passed vote. The server does it once when voting closes (by the clock or because
// every ballot is in); a refused action stays on the Sanctionable Actions tab for the CEO.

import (
	"context"
	"database/sql"
	"errors"
	"log"

	evedb "gurimoon/db"
	"gurimoon/esp"
	"gurimoon/marshal"
	"gurimoon/server"
	"gurimoon/tick"
)

const voteSweepSeconds = 30

var (
	errVoteAlreadyApplied = errors.New("That action has already been implemented.")
	errVoteNotPassed      = errors.New("The vote did not pass.")
)

// startCorpVoteSweep applies votes that ran out their clock.
func startCorpVoteSweep(tickMgr *tick.Manager, sqldb *sql.DB, sessReg *esp.SessionRegistry) {
	tickMgr.RegisterPeriodic("corp-vote-sweep", voteSweepSeconds, func(uint64) bool {
		ctx := context.Background()
		due, err := evedb.ClosedVotesToApply(ctx, sqldb, int64(server.Win32TimeNow()))
		if err != nil {
			log.Printf("[votes] sweep: %v", err)
			return true
		}
		for _, v := range due {
			applyClosedVote(ctx, sqldb, sessReg, v.CorpID, v.VoteCaseID)
		}
		return true
	})
}

// closeVoteIfComplete ends a case as soon as every ballot that can be cast is in. voterID is
// told separately when they hold shares from outside the corporation.
func closeVoteIfComplete(ctx context.Context, sqldb *sql.DB, sessReg *esp.SessionRegistry,
	w evedb.VoteCaseWindow, caseID, voterID, voterCorpID int64) {
	if !evedb.VotingComplete(ctx, sqldb, caseID, w.CorpID) {
		return
	}
	// One tick back, so the case already reads as closed.
	end := int64(server.Win32TimeNow()) - 1
	closed, err := evedb.CloseVoteCase(ctx, sqldb, caseID, end)
	if err != nil || !closed {
		if err != nil {
			log.Printf("[votes] close case=%d: %v", caseID, err)
		}
		return
	}
	args := marshal.PyTuple{Items: []marshal.PyRep{
		marshal.PyInt{Value: uint64(w.CorpID)},
		marshal.PyInt{Value: uint64(caseID)},
		marshal.PyDict{Items: []marshal.DictEntry{
			chg("endDateTime", marshal.PyInt{Value: uint64(w.End)}, marshal.PyInt{Value: uint64(end)}),
		}},
	}}
	notifyCorp(sessReg, w.CorpID, "OnCorporationVoteCaseChanged", args)
	if voterCorpID != w.CorpID {
		server.NotifyCharacter(sessReg, voterID, "OnCorporationVoteCaseChanged", "clientID", args)
	}
	log.Printf("[votes] case=%d corp=%d closed early: all ballots in", caseID, w.CorpID)
	if w.VoteType != evedb.VoteGeneral && w.VoteType != evedb.VoteCEO {
		applyClosedVote(ctx, sqldb, sessReg, w.CorpID, caseID)
	}
}

// applyClosedVote makes the server's one attempt at a closed case.
func applyClosedVote(ctx context.Context, sqldb *sql.DB, sessReg *esp.SessionRegistry, corpID, caseID int64) {
	if err := evedb.MarkVoteAutoTried(ctx, sqldb, caseID); err != nil {
		log.Printf("[votes] case=%d: %v", caseID, err)
		return
	}
	switch err := implementSanctionedAction(ctx, sqldb, sessReg, corpID, caseID); {
	case err == nil:
		log.Printf("[votes] case=%d corp=%d applied", caseID, corpID)
	case errors.Is(err, errVoteNotPassed), errors.Is(err, errVoteAlreadyApplied):
	default:
		log.Printf("[votes] case=%d corp=%d not applied: %v", caseID, corpID, err)
		pushSanctionedAction(ctx, sqldb, sessReg, corpID, caseID)
	}
}

// implementSanctionedAction runs the winning option of a closed case. The returned error is
// shown to the CEO who asked (refuseErr).
func implementSanctionedAction(ctx context.Context, sqldb *sql.DB, sessReg *esp.SessionRegistry,
	corpID, caseID int64) (err error) {
	_, voteType, _, err := evedb.GetVoteCaseInfo(ctx, sqldb, caseID)
	if err != nil {
		return errors.New("Unknown vote case.")
	}
	_, param, _, p2, ok := evedb.WinningOption(ctx, sqldb, caseID)
	if !ok || !param.Valid || param.Int64 == 0 {
		return errVoteNotPassed
	}
	claimed, err := evedb.ClaimSanctionedAction(ctx, sqldb, caseID)
	if err != nil {
		return err
	}
	if !claimed {
		return errVoteAlreadyApplied
	}
	defer func() {
		if err != nil {
			if rerr := evedb.ReleaseSanctionedAction(ctx, sqldb, caseID); rerr != nil {
				log.Printf("[votes] release case=%d: %v", caseID, rerr)
			}
		}
	}()

	switch voteType {
	case evedb.VoteWar:
		// The winning option's parameter is the target ownerID. This is the only way a lone corporation
		// declares war; declareWar refuses an allied corporation, so a stale war vote dies here.
		war, werr := declareWar(ctx, sqldb, sessReg, corpID, corpID, param.Int64, false)
		if werr != nil {
			return werr
		}
		log.Printf("[votes] sanctioned war: corp=%d against=%d war=%d", corpID, param.Int64, war.WarID)
	case evedb.VoteShares:
		// The new shares land in the treasury, where management can
		// hand them out through the corp wallet's voucher.
		issue, ierr := evedb.IssueCorpShares(ctx, sqldb, corpID, param.Int64)
		if ierr != nil {
			log.Printf("[votes] share issue corp=%d: %v", corpID, ierr)
			return errors.New("Share creation failed.")
		}
		announceShareChange(ctx, sqldb, sessReg, corpID,
			[]evedb.ShareDelta{{HolderID: corpID, Old: issue.OldTreasury, New: issue.NewTreasury}},
			issue.OldTotal, issue.NewTotal)
	case evedb.VoteKickMember:
		target := param.Int64
		if isCorpCEO(ctx, sqldb, corpID, target) {
			return errors.New("The CEO cannot be expelled.")
		}
		conn, _ := charConnLookup(target)
		if kickToNPCCorp(ctx, sqldb, sessReg, target, corpID, conn) == 0 {
			return errors.New("Expulsion failed.")
		}
	case evedb.VoteItemLockdown:
		// The option is [title, itemID, typeID, stationID]; the item is re-checked because thirty days
		// can pass between the vote and its implementation.
		li, refusal, lerr := evedb.LockItem(ctx, sqldb, corpID, param.Int64, p2.Int64)
		if lerr != nil {
			log.Printf("[votes] lockdown corp=%d item=%d: %v", corpID, param.Int64, lerr)
			return errors.New("Lockdown failed.")
		}
		if refusal != "" {
			return &evedb.ClientMsgError{Key: refusal}
		}
		pushLockedItemChange(sessReg, li, true)
	case evedb.VoteItemUnlock:
		li, refusal, uerr := evedb.UnlockItem(ctx, sqldb, corpID, param.Int64)
		if uerr != nil {
			log.Printf("[votes] unlock corp=%d item=%d: %v", corpID, param.Int64, uerr)
			return errors.New("Unlock failed.")
		}
		if refusal != "" {
			return &evedb.ClientMsgError{Key: refusal}
		}
		pushLockedItemChange(sessReg, li, false)
	default:
		return errors.New("That sanctioned action type is not supported on this server yet.")
	}
	if merr := evedb.MarkSanctionedActionDone(ctx, sqldb, caseID, int64(server.Win32TimeNow())); merr != nil {
		log.Printf("[votes] mark done case=%d: %v", caseID, merr)
	}
	pushSanctionedAction(ctx, sqldb, sessReg, corpID, caseID)
	return nil
}

// pushSanctionedAction sends the whole row in add form: bco_sanctionedActions' update arm
// raises KeyError on a client that cached the list before this case closed.
func pushSanctionedAction(ctx context.Context, sqldb *sql.DB, sessReg *esp.SessionRegistry, corpID, caseID int64) {
	actions, err := evedb.GetCorpSanctionedActionRows(ctx, sqldb, corpID, int64(server.Win32TimeNow()))
	if err != nil {
		log.Printf("[votes] sanctioned rows corp=%d: %v", corpID, err)
		return
	}
	for _, a := range actions {
		if a.VoteCaseID != caseID {
			continue
		}
		cols, vals := a.Columns()
		change := marshal.PyDict{}
		for i, col := range cols {
			change.Items = append(change.Items, chg(col, marshal.PyNone{}, vals[i]))
		}
		notifyCorp(sessReg, corpID, "OnSanctionedActionChanged", marshal.PyTuple{Items: []marshal.PyRep{
			marshal.PyInt{Value: uint64(corpID)},
			marshal.PyInt{Value: uint64(caseID)},
			change,
		}})
		return
	}
}
