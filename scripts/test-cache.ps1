param([int]$GatewayPort = 18094, [int]$PostgresPort = 15439, [int]$RedisPort = 16383)

$ErrorActionPreference = 'Stop'
$env:GATEWAY_PORT = [string]$GatewayPort
$env:POSTGRES_PORT = [string]$PostgresPort
$env:REDIS_PORT = [string]$RedisPort
$project = 'cashcraft-test-' + [Guid]::NewGuid().ToString('N').Substring(0, 10)
$root = Split-Path -Parent $PSScriptRoot
$base = "http://127.0.0.1:$GatewayPort"

function Compose {
    docker compose --project-name $project --project-directory $root @args
    if ($LASTEXITCODE -ne 0) { throw "Docker Compose failed: $args" }
}

function Call-API($method, $path, $headers, $body) {
    $options = @{Uri = "$base$path"; Method = $method; TimeoutSec = 10}
    if ($headers) { $options.Headers = $headers }
    if ($null -ne $body) {
        $options.ContentType = 'application/json'
        $options.Body = ConvertTo-Json -InputObject $body -Compress
    }
    try {
        Invoke-RestMethod @options
    } catch {
        throw "$method ${path}: $($_.ErrorDetails.Message ?? $_.Exception.Message)"
    }
}

function Login($email, [switch]$Register) {
    $body = @{email = $email; password = 'local-smoke-password'}
    if ($Register) { $null = Call-API Post /api/auth/register $null $body }
    $token = (Call-API Post /api/auth/login $null $body).token
    if (!$token) { throw "No access token for $email" }
    @{Authorization = "Bearer $token"}
}

function Assert-Equal($actual, $expected, $description) {
    if ($actual -ne $expected) { throw "${description}: expected $expected, got $actual" }
}

function Wait-Gateway {
    for ($attempt = 0; $attempt -lt 25; $attempt++) {
        try { $null = Call-API Get /ping; return } catch { Start-Sleep -Seconds 1 }
    }
    throw 'Gateway did not answer /ping'
}

$summary = '/api/reports/summary?from=2026-11-01&to=2026-11-30'
$expense = @{category = 'groceries'; amount = 25; date = '2026-11-28'; description = 'test expense'}

try {
    Compose up -d --build --wait --wait-timeout 75
    Wait-Gateway
    $a = Login 'alice@example.com' -Register
    $b = Login 'bob@example.com' -Register
    $null = Call-API Post /api/budgets $a @{category = 'groceries'; limit = 100}
    $null = Call-API Post /api/budgets $b @{category = 'groceries'; limit = 60}
    Assert-Equal (Call-API Get /api/budgets $a)[0].limit 100 'Alice budget'
    Assert-Equal (Call-API Get /api/budgets $b)[0].limit 60 'Bob budget'

    $null = Call-API Post /api/transactions $a $expense
    Assert-Equal (Call-API Get $summary $a)[0].total 25 'Initial report'
    Assert-Equal (Call-API Get $summary $a)[0].total 25 'Repeated report'
    $keys = @(Compose exec -T redis redis-cli --scan --pattern 'cashcraft:v2:*:report:summary:*')
    Assert-Equal $keys.Count 1 'Expected one versioned report in Redis'
    $ttl = [int](Compose exec -T redis redis-cli TTL $keys[0])
    if ($ttl -lt 1 -or $ttl -gt 30) { throw "Unexpected report TTL: $ttl" }

    $null = Call-API Post /api/transactions $a $expense
    Assert-Equal (Call-API Get $summary $a)[0].total 50 'Immediately refreshed report'
    $bobTransactions = Invoke-WebRequest -Uri "$base/api/transactions" -Headers $b -TimeoutSec 10
    Assert-Equal $bobTransactions.Content.Trim() '[]' 'Bob transactions'
    $bobReport = Invoke-WebRequest -Uri "$base$summary" -Headers $b -TimeoutSec 10
    Assert-Equal $bobReport.Content.Trim() '[]' 'Bob report'
    if ((Call-API Get /api/transactions/export.csv $b) -match 'test expense') {
        throw 'CSV leaked data across accounts'
    }

    Compose stop redis
    $null = Call-API Post /api/transactions $a $expense
    Assert-Equal (Call-API Get $summary $a)[0].total 75 'Report during Redis outage'
    if (((Compose logs ledger) -join "`n") -notmatch 'Redis GET failed') {
        throw 'Redis failure was not logged'
    }
    Compose start redis
    Assert-Equal (Call-API Get $summary $a)[0].total 75 'Report after Redis restart'
    Compose restart gateway
    Wait-Gateway
    $a = Login 'alice@example.com'
    Assert-Equal (Call-API Get $summary $a)[0].total 75 'Account survives Gateway restart'
    Write-Output 'PASS: account isolation, TTL, report refresh, Redis outage and recovery'
} catch {
    Compose logs --no-color --tail 25 gateway ledger postgres
    throw
} finally {
    Compose down --volumes
}
