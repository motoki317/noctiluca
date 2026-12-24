package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"

	"github.com/motoki317/noctiluca/migrations"
)

type Config struct {
	Path string `mapstructure:"path"`
}

func (config Config) absolutePath() (string, error) {
	if config.Path == "" {
		return "", errors.New("database.path must not be empty")
	}
	path, err := filepath.Abs(config.Path)
	if err != nil {
		return "", fmt.Errorf("resolve database path: %w", err)
	}
	return path, nil
}

func OpenReadOnly(config Config) (*sql.DB, error) {
	path, err := config.absolutePath()
	if err != nil {
		return nil, err
	}
	return openSQLite(path, url.Values{"mode": {"ro"}})
}

func New(ctx context.Context, config Config) (*sql.DB, error) {
	path, err := config.absolutePath()
	if err != nil {
		return nil, err
	}
	// OAuth credentials must not inherit the usual world-readable file mode.
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return nil, fmt.Errorf("protect database: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close database file: %w", err)
	}
	db, err := openSQLite(path, url.Values{"modeof": {path}})
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("begin schema migration: %w", err)
	}
	if err := validateSchema(ctx, tx); err != nil {
		tx.Rollback()
		db.Close()
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, migrations.Schema); err != nil {
		tx.Rollback()
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	if err := tx.Commit(); err != nil {
		db.Close()
		return nil, fmt.Errorf("commit schema: %w", err)
	}
	return db, nil
}

func openSQLite(path string, query url.Values) (*sql.DB, error) {
	dsn := url.URL{Scheme: "file", Path: path}
	// A failed write stops the daemon, so wait for another process that reads the file, such as a backup.
	query.Set("_pragma", "busy_timeout(60000)")
	// Fixed-width UTC timestamps keep lexical ordering precise to the nanosecond.
	query.Set("_timefmt", "2006-01-02T15:04:05.000000000Z07:00")
	dsn.RawQuery = strings.ReplaceAll(query.Encode(), "+", "%20")
	// SQLite needs FTS5 to drop events_fts from existing databases.
	db, err := driver.Open(dsn.String(), fts5.Register)
	if err != nil {
		return nil, fmt.Errorf("open SQLite: %w", err)
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func validateSchema(ctx context.Context, tx *sql.Tx) error {
	expected, err := driver.Open(":memory:")
	if err != nil {
		return fmt.Errorf("open reference schema: %w", err)
	}
	defer expected.Close()
	if _, err := expected.ExecContext(ctx, migrations.Schema); err != nil {
		return fmt.Errorf("load reference schema: %w", err)
	}
	rows, err := expected.QueryContext(ctx, `SELECT name, (SELECT group_concat(name, ',') FROM pragma_table_xinfo(s.name)) FROM sqlite_schema s WHERE type='table'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var table, columns string
		if err := rows.Scan(&table, &columns); err != nil {
			return err
		}
		var actual sql.NullString
		if err := tx.QueryRowContext(ctx, `SELECT group_concat(name, ',') FROM pragma_table_xinfo(?)`, table).Scan(&actual); err != nil {
			return err
		}
		if actual.Valid && actual.String != columns {
			return fmt.Errorf("database schema mismatch in %s: recreate the database, preserving oauth_tokens if needed (no migrations are supported)", table)
		}
	}
	return rows.Err()
}
