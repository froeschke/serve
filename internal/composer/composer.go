package composer

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

type Manifest struct {
	Name       string            `json:"name"`
	Require    map[string]string `json:"require"`
	RequireDev map[string]string `json:"require-dev"`
	Config     struct {
		Platform     map[string]string `json:"platform"`
		PlatformDev  map[string]string `json:"platform-dev"`
		AllowPlugins map[string]bool   `json:"allow-plugins"`
	} `json:"config"`
	Scripts map[string]json.RawMessage `json:"scripts"`
	Extra   map[string]json.RawMessage `json:"extra"`
}

type Package struct {
	Name       string            `json:"name"`
	Version    string            `json:"version"`
	Require    map[string]string `json:"require"`
	RequireDev map[string]string `json:"require-dev"`
}

type Lock struct {
	Packages          []Package         `json:"packages"`
	PackagesDev       []Package         `json:"packages-dev"`
	Platform          map[string]string `json:"platform"`
	PlatformDev       map[string]string `json:"platform-dev"`
	PlatformOverrides map[string]string `json:"platform-overrides"`
	ContentHash       string            `json:"content-hash"`
}

func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("parse composer.json: %w", err)
	}
	if m.Require == nil {
		m.Require = map[string]string{}
	}
	if m.RequireDev == nil {
		m.RequireDev = map[string]string{}
	}
	return &m, nil
}

func ParseLock(data []byte) (*Lock, error) {
	var l Lock
	if err := json.Unmarshal(data, &l); err != nil {
		return nil, fmt.Errorf("parse composer.lock: %w", err)
	}
	return &l, nil
}

func PHPConstraints(m *Manifest, lock *Lock) ([]Constraint, error) {
	type entry struct{ source, value string }
	var entries []entry
	add := func(source, value string) {
		value = strings.TrimSpace(value)
		if value == "" || value == "*" {
			return
		}
		entries = append(entries, entry{source, value})
	}
	if m != nil {
		add("composer.json require.php", m.Require["php"])
		add("composer.json require-dev.php", m.RequireDev["php"])
		add("composer.json config.platform.php", pinToMinor(m.Config.Platform["php"]))
		add("composer.json config.platform-dev.php", pinToMinor(m.Config.PlatformDev["php"]))
	}
	if lock != nil {
		add("composer.lock platform.php", lock.Platform["php"])
		add("composer.lock platform-dev.php", lock.PlatformDev["php"])
		add("composer.lock platform-overrides.php", pinToMinor(lock.PlatformOverrides["php"]))
	}
	seen := map[string]bool{}
	var out []Constraint
	for _, e := range entries {
		if seen[e.value] {
			continue
		}
		seen[e.value] = true
		c, err := ParseConstraint(e.value)
		if err != nil {
			return nil, fmt.Errorf("%s %q: %w", e.source, e.value, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func pinToMinor(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if strings.ContainsAny(value, "^~><=*| ") || strings.HasPrefix(value, "dev-") {
		return value
	}
	parts := strings.Split(value, ".")
	if len(parts) >= 2 {
		return parts[0] + "." + parts[1] + ".*"
	}
	return value + ".*"
}

func Extensions(m *Manifest, lock *Lock) []string {
	set := map[string]bool{}
	addRequires := func(req map[string]string) {
		for name := range req {
			if ext, ok := normalizeExtension(name); ok {
				set[ext] = true
			}
		}
	}
	if m != nil {
		addRequires(m.Require)
		addRequires(m.RequireDev)
		addRequires(m.Config.Platform)
		addRequires(m.Config.PlatformDev)
	}
	if lock != nil {
		addRequires(lock.Platform)
		addRequires(lock.PlatformDev)
		for _, p := range lock.Packages {
			addRequires(p.Require)
		}
		for _, p := range lock.PackagesDev {
			addRequires(p.Require)
		}
	}
	out := make([]string, 0, len(set))
	for ext := range set {
		out = append(out, ext)
	}
	sort.Strings(out)
	return out
}

func normalizeExtension(name string) (string, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	if !strings.HasPrefix(name, "ext-") {
		return "", false
	}
	ext := strings.TrimPrefix(name, "ext-")
	ext = strings.ReplaceAll(ext, "-", "_")
	switch ext {
	case "", "zend", "standard", "composer_runtime_api", "composer_plugin_api":
		return "", false
	case "zend_opcache":
		ext = "opcache"
	case "zend_loader":
		return "", false
	}
	return ext, true
}

func HasPackage(m *Manifest, lock *Lock, name string) bool {
	name = strings.ToLower(name)
	if m != nil {
		if _, ok := m.Require[name]; ok {
			return true
		}
		if _, ok := m.RequireDev[name]; ok {
			return true
		}
	}
	if lock != nil {
		for _, p := range lock.Packages {
			if strings.EqualFold(p.Name, name) {
				return true
			}
		}
		for _, p := range lock.PackagesDev {
			if strings.EqualFold(p.Name, name) {
				return true
			}
		}
	}
	return false
}

func FrameworkPackage(m *Manifest) string {
	if m == nil {
		return ""
	}
	for _, candidate := range []string{"laravel/framework", "laravel/lumen-framework"} {
		if _, ok := m.Require[candidate]; ok {
			return candidate
		}
	}
	return ""
}
