Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

$baseUrl = if ($env:BASE_URL) { $env:BASE_URL } else { 'http://localhost:8080' }
$script:todoId = ''
$script:failed = 0
$script:skipped = 0
$script:status = ''
$script:body = ''
$script:curlExitCode = 0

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
    $script:curlExitCode = $process.ExitCode
    $process.Dispose()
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

function Invoke-Api {
    param(
        [string]$Method,
        [string]$Path,
        [string]$Body,
        [string]$ContentType = 'application/json'
    )
    $curlArgs = @()
    if ($Method -ne 'GET') { $curlArgs += @('-X', $Method) }
    $curlArgs += "$baseUrl$Path"
    if ($PSBoundParameters.ContainsKey('Body')) {
        $curlArgs += @('-H', "Content-Type: $ContentType", '-d', $Body)
    }

    Write-Host ''
    Write-Host ('$ curl ' + (($curlArgs | ForEach-Object { Format-Arg $_ }) -join ' '))

    $output = Invoke-NativeCurl (@('-sS', '-w', '\n%{http_code}') + $curlArgs)
    if ($script:curlExitCode -ne 0) {
        $script:status = '000'
        $script:body = 'curl request failed'
    } else {
        $newline = $output.LastIndexOf("`n")
        $script:status = $output.Substring($newline + 1).Trim()
        $script:body = if ($newline -gt 0) { $output.Substring(0, $newline).TrimEnd("`r") } else { '' }
    }
    if ($script:body) { Write-Host $script:body } else { Write-Host '(no body)' }
}

function Report {
    param([string]$Result, [string]$Name, [string]$Detail = '')
    switch ($Result) {
        'PASS' { return }
        'FAIL' { $script:failed += 1 }
        'SKIP' { $script:skipped += 1 }
    }
    Write-Host ('{0,-4} {1}' -f $Result, $Name)
    if ($Detail) { Write-Host ('       ' + $Detail) }
}

function Assert-Status {
    param([string]$Name, [string]$Expected)
    if ($script:status -eq $Expected) {
        Report 'PASS' $Name
    } else {
        Report 'FAIL' $Name "expected HTTP $Expected, got $($script:status)"
    }
}

function Assert-Contains {
    param([string]$Name, [string]$Needle)
    if ($script:body.Contains($Needle)) {
        Report 'PASS' $Name
    } else {
        Report 'FAIL' $Name "expected the body to contain `"$Needle`""
    }
}

function Assert-NotContains {
    param([string]$Name, [string]$Needle)
    if (-not $script:body.Contains($Needle)) {
        Report 'PASS' $Name
    } else {
        Report 'FAIL' $Name "expected the body not to contain `"$Needle`""
    }
}

function Remove-TestTodo {
    if ($script:todoId) {
        Invoke-NativeCurl '-sS', '-X', 'DELETE', "$baseUrl/todos/$($script:todoId)" | Out-Null
    }
}

try {
    Invoke-Api GET /health
    Assert-Status 'GET /health returns 200' 200
    Assert-Contains 'GET /health reports ready' '"status":"ready"'

    Invoke-Api GET /health/live
    Assert-Status 'GET /health/live returns 200' 200
    Assert-Contains 'GET /health/live reports live' '"status":"live"'

    Invoke-Api GET /health/ready
    Assert-Status 'GET /health/ready returns 200' 200

    Invoke-Api GET /todos
    Assert-Status 'GET /todos returns 200' 200

    Invoke-Api POST /todos '{"title":"curl-tests.ps1","completed":false}'
    Assert-Status 'POST /todos creates a todo (201)' 201
    $idMatch = [regex]::Match($script:body, '"id":"([^"]+)"')
    if ($idMatch.Success) { $script:todoId = $idMatch.Groups[1].Value }

    Invoke-Api POST /todos '{"completed":true}'
    Assert-Status 'POST /todos without a title returns 400' 400
    Assert-Contains 'POST /todos without a title names the problem' '"title is required"'

    Invoke-Api POST /todos '{"title":'
    Assert-Status 'POST /todos with invalid JSON returns 400' 400

    Invoke-Api POST /todos '{"title":"x"}' 'text/plain'
    Assert-Status 'POST /todos with text/plain returns 415' 415

    if (-not $script:todoId) {
        Report 'SKIP' 'todo lifecycle (list, update, delete)' 'POST /todos did not return an id'
    } else {
        $id = $script:todoId

        Invoke-Api GET /todos
        Assert-Status 'GET /todos still returns 200' 200
        Assert-Contains 'GET /todos lists the created todo' ('"id":"' + $id + '"')

        Invoke-Api PUT "/todos/$id" '{"title":"curl-tests.ps1 updated","completed":true}'
        Assert-Status 'PUT /todos/:id updates the todo (200)' 200
        Assert-Contains 'PUT /todos/:id returns the new values' '"title":"curl-tests.ps1 updated","completed":true'

        Invoke-Api PUT "/todos/$id" '{}'
        Assert-Status 'PUT /todos/:id with an empty body returns 400' 400

        Invoke-Api PUT /todos/does-not-exist '{"completed":false}'
        Assert-Status 'PUT /todos/:id for an unknown id returns 404' 404

        Invoke-Api DELETE "/todos/$id"
        Assert-Status 'DELETE /todos/:id deletes the todo (204)' 204
        $script:todoId = ''

        Invoke-Api DELETE "/todos/$id"
        Assert-Status 'DELETE /todos/:id for an unknown id returns 404' 404

        Invoke-Api GET /todos
        Assert-Status 'GET /todos still returns 200' 200
        Assert-NotContains 'GET /todos no longer lists the deleted todo' ('"id":"' + $id + '"')
    }
} finally {
    Remove-TestTodo
}

if ($script:failed -gt 0) {
    Write-Host ''
    Write-Host "$script:failed failed, $script:skipped skipped"
    exit 1
}
exit 0
