package composer

import "testing"

func TestConstraintMatching(t *testing.T) {
	cases := []struct {
		constraint string
		version    string
		want       bool
	}{
		{"^8.2", "8.2.0", true},
		{"^8.2", "8.4.9", true},
		{"^8.2", "9.0.0", false},
		{"~8.3.0", "8.3.9", true},
		{"~8.3.0", "8.4.0", false},
		{">=8.2 <8.5", "8.4.1", true},
		{">=8.2 <8.5", "8.5.0", false},
		{"8.2.*", "8.2.14", true},
		{"8.2.*", "8.3.0", false},
		{"8.2.* || 8.4.*", "8.4.2", true},
		{"8.2.* || 8.4.*", "8.3.0", false},
		{"*", "8.2.0", true},
	}
	for _, tc := range cases {
		c, err := ParseConstraint(tc.constraint)
		if err != nil {
			t.Fatalf("ParseConstraint(%q): %v", tc.constraint, err)
		}
		if got := c.Match(tc.version); got != tc.want {
			t.Errorf("%s matches %s = %t, want %t", tc.constraint, tc.version, got, tc.want)
		}
	}
}

func TestResolvePHP(t *testing.T) {
	candidates := []string{"8.2", "8.3", "8.4"}
	c, err := ParseConstraint("^8.2")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ResolvePHP(candidates, []Constraint{c})
	if err != nil {
		t.Fatal(err)
	}
	if got != "8.2" {
		t.Fatalf("ResolvePHP = %s, want lowest supported 8.2", got)
	}

	atLeast83, err := ParseConstraint(">=8.3")
	if err != nil {
		t.Fatal(err)
	}
	got, err = ResolvePHP(candidates, []Constraint{atLeast83})
	if err != nil {
		t.Fatal(err)
	}
	if got != "8.3" {
		t.Fatalf("ResolvePHP = %s, want 8.3", got)
	}

	impossible, err := ParseConstraint(">=9.0")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ResolvePHP(candidates, []Constraint{impossible}); err == nil {
		t.Fatal("expected an error for an unsatisfiable constraint")
	}
}

func TestPHPConstraintsIncludePlatform(t *testing.T) {
	manifest := []byte(`{
		"require": {"php": "^8.2", "laravel/framework": "^12.0"},
		"config": {"platform": {"php": "8.3.4"}}
	}`)
	m, err := ParseManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	constraints, err := PHPConstraints(m, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(constraints) == 0 {
		t.Fatal("expected constraints")
	}
	found := false
	for _, c := range constraints {
		if c.String() == "8.3.*" {
			found = true
		}
	}
	if !found {
		t.Fatalf("platform pin was not normalized to 8.3.*: %v", constraints)
	}
}

func TestExtensionsFromManifest(t *testing.T) {
	manifest := []byte(`{
		"require": {"ext-redis": "*", "ext-pdo": "*"},
		"require-dev": {"ext-xdebug": "*"}
	}`)
	m, err := ParseManifest(manifest)
	if err != nil {
		t.Fatal(err)
	}
	exts := Extensions(m, nil)
	want := map[string]bool{"redis": true, "pdo": true, "xdebug": true}
	for _, ext := range exts {
		delete(want, ext)
	}
	if len(want) != 0 {
		t.Fatalf("missing extensions: %v (got %v)", want, exts)
	}
}
