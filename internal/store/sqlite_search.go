package store

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"

	"github.com/BonfireTrunk/lorvik/internal/domain"
	"github.com/BonfireTrunk/lorvik/internal/query"
)

// FTS5 bm25 includes corpus statistics, so unrelated writes would change a
// continuation cursor. This deterministic rank counts match groups in one
// document and weighs title, body, and page text in that order.
const sqliteRankTemplate = `CAST(3 * (length(highlight(%[1]s, 0, '+', '')) - length(%[1]s.title)) + 2 * (length(highlight(%[1]s, 1, '+', '')) - length(%[1]s.body)) + (length(highlight(%[1]s, 2, '+', '')) - length(%[1]s.page_text)) AS REAL)`

func sqliteRankValue(table string) string { return fmt.Sprintf(sqliteRankTemplate, table) }

var (
	sqliteCardRankValue = sqliteRankValue("cards_fts")
	sqliteNoteRankValue = sqliteRankValue("notes_fts")
	sqliteCardRankOrder = sqliteCardRankValue + " DESC, c.number, c.id"
	sqliteCardRankAfter = "(" + sqliteCardRankValue + " < @c_rank OR (" + sqliteCardRankValue + " = @c_rank AND (c.number, c.id) > (@c_number, @c_id)))"
	sqliteNoteRankOrder = sqliteNoteRankValue + " DESC, n.id DESC"
	sqliteNoteRankAfter = "(" + sqliteNoteRankValue + " < @c_rank OR (" + sqliteNoteRankValue + " = @c_rank AND n.id < @c_id))"
)

// sqliteFTSQuery translates the web-search forms users can enter into literal
// FTS5 terms. Quotes preserve a phrase, OR joins alternatives, and a leading
// minus excludes a term. All ordinary punctuation remains inside a quoted
// term, where the tokenizer treats it as text rather than FTS5 syntax.
func sqliteFTSQuery(text string) string {
	var arms, positive, negative []string
	flush := func() {
		if len(positive)+len(negative) == 0 {
			return
		}
		arm := strings.Join(positive, " AND ")
		if arm == "" {
			arm = `anchor : "lorvikall"`
		}
		for _, excluded := range negative {
			arm += " NOT " + excluded
		}
		arms = append(arms, "("+arm+")")
		positive, negative = nil, nil
	}
	for {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			break
		}
		var excluded, quoted bool
		text, excluded = strings.CutPrefix(text, "-")
		text, quoted = strings.CutPrefix(text, `"`)
		var word string
		if quoted {
			word, text, _ = strings.Cut(text, `"`)
		} else {
			end := strings.IndexFunc(text, unicode.IsSpace)
			if end < 0 {
				end = len(text)
			}
			word, text = text[:end], text[end:]
		}
		switch {
		case word == "":
		case excluded:
			negative = append(negative, sqliteFTSTerm(word))
		case !quoted && strings.EqualFold(word, "OR"):
			flush()
		default:
			positive = append(positive, sqliteFTSTerm(word))
		}
	}
	flush()
	return strings.Join(arms, " OR ")
}

func sqliteFTSTerm(term string) string {
	return `{title body page_text} : "` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

func (s *Store) sqliteSearch(ctx context.Context, orgID domain.ID, projectIDs []domain.ID, text string, limit int, after *query.SearchCursor) ([]query.SearchHit, int, error) {
	const op = "search"
	match := sqliteFTSQuery(text)
	if match == "" {
		return []query.SearchHit{}, 0, nil
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	var scope []int64
	if projectIDs != nil {
		scope = ids(projectIDs)
	}
	args := pgx.NamedArgs{
		"query": match, "org_id": int64(orgID), "project_ids": scope,
		"max_rows": min(limit, maxSearchLimit), "after_rank": nil, "after_type": nil, "after_id": nil,
	}
	if after != nil {
		args["after_rank"], args["after_type"], args["after_id"] = after.Rank, int16(after.Type), int64(after.ID)
	}
	search := `
WITH hits AS (
    SELECT 1 AS type, c.id, c.kind, c.number, '' AS slug, c.project_id, c.title, c.status,
           coalesce(nullif(snippet(cards_fts, -1, '**', '**', '...', 25), '**lorvikall**'), c.title) AS snippet, ` + sqliteCardRankValue + ` AS rank
    FROM cards c JOIN cards_fts ON cards_fts.rowid = c.id
    WHERE c.org_id = @org_id AND cards_fts MATCH @query
      AND (@project_ids IS NULL OR c.project_id IN (SELECT value FROM json_each(@project_ids)))
    UNION ALL
    SELECT 3, n.id, 0, 0, n.slug, n.project_id, n.title, NULL,
           coalesce(nullif(snippet(notes_fts, -1, '**', '**', '...', 25), '**lorvikall**'), n.title), ` + sqliteNoteRankValue + `
    FROM notes n JOIN notes_fts ON notes_fts.rowid = n.id
    WHERE n.org_id = @org_id AND n.status > 0 AND notes_fts MATCH @query
      AND (@project_ids IS NULL OR n.project_id IN (SELECT value FROM json_each(@project_ids)))
), paged AS (
    SELECT *, count(*) OVER () AS total FROM hits
    WHERE @after_rank IS NULL OR rank < @after_rank
       OR (rank = @after_rank AND (type, id) > (@after_type, @after_id))
    ORDER BY rank DESC, type, id
    LIMIT @max_rows
)
SELECT * FROM paged`
	rows, err := s.db.Query(ctx, search, args)
	if err != nil {
		return nil, 0, wrap(op, err)
	}
	hits, err := pgx.CollectRows(rows, pgx.RowToStructByName[searchRow])
	if err != nil {
		return nil, 0, wrap(op, err)
	}
	remaining := 0
	if len(hits) > 0 {
		remaining = min(hits[0].Total-len(hits), query.RemainingCap)
	}
	return mapRows(hits, func(r searchRow) query.SearchHit {
		return query.SearchHit{
			Type: domain.SubjectType(r.Type), ID: domain.ID(r.ID), Kind: domain.CardKind(r.Kind), Number: r.Number, Slug: r.Slug,
			ProjectID: domainIDPtr(r.ProjectID), Title: r.Title, Status: hitStatus(r), Snippet: r.Snippet, Rank: r.Rank,
		}
	}), remaining, nil
}

func (s *Store) sqliteSearchRank(ctx context.Context, subject domain.SubjectType, id domain.ID, text string) (float64, error) {
	match := sqliteFTSQuery(query.SearchText(text))
	table, rankSQL := "cards", sqliteCardRankValue
	if subject == domain.SubjectNote {
		table, rankSQL = "notes", sqliteNoteRankValue
	}
	statement := "SELECT 0 FROM " + table + " WHERE id = @id"
	args := pgx.NamedArgs{"id": int64(id)}
	if match != "" {
		args["query"] = match
		statement = fmt.Sprintf("SELECT coalesce((SELECT %s FROM %[2]s_fts WHERE rowid = @id AND %[2]s_fts MATCH @query), 0) FROM %[2]s WHERE id = @id", rankSQL, table)
	}
	var rank float64
	if err := s.db.QueryRow(ctx, statement, args).Scan(&rank); err != nil {
		return 0, wrap("search rank", err)
	}
	return rank, nil
}
