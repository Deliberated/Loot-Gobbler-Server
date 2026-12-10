package store

import (
	"context"
	"strings"
)

// CheaterReport is one member's report of a player as a cheater.
type CheaterReport struct {
	IGN     string
	By      int64
	ByIGN   string
	Reason  string
	Dungeon string
	At      int64 // epoch ms
}

// ReportCheater records a member's report of a player; an earlier report of theirs on the same player is replaced.
func ReportCheater(ctx context.Context, q Querier, r CheaterReport) error {
	_, err := q.ExecContext(ctx, `INSERT INTO cheater_reports (ign_lower, ign, user_id, reason, dungeon, at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (ign_lower, user_id) DO UPDATE SET ign = excluded.ign, reason = excluded.reason, dungeon = excluded.dungeon, at = excluded.at`,
		strings.ToLower(r.IGN), r.IGN, r.By, r.Reason, r.Dungeon, r.At)
	return err
}

// WithdrawCheaterReport takes a member's report of a player back; false if there was none.
func WithdrawCheaterReport(ctx context.Context, q Querier, ign string, by int64) (bool, error) {
	res, err := q.ExecContext(ctx, "DELETE FROM cheater_reports WHERE ign_lower = ? AND user_id = ?", strings.ToLower(ign), by)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ClearCheaterReports removes every report of a player (a moderator found them wrong); how many there were.
func ClearCheaterReports(ctx context.Context, q Querier, ign string) (int64, error) {
	res, err := q.ExecContext(ctx, "DELETE FROM cheater_reports WHERE ign_lower = ?", strings.ToLower(ign))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// CheaterReportsSince counts the reports a member made (or renewed) since a moment.
func CheaterReportsSince(ctx context.Context, q Querier, by, since int64) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT COUNT(*) FROM cheater_reports WHERE user_id = ? AND at >= ?", by, since).Scan(&n)
	return n, err
}

// CheaterReports lists every report, by reported player and newest first.
func CheaterReports(ctx context.Context, q Querier) ([]CheaterReport, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.ign, r.user_id, u.ign, r.reason, r.dungeon, r.at FROM cheater_reports r
		JOIN users u ON u.id = r.user_id ORDER BY r.ign_lower, r.at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CheaterReport
	for rows.Next() {
		var r CheaterReport
		if err := rows.Scan(&r.IGN, &r.By, &r.ByIGN, &r.Reason, &r.Dungeon, &r.At); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
