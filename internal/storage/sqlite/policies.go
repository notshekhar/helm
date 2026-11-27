package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/notshekhar/helm/internal/policy"
	"github.com/notshekhar/helm/internal/storage"
)

const policyColumns = `p.name, p.version, p.body, p.note, coalesce(p.created_by, ''), p.created_at`

func scanPolicyVersion(r *sql.Rows) (v storage.PolicyVersion, err error) {
	var body string // text, kept byte for byte
	err = r.Scan(&v.Name, &v.Version, &body, &v.Note, &v.CreatedBy, at(&v.CreatedAt))
	v.Body = []byte(body)
	return v, err
}

func (db *DB) PolicyHeads(ctx context.Context) ([]storage.PolicyVersion, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select `+policyColumns+`
		from policy_heads h join policies p on p.name = h.name and p.version = h.version order by p.name`)
	return collect(rows, err, scanPolicyVersion)
}

func (db *DB) NamedPolicies(ctx context.Context) ([]*policy.Policy, error) {
	heads, err := db.PolicyHeads(ctx)
	if err != nil {
		return nil, err
	}
	return storage.ParseHeads(heads)
}

func (db *DB) PolicyVersions(ctx context.Context, name string) ([]storage.PolicyVersion, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select `+policyColumns+`
		from policies p where p.name = ? order by p.version desc`, name)
	return collect(rows, err, scanPolicyVersion)
}

// SavePolicy stores the next version and makes it the head, in one
// transaction so the two never part.
func (db *DB) SavePolicy(ctx context.Context, name string, body []byte, note, by string) (int64, error) {
	var version int64
	err := db.Atomic(ctx, func(ctx context.Context) error {
		err := db.q(ctx).QueryRowContext(ctx, `insert into policies (name, version, body, note, created_by, created_at)
			select ?1, coalesce(max(version), 0) + 1, ?2, ?3, ?4, ?5 from policies where name = ?1
			returning version`, name, string(body), note, sqlNull(by), stamp(time.Now())).Scan(&version)
		if err != nil {
			return err
		}
		return db.SetPolicyHead(ctx, name, version)
	})
	return version, err
}

func (db *DB) SetPolicyHead(ctx context.Context, name string, version int64) error {
	var exists bool
	q := db.q(ctx)
	if err := q.QueryRowContext(ctx, `select exists (select 1 from policies where name = ? and version = ?)`, name, version).Scan(&exists); err != nil || !exists {
		return notFound(orNoRows(err))
	}
	_, err := q.ExecContext(ctx, `insert into policy_heads (name, version) values (?, ?)
		on conflict (name) do update set version = excluded.version`, name, version)
	return err
}

func (db *DB) SeedPolicies(ctx context.Context, bodies [][]byte) (int, error) {
	return db.seed(ctx, "policies", len(bodies), func(ctx context.Context, i int) error {
		p, err := policy.Parse(bodies[i])
		if err != nil {
			return err
		}
		_, err = db.SavePolicy(ctx, p.Name, bodies[i], "seed", "")
		return err
	})
}
