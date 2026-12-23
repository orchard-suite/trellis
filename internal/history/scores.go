package history

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/orchard-suite/trellis/internal/rubric"
)

// Keep stores a rubric's score as its day's, in place of the day's
// earlier one: one score per rubric per day, with its total, each
// category's points, and each criterion's state, measure, and points.
func (p *Postgres) Keep(ctx context.Context, s rubric.Score) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `INSERT INTO scores (rubric, day, version, hash, total, evidence, score) VALUES ($1, $2::date, $3, $4, $5, $6, $7)
ON CONFLICT (rubric, day) DO UPDATE SET version = EXCLUDED.version, hash = EXCLUDED.hash, total = EXCLUDED.total, evidence = EXCLUDED.evidence, score = EXCLUDED.score`,
		s.Rubric, s.Day, s.Version, s.Hash, s.Total, s.Evidence, data)
	return err
}

// Before is the rubric's newest score kept on a day before day, nil when
// none is.
func (p *Postgres) Before(ctx context.Context, id, day string) (*rubric.Score, error) {
	var data []byte
	err := p.pool.QueryRow(ctx, `SELECT score FROM scores WHERE rubric = $1 AND day < $2::date ORDER BY day DESC LIMIT 1`, id, day).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s rubric.Score
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("score of %s before %s: %w", id, day, err)
	}
	return &s, nil
}

// Days are the rubric's scores from since, a day, oldest first.
func (p *Postgres) Days(ctx context.Context, id, since string) ([]rubric.Score, error) {
	rows, err := p.pool.Query(ctx, `SELECT score FROM scores WHERE rubric = $1 AND day >= $2::date ORDER BY day`, id, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []rubric.Score{}
	for rows.Next() {
		var data []byte
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var s rubric.Score
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, fmt.Errorf("score of %s: %w", id, err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

var _ rubric.Keeper = (*Postgres)(nil)
