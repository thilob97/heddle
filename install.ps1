<#
.SYNOPSIS
Installiert heddle unter Windows (amd64 und arm64).

.DESCRIPTION
Holt das passende Release-Archiv von GitHub, prueft die SHA-256-Summe und legt
heddle.exe samt heddlew.exe atomar nach %LOCALAPPDATA%\Programs\heddle. Danach
richtet das Skript - ausser mit -NoWatcher - den Waechter ein
(Aufgabenplanung) und ergaenzt den Zielordner im PATH des Benutzers. Ein
erneuter Lauf ist das Update; ein vorhandenes heddle-tui.exe im selben Ordner
wird dabei mitaktualisiert.

Beim Einzeiler (irm ... | iex) lassen sich die Optionen ueber
HEDDLE_INSTALL_VERSION, HEDDLE_INSTALL_DIR, HEDDLE_INSTALL_FROM_DIR,
HEDDLE_INSTALL_NO_WATCHER, HEDDLE_INSTALL_WITH_TUI, HEDDLE_INSTALL_NO_TUI und
HEDDLE_INSTALL_UNINSTALL setzen.

.PARAMETER Version
Release-Tag wie v0.4.0 (Standard: neuestes Release).

.PARAMETER Dir
Zielordner der Dateien (Standard: %LOCALAPPDATA%\Programs\heddle).

.PARAMETER FromDir
Offline installieren: Zip und checksums.txt aus diesem Ordner (z. B. dist\),
ohne Netzwerk.

.PARAMETER NoWatcher
Waechter nicht einrichten.

.PARAMETER WithTui
heddle-tui mitinstallieren (sonst nur mitaktualisieren, wenn es schon im
Zielordner liegt).

.PARAMETER NoTui
heddle-tui nicht anfassen.

.PARAMETER Uninstall
Waechter entfernen, Dateien und PATH-Eintrag loeschen; die Daten bleiben.

.EXAMPLE
irm https://raw.githubusercontent.com/thilob97/heddle/main/install.ps1 | iex

.EXAMPLE
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/thilob97/heddle/main/install.ps1))) -Version v0.4.0 -NoWatcher

.EXAMPLE
powershell -ExecutionPolicy Bypass -File .\install.ps1 -FromDir dist -NoWatcher

