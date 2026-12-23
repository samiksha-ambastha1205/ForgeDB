param(
    [string]$OutputDirectory = "results/phase11-repeat"
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Push-Location $root
$exe = Join-Path ([IO.Path]::GetTempPath()) ("forgedb-phase11-" + [guid]::NewGuid() + ".exe")
try {
    New-Item -ItemType Directory -Force $OutputDirectory | Out-Null
    go build -o $exe ./cmd/forgedb-bench
    if ($LASTEXITCODE -ne 0) { throw "Benchmark build failed" }
    $cases = @()
    foreach ($workload in @("point", "scan", "insert", "update", "delete", "mixed", "index", "transaction")) {
        $cases += @{ Name = "sqlite-$workload"; Workload = $workload; Operations = 20; Small = $false }
    }
    $cases += @{ Name = "small-levels"; Workload = "update"; Operations = 80; Small = $true }
    $cases += @{ Name = "default-levels"; Workload = "update"; Operations = 80; Small = $false }
    foreach ($case in $cases) {
        foreach ($run in 1..3) {
            $output = Join-Path $OutputDirectory ("phase11-" + $case.Name + "-$run.json")
            if (Test-Path -LiteralPath $output) { throw "Output already exists: $output" }
            $arguments = @("bench/compare_sqlite.py", "--forge-exe", $exe, "--rows", "24",
                "--operations", [string]$case.Operations, "--warmup", "5", "--seed", "7",
                "--workload", $case.Workload, "--output", $output)
            if ($case.Small) { $arguments += "--small-levels" }
            python @arguments
            if ($LASTEXITCODE -ne 0) { throw "Comparison failed: $output" }
        }
    }
}
finally {
    try {
        if (Test-Path -LiteralPath $exe) { Remove-Item -LiteralPath $exe -ErrorAction Stop }
    }
    finally { Pop-Location }
}
