package migrations

import (
	"io/fs"
	"testing"
)

func TestEmbeddedMigrationFiles(t *testing.T) {
	files, err := fs.Glob(FS, "*.sql")
	if err != nil {
		t.Fatalf("Glob() error = %v", err)
	}
	if len(files) == 0 {
		t.Fatal("embedded migration files are empty")
	}

	for _, name := range files {
		info, err := fs.Stat(FS, name)
		if err != nil {
			t.Errorf("Stat(%q) error = %v", name, err)
			continue
		}
		if info.Size() == 0 {
			t.Errorf("migration %q is empty", name)
		}
	}
}
