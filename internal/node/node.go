package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/froeschke/serve/internal/composer"
)

var SupportedNodeMajors = []string{"22", "24"}

const DefaultNodeMajor = "22"

const (
	// DevServerVite is Laravel's Vite integration: a generated wrapper drives
	// Vite and maintains the public/hot file.
	DevServerVite = "vite"
	// DevServerNode runs the package's own dev script as a standalone server.
	DevServerNode = "node"
)

type Detection struct {
	Present        bool              `json:"present"`
	Directory      string            `json:"directory,omitempty"`
	PackageManager string            `json:"packageManager"`
	Version        string            `json:"version"`
	VersionSource  string            `json:"versionSource"`
	Script         string            `json:"script"`
	HasScript      bool              `json:"hasScript"`
	HasVite        bool              `json:"hasVite"`
	Framework      string            `json:"framework,omitempty"`
	DevServer      string            `json:"devServer,omitempty"`
	ViteConfig     string            `json:"viteConfig,omitempty"`
	Lockfile       string            `json:"lockfile,omitempty"`
	Scripts        map[string]string `json:"scripts,omitempty"`
}

type packageJSON struct {
	PackageManager  string            `json:"packageManager"`
	Engines         map[string]string `json:"engines"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
}

var digitsOnly = regexp.MustCompile(`^[0-9]+$`)

func Detect(root string, packageData []byte, configuredVersion, configuredPM string) (Detection, error) {
	d := Detection{PackageManager: "npm", Version: DefaultNodeMajor, VersionSource: "serve default", Scripts: map[string]string{}}
	if packageData == nil {
		if configuredVersion != "" {
			d.Version = configuredVersion
			d.VersionSource = "serve.yaml"
		}
		return d, nil
	}
	d.Present = true
	var pkg packageJSON
	if err := json.Unmarshal(packageData, &pkg); err != nil {
		return d, fmt.Errorf("parse package.json: %w", err)
	}
	d.Scripts = pkg.Scripts
	if script, ok := pkg.Scripts["dev"]; ok && strings.TrimSpace(script) != "" {
		d.Script = "dev"
		d.HasScript = true
	}
	d.HasVite = hasDependency(pkg, "vite")
	if config := hasConfigFile(root, viteConfigNames); config != "" {
		d.ViteConfig = config
		d.HasVite = true
	}
	d.Framework = frameworkFor(pkg)
	switch {
	case d.HasScript:
		d.DevServer = DevServerForScript(pkg.Scripts["dev"])
		if d.DevServer == DevServerVite {
			d.HasVite = true
		}
	case d.HasVite:
		d.DevServer = DevServerVite
	}

	switch {
	case configuredPM != "":
		d.PackageManager = configuredPM
	case pkg.PackageManager != "":
		pm, _, _ := strings.Cut(pkg.PackageManager, "@")
		if pm != "" {
			d.PackageManager = pm
		}
	default:
		if lock := detectLockfile(root); lock != "" {
			d.PackageManager = lock
		}
	}
	if d.PackageManager == "" {
		d.PackageManager = "npm"
	}

	if configuredVersion != "" {
		d.Version = configuredVersion
		d.VersionSource = "serve.yaml"
	} else if v, source := versionFile(root); v != "" {
		d.Version = v
		d.VersionSource = source
	} else if constraint := pkg.Engines["node"]; constraint != "" {
		if v, err := resolveEngines(constraint); err == nil {
			d.Version = v
			d.VersionSource = "package.json engines.node"
		}
	}
	return d, nil
}

var viteConfigNames = []string{
	"vite.config.js", "vite.config.mjs", "vite.config.ts",
	"vite.config.cjs", "vite.config.mts", "vite.config.cts",
}

// Locate resolves the directory that contains package.json. A configured
// directory is validated strictly. Without one, Serve accepts the project root
// when it already looks like a Node app and otherwise looks for a conventional
// nested frontend such as frontend/, client/, web/ or nuxt/.
func Locate(root, configured string) (string, error) {
	if configured != "" {
		rel, err := relativeDir(configured)
		if err != nil {
			return "", err
		}
		abs := filepath.Join(root, rel)
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("node.directory %q: %w", configured, err)
		}
		if !info.IsDir() {
			return "", fmt.Errorf("node.directory %q is not a directory", configured)
		}
		if !fileExists(filepath.Join(abs, "package.json")) {
			return "", fmt.Errorf("node.directory %q does not contain package.json", configured)
		}
		return rel, nil
	}
	if hasConfigFile(root, viteConfigNames) != "" || packageHasDevServer(filepath.Join(root, "package.json")) {
		return "", nil
	}
	for _, name := range []string{"frontend", "client", "web", "app", "ui", "nuxt"} {
		if packageHasDevServer(filepath.Join(root, name, "package.json")) || hasConfigFile(filepath.Join(root, name), viteConfigNames) != "" {
			return name, nil
		}
	}
	return "", nil
}

// DevServerForScript classifies a package.json dev script. Only a script that
// invokes Vite itself uses Laravel's Vite integration; every other dev script
// is treated as a standalone server.
func DevServerForScript(script string) string {
	for _, field := range strings.Fields(script) {
		field = strings.Trim(field, `"'`)
		if field == "vite" || strings.HasSuffix(field, "/vite") {
			return DevServerVite
		}
	}
	return DevServerNode
}

// DefaultDevPort returns the port Serve proxies for a detected dev server.
func DefaultDevPort(devServer string) int {
	switch devServer {
	case DevServerNode:
		return 3000
	case DevServerVite:
		return 5173
	default:
		return 0
	}
}

