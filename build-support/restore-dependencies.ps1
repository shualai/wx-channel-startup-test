param([switch]$IncludeCompiler)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$sources = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'dependency-sources.json') -Raw | ConvertFrom-Json

function Get-VerifiedFile {
    param([string]$Url, [string]$Path, [string]$Sha256)
    if (Test-Path -LiteralPath $Path) {
        if ((Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -eq $Sha256) { return }
        throw "Existing dependency has an unexpected SHA-256: $Path"
    }
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $Path) | Out-Null
    Invoke-WebRequest -Uri $Url -OutFile $Path -UseBasicParsing
    if ((Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash -ne $Sha256) {
        throw "Downloaded dependency failed SHA-256 verification: $Path"
    }
}

foreach ($file in $sources.sunnyNet.files) {
    Get-VerifiedFile -Url $file.url -Path (Join-Path $repoRoot $file.path) -Sha256 $file.sha256
}

if ($IncludeCompiler) {
    $compilerPath = Join-Path $PSScriptRoot 'toolchain\w64devkit\bin\gcc.exe'
    if (-not (Test-Path -LiteralPath $compilerPath)) {
        $archive = Join-Path $PSScriptRoot 'w64devkit-x64-2.10.0.7z.exe'
        Get-VerifiedFile -Url $sources.compiler.url -Path $archive -Sha256 $sources.compiler.sha256
        $destination = Join-Path $PSScriptRoot 'toolchain'
        New-Item -ItemType Directory -Force -Path $destination | Out-Null
        $process = Start-Process -FilePath $archive -ArgumentList @('-y', ('-o"' + $destination + '"')) -WindowStyle Hidden -PassThru -Wait
        if ($process.ExitCode -ne 0 -or -not (Test-Path -LiteralPath $compilerPath)) {
            throw "Portable compiler extraction failed: $($process.ExitCode)"
        }
    }
}

Write-Host 'Build dependencies are ready. No drivers or certificates were installed.'
