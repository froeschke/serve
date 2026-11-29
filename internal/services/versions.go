package services

import (
	"fmt"
	"sort"
	"strings"
)

const (
	TraefikImage   = "traefik:v3.8.0"
	MailpitImage   = "axllent/mailpit:v1.34.0"
	FlociImage     = "floci/floci:2.5.0"
	AWSCLIImage    = "amazon/aws-cli:2.42.5"
	NginxImage     = "nginx:1.30.8-alpine"
	ComposerImage  = "composer:2.11.3"
	RedisImage     = "redis:7.4.12"
	SQLiteCheckImg = "alpine:3.23"
)

type PHPRelease struct {
	Minor string
	Image string
}

var PHPReleases = []PHPRelease{
	{Minor: "8.2", Image: "php:8.2-fpm-trixie"},
	{Minor: "8.3", Image: "php:8.3-fpm-trixie"},
	{Minor: "8.4", Image: "php:8.4-fpm-trixie"},
	{Minor: "8.5", Image: "php:8.5-fpm-trixie"},
}

func SupportedPHPMinors() []string {
	out := make([]string, len(PHPReleases))
	for i, r := range PHPReleases {
		out[i] = r.Minor
	}
	return out
}

func PHPImage(minor string) (string, error) {
	for _, r := range PHPReleases {
		if r.Minor == minor {
			return r.Image, nil
		}
	}
	return "", fmt.Errorf("PHP %s is not in Serve's tested table (%s)", minor, strings.Join(SupportedPHPMinors(), ", "))
}

type NodeRelease struct {
	Major string
	Image string
}

var NodeReleases = []NodeRelease{
	{Major: "22", Image: "node:22.23.5-alpine"},
	{Major: "24", Image: "node:24.22.3-alpine"},
}

func NodeImage(major string) (string, error) {
	major = strings.TrimPrefix(strings.TrimSpace(major), "v")
	major = strings.SplitN(major, ".", 2)[0]
	for _, r := range NodeReleases {
		if r.Major == major {
			return r.Image, nil
		}
	}
	return "", fmt.Errorf("Node %s is not in Serve's tested table (22, 24)", major)
}

type databaseRelease struct {
	Version string
	Image   string
}

var databaseReleases = map[string][]databaseRelease{
	"postgres": {
		{Version: "16", Image: "postgres:16.16-trixie"},
		{Version: "17", Image: "postgres:17.12-trixie"},
		{Version: "18", Image: "postgres:18.7-trixie"},
	},
	"mysql": {
		{Version: "8.4", Image: "mysql:8.4.13"},
	},
	"mariadb": {
		{Version: "11.8", Image: "mariadb:11.8.10"},
	},
}

func DefaultDatabaseVersion(driver string) string {
	switch driver {
	case "postgres":
		return "17"
	case "mysql":
		return "8.4"
	case "mariadb":
		return "11.8"
	}
	return ""
}

func DatabaseImage(driver, version string) (string, error) {
	releases, ok := databaseReleases[driver]
	if !ok {
		return "", fmt.Errorf("database driver %q has no managed image", driver)
	}
	if version == "" {
		version = DefaultDatabaseVersion(driver)
	}
	for _, r := range releases {
		if version == r.Version || strings.HasPrefix(version, r.Version+".") {
			return r.Image, nil
		}
	}
	var supported []string
	for _, r := range releases {
		supported = append(supported, r.Version)
	}
	return "", fmt.Errorf("%s %s is not in Serve's tested table (%s)", driver, version, strings.Join(supported, ", "))
}

func DatabasePort(driver string) int {
	switch driver {
	case "postgres":
		return 5432
	case "mysql", "mariadb":
		return 3306
	}
	return 0
}

type Strategy string

const (
	StrategyBuiltin     Strategy = "builtin"
	StrategyInstall     Strategy = "docker-php-ext-install"
	StrategyPECL        Strategy = "pecl"
	StrategyUnsupported Strategy = "unsupported"
)

type ExtensionSpec struct {
	Name      string
	Strategy  Strategy
	Apt       []string
	Configure []string
	PECL      string
}

