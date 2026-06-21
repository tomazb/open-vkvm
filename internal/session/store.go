package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Store interface {
	Save(Metadata) error
	Load(id string) (Metadata, error)
	List() ([]Metadata, error)
	Delete(id string) error
}

type FileStore struct {
	root string
}

func NewFileStore(root string) *FileStore {
	return &FileStore{root: root}
}

func (s *FileStore) Save(meta Metadata) error {
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	path, err := s.path(meta.ID)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}

func (s *FileStore) Load(id string) (Metadata, error) {
	path, err := s.path(id)
	if err != nil {
		return Metadata{}, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Metadata{}, err
	}
	var meta Metadata
	if err := json.Unmarshal(raw, &meta); err != nil {
		return Metadata{}, err
	}
	return meta, nil
}

func (s *FileStore) List() ([]Metadata, error) {
	entries, err := os.ReadDir(s.root)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Metadata
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		id := entry.Name()[:len(entry.Name())-len(".json")]
		meta, err := s.Load(id)
		if err != nil {
			return nil, err
		}
		out = append(out, meta)
	}
	return out, nil
}

func (s *FileStore) Delete(id string) error {
	path, err := s.path(id)
	if err != nil {
		return err
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (s *FileStore) path(id string) (string, error) {
	if err := validateSessionID(id); err != nil {
		return "", err
	}
	return filepath.Join(s.root, fmt.Sprintf("%s.json", id)), nil
}

func validateSessionID(id string) error {
	if id == "" {
		return fmt.Errorf("session ID is required")
	}
	if filepath.Base(id) != id || id == "." || id == ".." {
		return fmt.Errorf("invalid session ID %q", id)
	}
	if strings.ContainsRune(id, filepath.Separator) || strings.ContainsRune(id, '\\') {
		return fmt.Errorf("invalid session ID %q", id)
	}
	return nil
}
