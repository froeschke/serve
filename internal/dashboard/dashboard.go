package dashboard

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

//go:embed index.html
var indexHTML []byte

type Service struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Health   string `json:"health,omitempty"`
	Status   string `json:"status,omitempty"`
	Image    string `json:"image,omitempty"`
	Running  bool   `json:"running"`
	ExitCode int    `json:"exitCode,omitempty"`
	Ports    []int  `json:"ports,omitempty"`
}

type Tunnel struct {
	Running bool   `json:"running"`
	URL     string `json:"url,omitempty"`
}

type Project struct {
	ID                  string            `json:"id"`
	Name                string            `json:"name"`
	Root                string            `json:"root"`
	Domain              string            `json:"domain,omitempty"`
	URLs                map[string]string `json:"urls,omitempty"`
	Tunnel              *Tunnel           `json:"tunnel,omitempty"`
	Status              string            `json:"status"`
	Primary             bool              `json:"primary"`
	RepositoryID        string            `json:"repositoryId,omitempty"`
	RepositoryName      string            `json:"repositoryName,omitempty"`
	WorkspaceID         string            `json:"workspaceId,omitempty"`
	GroupID             string            `json:"groupId,omitempty"`
	GroupName           string            `json:"groupName,omitempty"`
	GroupWorkspaceID    string            `json:"groupWorkspaceId,omitempty"`
	Branch              string            `json:"branch,omitempty"`
	SourceEnvironmentID string            `json:"sourceEnvironmentId,omitempty"`
	Ownership           string            `json:"ownership,omitempty"`
	CloneStatus         string            `json:"cloneStatus,omitempty"`
	UpdatedAt           time.Time         `json:"updatedAt"`
	Services            []Service         `json:"services"`
	Error               string            `json:"error,omitempty"`
}

type Proxy struct {
	Running   bool `json:"running"`
	Healthy   bool `json:"healthy"`
	HTTPSPort int  `json:"httpsPort"`
}

type Report struct {
	GeneratedAt time.Time `json:"generatedAt"`
	Proxy       Proxy     `json:"proxy"`
	DockerError string    `json:"dockerError,omitempty"`
	Projects    []Project `json:"projects"`
}

type Source interface {
	Dashboard(ctx context.Context) (*Report, error)
}

func Handler(source Source) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(indexHTML)
	})
	mux.HandleFunc("/api/projects", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		report, err := source.Dashboard(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(report)
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

type Server struct {
	Addr   string
	Source Source
}

func (s *Server) Serve(ctx context.Context, ready func(string)) error {
	if s.Source == nil {
		return errors.New("dashboard source is required")
	}
	addr := s.Addr
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	httpServer := &http.Server{
		Handler:           Handler(s.Source),
		ReadHeaderTimeout: 5 * time.Second,
	}
	if ready != nil {
		ready("http://" + ln.Addr().String())
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- httpServer.Serve(ln)
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}
