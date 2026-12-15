package state

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRegistryLoadsLegacyDataWithoutGroups(t *testing.T) {
	root := t.TempDir()
	paths := Paths{ConfigDir: root, DataDir: root, StateDir: filepath.Join(root, "state")}
	legacy := `{"version":1,"environments":{},"repositories":{},"domains":{}}`
	if err := os.MkdirAll(paths.StateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.Registry(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := LoadRegistry(paths)
	if err != nil {
		t.Fatal(err)
	}
	if reg.Groups == nil || reg.GroupWorkspaces == nil {
		t.Fatal("group maps were not initialized")
	}

	now := time.Now().UTC()
	reg.Groups["group-1"] = &Group{ID: "group-1", Name: "acme", Slug: "acme", Members: []string{"api", "web"}, CreatedAt: now, UpdatedAt: now}
	reg.GroupWorkspaces["gw-1"] = &GroupWorkspace{ID: "gw-1", GroupID: "group-1", Name: "payments", Members: map[string]string{"api": "api-payments", "web": "web-payments"}, CreatedAt: now, UpdatedAt: now}
	if err := reg.Save(paths); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadRegistry(paths)
	if err != nil {
		t.Fatal(err)
	}
	group := loaded.GroupByName("acme")
	if group == nil || group.ID != "group-1" {
		t.Fatalf("group = %+v", group)
	}
	if found := loaded.GroupForMember("web"); found == nil || found.ID != group.ID {
		t.Fatalf("GroupForMember = %+v", found)
	}
	gw := loaded.GroupWorkspaceByName(group.ID, "payments")
	if gw == nil || gw.Members["web"] != "web-payments" {
		t.Fatalf("group workspace = %+v", gw)
	}
}
