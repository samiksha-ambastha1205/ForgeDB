package manifest

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path"
	"strconv"
	"strings"

	"forgedb/internal/vfs"
)

var ErrCorrupted = errors.New("corrupted manifest")

type File struct {
	Name     string `json:"name"`
	Level    int    `json:"level"`
	Sequence uint64 `json:"sequence"`
}

type State struct {
	Version    uint64 `json:"version"`
	NextFileID uint64 `json:"next_file_id"`
	Files      []File `json:"files"`
	// FlushedWALThrough is the highest generation fully covered by installed
	// tables. Nil denotes a legacy manifest without a replay boundary.
	FlushedWALThrough *uint64 `json:"flushed_wal_through,omitempty"`
}

var table = crc32.MakeTable(crc32.Castagnoli)

func Load(fs vfs.FS, dir string) (State, error) {
	// CURRENT is the fast pointer, but scan immutable manifests as well. This
	// handles a crash after writing a manifest but before replacing CURRENT.
	var best State
	found := false
	if f, err := fs.Open(path.Join(dir, "CURRENT")); err == nil {
		data, readErr := io.ReadAll(f)
		closeErr := f.Close()
		if readErr == nil && closeErr == nil {
			name := strings.TrimSpace(string(data))
			if name != "" {
				if state, loadErr := readManifest(fs, path.Join(dir, name)); loadErr == nil {
					best, found = state, true
				}
			}
		}
	}
	names, err := fs.List(dir)
	if err != nil {
		return State{}, err
	}
	for _, name := range names {
		if !strings.HasPrefix(name, "MANIFEST-") {
			continue
		}
		state, err := readManifest(fs, path.Join(dir, name))
		if err == nil && (!found || state.Version > best.Version) {
			best, found = state, true
		}
	}
	if !found {
		return State{}, vfs.ErrFileNotFound
	}
	return best, nil
}

func Save(fs vfs.FS, dir string, state State) (State, error) {
	state.Version++
	if state.Files == nil {
		state.Files = []File{}
	}
	name := fmt.Sprintf("MANIFEST-%06d", state.Version)
	data, err := encode(state)
	if err != nil {
		return State{}, err
	}
	if err := writeSync(fs, path.Join(dir, name), data); err != nil {
		return State{}, fmt.Errorf("write manifest: %w", err)
	}
	// Replace CURRENT. On platforms where rename cannot replace an existing
	// file, the fallback scan in Load recovers the newest valid manifest.
	tmp := path.Join(dir, "CURRENT.tmp")
	if err := writeSync(fs, tmp, []byte(name+"\n")); err == nil {
		current := path.Join(dir, "CURRENT")
		removeErr := fs.Remove(current)
		if removeErr == nil || errors.Is(removeErr, vfs.ErrFileNotFound) || errors.Is(removeErr, os.ErrNotExist) {
			_ = fs.Rename(tmp, current)
		}
	}
	// The immutable manifest is the commit record. CURRENT is only a hint:
	// Load scans manifests and selects the highest valid version if pointer
	// replacement was interrupted or unsupported.
	_ = fs.SyncDir(dir) // Best effort; Windows may not support directory sync.
	return state, nil
}

func readManifest(fs vfs.FS, name string) (State, error) {
	f, err := fs.Open(name)
	if err != nil {
		return State{}, err
	}
	data, readErr := io.ReadAll(f)
	closeErr := f.Close()
	if readErr != nil {
		return State{}, readErr
	}
	if closeErr != nil {
		return State{}, closeErr
	}
	return decode(data)
}

func encode(state State) ([]byte, error) {
	body, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 8+len(body)+4)
	copy(out[:4], "FGMF")
	binary.BigEndian.PutUint32(out[4:8], 2)
	copy(out[8:], body)
	sum := crc32.Checksum(out[:len(out)-4], table)
	binary.BigEndian.PutUint32(out[len(out)-4:], sum)
	return out, nil
}

func decode(data []byte) (State, error) {
	if len(data) < 12 || string(data[:4]) != "FGMF" {
		return State{}, ErrCorrupted
	}
	version := binary.BigEndian.Uint32(data[4:8])
	if version != 1 && version != 2 {
		return State{}, ErrCorrupted
	}
	want := binary.BigEndian.Uint32(data[len(data)-4:])
	if crc32.Checksum(data[:len(data)-4], table) != want {
		return State{}, ErrCorrupted
	}
	var state State
	if err := json.Unmarshal(data[8:len(data)-4], &state); err != nil {
		return State{}, ErrCorrupted
	}
	if version == 1 {
		state.FlushedWALThrough = nil
	}
	seen := make(map[string]bool)
	for _, file := range state.Files {
		if file.Name == "" || file.Level < 0 || seen[file.Name] {
			return State{}, ErrCorrupted
		}
		seen[file.Name] = true
	}
	return state, nil
}

func writeSync(fs vfs.FS, name string, data []byte) error {
	f, err := fs.Create(name)
	if err != nil {
		return err
	}
	for len(data) > 0 {
		n, e := f.Write(data)
		if e != nil {
			_ = f.Close()
			return e
		}
		if n <= 0 {
			_ = f.Close()
			return io.ErrShortWrite
		}
		data = data[n:]
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// ParseFileID extracts the numeric suffix from sstable-N.sst.
func ParseFileID(name string) (uint64, bool) {
	base := strings.TrimSuffix(name, ".sst")
	if !strings.HasPrefix(base, "sstable-") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimPrefix(base, "sstable-"), 10, 64)
	return id, err == nil
}
