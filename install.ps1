# Install thundergopher on Windows. EXPERIMENTAL: nobody has run the app or this
# script on Windows yet. Known gap: the app opens links and HTML with xdg-open,
# which Windows lacks, so the `b` key and link opening do not work there yet.
#
#   irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex
#
# Remove it:
#   $env:THUNDERGOPHER_UNINSTALL = '1'; irm https://raw.githubusercontent.com/edwrdq/thundergopher/main/install.ps1 | iex
#
# It downloads thundergopher-windows-x86_64.zip from the latest GitHub release,
# checks its sha256 (that catches a bad download, not a tampered release),
# unpacks it to %LOCALAPPDATA%\Programs\thundergopher, adds that folder to your
# user PATH and makes a Start menu shortcut. It never touches your config or the
# Windows Credential Manager. No admin rights needed.
# If there is no release, it builds from source when Go and git are installed.
# Everything is inside a function that is called on the last line, so a
# download cut short cannot run half a script.
#   $env:THUNDERGOPHER_RELEASE_URL   override the download folder (for testing)
#   $env:THUNDERGOPHER_REF           tag or branch to build from source

function Install-Thundergopher {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $Base  = if ($env:THUNDERGOPHER_RELEASE_URL) { $env:THUNDERGOPHER_RELEASE_URL } else { 'https://github.com/edwrdq/thundergopher/releases/latest/download' }
    $Asset = 'thundergopher-windows-x86_64.zip'
    $Repo  = 'https://github.com/edwrdq/thundergopher.git'
    $Dir   = Join-Path $env:LOCALAPPDATA 'Programs\thundergopher'
    $Link  = Join-Path $env:APPDATA 'Microsoft\Windows\Start Menu\Programs\thundergopher.lnk'

    function Remove-FromUserPath([string]$p) {
        $cur = [Environment]::GetEnvironmentVariable('Path', 'User')
        if (-not $cur) { return }
        $keep = ($cur -split ';') | Where-Object { $_ -and ($_.TrimEnd('\') -ne $p.TrimEnd('\')) }
        [Environment]::SetEnvironmentVariable('Path', ($keep -join ';'), 'User')
    }

    if ($env:THUNDERGOPHER_UNINSTALL -eq '1') {
        if (Test-Path $Dir) { Remove-Item -Recurse -Force $Dir }
        if (Test-Path $Link) { Remove-Item -Force $Link }
        Remove-FromUserPath $Dir
        Write-Host 'Removed. Your config and saved passwords are untouched.'
        return
    }

    if (-not [Environment]::Is64BitOperatingSystem) { throw 'A 64-bit Windows is needed.' }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('thundergopher-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        $stage = Join-Path $tmp 'stage'
        $fromRelease = $false
        try {
            Write-Host 'Downloading the latest release ...'
            $zip = Join-Path $tmp $Asset
            Invoke-WebRequest -UseBasicParsing -Uri "$Base/$Asset" -OutFile $zip
            Invoke-WebRequest -UseBasicParsing -Uri "$Base/$Asset.sha256" -OutFile "$zip.sha256"
            $want = ((Get-Content "$zip.sha256" -Raw).Trim() -split '\s+')[0]
            $have = (Get-FileHash -Algorithm SHA256 $zip).Hash
            if ($want -ine $have) { throw 'checksum did not match' }
            Expand-Archive -Path $zip -DestinationPath $stage
            foreach ($f in 'thundergopher.exe', 'thundergopher-mcp.exe', 'LICENSE', 'THIRD_PARTY_LICENSES') {
                if (-not (Test-Path (Join-Path $stage $f))) { throw "release archive is missing $f" }
            }
            $fromRelease = $true
        } catch {
            Write-Host "No usable prebuilt release ($($_.Exception.Message))."
        }

        if (-not $fromRelease) {
            if (-not ((Get-Command go -ErrorAction SilentlyContinue) -and (Get-Command git -ErrorAction SilentlyContinue))) {
                throw 'No release to download, and building needs Go and git on your PATH. Install them (https://go.dev/dl, https://git-scm.com) and run this again.'
            }
            $ref = $env:THUNDERGOPHER_REF
            if (-not $ref) {
                $ref = (git ls-remote --tags --refs $Repo 'v*' | ForEach-Object { ($_ -split "`t")[1] -replace '^refs/tags/', '' } |
                    Sort-Object { [version]($_ -replace '^v', '') } | Select-Object -Last 1)
            }
            if (-not $ref) { $ref = 'main' }
            Write-Host "Building thundergopher $ref from source ..."
            $src = Join-Path $tmp 'src'
            git clone --quiet --depth 1 --branch $ref $Repo $src
            New-Item -ItemType Directory -Path $stage | Out-Null
            $env:CGO_ENABLED = '0'
            Push-Location $src
            try {
                # Named packages only: never "go build ./..." (it includes the legacy Wails app).
                go build -tags novulkan -trimpath -ldflags '-H=windowsgui' -o (Join-Path $stage 'thundergopher.exe') ./cmd/thundergopher
                if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
                go build -trimpath -o (Join-Path $stage 'thundergopher-mcp.exe') ./cmd/thundergopher-mcp
                if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
                Copy-Item LICENSE, THIRD_PARTY_LICENSES $stage
            } finally { Pop-Location }
        }

        New-Item -ItemType Directory -Force -Path $Dir | Out-Null
        Copy-Item -Force (Join-Path $stage '*') $Dir

        $cur = [Environment]::GetEnvironmentVariable('Path', 'User')
        if (-not (($cur -split ';') | Where-Object { $_.TrimEnd('\') -eq $Dir.TrimEnd('\') })) {
            [Environment]::SetEnvironmentVariable('Path', ($(if ($cur) { "$cur;$Dir" } else { $Dir })), 'User')
            Write-Host 'Added the install folder to your user PATH (open a new terminal to use it).'
        }

        $sh = New-Object -ComObject WScript.Shell
        $lnk = $sh.CreateShortcut($Link)
        $lnk.TargetPath = Join-Path $Dir 'thundergopher.exe'
        $lnk.WorkingDirectory = $Dir
        $lnk.Save()

        Write-Host ''
        Write-Host "Installed to $Dir"
        Write-Host '  thundergopher.exe       (also in the Start menu)'
        Write-Host '  thundergopher-mcp.exe   (optional MCP server, off until you enable it)'
        Write-Host 'Run: thundergopher   (or thundergopher -demo to try it with fake mail)'
        Write-Host 'This is experimental on Windows: the `b` key and links will not open yet.'
    } finally {
        Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
    }
}

Install-Thundergopher
