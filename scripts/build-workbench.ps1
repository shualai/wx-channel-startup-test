param(
    [string]$GoExe = '',
    [string]$CCompiler = '',
    [string]$CppCompiler = '',
    [string]$WindresExe = '',
    [string]$NpmExe = '',
    [string]$OutputDir = '',
    [switch]$SkipDesktop,
    [switch]$FolderPackage
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
if (-not $OutputDir) { $OutputDir = Join-Path $repoRoot 'dist\workbench' }
$OutputDir = [System.IO.Path]::GetFullPath($OutputDir)
$singleFile = -not $SkipDesktop -and -not $FolderPackage
$buildRecords = Join-Path (Join-Path $repoRoot 'build-support\build-records') (Split-Path -Leaf $OutputDir)
$backendOutput = if ($singleFile) { Join-Path $buildRecords 'wx_channel.exe' } else { Join-Path $OutputDir 'wx_channel.exe' }

if (-not $GoExe) {
    $goCommand = Get-Command go -ErrorAction SilentlyContinue
    if ($goCommand) { $GoExe = $goCommand.Source }
    elseif (Test-Path -LiteralPath 'C:\Users\admin\Tools\go1.26.4\go\bin\go.exe') {
        $GoExe = 'C:\Users\admin\Tools\go1.26.4\go\bin\go.exe'
    }
    else { throw 'Go was not found. Pass -GoExe with the path to Go 1.24.3 or later.' }
}
if (-not $CCompiler) {
    $ccCommand = Get-Command gcc -ErrorAction SilentlyContinue
    if ($ccCommand) { $CCompiler = $ccCommand.Source }
    else { $CCompiler = Join-Path $repoRoot 'build-support\toolchain\w64devkit\bin\gcc.exe' }
}
if (-not $CppCompiler) { $CppCompiler = Join-Path (Split-Path -Parent $CCompiler) 'g++.exe' }

$needsCompiler = -not (Test-Path -LiteralPath $CCompiler)
& (Join-Path $repoRoot 'build-support\restore-dependencies.ps1') -IncludeCompiler:$needsCompiler
if (-not (Test-Path -LiteralPath $CCompiler) -or -not (Test-Path -LiteralPath $CppCompiler)) {
    throw 'C/C++ compiler not found. Pass -CCompiler and -CppCompiler with valid executable paths.'
}
if (-not $WindresExe) {
    $compilerWindres = Join-Path (Split-Path -Parent $CCompiler) 'windres.exe'
    $bundledWindres = Join-Path $repoRoot 'build-support\toolchain\w64devkit\bin\windres.exe'
    if (Test-Path -LiteralPath $compilerWindres -PathType Leaf) { $WindresExe = $compilerWindres }
    elseif (Test-Path -LiteralPath $bundledWindres -PathType Leaf) { $WindresExe = $bundledWindres }
    else {
        $windresCommand = Get-Command windres.exe -CommandType Application -ErrorAction SilentlyContinue
        if ($windresCommand) { $WindresExe = $windresCommand.Source }
    }
}
if (-not $WindresExe) { throw 'Windows resource compiler not found. Restore the local w64devkit toolchain or pass -WindresExe.' }
$windresCommand = Get-Command $WindresExe -CommandType Application -ErrorAction SilentlyContinue
if (-not $windresCommand) { throw 'Windows resource compiler not found. Pass -WindresExe with a valid windres.exe path.' }
$WindresExe = $windresCommand.Source
$coreResourcePath = Join-Path $repoRoot 'winres\resources.rc'
$coreResourceObject = Join-Path $repoRoot 'rsrc_windows_amd64.syso'
$coreResourceTemporary = "$coreResourceObject.tmp"

$environmentKeys = @('CGO_ENABLED', 'CC', 'CXX', 'CGO_CFLAGS', 'GOCACHE', 'GOOS', 'GOARCH', 'PATH')
$previousEnvironment = @{}
foreach ($key in $environmentKeys) { $previousEnvironment[$key] = [Environment]::GetEnvironmentVariable($key, 'Process') }

Push-Location $repoRoot
try {
    $env:CGO_ENABLED = '1'
    $env:CC = $CCompiler
    $env:CXX = $CppCompiler
    $env:CGO_CFLAGS = '-O2 -g -std=gnu11'
    $env:GOCACHE = Join-Path $repoRoot '.tmp_gocache'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    New-Item -ItemType Directory -Force -Path $OutputDir | Out-Null
    New-Item -ItemType Directory -Force -Path $buildRecords | Out-Null

    # Embed the current app identity in the download engine as well as the launcher.
    $env:PATH = (Split-Path -Parent $WindresExe) + [System.IO.Path]::PathSeparator + $previousEnvironment['PATH']
    Push-Location (Join-Path $repoRoot 'winres')
    try {
        & $WindresExe --input $coreResourcePath --input-format rc --output $coreResourceTemporary --output-format coff --target pe-x86-64
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $coreResourceTemporary -PathType Leaf)) {
            throw 'Download engine resource compilation failed.'
        }
        Move-Item -LiteralPath $coreResourceTemporary -Destination $coreResourceObject -Force
    } finally {
        Pop-Location
    }

    # nosqlite only selects BoltDB for torrent piece bookkeeping. The app's
    # mattn/go-sqlite3 database stays enabled; this avoids two SQLite C engines.
    & $GoExe build -tags nosqlite -trimpath -ldflags '-s -w -extldflags=-static' -o $backendOutput .
    if ($LASTEXITCODE -ne 0) { throw "Backend build failed with exit code $LASTEXITCODE." }

    if (-not $singleFile) { Copy-Item -LiteralPath (Join-Path $repoRoot 'LICENSE') -Destination $OutputDir -Force }
    New-Item -ItemType Directory -Path $buildRecords -Force | Out-Null
    Copy-Item -LiteralPath (Join-Path $repoRoot 'build-support\dependency-sources.json') -Destination $buildRecords -Force
    $desktopBuilder = Join-Path $repoRoot 'scripts\build-desktop.ps1'
    if (-not $SkipDesktop -and (Test-Path -LiteralPath $desktopBuilder)) {
        & $desktopBuilder -GoExe $GoExe -NpmExe $NpmExe -WindresExe $WindresExe -BackendPath $backendOutput -OutputDir $OutputDir -SingleFile:$singleFile
    } else {
        & (Join-Path $repoRoot 'scripts\build-frontend.ps1') -NpmExe $NpmExe -OutputDir $OutputDir
    }

    $manifest = [ordered]@{
        builtAtUtc = [DateTime]::UtcNow.ToString('o')
        sourceCommit = (git rev-parse HEAD)
        backend = 'Built from local modified Go source; not an upstream release binary.'
        goVersion = (& $GoExe version)
        buildTags = 'nosqlite'
        cFlags = $env:CGO_CFLAGS
        backendSha256 = (Get-FileHash -LiteralPath $backendOutput -Algorithm SHA256).Hash
        singleFile = [bool]$singleFile
        execution = 'Compiled only. No capture engine, driver, or certificate installation was started by this script.'
    }
    $manifest | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $buildRecords 'build-info.json') -Encoding UTF8
    foreach ($oldMetadataName in @('build-info.json', 'dependency-sources.json')) {
        $oldMetadata = Join-Path $OutputDir $oldMetadataName
        if (Test-Path -LiteralPath $oldMetadata -PathType Leaf) { Remove-Item -LiteralPath $oldMetadata }
    }
    Write-Host "Build completed: $OutputDir"
}
finally {
    Pop-Location
    foreach ($key in $environmentKeys) { [Environment]::SetEnvironmentVariable($key, $previousEnvironment[$key], 'Process') }
    if (Test-Path -LiteralPath $coreResourceTemporary -PathType Leaf) { Remove-Item -LiteralPath $coreResourceTemporary -Force }
}
