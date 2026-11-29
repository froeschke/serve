package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Global struct {
	Version   int             `yaml:"version"`
	Proxy     GlobalProxy     `yaml:"proxy,omitempty"`
	Certs     GlobalCerts     `yaml:"certs,omitempty"`
	Node      GlobalNode      `yaml:"node,omitempty"`
	PHP       GlobalPHP       `yaml:"php,omitempty"`
	Workspace GlobalWorkspace `yaml:"workspace,omitempty"`
}

type GlobalProxy struct {
	Image     string `yaml:"image,omitempty"`
	HTTPPort  int    `yaml:"http_port,omitempty"`
	HTTPSPort int    `yaml:"https_port,omitempty"`
}

type GlobalCerts struct {
	Provider string `yaml:"provider,omitempty"`
}

type GlobalNode struct {
	Version string `yaml:"version,omitempty"`
}

type GlobalPHP struct {
	Version string `yaml:"version,omitempty"`
}

type GlobalWorkspace struct {
	Root string `yaml:"root,omitempty"`
}

func DefaultGlobal() Global {
	return Global{
		Version: 1,
		Proxy: GlobalProxy{
			Image:     "traefik:v3.8.0",
			HTTPPort:  80,
			HTTPSPort: 443,
		},
		Certs: GlobalCerts{Provider: "auto"},
		Node:  GlobalNode{Version: "22"},
	}
}

func LoadGlobal(path string) (Global, error) {
	g := DefaultGlobal()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return g, nil
	}
	if err != nil {
		return g, fmt.Errorf("read %s: %w", path, err)
	}
	if err := checkGlobalKeys(b, path); err != nil {
		return g, err
	}
	dec := yaml.NewDecoder(strings.NewReader(string(b)))
	dec.KnownFields(true)
	if err := dec.Decode(&g); err != nil {
		return g, fmt.Errorf("%s: %w", path, err)
	}
	if g.Version == 0 {
		g.Version = 1
	}
	if g.Version != 1 {
		return g, fmt.Errorf("%s: unsupported version %d", path, g.Version)
	}
	if g.Proxy.Image == "" {
		g.Proxy.Image = DefaultGlobal().Proxy.Image
	}
	if g.Proxy.HTTPPort == 0 {
		g.Proxy.HTTPPort = 80
	}
	if g.Proxy.HTTPSPort == 0 {
		g.Proxy.HTTPSPort = 443
	}
	if g.Node.Version == "" {
		g.Node.Version = DefaultGlobal().Node.Version
	}
	switch g.Certs.Provider {
	case "", "auto":
		g.Certs.Provider = "auto"
	case "mkcert", "internal":
	default:
		return g, fmt.Errorf("%s: certs.provider must be mkcert or internal", path)
	}
	if g.Workspace.Root != "" {
		expanded, err := ExpandHome(g.Workspace.Root)
		if err != nil {
			return g, fmt.Errorf("%s: workspace.root: %w", path, err)
		}
		g.Workspace.Root = expanded
	}
	return g, nil
}

func checkGlobalKeys(data []byte, source string) error {
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	allowed := map[string]map[string]bool{
		"":          set("version", "proxy", "certs", "node", "php", "workspace"),
		"proxy":     set("image", "http_port", "https_port"),
		"certs":     set("provider"),
		"node":      set("version"),
		"php":       set("version"),
		"workspace": set("root"),
	}
	var walk func(*yaml.Node, string) error
	walk = func(n *yaml.Node, path string) error {
		if n.Kind == yaml.DocumentNode {
			if len(n.Content) == 0 {
				return nil
			}
			return walk(n.Content[0], path)
		}
		if n.Kind != yaml.MappingNode {
			return nil
		}
		keys, ok := allowed[path]
		if !ok {
			return nil
		}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			if !keys[k.Value] {
				hint := ""
				if s := closestKey(k.Value, keys); s != "" {
					hint = fmt.Sprintf(" (did you mean %q?)", s)
				}
				return fmt.Errorf("%s:%d: unknown key %q%s", source, k.Line, k.Value, hint)
			}
			child := k.Value
			if path != "" {
				child = path + "." + k.Value
			}
			if err := walk(v, child); err != nil {
				return err
			}
		}
		return nil
	}
	return walk(&node, "")
}

func ExpandHome(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if path == "~" {
			return home, nil
		}
		return filepath.Join(home, path[2:]), nil
	}
	return path, nil
}

func MarshalProject(p Project) ([]byte, error) {
	return yaml.Marshal(p)
}
