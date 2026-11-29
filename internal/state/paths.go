package state

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

type Paths struct {
	ConfigDir string
	DataDir   string
	StateDir  string
}

func Default() (Paths, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Paths{}, fmt.Errorf("resolve home directory: %w", err)
	}

	var p Paths
	switch runtime.GOOS {
	case "darwin":
		base := filepath.Join(home, "Library", "Application Support", "serve")
		p = Paths{ConfigDir: base, DataDir: base, StateDir: filepath.Join(base, "state")}
	case "windows":
		base, err := os.UserConfigDir()
		if err != nil {
			return Paths{}, fmt.Errorf("resolve config directory: %w", err)
		}
		base = filepath.Join(base, "serve")
		p = Paths{ConfigDir: base, DataDir: filepath.Join(base, "data"), StateDir: filepath.Join(base, "state")}
	default:
		p = Paths{
			ConfigDir: filepath.Join(xdg("XDG_CONFIG_HOME", filepath.Join(home, ".config")), "serve"),
			DataDir:   filepath.Join(xdg("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), "serve"),
			StateDir:  filepath.Join(xdg("XDG_STATE_HOME", filepath.Join(home, ".local", "state")), "serve"),
		}
	}

	if v := os.Getenv("SERVE_CONFIG_DIR"); v != "" {
		p.ConfigDir = v
	}
	if v := os.Getenv("SERVE_DATA_DIR"); v != "" {
		p.DataDir = v
	}
	if v := os.Getenv("SERVE_STATE_DIR"); v != "" {
		p.StateDir = v
	}
	return p, nil
}

func xdg(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

func (p Paths) Ensure() error {
	for _, dir := range []string{p.ConfigDir, p.DataDir, p.StateDir, p.ProjectsDir(), p.CertsDir(), p.ProxyDir(), p.LocksDir(), p.CacheDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	return nil
}

func (p Paths) GlobalConfig() string { return filepath.Join(p.ConfigDir, "config.yaml") }
func (p Paths) Registry() string     { return filepath.Join(p.StateDir, "registry.json") }
func (p Paths) ProjectsDir() string  { return filepath.Join(p.DataDir, "projects") }
func (p Paths) ProjectDir(id string) string {
	return filepath.Join(p.ProjectsDir(), id)
}
func (p Paths) ProjectStateDir(id string) string { return filepath.Join(p.StateDir, "projects", id) }
func (p Paths) CertsDir() string                 { return filepath.Join(p.DataDir, "certs") }
func (p Paths) ProxyDir() string                 { return filepath.Join(p.DataDir, "proxy") }
func (p Paths) LocksDir() string                 { return filepath.Join(p.StateDir, "locks") }
func (p Paths) CacheDir() string                 { return filepath.Join(p.DataDir, "cache") }
func (p Paths) SnapshotsDir() string             { return filepath.Join(p.DataDir, "snapshots") }

func (p Paths) EnsureProject(id string) (string, error) {
	dir := p.ProjectDir(id)
	for _, d := range []string{dir, p.ProjectStateDir(id), p.SnapshotsDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return "", fmt.Errorf("create project directory %s: %w", d, err)
		}
	}
	return dir, nil
}

func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".serve-tmp-*")
	if err != nil {
		return fmt.Errorf("create temporary file in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return fmt.Errorf("set permissions on %s: %w", tmpName, err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write %s: %w", tmpName, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("rename %s to %s: %w", tmpName, path, err)
	}
	return nil
}

var ErrNotExist = errors.New("not found")

func ReadFileIfExists(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return b, nil
}
