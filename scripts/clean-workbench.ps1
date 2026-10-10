param(
    [switch]$Apply,
    [switch]$IncludeBuildCache
)

$ErrorActionPreference = 'Stop'
$cleanupRoot = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).Path.TrimEnd('\', '/')
$cleanupPrefix = $cleanupRoot + [IO.Path]::DirectorySeparatorChar

# Deliberately list obsolete outputs; never include the current package,
# dependencies, user data, downloads, Git metadata, or arbitrary input paths.
$relativeTargets = @(
    'web',
    'dist\workbench-icon', 'dist\workbench-lifetime', 'dist\workbench-settings',
    'dist\workbench-startup', 'dist\workbench-update',
    'dist\workbench-backup-20260918-151005',
    'dist\workbench-previous',
    '.desktop-preview', '.studio-qa', 'desktop\bundle', 'dist\workbench-single',
    'build-support\backend-build.log', 'build-support\w64devkit-x64-2.10.0.7z.exe',
    'desktop\rsrc_windows_amd64.syso', 'rsrc_windows_amd64.syso'
)
if ($IncludeBuildCache) { $relativeTargets += '.tmp_gocache' }

$manifest = @()
foreach ($relativeTarget in $relativeTargets) {
    $absoluteTarget = [IO.Path]::GetFullPath((Join-Path $cleanupRoot $relativeTarget))
    if (-not $absoluteTarget.StartsWith($cleanupPrefix, [StringComparison]::OrdinalIgnoreCase)) { throw 'Cleanup target escaped the repository' }
    if (-not (Test-Path -LiteralPath $absoluteTarget)) { continue }
    $target = Get-Item -LiteralPath $absoluteTarget -Force
    $items = @($target)
    if ($target.PSIsContainer) { $items += @(Get-ChildItem -LiteralPath $absoluteTarget -Force -Recurse) }
    foreach ($item in $items) {
        if (-not $item.FullName.StartsWith($cleanupPrefix, [StringComparison]::OrdinalIgnoreCase) -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Refusing cleanup through a link or outside the repository: $($item.FullName)"
        }
    }
    $bytes = ($items | Where-Object { -not $_.PSIsContainer } | Measure-Object Length -Sum).Sum
    $manifest += [PSCustomObject]@{ Path = $absoluteTarget; Bytes = [long]$bytes; Items = $items }
}

$manifest | Select-Object Path, Bytes | Format-Table -AutoSize
if (-not $Apply) { Write-Host 'Preview only. Pass -Apply to delete only the validated files above.'; return }

# Use the inspected file list, not recursive deletion or wildcard expansion.
# An unexpected file added after inspection prevents removing its directory.
foreach ($entry in $manifest) {
    foreach ($file in ($entry.Items | Where-Object { -not $_.PSIsContainer })) {
        Remove-Item -LiteralPath $file.FullName -Force
    }
    foreach ($directory in ($entry.Items | Where-Object PSIsContainer | Sort-Object { $_.FullName.Length } -Descending)) {
        if (@(Get-ChildItem -LiteralPath $directory.FullName -Force).Count -ne 0) { throw "Directory changed during cleanup: $($directory.FullName)" }
        Remove-Item -LiteralPath $directory.FullName
    }
}
$totalBytes = ($manifest | Measure-Object Bytes -Sum).Sum
Write-Host ('Removed {0:N2} MiB of obsolete source and generated files.' -f ($totalBytes / 1MB))
