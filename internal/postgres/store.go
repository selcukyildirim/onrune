package postgres

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"onrune/internal/api"
)

//go:embed 001_initial.sql
var initial string

//go:embed 002_releases.sql
var releases string

//go:embed 003_retention.sql
var retention string

type Store struct{ Pool *pgxpool.Pool }

func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, e := pgxpool.ParseConfig(dsn)
	if e != nil {
		return nil, e
	}
	if cfg.MaxConns > 20 {
		cfg.MaxConns = 20
	}
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		return nil, e
	}
	if e = p.Ping(ctx); e != nil {
		p.Close()
		return nil, e
	}
	return &Store{p}, nil
}
func (s *Store) Migrate(ctx context.Context) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(2199052051)"); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS onrune_schema (version integer PRIMARY KEY)"); e != nil {
			return e
		}
		for n, migration := range []string{initial, releases, retention} {
			version := n + 1
			var exists bool
			if e := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM onrune_schema WHERE version=$1)", version).Scan(&exists); e != nil {
				return e
			}
			if exists {
				continue
			}
			if _, e := tx.Exec(ctx, migration); e != nil {
				return e
			}
			if _, e := tx.Exec(ctx, "INSERT INTO onrune_schema VALUES ($1)", version); e != nil {
				return e
			}
		}
		return nil
	})
}
func status(v *api.State) string {
	if v.Pending {
		return "pending"
	}
	if v.Failed {
		return "review"
	}
	return "ready"
}
func audit(ctx context.Context, tx pgx.Tx, id api.Identity, v *api.State) error {
	_, e := tx.Exec(ctx, "INSERT INTO onrune_transitions(tenant,actor,id,version,state) VALUES($1,$2,$3,$4,$5)", id.Tenant, id.User, v.ID, v.Version, status(v))
	return e
}
func (s *Store) Create(ctx context.Context, id api.Identity, v *api.State) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		_, e := tx.Exec(ctx, "INSERT INTO onrune_sessions(tenant,actor,id,version,document) VALUES($1,$2,$3,$4,$5)", id.Tenant, id.User, v.ID, v.Version, b)
		var p *pgconn.PgError
		if errors.As(e, &p) && p.Code == "23505" {
			return api.ErrConflict
		}
		if e != nil {
			return e
		}
		return audit(ctx, tx, id, v)
	})
}
func (s *Store) Get(ctx context.Context, id api.Identity, k string) (*api.State, error) {
	var b []byte
	e := s.Pool.QueryRow(ctx, "SELECT document FROM onrune_sessions WHERE tenant=$1 AND actor=$2 AND id=$3", id.Tenant, id.User, k).Scan(&b)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, api.ErrMissing
	}
	if e != nil {
		return nil, e
	}
	return api.Decode(b)
}
func (s *Store) Save(ctx context.Context, id api.Identity, v *api.State, expected int64) error {
	if v.Version != expected+1 {
		return api.ErrConflict
	}
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		tag, e := tx.Exec(ctx, "UPDATE onrune_sessions SET version=$4,document=$5,updated_at=statement_timestamp() WHERE tenant=$1 AND actor=$2 AND id=$3 AND version=$6", id.Tenant, id.User, v.ID, v.Version, b, expected)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return api.ErrConflict
		}
		return audit(ctx, tx, id, v)
	})
}

// Ready checks the schema using the same connection and permissions as serving.
func (s *Store) Ready(ctx context.Context) error {
	var v int
	if e := s.Pool.QueryRow(ctx, "SELECT version FROM onrune_schema WHERE version=1").Scan(&v); e != nil {
		return e
	}
	var grants bool
	e := s.Pool.QueryRow(ctx, `SELECT
		has_table_privilege(current_user, 'onrune_sessions', 'SELECT')
		AND has_table_privilege(current_user, 'onrune_sessions', 'INSERT')
		AND has_table_privilege(current_user, 'onrune_sessions', 'UPDATE')
		AND has_table_privilege(current_user, 'onrune_transitions', 'INSERT')`).Scan(&grants)
	if e != nil {
		return e
	}
	if !grants {
		return errors.New("state role missing required permissions")
	}
	return nil
}
