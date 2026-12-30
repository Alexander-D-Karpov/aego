param([string]$OperationName, [string]$File, [string]$Candidate, [string]$Interrupted, [string]$CaseProfile)

$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:GITHUB_SERVER_URL -ne 'https://github.com' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Windows package checks require a fresh hosted runner.'
}
$pathHelper = Join-Path $PSScriptRoot '../../tools/release/windows/path.ps1'
. $pathHelper
$registry = @(
    'HKCU:\Software\Aego',
    'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Aego',
    'HKCU:\Software\Classes\Aego.Project', 'HKCU:\Software\Classes\Aego.Scene', 'HKCU:\Software\Classes\Aego.Prefab',
    'HKCU:\Software\Classes\Directory\shell\Aego', 'HKCU:\Software\Classes\Directory\Background\shell\Aego',
    'HKCU:\Software\Classes\.aego', 'HKCU:\Software\Classes\.aescene', 'HKCU:\Software\Classes\.aeprefab'
)
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'Aego'
$link = Join-Path ([Environment]::GetFolderPath('Desktop')) 'Aego.lnk'
$state = Join-Path $env:RUNNER_TEMP 'aego-setup-state.json'
function Read-UserPath {
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment')
    try {
        if ($null -eq $key -or $key.GetValueNames() -inotcontains 'Path') { return 'missing' }
        return ('' + $key.GetValueKind('Path') + ':' + $key.GetValue('Path', '', 'DoNotExpandEnvironmentNames'))
    } finally { if ($key) { $key.Dispose() } }
}
function Invoke-Setup([string]$Setup, [string[]]$Flags, [int]$Expected = 0) {
    $process = Start-Process -FilePath $Setup -ArgumentList $Flags -Wait -PassThru
    if ($process.ExitCode -ne $Expected) { throw "Unexpected setup status $($process.ExitCode), expected $Expected." }
}
function Remove-TestInstall([string]$Dir) {
    $uninstaller = Join-Path $Dir 'uninstall.exe'
    Invoke-Setup $uninstaller @('/S')
    for ($i = 0; $i -lt 100 -and (Test-Path $uninstaller); $i++) { Start-Sleep -Milliseconds 200 }
    if (Test-Path $uninstaller) { throw 'Uninstaller is still running.' }
}
function Assert-Empty {
    foreach ($entry in $registry + @($menu, $link, $state)) {
        if (Test-Path $entry) { throw 'Existing editor installation or incomplete uninstall.' }
    }
}
function Assert-Install([string]$Dir) {
    $saved = Get-Content -LiteralPath $state -Raw | ConvertFrom-Json
    if ([Environment]::GetEnvironmentVariable('Path', 'Machine') -cne $saved.machine) { throw 'Machine PATH changed.' }
    if ($Dir -cne $saved.directory -or (Read-UserPath) -cne $saved.installed) { throw 'Updated user PATH or directory differs.' }
    foreach ($entry in $registry + @($link, (Join-Path $menu 'Aego.lnk'))) {
        if (-not (Test-Path $entry)) { throw "Missing registration $entry" }
    }
    $shell = New-Object -ComObject WScript.Shell
    if ($shell.CreateShortcut($link).TargetPath -ine (Join-Path $Dir 'aego-editor.exe')) { throw 'Incorrect shortcut target.' }
}
if ($OperationName -eq 'Before') {
    Assert-Empty
    $raw = [Text.Encoding]::UTF8.GetBytes((Read-UserPath))
    Write-Output ('isolated account checked ' + [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData($raw)))
    exit 0
}
if ($OperationName -eq 'Signature') {
    $signature = (Get-AuthenticodeSignature -LiteralPath $File).Status
    if ($signature -ne 'NotSigned') { throw "Unexpected Authenticode status $signature" }
    Write-Output "Authenticode $signature"
    exit 0
}
if ($OperationName -eq 'Check') { Assert-Install $File; exit 0 }
if ($OperationName -eq 'Remove') {
    Assert-Install $File
    $before = (Get-Content -LiteralPath $state -Raw | ConvertFrom-Json).before
    Remove-TestInstall $File
    if ((Read-UserPath) -cne $before -or (Get-Content (Join-Path $File 'user-data.txt')) -cne 'preserve') {
        throw 'Uninstall changed user data or PATH.'
    }
    Remove-Item -LiteralPath $state
    Assert-Empty
    exit 0
}
if ($OperationName -ne 'Setup' -or $CaseProfile -notin @('clean-profile', 'existing-profile')) { throw 'Invalid package command.' }
Assert-Empty
$dir = Join-Path $env:RUNNER_TEMP ('Aego test ' + $CaseProfile)
if (Test-Path $dir) { throw 'Target already exists.' }
$before = Read-UserPath
$machineBefore = [Environment]::GetEnvironmentVariable('Path', 'Machine')
$env:AEGO_PATH_ROOT = $env:RUNNER_TEMP
$alias = "%AEGO_PATH_ROOT%\Aego test $CaseProfile"
if ((Plan-AegoPathInstall $alias $dir).Changed) { throw 'Environment reference duplicated.' }
Write-Output 'verified variable done'
if ((Plan-AegoPathInstall ('"' + $dir.ToUpperInvariant() + '\\"') $dir).Changed) { throw 'Equivalent path duplicated.' }
Write-Output 'verified equivalent done'
if ((Plan-AegoPathInstall "$dir;$dir" $dir).Changed) { throw 'Duplicate added.' }
Write-Output 'verified duplicate done'
$long = ('C:\Engine;' * 1200)
if ((Plan-AegoPathInstall $long $dir).Value -cne "$long;$dir") { throw 'Long PATH changed.' }
Write-Output 'verified long done'
$unicode = "$dir-" + [char]0x0416
& $pathHelper -Action Install -Directory $unicode
if (-not (Read-UserPath).EndsWith($unicode)) { throw 'Unicode path was lost.' }
& $pathHelper -Action Uninstall -Directory $unicode
if ((Read-UserPath) -cne $before) { throw 'Unicode path was not restored.' }
[Microsoft.Win32.Registry]::CurrentUser.DeleteSubKey('Software\Aego', $false)
Write-Output 'verified unicode done'
$denied = $false
$key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $false)
try {
    try { Write-AegoUserPath $key $dir 'String' } catch {
        if ($_.Exception.GetBaseException() -isnot [System.UnauthorizedAccessException]) { throw }
        $denied = $true
    }
} finally { $key.Dispose() }
if (-not $denied -or (Read-UserPath) -cne $before) { throw 'Read-only PATH write was not refused.' }
Write-Output 'verified denied done'

