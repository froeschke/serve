package project

import "testing"

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"My Shop":      "my-shop",
		"  Foo__Bar  ": "foo-bar",
		"":             "project",
		"ümlaut":       "mlaut",
	}
	for input, want := range cases {
		if got := Slugify(input); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestIdentityIsStableAndPathSpecific(t *testing.T) {
	a := ID("/tmp/shop")
	b := ID("/tmp/shop")
	c := ID("/tmp/other-shop")
	if a != b {
		t.Fatal("identity must be stable for the same path")
	}
	if a == c {
		t.Fatal("identity must differ for different paths")
	}
	if len(a) < len("serve-shop-") {
		t.Fatalf("unexpected identity %q", a)
	}
}

func TestCanonicalCleansPath(t *testing.T) {
	got, err := Canonical("/tmp/../tmp/./shop")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/tmp/shop" {
		t.Fatalf("Canonical = %q", got)
	}
}
