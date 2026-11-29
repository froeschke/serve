package app

import (
	"context"
	"fmt"
)

// ensurePgvector makes the extension available on database volumes that were
// created before pgvector was enabled. Fresh volumes already run the generated
// initdb script, so this is only a cheap idempotent upgrade path.
func (a *App) ensurePgvector(ctx context.Context, c *Context) error {
	if !c.Plan.Database.Pgvector || !c.Plan.HasService("db") {
		return nil
	}
	_, err := a.Docker.ComposeExecOutput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db",
		"sh", "-lc", `PGPASSWORD="$POSTGRES_PASSWORD" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -c "CREATE EXTENSION IF NOT EXISTS vector"`)
	if err != nil {
		return fmt.Errorf("enable pgvector extension: %w", err)
	}
	return nil
}
