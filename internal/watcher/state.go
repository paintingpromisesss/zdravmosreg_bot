package watcher

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

type change struct { Key string; Before, After int }

func increases(old, current snapshot) []change {
	var changes []change
	if old.Scope != current.Scope || old.DoctorID != current.DoctorID { old.Counts = nil }
	for k, n := range current.Counts {
		if n > old.Counts[k] { changes = append(changes, change{k, old.Counts[k], n}) }
	}
	sort.Slice(changes, func(i,j int) bool { return changes[i].Key < changes[j].Key })
	return changes
}

func readState(path string) (snapshot, error) {
	var s snapshot
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) { return s, nil }
	if err != nil { return s, err }
	if err = json.Unmarshal(b, &s); err != nil || s.Counts == nil { return s, errors.New("invalid state file; refusing to overwrite") }
	return s, nil
}

func saveState(path string, s snapshot) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil { return err }
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil { return err }
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(s); err != nil { return err }
	if err := f.Sync(); err != nil { return err }
	if err := f.Close(); err != nil { return err }
	return os.Rename(f.Name(), path)
}
