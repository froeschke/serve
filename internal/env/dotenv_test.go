package env

import "testing"

func TestParseDotenv(t *testing.T) {
	data := []byte(`# comment
APP_NAME="My App"
APP_ENV=local
export DB_HOST=db
DB_PASSWORD='p@ss#word'
QUOTED="line\nbreak"
EMPTY=
INLINE=value # trailing comment
`)
	values, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"APP_NAME":    "My App",
		"APP_ENV":     "local",
		"DB_HOST":     "db",
		"DB_PASSWORD": "p@ss#word",
		"QUOTED":      "line\nbreak",
		"EMPTY":       "",
		"INLINE":      "value",
	}
	for key, expected := range want {
		if values[key] != expected {
			t.Errorf("%s = %q, want %q", key, values[key], expected)
		}
	}
}

func TestRedaction(t *testing.T) {
	if got := Redact("DB_PASSWORD", "secret"); got == "secret" {
		t.Fatal("secret was not redacted")
	}
	if got := Redact("APP_NAME", "demo"); got != "demo" {
		t.Fatalf("non-secret changed: %q", got)
	}
	if got := RedactURLPassword("postgres://user:secret@db:5432/app"); got == "postgres://user:secret@db:5432/app" {
		t.Fatal("URL password was not redacted")
	}
}
