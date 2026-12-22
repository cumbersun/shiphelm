/**
 * @file apps/local-gateway/internal/conversation/store/store.go
 * @module local-gateway/conversation/store
 * @description 打开、校验和迁移 conversation-v1 SQLite，并通过单 writer goroutine 串行化写事务。
 * @owner Snow-Web3-BE
 */
package store

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"

	_ "modernc.org/sqlite"
)

type writeRequest struct {
	ctx  context.Context
	fn   func(*sql.Tx) error
	done chan error
}

type Store struct {
	db        *sql.DB
	writes    chan writeRequest
	stop      chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
}

func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create store directory: %w", err)
	}
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("protect store directory: %w", err)
	}
	dsnURL := &url.URL{Scheme: "file", Path: path}
	query := dsnURL.Query()
	for _, pragma := range []string{"foreign_keys(1)", "busy_timeout(5000)", "synchronous(FULL)", "wal_autocheckpoint(1000)"} {
		query.Add("_pragma", pragma)
	}
	dsnURL.RawQuery = query.Encode()
	db, err := sql.Open("sqlite", dsnURL.String())
	if err != nil {
		return nil, err
	}
	cleanup := func(openErr error) (*Store, error) {
		_ = db.Close()
		return nil, openErr
	}
	if _, err = db.ExecContext(ctx, `PRAGMA journal_mode = WAL`); err != nil {
		return cleanup(fmt.Errorf("enable WAL: %w", err))
	}
	var check string
	if err = db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&check); err != nil {
		return cleanup(fmt.Errorf("sqlite quick_check: %w", err))
	}
	if check != "ok" {
		return cleanup(fmt.Errorf("sqlite quick_check: %s", check))
	}
	if err = migrate(ctx, db); err != nil {
		return cleanup(err)
	}
	if err = os.Chmod(path, 0o600); err != nil {
		return cleanup(fmt.Errorf("protect database: %w", err))
	}
	db.SetMaxOpenConns(4)
	s := &Store{db: db, writes: make(chan writeRequest), stop: make(chan struct{}), closed: make(chan struct{})}
	go s.writer()
	return s, nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if version > schemaVersion {
		return fmt.Errorf("sqlite schema version %d is newer than supported %d", version, schemaVersion)
	}
	if version == 0 {
		if _, err := tx.ExecContext(ctx, schemaV1); err != nil {
			return fmt.Errorf("migrate sqlite schema v1: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
			return err
		}
	}
	if version < 2 {
		if _, err := tx.ExecContext(ctx, schemaV2); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 2`); err != nil {
			return err
		}
	}
	if version < 3 {
		if _, err := tx.ExecContext(ctx, schemaV3); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `PRAGMA user_version = 3`); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) writer() {
	defer close(s.closed)
	for {
		select {
		case request := <-s.writes:
			tx, err := s.db.BeginTx(request.ctx, nil)
			if err == nil {
				err = request.fn(tx)
			}
			if err != nil {
				if tx != nil {
					_ = tx.Rollback()
				}
			} else {
				err = tx.Commit()
			}
			request.done <- err
		case <-s.stop:
			return
		}
	}
}

func (s *Store) write(ctx context.Context, fn func(*sql.Tx) error) error {
	request := writeRequest{ctx: ctx, fn: fn, done: make(chan error, 1)}
	select {
	case s.writes <- request:
	case <-ctx.Done():
		return ctx.Err()
	case <-s.closed:
		return ErrStoreClosed
	}
	select {
	case err := <-request.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	s.closeOnce.Do(func() { close(s.stop); <-s.closed })
	return s.db.Close()
}
