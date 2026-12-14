package app

import (
	"bytes"
	"fmt"
	"text/template"

	"github.com/froeschke/serve/internal/assets"
	"github.com/froeschke/serve/internal/services"
	"github.com/froeschke/serve/internal/state"
)

func writePHPDockerfile(c *Context) error {
	data, err := services.GenerateDockerfile(services.DockerfileOptions{
		BaseImage:  c.Plan.PHP.Image,
		Extensions: c.Plan.PHP.Extensions,
		UID:        c.Plan.UID,
		GID:        c.Plan.GID,
	})
	if err != nil {
		return fmt.Errorf("generate PHP Dockerfile: %w", err)
	}
	return state.WriteFileAtomic(c.Plan.Generated["php-dockerfile"], []byte(data), 0o600)
}

func writeSupportFiles(c *Context) error {
	if c.Plan.HasService("php") {
		if err := state.WriteFileAtomic(c.Plan.Generated["php-ini"], []byte(assets.Read("php/php.ini")), 0o600); err != nil {
			return err
		}

		tmpl, err := template.New("www.conf").Parse(assets.Read("php/www.conf.tmpl"))
		if err != nil {
			return fmt.Errorf("parse embedded www.conf template: %w", err)
		}
		var fpm bytes.Buffer
		if err := tmpl.Execute(&fpm, struct{ UID, GID int }{c.Plan.UID, c.Plan.GID}); err != nil {
			return fmt.Errorf("render www.conf: %w", err)
		}
		if err := state.WriteFileAtomic(c.Plan.Generated["fpm-conf"], fpm.Bytes(), 0o600); err != nil {
			return err
		}

		if err := state.WriteFileAtomic(c.Plan.Generated["nginx-conf"], []byte(assets.Read("nginx/default.conf")), 0o600); err != nil {
			return err
		}

		if c.Plan.Database.Pgvector {
			if err := state.WriteFileAtomic(c.Plan.Generated["pgvector-init"], []byte(services.PgvectorInitSQL), 0o600); err != nil {
				return err
			}
		}
	}

	if c.Plan.Node.Enabled && c.Plan.Node.DevServer == "vite" {
		if err := state.WriteFileAtomic(c.Plan.Generated["vite-wrapper"], []byte(assets.Read("vite/vite-server.mjs")), 0o600); err != nil {
			return err
		}
	}
	return nil
}
