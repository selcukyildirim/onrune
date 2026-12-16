package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"onrune/internal/api"
	"time"
)

// RetentionSample scans only the oldest bounded slice of one tenant. Sessions
// without a matching ready audit head, explicit false flags, or an acceptable
// document size never leave PostgreSQL with their document attached.
func (s *Store) RetentionSample(ctx context.Context, tenant string, before time.Time, limit int) ([]api.RetentionSample, bool, error) {
	if tenant == "" || limit < 1 || limit > api.RetentionScanLimit {
		return nil, false, errors.New("invalid retention scope or limit")
	}
	samples := make([]api.RetentionSample, 0, limit)
	more := false
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, e := tx.Query(ctx, `
			WITH sample AS MATERIALIZED (
			 SELECT tenant,actor,id,version,document,updated_at
			 FROM onrune_sessions WHERE tenant=$1 AND updated_at<$2
			 ORDER BY updated_at,actor,id LIMIT $3
			)
			SELECT s.version, CASE WHEN a.state='ready'
				AND s.document->'Pending'='false'::jsonb
				AND s.document->'Failed'='false'::jsonb
				AND s.document->'Paused'='false'::jsonb
				AND COALESCE(s.document->'Operation','null'::jsonb)='null'::jsonb
				AND octet_length(s.document::text)<=262144
				AND NOT EXISTS (
				 SELECT 1 FROM onrune_transitions later WHERE later.tenant=s.tenant
				 AND later.actor=s.actor AND later.id=s.id AND later.version>s.version
				)
			THEN s.document ELSE NULL END
			FROM sample s LEFT JOIN onrune_transitions a
			 ON a.tenant=s.tenant AND a.actor=s.actor AND a.id=s.id AND a.version=s.version
			ORDER BY s.updated_at,s.actor,s.id`, tenant, before, limit+1)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			if len(samples) == limit {
				more = true
				break
			}
			var x api.RetentionSample
			if e = rows.Scan(&x.Version, &x.Document); e != nil {
				return e
			}
			samples = append(samples, x)
		}
		return rows.Err()
	})
	return samples, more, err
}

func (s *Store) RetentionReady(ctx context.Context) error {
	var ok bool
	err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onrune_schema WHERE version=3)
		AND has_table_privilege(current_user,'onrune_transitions','SELECT')`).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("retention preview missing schema or grants")
	}
	return nil
}
