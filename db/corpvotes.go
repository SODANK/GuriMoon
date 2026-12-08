package db

// Closing a vote case and applying its result.

import (
	"context"
	"database/sql"
	"fmt"
)

// VotingComplete reports whether every pilot whose ballot carries shares in corpID has voted
// on the case. A corporate stake, the treasury included, waits on that corporation's CEO; a
// holding no player can vote is not waited for.
func VotingComplete(ctx context.Context, db *sql.DB, voteCaseID, corpID int64) bool {
	holders, err := BeneficialShareHolders(ctx, db, corpID)
	if err != nil {
		return false
	}
	voted := map[int64]bool{}
	rows, err := db.QueryContext(ctx, `SELECT characterID FROM crpVotes WHERE voteCaseID = ?`, voteCaseID)
	if err != nil {
		return false
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			voted[id] = true
		}
	}
	rows.Close()
	if len(voted) == 0 {
		return false
	}
	for _, h := range holders {
		voter := h.HolderID
		if ShareOwnerKind(ctx, db, voter) != "character" {
			var ceo int64
			_ = db.QueryRowContext(ctx,
				`SELECT ceoID FROM corporation WHERE corporationID = ?`, h.HolderID).Scan(&ceo)
			if ShareOwnerKind(ctx, db, ceo) != "character" {
				continue
			}
			voter = ceo
		}
		if !voted[voter] {
			return false
		}
	}
	return true
}

// CloseVoteCase ends an open case at end. False when it had already closed.
func CloseVoteCase(ctx context.Context, db *sql.DB, voteCaseID, end int64) (bool, error) {
	res, err := db.ExecContext(ctx,
		`UPDATE crpVoteCases SET endDateTime = ? WHERE voteCaseID = ? AND endDateTime > ?`,
		end, voteCaseID, end)
	if err != nil {
		return false, fmt.Errorf("CloseVoteCase: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// VoteCaseRef names a vote case and its corporation.
type VoteCaseRef struct {
	VoteCaseID, CorpID int64
}

// ClosedVotesToApply lists closed cases the server has not yet tried to apply, no older than
// the 30 days a sanctioned action stays implementable. General votes carry no action and CEO
// votes have no implementation.
func ClosedVotesToApply(ctx context.Context, db *sql.DB, now int64) ([]VoteCaseRef, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT voteCaseID, corporationID FROM crpVoteCases
		 WHERE autoTried = 0 AND actedUpon = 0 AND endDateTime <= ? AND endDateTime > ?
		   AND voteType NOT IN (?, ?)`,
		now, now-sanctionedActionLifetime, VoteGeneral, VoteCEO)
	if err != nil {
		return nil, fmt.Errorf("ClosedVotesToApply: %w", err)
	}
	defer rows.Close()
	var out []VoteCaseRef
	for rows.Next() {
		var r VoteCaseRef
		if err := rows.Scan(&r.VoteCaseID, &r.CorpID); err != nil {
			return nil, fmt.Errorf("ClosedVotesToApply: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkVoteAutoTried records the server's one attempt; a refused action is left to the CEO.
func MarkVoteAutoTried(ctx context.Context, db *sql.DB, voteCaseID int64) error {
	_, err := db.ExecContext(ctx, `UPDATE crpVoteCases SET autoTried = 1 WHERE voteCaseID = ?`, voteCaseID)
	return err
}

// ClaimSanctionedAction takes the case for execution, so the CEO's click and the server
// cannot both run it. False when it is already taken.
func ClaimSanctionedAction(ctx context.Context, db *sql.DB, voteCaseID int64) (bool, error) {
	res, err := db.ExecContext(ctx,
		`UPDATE crpVoteCases SET actedUpon = 1 WHERE voteCaseID = ? AND actedUpon = 0`, voteCaseID)
	if err != nil {
		return false, fmt.Errorf("ClaimSanctionedAction: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ReleaseSanctionedAction undoes a claim whose action was refused.
func ReleaseSanctionedAction(ctx context.Context, db *sql.DB, voteCaseID int64) error {
	_, err := db.ExecContext(ctx, `UPDATE crpVoteCases SET actedUpon = 0 WHERE voteCaseID = ?`, voteCaseID)
	return err
}
