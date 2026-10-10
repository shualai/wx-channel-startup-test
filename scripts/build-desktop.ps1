param(
    [string]$BackendPath = '',
    [string]$OutputDir = '',
    [string]$GoExe = 'go',
    [string]$WindresExe = '',
    [string]$NpmExe = '',
    [switch]$LauncherOnly,
    [switch]$SingleFile
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$desktopRoot = Join-Path $repoRoot 'desktop'
$iconPath = Join-Path $desktopRoot 'assets\app-icon.ico'
$resourcePath = Join-Path $desktopRoot 'resources.rc'
if (-not (Test-Path -LiteralPath $iconPath -PathType Leaf)) {
    throw "Desktop icon is missing: $iconPath. Restore the icon before building the launcher."
}
if (-not (Test-Path -LiteralPath $resourcePath -PathType Leaf)) {
    throw "Desktop resource definition is missing: $resourcePath."
}
if ([string]::IsNullOrWhiteSpace($WindresExe)) {
    $bundledWindres = Join-Path $repoRoot 'build-support\toolchain\w64devkit\bin\windres.exe'
    if (Test-Path -LiteralPath $bundledWindres -PathType Leaf) {
        $WindresExe = $bundledWindres
    } else {
        $windresCommand = Get-Command windres.exe -CommandType Application -ErrorAction SilentlyContinue
        if ($windresCommand) { $WindresExe = $windresCommand.Source }
    }
}
if ([string]::IsNullOrWhiteSpace($WindresExe)) {
    throw 'Windows resource compiler not found. Restore the local w64devkit toolchain or pass -WindresExe with the path to windres.exe. The launcher cannot be built without its icon.'
}
$windresCommand = Get-Command $WindresExe -CommandType Application -ErrorAction SilentlyContinue
if (-not $windresCommand) {
    throw "Windows resource compiler not found: $WindresExe. Pass -WindresExe with a valid windres.exe path."
}
$WindresExe = $windresCommand.Source
if ([string]::IsNullOrWhiteSpace($OutputDir)) { $OutputDir = Join-Path $repoRoot 'dist\workbench' }
$outputFull = [System.IO.Path]::GetFullPath($OutputDir)
New-Item -ItemType Directory -Path $outputFull -Force | Out-Null
if ($SingleFile -and $LauncherOnly) { throw 'SingleFile requires a backend executable.' }
if ($SingleFile) {
    & (Join-Path $repoRoot 'scripts\build-frontend.ps1') -NpmExe $NpmExe
} else {
    & (Join-Path $repoRoot 'scripts\build-frontend.ps1') -NpmExe $NpmExe -OutputDir $outputFull
}
if (-not $LauncherOnly) {
    if ([string]::IsNullOrWhiteSpace($BackendPath)) { $BackendPath = Join-Path $repoRoot 'wx_channel.exe' }
    if (-not (Test-Path -LiteralPath $BackendPath -PathType Leaf)) { throw 'Backend executable is missing.' }
    $backendSource = (Resolve-Path -LiteralPath $BackendPath).Path
}
$goBuildArgs = @('-tags', 'production,wv2runtime.embed')
if ($SingleFile) {
    $bundleRoot = Join-Path $desktopRoot 'bundle'
    New-Item -ItemType Directory -Path $bundleRoot -Force | Out-Null
    $bundleStage = Join-Path $bundleRoot ('stage-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $bundleStage -Force | Out-Null
    try {
        Copy-Item -LiteralPath $backendSource -Destination (Join-Path $bundleStage 'wx_channel.exe')
        Copy-Item -LiteralPath (Join-Path $repoRoot 'frontend\dist') -Destination (Join-Path $bundleStage 'web') -Recurse
        Copy-Item -LiteralPath (Join-Path $repoRoot 'LICENSE') -Destination $bundleStage
        Copy-Item -LiteralPath (Join-Path $desktopRoot 'USER_GUIDE.md') -Destination (Join-Path $bundleStage '使用说明.md')
        $payloadPath = Join-Path $bundleRoot 'payload.zip'
        if (Test-Path -LiteralPath $payloadPath -PathType Leaf) { Remove-Item -LiteralPath $payloadPath }
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::CreateFromDirectory($bundleStage, $payloadPath, [IO.Compression.CompressionLevel]::Optimal, $false)
    } finally {
        # Only remove the exact freshly created staging directory under bundle.
        if ([IO.Path]::GetDirectoryName([IO.Path]::GetFullPath($bundleStage)) -ne [IO.Path]::GetFullPath($bundleRoot)) { throw 'Invalid bundle staging path' }
        Get-ChildItem -LiteralPath $bundleStage -File -Recurse | ForEach-Object { Remove-Item -LiteralPath $_.FullName }
        Get-ChildItem -LiteralPath $bundleStage -Directory -Recurse | Sort-Object { $_.FullName.Length } -Descending | ForEach-Object { Remove-Item -LiteralPath $_.FullName }
        Remove-Item -LiteralPath $bundleStage
    }
    $goBuildArgs = @('-tags', 'singlefile,production,wv2runtime.embed')
}
$oldCGO = $env:CGO_ENABLED
$oldGOOS = $env:GOOS
$oldGOARCH = $env:GOARCH
$oldPath = $env:PATH
$resourceObject = Join-Path $desktopRoot 'rsrc_windows_amd64.syso'
$resourceTemporary = "$resourceObject.tmp"
$launcherBuild = [DateTime]::UtcNow.ToString('yyyyMMddTHHmmssZ')
Push-Location $desktopRoot
try {
    # windres invokes its bundled C preprocessor. Scope its tool directory to this build.
    $env:PATH = (Split-Path -Parent $WindresExe) + [System.IO.Path]::PathSeparator + $oldPath
    & $WindresExe --input $resourcePath --input-format rc --output $resourceTemporary --output-format coff --target pe-x86-64
    if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $resourceTemporary -PathType Leaf)) {
        throw 'Desktop icon resource compilation failed. The launcher was not rebuilt.'
    }
    Move-Item -LiteralPath $resourceTemporary -Destination $resourceObject -Force
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    & $GoExe test @goBuildArgs ./...
    if ($LASTEXITCODE -ne 0) { throw 'Desktop launcher tests failed.' }
    & $GoExe build @goBuildArgs -trimpath -ldflags "-H=windowsgui -s -w -X main.launcherBuild=$launcherBuild" -o (Join-Path $outputFull '视频号下载工作台.exe') .
    if ($LASTEXITCODE -ne 0) { throw 'Desktop launcher build failed.' }
} finally {
    Pop-Location
    $env:CGO_ENABLED = $oldCGO
    $env:GOOS = $oldGOOS
    $env:GOARCH = $oldGOARCH
    $env:PATH = $oldPath
    if (Test-Path -LiteralPath $resourceTemporary) { Remove-Item -LiteralPath $resourceTemporary -Force }
}

