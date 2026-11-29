package engine

import (
	"fmt"
	"os"
	"path/filepath"
)

// Write stages beside the destination (same filesystem). Replacement uses two
// renames with rollback on the second failure. It is deliberately not described
// as an atomic directory exchange: readers may see a brief missing destination.
func Write(s *Snapshot, output string, force bool) error {
	if err := CheckDestination(output, force); err != nil {
		return err
	}
	parent := filepath.Dir(output)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".pager-stage-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	if err := os.Chmod(stage, 0755); err != nil {
		return err
	}
	for _, p := range s.Paths() {
		if err := Relative(p, false); err != nil {
			return err
		}
		file := filepath.Join(stage, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(file, s.Files[p], 0644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stage, Marker), []byte(markerContents), 0644); err != nil {
		return err
	}
	if err := CheckDestination(output, force); err != nil {
		return err
	}
	var backup string
	if _, err := os.Stat(output); err == nil {
		backup, err = os.MkdirTemp(parent, ".pager-backup-")
		if err != nil {
			return err
		}
		if err = os.Remove(backup); err != nil {
			return err
		}
		if err = os.Rename(output, backup); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.Rename(stage, output); err != nil {
		if backup != "" {
			if restore := os.Rename(backup, output); restore != nil {
				return fmt.Errorf("install: %v; rollback failed: %v; prior output remains at %s", err, restore, backup)
			}
		}
		return err
	}
	if backup != "" {
		if err := os.RemoveAll(backup); err != nil {
			return fmt.Errorf("installed output; could not remove backup %s: %w", backup, err)
		}
	}
	return nil
}
