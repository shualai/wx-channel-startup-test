# Executed only inside Windows Sandbox. Uses Windows PowerShell 5.1 and Edge,
# with no Go, Node, Python, WeChat, capture engine, or host profile dependency.
$ErrorActionPreference = 'Stop'
if ($env:USERNAME -ne 'WDAGUtilityAccount') { throw 'Run this script inside Windows Sandbox, not on the host.' }
$inputRoot = 'C:\SandboxInput'
$outputRoot = 'C:\SandboxOutput'
$caseRoot = 'C:\WorkbenchQA\New computer test'
New-Item -ItemType Directory -Path $caseRoot -Force | Out-Null
$source = @(Get-ChildItem -LiteralPath $inputRoot -Filter '*.exe' -File)
if ($source.Count -ne 1) { throw 'Exactly one distribution EXE is required.' }
$exe = Join-Path $caseRoot $source[0].Name
Copy-Item -LiteralPath $source[0].FullName -Destination $exe
$report = [ordered]@{
    environment = 'Windows Sandbox'; startedAt = [DateTime]::UtcNow.ToString('o')
    os = (Get-CimInstance Win32_OperatingSystem).Caption
    osVersion = [Environment]::OSVersion.Version.ToString()
    exeSha256 = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash
    status = 'running'; checks = @(); error = $null
    scope = 'Cold extraction, loopback HTTP, Vue rendering and app-window lifetime. WeChat login and real downloading are not tested.'
}
function Save-Report {
    $report | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath (Join-Path $outputRoot 'result.json') -Encoding UTF8
}
function Add-Check([string]$name, [bool]$passed, [string]$detail) {
    $report.checks += [pscustomobject]@{ name=$name; passed=$passed; detail=$detail }
    Save-Report
    if (-not $passed) { throw $detail }
}
Add-Type -AssemblyName System.Net.Http
$httpHandler = [Net.Http.HttpClientHandler]::new()
$httpHandler.UseProxy = $false
$http = [Net.Http.HttpClient]::new($httpHandler)
$http.Timeout = [TimeSpan]::FromSeconds(8)
function Read-Local([string]$address) {
    $uri = [Uri]$address
    if ($uri.Scheme -ne 'http' -or $uri.Host -ne '127.0.0.1') { throw 'Non-loopback request refused' }
    $response = $http.GetAsync($uri).GetAwaiter().GetResult()
    try {
        if (-not $response.IsSuccessStatusCode) { throw ('HTTP ' + [int]$response.StatusCode) }
        return $response.Content.ReadAsStringAsync().GetAwaiter().GetResult()
    } finally { $response.Dispose() }
}
function Wait-Ready([Diagnostics.Process]$process, [string]$logPath) {
    $until = [DateTime]::UtcNow.AddSeconds(30)
    while ([DateTime]::UtcNow -lt $until) {
        if (Test-Path -LiteralPath $logPath) {
            $content = [IO.File]::ReadAllText($logPath)
            if ($content.Contains('Desktop UI startup check passed')) {
                $addresses = [regex]::Matches($content, 'Desktop UI listening at (http://127\.0\.0\.1:\d+)')
                if ($addresses.Count) { return $addresses[$addresses.Count-1].Groups[1].Value }
            }
        }
        if ($process.HasExited) { throw 'The packaged host exited before startup completed.' }
        Start-Sleep -Milliseconds 200
    }
    throw 'The packaged host did not pass startup within 30 seconds. See the copied log.'
}
$coldHost = $null
$guiHost = $null
$coldData = Join-Path $env:LOCALAPPDATA 'WxChannelStudio'
$guiData = 'C:\WorkbenchQA\GUI-data'
Save-Report
try {
    Add-Check 'fresh-profile' (-not (Test-Path -LiteralPath $coldData)) 'The guest has no previous workbench profile.'
    $coldHost = Start-Process -FilePath $exe -ArgumentList '--no-browser' -WorkingDirectory $caseRoot -WindowStyle Hidden -PassThru
    $origin = Wait-Ready $coldHost (Join-Path $coldData 'desktop.log')
    Add-Check 'cold-start' $true 'Single EXE extracted and started without installed development tools.'
    $html = Read-Local ($origin + '/studio')
    Add-Check 'vue-entry' ($html -match 'data-ui="vue3"') 'The local server returns the Vue entry.'
    $assets = @([regex]::Matches($html, '(?:src|href)="(/(?:studio-assets|js)/[^"?#]+)'))
    Add-Check 'asset-references' ($assets.Count -ge 3) 'The entry includes its runtime, script and stylesheet.'
    foreach ($asset in $assets) {
        $body = Read-Local ($origin + $asset.Groups[1].Value)
        Add-Check ('asset ' + $asset.Groups[1].Value) ($body.Length -gt 0) 'The packaged asset is reachable.'
    }
    $state = (Read-Local ($origin + '/desktop/status')) | ConvertFrom-Json
    Add-Check 'embedded-engine' ([bool]$state.backend.available) 'The embedded engine was prepared.'
    Add-Check 'preview-safety' (-not $state.backend.running -and -not $state.autoConnectEnabled) 'No capture engine, certificate installation or driver startup was requested.'
    Add-Check 'single-distribution-file' (@(Get-ChildItem -LiteralPath $caseRoot -File).Count -eq 1) 'No companion files were required next to the EXE.'
    $edge = @(
        (Join-Path ${env:ProgramFiles(x86)} 'Microsoft\Edge\Application\msedge.exe'),
        (Join-Path $env:ProgramFiles 'Microsoft\Edge\Application\msedge.exe')
    ) | Where-Object { Test-Path -LiteralPath $_ -PathType Leaf } | Select-Object -First 1
    Add-Check 'browser-prerequisite' ([bool]$edge) 'Microsoft Edge must be available in the guest for the application window.'
    $domPath = 'C:\WorkbenchQA\dom.html'
    $browser = Start-Process -FilePath $edge -ArgumentList @('--headless','--disable-gpu','--no-first-run','--no-default-browser-check','--user-data-dir=C:\WorkbenchQA\headless-profile','--dump-dom','--virtual-time-budget=5000',($origin + '/studio')) -RedirectStandardOutput $domPath -RedirectStandardError 'C:\WorkbenchQA\edge.log' -WindowStyle Hidden -PassThru
    $until = [DateTime]::UtcNow.AddSeconds(25)
    $rendered = $false
    while ([DateTime]::UtcNow -lt $until) {
        if (Test-Path -LiteralPath $domPath) {
            $dom = [IO.File]::ReadAllText($domPath)
            if ($dom -match 'id="page-title"[^>]*>查找视频</h1>') { $rendered = $true; break }
        }
        Start-Sleep -Milliseconds 200
    }
    Add-Check 'vue-render' $rendered 'The real guest browser must render the workbench heading.'
    Copy-Item -LiteralPath $domPath -Destination (Join-Path $outputRoot 'rendered.html')
    Stop-Process -Id $coldHost.Id -ErrorAction SilentlyContinue
    $guiHost = Start-Process -FilePath $exe -ArgumentList @('--manual-connect','--data-dir',$guiData) -WorkingDirectory $caseRoot -WindowStyle Hidden -PassThru
    $guiOrigin = Wait-Ready $guiHost (Join-Path $guiData 'desktop.log')
    $connected = $false
    $until = [DateTime]::UtcNow.AddSeconds(30)
    while ([DateTime]::UtcNow -lt $until -and -not $guiHost.HasExited) {
        if ([IO.File]::ReadAllText((Join-Path $guiData 'desktop.log')).Contains('Desktop window connected')) { $connected = $true; break }
        Start-Sleep -Milliseconds 200
    }
    Add-Check 'app-window-connection' $connected 'The standalone app window established its authenticated connection.'
    Start-Sleep -Seconds 5
    Add-Check 'window-stays-open' (-not $guiHost.HasExited) 'The host remained alive after browser startup.'
    $guiState = (Read-Local ($guiOrigin + '/desktop/status')) | ConvertFrom-Json
    Add-Check 'gui-preview-safety' (-not $guiState.backend.running) 'GUI testing did not start the capture engine.'
    $report.status = 'passed'
} catch {
    $report.status = 'failed'
    $report.error = $_.Exception.Message
} finally {
    if ($coldHost -and -not $coldHost.HasExited) { Stop-Process -Id $coldHost.Id -ErrorAction SilentlyContinue }
    foreach ($case in @(@('cold',$coldData),@('gui',$guiData))) {
        $logFile = Join-Path $case[1] 'desktop.log'
        if (Test-Path -LiteralPath $logFile) { Copy-Item -LiteralPath $logFile -Destination (Join-Path $outputRoot ($case[0] + '-desktop.log')) }
    }
    $http.Dispose()
    $report.finishedAt = [DateTime]::UtcNow.ToString('o')
    Save-Report
}
