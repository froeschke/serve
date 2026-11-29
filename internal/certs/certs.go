package certs

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/froeschke/serve/internal/config"
	"github.com/froeschke/serve/internal/state"
)

const (
	ProviderMkcert   = "mkcert"
	ProviderInternal = "internal"
)

type Manager struct {
	Paths  state.Paths
	Global config.Global
}

func New(paths state.Paths, global config.Global) *Manager {
	return &Manager{Paths: paths, Global: global}
}

type Result struct {
	Provider string    `json:"provider"`
	CertPath string    `json:"certPath"`
	KeyPath  string    `json:"keyPath"`
	CAPath   string    `json:"caPath,omitempty"`
	Trusted  bool      `json:"trusted"`
	Expires  time.Time `json:"expires,omitempty"`
	Notes    []string  `json:"notes,omitempty"`
}

func (m *Manager) Ensure(ctx context.Context) (Result, error) {
	if err := os.MkdirAll(m.Paths.CertsDir(), 0o700); err != nil {
		return Result{}, err
	}
	provider, err := m.provider()
	if err != nil {
		return Result{}, err
	}
	switch provider {
	case ProviderMkcert:
		return m.ensureMkcert(ctx)
	default:
		return m.ensureInternal(ctx)
	}
}

func (m *Manager) provider() (string, error) {
	switch m.Global.Certs.Provider {
	case ProviderMkcert:
		if _, err := exec.LookPath("mkcert"); err != nil {
			return "", fmt.Errorf("certs.provider is mkcert but mkcert is not installed; install mkcert or set certs.provider: internal")
		}
		return ProviderMkcert, nil
	case ProviderInternal:
		return ProviderInternal, nil
	default:
		if _, err := exec.LookPath("mkcert"); err == nil {
			return ProviderMkcert, nil
		}
		return ProviderInternal, nil
	}
}

func (m *Manager) certPaths() (string, string) {
	return filepath.Join(m.Paths.CertsDir(), "localhost.pem"), filepath.Join(m.Paths.CertsDir(), "localhost-key.pem")
}

func (m *Manager) ensureMkcert(ctx context.Context) (Result, error) {
	certPath, keyPath := m.certPaths()
	res := Result{Provider: ProviderMkcert, CertPath: certPath, KeyPath: keyPath}
	if validLeaf(certPath, keyPath) {
		res.Trusted, res.Expires = m.trustStatus(certPath)
		return res, nil
	}
	cmd := exec.CommandContext(ctx, "mkcert", "-cert-file", certPath, "-key-file", keyPath, "*.localhost", "localhost")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return res, fmt.Errorf("mkcert failed: %w", err)
	}
	if caroot, err := exec.CommandContext(ctx, "mkcert", "-CAROOT").Output(); err == nil {
		res.CAPath = filepath.Join(strings.TrimSpace(string(caroot)), "rootCA.pem")
	}
	res.Trusted, res.Expires = m.trustStatus(certPath)
	if !res.Trusted {
		res.Notes = append(res.Notes, "certificate is not trusted yet; run `serve setup` (or `mkcert -install`) once")
	}
	return res, nil
}

func (m *Manager) ensureInternal(ctx context.Context) (Result, error) {
	certPath, keyPath := m.certPaths()
	caPath := filepath.Join(m.Paths.CertsDir(), "serve-local-ca.pem")
	caKeyPath := filepath.Join(m.Paths.CertsDir(), "serve-local-ca-key.pem")
	res := Result{Provider: ProviderInternal, CertPath: certPath, KeyPath: keyPath, CAPath: caPath}

	caCert, caKey, err := loadOrCreateCA(caPath, caKeyPath)
	if err != nil {
		return res, err
	}
	if !validLeaf(certPath, keyPath) || leafExpiring(certPath, 30*24*time.Hour) {
		if err := writeLeaf(certPath, keyPath, caCert, caKey); err != nil {
			return res, err
		}
	}
	res.Trusted, res.Expires = m.trustStatus(certPath)
	if !res.Trusted {
		res.Notes = append(res.Notes, "Serve's local CA is not trusted; run `serve setup` or `serve certs trust`")
	}
	return res, nil
}

func loadOrCreateCA(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	if cert, key, err := loadCA(certPath, keyPath); err == nil {
		return cert, key, nil
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	serial, err := randomSerial()
	if err != nil {
		return nil, nil, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "Serve Local Development CA", Organization: []string{"Serve"}},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	if err := writePEM(certPath, "CERTIFICATE", der, 0o644); err != nil {
		return nil, nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, err
	}
	if err := writePEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
		return nil, nil, err
	}
	return cert, key, nil
}

func loadCA(certPath, keyPath string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, nil, err
	}
	cb, _ := pem.Decode(certPEM)
	if cb == nil {
		return nil, nil, fmt.Errorf("invalid CA certificate")
	}
	cert, err := x509.ParseCertificate(cb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	kb, _ := pem.Decode(keyPEM)
	if kb == nil {
		return nil, nil, fmt.Errorf("invalid CA key")
	}
	key, err := x509.ParseECPrivateKey(kb.Bytes)
	if err != nil {
		return nil, nil, err
	}
	if time.Now().After(cert.NotAfter.Add(-30 * 24 * time.Hour)) {
		return nil, nil, fmt.Errorf("CA expires soon")
	}
	return cert, key, nil
}