.EXAMPLE
powershell -ExecutionPolicy Bypass -File .\install.ps1 -Uninstall
#>
[CmdletBinding()]
param(
    [string]$Version = '',
    [string]$Dir = '',
    [string]$FromDir = '',
    [switch]$NoWatcher,
    [switch]$WithTui,
    [switch]$NoTui,
    [switch]$Uninstall
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

# GitHub verlangt TLS 1.2; PowerShell 5.1 verhandelt es nicht von selbst.
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

# Umlaute als Escapes: Die Datei bleibt reines ASCII, damit PowerShell 5.1
# sie ohne BOM in jeder Codepage richtig liest.
$ae = [string][char]0x00E4
$oe = [string][char]0x00F6
$ue = [string][char]0x00FC
$ss = [string][char]0x00DF

$repo = 'thilob97/heddle'
$releases = "https://github.com/$repo/releases"
# Dateiliste der Windows-Archive; beide liegen im Zip-Wurzelverzeichnis.
$assetFiles = @('heddle.exe', 'heddlew.exe')

# Optionen aus der Umgebung, damit auch `irm ... | iex` sie setzen kann.
# Ein ausdruecklicher Parameter hat Vorrang.
if ([string]::IsNullOrWhiteSpace($Version) -and
    -not [string]::IsNullOrWhiteSpace($env:HEDDLE_INSTALL_VERSION)) {
    $Version = $env:HEDDLE_INSTALL_VERSION.Trim()
}
if ([string]::IsNullOrWhiteSpace($Dir) -and
    -not [string]::IsNullOrWhiteSpace($env:HEDDLE_INSTALL_DIR)) {
    $Dir = $env:HEDDLE_INSTALL_DIR.Trim()
}
if ([string]::IsNullOrWhiteSpace($FromDir) -and
    -not [string]::IsNullOrWhiteSpace($env:HEDDLE_INSTALL_FROM_DIR)) {
    $FromDir = $env:HEDDLE_INSTALL_FROM_DIR.Trim()
}
$noWatcher = $NoWatcher.IsPresent -or
    ($env:HEDDLE_INSTALL_NO_WATCHER -match '^(?i:1|true|yes|on)$')
$uninstall = $Uninstall.IsPresent -or
    ($env:HEDDLE_INSTALL_UNINSTALL -match '^(?i:1|true|yes|on)$')
$withTui = $WithTui.IsPresent -or
    ($env:HEDDLE_INSTALL_WITH_TUI -match '^(?i:1|true|yes|on)$')
$noTui = $NoTui.IsPresent -or
    ($env:HEDDLE_INSTALL_NO_TUI -match '^(?i:1|true|yes|on)$')

function Resolve-LatestTag {
    $request = [System.Net.HttpWebRequest]::Create("$releases/latest")
    $request.AllowAutoRedirect = $false
    $request.UserAgent = 'heddle-installer'
    $request.Timeout = 30000
    try {
        $response = $request.GetResponse()
    }
    catch [System.Net.WebException] {
        if ($null -eq $_.Exception.Response) { throw }
        $response = $_.Exception.Response
    }
    try {
        $location = $response.Headers['Location']
    }
    finally {
        $response.Close()
    }
    if ([string]::IsNullOrWhiteSpace($location)) {
        throw "Das neueste Release lie${ss} sich nicht ermitteln."
    }
    $tag = ($location.TrimEnd('/') -split '/')[-1]
    if ($tag -notmatch '^v[0-9]') {
        throw "Das neueste Release lie${ss} sich nicht ermitteln (Antwort: $location)."
    }
    return $tag
}

function Save-Url {
    param(
        [string]$Url,
        [string]$Path
    )
    $last = $null
    for ($attempt = 1; $attempt -le 3; $attempt++) {
        try {
            Invoke-WebRequest -UseBasicParsing -UserAgent 'heddle-installer' `
                -Uri $Url -OutFile $Path
            return
        }
        catch {
            $last = $_
            Start-Sleep -Seconds $attempt
        }
    }
    throw "Download fehlgeschlagen: $Url ($($last.Exception.Message))"
}

function Get-ExpectedHash {
    param(
        [string]$ChecksumsPath,
        [string]$Asset
    )
    foreach ($line in [System.IO.File]::ReadAllLines($ChecksumsPath)) {
        if ($line.Trim() -match '^([0-9a-fA-F]{64})\s+\*?(.+)$') {
            if ($Matches[2].Trim() -eq $Asset) {
                return $Matches[1].ToLowerInvariant()
            }
        }
    }
    throw "checksums.txt enth${ae}lt keinen Eintrag f${ue}r $Asset"
}

function Test-ArchiveLayout {
    param([string]$ZipPath)
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::OpenRead($ZipPath)
    try {
        $seen = @()
        foreach ($entry in $archive.Entries) {
            $name = $entry.FullName -replace '\\', '/'
            if ($name.EndsWith('/')) {
                throw "Archiv enth${ae}lt ein Verzeichnis: $name"
            }
            if ($assetFiles -notcontains $name) {
                throw "Archiv enth${ae}lt eine unerwartete Datei: $name"
            }
            $seen += $name
        }
        foreach ($required in $assetFiles) {
            if ($seen -notcontains $required) {
                throw "Archiv enth${ae}lt keine Datei $required"
            }
        }
    }
    finally {
        $archive.Dispose()
    }
}

function Install-BinaryFile {
    param(
        [string]$Source,
        [string]$Target
    )
    $parent = Split-Path -Parent $Target
    $name = [System.IO.Path]::GetFileName($Target)
    $staged = Join-Path $parent ('.' + $name + '.' + [System.Guid]::NewGuid().ToString('N') + '.tmp')
    Copy-Item -LiteralPath $Source -Destination $staged -Force

    $backup = $Target + '.old'
    if (Test-Path -LiteralPath $backup) {
        Remove-Item -LiteralPath $backup -Force -ErrorAction SilentlyContinue
    }
    if (Test-Path -LiteralPath $Target) {
        # Eine laufende .exe laesst sich unter Windows nicht ueberschreiben,
        # aber umbenennen; danach ersetzt die neue Datei sie atomar.
        Move-Item -LiteralPath $Target -Destination $backup -Force
    }
    try {
        Move-Item -LiteralPath $staged -Destination $Target -Force
    }
    catch {
        if (Test-Path -LiteralPath $backup) {
            Move-Item -LiteralPath $backup -Destination $Target -Force -ErrorAction SilentlyContinue
        }
        Remove-Item -LiteralPath $staged -Force -ErrorAction SilentlyContinue
        throw
    }
    if (Test-Path -LiteralPath $backup) {
        Remove-Item -LiteralPath $backup -Force -ErrorAction SilentlyContinue
    }
}

function Get-UserPath {
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment')
    if ($null -eq $key) { return '' }
    try {
        $value = $key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
        if ($null -eq $value) { return '' }
        return [string]$value
    }
    finally {
        $key.Close()
    }
}

function Write-UserPath {
    param([string]$Value)
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    if ($null -eq $key) {
        throw "PATH lie${ss} sich nicht schreiben (HKCU\Environment)."
    }
    try {
        if ([string]::IsNullOrEmpty($Value)) {
            $key.DeleteValue('Path', $false)
            return
        }
        $key.SetValue('Path', $Value, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    }
    finally {
        $key.Close()
    }
}

function Test-PathEntry {
    param(
        [string]$PathValue,
        [string]$DirFull
    )
    $normalized = $DirFull.TrimEnd('\')
    foreach ($part in ($PathValue -split ';')) {
        if ($part.Trim().TrimEnd('\').Equals($normalized, [System.StringComparison]::OrdinalIgnoreCase)) {
            return $true
        }
    }
    return $false
}

function Add-UserPathEntry {
    param([string]$DirFull)
    $value = Get-UserPath
    if (Test-PathEntry -PathValue $value -DirFull $DirFull) {
        return $false
    }
    if ([string]::IsNullOrWhiteSpace($value)) {
        $newValue = $DirFull
    }
    else {
        $newValue = $value.TrimEnd(';') + ';' + $DirFull
    }
    Write-UserPath -Value $newValue
    return $true
}

function Clear-UserPathEntry {
    param([string]$DirFull)
    $value = Get-UserPath
    if ([string]::IsNullOrWhiteSpace($value)) {
        return $false
    }
    $normalized = $DirFull.TrimEnd('\')
    $kept = @()
    $removed = $false
    foreach ($part in ($value -split ';')) {
        if ([string]::IsNullOrWhiteSpace($part)) { continue }
        if ($part.Trim().TrimEnd('\').Equals($normalized, [System.StringComparison]::OrdinalIgnoreCase)) {
            $removed = $true
            continue
        }
        $kept += $part.Trim()
    }
    if (-not $removed) {
        return $false
    }
    Write-UserPath -Value ($kept -join ';')
    return $true
}

function Get-DataDir {
    if (-not [string]::IsNullOrWhiteSpace($env:HEDDLE_HOME)) {
        return $env:HEDDLE_HOME
    }
    if (-not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
        return (Join-Path $env:LOCALAPPDATA 'heddle')
    }
    return '%LOCALAPPDATA%\heddle'
}

if ([string]::IsNullOrWhiteSpace($Dir)) {
    if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
        throw 'LOCALAPPDATA ist nicht gesetzt; bitte -Dir angeben.'
    }
    $Dir = Join-Path $env:LOCALAPPDATA 'Programs\heddle'
}
$dirFull = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Dir)
$exe = Join-Path $dirFull 'heddle.exe'

if ($uninstall) {
    if (Test-Path -LiteralPath $exe) {
        & $exe tick --uninstall
        if ($LASTEXITCODE -ne 0) {
            Write-Warning "W${ae}chter konnte nicht entfernt werden; bitte `"$exe tick --uninstall`" pr${ue}fen."
        }
    }
    else {
        Write-Warning "$exe existiert nicht; kein W${ae}chter zu entfernen."
    }
    foreach ($name in $assetFiles) {
        $file = Join-Path $dirFull $name
        foreach ($candidate in @($file, ($file + '.old'))) {
            Remove-Item -LiteralPath $candidate -Force -ErrorAction SilentlyContinue
        }
    }
    if (Test-Path -LiteralPath $dirFull) {
        $rest = @(Get-ChildItem -LiteralPath $dirFull -Force)
        if ($rest.Count -eq 0) {
            try {
                Remove-Item -LiteralPath $dirFull -Force
            }
            catch {
                Write-Output "Hinweis: $dirFull lie${ss} sich nicht l${oe}schen und bleibt."
            }
        }
        else {
            Write-Output "Hinweis: $dirFull enth${ae}lt weitere Dateien und bleibt."
        }
    }
    if (Clear-UserPathEntry -DirFull $dirFull) {
        Write-Output "PATH-Eintrag entfernt: $dirFull (neues Terminal n${oe}tig)."
    }
    Write-Output "heddle entfernt: $exe"
    Write-Output "Daten bleiben erhalten unter $(Get-DataDir)."
    # Ein gescheitertes `tick --uninstall` ist nur ein Hinweis; der
    # Exit-Code der letzten nativen Anweisung darf den Lauf nicht kippen.
    $global:LASTEXITCODE = 0
    return
}

$machine = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) {
    # 32/64-Bit-Emulation auf Windows on ARM meldet hier die echte Maschine.
    $machine = $env:PROCESSOR_ARCHITEW6432
}
if ([string]::IsNullOrWhiteSpace($machine)) {
    throw "Die Prozessorarchitektur lie${ss} sich nicht ermitteln."
}
switch ($machine.ToUpperInvariant()) {
    'AMD64' { $arch = 'amd64' }
    'ARM64' { $arch = 'arm64' }
    default { throw "nicht unterst${ue}tzte Architektur: $machine (nur AMD64 und ARM64)" }
}

