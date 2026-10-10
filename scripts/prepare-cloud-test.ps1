$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$output = Join-Path $repo '.cloud-qa\github-test'
$workflows = Join-Path $output '.github\workflows'
New-Item -ItemType Directory -Path $workflows -Force | Out-Null
$binary = Join-Path $repo 'dist\workbench\视频号下载工作台.exe'
if (-not (Test-Path -LiteralPath $binary -PathType Leaf)) { throw 'Build the application first.' }
Copy-Item -LiteralPath (Join-Path $repo 'cloud-tests\windows-startup.yml') -Destination (Join-Path $workflows 'windows-startup.yml') -Force
foreach ($name in @('package.json','package-lock.json','README.md')) {
    Copy-Item -LiteralPath (Join-Path (Join-Path $repo 'cloud-tests') $name) -Destination $output -Force
}
Copy-Item -LiteralPath (Join-Path $PSScriptRoot 'test-studio-host.cjs') -Destination (Join-Path $output 'test-startup.cjs') -Force
$hash = (Get-FileHash -LiteralPath $binary -Algorithm SHA256).Hash
[IO.File]::WriteAllText((Join-Path $output 'binary-sha256.txt'), $hash + "`n", [Text.UTF8Encoding]::new($false))
Compress-Archive -LiteralPath $binary -DestinationPath (Join-Path $output 'release.zip') -Force
$testPackage = Join-Path $repo 'dist\GitHub-Windows-测试包.zip'
$uploadFiles = @('.github','package.json','package-lock.json','README.md','test-startup.cjs','release.zip','binary-sha256.txt') | ForEach-Object { Join-Path $output $_ }
Compress-Archive -LiteralPath $uploadFiles -DestinationPath $testPackage -Force
Add-Type -AssemblyName System.IO.Compression.FileSystem
$archive = [IO.Compression.ZipFile]::OpenRead($testPackage)
try {
    $names = @($archive.Entries | ForEach-Object { $_.FullName.Replace('\','/') })
    foreach ($required in @('.github/workflows/windows-startup.yml','test-startup.cjs','release.zip','package-lock.json','binary-sha256.txt')) {
        if ($names -notcontains $required) { throw "Test package is missing $required" }
    }
} finally { $archive.Dispose() }
[ordered]@{ folder=$output; archive=$testPackage; exeSha256=$hash; status='Prepared; no GitHub upload or cloud run has occurred.' } | ConvertTo-Json
