package store

import (
	"context"
	"fmt"
	"time"
)

// Prune deletes a bounded batch of old events only when every delivery is terminal,
// the latest attempt is older than cutoff and no live idempotency key exists.
// A dry run performs the same selection and locking but rolls the transaction back.
func (s Store) Prune(ctx context.Context, cutoff time.Time, limit int, dryRun bool) (int, error) {
	if limit < 1 || limit > 1000 {
		return 0, fmt.Errorf("batch size must be 1..1000")
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT e.id FROM events e WHERE e.created_at < $1
 AND NOT EXISTS (SELECT 1 FROM idempotency_keys k WHERE k.event_id=e.id AND k.expires_at>now())
 AND NOT EXISTS (SELECT 1 FROM deliveries d WHERE d.event_id=e.id AND d.status NOT IN ('succeeded','failed'))
 AND NOT EXISTS (SELECT 1 FROM deliveries d JOIN delivery_attempts a ON a.delivery_id=d.id WHERE d.event_id=e.id AND a.created_at >= $1)
 ORDER BY e.created_at LIMIT $2 FOR UPDATE OF e SKIP LOCKED`, cutoff, limit)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, id := range ids {
		// Prevent a concurrent retry from changing a delivery while it is inspected/deleted.
		locked, err := tx.Query(ctx, `SELECT id FROM deliveries WHERE event_id=$1 FOR UPDATE`, id)
		if err != nil {
			return 0, err
		}
		for locked.Next() {
		}
		err = locked.Err()
		locked.Close()
		if err != nil {
			return 0, err
		}
		var eligible bool
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT 1 FROM deliveries d WHERE d.event_id=$1 AND d.status NOT IN ('succeeded','failed')) AND NOT EXISTS(SELECT 1 FROM deliveries d JOIN delivery_attempts a ON a.delivery_id=d.id WHERE d.event_id=$1 AND a.created_at >= $2) AND NOT EXISTS(SELECT 1 FROM idempotency_keys WHERE event_id=$1 AND expires_at>now())`, id, cutoff).Scan(&eligible)
		if err != nil {
			return 0, err
		}
		if !eligible {
			continue
		}
		for _, q := range []string{`DELETE FROM delivery_attempts WHERE delivery_id IN (SELECT id FROM deliveries WHERE event_id=$1)`, `DELETE FROM deliveries WHERE event_id=$1`, `DELETE FROM idempotency_keys WHERE event_id=$1`, `DELETE FROM events WHERE id=$1`} {
			if _, err = tx.Exec(ctx, q, id); err != nil {
				return 0, err
			}
		}
		count++
	}
	if dryRun {
		return count, nil
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return count, nil
}
