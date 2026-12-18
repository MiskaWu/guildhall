package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"guildhall/internal/knowledge"
)

// Candidates implements knowledge.Repository.
//
// It reads in ID order (byte order, COLLATE "C") from the cursor `after`, at
// most limit documents. Each comes with the text of the versions that a
// sharing the viewer sees pins, and without the text of any other version:
// what a search reads follows what the viewer may read, not what is stored.
// Everything is read in one repeatable-read transaction, so a document is the
// same in the document statement and in the text statement.
//
// The filter is deliberately coarse: it may let a document through that
// Library rejects (a false positive takes room in a batch, which is why the
// caller pages), never the reverse. Three rules keep it that way.
//   - Only rules the contract states without room for interpretation are
//     applied in SQL: the document is granted; some sharing is in one of the
//     viewer's groups (or the viewer is an administrator); date bounds;
//     equality and containment on the pinned version.
//   - Case-insensitive comparison is done only for ASCII query values. A query
//     value with a non-ASCII rune is not filtered in SQL at all.
//   - Terms are looked for (LIKE, so that the trigram index of migration 0005
//     answers) in versions.hay, the text normalized when the
//     version was written (migration 0003): A-Z lower-cased, and the four
//     non-ASCII runes whose case folding reaches an ASCII letter replaced by
//     that letter, so a Library that folds them cannot be contradicted. The
//     same four runes pass the case-insensitive test of a source, channel or
//     sharer value containing the letter they fold to (see foldEscape).
func (r *Repository) Candidates(ctx context.Context, v knowledge.Viewer, q knowledge.Query, after string, limit int) ([]knowledge.Document, error) {
	if limit <= 0 {
		return nil, nil
	}
	with, cond, args, indexed := candidateCond(v, q)
	args = append(args, after, limit)
	n := len(args)

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fail(ctx, "candidates", err)
	}
	defer tx.Rollback(ctx)
	// Plan with the actual terms: a cached plan made without them cannot tell a
	// rare word from a common one, and after a few runs PostgreSQL would
	// settle for it.
	settings := `SET LOCAL plan_cache_mode = force_custom_plan`
	if indexed {
		// The versions holding the terms are found through the trigram index
		// (see candidateCond); stop the planner from preferring a scan of all
		// of them, which looks cheap to it (see there too).
		settings += `; SET LOCAL enable_seqscan = off`
	}
	if _, err := tx.Exec(ctx, settings); err != nil {
		return nil, fail(ctx, "candidates", err)
	}
	docs, err := readDocs(ctx, tx, with, fmt.Sprintf(` WHERE doc.id COLLATE "C" > $%d AND %s
		ORDER BY doc.id COLLATE "C" LIMIT $%d`, n-1, cond, n), args...)
	if err != nil || len(docs) == 0 {
		return docs, err
	}
	if err := loadVisibleTexts(ctx, tx, v, docs); err != nil {
		return nil, err
	}
	return docs, nil
}

// loadVisibleTexts sets Version.Text of every version of docs that a sharing
// v sees pins. One row per version: no single value grows with the number of
// versions.
func loadVisibleTexts(ctx context.Context, tx pgx.Tx, v knowledge.Viewer, docs []knowledge.Document) error {
	ids := make([]string, len(docs))
	at := make(map[string]int, len(docs))
	for i, d := range docs {
		ids[i], at[d.ID] = d.ID, i
	}
	sql := `SELECT v.doc, v.n, v.body FROM versions v WHERE v.doc = ANY($1) AND EXISTS (
		SELECT 1 FROM sharings s WHERE s.doc = v.doc AND s.version = v.n`
	args := []any{ids}
	if !v.Admin {
		groups := v.Groups
		if groups == nil {
			groups = []string{}
		}
		sql += ` AND s.grp = ANY($2)`
		args = append(args, groups)
	}
	rows, err := tx.Query(ctx, sql+`)`, args...)
	if err != nil {
		return fail(ctx, "candidate texts", err)
	}
	defer rows.Close()
	for rows.Next() {
		var doc, text string
		var n int
		if err := rows.Scan(&doc, &n, &text); err != nil {
			return fail(ctx, "candidate texts", err)
		}
		d := &docs[at[doc]]
		for i := range d.Versions {
			if d.Versions[i].N == n {
				d.Versions[i].Text = text
			}
		}
	}
	if err := rows.Err(); err != nil {
		return fail(ctx, "candidate texts", err)
	}
	return nil
}

