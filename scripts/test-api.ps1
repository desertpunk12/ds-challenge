Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$baseUrl = if ($env:BASE_URL) { $env:BASE_URL } else { 'http://localhost:8080' }
$script:lastResponse = ''

$onWindows = [Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT
$curlName = if ($onWindows) { 'curl.exe' } else { 'curl' }
$curlCommand = Get-Command $curlName -CommandType Application -ErrorAction SilentlyContinue |
    Select-Object -First 1
if (-not $curlCommand) {
    [Console]::Error.WriteLine('curl is required')
    exit 1
}
$curl = $curlCommand.Path

function ConvertTo-NativeArg {
    param([string]$Value)
    '"' + ($Value -replace '(\\*)"', '$1$1\"' -replace '(\\+)$', '$1$1') + '"'
}

function Invoke-NativeCurl {
    param([string[]]$CurlArgs)

    $startInfo = [System.Diagnostics.ProcessStartInfo]::new()
    $startInfo.FileName = $curl
    $startInfo.Arguments = ($CurlArgs | ForEach-Object { ConvertTo-NativeArg $_ }) -join ' '
    $startInfo.UseShellExecute = $false
    $startInfo.RedirectStandardOutput = $true

    $process = [System.Diagnostics.Process]::Start($startInfo)
    $output = $process.StandardOutput.ReadToEnd()
    $process.WaitForExit()
    $exitCode = $process.ExitCode
    $process.Dispose()

    if ($exitCode -ne 0) {
        [Console]::Error.WriteLine("curl request failed: curl $($CurlArgs -join ' ')")
        exit 1
    }
    return $output
}

function Format-Arg {
    param([string]$Value)
    if ($Value -match '[\s''"]') {
        "'" + ($Value -replace "'", "''") + "'"
    } else {
        $Value
    }
}

function Invoke-Curl {
    $allArgs = @('-sS', '-i') + @($args)

    Write-Host ''
    Write-Host ('$ curl ' + (($allArgs | ForEach-Object { Format-Arg $_ }) -join ' '))
    Write-Host '--- raw response ---'

    $script:lastResponse = Invoke-NativeCurl $allArgs
    Write-Host $script:lastResponse
    Write-Host ''
}

function Invoke-CurlQuiet {
    Invoke-NativeCurl (@('-sSf') + @($args))
}

Invoke-Curl "$baseUrl/health"
Invoke-Curl "$baseUrl/todos"
Invoke-Curl -X POST "$baseUrl/todos" `
    -H 'Content-Type: application/json' `
    -d '{"title":"PowerShell smoke test","completed":false}'

$idMatch = [regex]::Match($script:lastResponse, '"id":"([^"]+)"')
if (-not $idMatch.Success) {
    [Console]::Error.WriteLine('Could not find the created todo id in the POST response')
    exit 1
}
$todoId = $idMatch.Groups[1].Value

Invoke-Curl -X PUT "$baseUrl/todos/$todoId" `
    -H 'Content-Type: application/json' `
    -d '{"title":"PowerShell smoke test updated","completed":true}'
Invoke-Curl "$baseUrl/todos"
Invoke-Curl -X DELETE "$baseUrl/todos/$todoId"
Invoke-Curl "$baseUrl/todos"

$recordsText = if ($env:CONSISTENCY_RECORDS) { $env:CONSISTENCY_RECORDS } else { '50' }
$roundsText = if ($env:CONSISTENCY_ROUNDS) { $env:CONSISTENCY_ROUNDS } else { '10' }
foreach ($value in @($recordsText, $roundsText)) {
    if ($value -notmatch '^\d+$') {
        [Console]::Error.WriteLine('CONSISTENCY_RECORDS and CONSISTENCY_ROUNDS must be non-negative integers')
        exit 1
    }
}
$records = [int]$recordsText
$rounds = [int]$roundsText
$script:expected = @()

function Get-TodoPairs {
    param([string]$Json)
    try {
        $todos = ConvertFrom-Json -InputObject $Json
    } catch {
        [Console]::Error.WriteLine("Could not parse the response as JSON: $Json")
        exit 1
    }
    foreach ($todo in $todos) {
        "$($todo.id)`t$($todo.title)"
    }
}

function Find-UnexpectedPairs {
    param([string]$Mode, [string]$Body)
    $fetched = @{}
    foreach ($pair in (Get-TodoPairs $Body)) { $fetched[$pair] = $true }
    foreach ($pair in $script:expected) {
        $present = $fetched.ContainsKey($pair)
        $unexpected = if ($Mode -eq 'returned') { $present } else { -not $present }
        if ($unexpected) { $pair }
    }
}

function Test-Rounds {
    param([string]$Mode)
    $label = if ($Mode -eq 'returned') { 'still present' } else { 'missing' }
    $failures = 0
    for ($r = 1; $r -le $rounds; $r++) {
        $bad = @(Find-UnexpectedPairs $Mode (Invoke-CurlQuiet "$baseUrl/todos"))
        if ($bad.Count -eq 0) {
            Write-Host ('  fetch {0,2}/{1}: ok' -f $r, $rounds)
        } else {
            Write-Host ('  fetch {0,2}/{1}: {2} record(s) {3}:' -f $r, $rounds, $bad.Count, $label)
            foreach ($pair in $bad) { Write-Host ('    ' + $pair.Replace("`t", '  ')) }
            $failures++
        }
    }
    return ($failures -eq 0)
}

if ($records -eq 0) {
    Write-Host ''
    Write-Host 'consistency check skipped (CONSISTENCY_RECORDS=0)'
} else {
    $tag = "$(Get-Date -Format 'yyyyMMdd-HHmmss')-$PID"
    Write-Host ''
    Write-Host "consistency check: creating $records records"
    for ($i = 1; $i -le $records; $i++) {
        $title = "consistency $tag $i/$records"
        $body = Invoke-CurlQuiet -X POST "$baseUrl/todos" -H 'Content-Type: application/json' `
            -d ('{"title":"' + $title + '","completed":false}')
        $idMatch = [regex]::Match($body, '"id":"([^"]+)"')
        if (-not $idMatch.Success) {
            [Console]::Error.WriteLine("Could not find the id in the POST response for record ${i}: $body")
            exit 1
        }
        $script:expected += "$($idMatch.Groups[1].Value)`t$title"
        Write-Host -NoNewline '.'
    }
    Write-Host " created $records records (tagged '$tag')"

    Write-Host "fetching $rounds times; every fetch must return all $records records"
    if (-not (Test-Rounds 'missing')) {
        [Console]::Error.WriteLine("consistency check FAILED after creation; the records tagged '$tag' were left in place for inspection")
        exit 1
    }

    Write-Host "deleting all $records records"
    foreach ($pair in $script:expected) {
        Invoke-CurlQuiet -X DELETE "$baseUrl/todos/$($pair.Split("`t")[0])" | Out-Null
        Write-Host -NoNewline '.'
    }
    Write-Host ' deleted'

    Write-Host "fetching $rounds times; no fetch may return any of them"
    if (-not (Test-Rounds 'returned')) {
        [Console]::Error.WriteLine("consistency check FAILED after deletion; some records tagged '$tag' are still visible")
        exit 1
    }
    Write-Host 'consistency check passed'
}
