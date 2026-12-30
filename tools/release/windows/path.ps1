param(
    [string]$Action = '',
    [string]$Directory = ''
)

$ErrorActionPreference = 'Stop'

function Get-AegoPathIdentity([string]$Segment) {
    $path = [Environment]::ExpandEnvironmentVariables($Segment.Trim().Trim('"')).Replace('/', '\')
    if ($path -match '^[A-Za-z]:\\' -and [IO.Path]::DirectorySeparatorChar -eq '\') {
        try { $path = [IO.Path]::GetFullPath($path) } catch { return $path }
    }
    return $path.TrimEnd('\')
}

# Keep empty PATH segments and their order: they are part of the user's value.
function Plan-AegoPathInstall([AllowNull()][string]$Current, [string]$InstallDir) {
    if ($InstallDir.Contains(';')) { throw 'A PATH segment cannot contain a semicolon.' }
    $identity = Get-AegoPathIdentity $InstallDir
    if (-not $identity) { throw 'Empty installation directory.' }
    if ($null -ne $Current) {
        foreach ($part in $Current.Split([char]';')) {
            if ((Get-AegoPathIdentity $part) -ieq $identity) {
                return [pscustomobject]@{ Changed = $false; Value = $Current }
            }
        }
    }
    $value = if ([string]::IsNullOrEmpty($Current)) { $InstallDir } else { $Current + ';' + $InstallDir }
    if ($value.Length -ge 32767 -or [Environment]::ExpandEnvironmentVariables($value).Length -ge 32767) { throw 'The expanded user PATH would exceed the Windows limit.' }
    return [pscustomobject]@{ Changed = $true; Value = $value }
}

function Plan-AegoPathRemove(
    [AllowNull()][string]$Current, [string]$InstallDir, [string]$Before,
    [bool]$BeforePresent, [string]$Installed
) {
    if ($null -eq $Current) {
        return [pscustomobject]@{ Changed = $false; Present = $false; RestoreOriginal = $false; Value = '' }
    }
    if ($Current -ceq $Installed) {
        return [pscustomobject]@{ Changed = $true; Present = $BeforePresent; RestoreOriginal = $true; Value = $Before }
    }
    $parts = $Current.Split([char]';')
    $identity = Get-AegoPathIdentity $InstallDir
    $indexes = [System.Collections.Generic.List[int]]::new()
    for ($i = 0; $i -lt $parts.Length; $i++) {
        if ((Get-AegoPathIdentity $parts[$i]) -ieq $identity) { $indexes.Add($i) }
    }
    if ($indexes.Count -eq 0 -or ($indexes.Count -eq 1 -and $parts[$indexes[0]] -cne $InstallDir)) {
        return [pscustomobject]@{ Changed = $false; Present = $true; RestoreOriginal = $false; Value = $Current }
    }
    if ($indexes.Count -ne 1) {
        throw 'PATH contains multiple matching Aego entries; refusing to remove an ambiguous user entry.'
    }
    $remaining = [System.Collections.Generic.List[string]]::new()
    for ($i = 0; $i -lt $parts.Length; $i++) {
        if ($i -ne $indexes[0]) { $remaining.Add($parts[$i]) }
    }
    $value = [string]::Join(';', $remaining)
    $present = $remaining.Count -gt 0 -or $BeforePresent
    return [pscustomobject]@{ Changed = $true; Present = $present; RestoreOriginal = $false; Value = $value }
}

function Write-AegoUserPath($Key, [string]$Value, [Microsoft.Win32.RegistryValueKind]$Kind) {
    $Key.SetValue('Path', $Value, $Kind)
}

function Invoke-AegoPath([string]$Operation, [string]$InstallDir) {
    if ($Operation -notin @('Install', 'Uninstall') -or [string]::IsNullOrEmpty($InstallDir)) {
        throw 'Expected Install or Uninstall and a nonempty installation directory.'
    }
    $envKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment', $true)
    if ($null -eq $envKey) { throw 'Cannot open the user environment registry key.' }
    $appKey = $null
    try {
        $present = @($envKey.GetValueNames()) -icontains 'Path'
        $current = if ($present) { [string]$envKey.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames) } else { $null }
        $kind = if ($present) { $envKey.GetValueKind('Path') } else { [Microsoft.Win32.RegistryValueKind]::ExpandString }
        if ($kind -notin @([Microsoft.Win32.RegistryValueKind]::String, [Microsoft.Win32.RegistryValueKind]::ExpandString)) {
            throw 'User PATH is not a string. No changes made.'
        }
        if ($Operation -eq 'Install') {
            $appKey = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Software\Aego', $true)
            if ($null -eq $appKey) { throw 'Cannot open the Aego registry key.' }
            $owned = [string]$appKey.GetValue('ManagedPath', '')
            if ($owned -and $owned -ine $InstallDir) {
                throw 'Another Aego installation owns a different PATH entry; uninstall it first.'
            }
            $plan = Plan-AegoPathInstall $current $InstallDir
            if ($plan.Changed) {
                # Record ownership before writing PATH. If writing fails, removal finds no matching entry and leaves the user's PATH alone.
                $appKey.SetValue('PathBefore', [string]$current, [Microsoft.Win32.RegistryValueKind]::String)
                $appKey.SetValue('PathBeforePresent', [int]$present, [Microsoft.Win32.RegistryValueKind]::DWord)
                $appKey.SetValue('PathBeforeKind', [int]$kind, [Microsoft.Win32.RegistryValueKind]::DWord)
                $appKey.SetValue('PathInstalled', $plan.Value, [Microsoft.Win32.RegistryValueKind]::String)
                $appKey.SetValue('ManagedPath', $InstallDir, [Microsoft.Win32.RegistryValueKind]::String)
                try {
                    Write-AegoUserPath $envKey $plan.Value $kind
                } catch {
                    foreach ($name in @('ManagedPath', 'PathBefore', 'PathBeforePresent', 'PathBeforeKind', 'PathInstalled')) {
                        $appKey.DeleteValue($name, $false)
                    }
                    throw
                }
            }
        } else {
            $appKey = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Software\Aego', $true)
            if ($null -eq $appKey) { return }
            $owned = [string]$appKey.GetValue('ManagedPath', '')
            if (-not $owned -or $owned -ine $InstallDir) { return }
            $before = [string]$appKey.GetValue('PathBefore', '')
            $beforePresent = [bool]$appKey.GetValue('PathBeforePresent', 0)
            $beforeKind = [Microsoft.Win32.RegistryValueKind][int]$appKey.GetValue('PathBeforeKind', [int][Microsoft.Win32.RegistryValueKind]::ExpandString)
            $installed = [string]$appKey.GetValue('PathInstalled', '')
            $plan = Plan-AegoPathRemove $current $InstallDir $before $beforePresent $installed
            if ($plan.Changed) {
                if (-not $plan.Present) {
                    $envKey.DeleteValue('Path', $false)
                } else {
                    $outKind = if ($plan.RestoreOriginal) { $beforeKind } else { $kind }
                    Write-AegoUserPath $envKey $plan.Value $outKind
                }
            }
            foreach ($name in @('ManagedPath', 'PathBefore', 'PathBeforePresent', 'PathBeforeKind', 'PathInstalled')) {
                $appKey.DeleteValue($name, $false)
            }
        }
    } finally {
        if ($null -ne $appKey) { $appKey.Dispose() }
        $envKey.Dispose()
    }
    if (-not $plan.Changed) { return }
    try {
        if (-not ('AegoEnvironmentChange' -as [type])) {
            Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class AegoEnvironmentChange {
    [DllImport("user32.dll", CharSet = CharSet.Auto, SetLastError = true)]
    public static extern IntPtr SendMessageTimeout(IntPtr hWnd, uint msg, UIntPtr wParam, string lParam, uint flags, uint timeout, out UIntPtr result);
}
'@
        }
        $result = [UIntPtr]::Zero
        [AegoEnvironmentChange]::SendMessageTimeout([IntPtr]0xffff, 0x001A, [UIntPtr]::Zero, 'Environment', 2, 500, [ref]$result) | Out-Null
    } catch {
        Write-Warning 'PATH saved. Sign out and back in to refresh other applications.'
    }
}

if ($MyInvocation.InvocationName -ne '.') {
    Invoke-AegoPath $Action $Directory
}
