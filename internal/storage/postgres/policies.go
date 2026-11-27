package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/storage"
)

const policyColumns = `p.name, p.version, p.body, p.note, coalesce(p.created_by, ''), p.created_at`

func scanPolicyVersions(rows pgx.Rows, err error) ([]storage.PolicyVersion, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (storage.PolicyVersion, error) {
		var v storage.PolicyVersion
		var body []byte // jsonb as written; scanned plain so pgx doesn't decode it
		err := row.Scan(&v.Name, &v.Version, &body, &v.Note, &v.CreatedBy, &v.CreatedAt)
		v.Body = body
		return v, err
	})
}

// PolicyHeads are the versions serving now, one per named policy.
func (db *DB) PolicyHeads(ctx context.Context) ([]storage.PolicyVersion, error) {
	return scanPolicyVersions(db.q(ctx).Query(ctx, `select `+policyColumns+`
		from policy_heads h join policies p using (name, version) order by p.name`))
}

// NamedPolicies are the heads parsed, for the snapshot.
func (db *DB) NamedPolicies(ctx context.Context) ([]*policy.Policy, error) {
	heads, err := db.PolicyHeads(ctx)
	if err != nil {
		return nil, err
	}
	return storage.ParseHeads(heads)
}

// PolicyVersions lists every saved version of one policy, newest first.
func (db *DB) PolicyVersions(ctx context.Context, name string) ([]storage.PolicyVersion, error) {
	return scanPolicyVersions(db.q(ctx).Query(ctx, `select `+policyColumns+`
		from policies p where p.name = $1 order by p.version desc`, name))
}

// SavePolicy stores body as the policy's next version and makes it the
// head. Two saves racing on one name: the second fails on the primary key
// rather than silently overwriting.
func (db *DB) SavePolicy(ctx context.Context, name string, body []byte, note, by string) (int64, error) {
	var version int64
	err := db.q(ctx).QueryRow(ctx, `insert into policies (name, version, body, note, created_by)
		select $1, coalesce(max(version), 0) + 1, $2, $3, nullif($4, '') from policies where name = $1
		returning version`, name, body, note, by).Scan(&version)
	if err != nil {
		return 0, err
	}
	return version, db.SetPolicyHead(ctx, name, version)
}

// SetPolicyHead points a policy at one of its saved versions — a save, or
// a rollback. A version that was never saved is not found.
func (db *DB) SetPolicyHead(ctx context.Context, name string, version int64) error {
	var exists bool
	q := db.q(ctx)
	if err := q.QueryRow(ctx, `select exists (select 1 from policies where name = $1 and version = $2)`, name, version).Scan(&exists); err != nil || !exists {
		return notFound(orNoRows(err))
	}
	_, err := q.Exec(ctx, `insert into policy_heads (name, version) values ($1, $2)
		on conflict (name) do update set version = excluded.version, updated_at = now()`, name, version)
	return err
}

// SeedPolicies saves bodies as version 1 of each policy, only when no
// policy has ever been saved.
func (db *DB) SeedPolicies(ctx context.Context, bodies [][]byte) (int, error) {
	written := 0
	err := db.Atomic(ctx, func(ctx context.Context) error {
		empty, err := db.lockEmpty(ctx, "policies")
		if err != nil || !empty {
			return err
		}
		for _, body := range bodies {
			p, err := policy.Parse(body)
			if err != nil {
				return err
			}
			if _, err := db.SavePolicy(ctx, p.Name, body, "seed", ""); err != nil {
				return err
			}
			written++
		}
		return nil
	})
	return written, err
}

// orNoRows is err, or pgx.ErrNoRows when a query found nothing.
func orNoRows(err error) error {
	if err == nil {
		return pgx.ErrNoRows
	}
	return err
}