var extensionSpecs = map[string]ExtensionSpec{

	"core": {Strategy: StrategyBuiltin}, "ctype": {Strategy: StrategyBuiltin},
	"curl": {Strategy: StrategyBuiltin}, "date": {Strategy: StrategyBuiltin},
	"dom": {Strategy: StrategyBuiltin}, "fileinfo": {Strategy: StrategyBuiltin},
	"filter": {Strategy: StrategyBuiltin}, "ftp": {Strategy: StrategyBuiltin},
	"hash": {Strategy: StrategyBuiltin}, "iconv": {Strategy: StrategyBuiltin},
	"json": {Strategy: StrategyBuiltin}, "libxml": {Strategy: StrategyBuiltin},
	"mbstring": {Strategy: StrategyBuiltin}, "mysqlnd": {Strategy: StrategyBuiltin},
	"openssl": {Strategy: StrategyBuiltin}, "pcre": {Strategy: StrategyBuiltin},
	"pdo": {Strategy: StrategyBuiltin}, "pdo_sqlite": {Strategy: StrategyBuiltin},
	"phar": {Strategy: StrategyBuiltin}, "posix": {Strategy: StrategyBuiltin},
	"random": {Strategy: StrategyBuiltin}, "readline": {Strategy: StrategyBuiltin},
	"reflection": {Strategy: StrategyBuiltin}, "session": {Strategy: StrategyBuiltin},
	"simplexml": {Strategy: StrategyBuiltin}, "sodium": {Strategy: StrategyBuiltin},
	"spl": {Strategy: StrategyBuiltin}, "sqlite3": {Strategy: StrategyBuiltin},
	"standard": {Strategy: StrategyBuiltin}, "tokenizer": {Strategy: StrategyBuiltin},
	"xml": {Strategy: StrategyBuiltin}, "xmlreader": {Strategy: StrategyBuiltin},
	"xmlwriter": {Strategy: StrategyBuiltin}, "zlib": {Strategy: StrategyBuiltin},

	"bcmath":   {Strategy: StrategyInstall},
	"bz2":      {Strategy: StrategyInstall, Apt: []string{"libbz2-dev"}},
	"calendar": {Strategy: StrategyInstall},
	"dba":      {Strategy: StrategyInstall},
	"exif":     {Strategy: StrategyInstall},
	"ffi":      {Strategy: StrategyInstall, Apt: []string{"libffi-dev"}},
	"gd": {Strategy: StrategyInstall,
		Apt:       []string{"libpng-dev", "libjpeg62-turbo-dev", "libfreetype6-dev", "libwebp-dev"},
		Configure: []string{"--with-freetype", "--with-jpeg", "--with-webp"}},
	"gettext":      {Strategy: StrategyInstall},
	"gmp":          {Strategy: StrategyInstall, Apt: []string{"libgmp-dev"}},
	"imap":         {Strategy: StrategyInstall, Apt: []string{"libc-client-dev", "libkrb5-dev"}, Configure: []string{"--with-kerberos", "--with-imap-ssl"}},
	"intl":         {Strategy: StrategyInstall, Apt: []string{"libicu-dev"}},
	"ldap":         {Strategy: StrategyInstall, Apt: []string{"libldap2-dev"}},
	"mysqli":       {Strategy: StrategyInstall},
	"oci8":         {Strategy: StrategyUnsupported},
	"odbc":         {Strategy: StrategyInstall, Apt: []string{"unixodbc-dev"}},
	"opcache":      {Strategy: StrategyInstall},
	"pcntl":        {Strategy: StrategyInstall},
	"pdo_dblib":    {Strategy: StrategyInstall, Apt: []string{"freetds-dev"}},
	"pdo_firebird": {Strategy: StrategyInstall, Apt: []string{"firebird-dev"}},
	"pdo_mysql":    {Strategy: StrategyInstall},
	"pdo_odbc":     {Strategy: StrategyInstall, Apt: []string{"unixodbc-dev"}},
	"pdo_pgsql":    {Strategy: StrategyInstall, Apt: []string{"libpq-dev"}},
	"pgsql":        {Strategy: StrategyInstall, Apt: []string{"libpq-dev"}},
	"shmop":        {Strategy: StrategyInstall},
	"snmp":         {Strategy: StrategyInstall, Apt: []string{"libsnmp-dev"}},
	"soap":         {Strategy: StrategyInstall, Apt: []string{"libxml2-dev"}},
	"sockets":      {Strategy: StrategyInstall},
	"sysvmsg":      {Strategy: StrategyInstall},
	"sysvsem":      {Strategy: StrategyInstall},
	"sysvshm":      {Strategy: StrategyInstall},
	"tidy":         {Strategy: StrategyInstall, Apt: []string{"libtidy-dev"}},
	"xsl":          {Strategy: StrategyInstall, Apt: []string{"libxslt1-dev"}},
	"zip":          {Strategy: StrategyInstall, Apt: []string{"libzip-dev"}},

	"redis":     {Strategy: StrategyPECL, PECL: "redis"},
	"memcached": {Strategy: StrategyPECL, PECL: "memcached", Apt: []string{"libmemcached-dev", "zlib1g-dev"}},
	"imagick":   {Strategy: StrategyPECL, PECL: "imagick", Apt: []string{"libmagickwand-dev"}},
	"mongodb":   {Strategy: StrategyPECL, PECL: "mongodb"},
	"xdebug":    {Strategy: StrategyPECL, PECL: "xdebug"},
	"apcu":      {Strategy: StrategyPECL, PECL: "apcu"},
	"igbinary":  {Strategy: StrategyPECL, PECL: "igbinary"},
	"msgpack":   {Strategy: StrategyPECL, PECL: "msgpack"},
	"yaml":      {Strategy: StrategyPECL, PECL: "yaml", Apt: []string{"libyaml-dev"}},
	"uuid":      {Strategy: StrategyPECL, PECL: "uuid", Apt: []string{"uuid-dev"}},
	"amqp":      {Strategy: StrategyPECL, PECL: "amqp", Apt: []string{"librabbitmq-dev"}},
	"rdkafka":   {Strategy: StrategyPECL, PECL: "rdkafka", Apt: []string{"librdkafka-dev"}},
	"grpc":      {Strategy: StrategyPECL, PECL: "grpc"},
	"swoole":    {Strategy: StrategyPECL, PECL: "swoole"},
	"mailparse": {Strategy: StrategyPECL, PECL: "mailparse"},
	"excimer":   {Strategy: StrategyPECL, PECL: "excimer"},
	"pcov":      {Strategy: StrategyPECL, PECL: "pcov"},
	"ds":        {Strategy: StrategyPECL, PECL: "ds"},
	"zstd":      {Strategy: StrategyPECL, PECL: "zstd", Apt: []string{"libzstd-dev"}},

	"newrelic":       {Strategy: StrategyUnsupported},
	"ioncube":        {Strategy: StrategyUnsupported},
	"sourceguardian": {Strategy: StrategyUnsupported},
	"sqlsrv":         {Strategy: StrategyUnsupported},
	"pdo_sqlsrv":     {Strategy: StrategyUnsupported},
	"ibm_db2":        {Strategy: StrategyUnsupported},
}

