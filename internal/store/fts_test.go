package store

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/BonfireTrunk/lorvik/internal/apitypes"
)

func TestFTSVectorsMatchIndexes(t *testing.T) {
	t.Parallel()
	schema, err := os.ReadFile("migrations/00001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		vec   string
		alias string
		index string
	}{
		{"cards", cardFTSVec, "c", "cards_search_idx"},
		{"notes", noteFTSVec, "n", "notes_search_idx"},
		{"cards in a match", cardInnerVec, "ci", "cards_search_idx"},
		{"notes in a match", noteInnerVec, "ni", "notes_search_idx"},
		{"card pages", pageFTSVec, "p", "card_pages_search_idx"},
		{"note pages", pageFTSVec, "p", "note_pages_search_idx"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stmt := regexp.MustCompile(`CREATE INDEX ` + tt.index + `[^;]*;`).FindString(string(schema))
			if stmt == "" {
				t.Fatalf("CREATE INDEX %s not found in the migration", tt.index)
			}
			bare := strings.NewReplacer(tt.alias+".title", "title", tt.alias+".body", "body", tt.alias+".text", "text").Replace(tt.vec)
			if !strings.Contains(stmt, bare) {
				t.Errorf("index %q does not contain %q, so queries using %q cannot use it", stmt, bare, tt.vec)
			}
		})
	}
}

// The store clamps every page to the size clients are told is the maximum.
func TestMaxPageSizeIsTheWireConstant(t *testing.T) {
	t.Parallel()
	if maxPageSize != apitypes.MaxPageSize {
		t.Errorf("store maxPageSize = %d, apitypes.MaxPageSize = %d", maxPageSize, apitypes.MaxPageSize)
	}
}

func TestSQLiteFTSQueryUsesWebSearchFormsAsLiterals(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		input string
		want  string
	}{
		"phrase":               {`"signing keys"`, `({title body page_text} : "signing keys")`},
		"disjunction":          {"signing OR vault", `({title body page_text} : "signing") OR ({title body page_text} : "vault")`},
		"negation":             {"signing -legacy", `({title body page_text} : "signing" NOT {title body page_text} : "legacy")`},
		"punctuation":          {"title:(signing)", `({title body page_text} : "title:(signing)")`},
		"unmatched quote":      {`"signing keys`, `({title body page_text} : "signing keys")`},
		"negative only":        {"-retired", `(anchor : "lorvikall" NOT {title body page_text} : "retired")`},
		"negative alternative": {"signing OR -legacy", `({title body page_text} : "signing") OR (anchor : "lorvikall" NOT {title body page_text} : "legacy")`},
		"leading exclusion":    {"-legacy OR signing", `(anchor : "lorvikall" NOT {title body page_text} : "legacy") OR ({title body page_text} : "signing")`},
		"excluded phrase":      {`signing -"legacy system"`, `({title body page_text} : "signing" NOT {title body page_text} : "legacy system")`},
		"empty phrase":         {`""`, ""},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := sqliteFTSQuery(tt.input); got != tt.want {
				t.Errorf("sqliteFTSQuery(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
