param([string]$ExePath = '')
$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
if (-not $ExePath) { $ExePath = Join-Path $repo 'dist\workbench\视频号下载工作台.exe' }
$binary = (Resolve-Path -LiteralPath $ExePath).Path
$root = Join-Path $repo '.sandbox-qa'
$inputFolder = Join-Path $root 'input'
$outputFolder = Join-Path $root 'output'
New-Item -ItemType Directory -Path $inputFolder,$outputFolder -Force | Out-Null
Copy-Item -LiteralPath $binary -Destination $inputFolder -Force
$scriptBody = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'test-sandbox-guest.ps1'))
[IO.File]::WriteAllText((Join-Path $inputFolder 'run-test.ps1'), $scriptBody, [Text.UTF8Encoding]::new($true))
$inputXML = [Security.SecurityElement]::Escape($inputFolder)
$outputXML = [Security.SecurityElement]::Escape($outputFolder)
$configuration = @"
<Configuration>
  <VGpu>Disable</VGpu>
  <Networking>Disable</Networking>
  <AudioInput>Disable</AudioInput>
  <VideoInput>Disable</VideoInput>
  <PrinterRedirection>Disable</PrinterRedirection>
  <ClipboardRedirection>Disable</ClipboardRedirection>
  <MemoryInMB>4096</MemoryInMB>
  <MappedFolders>
    <MappedFolder><HostFolder>$inputXML</HostFolder><SandboxFolder>C:\SandboxInput</SandboxFolder><ReadOnly>true</ReadOnly></MappedFolder>
    <MappedFolder><HostFolder>$outputXML</HostFolder><SandboxFolder>C:\SandboxOutput</SandboxFolder><ReadOnly>false</ReadOnly></MappedFolder>
  </MappedFolders>
  <LogonCommand><Command>powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File C:\SandboxInput\run-test.ps1</Command></LogonCommand>
</Configuration>
"@
$wsb = Join-Path $root 'workbench-clean-windows.wsb'
[IO.File]::WriteAllText($wsb, $configuration, [Text.UTF8Encoding]::new($true))
$null = [xml]$configuration
[ordered]@{ configuration=$wsb; results=$outputFolder; exeSha256=(Get-FileHash -LiteralPath $binary).Hash; status='Prepared only; no Sandbox test has run.' } | ConvertTo-Json