var LaravelDefaults = []string{
	"bcmath", "ctype", "curl", "dom", "fileinfo", "filter", "hash", "mbstring",
	"openssl", "pcre", "pdo", "pdo_sqlite", "session", "tokenizer", "xml", "zip",
}

func ResolveExtensions(detected, defaults, overrides []string) ([]string, map[string]string, error) {
	set := map[string]bool{}
	add := func(list []string) {
		for _, ext := range list {
			ext = normalizeExtension(ext)
			if ext != "" {
				set[ext] = true
			}
		}
	}
	add(defaults)
	add(detected)
	add(overrides)

	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)

	strategies := map[string]string{}
	var unsupported []string
	for _, name := range names {
		spec, ok := extensionSpecs[name]
		if !ok {
			unsupported = append(unsupported, name)
			continue
		}
		if spec.Strategy == StrategyUnsupported {
			unsupported = append(unsupported, name)
			continue
		}
		strategies[name] = string(spec.Strategy)
	}
	if len(unsupported) > 0 {
		return nil, strategies, fmt.Errorf("unsupported PHP extension(s): %s; remove them from php.extensions or provide a custom php.dockerfile",
			strings.Join(unsupported, ", "))
	}
	return names, strategies, nil
}

func normalizeExtension(ext string) string {
	ext = strings.ToLower(strings.TrimSpace(ext))
	ext = strings.TrimPrefix(ext, "ext-")
	ext = strings.ReplaceAll(ext, "-", "_")
	switch ext {
	case "zend_opcache":
		return "opcache"
	case "zend_loader", "zend":
		return ""
	}
	return ext
}

