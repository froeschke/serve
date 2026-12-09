package certs

import (
	"context"
	"crypto/x509"
	"os"
	"path/filepath"
	"testing"

	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/state"
)

func TestInternalLeafCoversNestedServiceDomains(t *testing.T) {
	root := t.TempDir()
	paths := state.Paths{
		ConfigDir: filepath.Join(root, "config"),
		DataDir:   filepath.Join(root, "data"),
		StateDir:  filepath.Join(root, "state"),
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	reg := state.NewRegistry()
	for id, domain := range map[string]string{
		"serve-shop-abc123":    "shop.localhost",
		"serve-billing-def456": "shop-billing.localhost",
	} {
		reg.Environments[id] = &state.Environment{ID: id, Domain: domain}
	}
	if err := reg.Save(paths); err != nil {
		t.Fatal(err)
	}

	global := config.DefaultGlobal()
	global.Certs.Provider = ProviderInternal
	result, err := New(paths, global).Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !result.Regenerated {
		t.Fatal("first Ensure should generate a certificate")
	}
	again, err := New(paths, global).Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again.Regenerated {
		t.Fatal("a certificate that already covers every name should not be regenerated")
	}

	if again.Regenerated {
		t.Fatal("a certificate that already covers every name should not be regenerated")
	}

	reg.Environments["serve-later-ghi789"] = &state.Environment{ID: "serve-later-ghi789", Domain: "later.localhost"}
	if err := reg.Save(paths); err != nil {
		t.Fatal(err)
	}
	renewed, err := New(paths, global).Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !renewed.Regenerated {
		t.Fatal("registering a new project should regenerate the certificate")
	}

	cert, err := readLeaf(renewed.CertPath)
	if err != nil {
		t.Fatal(err)
	}
	caPEM, err := os.ReadFile(filepath.Join(paths.CertsDir(), "serve-local-ca.pem"))
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("could not load Serve's CA")
	}
	for _, name := range []string{
		"localhost",
		"shop.localhost",
		"mail.shop.localhost",
		"nuxt.shop.localhost",
		"vite.shop-billing.localhost",
		"mail.later.localhost",
	} {
		if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: name}); err != nil {
			t.Errorf("certificate does not cover %s: %v", name, err)
		}
	}
}

func TestDNSNamesIncludeProjectWildcards(t *testing.T) {
	root := t.TempDir()
	paths := state.Paths{
		ConfigDir: filepath.Join(root, "config"),
		DataDir:   filepath.Join(root, "data"),
		StateDir:  filepath.Join(root, "state"),
	}
	if err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	reg := state.NewRegistry()
	reg.Environments["serve-shop-abc123"] = &state.Environment{ID: "serve-shop-abc123", Domain: "shop.localhost"}
	reg.Environments["removed"] = &state.Environment{ID: "removed", Domain: "gone.localhost", Tombstone: true}
	if err := reg.Save(paths); err != nil {
		t.Fatal(err)
	}
	names := New(paths, config.DefaultGlobal()).dnsNames()
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	for _, want := range []string{"localhost", "*.localhost", "shop.localhost", "*.shop.localhost"} {
		if !set[want] {
			t.Errorf("dnsNames() is missing %q: %v", want, names)
		}
	}
	if set["gone.localhost"] || set["*.gone.localhost"] {
		t.Errorf("dnsNames() includes a tombstoned domain: %v", names)
	}
}