func relativeDir(configured string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(configured))
	if clean == "." || clean == "" {
		return "", nil
	}
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("node.directory %q must stay inside the project root", configured)
	}
	return clean, nil
}

func hasConfigFile(root string, names []string) string {
	for _, name := range names {
		if fileExists(filepath.Join(root, name)) {
			return name
		}
	}
	return ""
}

func hasDependency(pkg packageJSON, name string) bool {
	_, inDeps := pkg.Dependencies[name]
	_, inDevDeps := pkg.DevDependencies[name]
	return inDeps || inDevDeps
}

// frameworkFor names the frontend framework behind a package so it can get a
// readable service subdomain such as nuxt.shop.localhost. More specific
// frameworks come before their underlying bundler: Nuxt and Astro both depend
// on Vite but should not be published as vite.shop.localhost.
func frameworkFor(pkg packageJSON) string {
	for _, candidate := range []struct {
		dependency string
		label      string
	}{
		{"nuxt", "nuxt"},
		{"next", "next"},
		{"@sveltejs/kit", "sveltekit"},
		{"@remix-run/dev", "remix"},
		{"@remix-run/react", "remix"},
		{"astro", "astro"},
		{"gatsby", "gatsby"},
		{"@angular/core", "angular"},
		{"vite", "vite"},
	} {
		if hasDependency(pkg, candidate.dependency) {
			return candidate.label
		}
	}
	return ""
}

func packageHasDevServer(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var pkg packageJSON
	if err := json.Unmarshal(data, &pkg); err != nil {
		return false
	}
	return strings.TrimSpace(pkg.Scripts["dev"]) != ""
}

func detectLockfile(root string) string {
	candidates := []struct{ file, pm string }{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"bun.lock", "bun"},
		{"bun.lockb", "bun"},
		{"package-lock.json", "npm"},
		{"npm-shrinkwrap.json", "npm"},
	}
	for _, c := range candidates {
		if fileExists(filepath.Join(root, c.file)) {
			return c.pm
		}
	}
	return ""
}

func Lockfile(root, pm string) string {
	candidates := map[string][]string{
		"npm":  {"package-lock.json", "npm-shrinkwrap.json"},
		"pnpm": {"pnpm-lock.yaml"},
		"yarn": {"yarn.lock"},
		"bun":  {"bun.lock", "bun.lockb"},
	}
	for _, name := range candidates[pm] {
		if fileExists(filepath.Join(root, name)) {
			return name
		}
	}
	return ""
}

func versionFile(root string) (string, string) {
	for _, name := range []string{".nvmrc", ".node-version"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		raw := strings.TrimSpace(string(b))
		raw = strings.TrimPrefix(raw, "v")
		if raw == "" {
			continue
		}
		if digitsOnly.MatchString(raw) {
			return raw, name
		}
		if major := majorOf(raw); major != "" {
			return major, name
		}
	}
	return "", ""
}

func majorOf(version string) string {
	version = strings.TrimSpace(strings.TrimPrefix(version, "v"))
	if version == "" {
		return ""
	}
	first := strings.SplitN(version, ".", 2)[0]
	if digitsOnly.MatchString(first) {
		return first
	}
	return ""
}

func resolveEngines(constraint string) (string, error) {
	c, err := composer.ParseConstraint(constraint)
	if err != nil {
		return "", err
	}
	return composer.ResolvePHP(SupportedNodeMajors, []composer.Constraint{c})
}

func InstallCommand(root, pm, lockfile string) []string {
	switch pm {
	case "pnpm":
		if lockfile != "" {
			return []string{"corepack", "pnpm", "install", "--frozen-lockfile"}
		}
		return []string{"corepack", "pnpm", "install"}
	case "yarn":
		if lockfile != "" {
			flag := "--frozen-lockfile"
			if yarnBerry(root) {
				flag = "--immutable"
			}
			return []string{"corepack", "yarn", "install", flag}
		}
		return []string{"corepack", "yarn", "install"}
	case "bun":
		return []string{"bun", "install"}
	default:
		if lockfile != "" {
			return []string{"npm", "ci"}
		}
		return []string{"npm", "install"}
	}
}

func yarnBerry(root string) bool {
	b, err := os.ReadFile(filepath.Join(root, "yarn.lock"))
	if err != nil {
		return false
	}
	return strings.Contains(string(b), "__metadata:")
}

func RunCommand(pm, script string, extra ...string) []string {
	var cmd []string
	switch pm {
	case "pnpm":
		cmd = []string{"corepack", "pnpm", "run", script}
	case "yarn":
		cmd = []string{"corepack", "yarn", script}
	case "bun":
		cmd = []string{"bun", "run", script}
	default:
		cmd = []string{"npm", "run", script}
	}
	return append(cmd, extra...)
}

func PackageManagerBinary(pm string) string {
	switch pm {
	case "pnpm", "yarn", "bun":
		return pm
	default:
		return "npm"
	}
}

func ValidateMajor(v string) error {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	major := strings.SplitN(v, ".", 2)[0]
	n, err := strconv.Atoi(major)
	if err != nil || n < 0 {
		return fmt.Errorf("invalid Node version %q", v)
	}
	for _, supported := range SupportedNodeMajors {
		if major == supported {
			return nil
		}
	}
	return fmt.Errorf("Node %s is not in Serve's tested version table (%s)", major, strings.Join(SupportedNodeMajors, ", "))
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}
