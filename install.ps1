# Installs codeagent-router from a GitHub release on Windows.
#   $env:INSTALL_DIR  where to put the program (default %LOCALAPPDATA%\Programs\codeagent)
#   $env:VERSION      a release such as 0.1.0 (default: the latest)
$ErrorActionPreference = 'Stop'

$repo = 'sametbrr/codeagent-router'
$name = 'codeagent-router'
$dir = if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\codeagent' }
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64') { 'arm64' } else { 'amd64' }
$file = "$name-windows-$arch.exe"
$base = if ($env:VERSION) { "https://github.com/$repo/releases/download/v$($env:VERSION.TrimStart('v'))" } else { "https://github.com/$repo/releases/latest/download" }

$tmp = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
    Invoke-WebRequest -UseBasicParsing "$base/$file" -OutFile (Join-Path $tmp $file)
    Invoke-WebRequest -UseBasicParsing "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt')

    $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { ($_ -split '\s+')[1] -eq $file }
    $want = if ($line) { ($line -split '\s+')[0] } else { '' }
    $got = (Get-FileHash -Algorithm SHA256 (Join-Path $tmp $file)).Hash.ToLower()
    if (-not $want -or $want -ne $got) {
        throw "${name}: the download does not match its checksum; nothing was installed"
    }

    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    Copy-Item -Force (Join-Path $tmp $file) (Join-Path $dir "$name.exe")

} finally {
    Remove-Item -Recurse -Force $tmp
}

Write-Host "Installed $(& (Join-Path $dir "$name.exe") --version) in $dir"
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if (($userPath -split ';') -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$dir", 'User')
    Write-Host "Added $dir to your PATH. Open a new terminal to run $name by name."
}
