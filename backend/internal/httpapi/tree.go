package httpapi

import (
	"database/sql"
	"net/http"
)

type TreeItem struct {
	BranchID       string `json:"branchId"`
	NoteID         string `json:"noteId"`
	Title          string `json:"title"`
	Type           string `json:"type"`
	UpdatedAt      string `json:"updatedAt"`
	DeletedAt      string `json:"deletedAt,omitempty"`
	HasChildren    bool   `json:"hasChildren"`
	Preview        string `json:"preview,omitempty"`
	HasAttachments bool   `json:"hasAttachments"`
	IsCloned       bool   `json:"isCloned"`
}

func (s *Server) tree(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, defaultPageSize)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination", err.Error())
		return
	}
	parentID := r.URL.Query().Get("parentId")

	countQuery := `
		SELECT COUNT(*)
		FROM branches b
		JOIN notes n ON n.id = b.child_id
		WHERE n.is_deleted = 0 AND b.parent_id IS ?
	`
	query := `
		SELECT b.id, n.id, n.title, n.type, n.updated_at,
		       EXISTS(
                SELECT 1 FROM branches child
                JOIN notes active_child ON active_child.id = child.child_id AND active_child.is_deleted = 0
                WHERE child.parent_id = n.id
            ),
		       EXISTS(SELECT 1 FROM note_attachments a WHERE a.parent_id = n.id),
		       EXISTS(SELECT 1 FROM branches other WHERE other.child_id = n.id AND other.id <> b.id),
 CASE WHEN ? THEN substr(n.content,1,500) ELSE '' END
		FROM branches b
		JOIN notes n ON n.id = b.child_id
		WHERE b.parent_id IS ? AND n.is_deleted = 0
		ORDER BY b.position, n.title COLLATE NOCASE
		LIMIT ? OFFSET ?
	`
	parentArg := nullableQueryParent(parentID)
	items, total, ok := queryPage(w, r, s.db,
		countQuery, []any{parentArg},
		query, []any{r.URL.Query().Get("preview") == "1", parentArg, page.Limit, page.Offset},
		pageQueryMessages{
			count:  "Could not count note tree items",
			load:   "Could not load note tree",
			read:   "Could not read note tree",
			finish: "Could not finish reading note tree",
		},
		func(rows *sql.Rows) (TreeItem, error) {
			var item TreeItem
			var hasChildren, hasAttachments, isCloned int
			if err := rows.Scan(&item.BranchID, &item.NoteID, &item.Title, &item.Type, &item.UpdatedAt, &hasChildren, &hasAttachments, &isCloned, &item.Preview); err != nil {
				return TreeItem{}, err
			}
			item.HasChildren = hasChildren != 0
			item.HasAttachments = hasAttachments != 0
			item.IsCloned = isCloned != 0
			return item, nil
		},
	)
	if !ok {
		return
	}
	writePageHeaders(w, page, total)
	writeJSON(w, http.StatusOK, items)
}

func nullableQueryParent(parentID string) any {
	if parentID == "" {
		return nil
	}
	return parentID
}
