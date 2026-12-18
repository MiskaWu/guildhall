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
// The filter is deliberately coarse: it may return documents Library will
// reject, never the reverse. Three rules keep it that way.
//   - Only rules the contract states without room for interpretation are
//     applied in SQL: the document is granted; some sharing is in one of the
//     viewer's groups (or the viewer is an administrator); date bounds;
//     equality and containment on the pinned version.
//   - Case-insensitive comparison is done only for ASCII query values, with
//     translate() so the database locale cannot change the answer. A query
//     value with a non-ASCII rune is not filtered in SQL at all.
//   - The four non-ASCII runes whose case folding reaches an ASCII letter
//     (İ ı ſ and the Kelvin sign) pass the case-insensitive test of any value
//     containing the letter they fold to (i, s, k), so a Library that folds
//     them cannot be contradicted.
func (r *Repository) Candidates(ctx context.Context, v knowledge.Viewer, q knowledge.Query) ([]knowledge.Document, error) {
	return r.read(ctx, func(ctx context.Context, tx pgx.Tx) ([]string, error) {
		sql, args := candidateSQL(v, q)
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return nil, fmt.Errorf("store: candidates: %w", err)
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, fmt.Errorf("store: candidates: %w", err)
			}
			ids = append(ids, id)
		}
		return ids, rows.Err()
	})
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

func candidateSQL(v knowledge.Viewer, q knowledge.Query) (string, []any) {
	var args []any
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

	join := ""
	var terms []string
	for _, t := range strings.Fields(q.Terms) {
		if isASCII(t) {
			terms = append(terms, t)
		}
	}
	if len(terms) > 0 {
		// The pinned version's searchable fields, joined by a space that no term contains.
		join = ` CROSS JOIN LATERAL (SELECT d.id || ' ' || v.title || ' ' || v.author || ' ' || v.name || ' ' || v.body AS hay) h`
		for _, t := range terms {
			lower := strings.ToLower(t)
			where = append(where, fmt.Sprintf("(position(%s in %s) > 0%s)",
				arg(lower), lowerASCII("h.hay"), foldEscape("h.hay", lower)))
		}
	}

	cond := ""
	if len(where) > 0 {
		cond = " AND " + strings.Join(where, " AND ")
	}
	sql := `SELECT d.id FROM documents d WHERE d.allowed AND EXISTS (
		SELECT 1 FROM sharings s JOIN versions v ON v.doc = s.doc AND v.n = s.version` + join + `
		WHERE s.doc = d.id` + cond + `) ORDER BY d.id COLLATE "C"`
	return sql, args
}
