package state

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

func (p Paths) Lock(ctx context.Context, name string) (func(), error) {
	if err := os.MkdirAll(p.LocksDir(), 0o700); err != nil {
		return nil, fmt.Errorf("create lock directory: %w", err)
	}
	path := filepath.Join(p.LocksDir(), name+".lock")
	fl := flock.New(path)
	ok, err := fl.TryLockContext(ctx, 50*time.Millisecond)
	if err != nil {
		return nil, fmt.Errorf("acquire lock %s: %w", name, err)
	}
	if !ok {
		return nil, fmt.Errorf("timed out acquiring lock %s", name)
	}
	return func() { _ = fl.Unlock() }, nil
}
