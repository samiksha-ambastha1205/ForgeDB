# Phase 11 SQLite and maintenance comparisons

Windows 10.0.26300, 12 logical CPUs, Go 1.27.5, SQLite 3.35.5. Three fresh databases per setting, 24 initial rows, seed 7, five warmup operations. SQL comparisons use 20 measured operations, with three statements per transaction. Maintenance comparisons use 80 updates. OS cache was not cleared. Throughput includes API overhead. SQLite uses WAL FULL with automatic checkpoints disabled. ForgeDB syncs each committed WAL batch. Results are small local experiments.

| Workload | ForgeDB median ops/s (min–max) | SQLite median ops/s (min–max) | ForgeDB p95 ms | SQLite p95 ms |
|---|---:|---:|---:|---:|
| delete | 323.2 (310.4–354.3) | 343.7 (326.0–358.2) | 4.584 | 4.721 |
| index | 11564.0 (8915.4–11881.4) | 97371.0 (97040.3–97465.9) | 0.560 | 0.016 |
| insert | 338.0 (61.4–388.1) | 317.3 (177.1–365.1) | 5.049 | 6.217 |
| mixed | 779.4 (196.7–885.5) | 782.8 (520.1–815.9) | 3.140 | 2.823 |
| point | 34476.8 (19609.8–35081.6) | 87989.4 (38476.3–101471.3) | 0.000 | 0.016 |
| scan | 11953.9 (7374.6–12032.2) | 22946.3 (15873.0–51975.1) | 0.552 | 0.067 |
| transaction | 971.0 (532.4–1040.3) | 930.2 (710.7–1001.7) | 3.353 | 3.833 |
| update | 371.5 (220.4–388.9) | 393.7 (209.2–403.6) | 4.255 | 4.305 |

| ForgeDB update configuration | Median ops/s | p95 ms | Write amplification | File-read amplification | Compaction read / write bytes | Compaction ms |
|---|---:|---:|---:|---:|---:|---:|
| Small levels | 122.7 | 23.262 | 4.52 | 0.187 | 42458 / 42758 | 191.546 |
| Default levels | 278.0 | 6.538 | 1.25 | 0.000 | 0 / 0 | 0.000 |

Small levels change several maintenance targets together. Counters cover the measured window, so background work after the window is excluded. Read amplification counts file bytes returned per logical storage byte, including cached reads. Write amplification includes WAL, flush and compaction bytes per logical written byte. SQLite device I/O is unavailable. Windows clock resolution can yield zero latency samples for fast reads. The default update run has no compaction at this scale. These results do not establish a universal winner.
