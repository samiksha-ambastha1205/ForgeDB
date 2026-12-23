# Phase 11 benchmark medians

Windows amd64, Intel Core i5-12450H, Go 1.27.5. In-memory VFS, non-durable manager. Values are medians of the recorded repetitions. Ratios use median ns/op. The original benchmark uses five 1 s runs, scaling three 100 ms runs, and concurrent transactions five fixed 100-operation runs.

| Workload | Before ns/op | After ns/op | Speedup | Before B/op | After B/op | Before allocs/op | After allocs/op |
|---|---:|---:|---:|---:|---:|---:|---:|
| one-key | 2339 | 322.3 | 7.26× | 1152 | 64 | 34 | 4 |
| unrelated-1000 | 902595 | 367.1 | 2458.72× | 315121 | 64 | 11023 | 4 |
| history-100 | 74796 | 382.7 | 195.44× | 34528 | 64 | 1222 | 4 |
| snapshot-1000 | 775244 | 378.6 | 2047.66× | 317137 | 64 | 11131 | 4 |
| keys-1/first | 2158 | 439.8 | 4.91× | 1152 | 64 | 34 | 4 |
| keys-1/middle | 2459 | 391.7 | 6.28× | 1152 | 64 | 34 | 4 |
| keys-1/last | 2223 | 372.3 | 5.97× | 1152 | 64 | 34 | 4 |
| keys-1/missing | 2843 | 218.9 | 12.99× | 1200 | 0 | 40 | 0 |
| keys-100/first | 38298 | 452.6 | 84.62× | 17128 | 64 | 331 | 4 |
| keys-100/middle | 58344 | 391 | 149.22× | 25128 | 64 | 731 | 4 |
| keys-100/last | 71948 | 378.8 | 189.94× | 32944 | 64 | 1123 | 4 |
| keys-100/missing | 77283 | 213.9 | 361.30× | 32992 | 0 | 1129 | 0 |
| keys-1000/first | 438398 | 624 | 702.56× | 155304 | 64 | 3031 | 4 |
| keys-1000/middle | 598250 | 291.4 | 2053.02× | 235304 | 64 | 7031 | 4 |
| keys-1000/last | 823576 | 362.7 | 2270.68× | 315120 | 64 | 11023 | 4 |
| keys-1000/missing | 721597 | 182.4 | 3956.12× | 315168 | 0 | 11029 | 0 |
| keys-10000/first | 6426989 | 420.2 | 15295.07× | 1529393 | 64 | 30031 | 4 |
| keys-10000/middle | 8457740 | 337.8 | 25037.71× | 2329395 | 64 | 70031 | 4 |
| keys-10000/last | 12296900 | 390.3 | 31506.28× | 3129219 | 64 | 110023 | 4 |
| keys-10000/missing | 10533100 | 231.8 | 45440.47× | 3129256 | 0 | 110029 | 0 |
| history-10/visible-1 | 12486 | 349.9 | 35.68× | 4192 | 64 | 142 | 4 |
| history-10/visible-5 | 8566 | 361.9 | 23.67× | 3512 | 64 | 106 | 4 |
| history-10/visible-10 | 5414 | 365.3 | 14.82× | 2632 | 64 | 61 | 4 |
| history-100/visible-1 | 80374 | 310.8 | 258.60× | 34528 | 64 | 1222 | 4 |
| history-100/visible-50 | 62888 | 415.7 | 151.28× | 25928 | 64 | 781 | 4 |
| history-100/visible-100 | 44597 | 315 | 141.58× | 17128 | 64 | 331 | 4 |
| history-1000/visible-1 | 860211 | 297.5 | 2891.47× | 331105 | 64 | 12022 | 4 |
| history-1000/visible-500 | 698881 | 296.6 | 2356.31× | 243304 | 64 | 7531 | 4 |
| history-1000/visible-1000 | 488672 | 342.7 | 1425.95× | 155304 | 64 | 3031 | 4 |
| deleted | 86020 | 299.5 | 287.21× | 33008 | 56 | 1125 | 3 |
| BenchmarkConcurrentTransactions | 99662 | 3338 | 29.86× | 34808 | 1318 | 1109 | 22 |

Raw runs: [original](phase11-original.txt), [optimized](phase11-optimized.txt), [scaling before](phase11-scaling-before.txt), [scaling after](phase11-scaling-after.txt), [concurrent before](phase11-concurrent-before.txt), [concurrent after](phase11-concurrent-after.txt). Concurrent workers write distinct keys and share the MVCC mutex. Fixed short runs are noisy and do not measure disk sync or intentional conflicts.
