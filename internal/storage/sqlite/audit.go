package sqlite

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"time"

	"github.com/notshekhar/helm/internal/audit"
	"github.com/notshekhar/helm/internal/storage"
)

func (db *DB) AppendAudit(ctx context.Context, e audit.Entry) error {
	before, err := jsonOrNull(e.Before)
	if err != nil {
		return err
	}
	after, err := jsonOrNull(e.After)
	if err != nil {
		return err
	}
	_, err = db.q(ctx).ExecContext(ctx, `insert into audit_log
		(at, operator_id, token_id, ip, user_agent, action, target, before, after, request_id)
		values (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		stamp(time.Now()), sqlNull(e.OperatorID), sqlNull(e.TokenID), e.IP, e.UserAgent, e.Action, e.Target, before, after, e.RequestID)
	return err
}

func jsonOrNull(v any) (sql.Null[string], error) {
	if v == nil {
		return sql.Null[string]{}, nil
	}
	body, err := json.Marshal(v, json.Deterministic(true))
	return sql.Null[string]{V: string(body), Valid: true}, err
}

func (db *DB) ListAudit(ctx context.Context, f audit.Filter) ([]audit.Entry, error) {
	rows, err := db.q(ctx).QueryContext(ctx, `select id, at, coalesce(operator_id, ''), coalesce(token_id, ''), ip, user_agent,
		action, target, before, after, request_id from audit_log
		where (?1 = '' or operator_id = ?1) and (?2 = '' or action = ?2) and (?3 = '' or target = ?3) and at >= ?4
		order by id desc limit ?5`, f.OperatorID, f.Action, f.Target, stamp(f.Since), storage.AuditLimit(f.Limit))
	return collect(rows, err, func(r *sql.Rows) (e audit.Entry, err error) {
		var before, after sql.Null[string]
		err = r.Scan(&e.ID, at(&e.At), &e.OperatorID, &e.TokenID, &e.IP, &e.UserAgent, &e.Action, &e.Target, &before, &after, &e.RequestID)
		if err == nil && before.Valid {
			err = json.Unmarshal([]byte(before.V), &e.Before)
		}
		if err == nil && after.Valid {
			err = json.Unmarshal([]byte(after.V), &e.After)
		}
		return e, err
	})
}
