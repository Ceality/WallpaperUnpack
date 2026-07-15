$ErrorActionPreference = "Stop"
$Root = Split-Path -Parent $PSScriptRoot
$Web = Join-Path $Root "web"
$Bin = Join-Path $Root "bin"

Push-Location $Web
try {
    npm ci
    npm run build
} finally {
    Pop-Location
}

New-Item -ItemType Directory -Force -Path $Bin | Out-Null
Push-Location $Root
try {
    $targets = @(
        @{ GOOS = "windows"; GOARCH = "amd64"; Name = "wallpaperunpack-windows-amd64.exe" },
        @{ GOOS = "windows"; GOARCH = "arm64"; Name = "wallpaperunpack-windows-arm64.exe" },
        @{ GOOS = "linux"; GOARCH = "amd64"; Name = "wallpaperunpack-linux-amd64" },
        @{ GOOS = "linux"; GOARCH = "arm64"; Name = "wallpaperunpack-linux-arm64" }
    )
    foreach ($target in $targets) {
        $env:GOOS = $target.GOOS
        $env:GOARCH = $target.GOARCH
        $env:CGO_ENABLED = "0"
        go build -trimpath -ldflags="-s -w" -o (Join-Path $Bin $target.Name) .
    }
} finally {
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
    Remove-Item Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