$foreign = Join-Path $dir '.aego-next'
New-Item -ItemType Directory -Path $foreign -Force | Out-Null
$sentinel = Join-Path $foreign 'README.txt'
Set-Content -LiteralPath $sentinel -Value 'preserve'
Invoke-Setup $Candidate @('/S', "/D=$dir") 5
if ((Get-Content $sentinel) -cne 'preserve') { throw 'Setup damaged an existing directory.' }
Remove-Item -LiteralPath $sentinel
Remove-Item -LiteralPath $foreign
Assert-Empty
Invoke-Setup $Candidate @('/S', "/D=$dir")
if ((Read-UserPath) -cne $before) { throw 'Silent setup modified PATH without consent.' }
Invoke-Setup $Candidate @('/S', '/ADDPATH', "/D=$dir")
if ((Read-UserPath) -cne $before) { throw 'Reinstall changed previous PATH choice.' }
Remove-TestInstall $dir
Assert-Empty
Write-Output 'verified no-path done'
Invoke-Setup $Candidate @('/S', '/ADDPATH', "/D=$dir")
if (-not (Read-UserPath).EndsWith($dir)) { throw 'Explicit PATH opt-in was ignored.' }
Remove-TestInstall $dir
Assert-Empty
if ((Read-UserPath) -cne $before) { throw 'Opt-in round trip changed PATH.' }
Invoke-Setup $File @('/S', "/D=$dir")
$installed = Read-UserPath
if (-not $installed.EndsWith($dir)) { throw 'Expected original 0.15.1 PATH entry.' }
Set-Content -LiteralPath (Join-Path $dir 'user-data.txt') -Value 'preserve'
@{directory=$dir; before=$before; installed=$installed; machine=$machineBefore} | ConvertTo-Json | Set-Content -LiteralPath $state
Assert-Install $dir
Write-Output 'verified path done'
foreach ($view in @('Registry32', 'Registry64')) {
    $root = [Microsoft.Win32.RegistryKey]::OpenBaseKey('CurrentUser', $view)
    $key = $root.OpenSubKey('Environment')
    try {
        $value = $key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        if (-not $value.EndsWith($dir)) { throw "HKCU Path missing in $view" }
    } finally { $key.Dispose(); $root.Dispose() }
}
Write-Output 'verified registry done'
$flags = @('/S', '/UPDATE', '/NORESTART', "/D=$dir")
$cli = Join-Path $dir 'aego.exe'
$editor = Join-Path $dir 'aego-editor.exe'
$oldCLI = (Get-FileHash $cli).Hash
$oldEditor = (Get-FileHash $editor).Hash
$lock = [IO.File]::Open($editor, 'Open', 'Read', 'None')
try { Invoke-Setup $Candidate $flags 2 } finally { $lock.Dispose() }
Write-Output 'verified locked done'
if ((Get-FileHash $cli).Hash -ne $oldCLI -or (Get-FileHash $editor).Hash -ne $oldEditor) { throw 'Cancellation changed the installation.' }
Assert-Install $dir
Write-Output 'verified cancel done'
Invoke-Setup $Interrupted $flags 16
if ((Get-FileHash $cli).Hash -eq $oldCLI -or (Get-FileHash $editor).Hash -ne $oldEditor) { throw 'Interruption missed the replacement boundary.' }
Invoke-Setup $Candidate $flags
if ((Test-Path (Join-Path $dir '.aego-pending')) -or (Get-FileHash $editor).Hash -eq $oldEditor) { throw 'Interrupted update was not recovered.' }
Assert-Install $dir
Write-Output 'verified interrupted done'
Invoke-Setup $File $flags
if ((Get-FileHash $cli).Hash -ne $oldCLI -or (Get-FileHash $editor).Hash -ne $oldEditor) { throw 'Baseline was not recovered.' }
Assert-Install $dir
