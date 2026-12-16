package postgres

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"onrune/internal/api"
)

func (s *Store) ReleaseHead(ctx context.Context, tenant, project string) (api.ReleaseHead, error) {
	var h api.ReleaseHead
	e := s.Pool.QueryRow(ctx, `SELECT revision,generation FROM onrune_release_heads WHERE tenant=$1 AND project=$2`, tenant, project).Scan(&h.Revision, &h.Generation)
	if errors.Is(e, pgx.ErrNoRows) {
		e = api.ErrMissing
	}
	return h, e
}
func (s *Store) ReleaseRevision(ctx context.Context, tenant, project, revision string) (api.ReleaseRevision, error) {
	x := api.ReleaseRevision{ID: revision}
	e := s.Pool.QueryRow(ctx, `SELECT document FROM onrune_release_revisions WHERE tenant=$1 AND project=$2 AND revision=$3`, tenant, project, revision).Scan(&x.Document)
	if errors.Is(e, pgx.ErrNoRows) {
		e = api.ErrMissing
	}
	return x, e
}
func (s *Store) ReleaseHistory(ctx context.Context, tenant, project string) ([]api.ReleaseEvent, error) {
	rows, e := s.Pool.Query(ctx, `SELECT revision,generation,actor,operation,recorded_at FROM onrune_release_events WHERE tenant=$1 AND project=$2 ORDER BY generation DESC LIMIT 25`, tenant, project)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []api.ReleaseEvent{}
	for rows.Next() {
		var x api.ReleaseEvent
		if e = rows.Scan(&x.Revision, &x.Generation, &x.Actor, &x.Operation, &x.At); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) ActivateRelease(ctx context.Context, id api.Identity, project string, base api.ReleaseRevision, expected int64, target api.ReleaseRevision, op string) (api.ReleaseHead, error) {
	var h api.ReleaseHead
	e := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		archive := func(x api.ReleaseRevision) error {
			_, e := tx.Exec(ctx, `INSERT INTO onrune_release_revisions(tenant,project,revision,document) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, id.Tenant, project, x.ID, x.Document)
			return e
		}
		if e := archive(base); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO onrune_release_heads(tenant,project,revision,generation) VALUES($1,$2,$3,0) ON CONFLICT DO NOTHING`, id.Tenant, project, base.ID); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `SELECT revision,generation FROM onrune_release_heads WHERE tenant=$1 AND project=$2 FOR UPDATE`, id.Tenant, project).Scan(&h.Revision, &h.Generation); e != nil {
			return e
		}
		if h.Generation != expected {
			return api.ErrConflict
		}
		if op == "publish" {
			if e := archive(target); e != nil {
				return e
			}
		} else {
			var found bool
			if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onrune_release_revisions WHERE tenant=$1 AND project=$2 AND revision=$3)`, id.Tenant, project, target.ID).Scan(&found); e != nil {
				return e
			}
			if !found {
				return api.ErrMissing
			}
		}
		if h.Revision == target.ID {
			return nil
		}
		h.Revision = target.ID
		h.Generation++
		if _, e := tx.Exec(ctx, `UPDATE onrune_release_heads SET revision=$3,generation=$4 WHERE tenant=$1 AND project=$2`, id.Tenant, project, h.Revision, h.Generation); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `INSERT INTO onrune_release_events(tenant,project,revision,generation,actor,operation) VALUES($1,$2,$3,$4,$5,$6)`, id.Tenant, project, h.Revision, h.Generation, id.User, op)
		return e
	})
	return h, e
}

func (s *Store) ReleasesReady(ctx context.Context) error {
	var ok bool
	e := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM onrune_schema WHERE version=2)
  AND has_table_privilege(current_user,'onrune_release_revisions','SELECT')
  AND has_table_privilege(current_user,'onrune_release_revisions','INSERT')
  AND has_table_privilege(current_user,'onrune_release_heads','SELECT')
  AND has_table_privilege(current_user,'onrune_release_heads','INSERT')
  AND has_table_privilege(current_user,'onrune_release_heads','UPDATE')
  AND has_table_privilege(current_user,'onrune_release_events','SELECT')
  AND has_table_privilege(current_user,'onrune_release_events','INSERT')`).Scan(&ok)
	if e != nil {
		return e
	}
	if !ok {
		return errors.New("release store missing schema or grants")
	}
	return nil
}