// foldEscape is the SQL " OR <expr> ~ '[...]'" tail that lets the non-ASCII
// runes folding to a letter of value (already lower-case ASCII) pass:
// U+0130 and U+0131 fold to i, U+017F to s, U+212A to k.
func foldEscape(expr, value string) string {
	var class string
	if strings.Contains(value, "i") {
		class += `\u0130\u0131`
	}
	if strings.Contains(value, "s") {
		class += `\u017F`
	}
	if strings.Contains(value, "k") {
		class += `\u212A`
	}
	if class == "" {
		return ""
	}
	return " OR " + expr + " ~ '[" + class + "]'"
}

// lowerASCII lowercases A-Z only, whatever the database locale.
func lowerASCII(expr string) string {
	return "translate(" + expr + ", 'ABCDEFGHIJKLMNOPQRSTUVWXYZ', 'abcdefghijklmnopqrstuvwxyz')"
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// candidateCond builds the SQL that selects candidates: an optional WITH
// clause, and the condition on the alias doc that a document must meet.
//
// A term holding three letters or digits in a row is looked for through the
// trigram index of versions.hay, in a WITH clause of its own that finds the
// matching versions once, whatever the number of documents. Leaving it to the
// planner is not safe: version texts are stored out of line (TOAST), so to the
// planner the table is a few hundred kilobytes and reading all of it looks
// cheaper than any index; it does not count unpacking and scanning tens of
// kilobytes of text per row. Measured with 3,000 versions: 1 s for a rare word
// that way, 1 ms through the index. Terms the index cannot answer (no run of
// three letters or digits) are tested per document, which stops as soon as the
// batch is full. indexed reports whether the index is used.
func candidateCond(v knowledge.Viewer, q knowledge.Query) (with, cond string, args []any, indexed bool) {
	arg := func(x any) string {
		args = append(args, x)
		return fmt.Sprintf("$%d", len(args))
	}
	var where []string

	if !v.Admin {
		groups := v.Groups
		if groups == nil {
			groups = []string{}
		}
		where = append(where, "s.grp = ANY("+arg(groups)+")")
	}
	for _, f := range []struct{ col, value string }{
		{"s.source", q.Source}, {"s.channel", q.Channel}, {"s.shared_by", q.SharedBy},
	} {
		if f.value != "" && isASCII(f.value) {
			lower := strings.ToLower(f.value)
			where = append(where, fmt.Sprintf("(%s = %s%s)", lowerASCII(f.col), arg(lower), foldEscape(f.col, lower)))
		}
	}
	if q.From != "" {
		where = append(where, `s.shared_on COLLATE "C" >= `+arg(q.From))
	}
	if q.To != "" {
		where = append(where, `s.shared_on COLLATE "C" <= `+arg(q.To))
	}
	rest := ""
	if len(where) > 0 {
		rest = " AND " + strings.Join(where, " AND ")
	}

	var terms []string
	for _, t := range strings.Fields(q.Terms) {
		if isASCII(t) {
			terms = append(terms, strings.ToLower(t))
		}
	}
	if len(terms) == 0 {
		return "", "doc.allowed AND EXISTS (SELECT 1 FROM sharings s WHERE s.doc = doc.id" + rest + ")", args, false
	}
	for _, t := range terms {
		indexed = indexed || trigrammable(t)
	}
	if !indexed {
		// The terms are tested once per version, not once per sharing: a version
		// can be pinned by dozens of sharings and be megabytes long.
		var tests []string
		for _, t := range terms {
			tests = append(tests, "position("+arg(t)+" in v.hay) > 0")
		}
		return "", "doc.allowed AND EXISTS (SELECT 1 FROM versions v WHERE v.doc = doc.id AND " + strings.Join(tests, " AND ") +
			" AND EXISTS (SELECT 1 FROM sharings s WHERE s.doc = v.doc AND s.version = v.n" + rest + "))", args, false
	}
	var tests []string
	for _, t := range terms {
		tests = append(tests, "v.hay LIKE "+arg("%"+likeEscape(t)+"%"))
	}
	with = "WITH hits AS MATERIALIZED (SELECT v.doc, v.n FROM versions v WHERE " + strings.Join(tests, " AND ") + ") "
	return with, "doc.allowed AND EXISTS (SELECT 1 FROM hits h JOIN sharings s ON s.doc = h.doc AND s.version = h.n" +
		" WHERE h.doc = doc.id" + rest + ")", args, true
}

// trigrammable reports whether the trigram index can answer a LIKE for the
// ASCII term t: it holds a run of three letters or digits, since only whole
// trigrams of words inside a wildcard pattern are looked up.
func trigrammable(t string) bool {
	run := 0
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			if run++; run >= 3 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// likeEscape makes s match itself literally in a LIKE pattern.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
