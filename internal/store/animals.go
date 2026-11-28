package store

import "context"

// VoteAnimal records a member's vote for the guild's caravan animal in a vote period (a later vote replaces it).
func VoteAnimal(ctx context.Context, q Querier, guild string, period, userID int64, animal int, now int64) error {
	_, err := q.ExecContext(ctx, `INSERT INTO animal_votes (guild, period, user_id, animal, at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (guild, period, user_id) DO UPDATE SET animal = excluded.animal, at = excluded.at`,
		guild, period, userID, animal, now)
	return err
}

// AnimalVotes gives a guild's votes per vote period (by its start): per animal how many, and each voter's animal.
func AnimalVotes(ctx context.Context, q Querier, guild string) (map[int64]map[int64]int, error) {
	rows, err := q.QueryContext(ctx, "SELECT period, user_id, animal FROM animal_votes WHERE guild = ?", guild)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[int64]int{}
	for rows.Next() {
		var period, user int64
		var animal int
		if err := rows.Scan(&period, &user, &animal); err != nil {
			return nil, err
		}
		if out[period] == nil {
			out[period] = map[int64]int{}
		}
		out[period][user] = animal
	}
	return out, rows.Err()
}
