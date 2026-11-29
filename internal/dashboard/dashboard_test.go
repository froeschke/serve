package dashboard

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeSource struct {
	report *Report
	err    error
}

func (f fakeSource) Dashboard(context.Context) (*Report, error) {
	return f.report, f.err
}

func TestIndexAndAPI(t *testing.T) {
	report := &Report{
		GeneratedAt: time.Now().UTC(),
		Proxy:       Proxy{Running: true, Healthy: true, HTTPSPort: 443},
		Projects: []Project{{
			ID:      "serve-shop-a1b2c3",
			Name:    "shop",
			Status:  "running",
			Primary: true,
			URLs:    map[string]string{"app": "https://shop.localhost", "tunnel": "https://demo.trycloudflare.com"},
			Tunnel:  &Tunnel{Running: true, URL: "https://demo.trycloudflare.com"},
			Services: []Service{{
				ID: "php", State: "running", Health: "healthy", Running: true,
			}},
		}},
	}
	server := httptest.NewServer(Handler(fakeSource{report: report}))
	defer server.Close()

	response, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("index status = %d", response.StatusCode)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.Contains(contentType, "text/html") {
		t.Fatalf("content type = %q", contentType)
	}
	if response.Header.Get("Content-Security-Policy") == "" {
		t.Fatal("missing content security policy")
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "setInterval(refresh, 15000)") {
		t.Fatal("dashboard refresh interval is not 15 seconds")
	}

	apiResponse, err := http.Get(server.URL + "/api/projects")
	if err != nil {
		t.Fatal(err)
	}
	defer apiResponse.Body.Close()
	var got Report
	if err := json.NewDecoder(apiResponse.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Projects) != 1 || got.Projects[0].ID != report.Projects[0].ID {
		t.Fatalf("unexpected report: %+v", got)
	}
	if !got.Proxy.Running {
		t.Fatal("proxy status missing")
	}
	if got.Projects[0].Tunnel == nil || !got.Projects[0].Tunnel.Running || got.Projects[0].Tunnel.URL == "" {
		t.Fatalf("tunnel status missing: %+v", got.Projects[0].Tunnel)
	}
}

func TestAPIMethodAndErrors(t *testing.T) {
	server := httptest.NewServer(Handler(fakeSource{err: context.Canceled}))
	defer server.Close()

	response, err := http.Post(server.URL+"/api/projects", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status = %d", response.StatusCode)
	}

	response, err = http.Get(server.URL + "/api/projects")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusInternalServerError {
		t.Fatalf("error status = %d", response.StatusCode)
	}
}
