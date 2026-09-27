package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ Pool *pgxpool.Pool }

func NewID() string { return uuid.NewString() }
func New(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 20
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = p.Ping(ctx); err != nil {
		p.Close()
		return nil, err
	}
	var elevated bool
	if err = p.QueryRow(ctx, `SELECT rolsuper OR rolbypassrls FROM pg_roles WHERE rolname=current_user`).Scan(&elevated); err != nil {
		p.Close()
		return nil, err
	}
	if elevated {
		p.Close()
		return nil, errors.New("application database role must not be superuser or BYPASSRLS; use coach_app")
	}
	return &Store{Pool: p}, nil
}
func (s *Store) WithOrg(ctx context.Context, org string, fn func(pgx.Tx) error) error {
	return s.WithIdentity(ctx, org, "", fn)
}
func (s *Store) WithIdentity(ctx context.Context, org, user string, fn func(pgx.Tx) error) error {
	if org != "" {
		if _, e := uuid.Parse(org); e != nil {
			return fmt.Errorf("invalid organization identifier")
		}
	}
	if user != "" {
		if _, e := uuid.Parse(user); e != nil {
			return fmt.Errorf("invalid user identifier")
		}
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT set_config('app.organization_id',$1,true),set_config('app.user_id',$2,true)`, org, user); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// WithAdmin runs platform-administration work such as indexing the shared global
// knowledge collection. Only trusted backend entry points may call it: no HTTP handler does.
func (s *Store) WithAdmin(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	if _, err = tx.Exec(ctx, `SELECT set_config('app.platform_admin','true',true)`); err != nil {
		return err
	}
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
