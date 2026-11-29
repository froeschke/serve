package app

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/state"
)

type Snapshot struct {
	Name      string    `json:"name"`
	ProjectID string    `json:"projectId"`
	Driver    string    `json:"driver"`
	File      string    `json:"file"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}

var snapshotNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

func (a *App) CreateSnapshot(ctx context.Context, target, name string) (*Snapshot, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	if c.Plan.Database.Driver == "" || c.Plan.Database.Driver == "none" {
		return nil, fmt.Errorf("this project has no managed database to snapshot")
	}
	if name == "" {
		name = time.Now().UTC().Format("20060102-150405")
	}
	name = strings.ToLower(strings.TrimSpace(name))
	if !snapshotNamePattern.MatchString(name) {
		return nil, fmt.Errorf("snapshot name %q must match %s", name, snapshotNamePattern)
	}
	if err := a.requireDocker(ctx); err != nil && c.Plan.Database.Driver != "sqlite" {
		return nil, err
	}
	raw, ext, err := a.dumpDatabase(ctx, c)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	dir := filepath.Join(a.Paths.SnapshotsDir(), c.Plan.ProjectID)
	file := filepath.Join(dir, name+ext+".gz")
	if err := state.WriteFileAtomic(file, buf.Bytes(), 0o600); err != nil {
		return nil, err
	}
	return &Snapshot{
		Name:      name,
		ProjectID: c.Plan.ProjectID,
		Driver:    c.Plan.Database.Driver,
		File:      file,
		Size:      int64(buf.Len()),
		CreatedAt: time.Now().UTC(),
	}, nil
}

func (a *App) ListSnapshots(ctx context.Context, target string) ([]Snapshot, error) {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(a.Paths.SnapshotsDir(), c.Plan.ProjectID)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var out []Snapshot
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".gz")
		ext := filepath.Ext(name)
		name = strings.TrimSuffix(name, ext)
		out = append(out, Snapshot{
			Name:      name,
			ProjectID: c.Plan.ProjectID,
			Driver:    c.Plan.Database.Driver,
			File:      filepath.Join(dir, entry.Name()),
			Size:      info.Size(),
			CreatedAt: info.ModTime().UTC(),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

func (a *App) RestoreSnapshot(ctx context.Context, target, name string) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return err
	}
	file, err := a.findSnapshot(c, name)
	if err != nil {
		return err
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("open snapshot %s: %w", name, err)
	}
	defer gz.Close()
	if c.Plan.Database.Driver != "sqlite" {
		if err := a.requireDocker(ctx); err != nil {
			return err
		}
	}
	if err := a.restoreDatabase(ctx, c, gz); err != nil {
		return fmt.Errorf("restore snapshot %s: %w", name, err)
	}
	return nil
}

func (a *App) DeleteSnapshot(ctx context.Context, target, name string) error {
	c, err := a.Resolve(ctx, ResolveOptions{Target: target, Register: false})
	if err != nil {
		return err
	}
	file, err := a.findSnapshot(c, name)
	if err != nil {
		return err
	}
	return os.Remove(file)
}

func (a *App) findSnapshot(c *Context, name string) (string, error) {
	if !snapshotNamePattern.MatchString(name) {
		return "", fmt.Errorf("invalid snapshot name %q", name)
	}
	dir := filepath.Join(a.Paths.SnapshotsDir(), c.Plan.ProjectID)
	for _, ext := range []string{".sql", ".sqlite"} {
		file := filepath.Join(dir, name+ext+".gz")
		if _, err := os.Stat(file); err == nil {
			return file, nil
		}
	}
	return "", fmt.Errorf("snapshot %q does not exist; run `serve snapshot list`", name)
}

func (a *App) dumpDatabase(ctx context.Context, c *Context) ([]byte, string, error) {
	db := c.Plan.Database
	switch db.Driver {
	case "sqlite":
		path := filepath.Join(c.Root, filepath.FromSlash(db.SQLitePath))
		if _, err := os.Stat(path); err != nil {
			return nil, "", fmt.Errorf("SQLite database %s is missing; run `serve up` first", db.SQLitePath)
		}
		if _, err := lookPath("sqlite3"); err != nil {
			return nil, "", fmt.Errorf("sqlite3 CLI is required for a consistent SQLite snapshot; install it or use a managed database")
		}
		tmp, err := os.CreateTemp("", "serve-sqlite-*.db")
		if err != nil {
			return nil, "", err
		}
		tmpName := tmp.Name()
		_ = tmp.Close()
		defer os.Remove(tmpName)
		// A raw file copy can miss committed WAL pages.
		cmd := exec.CommandContext(ctx, "sqlite3", path, ".backup '"+strings.ReplaceAll(tmpName, "'", "''")+"'")
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, "", fmt.Errorf("sqlite online backup: %s: %w", strings.TrimSpace(string(out)), err)
		}
		data, err := os.ReadFile(tmpName)
		if err != nil {
			return nil, "", err
		}
		return data, ".sqlite", nil
	case "postgres":
		out, err := a.Docker.ComposeExecOutput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db",
			"sh", "-c", `PGPASSWORD="$POSTGRES_PASSWORD" pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists --no-owner --no-privileges`)
		return out, ".sql", err
	case "mysql":
		out, err := a.Docker.ComposeExecOutput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db",
			"sh", "-c", `MYSQL_PWD="$MYSQL_PASSWORD" mysqldump -u "$MYSQL_USER" "$MYSQL_DATABASE" --single-transaction --skip-lock-tables --no-tablespaces --routines --triggers --events`)
		return out, ".sql", err
	case "mariadb":
		out, err := a.Docker.ComposeExecOutput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db",
			"sh", "-c", `MYSQL_PWD="$MARIADB_PASSWORD" mariadb-dump -u "$MARIADB_USER" "$MARIADB_DATABASE" --single-transaction --skip-lock-tables --routines --triggers --events`)
		return out, ".sql", err
	default:
		return nil, "", fmt.Errorf("database driver %q does not support snapshots", db.Driver)
	}
}

func (a *App) restoreDatabase(ctx context.Context, c *Context, r io.Reader) error {
	db := c.Plan.Database
	switch db.Driver {
	case "sqlite":
		path := filepath.Join(c.Root, filepath.FromSlash(db.SQLitePath))
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		return state.WriteFileAtomic(path, data, 0o600)
	case "postgres":
		return a.Docker.ComposeExecInput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db", r,
			"sh", "-c", `PGPASSWORD="$POSTGRES_PASSWORD" psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1`)
	case "mysql":
		return a.Docker.ComposeExecInput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db", r,
			"sh", "-c", `MYSQL_PWD="$MYSQL_PASSWORD" mysql -u "$MYSQL_USER" "$MYSQL_DATABASE"`)
	case "mariadb":
		return a.Docker.ComposeExecInput(ctx, a.Paths.ProjectDir(c.Plan.ProjectID), c.Plan.ProjectID, a.composeFiles(c), "db", r,
			"sh", "-c", `MYSQL_PWD="$MARIADB_PASSWORD" mariadb -u "$MARIADB_USER" "$MARIADB_DATABASE"`)
	default:
		return fmt.Errorf("database driver %q does not support snapshots", db.Driver)
	}
}

func planJSON(p any) ([]byte, error) {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
