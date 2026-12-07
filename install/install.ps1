# Tusk Engine - Windows Auto-Installer
# Usage: iwr -useb https://tusk.sh/install.ps1 | iex

$ErrorActionPreference = 'Stop'
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$Repo = "tusk-framework/tusk-engine"
$TuskHome = "$HOME\.tusk"
$BinDir = "$TuskHome\bin"
$ArchiveName = "tusk_Windows_x86_64.zip"

Write-Host "--- Tusk Engine Auto-Installer ---" -ForegroundColor Cyan

if (!(Test-Path $BinDir)) {
    New-Item -ItemType Directory -Force -Path $BinDir | Out-Null
}

$Version = $env:TUSK_VERSION
if ([string]::IsNullOrWhiteSpace($Version)) {
    $Release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -UseBasicParsing
    $Version = $Release.tag_name
}

if ([string]::IsNullOrWhiteSpace($Version)) {
    throw "Unable to resolve latest Tusk Engine release version."
}

$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$TempDir = Join-Path ([System.IO.Path]::GetTempPath()) ("tusk-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Force -Path $TempDir | Out-Null

try {
    $TuskZip = Join-Path $TempDir $ArchiveName
    $ChecksumsPath = Join-Path $TempDir "checksums.txt"

    Write-Host "Downloading Tusk Engine $Version ($ArchiveName)..." -ForegroundColor Yellow
    Invoke-WebRequest -Uri "$BaseUrl/$ArchiveName" -OutFile $TuskZip -UseBasicParsing
    Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath -UseBasicParsing

    $ExpectedLine = Get-Content -Path $ChecksumsPath | Where-Object {
        $_ -match "^(?<sha>[0-9a-fA-F]{64})\s+\*?$([Regex]::Escape($ArchiveName))$"
    } | Select-Object -First 1

    if (-not $ExpectedLine) {
        throw "Checksum entry for $ArchiveName not found in checksums.txt."
    }

    $null = $ExpectedLine -match "^(?<sha>[0-9a-fA-F]{64})\s+"
    $ExpectedSha = $Matches['sha'].ToLowerInvariant()
    $ActualSha = (Get-FileHash -Algorithm SHA256 -Path $TuskZip).Hash.ToLowerInvariant()

    if ($ActualSha -ne $ExpectedSha) {
        throw "SHA-256 verification failed for $ArchiveName (expected $ExpectedSha, got $ActualSha)."
    }

    Write-Host "Checksum verified ($ActualSha). Extracting Tusk Engine..." -ForegroundColor Yellow
    Expand-Archive -Path $TuskZip -DestinationPath $BinDir -Force
}
finally {
    if (Test-Path $TempDir) {
        Remove-Item -Path $TempDir -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$CurrentPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ([string]::IsNullOrEmpty($CurrentPath)) {
    [Environment]::SetEnvironmentVariable("Path", $BinDir, "User")
    $env:Path += ";$BinDir"
} elseif ($CurrentPath -notlike "*$BinDir*") {
    Write-Host "Adding Tusk bin to User PATH..." -ForegroundColor Yellow
    [Environment]::SetEnvironmentVariable("Path", "$CurrentPath;$BinDir", "User")
    $env:Path += ";$BinDir"
}

Write-Host "`nInstallation Complete!" -ForegroundColor Green
Write-Host "Please restart your terminal, then provision the signed PHP, Composer, and RoadRunner toolchain:"
Write-Host "  tusk setup --toolchain"
