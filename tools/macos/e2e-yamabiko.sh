#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# yamabiko's adapter mode on macOS, as root, against the test exit on the same
# machine. One documentation network goes into the tunnel and every other
# address is kept off it, so that the machine keeps its own traffic. Checks
# that the adapter comes up, that the tunnel's network is routed to it and
# the rest is not, that a UDP packet goes through the adapter to the exit and
# its echo comes back, that settings are in effect as they are saved, that every
# route and the interface are gone on exit, that the run after one that was
# killed takes out the routes it left, and that a site opens at once by a name
# that nobody has asked for.
# Usage: tools/macos/e2e-yamabiko.sh DIR  (DIR holds macOS builds of yamabiko
# and trialexit)
set -eu
B=$(cd "${1:?usage: e2e-yamabiko.sh DIR}" && pwd)
export TSUBASA_PASSWORD="macos yamabiko e2e, not a secret"
T=$(mktemp -d)
fail() { echo "FAIL: $*"; echo "--- yamabiko's log"; tail -25 "$T/cli.log" 2>/dev/null; exit 1; }
cleanup() {
	pkill -f "$B/yamabiko" 2>/dev/null || true
	pkill -f "$B/trialexit" 2>/dev/null || true
}
trap cleanup EXIT
"$B/trialexit" -listen 127.0.0.1:39792 -any > "$T/exit.log" 2>&1 &
sleep 2
cat > "$T/yamabiko.toml" <<TOML
password = "$TSUBASA_PASSWORD"
server = "127.0.0.1:39792"
tun-addr = "10.89.0.2/24"
dns = []
control = "unix:y.sock"
[route]
domestic = "none"
direct = ["0.0.0.0/2", "64.0.0.0/2", "128.0.0.0/2", "192.0.0.0/5", "200.0.0.0/7", "202.0.0.0/8", "203.0.0.0/18", "203.0.64.0/19", "203.0.96.0/20", "203.0.112.0/24", "203.0.114.0/23", "203.0.116.0/22", "203.0.120.0/21", "203.0.128.0/17", "203.1.0.0/16", "203.2.0.0/15", "203.4.0.0/14", "203.8.0.0/13", "203.16.0.0/12", "203.32.0.0/11", "203.64.0.0/10", "203.128.0.0/9", "204.0.0.0/6", "208.0.0.0/4"]
ipv6 = "direct"
[names]
enabled = false
TOML
pid=
up() {
	"$B/yamabiko" -config "$T/yamabiko.toml" > "$T/cli.log" 2>&1 &
	pid=$!
	i=0; while [ $i -lt 60 ] && ! grep -q "split tunnel up" "$T/cli.log"; do sleep 1; i=$((i+1)); done
	grep -q "split tunnel up" "$T/cli.log" || fail "no split tunnel${1:+ ($1)}"
}
by() { route -n get "$1" 2>/dev/null | awk '$1 == "interface:" { print $2 }'; }
# One of the networks kept off the tunnel has its own route (a /24), where
# without one its addresses go by the default route.
kept() { route -n get 203.0.112.9 2>/dev/null | grep -q 'mask: 255.255.255.0'; }

up
tun=$(grep -o 'utun[0-9]*' "$T/cli.log" | head -1)
[ -n "$tun" ] || fail "the log does not name the adapter"
grep "split tunnel up" "$T/cli.log" | cut -c1-160
[ "$(by 203.0.113.5)" = "$tun" ] || fail "the tunnel's network goes by $(by 203.0.113.5), not $tun"
[ "$(by 1.1.1.1)" != "$tun" ] || fail "an address kept off the tunnel goes into it"
kept || fail "the networks kept off the tunnel have no routes"
echo "ok: $tun is up, the tunnel's network goes by it and the rest does not"

said="through the adapter and back"
got=$(printf '%s\n' "$said" | nc -u -w 3 203.0.113.50 7 || true)
[ "$got" = "$said" ] || fail "a UDP packet through the adapter came back as [$got]"
echo "ok: a UDP packet went through the adapter to the exit, and its echo came back"

save() {
	note=$(curl -s -S --max-time 60 --unix-socket "$T/y.sock" --data-binary "@$1" http://localhost/config) || fail "it takes no settings"
	case "$note" in *": in effect") ;; *) fail "saved, it says: $note" ;; esac
}
[ "$(by 208.67.222.222)" != "$tun" ] || fail "a network that goes direct goes into the tunnel"
{ echo 'paths = 2'; sed 's/, "208\.0\.0\.0\/4"//' "$T/yamabiko.toml"; } > "$T/other.toml"; cp "$T/yamabiko.toml" "$T/was.toml"
save "$T/other.toml"
[ "$(by 208.67.222.222)" = "$tun" ] || fail "a network that goes direct no longer does all the same"
save "$T/was.toml"
[ "$(by 208.67.222.222)" != "$tun" ] || fail "saved as before, the network does not go direct"
[ "$(by 203.0.113.5)" = "$tun" ] || fail "the tunnel's network does not go by it any more"
echo "ok: settings are in effect as they are saved"

kill -INT "$pid"; wait "$pid" 2>/dev/null || true
[ "$(by 203.0.113.5)" != "$tun" ] || fail "the tunnel's route is still there after exit"
kept && fail "the routes kept off the tunnel are still there after exit"
ifconfig "$tun" > /dev/null 2>&1 && fail "$tun is still there after exit"
echo "ok: the routes and $tun are gone after exit"

up "second run"
kill -9 "$pid"; wait "$pid" 2>/dev/null || true
sleep 1
kept || fail "a killed run left no routes: the test of what follows it checks nothing"
sed -e 's/^dns = \[\]/dns = ["203.0.113.53"]/' -e 's/^enabled = false/auto = false/' -e 's/^\[route\]/&\
rules = ["suffix,example.org,proxy"]/' "$T/was.toml" > "$T/yamabiko.toml"
up "after a killed run"
grep -q "routes left by a run that did not exit cleanly" "$T/cli.log" || fail "the run after a killed one did not say it removed what was left"
address() { perl -MSocket -e 'print inet_ntoa(inet_aton($ARGV[0]) || "\0\0\0\0")' "$1"; }
i=0; while at=$(address "first$i.example.org"); case "$at" in 198.19.*) false ;; esac; do # the system takes a moment to go by the resolver
	i=$((i+1)); [ $i -lt 20 ] || fail "a name that is new has $at for its address"; sleep 0.5
done
n=$(curl -s -m 10 http://second.example.org/ | wc -c | tr -d ' '); [ "$n" = 262144 ] || fail "the page of a name that is new is $n bytes"
sleep 2; dscacheutil -flushcache; killall -HUP mDNSResponder; sleep 1
now=$(address "first$i.example.org"); [ "$now" = 203.0.113.50 ] || fail "three seconds on the name has $now for its address"
echo "ok: a name that is new has $at at once, and $now three seconds on, and the page of another opens"
kill -INT "$pid"; wait "$pid" 2>/dev/null || true
kept && fail "routes are left after the run that followed a killed one"
echo "ok: the run after a killed one took out the routes it left"
echo "PASS"
