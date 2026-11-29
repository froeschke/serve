package state

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
)

const SecretsVersion = 1

type Secrets struct {
	Version  int               `json:"version"`
	Values   map[string]string `json:"values"`
	ReadOnly bool              `json:"-"`
}

func LoadSecrets(p Paths, projectID string) (*Secrets, error) {
	path := secretsPath(p, projectID)
	b, err := ReadFileIfExists(path)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return &Secrets{Version: SecretsVersion, Values: map[string]string{}}, nil
	}
	var s Secrets
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("parse secrets %s: %w", path, err)
	}
	if s.Values == nil {
		s.Values = map[string]string{}
	}
	return &s, nil
}

func (s *Secrets) GetOrCreate(p Paths, projectID, key string) (string, error) {
	if v := s.Values[key]; v != "" {
		return v, nil
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate secret %s: %w", key, err)
	}
	value := base64.RawURLEncoding.EncodeToString(buf)
	s.Values[key] = value
	if s.ReadOnly {
		return value, nil
	}
	if err := s.Save(p, projectID); err != nil {
		return "", err
	}
	return value, nil
}

func (s *Secrets) Save(p Paths, projectID string) error {
	s.Version = SecretsVersion
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(secretsPath(p, projectID), append(b, '\n'), 0o600)
}

func secretsPath(p Paths, projectID string) string {
	return filepath.Join(p.ProjectStateDir(projectID), "secrets.json")
}

func CopySecret(p Paths, fromProjectID, toProjectID, key string) error {
	if fromProjectID == "" || toProjectID == "" || fromProjectID == toProjectID {
		return nil
	}
	from, err := LoadSecrets(p, fromProjectID)
	if err != nil {
		return err
	}
	value := from.Values[key]
	if value == "" {
		return nil
	}
	to, err := LoadSecrets(p, toProjectID)
	if err != nil {
		return err
	}
	if to.Values[key] != "" {
		return nil
	}
	to.Values[key] = value
	return to.Save(p, toProjectID)
}