func writeLeaf(certPath, keyPath string, ca *x509.Certificate, caKey *ecdsa.PrivateKey) error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	serial, err := randomSerial()
	if err != nil {
		return err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "*.localhost", Organization: []string{"Serve"}},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.AddDate(1, 0, 0),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"*.localhost", "localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca, &key.PublicKey, caKey)
	if err != nil {
		return err
	}
	if err := writePEM(certPath, "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	return writePEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600)
}

func writePEM(path, blockType string, der []byte, mode os.FileMode) error {
	b := pem.EncodeToMemory(&pem.Block{Type: blockType, Bytes: der})
	return state.WriteFileAtomic(path, b, mode)
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func validLeaf(certPath, keyPath string) bool {
	if _, err := os.Stat(keyPath); err != nil {
		return false
	}
	cert, err := readLeaf(certPath)
	if err != nil {
		return false
	}
	if time.Now().After(cert.NotAfter) {
		return false
	}
	return hasSAN(cert, "*.localhost")
}

func leafExpiring(certPath string, within time.Duration) bool {
	cert, err := readLeaf(certPath)
	if err != nil {
		return true
	}
	return time.Now().Add(within).After(cert.NotAfter)
}

func readLeaf(path string) (*x509.Certificate, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("invalid certificate")
	}
	return x509.ParseCertificate(block.Bytes)
}

func hasSAN(cert *x509.Certificate, name string) bool {
	for _, san := range cert.DNSNames {
		if san == name {
			return true
		}
	}
	return false
}

func (m *Manager) trustStatus(certPath string) (bool, time.Time) {
	cert, err := readLeaf(certPath)
	if err != nil {
		return false, time.Time{}
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if ca, err := os.ReadFile(filepath.Join(m.Paths.CertsDir(), "serve-local-ca.pem")); err == nil {
		roots.AppendCertsFromPEM(ca)
	}
	if out, err := exec.Command("mkcert", "-CAROOT").Output(); err == nil {
		if ca, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(out)), "rootCA.pem")); err == nil {
			roots.AppendCertsFromPEM(ca)
		}
	}
	_, err = cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: "localhost"})
	return err == nil, cert.NotAfter
}

func (m *Manager) Status(ctx context.Context) (Result, error) {
	provider, err := m.provider()
	if err != nil {
		return Result{}, err
	}
	certPath, keyPath := m.certPaths()
	res := Result{Provider: provider, CertPath: certPath, KeyPath: keyPath}
	if provider == ProviderInternal {
		res.CAPath = filepath.Join(m.Paths.CertsDir(), "serve-local-ca.pem")
	}
	if cert, err := readLeaf(certPath); err == nil {
		res.Trusted, res.Expires = m.trustStatus(certPath)
		_ = cert
	}
	return res, nil
}

func (m *Manager) Trust(ctx context.Context) error {
	provider, err := m.provider()
	if err != nil {
		return err
	}
	if provider == ProviderMkcert {
		cmd := exec.CommandContext(ctx, "mkcert", "-install")
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("mkcert -install failed: %w", err)
		}
		return nil
	}
	caPath := filepath.Join(m.Paths.CertsDir(), "serve-local-ca.pem")
	if _, err := os.Stat(caPath); err != nil {
		return fmt.Errorf("Serve's local CA does not exist yet; run `serve up` or `serve certs renew` first")
	}
	switch runtime.GOOS {
	case "darwin":
		cmd := exec.CommandContext(ctx, "sudo", "security", "add-trusted-cert", "-d", "-r", "trustRoot", "-k", "/Library/Keychains/System.keychain", caPath)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("could not trust Serve's CA: %w", err)
		}
	case "linux":
		copyCmd := exec.CommandContext(ctx, "sudo", "install", "-m", "0644", caPath, "/usr/local/share/ca-certificates/serve-local-ca.crt")
		copyCmd.Stdin, copyCmd.Stdout, copyCmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := copyCmd.Run(); err != nil {
			return fmt.Errorf("could not install Serve's CA: %w", err)
		}
		updateCmd := exec.CommandContext(ctx, "sudo", "update-ca-certificates")
		updateCmd.Stdin, updateCmd.Stdout, updateCmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := updateCmd.Run(); err != nil {
			return fmt.Errorf("could not update the system CA bundle: %w", err)
		}
	default:
		return fmt.Errorf("automatic trust-store installation is not supported on %s; import %s manually", runtime.GOOS, caPath)
	}
	return nil
}

func (m *Manager) Renew(ctx context.Context) (Result, error) {
	certPath, keyPath := m.certPaths()
	_ = os.Remove(certPath)
	_ = os.Remove(keyPath)
	return m.Ensure(ctx)
}
