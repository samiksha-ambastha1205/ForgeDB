# Engineering Notes

## Filesystem Sync Experiment

**Experiment:** Append 10,000 records of 64 bytes each (640,000 bytes total) using three strategies.

### Results

| Strategy | Time taken |
|---|---:|
| No explicit Sync | 92.95 ms |
| Sync every record | 24.257 s |
| Sync every 100 records | 365.07 ms |

### Environment

- OS: Windows 11
- Filesystem: NTFS
- CPU: Intel Core i5-12450H
- RAM: 16 GB
- Storage: Samsung MZVL4512HBLU-00BH1
- Storage type: NVMe SSD
- Language: Go

### Observations

- Syncing every record was approximately 261 times slower than not explicitly syncing.
- Syncing every 100 records was approximately 3.93 times slower than not explicitly syncing.
- Batching sync operations significantly reduced the performance overhead.
- Without explicit Sync, writes can remain in the operating system's page cache and are not guaranteed to survive a sudden power failure.
- Sync requests that pending file data be flushed to stable storage, subject to operating-system, filesystem, and hardware guarantees.

### Limitations

- These are timings from a single run, not averaged benchmark results.
- The experiment measures application-level write and sync time, not actual power-loss recovery.
- MemFS Sync is a no-op because it has no persistent storage.
- OSFS directory syncing is unsupported by our current Windows implementation.