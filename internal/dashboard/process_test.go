package dashboard

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestHealthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	}))
	defer server.Close()
	parsed, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	var number int
	if _, err := fmt.Sscanf(port, "%d", &number); err != nil {
		t.Fatal(err)
	}
	if !Healthy(number) {
		t.Fatal("healthy dashboard was not detected")
	}
}

func TestStopProcessWithoutPIDIsSafe(t *testing.T) {
	if err := StopProcess(8787, t.TempDir()+"/missing.pid"); err != nil {
		t.Fatal(err)
	}
}
