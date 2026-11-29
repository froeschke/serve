package state

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

const RegistryVersion = 1

const (
	StatusRunning    = "running"
	StatusStopped    = "stopped"
	StatusIncomplete = "incomplete"
	StatusRemoved    = "removed"
)

const (
	ClonePending  = "pending"
	CloneRunning  = "running"
	CloneComplete = "complete"
	CloneFailed   = "failed"
	CloneSkipped  = "skipped"
)

const (
	OwnedByServe    = "serve"
	OwnedExternally = "external"
)

type Environment struct {
	ID                  string            `json:"id"`
	RepositoryID        string            `json:"repositoryId,omitempty"`
	WorkspaceID         string            `json:"workspaceId,omitempty"`
	Name                string            `json:"name"`
	Slug                string            `json:"slug,omitempty"`
	Root                string            `json:"root"`
	CanonicalRoot       string            `json:"canonicalRoot"`
	AppRelativePath     string            `json:"appRelativePath,omitempty"`
	Primary             bool              `json:"primary"`
	Domain              string            `json:"domain"`
	ComposeProject      string            `json:"composeProject"`
	Branch              string            `json:"branch,omitempty"`
	BaseCommit          string            `json:"baseCommit,omitempty"`
	SourceEnvironmentID string            `json:"sourceEnvironmentId,omitempty"`
	Ownership           string            `json:"ownership,omitempty"`
	CloneStatus         string            `json:"cloneStatus,omitempty"`
	CloneVersion        int               `json:"cloneVersion,omitempty"`
	ClonePolicy         string            `json:"clonePolicy,omitempty"`
	CloneSourceID       string            `json:"cloneSourceId,omitempty"`
	ClonedAt            *time.Time        `json:"clonedAt,omitempty"`
	URLs                map[string]string `json:"urls,omitempty"`
	Status              string            `json:"status"`
	Tombstone           bool              `json:"tombstone,omitempty"`
	CreatedAt           time.Time         `json:"createdAt"`
	UpdatedAt           time.Time         `json:"updatedAt"`
}

type Repository struct {
	ID                   string    `json:"id"`
	PrimaryEnvironmentID string    `json:"primaryEnvironmentId"`
	CommonDir            string    `json:"commonDir,omitempty"`
	GitRoot              string    `json:"gitRoot,omitempty"`
	Name                 string    `json:"name"`
	Slug                 string    `json:"slug"`
	CreatedAt            time.Time `json:"createdAt"`
}

type Registry struct {
	Version      int                     `json:"version"`
	Environments map[string]*Environment `json:"environments"`
	Repositories map[string]*Repository  `json:"repositories"`
	Domains      map[string]string       `json:"domains"`
}

func NewRegistry() *Registry {
	return &Registry{
		Version:      RegistryVersion,
		Environments: map[string]*Environment{},
		Repositories: map[string]*Repository{},
		Domains:      map[string]string{},
	}
}

func LoadRegistry(p Paths) (*Registry, error) {
	b, err := ReadFileIfExists(p.Registry())
	if err != nil {
		return nil, fmt.Errorf("read registry: %w", err)
	}
	if b == nil {
		return NewRegistry(), nil
	}
	var r Registry
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("parse registry %s: %w (delete the file to reset Serve's registry; project data is not affected)", p.Registry(), err)
	}
	if r.Version != RegistryVersion {
		return nil, fmt.Errorf("registry version %d is not supported (expected %d)", r.Version, RegistryVersion)
	}
	if r.Environments == nil {
		r.Environments = map[string]*Environment{}
	}
	if r.Repositories == nil {
		r.Repositories = map[string]*Repository{}
	}
	if r.Domains == nil {
		r.Domains = map[string]string{}
	}
	return &r, nil
}

func (r *Registry) Save(p Paths) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encode registry: %w", err)
	}
	b = append(b, '\n')
	return WriteFileAtomic(p.Registry(), b, 0o600)
}

func WithRegistry(ctx context.Context, p Paths, fn func(*Registry) error) error {
	unlock, err := p.Lock(ctx, "registry")
	if err != nil {
		return err
	}
	defer unlock()

	r, err := LoadRegistry(p)
	if err != nil {
		return err
	}
	if err := fn(r); err != nil {
		return err
	}
	return r.Save(p)
}

func (r *Registry) EnvironmentByRoot(canonicalRoot string) *Environment {
	for _, e := range r.Environments {
		if e.CanonicalRoot == canonicalRoot && !e.Tombstone {
			return e
		}
	}
	return nil
}

func (r *Registry) EnvironmentByDomain(domain string) *Environment {
	id := r.Domains[domain]
	if id == "" {
		return nil
	}
	return r.Environments[id]
}

func (r *Registry) RepositoryByCommonDir(commonDir string) *Repository {
	for _, repo := range r.Repositories {
		if repo.CommonDir == commonDir {
			return repo
		}
	}
	return nil
}

func (r *Registry) PrimaryFor(repoID string) *Environment {
	repo, ok := r.Repositories[repoID]
	if !ok {
		return nil
	}
	return r.Environments[repo.PrimaryEnvironmentID]
}

func (r *Registry) WorkspacesFor(repoID string) []*Environment {
	var out []*Environment
	for _, e := range r.Environments {
		if e.RepositoryID == repoID && !e.Primary && !e.Tombstone {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (r *Registry) WorkspaceByName(repoID, name string) *Environment {
	for _, e := range r.WorkspacesFor(repoID) {
		if e.Name == name || e.WorkspaceID == name {
			return e
		}
	}
	return nil
}

func (r *Registry) ReserveDomain(domain, id string) error {
	if owner, ok := r.Domains[domain]; ok && owner != id {
		if e, exists := r.Environments[owner]; exists && !e.Tombstone {
			return fmt.Errorf("domain %s is already reserved by environment %s", domain, owner)
		}
	}
	r.Domains[domain] = id
	return nil
}

func (r *Registry) ReleaseDomains(id string) {
	for domain, owner := range r.Domains {
		if owner == id {
			delete(r.Domains, domain)
		}
	}
}

func (r *Registry) RemoveEnvironment(id string) {
	delete(r.Environments, id)
	r.ReleaseDomains(id)
}

func (r *Registry) FindEnvironmentByID(id string) *Environment {
	if r == nil {
		return nil
	}
	return r.Environments[id]
}

func (e *Environment) Touch() { e.UpdatedAt = time.Now().UTC() }
