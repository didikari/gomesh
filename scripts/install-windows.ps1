# GoMesh Agent Windows Installer & Interactive Session Registrar
# Run in Administrator PowerShell:
#   powershell -ExecutionPolicy Bypass -File install-windows.ps1 -ServerUrl "wss://<server-host>/ws/agent" -Token "<token>"

param (
    [string]$ServerUrl = "ws://localhost:8080/ws/agent",
    [string]$Endpoints = "",
    [string]$Token = "default-token",
    [string]$Group = "Default",
    [string]$InstallDir = "C:\ProgramData\GoMesh",
    [switch]$Uninstall
)

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

$TaskName = "GoMeshAgent"
$ServiceName = "GoMeshAgent"
$BinaryName = "gomesh-agent.exe"

# Verify Administrator Privileges
$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Error "[!] Error: Administrator privileges required. Please right-click PowerShell and choose 'Run as Administrator'."
    exit 1
}

function Stop-ExistingAgent {
    # Stop & remove any legacy Windows Service (Session 0 blocks screen capture/input)
    sc.exe stop $ServiceName 2>$null | Out-Null
    sc.exe delete $ServiceName 2>$null | Out-Null

    # Stop any running gomesh-agent processes so the executable can be replaced cleanly
    Get-Process -Name "gomesh-agent" -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep -Seconds 1
}

if ($Uninstall) {
    Write-Host "[*] Stopping and removing GoMesh Agent..."
    Stop-ExistingAgent
    schtasks.exe /delete /tn $TaskName /f 2>$null | Out-Null
    Remove-ItemProperty -Path "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run" -Name $TaskName -ErrorAction SilentlyContinue
    Remove-ItemProperty -Path "HKCU:\Software\Microsoft\Windows\CurrentVersion\Run" -Name $TaskName -ErrorAction SilentlyContinue
    Write-Host "[+] GoMesh Agent uninstalled successfully."
    exit 0
}

Write-Host "=================================================" -ForegroundColor Cyan
Write-Host "   GoMesh Windows Agent Installer (Session 1)    " -ForegroundColor Cyan
Write-Host "=================================================" -ForegroundColor Cyan
Write-Host "Target Server : $ServerUrl"
if ($Endpoints -ne "") {
    Write-Host "Endpoints     : $Endpoints"
}
Write-Host "Install Dir   : $InstallDir"
Write-Host "================================================="

# Create directory
if (-not (Test-Path $InstallDir)) {
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
}

$AgentPath = Join-Path $InstallDir $BinaryName

# Derive HTTP URL for download
$HttpBase = $ServerUrl -replace "^ws://", "http://" -replace "^wss://", "https://" -replace "/ws/agent$", ""
$EscapedToken = [uri]::EscapeDataString($Token)
$EscapedGroup = [uri]::EscapeDataString($Group)
$DownloadUrl = "$HttpBase/bin/$BinaryName?token=$EscapedToken&group=$EscapedGroup"
if ($Endpoints -ne "") {
    $DownloadUrl += "&endpoints=$([uri]::EscapeDataString($Endpoints))"
} else {
    $DownloadUrl += "&server=$([uri]::EscapeDataString($ServerUrl))"
}

Stop-ExistingAgent

Write-Host "[*] Downloading agent binary from $DownloadUrl..."
try {
    Invoke-WebRequest -Uri $DownloadUrl -OutFile $AgentPath -UseBasicParsing -ErrorAction Stop
    Write-Host "[+] Download completed successfully." -ForegroundColor Green
} catch {
    Write-Warning "[!] Could not download from server ($DownloadUrl). Checking local directory..."
    if (Test-Path ".\bin\$BinaryName") {
        Copy-Item ".\bin\$BinaryName" $AgentPath -Force
        Write-Host "[+] Copied binary from local .\bin\$BinaryName" -ForegroundColor Green
    } elseif (Test-Path ".\$BinaryName") {
        Copy-Item ".\$BinaryName" $AgentPath -Force
        Write-Host "[+] Copied binary from local .\$BinaryName" -ForegroundColor Green
    } else {
        Write-Error "[!] Agent binary not found and download failed: $_"
        exit 1
    }
}

# Remove Mark-of-the-Web (Zone.Identifier) so Windows SmartScreen doesn't block background launch
Unblock-File -Path $AgentPath -ErrorAction SilentlyContinue

# Build arguments list for interactive background execution (Session 1)
$argList = @("-config", $InstallDir)
$taskArgs = "`"$AgentPath`" -config `"$InstallDir`""
if ($ServerUrl -ne "") {
    $argList += @("-server", $ServerUrl)
    $taskArgs += " -server `"$ServerUrl`""
}
if ($Endpoints -ne "") {
    $argList += @("-endpoints", $Endpoints)
    $taskArgs += " -endpoints `"$Endpoints`""
}
if ($Token -ne "") {
    $argList += @("-token", $Token)
    $taskArgs += " -token `"$Token`""
}
if ($Group -ne "") {
    $argList += @("-group", $Group)
    $taskArgs += " -group `"$Group`""
}

# Register interactive logon Scheduled Task (runs in user Session 1 so Desktop Capture & Input work on Windows 11!)
Write-Host "[*] Registering interactive Scheduled Task ($TaskName)..."
schtasks.exe /create /tn $TaskName /tr $taskArgs /sc onlogon /rl highest /f 2>$null | Out-Null
if ($LASTEXITCODE -ne 0) {
    schtasks.exe /create /tn $TaskName /tr $taskArgs /sc onlogon /rl limited /f 2>$null | Out-Null
}

# Also register HKLM Run key as resilient startup fallback across user sessions
Set-ItemProperty -Path "HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Run" -Name $TaskName -Value $taskArgs -ErrorAction SilentlyContinue

# Launch immediately in the current interactive session
Write-Host "[*] Starting GoMesh Agent in interactive background..."
Start-Process -FilePath $AgentPath -ArgumentList $argList -WorkingDirectory $InstallDir -WindowStyle Hidden

Write-Host ""
Write-Host "[+] GoMesh Agent is now installed and running in interactive background!" -ForegroundColor Green
Write-Host "    Install Path : $AgentPath"
Write-Host "    Auto-Start   : Scheduled Task '$TaskName' (OnLogon) + HKLM Run"
Write-Host "    Check Status : Get-Process gomesh-agent"
