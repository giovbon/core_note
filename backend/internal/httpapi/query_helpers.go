package httpapi

import (
	"context"
	"database/sql"
	"net/http"
)

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type rowsQuerier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func queryCount(ctx context.Context, querier rowQuerier, query string, args ...any) (int64, error) {
	var total int64
	if err := querier.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// queryRows collects every row using scan and closes the result set on all
// paths, preserving the guarantee that handlers do not leak rows on scan errors.
func queryRows[T any](ctx context.Context, querier rowsQuerier, query string, scan func(*sql.Rows) (T, error), args ...any) ([]T, error) {
	rows, err := querier.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return items, nil
}

type pageQuerier interface {
	rowQuerier
	rowsQuerier
}

type pageQueryMessages struct {
	count  string
	load   string
	read   string
	finish string
}

// queryPage runs the count and paginated list queries shared by HTTP list
// handlers, mapping each failure stage to the handler's existing message.
func queryPage[T any](
	w http.ResponseWriter,
	r *http.Request,
	querier pageQuerier,
	countQuery string,
	countArgs []any,
	listQuery string,
	listArgs []any,
	messages pageQueryMessages,
	scan func(*sql.Rows) (T, error),
) ([]T, int64, bool) {
	total, err := queryCount(r.Context(), querier, countQuery, countArgs...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", messages.count)
		return nil, 0, false
	}
	rows, err := querier.QueryContext(r.Context(), listQuery, listArgs...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", messages.load)
		return nil, 0, false
	}
	defer rows.Close()

	items := make([]T, 0)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "database_error", messages.read)
			return nil, 0, false
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "database_error", messages.finish)
		return nil, 0, false
	}
	return items, total, true
}
