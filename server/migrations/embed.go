package migrations

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"sort"
)

//go:embed *.sql
var files embed.FS

func Apply(ctx context.Context, db *pgxpool.Pool) error {
	tx, e := db.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(5737281)`); e != nil {
		return e
	}
	var legacy bool
	e = tx.QueryRow(ctx, `SELECT to_regclass('audit_logs') IS NOT NULL OR EXISTS (
		SELECT 1 FROM pg_attribute WHERE attrelid = to_regclass('users') AND attname = 'is_active' AND NOT attisdropped
	)`).Scan(&legacy)
	if e != nil {
		return e
	}
	if legacy {
		return errors.New("Flask database detected: use a separate PostgreSQL database for Station")
	}
	if _, e = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations(version text PRIMARY KEY, checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); e != nil {
		return e
	}
	entries, e := files.ReadDir(".")
	if e != nil {
		return e
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, f := range entries {
		b, e := files.ReadFile(f.Name())
		if e != nil {
			return e
		}
		sum := sha256.Sum256(b)
		checksum := hex.EncodeToString(sum[:])
		var old string
		e = tx.QueryRow(ctx, `SELECT checksum FROM schema_migrations WHERE version=$1`, f.Name()).Scan(&old)
		if e == nil {
			if old != checksum {
				return fmt.Errorf("migration changed: %s", f.Name())
			}
			continue
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if _, e = tx.Exec(ctx, string(b)); e != nil {
			return fmt.Errorf("migration %s: %w", f.Name(), e)
		}
		if _, e = tx.Exec(ctx, `INSERT INTO schema_migrations(version,checksum) VALUES($1,$2)`, f.Name(), checksum); e != nil {
			return e
		}
	}
	return tx.Commit(ctx)
}