func ExtensionsForDatabase(driver string) []string {
	switch driver {
	case "postgres":
		return []string{"pdo_pgsql", "pgsql"}
	case "mysql", "mariadb":
		return []string{"pdo_mysql", "mysqli"}
	}
	return nil
}

type DockerfileOptions struct {
	BaseImage   string
	Extensions  []string
	Strategies  map[string]string
	ComposerImg string
}

func GenerateDockerfile(opts DockerfileOptions) (string, error) {
	var apt []string
	aptSet := map[string]bool{
		"git": true, "unzip": true, "ca-certificates": true, "curl": true,
	}
	var configure, install, pecl []string
	for _, ext := range opts.Extensions {
		spec, ok := extensionSpecs[ext]
		if !ok || spec.Strategy == StrategyUnsupported {
			return "", fmt.Errorf("unsupported PHP extension %q", ext)
		}
		for _, pkg := range spec.Apt {
			aptSet[pkg] = true
		}
		switch spec.Strategy {
		case StrategyInstall:
			if len(spec.Configure) > 0 {
				configure = append(configure, ext+" "+strings.Join(spec.Configure, " "))
			}
			install = append(install, ext)
		case StrategyPECL:
			pecl = append(pecl, spec.PECL)
		}
	}
	for pkg := range aptSet {
		apt = append(apt, pkg)
	}
	sort.Strings(apt)
	sort.Strings(configure)
	sort.Strings(install)

	sort.SliceStable(pecl, func(i, j int) bool {
		if pecl[i] == "igbinary" {
			return true
		}
		if pecl[j] == "igbinary" {
			return false
		}
		return pecl[i] < pecl[j]
	})

	var b strings.Builder
	b.WriteString("# syntax=docker/dockerfile:1\n")
	fmt.Fprintf(&b, "FROM %s AS composer\n", opts.ComposerImg)
	fmt.Fprintf(&b, "FROM %s\n\n", opts.BaseImage)
	b.WriteString("ENV COMPOSER_ALLOW_SUPERUSER=1 COMPOSER_HOME=/tmp/composer\n")
	b.WriteString("RUN apt-get update && apt-get install -y --no-install-recommends \\\n    ")
	b.WriteString(strings.Join(apt, " "))
	b.WriteString(" \\\n    $PHPIZE_DEPS \\\n && rm -rf /var/lib/apt/lists/*\n\n")
	b.WriteString("COPY --from=composer /usr/bin/composer /usr/local/bin/composer\n\n")
	for _, line := range configure {
		fmt.Fprintf(&b, "RUN docker-php-ext-configure %s\n", line)
	}
	if len(install) > 0 {
		fmt.Fprintf(&b, "RUN docker-php-ext-install -j\"$(nproc)\" %s\n", strings.Join(install, " "))
	}
	for _, ext := range pecl {
		if ext == "memcached" {
			fmt.Fprintf(&b, "RUN printf '\\n\\n' | pecl install memcached && docker-php-ext-enable memcached\n")
			continue
		}
		fmt.Fprintf(&b, "RUN pecl install %s && docker-php-ext-enable %s\n", ext, ext)
	}
	b.WriteString("\nCOPY php.ini /usr/local/etc/php/conf.d/zz-serve.ini\n")
	b.WriteString("COPY www.conf /usr/local/etc/php-fpm.d/zz-serve.conf\n")
	b.WriteString("\nWORKDIR /app\n")
	return b.String(), nil
}
