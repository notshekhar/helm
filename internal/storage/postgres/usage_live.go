package postgres

import (
	"context"
	"encoding/json/v2"
	"strconv"
	"time"

	"github.com/notshekhar/helm/internal/storage"
)

// UsageLive sums each upstream's minutes from since to now.
func (db *DB) UsageLive(ctx context.Context, since, now time.Time) ([]storage.UpstreamLive, error) {
	rows, err := db.q(ctx).Query(ctx, `select upstream, attempts, errors, ttft from usage_minute where minute >= $1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sums := storage.LiveSums{}
	for rows.Next() {
		var upstream string
		var attempts, errors int64
		var ttft []byte
		if err := rows.Scan(&upstream, &attempts, &errors, &ttft); err != nil {
			return nil, err
		}
		buckets, err := minuteBuckets(ttft)
		if err != nil {
			return nil, err
		}
		sums.Add(upstream, attempts, errors, buckets)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return sums.Rows(now.Sub(since).Minutes()), nil
}

// minuteBuckets reads a ttft column, {"<bucket>": n}.
func minuteBuckets(ttft []byte) (map[int]int64, error) {
	var raw map[string]int64
	if err := json.Unmarshal(ttft, &raw); err != nil {
		return nil, err
	}
	out := make(map[int]int64, len(raw))
	for k, n := range raw {
		b, err := strconv.Atoi(k)
		if err != nil {
			return nil, err
		}
		out[b] = n
	}
	return out, nil
}

// PruneMinutes drops usage_minute rows older than a week.
func (db *DB) PruneMinutes(ctx context.Context, now time.Time) error {
	_, err := db.q(ctx).Exec(ctx, `delete from usage_minute where minute < $1`, now.Add(-storage.MinuteRetention))
	return err
}
