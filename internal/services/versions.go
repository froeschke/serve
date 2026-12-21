package services

import (
	"fmt"
	"sort"
	"strings"
)

const (
	TraefikImage     = "traefik:v3.8.0"
	MailpitImage     = "axllent/mailpit:v1.34.0"
	FlociImage       = "floci/floci:2.5.0"
	AWSCLIImage      = "amazon/aws-cli:2.42.5"
	NginxImage       = "nginx:1.30.8-alpine"
	ComposerImage    = "composer:2.11.3"
	RedisImage       = "redis:7.4.12"
	SQLiteCheckImg   = "alpine:3.23"
	CloudflaredImage = "cloudflare/cloudflared:2026.11.2"

	// ServerSideUpPHPTag pins the serversideup/php release used for every
	// generated project image. The images add a non-root user, Composer,
	// install-php-extensions and health checks on top of the official PHP build.
	ServerSideUpPHPTag = "v5.2.2"
)

type PHPRelease struct {
	Minor string
	Image string
}

var PHPReleases = []PHPRelease{
	{Minor: "8.2", Image: "serversideup/php:8.2-fpm-trixie-" + ServerSideUpPHPTag},
	{Minor: "8.3", Image: "serversideup/php:8.3-fpm-trixie-" + ServerSideUpPHPTag},
	{Minor: "8.4", Image: "serversideup/php:8.4-fpm-trixie-" + ServerSideUpPHPTag},
	{Minor: "8.5", Image: "serversideup/php:8.5-fpm-trixie-" + ServerSideUpPHPTag},
	{Minor: "8.6", Image: "serversideup/php:8.6-fpm-trixie-" + ServerSideUpPHPTag},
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

// PgvectorInitSQL runs from the official Postgres initdb hook on a fresh data
// volume. Upgraded volumes get the same extension through ensurePgvector.
const PgvectorInitSQL = "CREATE EXTENSION IF NOT EXISTS vector;\n"

var pgvectorReleases = []databaseRelease{
	{Version: "16", Image: "pgvector/pgvector:0.8.7-pg16-trixie"},
	{Version: "17", Image: "pgvector/pgvector:0.8.7-pg17-trixie"},
	{Version: "18", Image: "pgvector/pgvector:0.8.7-pg18-trixie"},
}

func PgvectorImage(version string) (string, error) {
	if version == "" {
		version = "17"
	}
	major := strings.SplitN(version, ".", 2)[0]
	for _, r := range pgvectorReleases {
		if major == r.Version {
			return r.Image, nil
		}
	}
	var supported []string
	for _, r := range pgvectorReleases {
		supported = append(supported, r.Version)
	}
	return "", fmt.Errorf("pgvector on PostgreSQL %s is not in Serve's tested table (%s)", version, strings.Join(supported, ", "))
}

type Strategy string

const (
	StrategyBuiltin           Strategy = "builtin"
	StrategyInstall           Strategy = "docker-php-ext-install"
	StrategyPECL              Strategy = "pecl"
	StrategyInstallExtensions Strategy = "install-php-extensions"
	StrategyUnsupported       Strategy = "unsupported"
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
		if spec.Strategy == StrategyBuiltin {
			strategies[name] = string(StrategyBuiltin)
			continue
		}
		strategies[name] = string(StrategyInstallExtensions)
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
	BaseImage  string
	Extensions []string
	UID        int
	GID        int
}

func GenerateDockerfile(opts DockerfileOptions) (string, error) {
	var extensions []string
	for _, ext := range opts.Extensions {
		spec, ok := extensionSpecs[ext]
		if !ok || spec.Strategy == StrategyUnsupported {
			return "", fmt.Errorf("unsupported PHP extension %q", ext)
		}
		if spec.Strategy == StrategyBuiltin {
			continue
		}
		extensions = append(extensions, ext)
	}
	sort.Strings(extensions)

	remapUser := opts.UID > 0

	var b strings.Builder
	b.WriteString("# syntax=docker/dockerfile:1\n")
	fmt.Fprintf(&b, "FROM %s\n\n", opts.BaseImage)
	b.WriteString("# ServerSideUp images run as www-data. Installing packages, extensions\n")
	b.WriteString("# and matching the host user ID all require root.\n")
	b.WriteString("USER root\n\n")
	b.WriteString("RUN apt-get update \\\n")
	b.WriteString(" && apt-get install -y --no-install-recommends git \\\n")
	b.WriteString(" && rm -rf /var/lib/apt/lists/*\n")
	if len(extensions) > 0 {
		b.WriteString("\nRUN install-php-extensions")
		for _, ext := range extensions {
			fmt.Fprintf(&b, " \\\n    %s", ext)
		}
		if remapUser {
			fmt.Fprintf(&b, " \\\n && docker-php-serversideup-set-id www-data %d:%d", opts.UID, opts.GID)
			fmt.Fprintf(&b, " \\\n && docker-php-serversideup-set-file-permissions --owner %d:%d", opts.UID, opts.GID)
		}
		b.WriteString("\n")
	} else if remapUser {
		fmt.Fprintf(&b, "RUN docker-php-serversideup-set-id www-data %d:%d \\\n", opts.UID, opts.GID)
		fmt.Fprintf(&b, " && docker-php-serversideup-set-file-permissions --owner %d:%d\n", opts.UID, opts.GID)
	}
	b.WriteString("\nUSER www-data\n")
	b.WriteString("ENV COMPOSER_ALLOW_SUPERUSER=1 COMPOSER_HOME=/tmp/composer\n\n")
	b.WriteString("COPY --chmod=0644 php.ini /usr/local/etc/php/conf.d/zz-serve.ini\n")
	b.WriteString("COPY --chmod=0644 www.conf /usr/local/etc/php-fpm.d/zz-serve.conf\n")
	b.WriteString("\nWORKDIR /app\n")
	return b.String(), nil
}
