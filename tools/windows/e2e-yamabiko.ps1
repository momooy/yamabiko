# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# yamabiko's adapter mode on Windows, as an administrator, against the test
# exit on the same machine. As tools/macos/e2e-yamabiko.sh: one documentation
# network goes into the tunnel and every other address is kept off it. Of two
# servers the first answers nothing. Checks that the control plane is there
# while it is waited for and moves to the second, that the adapter comes up and
# has the tunnel's network and no other, that a UDP packet and a page go
# through it and the panel is told whose the packet was (GET /flows), that
# settings are in effect as they are saved, on what is open, that it
# stops, also while it waits, with the routes and the adapter gone, and that
# the run after one that was killed takes out what that left, and that a site
# opens at once by a name that nobody has asked for.
# Usage: tools/windows/e2e-yamabiko.ps1 DIR  (DIR holds yamabiko.exe,
# wintun.dll and trialexit.exe)
param([Parameter(Mandatory)][string]$Dir, [string]$Tun = 'yamabiko0')
$ErrorActionPreference = 'Stop'
$B = (Resolve-Path $Dir).Path
$T = Join-Path ([IO.Path]::GetTempPath()) ('ye2e' + (Get-Random)); New-Item -ItemType Directory $T | Out-Null
$pw = 'windows-e2e-not-a-secret'
$C = 'http://127.0.0.1:39301'
function Say($m) { Write-Host ('{0:HH:mm:ss.fff}  {1}' -f (Get-Date), $m) }
function Fail($m) { Write-Host "FAIL: $m"; foreach ($f in 'y.log', 'y.log.old', 'err.txt', 'exit.txt') { if (Test-Path "$T\$f") { Write-Host "--- $f"; Get-Content "$T\$f" -Tail 40 | Out-Host } }; exit 1 }
function Until($what, $secs, [scriptblock]$ok) { $w = [Diagnostics.Stopwatch]::StartNew(); while ($w.Elapsed.TotalSeconds -lt $secs) { try { if (& $ok) { return $w.ElapsedMilliseconds } } catch { }; Start-Sleep -Milliseconds 20 }; Fail "no $what in $secs s" }
function Status { Invoke-RestMethod "$C/status" -TimeoutSec 3 }
function Told($path) { $o = curl.exe -s -S --max-time 20 -X POST --unix-socket "$T\y.sock" "http://localhost$path" 2>&1; if ($LASTEXITCODE) { throw "$o" }; "$o" } # at the address it only tells
function Save($toml) { Set-Content -Encoding ascii "$T\new.toml" $toml; $o = curl.exe -s -S --max-time 60 --data-binary "@$T\new.toml" --unix-socket "$T\y.sock" 'http://localhost/config' 2>&1; if ($LASTEXITCODE -or "$o" -notmatch ': in effect') { Fail "saved, it says: $o" }; (Status).settings }
function By($ip) { (Find-NetRoute -RemoteIPAddress $ip -ErrorAction SilentlyContinue | Select-Object -First 1).InterfaceAlias }
$kept = '0.0.0.0/2', '64.0.0.0/2', '128.0.0.0/2', '192.0.0.0/5', '200.0.0.0/7', '202.0.0.0/8', '203.0.0.0/18', '203.0.64.0/19', '203.0.96.0/20', '203.0.112.0/24', '203.0.114.0/23', '203.0.116.0/22', '203.0.120.0/21', '203.0.128.0/17', '203.1.0.0/16', '203.2.0.0/15', '203.4.0.0/14', '203.8.0.0/13', '203.16.0.0/12', '203.32.0.0/11', '203.64.0.0/10', '203.128.0.0/9', '204.0.0.0/6', '208.0.0.0/4'
function Routes { @(Get-NetRoute -AddressFamily IPv4 | Where-Object { $kept -contains $_.DestinationPrefix }).Count }
@"
nodes = ["tsubasa://$pw@127.0.0.1:39793#first", "tsubasa://$pw@127.0.0.1:39792#second"]
active = "first"
tun-addr = "10.89.0.2/24"
tun = "$Tun"
dns = []
control = "127.0.0.1:39301"
[route]
domestic = "none"
direct = [$(($kept | ForEach-Object { "`"$_`"" }) -join ', ')]
ipv6 = "direct"
[names]
enabled = false
"@ | Set-Content -Encoding ascii "$T\y.toml"
Copy-Item "$T\y.toml" "$T\first.toml"
$exit = Start-Process "$B\trialexit.exe" -ArgumentList '-listen', '127.0.0.1:39792', '-password', $pw, '-any', '-page', 20971520 -PassThru -WindowStyle Hidden -RedirectStandardOutput "$T\exit.txt" -RedirectStandardError "$T\exit2.txt"
$script:y = $null
function Up { $script:y = Start-Process "$B\yamabiko.exe" -ArgumentList '-config', "$T\y.toml", '-log', "$T\y.log" -PassThru -WindowStyle Hidden -RedirectStandardError "$T\err.txt" -RedirectStandardOutput "$T\out.txt" }
try {
	Up
	$ms = Until 'control plane' 20 { (Status) -ne $null }
	$s = Status; Say "the control plane answers after $ms ms; waiting for $($s.waiting.name)"
	try { Invoke-RestMethod -Method Post "$C/quit" -TimeoutSec 5 | Out-Null; Fail 'anybody can stop it at the address' } catch { if ([int]$_.Exception.Response.StatusCode -ne 403) { Fail "asked to stop at the address it says: $_" } }
	if ($s.waiting.name -ne 'first') { Fail "it waits for '$($s.waiting.name)', not 'first': $($s | ConvertTo-Json -Depth 6 -Compress)" }
	if ((By 203.0.113.5) -eq $Tun) { Fail 'the tunnel has its network before any server answered' }
	Until 'word that the first server is silent' 30 { (Status).waiting.problem } | Out-Null; Say "it says: $((Status).waiting.problem)"
	$w = [Diagnostics.Stopwatch]::StartNew(); $s = Told '/switch?exit=second' | ConvertFrom-Json; Say "moved to $($s.active) in $($w.ElapsedMilliseconds) ms"
	if ($s.active -ne 'second' -or $s.waiting) { Fail "after the switch: $($s | ConvertTo-Json -Depth 6 -Compress)" }
	$ms = Until 'split tunnel' 30 { (By 203.0.113.5) -eq $Tun }; Say "the tunnel has its network after $ms ms"
	if ((By 1.1.1.1) -eq $Tun) { Fail 'an address kept off the tunnel goes into it' }
	if ((Routes) -ne $kept.Count) { Fail "$(Routes) of $($kept.Count) networks kept off the tunnel have a route" }
	$u = [Net.Sockets.UdpClient]::new(); $u.Client.ReceiveTimeout = 3000; $u.Connect('203.0.113.50', 7); $m = [Text.Encoding]::ASCII.GetBytes('through the adapter and back')
	for ($i = 0; $i -lt 5; $i++) { [void]$u.Send($m, $m.Length); try { $from = $null; $back = [Text.Encoding]::ASCII.GetString($u.Receive([ref]$from)); break } catch { $back = '' } }
	if ($back -ne 'through the adapter and back') { Fail "a UDP packet came back as [$back]" }; Say 'a UDP packet went through the adapter and came back'
	$f = @((Invoke-RestMethod "$C/flows" -TimeoutSec 5).flows | Where-Object { $_.addr -eq '203.0.113.50:7' })
	if ($f.Count -ne 1 -or $f[0].exit -ne 'second' -or -not $f[0].app -or -not $f[0].down) { Fail "the panel would see of it: $($f | ConvertTo-Json -Compress)" }; Say "the panel sees it: $($f[0].app), by $($f[0].exit), $($f[0].up) bytes there and $($f[0].down) back"
	$w = [Diagnostics.Stopwatch]::StartNew(); $p = [Net.WebClient]::new().DownloadData('http://203.0.113.50/'); $w.Stop()
	if ($p.Length -ne 20MB -or [Text.Encoding]::ASCII.GetString($p, 0, 25) -ne 'the page behind the exit.') { Fail "the page is $($p.Length) bytes" }
	Say ('a page of {0} bytes through the adapter as a stream: {1:N0} Mbit/s' -f $p.Length, ($p.Length * 8 / 1e6 / $w.Elapsed.TotalSeconds))
	$k = [Net.Sockets.TcpClient]::new('203.0.113.50', 80); $k.ReceiveTimeout = 10000; $ks = $k.GetStream(); $m = [Text.Encoding]::ASCII.GetBytes("GET / HTTP/1.1`r`n"); $ks.Write($m, 0, $m.Length)
	$was = Get-Content -Raw "$T\y.toml"; if ((By 208.67.222.222) -eq $Tun) { Fail 'a network that goes direct goes into the tunnel' }
	$w = [Diagnostics.Stopwatch]::StartNew(); $s = Save ("paths = 2`n" + ($was -replace ', "208\.0\.0\.0/4"', '' -replace '(?m)^dns = \[\]', 'dns = ["9.9.9.9"]')); $ms = $w.ElapsedMilliseconds
	if (@($s.restart).Count -or $s.problem) { Fail "it says that something waits: $($s | ConvertTo-Json -Compress)" }
	if ((By 208.67.222.222) -ne $Tun) { Fail 'a network that goes direct no longer does all the same' }
	if ((@((Get-DnsClientServerAddress -InterfaceAlias $Tun -AddressFamily IPv4).ServerAddresses) -join ' ') -ne '9.9.9.9') { Fail "the adapter's resolvers are $((Get-DnsClientServerAddress -InterfaceAlias $Tun -AddressFamily IPv4).ServerAddresses)" }
	Until 'second path' 20 { @((Status).paths).Count -eq 2 } | Out-Null
	$m = [Text.Encoding]::ASCII.GetBytes("Host: x`r`n`r`n"); $ks.Write($m, 0, $m.Length); $r = [IO.StreamReader]::new($ks).ReadLine(); $k.Close(); if ($r -notmatch ' 200 ') { Fail "the connection open before says [$r]" }
	Say "settings saved in $ms ms: a network of the direct ones goes into the tunnel, the adapter has another resolver, the session a second path, and what was open goes on"
	$s = Save $was; if ((@($s.restart) -join ' ') -ne 'dns' -or $s.problem) { Fail "as it was before, it says: $($s | ConvertTo-Json -Compress)" }
	if ((By 208.67.222.222) -eq $Tun -or (Routes) -ne $kept.Count) { Fail "saved as before: $(Routes) of $($kept.Count) networks have a route, 208.67.222.222 goes by $(By 208.67.222.222)" }
	$s = Status; Say "status: servers $(@($s.servers).Count), streams $(@($s.stats.streams).Count), version $($s.version)"
	$c0 = $script:y.TotalProcessorTime; Start-Sleep 10; $script:y.Refresh(); Say ('at rest: {0:N1} ms of processor a second' -f (($script:y.TotalProcessorTime - $c0).TotalMilliseconds / 10))
	$w = [Diagnostics.Stopwatch]::StartNew(); try { Told '/quit' | Out-Null } catch { }
	if (-not $script:y.WaitForExit(20000)) { Fail 'it did not stop' }; Say "stopped in $($w.ElapsedMilliseconds) ms"
	if ((By 203.0.113.5) -eq $Tun -or (Routes)) { Fail "after it stopped: $(Routes) routes left, 203.0.113.5 by $(By 203.0.113.5)" }
	if (Get-NetAdapter -Name $Tun -ErrorAction SilentlyContinue) { Fail 'the adapter is still there' }; Say 'the routes and the adapter are gone'
	# stopped while it waits for a server: the first again, for the move to the second was kept
	Copy-Item -Force "$T\first.toml" "$T\y.toml"
	Up; Until 'control plane, second run' 20 { (Status).waiting.name -eq 'first' } | Out-Null; $w = [Diagnostics.Stopwatch]::StartNew(); try { Told '/quit' | Out-Null } catch { }
	if (-not $script:y.WaitForExit(20000)) { Fail 'it did not stop while it waited' }; Say "stopped while it waited, in $($w.ElapsedMilliseconds) ms"; if (Routes) { Fail 'routes are left' }
	# killed, and what the next run makes of what it left
	(Get-Content "$T\y.toml") -replace 'active = "first"', 'active = "second"' | Set-Content -Encoding ascii "$T\y.toml"
	Up; Until 'split tunnel, third run' 30 { (By 203.0.113.5) -eq $Tun } | Out-Null; $script:y.Kill(); $script:y.WaitForExit(); Start-Sleep 1; Say "killed: $(Routes) routes left"
	(Get-Content -Raw "$T\y.toml") -replace '(?m)^dns = \[\]', 'dns = ["203.0.113.53"]' -replace '(?m)^\[route\]', "[route]`r`nrules = [`"suffix,example.org,proxy`"]" -replace '(?m)^enabled = false', 'auto = false' | Set-Content -Encoding ascii "$T\y.toml"
	Up; Until 'split tunnel after a killed run' 40 { (By 203.0.113.5) -eq $Tun -and (Routes) -eq $kept.Count } | Out-Null
	if (-not (Select-String -Path "$T\y.log" -Pattern 'did not exit cleanly' -Quiet)) { Say 'NOTE: the log says nothing of what the killed run left' }
	$script:n = 0; Until 'name that is answered at once, by an address that stands for it' 20 { $script:n++; $script:at = "$([Net.Dns]::GetHostAddresses("first$script:n.example.org")[0])"; $script:at -like '198.19.*' } | Out-Null
	$w = [Diagnostics.Stopwatch]::StartNew(); $p = [Net.WebClient]::new().DownloadData('http://second.example.org/'); $ms = $w.ElapsedMilliseconds; if ($p.Length -ne 20MB) { Fail "the page of a name that is new is $($p.Length) bytes" }
	Start-Sleep 2; Clear-DnsClientCache; $now = "$([Net.Dns]::GetHostAddresses("first$script:n.example.org")[0])"; if ($now -ne '203.0.113.50') { Fail "two seconds on the name has $now for its address" }
	Say "a name that is new has $script:at at once, and $now two seconds on; the page of another was here in $ms ms"
	try { Told '/quit' | Out-Null } catch { }; [void]$script:y.WaitForExit(20000); if (Routes) { Fail 'routes are left at the end' }; Say 'the run after a killed one cleaned up'
	Say "the log on disk has $((Get-Content "$T\y.log").Count) lines"; Get-Content "$T\y.log" -TotalCount 40
	Write-Host 'PASS'
} finally { foreach ($p in $script:y, $exit) { if ($p -and -not $p.HasExited) { $p.Kill() } } }
