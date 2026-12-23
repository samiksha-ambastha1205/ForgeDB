# ForgeDB read-path additions

## Bloom filters

Each flushed SSTable receives an in-memory Bloom filter built from every key in the frozen Memtable snapshot. `Manager.Get` checks the filter before opening that SSTable. A negative result safely skips the file; a positive result means “possibly present” and the SSTable index still performs the exact lookup. False positives are possible; false negatives are not expected.

Current limitation: filters are held in the `Manager` process memory and are not serialized into SSTables or reconstructed after restart. The current Manager also has no manifest-based reopen path yet, so this is an optimization for the current in-process storage lifecycle, not durable metadata.

## LRU block cache

`internal/cache` is a thread-safe LRU keyed by SSTable path, block offset, and encoded block length. SSTable readers can share it through `OpenWithCache`. Cached bytes are copied on insertion and retrieval. The Manager uses a 256-entry cache. The capacity currently counts blocks, not bytes.

## Unified scan iterator

`Manager.NewIterator` snapshots the active and frozen Memtables, opens SSTable iterators newest-first, and merges all sources with the existing min-heap merge iterator. Newest versions win duplicate keys, and a winning tombstone suppresses the key. The in-memory snapshots are captured while holding the Manager write lock so writes and rotations cannot split the snapshot boundary.

## Benchmarks

`BenchmarkManagerGet` and `BenchmarkManagerScan` are smoke benchmarks over MemFS. Run with repeated iterations on the target machine before drawing performance conclusions. They are not comparable to the earlier NVMe fsync experiment.

## Validation

Run `gofmt -w .\internal\bloom .\internal\cache .\internal\sstable .\internal\storage`, then `go test ./...`, `go test -race ./...`, `go vet ./...`, and `go test ./internal/storage -run '^$' -bench 'BenchmarkManager(Get|Scan)'`.
