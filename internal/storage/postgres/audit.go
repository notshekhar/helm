package postgres

import (
	"context"
	"encoding/json/v2"

	"github.com/jackc/pgx/v5"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/storage"
)

var _ audit.Store = (*DB)(nil)

// AppendAudit implements audit.Store.
func (db *DB) AppendAudit(ctx context.Context, e audit.Entry) error {
	before, err := jsonOrNil(e.Before)
	if err != nil {
		return err
	}
	after, err := jsonOrNil(e.After)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).Exec(ctx, `insert into audit_log
		(operator_id, token_id, ip, user_agent, action, target, before, after, request_id)
		values (nullif($1, ''), nullif($2, ''), $3, $4, $5, $6, $7, $8, $9)`,
		e.OperatorID, e.TokenID, e.IP, e.UserAgent, e.Action, e.Target, before, after, e.RequestID)
	return err
}

func jsonOrNil(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v, json.Deterministic(true))
}

// ListAudit implements audit.Store, newest first.
func (db *DB) ListAudit(ctx context.Context, f audit.Filter) ([]audit.Entry, error) {
	limit := storage.AuditLimit(f.Limit)
	rows, err := db.q(ctx).Query(ctx, `select id, at, coalesce(operator_id, ''), coalesce(token_id, ''), ip, user_agent,
		action, target, before, after, request_id from audit_log
		where ($1 = '' or operator_id = $1) and ($2 = '' or action = $2) and ($3 = '' or target = $3) and at >= $4
		order by id desc limit $5`, f.OperatorID, f.Action, f.Target, f.Since, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (audit.Entry, error) {
		var e audit.Entry
		var before, after []byte
		err := r.Scan(&e.ID, &e.At, &e.OperatorID, &e.TokenID, &e.IP, &e.UserAgent, &e.Action, &e.Target, &before, &after, &e.RequestID)
		if err == nil && before != nil {
			err = json.Unmarshal(before, &e.Before)
		}
		if err == nil && after != nil {
			err = json.Unmarshal(after, &e.After)
		}
		return e, err
	})
}
