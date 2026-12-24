# MSI Installer Approach for Windows

## Overview
Since this is a Linux development environment, generating a native `.msi` file requires Windows-specific tools. This document outlines the approach and provides scripts/guidelines for creating the MSI installer.

## Required Tools (Windows)

### Option 1: WiX Toolset (Recommended)
- Website: https://wixtoolset.org/
- Install: `choco install wix` or download installer
- Creates professional `.msi` packages from XML definitions

### Option 2: NSIS (Nullsoft Scriptable Install System)
- Website: https://nsis.sourceforge.io/
- Creates `.exe` installers that can include MSI features
- Simpler syntax, good for basic installers

### Option 3: Advanced Installer
- Commercial tool with full features
- Visual designer for installer creation

## MSI Creation Workflow

### 1. Prepare GTK4 Runtime Bundling
Since the application depends on GTK4, we need to bundle the necessary DLLs:

```powershell
# GTK4 runtime DLLs to include:
# - libgtk-4-1.dll and all its dependencies
# - libadwaita-1-0.dll
# - libgdk-4-0.dll
# - libgobject-2.0-0.dll
# - libpangocairo-1.0-0.dll
# - libpng16-16.dll, libjpeg-62.dll, etc.
# - libicudata*.dll, libicu*.dll

# Copy DLLs from a Windows GTK4 installation or use winlibs
gtk_dlls=(
    "libgtk-4-1.dll"
    "libadwaita-1-0.dll"
    "libgdk-4-0.dll"
    "libgobject-2.0-0.dll"
    "libpangocairo-1.0-0.dll"
    "libcairo-gobject-10-0.dll"
    "libgraphene-1.0-0.dll"
    "libpango-1.0-0.dll"
    "libharfbuzz-0.dll"
    "libfreetype-6.dll"
    "libpng16-16.dll"
    "libjpeg-62.dll"
    "libtiff-5.dll"
    "libwebp-7.dll"
    "libuuid-1.dll"
    "libgcc_s_seh-1.dll"
    "libstdc++-6.dll"
)
```

### 2. WiX XML Definition Example

Create `vokko-client.wxs`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<WixSource xmlns="http://schemas.microsoft.com/wix/2006/wi">

  <!-- Define the application directory -->
  <Fragment>
    <Directory Id="TARGETDIR" Name="Source">
      <Directory Id="ProgramFilesFolder">
        <Directory Id="VOKKO_COMPANY">
          <Directory Id="INSTALLFOLDER" Name="Vokko" />
        </Directory>
      </Directory>
    </Directory>
  </Fragment>

  <Product Id="*" Name="Vokko Client" 
           Language="1033" Version="0.1.0" 
           Manufacturer="Vokko Project" 
           UpgradeCode="PUT-GUID-HERE">

    <Package Id="*" InstallerVersion="200" 
             Compressed="yes" 
             InstallScope="perUser" />

    <MajorUpgrade DowngradeErrorMessage="A newer version of Vokko is already installed." />
    <MediaTemplate Cabinet="vokko.cab" />

    <InstallExecuteSequence>
      <RemoveExistingProducts After="InstallValidate" />
    </InstallExecuteSequence>

    <Feature Id="Complete" Level="1">
      <ComponentGroupRef Id="ProductComponents" />
    </Feature>
  </Product>

  <Fragment>
    <ComponentGroup Id="ProductComponents" Directory="INSTALLFOLDER">
      <!-- Binary -->
      <Component Id="vokko-client.exe">
        <File Id="vokko-client-exe" Source="..\..\target\release\wokko-client.exe" />
      </Component>

      <!-- GTK4 Runtime DLLs -->
      <Component Id="gtk-runtime">
        <File Id="libgtk-4-1" Source="..\..\dlls\libgtk-4-1.dll" />
        <File Id="libadwaita-1-0" Source="..\..\dlls\libadwaita-1-0.dll" />
        <File Id="libgdk-4-0" Source="..\..\dlls\libgdk-4-0.dll" />
        <File Id="libgobject-2-0-0" Source="..\..\dlls\libgobject-2-0-0.dll" />
        <File Id="libpangocairo-1-0-0" Source="..\..\dlls\libpangocairo-1-0-0.dll" />
        <!-- Add all other required DLLs -->
      </Component>
    </ComponentGroup>
  </Fragment>
