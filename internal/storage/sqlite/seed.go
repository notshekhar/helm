package sqlite

import "context"

// seed writes n rows into table, but only when it has none: once an
// operator has edited a table, a seed must never overwrite it. One
// connection serves the file, so the check and the writes can't race.
// table is always a constant.
func (db *DB) seed(ctx context.Context, table string, n int, put func(ctx context.Context, i int) error) (int, error) {
	written := 0
	err := db.Atomic(ctx, func(ctx context.Context) error {
		var empty bool
		if err := db.q(ctx).QueryRowContext(ctx, "select not exists (select 1 from "+table+")").Scan(&empty); err != nil || !empty {
			return err
		}
		for i := range n {
			if err := put(ctx, i); err != nil {
				return err
			}
			written++
		}
		return nil
	})
	return written, err
}
