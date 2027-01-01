package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type sqliteRows struct {
	rows   *sql.Rows
	fields []pgconn.FieldDescription
	err    error
}

func newSQLiteRows(rows *sql.Rows) *sqliteRows {
	columns, err := rows.Columns()
	if err != nil {
		_ = rows.Close()
		return &sqliteRows{rows: rows, err: err}
	}
	fields := make([]pgconn.FieldDescription, len(columns))
	for i, column := range columns {
		fields[i].Name = column
	}
	return &sqliteRows{rows: rows, fields: fields}
}

// Close releases the database/sql result set.
func (r *sqliteRows) Close() { _ = r.rows.Close() }

// Err returns the query or scan error.
func (r *sqliteRows) Err() error {
	if r.err != nil {
		return r.err
	}
	return r.rows.Err()
}

// CommandTag reports the query result tag.
func (r *sqliteRows) CommandTag() pgconn.CommandTag { return pgconn.NewCommandTag("SELECT") }

// FieldDescriptions returns column names for pgx's struct mappers.
func (r *sqliteRows) FieldDescriptions() []pgconn.FieldDescription { return r.fields }

// Next advances the result set.
func (r *sqliteRows) Next() bool {
	if r.err != nil {
		return false
	}
	ok := r.rows.Next()
	if !ok {
		r.err = r.rows.Err()
	}
	return ok
}

// Scan copies the current row into destinations.
func (r *sqliteRows) Scan(dest ...any) error {
	if len(dest) == 1 {
		if scanner, ok := dest[0].(pgx.RowScanner); ok {
			return scanner.ScanRow(r)
		}
	}
	targets := make([]any, len(dest))
	for i, destination := range dest {
		switch d := destination.(type) {
		case *time.Time:
			targets[i] = sqliteTime{target: d}
		case **time.Time:
			targets[i] = sqliteOptionalTime{target: d}
		case *[]string:
			targets[i] = &sqliteJSONSlice[string]{target: d}
		case *[]int64:
			targets[i] = &sqliteJSONSlice[int64]{target: d}
		case *[]int16:
			targets[i] = &sqliteJSONSlice[int16]{target: d}
		default:
			targets[i] = d
		}
	}
	if err := r.rows.Scan(targets...); err != nil {
		r.Close()
		r.err = err
		return err
	}
	return nil
}

// Values returns values from the current row.
func (r *sqliteRows) Values() ([]any, error) {
	values := make([]any, len(r.fields))
	targets := make([]any, len(values))
	for i := range values {
		targets[i] = &values[i]
	}
	if err := r.rows.Scan(targets...); err != nil {
		return nil, err
	}
	return values, nil
}

// RawValues returns byte representations of values from the current row.
func (r *sqliteRows) RawValues() [][]byte {
	values, err := r.Values()
	if err != nil {
		return nil
	}
	raw := make([][]byte, len(values))
	for i, value := range values {
		switch value := value.(type) {
		case nil:
		case []byte:
			raw[i] = value
		case string:
			raw[i] = []byte(value)
		default:
			raw[i] = []byte(fmt.Sprint(value))
		}
	}
	return raw
}

// Conn is unavailable because this result is backed by database/sql.
func (r *sqliteRows) Conn() *pgx.Conn { return nil }

// TypeMap returns a default pgtype map for pgx compatibility.
func (r *sqliteRows) TypeMap() *pgtype.Map { return pgtype.NewMap() }

type sqliteRow struct {
	rows pgx.Rows
	err  error
}

// Scan reads the first result row.
func (r sqliteRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	defer r.rows.Close()
	if !r.rows.Next() {
		if err := r.rows.Err(); err != nil {
			return err
		}
		return pgx.ErrNoRows
	}
	return r.rows.Scan(dest...)
}

type sqliteJSONSlice[T any] struct{ target *[]T }

// Scan decodes a JSON array stored in SQLite.
func (s *sqliteJSONSlice[T]) Scan(value any) error {
	if value == nil {
		*s.target = nil
		return nil
	}
	var data []byte
	switch value := value.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		return fmt.Errorf("scan SQLite JSON array from %T", value)
	}
	if err := json.Unmarshal(data, s.target); err != nil {
		return fmt.Errorf("decode SQLite JSON array: %w", err)
	}
	return nil
}

type sqliteTime struct{ target *time.Time }

// Scan decodes a required SQLite timestamp.
func (s sqliteTime) Scan(value any) error {
	t, err := parseSQLiteTime(value)
	if err != nil {
		return err
	}
	*s.target = t
	return nil
}

type sqliteOptionalTime struct{ target **time.Time }

// Scan decodes a nullable SQLite timestamp.
func (s sqliteOptionalTime) Scan(value any) error {
	if value == nil {
		*s.target = nil
		return nil
	}
	t, err := parseSQLiteTime(value)
	if err != nil {
		return err
	}
	*s.target = &t
	return nil
}

func parseSQLiteTime(value any) (time.Time, error) {
	switch value := value.(type) {
	case int64:
		return time.UnixMicro(value).UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("scan SQLite timestamp from %T", value)
	}
}