if (-not $LauncherOnly -and -not $SingleFile) {
    if ([string]::IsNullOrWhiteSpace($BackendPath)) { $BackendPath = Join-Path $repoRoot 'wx_channel.exe' }
    if (-not (Test-Path -LiteralPath $BackendPath -PathType Leaf)) {
        throw 'Backend executable missing. Pass -BackendPath with the locally built wx_channel.exe, or use -LauncherOnly for a safe UI preview.'
    }
    $backendSource = (Resolve-Path -LiteralPath $BackendPath).Path
    $backendTarget = Join-Path $outputFull 'wx_channel.exe'
    if ($backendSource -ne $backendTarget) { Copy-Item -LiteralPath $backendSource -Destination $backendTarget -Force }
}

if (-not $SingleFile) {
    Copy-Item -LiteralPath (Join-Path $desktopRoot 'USER_GUIDE.md') -Destination (Join-Path $outputFull '使用说明.md') -Force
}
$buildRecords = Join-Path (Join-Path $repoRoot 'build-support\build-records') (Split-Path -Leaf $outputFull)
New-Item -ItemType Directory -Path $buildRecords -Force | Out-Null
$launcherMetadata = [ordered]@{
    builtAtUtc = [DateTime]::UtcNow.ToString('o')
    launcherBuild = $launcherBuild
    launcherSha256 = (Get-FileHash -LiteralPath (Join-Path $outputFull '视频号下载工作台.exe') -Algorithm SHA256).Hash
    frontend = 'Vue 3 + Vite; generated from frontend/src and frontend/public'
    frontendEntrySha256 = (Get-FileHash -LiteralPath (Join-Path $repoRoot 'frontend\dist\studio.html') -Algorithm SHA256).Hash
    singleFile = [bool]$SingleFile
    defaultStartup = 'Native Wails/WebView2 window with in-process UI assets and API; no UI loopback listener. Starts backend once after native DOM ready. --manual-connect disables backend auto-start; --no-browser is developer HTTP preview only.'
}
$launcherMetadata | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $buildRecords 'launcher-build-info.json') -Encoding UTF8
$oldLauncherMetadata = Join-Path $outputFull 'launcher-build-info.json'
if (Test-Path -LiteralPath $oldLauncherMetadata -PathType Leaf) { Remove-Item -LiteralPath $oldLauncherMetadata }
Write-Host "Desktop package: $outputFull"
Write-Host 'Build only: no backend was started. Normal GUI launches auto-connect; use --manual-connect or --no-browser for a UI-only preview.'
