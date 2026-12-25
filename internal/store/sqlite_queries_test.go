//go:build integration && sqlite

package store

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Prepare the exact SQL handed to the SQLite driver, including all generated
// queries shared with PostgreSQL. New PostgreSQL syntax needs a SQLite
// override even if the feature's behavioral test does not exercise that query.
func TestSQLitePreparesGeneratedQueries(t *testing.T) {
	st, _ := openSQLiteTestStore(t)
	files, err := filepath.Glob("sqlcgen/*.sql.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("locate generated queries: %v, %v", files, err)
	}
	seen := map[string]bool{}
	for _, file := range files {
		source, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for node := range ast.Preorder(source) {
			lit, ok := node.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			query, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			header, ok := strings.CutPrefix(query, "-- name: ")
			if !ok {
				continue
			}
			name, _, _ := strings.Cut(header, " ")
			seen[name] = true
			t.Run(name, func(t *testing.T) {
				var arity int
				for _, match := range dollarParameter.FindAllStringSubmatch(query, -1) {
					n, err := strconv.Atoi(match[1])
					if err != nil {
						t.Fatal(err)
					}
					arity = max(arity, n)
				}
				statement, args, err := sqliteArguments(t.Context(), query, make([]any, arity))
				if err != nil {
					t.Fatal(err)
				}
				rows, err := st.sqlite.QueryContext(t.Context(), "EXPLAIN "+statement, args...)
				if err != nil {
					t.Fatal(err)
				}
				defer rows.Close()
				if !rows.Next() {
					t.Fatalf("missing query plan: %v", rows.Err())
				}
			})
		}
	}
	for name := range sqliteOverrides {
		if !seen[name] {
			t.Errorf("SQLite override %s has no generated query", name)
		}
	}
}
