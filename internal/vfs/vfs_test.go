package vfs

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestFSImplementations(t *testing.T) {
	tests := []struct {
		name  string
		newFS func(t *testing.T) (FS, string)
	}{
		{
			name: "OSFS",
			newFS: func(t *testing.T) (FS, string) {
				dir := t.TempDir()
				return &OSFS{}, dir
			},
		},
		{
			name: "MemFS",
			newFS: func(t *testing.T) (FS, string) {
				return NewMemFS(), ""
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs, dir := tt.newFS(t)

			filename := "test.db"
			if dir != "" {
				filename = filepath.Join(dir, filename)
			}

			// Create and write.
			f, err := fs.Create(filename)
			if err != nil {
				t.Fatal(err)
			}

			data := []byte("ForgeDB")
			n, err := f.Write(data)
			if err != nil {
				t.Fatal(err)
			}
			if n != len(data) {
				t.Fatalf("wrote %d bytes, want %d", n, len(data))
			}

			if err := f.Sync(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}

			// Reopen and read.
			f, err = fs.Open(filename)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()

			got := make([]byte, len(data))
			n, err = f.Read(got)
			if err != nil && err != io.EOF {
				t.Fatal(err)
			}
			if string(got[:n]) != string(data) {
				t.Fatalf("got %q, want %q", got[:n], data)
			}

			// Check file size.
			size, err := f.Size()
			if err != nil {
				t.Fatal(err)
			}
			if size != int64(len(data)) {
				t.Fatalf("size = %d, want %d", size, len(data))
			}
		})
	}
}

func TestMemFSAppend(t *testing.T) {
	fs := NewMemFS()

	f, err := fs.Create("wal.log")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	f, err = fs.OpenAppend("wal.log")
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	f, err = fs.Open("wal.log")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	got := make([]byte, 11)
	n, err := f.Read(got)
	if err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if string(got[:n]) != "firstsecond" {
		t.Fatalf("got %q, want %q", got[:n], "firstsecond")
	}
}

func TestOSFSRenameAndRemove(t *testing.T) {
	dir := t.TempDir()
	fs := &OSFS{}

	oldPath := filepath.Join(dir, "old.db")
	newPath := filepath.Join(dir, "new.db")

	f, err := fs.Create(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()

	if err := fs.Rename(oldPath, newPath); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("renamed file not found: %v", err)
	}

	if err := fs.Remove(newPath); err != nil {
		t.Fatal(err)
	}
}