$fromFull = ''
if (-not [string]::IsNullOrWhiteSpace($FromDir)) {
    $fromFull = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($FromDir)
    if (-not (Test-Path -LiteralPath $fromFull -PathType Container)) {
        throw "Ordner fehlt: $fromFull"
    }
}

if ([string]::IsNullOrWhiteSpace($Version)) {
    if ($fromFull) {
        $pattern = "heddle_*_windows_$arch.zip"
        $found = @(Get-ChildItem -LiteralPath $fromFull -Filter $pattern -File)
        if ($found.Count -eq 0) {
            throw "kein Archiv f${ue}r windows/$arch in $fromFull"
        }
        if ($found.Count -gt 1) {
            throw "mehrere Archive in $fromFull; bitte -Version angeben"
        }
        if ($found[0].Name -notmatch ('^heddle_(.+)_windows_' + [regex]::Escape($arch) + '\.zip$')) {
            throw "Version lie${ss} sich nicht aus $($found[0].Name) lesen"
        }
        $Version = $Matches[1]
    }
    else {
        $Version = Resolve-LatestTag
    }
}

if ($Version -match '[/\\]' -or $Version.StartsWith('.')) {
    throw '-Version erwartet einen Tag wie v0.4.0'
}

$asset = "heddle_${Version}_windows_${arch}.zip"
$tempRoot = Join-Path ([System.IO.Path]::GetTempPath()) ('heddle-install-' + [System.Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tempRoot -Force | Out-Null

try {
    $download = Join-Path $tempRoot 'download'
    New-Item -ItemType Directory -Path $download -Force | Out-Null
    $zipPath = Join-Path $download $asset
    $checksumsPath = Join-Path $download 'checksums.txt'

    if ($fromFull) {
        $zipSource = Join-Path $fromFull $asset
        $checksumsSource = Join-Path $fromFull 'checksums.txt'
        if (-not (Test-Path -LiteralPath $zipSource -PathType Leaf)) {
            throw "Archiv fehlt: $zipSource"
        }
        if (-not (Test-Path -LiteralPath $checksumsSource -PathType Leaf)) {
            throw "Pr${ue}fsummen fehlen: $checksumsSource"
        }
        Copy-Item -LiteralPath $zipSource -Destination $zipPath -Force
        Copy-Item -LiteralPath $checksumsSource -Destination $checksumsPath -Force
    }
    else {
        Save-Url -Url "$releases/download/$Version/$asset" -Path $zipPath
        Save-Url -Url "$releases/download/$Version/checksums.txt" -Path $checksumsPath
    }

    $expected = Get-ExpectedHash -ChecksumsPath $checksumsPath -Asset $asset
    $actual = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($actual -ne $expected) {
        throw "SHA-256 stimmt nicht: $asset"
    }

    Test-ArchiveLayout -ZipPath $zipPath
    $extract = Join-Path $tempRoot 'extract'
    Expand-Archive -LiteralPath $zipPath -DestinationPath $extract -Force

    if (-not (Test-Path -LiteralPath $dirFull -PathType Container)) {
        New-Item -ItemType Directory -Path $dirFull -Force | Out-Null
    }
    foreach ($name in $assetFiles) {
        $source = Join-Path $extract $name
        if (-not (Test-Path -LiteralPath $source -PathType Leaf)) {
            throw "Archiv enth${ae}lt keine regul${ae}re Datei $name"
        }
        Install-BinaryFile -Source $source -Target (Join-Path $dirFull $name)
    }
}
finally {
    Remove-Item -LiteralPath $tempRoot -Recurse -Force -ErrorAction SilentlyContinue
}

$reported = @(& $exe --version)
if ($LASTEXITCODE -ne 0) {
    throw "$exe --version schlug fehl"
}
$reportedText = ($reported | Out-String).Trim()
Write-Output "Installiert: $exe"
Write-Output $reportedText
if (-not ($reportedText -match [regex]::Escape($Version))) {
    Write-Warning "Die gemeldete Version enth${ae}lt nicht `"$Version`"; bitte `"$exe --version`" pr${ue}fen."
}

if (Add-UserPathEntry -DirFull $dirFull) {
    Write-Output ''
    Write-Output "Hinweis: $dirFull wurde dem PATH des Benutzers hinzugef${ue}gt."
}
else {
    Write-Output "PATH des Benutzers enth${ae}lt bereits $dirFull."
}
Write-Output "Bitte ein neues Terminal ${oe}ffnen, damit `"heddle`" gefunden wird."

if ($noWatcher) {
    Write-Output "W${ae}chter nicht eingerichtet (-NoWatcher). Sp${ae}ter: `"$exe`" tick --install"
}
else {
    try {
        & $exe tick --install
        if ($LASTEXITCODE -ne 0) {
            Write-Warning "W${ae}chter lie${ss} sich nicht einrichten; sp${ae}ter nachholen: `"$exe`" tick --install"
        }
    }
    catch {
        Write-Warning "W${ae}chter lie${ss} sich nicht einrichten; sp${ae}ter nachholen: `"$exe`" tick --install"
    }
}

# heddle-tui hat einen eigenen Installer; ein Update von heddle zieht ein
# vorhandenes heddle-tui.exe im selben Ordner mit. Offline bleibt es unberuehrt.
$tuiExe = Join-Path $dirFull 'heddle-tui.exe'
if ($noTui) {
    # nichts
}
elseif (-not [string]::IsNullOrWhiteSpace($FromDir)) {
    if ($withTui) {
        Write-Warning "-WithTui braucht Netzwerk; offline sp${ae}ter: `"$exe`" tui --install"
    }
}
elseif ($withTui -or (Test-Path -LiteralPath $tuiExe -PathType Leaf)) {
    Write-Output ''
    try {
        $tuiScript = Invoke-RestMethod 'https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.ps1'
        & ([scriptblock]::Create($tuiScript)) -Dir $dirFull
    }
    catch {
        Write-Warning "heddle-tui lie${ss} sich nicht aktualisieren; sp${ae}ter: `"$exe`" tui --install"
    }
}
$global:LASTEXITCODE = 0
