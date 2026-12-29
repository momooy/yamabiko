# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# yamabiko as a service of Windows, against the test exit on the same machine:
# installed, driven through its socket and with sc.exe by its user, one made for
# this who is no administrator, started again after a crash and not after it was
# told to stop, brought up to date, and taken away. The adapter and the one
# network it carries are as in e2e-yamabiko.ps1.
# Usage, as an administrator: tools/windows/e2e-service.ps1 DIR  (DIR holds
# yamabiko.exe, wintun.dll and trialexit.exe)
param([Parameter(Mandatory)][string]$Dir)
$ErrorActionPreference = 'Stop'
$B = (Resolve-Path $Dir).Path
$T = Join-Path ([IO.Path]::GetTempPath()) ('ysvc' + (Get-Random)); New-Item -ItemType Directory $T | Out-Null
$pw = 'windows-e2e-not-a-secret'; $Tun = 'yamabiko0'
$programs = "$env:ProgramFiles\yamabiko"; $data = "$env:ProgramData\yamabiko"; $sock = "$data\yamabiko.sock"
function Say($m) { Write-Host ('{0:HH:mm:ss.fff}  {1}' -f (Get-Date), $m) }
function Fail($m) { Write-Host "FAIL: $m"; foreach ($f in "$data\yamabiko.log", "$T\exit.txt") { if (Test-Path $f) { Write-Host "--- $f"; Get-Content $f -Tail 60 | Out-Host } }; sc.exe queryex yamabiko | Out-Host; exit 1 }
function Until($what, $secs, [scriptblock]$ok) { $w = [Diagnostics.Stopwatch]::StartNew(); while ($w.Elapsed.TotalSeconds -lt $secs) { try { if (& $ok) { return $w.ElapsedMilliseconds } } catch { }; Start-Sleep -Milliseconds 50 }; Fail "no $what in $secs s" }
function Ask($method, $path) { $o = curl.exe -s -S --max-time 20 -X $method --unix-socket $sock "http://localhost$path" 2>&1; if ($LASTEXITCODE) { throw "$o" }; if ("$o".StartsWith('{')) { "$o" | ConvertFrom-Json } else { "$o" } }
function State { (Get-Service yamabiko -ErrorAction SilentlyContinue).Status }
function Id { (Get-CimInstance Win32_Service -Filter "Name='yamabiko'").ProcessId }
function By($ip) { (Find-NetRoute -RemoteIPAddress $ip -ErrorAction SilentlyContinue | Select-Object -First 1).InterfaceAlias }
function Page { $p = [Net.WebClient]::new().DownloadData('http://203.0.113.50/'); if ($p.Length -ne 1MB) { Fail "the page is $($p.Length) bytes" } }
# What its user's command says, and its status.
$user = "yb$(Get-Random -Maximum 99999)"; $word = 'Aa1!' + (New-Guid).ToString('N').Substring(0, 10)
net.exe user $user $word /add | Out-Null; if ($LASTEXITCODE) { Fail 'no user is made' }
$as = [pscredential]::new("$env:COMPUTERNAME\$user", (ConvertTo-SecureString $word -AsPlainText -Force))
function AsUser($line) { $o = "$T\user$(Get-Random).txt"; $p = Start-Process $env:ComSpec "/d /v:on /c `"$line & echo exit !errorlevel!`"" -Credential $as -WorkingDirectory $env:SystemRoot -WindowStyle Hidden -PassThru -RedirectStandardOutput $o -RedirectStandardError "$o.err"; if (-not $p.WaitForExit(40000)) { Fail "no end of [$line]" }; "$(Get-Content "$o.err" -Raw)$(Get-Content $o -Raw)" }
# Puts the ways out back that were taken away.
$way = @(); function Network { foreach ($r in $way) { if (-not (Get-NetRoute -DestinationPrefix 0.0.0.0/0 -InterfaceIndex $r.InterfaceIndex -ErrorAction SilentlyContinue)) { New-NetRoute -DestinationPrefix 0.0.0.0/0 -InterfaceIndex $r.InterfaceIndex -NextHop $r.NextHop -RouteMetric $r.RouteMetric -PolicyStore ActiveStore | Out-Null } } }
function Install([string[]]$with) { & "$B\yamabiko.exe" -install -for $user @with; if ($LASTEXITCODE) { Fail "-install ended with $LASTEXITCODE" } }
@"
nodes = ["tsubasa://$pw@127.0.0.1:39793#first", "tsubasa://$pw@127.0.0.1:39792#second"]
active = "first"
tun-addr = "10.89.0.2/24"
tun = "$Tun"
dns = []
[route]
domestic = "none"
direct = ["0.0.0.0/2", "64.0.0.0/2", "128.0.0.0/2", "192.0.0.0/5", "200.0.0.0/7", "202.0.0.0/8", "203.0.0.0/18", "203.0.64.0/19", "203.0.96.0/20", "203.0.112.0/24", "203.0.114.0/23", "203.0.116.0/22", "203.0.120.0/21", "203.0.128.0/17", "203.1.0.0/16", "203.2.0.0/15", "203.4.0.0/14", "203.8.0.0/13", "203.16.0.0/12", "203.32.0.0/11", "203.64.0.0/10", "203.128.0.0/9", "204.0.0.0/6", "208.0.0.0/4"]
ipv6 = "direct"
[names]
enabled = false
"@ | Set-Content -Encoding ascii "$T\y.toml"
$exit = Start-Process "$B\trialexit.exe" -ArgumentList '-listen', '127.0.0.1:39792', '-password', $pw, '-any', '-page', 1048576 -PassThru -WindowStyle Hidden -RedirectStandardOutput "$T\exit.txt" -RedirectStandardError "$T\exit2.txt"
try {
	Install '-config', "$T\y.toml"
	$ms = Until 'answer from the service' 20 { (Ask GET /status).waiting.name -eq 'first' }; Say "installed; it answers $ms ms later, and waits for the first server"
	if (-not (Ask GET /status).service.auto) { Fail 'it does not say that it starts with Windows' }
	Ask POST '/switch?exit=second' | Out-Null; Until 'split tunnel' 30 { (By 203.0.113.5) -eq $Tun } | Out-Null; Page; Say 'a page through the adapter the service made'

	$o = AsUser "curl.exe -s -S --unix-socket `"$sock`" http://localhost/status"; if ($o -notmatch '"active":\s*"second"' -or $o -notmatch 'exit 0') { Fail "its user cannot ask it: $o" }
	$o = AsUser "copy /y nul `"$data\yamabiko.toml`""; if ($o -match 'exit 0') { Fail 'its user can write over its configuration' }
	$o = AsUser "copy /y nul `"$programs\wintun.dll`""; if ($o -match 'exit 0') { Fail 'its user can write over its programs' }
	$o = AsUser 'sc.exe config yamabiko start= disabled'; if ($o -match 'exit 0') { Fail 'its user can change what the service is' }
	$o = AsUser 'sc.exe stop yamabiko'; if ($o -notmatch 'exit 0') { Fail "its user cannot stop it: $o" }; Until 'stop' 20 { (State) -eq 'Stopped' } | Out-Null
	if ((By 203.0.113.5) -eq $Tun -or (Get-NetAdapter -Name $Tun -ErrorAction SilentlyContinue)) { Fail 'the adapter or its route is left after a stop' }
	$o = AsUser 'sc.exe start yamabiko'; if ($o -notmatch 'exit 0') { Fail "its user cannot start it: $o" }; Until 'split tunnel after a start' 30 { (By 203.0.113.5) -eq $Tun } | Out-Null; Say 'its user asks it, stops it and starts it, and can change neither its files nor what it is'

	Ask POST '/service?auto=0' | Out-Null; if ((Get-Service yamabiko).StartType -ne 'Manual') { Fail 'told not to start with Windows, it does' }
	Ask POST '/service?auto=1' | Out-Null; if ((Get-Service yamabiko).StartType -ne 'Automatic') { Fail 'told to start with Windows, it does not' }; Say 'it starts with Windows or not, as it is told'

	$was = Id; Stop-Process -Id $was -Force; $ms = Until 'another process after a crash' 20 { $now = Id; $now -and $now -ne $was }; Until 'split tunnel after a crash' 40 { (By 203.0.113.5) -eq $Tun } | Out-Null; Page; Say "killed: another runs $ms ms later, and the page comes through it"
	# The system starts it before there is a network.
	$way = @(Get-NetRoute -DestinationPrefix 0.0.0.0/0 | Where-Object InterfaceAlias -ne $Tun); $way | Remove-NetRoute -Confirm:$false
	$lines = @(Get-Content "$data\yamabiko.log").Count; $was = Id; Stop-Process -Id $was -Force; Until 'another process without a network' 20 { $now = Id; $now -and $now -ne $was } | Out-Null; Start-Sleep 4
	if (-not (Get-Content "$data\yamabiko.log" | Select-Object -Skip $lines | Select-String 'waiting for the network')) { Fail 'without a network it does not say that it waits for one' }
	Network; $ms = Until 'split tunnel once there is a network' 30 { (By 203.0.113.5) -eq $Tun }; Page; Say "started before there was a network, it is up $ms ms after one came"
	Ask POST /quit | Out-Null; Until 'stop' 20 { (State) -eq 'Stopped' } | Out-Null; Start-Sleep 8; if ((State) -ne 'Stopped') { Fail 'told to quit, it was started again' }; Say 'told to quit, it stays stopped'

	Install; Until 'split tunnel after an update' 30 { (By 203.0.113.5) -eq $Tun } | Out-Null; if ((Ask GET /status).active -ne 'second') { Fail 'an update lost its configuration' }; Say 'installed over itself, with the configuration it had'
	& "$B\yamabiko.exe" -uninstall; if ($LASTEXITCODE) { Fail "-uninstall ended with $LASTEXITCODE" }
	Until 'end of the service' 20 { -not (Get-Service yamabiko -ErrorAction SilentlyContinue) } | Out-Null
	if (Test-Path $programs) { Fail "$programs is left" }; if (-not (Test-Path "$data\yamabiko.toml")) { Fail 'its configuration went with it' }
	if ((By 203.0.113.5) -eq $Tun -or (Get-NetAdapter -Name $Tun -ErrorAction SilentlyContinue)) { Fail 'the adapter or its route is left' }; Say 'taken away: no service, no programs, no adapter and no route'
	Get-Content "$data\yamabiko.log" -TotalCount 30; Write-Host 'PASS'
} finally { if (-not $exit.HasExited) { $exit.Kill() }; Network; net.exe user $user /delete | Out-Null }
