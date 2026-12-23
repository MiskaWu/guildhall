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
// caller pages), never the reverse. Four rules keep it that way.
//   - Only rules the contract states without room for interpretation are
//     applied in SQL: the document is granted; some sharing is in one of the
//     viewer's groups (or the viewer is an administrator); date bounds; the
//     sharing's URL; equality and containment on the pinned version.
//   - Case-insensitive comparison is done only for ASCII query values. A query
//     value with a non-ASCII rune is not filtered in SQL at all.
//   - Terms are looked for in the text normalized when the version was
//     written (versions.hay, migration 0003): A-Z lower-cased, and the four
//     non-ASCII runes whose case folding reaches an ASCII letter replaced by
//     that letter, so a Library that folds them cannot be contradicted. The
//     same four runes pass the case-insensitive test of a source, channel or
//     sharer value containing the letter they fold to (see foldEscape).
//   - Nothing about a version's text is read, compared or looked up before the
//     version is known to be visible: the document is not withdrawn (an
//     administrator's neither), and a sharing in one of the viewer's groups
//     (any, for an administrator) pins it. How long a search takes must not
//     depend on what hidden versions hold. See candidateCond for how the
//     statement keeps to that, and signature.go for what is looked at instead
//     of the text.
func (r *Repository) Candidates(ctx context.Context, v knowledge.Viewer, q knowledge.Query, after string, limit int) ([]knowledge.Document, error) {
	if limit <= 0 {
		return nil, nil
	}
	cond, args := candidateCond(v, q)
	args = append(args, after, limit)
	n := len(args)

	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, fail(ctx, "candidates", err)
	}
	defer tx.Rollback(ctx)
	// Plan with the actual terms: a cached plan made without them cannot tell
	// a one-letter term (read from the text) from a long one (looked up in the
	// signature), and after a few runs PostgreSQL would settle for it.
	if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_custom_plan`); err != nil {
		return nil, fail(ctx, "candidates", err)
	}
	docs, err := readDocs(ctx, tx, fmt.Sprintf(` WHERE doc.id COLLATE "C" > $%d AND %s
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

// candidateCond builds the condition that a document, the alias doc, must meet
// to be a candidate, and its arguments.
//
// With terms, the condition is one EXISTS whose shape is the security of the
// search, and is written so that the planner has no choice in it:
//
//	EXISTS (
//	    SELECT 1 FROM (SELECT DISTINCT s.version AS n
//	                   FROM sharings s JOIN documents d ON d.id = s.doc
//	                   WHERE d.id = doc.id AND d.allowed AND <visible sharing>) p
//	    CROSS JOIN LATERAL (SELECT 1 FROM versions v
//	                        WHERE v.doc = doc.id AND v.n = p.n AND <terms> LIMIT 1) t)
//
// The inner list p is the versions that a visible sharing of a document that is
// not withdrawn pins, each once (a version can be pinned by dozens of sharings
// and be megabytes long). Everything that makes a version visible is a
// condition of p itself, on tables p reads: a condition on the outer row
// instead would be free for the planner to apply after the rest, and it did.
// The DISTINCT of p and the LIMIT of the lateral part keep the planner from
// merging the two or from testing the terms on a version before p has produced
// it: the lateral part refers to p, so it runs for the rows p yields and for
// no others. The terms are only ever tested on a version the viewer may see.
//
// A term of three bytes or more is tested on the signature of the version (see
// signature.go) and, only if the version has none, on its text; a shorter term
// has no signature and is tested on the text. Both are reads of versions the
// condition has already shown to be visible.
//
// Without terms nothing of any version's text is involved, and the condition
// asks only for a sharing the viewer sees.
func candidateCond(v knowledge.Viewer, q knowledge.Query) (cond string, args []any) {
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
	if q.URL != "" {
		where = append(where, "s.url = "+arg(q.URL))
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
		return "doc.allowed AND EXISTS (SELECT 1 FROM sharings s WHERE s.doc = doc.id" + rest + ")", args
	}

	// Every term must be in the same version.
	var tests []string
	for _, t := range terms {
		text := "position(" + arg(t) + " in v.hay) > 0"
		windows := windowHashes(t)
		if len(windows) == 0 {
			tests = append(tests, text)
			continue
		}
		// get_bit(sig, hash mod bits): the size of a signature is a power of two,
		// so this is the hash's bit in it. The CASE reads the text only for a
		// version without a signature.
		tests = append(tests, "CASE WHEN v.sig IS NULL THEN "+text+" ELSE NOT EXISTS (SELECT 1 FROM unnest("+arg(windows)+
			"::bigint[]) AS w(h) WHERE get_bit(v.sig, (w.h % (8 * octet_length(v.sig)))::int) = 0) END")
	}
	return "EXISTS (SELECT 1 FROM (SELECT DISTINCT s.version AS n FROM sharings s JOIN documents d ON d.id = s.doc WHERE d.id = doc.id AND d.allowed" + rest +
		") p CROSS JOIN LATERAL (SELECT 1 FROM versions v WHERE v.doc = doc.id AND v.n = p.n AND " + strings.Join(tests, " AND ") + " LIMIT 1) t)", args
}
