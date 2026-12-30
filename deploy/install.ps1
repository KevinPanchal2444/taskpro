# Installs Taskpro on this Windows computer with Docker Desktop, or updates the installation that is there. It is for
# trying it out or for a very small team; for everything else use Linux and install.sh. Lies beside taskpro.tar:
#
#   powershell -ExecutionPolicy Bypass -File install.ps1                              asks for the address
#   powershell -ExecutionPolicy Bypass -File install.ps1 https://tasks.example.com
#
# Everything goes into the folder "taskpro" beside this file. Running it again never loses anything.
param([string]$Address)
$ErrorActionPreference = 'Continue' # with "Stop" every line that Docker writes to its second output would end this

$image = 'registry.example/taskpro:1'
$project = if ($env:COMPOSE_PROJECT_NAME) { $env:COMPOSE_PROJECT_NAME } else { 'taskpro' } # compose.yaml has this name too

function Stop-Here([string]$Why) { Write-Host "`nSTOPPED: $Why" -ForegroundColor Red; exit 1 }
function Test-Older([string]$One, [string]$Other) { [version]($One -replace '^v' -replace '[-+].*') -lt [version]$Other }

$folder = Join-Path $PSScriptRoot 'taskpro'
if (Test-Path "$PSScriptRoot\taskpro.env") { $folder = $PSScriptRoot } # it was put into the installation itself

# 1. What must be there
if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
  Stop-Here 'Docker Desktop is not installed. How to get it: https://docs.docker.com/desktop/setup/install/windows-install/ Then run this again.'
}
$docker = docker version --format '{{.Server.Version}} {{.Server.Os}}' 2>$null
if ($LASTEXITCODE) { Stop-Here 'Docker does not run. Start Docker Desktop, wait until it says that it is running, then run this again.' }
$number, $system = $docker -split ' '
if ($system -ne 'linux') { Stop-Here 'Docker Desktop is set to Windows containers. Right-click its symbol beside the clock, choose "Switch to Linux containers", then run this again.' }
$compose = docker compose version --short 2>$null
if ($LASTEXITCODE -or (Test-Older $number '27.0') -or (Test-Older $compose '2.23.1')) { Stop-Here "Docker $number with Compose $compose is too old. Update Docker Desktop, then run this again." }

if (Test-Path "$PSScriptRoot\taskpro.tar") {
  Write-Host 'Loading the program ...'
  docker load -q -i "$PSScriptRoot\taskpro.tar" | Out-Null
  if ($LASTEXITCODE) { Stop-Here 'taskpro.tar cannot be loaded. Is the file complete?' }
} else {
  docker image inspect $image 2>$null | Out-Null
  if ($LASTEXITCODE) { Stop-Here "taskpro.tar is missing. It must lie beside this file, in $PSScriptRoot" }
}
$version = docker run --rm $image version
if ($LASTEXITCODE) { Stop-Here 'The program does not run here. The reason stands above.' }

# 2. A new installation: its settings
if (-not (Test-Path "$folder\compose.yaml")) {
  docker volume inspect "${project}_db" 2>$null | Out-Null
  if (-not $LASTEXITCODE) {
    $old = docker ps -a --filter "label=com.docker.compose.project=$project" --format '{{.Label \"com.docker.compose.project.working_dir\"}}' | Select-Object -First 1
    Stop-Here "Taskpro is installed on this computer already$(if ($old) { ", in $old" }). New settings would lock it out of its own data.`nTo update it, put install.ps1 and taskpro.tar into its folder and run this there."
  }
  if (-not $PSBoundParameters.ContainsKey('Address')) {
    Write-Host "`nUnder which address will people open Taskpro? For example tasks.example.com"
    Write-Host 'The name must lead to this computer already. Only to try it on this computer, press Enter.'
    $Address = Read-Host 'Address'
  }
  $Address = $Address.Trim()
  if ($Address -in '', 'localhost') { $Address = 'http://localhost' } elseif ($Address -notmatch '://') { $Address = "https://$Address" }
  foreach ($port in $(if ($Address -eq 'http://localhost') { 80 } else { 80, 443 })) {
    docker run --rm -p "${port}:9" --entrypoint true $image
    if ($LASTEXITCODE) { Stop-Here "Port $port is not free. Another program uses it, such as IIS or Skype. This shows which one:`n  Get-Process -Id (Get-NetTCPConnection -LocalPort $port -State Listen).OwningProcess" }
  }
  $isNew = -not (Test-Path $folder)
  New-Item -ItemType Directory -Force "$folder\backups" | Out-Null
  if ($isNew) { # It will hold the secrets: only for this person, the system and administrators
    $me = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    icacls $folder /inheritance:r /grant "*${me}:(OI)(CI)F" '*S-1-5-18:(OI)(CI)F' '*S-1-5-32-544:(OI)(CI)F' /q | Out-Null
    if ($LASTEXITCODE) { Stop-Here "The folder $folder could not be closed to others." }
  }
  docker run --rm --user 0 -v "${folder}:/out" $image init --url $Address | Out-Null
  if ($LASTEXITCODE) { Stop-Here 'The settings were not written, and nothing was started.' }
}

# 3. Start. If the database must change, migrate makes a backup first, and an old server goes on until it has ended.
Set-Location $folder
Write-Host "Starting Taskpro $version. The first time this loads the database and takes a minute or two ..."
docker compose run --rm -T migrate
if ($LASTEXITCODE) { Stop-Here 'The database could not be brought up to date. What was running goes on. The reason stands above.' }
docker compose up -d
if ($LASTEXITCODE) { Stop-Here 'It does not start. The reason stands above.' }
$tries = 0
do {
  if ($tries++ -ge 60) { Stop-Here "The server does not answer. In $folder this shows why: docker compose logs server" }
  if ($tries -gt 1) { Start-Sleep 2 }
  docker compose exec -T server taskpro health 2>$null | Out-Null
} while ($LASTEXITCODE)

# 4. What to do now
$Address = (Select-String -Path taskpro.env -Pattern '^TASKPRO_URL=(.*)$').Matches[0].Groups[1].Value
Write-Host "`nTaskpro $version runs. Its folder is $folder"
if ($Address -ne 'http://localhost') { docker compose exec -T server taskpro doctor --only address }
Write-Host 'It runs only while Docker Desktop runs. In its settings, switch on "Start Docker Desktop when you sign in".'
$link = docker compose exec -T server taskpro admin setup-link 2>$null
if (-not $LASTEXITCODE) {
  Write-Host "`nOpen this address in the browser and make your account. Give it to nobody:`n`n  $link`n"
  Write-Host "Then copy TASKPRO_SECRET_KEY from $folder\taskpro.env`ninto a second place, such as a password manager. It is not in the backups."
} else {
  Write-Host "`nOpen it in the browser: $Address"
}
exit 0
