package db

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSQLiteEscapedPathsAndReadSnapshots(t *testing.T) {
	for _, name := range []string{"with space.db", "中文#fragment.db", "with?query.db"} {
		if runtime.GOOS == "windows" && name == "with?query.db" {
			continue // '?' cannot be part of a Windows filename.
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), name)
			store, err := Open(path, "")
			if err != nil {
				t.Fatal(err)
			}
			group, err := store.Groups.Insert("preserved", true)
			if err != nil {
				store.Close()
				t.Fatal(err)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("database was not created at the configured path: %v", err)
			}
			store, err = Open(path, "")
			if err != nil {
				t.Fatal(err)
			}
			defer store.Close()
			if err := store.ReadSnapshot(context.Background(), func(tx *TxScope) error {
				found, err := tx.Groups.FindByID(group.ID)
				if err != nil {
					return err
				}
				if found == nil || found.Name != "preserved" {
					t.Fatal("snapshot did not reopen the actual database file")
				}
				if _, err := tx.Groups.Insert("must not write", true); err == nil {
					t.Fatal("snapshot connection allowed a write")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
