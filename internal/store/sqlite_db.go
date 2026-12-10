package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/BonfireTrunk/lorvik/internal/store/sqlcgen"
)

func openSQLite(ctx context.Context, databaseURL string) (*Store, error) {
	path := strings.TrimPrefix(databaseURL, "sqlite:")
	if path == "" || strings.HasPrefix(path, "file:") || strings.ContainsAny(path, "?#\x00") {
		return nil, errors.New("invalid SQLite path: use sqlite:<filename> without URI options")
	}

	// The file holds credentials and board data. SQLite otherwise creates it
	// with the caller's umask, which may allow other local users to read it.
	if path != ":memory:" {
		file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
		if err != nil {
			return nil, fmt.Errorf("open SQLite file: %w", err)
		}
		if err := file.Close(); err != nil {
			return nil, fmt.Errorf("close SQLite file: %w", err)
		}
	}

	// The driver applies these settings to every connection in the pool.
	db, err := sql.Open("sqlite", path+"?_busy_timeout=5000&_journal_mode=WAL&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	adapter := sqliteDBTX{db: db}
	return &Store{sqlite: db, db: adapter, q: sqlcgen.New(adapter)}, nil
}

type sqliteQueryer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// sqliteDBTX adapts database/sql to sqlc's pgx-shaped query interface. It is
// deliberately small. The SQL dialect conversion stays in sqliteStatement so
// the adapter only owns argument and result conversion.
type sqliteDBTX struct{ db sqliteQueryer }

// Exec executes a translated statement and reports its affected-row count.
func (d sqliteDBTX) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	query, values, err := sqliteArguments(ctx, query, args)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	result, err := d.db.ExecContext(ctx, query, values...)
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return pgconn.CommandTag{}, fmt.Errorf("read SQLite affected rows: %w", err)
	}
	return pgconn.NewCommandTag(fmt.Sprintf("UPDATE %d", count)), nil
}

// Query runs a translated query and exposes its result through pgx.Rows.
func (d sqliteDBTX) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	query, values, err := sqliteArguments(ctx, query, args)
	if err != nil {
		return nil, err
	}
	rows, err := d.db.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, err
	}
	return newSQLiteRows(rows), nil
}

// QueryRow runs a translated query expected to return at most one row.
func (d sqliteDBTX) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	rows, err := d.Query(ctx, query, args...)
	return sqliteRow{rows: rows, err: err}
}

var dollarParameter = regexp.MustCompile(`\$([1-9][0-9]*)`)

func sqliteArguments(ctx context.Context, query string, args []any) (string, []any, error) {
	if len(args) == 1 {
		if rewriter, ok := args[0].(pgx.QueryRewriter); ok {
			var err error
			query, args, err = rewriter.RewriteQuery(ctx, nil, query, nil)
			if err != nil {
				return "", nil, fmt.Errorf("rewrite SQLite query arguments: %w", err)
			}
		}
	}
	if strings.HasPrefix(query, "-- name:") {
		query = sqliteStatement(query)
	}
	query = dollarParameter.ReplaceAllString(query, "?$1")
	values := make([]any, len(args))
	for i, arg := range args {
		value, err := sqliteValue(arg)
		if err != nil {
			return "", nil, fmt.Errorf("encode SQLite argument %d: %w", i+1, err)
		}
		values[i] = value
	}
	return query, values, nil
}

func sqliteValue(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch value := value.(type) {
	case []byte:
		return value, nil
	case time.Time:
		return value.UTC().UnixMicro(), nil
	case *time.Time:
		if value == nil {
			return nil, nil
		}
		return value.UTC().UnixMicro(), nil
	}
	valueOf := reflect.ValueOf(value)
	if valueOf.Kind() == reflect.Slice || valueOf.Kind() == reflect.Array {
		if valueOf.Kind() == reflect.Slice && valueOf.IsNil() {
			return nil, nil
		}
		encoded, err := json.Marshal(value)
		return string(encoded), err
	}
	return value, nil
}

func (s *Store) runSQLiteTx(ctx context.Context, fn func(tx *Store) error) error {
	tx, err := s.sqlite.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	adapter := sqliteDBTX{db: tx}
	inner := &Store{sqlite: s.sqlite, db: adapter, q: sqlcgen.New(adapter), inTx: true}
	if err := fn(inner); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

func (s *Store) runSQLiteSnapshot(ctx context.Context, fn func(tx *Store) error) error {
	conn, err := s.sqlite.Conn(ctx)
	if err != nil {
		return fmt.Errorf("begin snapshot: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		return fmt.Errorf("make snapshot read-only: %w", err)
	}
	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA query_only = OFF") }()
	tx, err := conn.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin snapshot: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	adapter := sqliteDBTX{db: tx}
	inner := &Store{sqlite: s.sqlite, db: adapter, q: sqlcgen.New(adapter), inTx: true}
	return fn(inner)
}
