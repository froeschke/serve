package toolconfig

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Mount struct {
	Source   string
	Target   string
	ReadOnly bool
}

type Config struct {
	Env    map[string]string
	Mounts []Mount
}

func Composer(home string) Config {
	cfg := Config{
		Env: map[string]string{
			"COMPOSER_HOME":      "/tmp/serve-composer",
			"COMPOSER_CACHE_DIR": "/tmp/serve-composer-cache",
			"HOME":               "/tmp",
		},
	}
	if home == "" {
		return cfg
	}
	dir := composerConfigDir(home, os.Getenv("COMPOSER_HOME"), os.Getenv("XDG_CONFIG_HOME"))
	if dir != "" {
		// Keep tokens in the user's files rather than Serve's state.
		for _, name := range []string{"auth.json", "config.json"} {
			src := filepath.Join(dir, name)
			if isFile(src) {
				cfg.Mounts = append(cfg.Mounts, Mount{Source: src, Target: "/tmp/serve-composer/" + name, ReadOnly: true})
			}
		}
	}
	if gitConfig := firstFile(filepath.Join(home, ".gitconfig"), filepath.Join(xdgConfig(home, os.Getenv("XDG_CONFIG_HOME")), "git", "config")); gitConfig != "" {
		cfg.Mounts = append(cfg.Mounts, Mount{Source: gitConfig, Target: "/tmp/serve-gitconfig", ReadOnly: true})
		cfg.Env["GIT_CONFIG_GLOBAL"] = "/tmp/serve-gitconfig"
	}
	if netrc := filepath.Join(home, ".netrc"); isFile(netrc) {
		cfg.Mounts = append(cfg.Mounts, Mount{Source: netrc, Target: "/tmp/.netrc", ReadOnly: true})
	}
	if auth := os.Getenv("COMPOSER_AUTH"); auth != "" {
		cfg.Env["COMPOSER_AUTH"] = auth
	}
	copyPrefixedEnv(cfg.Env, "COMPOSER_")
	cfg.Env["COMPOSER_HOME"] = "/tmp/serve-composer"
	cfg.Env["COMPOSER_CACHE_DIR"] = "/tmp/serve-composer-cache"
	copyProxyEnv(cfg.Env)
	sortMounts(cfg.Mounts)
	return cfg
}

func Node(home string) Config {
	cfg := Config{Env: map[string]string{"HOME": "/tmp"}}
	if home == "" {
		return cfg
	}
	files := []struct {
		name   string
		target string
	}{
		{".npmrc", "/tmp/.npmrc"},
		{".yarnrc", "/tmp/.yarnrc"},
		{".yarnrc.yml", "/tmp/.yarnrc.yml"},
	}
	for _, file := range files {
		src := filepath.Join(home, file.name)
		if isFile(src) {
			cfg.Mounts = append(cfg.Mounts, Mount{Source: src, Target: file.target, ReadOnly: true})
		}
	}
	if isFile(filepath.Join(home, ".npmrc")) {
		cfg.Env["NPM_CONFIG_USERCONFIG"] = "/tmp/.npmrc"
	}
	copyPrefixedEnv(cfg.Env, "NPM_CONFIG_", "YARN_", "PNPM_")
	if isFile(filepath.Join(home, ".npmrc")) {
		cfg.Env["NPM_CONFIG_USERCONFIG"] = "/tmp/.npmrc"
	} else {
		delete(cfg.Env, "NPM_CONFIG_USERCONFIG")
	}
	copyProxyEnv(cfg.Env)
	sortMounts(cfg.Mounts)
	return cfg
}

func (c Config) VolumeArgs() []string {
	var args []string
	for _, value := range c.VolumeSpecs() {
		args = append(args, "-v", value)
	}
	return args
}

func (c Config) VolumeSpecs() []string {
	var values []string
	for _, mount := range c.Mounts {
		value := mount.Source + ":" + mount.Target
		if mount.ReadOnly {
			value += ":ro"
		}
		values = append(values, value)
	}
	return values
}

func composerConfigDir(home, composerHome, xdg string) string {
	if composerHome != "" {
		return composerHome
	}
	candidates := []string{
		filepath.Join(xdgConfig(home, xdg), "composer"),
		filepath.Join(home, ".composer"),
	}
	for _, dir := range candidates {
		if isDir(dir) {
			return dir
		}
	}
	return ""
}

func xdgConfig(home, xdg string) string {
	if xdg != "" {
		return xdg
	}
	return filepath.Join(home, ".config")
}

func firstFile(paths ...string) string {
	for _, path := range paths {
		if isFile(path) {
			return path
		}
	}
	return ""
}

func copyPrefixedEnv(env map[string]string, prefixes ...string) {
	for _, item := range os.Environ() {
		key, value, ok := strings.Cut(item, "=")
		if !ok {
			continue
		}
		for _, prefix := range prefixes {
			if strings.HasPrefix(key, prefix) {
				if strings.HasSuffix(key, "_CACHE") || strings.HasSuffix(key, "_CACHE_FOLDER") || strings.HasSuffix(key, "_PREFIX") || strings.HasSuffix(key, "_HOME") {
					break
				}
				env[key] = value
				break
			}
		}
	}
}

func copyProxyEnv(env map[string]string) {
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"} {
		if value := os.Getenv(key); value != "" {
			env[key] = value
		}
	}
}

func sortMounts(mounts []Mount) {
	sort.Slice(mounts, func(i, j int) bool { return mounts[i].Target < mounts[j].Target })
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
