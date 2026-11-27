package postgres

import "context"

// lockEmpty locks table against a concurrent seed for the rest of the
// transaction ctx carries, and reports whether it has no rows. A seed
// writes only into an empty table: once an operator has edited one, a
// seed must never overwrite it. table is always a constant.
func (db *DB) lockEmpty(ctx context.Context, table string) (bool, error) {
	q := db.q(ctx)
	if _, err := q.Exec(ctx, "lock table "+table+" in exclusive mode"); err != nil {
		return false, err
	}
	var empty bool
	err := q.QueryRow(ctx, "select not exists (select 1 from "+table+")").Scan(&empty)
	return empty, err
}
