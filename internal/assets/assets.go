package assets

import (
	"embed"
	"fmt"
)

//go:embed files/php/php.ini files/php/www.conf.tmpl files/nginx/default.conf files/vite/vite-server.mjs
var files embed.FS

func Read(name string) string {
	b, err := files.ReadFile("files/" + name)
	if err != nil {
		panic(fmt.Sprintf("embedded asset %s is missing: %v", name, err))
	}
	return string(b)
}
