param(
    [string]$NpmExe = '',
    [string]$OutputDir = ''
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$frontendRoot = Join-Path $repoRoot 'frontend'
if ([string]::IsNullOrWhiteSpace($NpmExe)) {
    $npmCommand = Get-Command npm.cmd -ErrorAction SilentlyContinue
    if (-not $npmCommand) { $npmCommand = Get-Command npm -ErrorAction SilentlyContinue }
} else {
    $npmCommand = Get-Command $NpmExe -ErrorAction SilentlyContinue
}
if (-not $npmCommand) {
    throw 'npm was not found. Install Node.js 20.19+ / 22.12+ or pass -NpmExe with the full path to npm.cmd.'
}
$NpmExe = $npmCommand.Source
if (-not (Test-Path -LiteralPath (Join-Path $frontendRoot 'package-lock.json') -PathType Leaf)) {
    throw 'frontend/package-lock.json is missing. Restore the locked frontend dependencies before packaging.'
}

$previousPath = $env:PATH
$previousCI = $env:CI
Push-Location $frontendRoot
try {
    # npm.cmd may be passed by absolute path while its adjacent node.exe is not
    # on PATH. Scope this change to the build and preserve the user's settings.
    $env:PATH = (Split-Path -Parent $NpmExe) + [System.IO.Path]::PathSeparator + $previousPath
    $env:CI = 'true'
    & $NpmExe ci --no-fund --no-audit
    if ($LASTEXITCODE -ne 0) { throw 'Frontend dependency installation failed; no package was produced.' }
    & $NpmExe run build
    if ($LASTEXITCODE -ne 0) { throw 'Vue frontend build failed; stale web assets will not be packaged.' }
    $buildRoot = Join-Path $frontendRoot 'dist'
    $entry = Join-Path $buildRoot 'studio.html'
    if (-not (Test-Path -LiteralPath $entry -PathType Leaf)) { throw 'Vue build did not produce frontend/dist/studio.html.' }
    $markup = Get-Content -LiteralPath $entry -Raw
    if ($markup -notmatch 'data-ui="vue3"' -or $markup -notmatch '/studio-assets/' -or $markup -notmatch '/js/window-lifetime.js') {
        throw 'The generated frontend is incomplete. Restore frontend/studio.html and rebuild.'
    }
    if (-not [string]::IsNullOrWhiteSpace($OutputDir)) {
        $outputFull = [System.IO.Path]::GetFullPath($OutputDir).TrimEnd('\', '/')
        $webOutput = [System.IO.Path]::GetFullPath((Join-Path $outputFull 'web'))
        $outputPrefix = $outputFull + [System.IO.Path]::DirectorySeparatorChar
        $sourceRoot = [System.IO.Path]::GetFullPath($repoRoot).TrimEnd('\', '/')
        $buildFull = [System.IO.Path]::GetFullPath($buildRoot).TrimEnd('\', '/')
        $buildPrefix = $buildFull + [System.IO.Path]::DirectorySeparatorChar
        $volumeRoot = [System.IO.Path]::GetPathRoot($outputFull).TrimEnd('\', '/')
        if (-not $webOutput.StartsWith($outputPrefix, [StringComparison]::OrdinalIgnoreCase) -or $outputFull.Equals($sourceRoot, [StringComparison]::OrdinalIgnoreCase) -or $outputFull.Equals($volumeRoot, [StringComparison]::OrdinalIgnoreCase) -or $outputFull.Equals($buildFull, [StringComparison]::OrdinalIgnoreCase) -or $outputFull.StartsWith($buildPrefix, [StringComparison]::OrdinalIgnoreCase)) {
            throw 'Refusing to replace assets outside a safe package directory, inside the Vue build, or in the repository source root.'
        }
        foreach ($candidate in @($outputFull, $webOutput)) {
            if ((Test-Path -LiteralPath $candidate) -and ((Get-Item -LiteralPath $candidate).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
                throw "Refusing to replace a package directory through a junction or symbolic link: $candidate"
            }
        }
        # This directory contains only generated package assets. Remove an old
        # package's console and hash bundles before copying this Vue build.
        if (Test-Path -LiteralPath $webOutput) { Remove-Item -LiteralPath $webOutput -Recurse -Force }
        New-Item -ItemType Directory -Path $webOutput -Force | Out-Null
        Get-ChildItem -LiteralPath $buildRoot -Force | Copy-Item -Destination $webOutput -Recurse -Force
    }
} finally {
    Pop-Location
    $env:PATH = $previousPath
    $env:CI = $previousCI
}
