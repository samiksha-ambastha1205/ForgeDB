package vfs

// File represents an opened file in ForgeDB.
type File interface {
	Write(p []byte) (n int, err error)
	Read(p []byte) (n int, err error)
	ReadAt(p []byte, off int64) (n int, err error)

	Sync() error
	Close() error
	Size() (int64, error)
}

// FS represents the filesystem operations ForgeDB needs.
type FS interface {
	Create(name string) (File, error)
	Open(name string) (File, error)
	OpenAppend(name string) (File, error)

	List(dirname string) ([]string, error)

	Rename(oldname, newname string) error
	Remove(name string) error
	SyncDir(dirname string) error
}
