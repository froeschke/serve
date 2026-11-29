package dashboard

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const DefaultPort = 8787
const PublicURL = "https://localhost"

type ProcessStatus struct {
	Running bool   `json:"running"`
	Port    int    `json:"port"`
	URL     string `json:"url"`
	PID     int    `json:"pid,omitempty"`
}

func URL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

func Healthy(port int) bool {
	if port <= 0 {
		return false
	}
	client := &http.Client{Timeout: 750 * time.Millisecond}
	response, err := client.Get(URL(port) + "/healthz")
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK
}

func Status(port int, pidFile string) ProcessStatus {
	status := ProcessStatus{Port: port, URL: PublicURL, Running: Healthy(port)}
	if pid := readPID(pidFile); pid > 0 {
		status.PID = pid
	}
	return status
}

func EnsureProcess(port int, pidFile, logFile string) error {
	if port <= 0 {
		port = DefaultPort
	}
	if Healthy(port) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(pidFile), 0o700); err != nil {
		return err
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate serve executable: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err != nil {
		return err
	}
	logHandle, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open dashboard log: %w", err)
	}
	cmd := exec.Command(executable, "dashboard", "--internal", "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--quiet")
	cmd.Stdout = logHandle
	cmd.Stderr = logHandle
	cmd.Env = os.Environ()
	if err := cmd.Start(); err != nil {
		_ = logHandle.Close()
		return fmt.Errorf("start dashboard: %w", err)
	}
	_ = logHandle.Close()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if Healthy(port) {
			if err := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)+"\n"), 0o600); err != nil {
				_ = cmd.Process.Kill()
				return fmt.Errorf("write dashboard pid: %w", err)
			}
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return fmt.Errorf("dashboard did not become ready on %s; see %s", URL(port), logFile)
}

func StopProcess(port int, pidFile string) error {
	pid := readPID(pidFile)
	if pid <= 0 {
		return nil
	}
	if !Healthy(port) {
		_ = os.Remove(pidFile)
		return nil
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		_ = os.Remove(pidFile)
		return nil
	}
	if err := process.Signal(os.Interrupt); err != nil {
		_ = process.Kill()
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !Healthy(port) {
			_ = os.Remove(pidFile)
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = process.Kill()
	_ = os.Remove(pidFile)
	return nil
}

func readPID(path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 {
		return 0
	}
	return pid
}
