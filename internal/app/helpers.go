package app

import (
	"os"
	"os/exec"
	"os/user"
	"strconv"
)

func currentUID() int {
	if u, err := user.Current(); err == nil {
		if id, err := strconv.Atoi(u.Uid); err == nil {
			return id
		}
	}
	return 0
}

func currentGID() int {
	if u, err := user.Current(); err == nil {
		if id, err := strconv.Atoi(u.Gid); err == nil {
			return id
		}
	}
	return 0
}

func lookPath(name string) (string, error) { return exec.LookPath(name) }

func runDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	cmd.Env = os.Environ()
	return cmd.Start()
}
