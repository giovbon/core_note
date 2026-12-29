package httpapi

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"example.com/notes-core/backend/internal/database"
)

func TestHandlerCloseStopsMaintenanceBeforeDatabaseShutdown(t *testing.T) {
	db, err := database.Open(filepath.Join(t.TempDir(), "lifecycle.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	handler := New(db, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := handler.Close(ctx); err != nil {
		t.Fatalf("close application handler: %v", err)
	}
	select {
	case <-handler.server.closeDone:
	default:
		t.Fatal("application shutdown returned before maintenance loops stopped")
	}
}
