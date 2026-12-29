package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

type notePathStep struct {
	NoteID   string `json:"noteId"`
	BranchID string `json:"branchId"`
}

// A note can have several locations. Prefer the shortest path to the root,
// with a stable tie break, so opening from search or capture is deterministic.
func (s *Server) notePath(w http.ResponseWriter, r *http.Request) {
	var notes, branches string
	err := s.db.QueryRowContext(r.Context(), `
 WITH RECURSIVE paths(note_id,parent_id,notes,branches,visited,depth) AS (
   SELECT b.child_id,b.parent_id,b.child_id,b.id,'|'||b.child_id||'|',1
   FROM branches b JOIN notes n ON n.id=b.child_id
   WHERE b.child_id=? AND n.is_deleted=0 AND (? = '' OR b.id=?)
   UNION ALL
   SELECT b.child_id,b.parent_id,b.child_id||','||p.notes,b.id||','||p.branches,
          p.visited||b.child_id||'|',p.depth+1
   FROM paths p JOIN branches b ON b.child_id=p.parent_id
   JOIN notes n ON n.id=b.child_id
   WHERE n.is_deleted=0 AND p.depth<256 AND instr(p.visited,'|'||b.child_id||'|')=0
 )
 SELECT notes,branches FROM paths WHERE parent_id IS NULL
 ORDER BY depth,branches LIMIT 1
 `, r.PathValue("id"), r.URL.Query().Get("branchId"), r.URL.Query().Get("branchId")).Scan(&notes, &branches)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "path_not_found", "Caminho da nota não encontrado")
		return
	}
	if err != nil {
		writeError(w, 500, "database_error", "Não foi possível localizar a nota")
		return
	}
	ns, bs := strings.Split(notes, ","), strings.Split(branches, ",")
	steps := make([]notePathStep, 0, len(ns))
	for i := range ns {
		steps = append(steps, notePathStep{NoteID: ns[i], BranchID: bs[i]})
	}
	writeJSON(w, 200, steps)
}
