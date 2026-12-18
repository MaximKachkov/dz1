param([switch]$Test)

$ErrorActionPreference = 'Stop'

$settings = @{
    POSTGRES_DB = 'users'
    POSTGRES_USER = 'users'
    POSTGRES_PASSWORD = ''
    DB_HOST_PORT = '55432'
    DATABASE_URL = ''
    HTTP_ADDR = ''
    JWT_ACCESS_SECRET = ''
    JWT_REFRESH_SECRET = ''
    JWT_ACCESS_TTL = ''
    JWT_REFRESH_TTL = ''
    TEST_DATABASE_URL = ''
}
$original = @{}

Push-Location $PSScriptRoot
try {
    $envFile = Join-Path $PSScriptRoot '.env'
    if (-not (Test-Path -LiteralPath $envFile -PathType Leaf)) {
        Copy-Item -LiteralPath '.env.example' -Destination $envFile
    }
    $envLines = @(Get-Content -LiteralPath $envFile -Encoding UTF8)
    foreach ($line in $envLines) {
        if ($line -match '^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$' -and
            $settings.ContainsKey($Matches[1]) -and $Matches[2]) {
            $settings[$Matches[1]] = $Matches[2]
        }
    }
    foreach ($key in @($settings.Keys)) {
        $original[$key] = [Environment]::GetEnvironmentVariable($key, 'Process')
        if ($original[$key]) {
            $settings[$key] = $original[$key]
        }
    }

    $missingSecrets = @('POSTGRES_PASSWORD', 'JWT_ACCESS_SECRET', 'JWT_REFRESH_SECRET') |
        Where-Object { -not $settings[$_] }
    if ($missingSecrets) {
        $random = [Security.Cryptography.RandomNumberGenerator]::Create()
        try {
            foreach ($key in $missingSecrets) {
                $bytes = New-Object byte[] 32
                $random.GetBytes($bytes)
                $settings[$key] = [BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
                $envLines = @($envLines | Where-Object { $_ -notmatch "^\s*$key\s*=" })
                $envLines += "$key=$($settings[$key])"
            }
        } finally {
            $random.Dispose()
        }
        [IO.File]::WriteAllLines($envFile, [string[]]$envLines)
    }

    if (-not $settings.DATABASE_URL) {
        $dbUser = [Uri]::EscapeDataString($settings.POSTGRES_USER)
        $dbPassword = [Uri]::EscapeDataString($settings.POSTGRES_PASSWORD)
        $dbName = [Uri]::EscapeDataString($settings.POSTGRES_DB)
        $dbPort = $settings.DB_HOST_PORT
        $settings.DATABASE_URL = "postgres://${dbUser}:${dbPassword}@127.0.0.1:${dbPort}/${dbName}?sslmode=disable"
    }
    if ($Test -and -not $settings.TEST_DATABASE_URL) {
        $settings.TEST_DATABASE_URL = $settings.DATABASE_URL
    }
    foreach ($key in $settings.Keys) {
        [Environment]::SetEnvironmentVariable($key, $settings[$key], 'Process')
    }

    docker compose up --detach --wait --wait-timeout 60 postgres
    if ($LASTEXITCODE -ne 0) {
        throw "PostgreSQL did not start (exit code $LASTEXITCODE)."
    }
    if ($Test) {
        go test -count=1 ./...
        if ($LASTEXITCODE -ne 0) {
            throw "Tests failed (exit code $LASTEXITCODE)."
        }
        return
    }
    go run ./cmd/api
    if ($LASTEXITCODE -ne 0) {
        throw "The API stopped (exit code $LASTEXITCODE)."
    }
} finally {
    foreach ($key in $original.Keys) {
        [Environment]::SetEnvironmentVariable($key, $original[$key], 'Process')
    }
    Pop-Location
}