</WixSource>
```

### 3. Build Script (PowerShell)

Create `build.ps1`:

```powershell
# build.ps1 - Build Vokko Client MSI installer

# Step 1: Build the Release binary
Write-Host "Building vokko-client release binary..." -ForegroundColor Cyan
cargo build --features "gui voice audio" --bin vokko-client --release

# Step 2: Copy binary and DLLs to staging directory
Write-Host "Setting up installer directory..." -ForegroundColor Cyan
$installDir = "./vokko-installer"
Remove-Item -Recurse -Force $installDir
New-Item -ItemType Directory -Path "$installDir\Vokko" | Out-Null

# Copy binary
Copy-Item -Path "./target/release/vokko-client.exe" -Destination "$installDir\Vokko\"

# Copy GTK4 DLLs (obtain from winlibs or system)
Write-Host "Copying GTK4 runtime DLLs..." -ForegroundColor Cyan
$dlls = @("libgtk-4-1.dll", "libadwaita-1-0.dll", "libgdk-4-0.dll", "libgobject-2.0-0.dll")
foreach ($dll in $dlls) {
    # Try to find DLL in common locations
    $paths = @(
        "C:/GTK/gtk/bin/$dll"
        "C:/winlibs/mingw/bin/$dll"
        "./dlls/$dll"
    )
    foreach ($path in $paths) {
        if (Test-Path $path) {
            Copy-Item -Path $path -Destination "$installDir\Vokko\"
            Write-Host "  Copied: $dll" -ForegroundColor Green
            break
        }
    }
}

# Step 3: Create WiX source file
Write-Host "Creating WiX installer definition..." -ForegroundColor Cyan
# (See vokko-client.wxs above)

# Step 4: Build MSI with candle and light
Write-Host "Building MSI package..." -ForegroundColor Cyan
$wixDir = "C:/Program Files/wix311/bin" # Adjust this path
$candle = Join-Path $wixDir "candle.exe"
$light = Join-Path $wixDir "light.exe"

& $candle -out vokko-client.msi vokko-client.wxs
& $light -out vokko-client.msi vokko-client.wixobj

Write-Host "MSI installer created: vokko-client.msi" -ForegroundColor Green
```

### 4. Alternative: Inno Setup Script

If WiX is too complex, Inno Setup is a simpler alternative:

```ini
; build.iss - Inno Setup script
[Setup]
AppName="Vokko Client"
AppVersion=0.1.0
AppPublisher="Vokko Project"
AppPublisherURL="https://vokko.com"
DefaultDirName={pf}\Vokko
UninstallDisplayIcon={pf}\Vokko\vokko-client.exe
UninstallDisplayLanguage=2052
SetupIconFile=images\appicon.ico
UninstallIcon=images\appicon.ico
Compression=lzma
SolidCompression=yes

[Files]
; Copy binary
Source: "target\release\vokko-client.exe"; DestDir: "{pf}\Vokko"
Source: "dlls\libgtk-4-1.dll"; DestDir: "{pf}\Vokko"
Source: "dlls\libadwaita-1-0.dll"; DestDir: "{pf}\Vokko"
Source: "dlls\libgdk-4-0.dll"; DestDir: "{pf}\Vokko"
Source: "dlls\libgobject-2-0-0.dll"; DestDir: "{pf}\Vokko"
; ... add other DLLs

[Icons]
Name: "{pf}\Vokko\Vokko Client"; Filename: "vokko-client.exe"
Name: "Desktop\Vokko Client"; Filename: "vokko-client.exe"

[Run]
Name: "Vokko Client"; Filename: "{pf}\Vokko\vokko-client.exe"; Flags: nowait skipifsilent
```

## Verification

After creating the MSI, verify:
1. Application launches without missing DLL errors
2. GTK4 application appears correctly
3. All features (voice, audio) work as expected
4. Uninstall removes all components properly

## CI/CD Integration

For GitHub Actions or similar CI pipelines, consider:
- Using `microsoft/terminal` and wine for basic testing (limited)
- Cross-compiling with `cross` tool: `cross build --target x86_64-pc-windows-msvc`
- Using GitHub's Windows runners with the required tools installed