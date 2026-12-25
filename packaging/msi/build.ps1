param(
    [string]$GtkBinDir = $env:VOKKO_GTK_BIN,
    [string]$WixBinDir = "C:\Program Files (x86)\WiX Toolset v3.11\bin"
)

$ErrorActionPreference = "Stop"

$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$clientDir = Join-Path $root "client"
$msiDir = Join-Path $root "packaging\msi"
$outDir = Join-Path $root "packaging\out"
$staging = Join-Path $msiDir "staging"

if (-not (Test-Path $WixBinDir)) {
    throw "WiX Toolset não encontrado em $WixBinDir (instale wix311)."
}

Write-Host "==> Compilando vokko-client (release, Windows)"
Push-Location $clientDir
try {
    cargo build --release --features "gui voice audio" --bin vokko-client
} finally {
    Pop-Location
}

$exe = Join-Path $clientDir "target\release\vokko-client.exe"
if (-not (Test-Path $exe)) {
    throw "Binário não encontrado: $exe"
}

New-Item -ItemType Directory -Force -Path $outDir | Out-Null
Remove-Item -Recurse -Force $staging -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force -Path $staging | Out-Null
Copy-Item -Path $exe -Destination (Join-Path $staging "vokko-client.exe")

$requiredDlls = @(
    "libgtk-4-1.dll",
    "libgdk-4-0.dll",
    "libgobject-2.0-0.dll",
    "libglib-2.0-0.dll",
    "libpango-1.0-0.dll",
    "libpangocairo-1.0-0.dll"
)

if ($GtkBinDir -and (Test-Path $GtkBinDir)) {
    foreach ($dll in $requiredDlls) {
        $src = Join-Path $GtkBinDir $dll
        if (Test-Path $src) {
            Copy-Item -Path $src -Destination (Join-Path $staging $dll)
        } else {
            Write-Warning "DLL ausente no GTK runtime: $dll"
        }
    }
} else {
    Write-Warning "VOKKO_GTK_BIN não informado; o instalador conterá apenas o executável."
}

$wxs = Join-Path $msiDir "Vokko.wxs"
$wixobj = Join-Path $msiDir "Vokko.wixobj"
$msi = Join-Path $outDir "vokko-client-0.1.0-amd64.msi"

& (Join-Path $WixBinDir "candle.exe") -out $wixobj $wxs
if ($LASTEXITCODE -ne 0) { throw "candle.exe falhou" }

& (Join-Path $WixBinDir "light.exe") -ext WixUIExtension -out $msi $wixobj
if ($LASTEXITCODE -ne 0) { throw "light.exe falhou" }

Write-Host "==> OK: $msi"
