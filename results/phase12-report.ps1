param(
    [string]$Before = 'results/phase12-before.txt',
    [string]$After = 'results/phase12-after.txt',
    [string]$Output = 'results/phase12-range-medians.md'
)

function Read-RangeResults([string]$Path) {
    $samples = @{}
    foreach ($line in Get-Content $Path) {
        if ($line -match '^(BenchmarkRangeScan/\S+)-\d+\s+\d+\s+([\d.]+) ns/op\s+(\d+) B/op\s+(\d+) allocs/op') {
            $name = $Matches[1]
            $sample = [pscustomobject]@{ Ns = [double]$Matches[2]; Bytes = [long]$Matches[3]; Allocs = [long]$Matches[4] }
            if (!$samples.ContainsKey($name)) { $samples[$name] = @() }
            $samples[$name] += $sample
        }
    }
    return $samples
}

function Get-Median($Samples, [string]$Property) {
    return ($Samples | ForEach-Object { $_.$Property } | Sort-Object)[2]
}

$a = Read-RangeResults $Before
$b = Read-RangeResults $After
if ($a.Count -ne 84 -or $b.Count -ne 84) { throw "Expected 84 workloads, got $($a.Count) and $($b.Count)" }
$lines = @(
    '# Phase 12 range benchmark medians',
    '',
    'Windows amd64, Intel i5-12450H, Go 1.27.5. Five repetitions, one operation per repetition, setup excluded. Memory/history use non-durable in-memory storage; SSTables/mixed use OS-backed storage with WAL sync. Three rounds and deletes every tenth key apply to non-memory layouts. Historical snapshots precede updates. Fixed bounds are identical before and after; deleted keys reduce the visible count in those layouts. Single-operation timing is noisy, especially for very short scans.',
    '',
    '| Workload | Before ns/op | After ns/op | Speedup | Before B/op | After B/op | Before allocs/op | After allocs/op |',
    '|---|---:|---:|---:|---:|---:|---:|---:|'
)
foreach ($name in $a.Keys | Sort-Object) {
    if (!$b.ContainsKey($name) -or $a[$name].Count -ne 5 -or $b[$name].Count -ne 5) { throw "Incomplete samples for $name" }
    $an = Get-Median $a[$name] Ns
    $bn = Get-Median $b[$name] Ns
    $lines += ('| {0} | {1:0} | {2:0} | {3:0.00}x | {4} | {5} | {6} | {7} |' -f $name.Substring('BenchmarkRangeScan/'.Length), $an, $bn, ($an / $bn), (Get-Median $a[$name] Bytes), (Get-Median $b[$name] Bytes), (Get-Median $a[$name] Allocs), (Get-Median $b[$name] Allocs))
}
$lines | Set-Content $Output
