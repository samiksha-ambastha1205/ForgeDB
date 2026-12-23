# Phase 11 storage experiment

Three Windows OS-backed runs per size, 8 L0 tables containing successive values for the same keys. A fixed seed selects 80 reads after 16 warmups before and after explicit L0→L1→L2 compaction. File-read amplification includes metadata and OS cache hits. Values are medians.

| Keys | Read ns/op before / after | File-read amplification before / after | Compaction read / write bytes | Compaction ms | Read+write MiB/s | Foreground write p95 ms |
|---:|---:|---:|---:|---:|---:|---:|
| 64 | 182853 / 234731 | 5.647 / 5.647 | 18216 / 4048 | 34.57 | 0.61 | 2.52 |
| 256 | 306547 / 290943 | 8.235 / 8.235 | 70628 / 15776 | 48.00 | 1.72 | 2.07 |
| 1024 | 177418 / 258023 | 28.365 / 18.718 | 280952 / 62792 | 104.49 | 3.14 | 1.59 |

The 32 foreground writes run while the first compaction is launched. Their actual overlap depends on scheduling. Each run reports level counts, cache counters and latency in [raw output](phase11-storage-experiment.txt). The compaction time is the sum of recorded compaction durations. Measurements are small and use warm caches.
