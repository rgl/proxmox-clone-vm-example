#ps1_sysnative
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
trap {
    Write-Host "ERROR: $_"
    ($_.ScriptStackTrace -split '\r?\n') -replace '^(.*)$','ERROR: $1' | Write-Host
    ($_.Exception.ToString() -split '\r?\n') -replace '^(.*)$','ERROR EXCEPTION: $1' | Write-Host
    Exit 1
}

Start-Transcript -Append "C:\cloudbase-init-provision.ps1.log"

function Write-Title($title) {
    Write-Output "`n#`n# $title`n#"
}

Write-Title "Waiting for network connectivity"
while ($true) {
    $resolve = Resolve-DnsName -Name community.chocolatey.org -ErrorAction SilentlyContinue
    if ($resolve) {
        break
    }
    Start-Sleep -Seconds 5
}

# install chocolatey.
# see https://community.chocolatey.org/packages/chocolatey
# renovate: datasource=nuget:chocolatey depName=chocolatey
Write-Title "Install Chocolatey"
$chocolateyVersion = '2.7.1'
$env:chocolateyVersion = $chocolateyVersion
Invoke-Expression (New-Object System.Net.WebClient).DownloadString('https://community.chocolatey.org/install.ps1')

# see https://community.chocolatey.org/packages/procmon
Write-Title "Install ProcMon (Process Monitor)"
choco install -y procmon --ignore-checksum

# see https://community.chocolatey.org/packages/procexp
Write-Title "Install ProcExp (Process Explorer)"
choco install -y procexp --ignore-checksum

# see https://community.chocolatey.org/packages/nssm
Write-Title "Install NSSM"
choco install -y nssm

# see https://community.chocolatey.org/packages/carbon
Write-Title "Install Carbon"
choco install -y carbon
