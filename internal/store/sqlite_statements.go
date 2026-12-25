package store

import (
	_ "embed"
	"strings"
)

//go:embed sqlite_queries.sql
var sqliteQuerySource string

var sqliteOverrides = parseSQLiteQueries(sqliteQuerySource)

// sqlc includes the query name on the first line of every generated statement.
// SQLite overrides use the same argument and result column order.
func sqliteStatement(query string) string {
	header, _, _ := strings.Cut(query, "\n")
	label, _, _ := strings.Cut(strings.TrimPrefix(header, "-- name: "), " ")
	if override, ok := sqliteOverrides[label]; ok {
		return override
	}
	return query
}

func parseSQLiteQueries(source string) map[string]string {
	statements := make(map[string]string)
	for _, block := range strings.Split(source, "\n-- name: ")[1:] {
		header, body, _ := strings.Cut(block, "\n")
		name, _, _ := strings.Cut(header, " ")
		statements[name] = strings.TrimSpace(body)
	}
	return statements
}
