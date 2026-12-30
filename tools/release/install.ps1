# Installs or updates Aego on Windows with a checksum-verified silent installer; defaults to latest, while AEGO_CHANNEL selects nightly or a v-prefixed version.
$ErrorActionPreference = "Stop"
$api = if ($env:AEGO_API) { $env:AEGO_API } else { "https://git.akarpov.ru/api/v1/repos/sanspie/aego" }
$which = switch ($env:AEGO_CHANNEL) {
    "nightly" { "tags/nightly" }
    { $_ -like "v*" } { "tags/$($env:AEGO_CHANNEL)" }
    default { "latest" }
}
$source = 'https://aego.akarpov.ru/install.html#from-source'
try {
    $release = Invoke-RestMethod "$api/releases/$which"
    if (-not $release) { throw 'Empty response' }
} catch {
    throw "Could not load release $which. $($_.Exception.Message) Check your connection and release tag, then retry. Build from source: $source"
}
$setup = $release.assets | Where-Object { $_.name -like "*-windows-amd64-setup.zip" } | Select-Object -First 1
if (-not $setup) { throw "release $which has no Windows installer" }
$sums = $release.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" } | Select-Object -First 1
if (-not $sums) { throw "release $which has no SHA256SUMS.txt" }
$dir = Join-Path $env:TEMP ("aego-setup-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $dir | Out-Null
try {
    $zip = Join-Path $dir 'setup.zip'
    $line = ((Invoke-WebRequest ($sums.browser_download_url + "?t=" + [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()) -UseBasicParsing).Content -split "`n") | Where-Object { $_ -match [regex]::Escape($setup.name) + '\s*$' } | Select-Object -First 1
    if (-not $line) { throw "SHA256SUMS.txt does not list $($setup.name)" }
    $want = ($line -split '\s+')[0]
    Write-Host "Downloading $($setup.name)"
    Invoke-WebRequest ($setup.browser_download_url + "?v=" + $want) -OutFile $zip -UseBasicParsing
    $got = (Get-FileHash $zip -Algorithm SHA256).Hash
    if ($want -ne $got) { throw "checksum mismatch, refusing to install" }
    Expand-Archive $zip -DestinationPath $dir
    $installers = @(Get-ChildItem -LiteralPath $dir -File -Filter '*-setup.exe')
    if ($installers.Count -ne 1) { throw 'Expected one Aego installer in the archive' }
    $exe = $installers[0]
    Write-Host "Installing"
    $process = Start-Process $exe.FullName -ArgumentList "/S" -Wait -PassThru
    if ($null -eq $process) { throw "The installer did not return a process status" }
    if ($process.ExitCode -ne 0) { throw "The installer failed with exit code $($process.ExitCode)" }
} finally {
    Remove-Item -LiteralPath $dir -Recurse -Force
}
Write-Host "Aego is installed. Open it from the Start menu."
