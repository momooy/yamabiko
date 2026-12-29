#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# yamabiko as a service of a Mac, against the test exit on the same machine:
# installed, driven through its sockets by its user without an administrator's
# rights, started again after a crash and not after it was told to stop,
# started with the system or not, brought up to date, and taken away. The
# adapter and the one network it carries are as in e2e-yamabiko.sh.
# Usage, by sudo from the user whose it is to be: tools/macos/e2e-service.sh DIR
# (DIR holds macOS builds of yamabiko and trialexit)
set -eu
B=$(cd "${1:?usage: e2e-service.sh DIR}" && pwd)
: "${SUDO_UID:?run this by sudo}"
pw="macos-e2e-not-a-secret"
label=io.github.afk-in-rl.yamabiko.service
plist=/Library/LaunchDaemons/$label.plist
program=/Library/PrivilegedHelperTools/yamabiko
data="/Library/Application Support/yamabiko"
T=$(mktemp -d)
exit_pid= gw=
ms() { perl -MTime::HiRes=time -e 'printf "%d", time * 1000'; }
say() { echo "$(date +%T)  $*"; }
fail() { echo "FAIL: $*"; tail -40 "$data/yamabiko.log" "$T/exit.log"; launchctl print "system/$label" | head -60; ls -lae "$data"; exit 1; }
[ ! -e "$plist" ] && [ ! -e "$data" ] || { echo "yamabiko is, or was, a service of this Mac: this script would take its place"; exit 1; }
over() {
	[ -z "$exit_pid" ] || kill "$exit_pid"
	[ ! -e "$plist" ] || "$B/yamabiko" -uninstall
	[ -z "$gw" ] || route -n get default > /dev/null 2>&1 || route -n add default "$gw"
	rm -rf "$data"
}
trap over EXIT
# until WHAT SECONDS COMMAND...
until_() {
	what=$1 n=$(($2 * 10)); shift 2
	while ! "$@" > /dev/null 2>&1; do n=$((n - 1)); [ $n -gt 0 ] || fail "no $what"; sleep 0.1; done
}
user() { sudo -u "#$SUDO_UID" "$@"; }
# ask WHO METHOD PATH [SOCKET]: the answer, and its status on the last line.
ask() { sudo -u "$1" curl -s -S --max-time 20 -X "$2" -w '\n%{http_code}\n' --unix-socket "$data/${4:-yamabiko.sock}" "http://localhost$3"; }
status() { ask "#$SUDO_UID" GET /status; }
says() { status 2> /dev/null | grep -q "$1"; }
told() { ask "#$SUDO_UID" POST "$1" "${2:-yamabiko.sock}" | tail -1; }
keeper() { launchctl print "system/$label" 2> /dev/null | awk '$1 == "pid" { print $3 }'; }
kept() { pgrep -P "$(keeper)"; }
stopped() { ! kept; }
by() { route -n get "$1" 2> /dev/null | awk '$1 == "interface:" { print $2 }'; }
up() { by 203.0.113.5 | grep -q utun; }
clean() { ! up && ! route -n get 203.0.112.9 2> /dev/null | grep -q 'mask: 255.255.255.0'; }
carries() { got=$(echo "there and back" | nc -u -w 2 203.0.113.50 7 || true); [ "$got" = "there and back" ] || fail "a UDP packet through the adapter came back as [$got]"; }

TSUBASA_PASSWORD=$pw "$B/trialexit" -listen 127.0.0.1:39792 > "$T/exit.log" 2>&1 &
exit_pid=$!
cat > "$T/y.toml" <<TOML
nodes = ["tsubasa://$pw@127.0.0.1:39793#first", "tsubasa://$pw@127.0.0.1:39792#second"]
active = "first"
tun-addr = "10.89.0.2/24"
dns = []
[route]
domestic = "none"
direct = ["0.0.0.0/2", "64.0.0.0/2", "128.0.0.0/2", "192.0.0.0/5", "200.0.0.0/7", "202.0.0.0/8", "203.0.0.0/18", "203.0.64.0/19", "203.0.96.0/20", "203.0.112.0/24", "203.0.114.0/23", "203.0.116.0/22", "203.0.120.0/21", "203.0.128.0/17", "203.1.0.0/16", "203.2.0.0/15", "203.4.0.0/14", "203.8.0.0/13", "203.16.0.0/12", "203.32.0.0/11", "203.64.0.0/10", "203.128.0.0/9", "204.0.0.0/6", "208.0.0.0/4"]
ipv6 = "direct"
[names]
enabled = false
TOML

began=$(ms)
"$B/yamabiko" -install -config "$T/y.toml" || fail "-install ended with $?"
until_ "answer from the service" 20 says '"name": *"first"'
say "installed: it answers its user $(($(ms) - began)) ms after that began, and waits for the first server"
says '"auto": *true' || fail "it does not say that it starts with the system"
told '/switch?exit=second' > /dev/null
until_ "split tunnel" 30 up; carries
say "a UDP packet through the adapter the service made, and its echo"

user cat "$data/yamabiko.toml" "$data/yamabiko.log" > /dev/null || fail "its user cannot read its configuration and its log"
user sh -c ": >> '$data/yamabiko.toml'" 2> /dev/null && fail "its user can write to its configuration"
user touch "$data/new" 2> /dev/null && fail "its user can put a file beside it"
user sh -c ": >> '$program'" 2> /dev/null && fail "its user can write to its program"
sudo -u nobody cat "$data/yamabiko.toml" > /dev/null 2>&1 && fail "anyone can read its configuration, which has the servers' passwords"
ask nobody GET /status > /dev/null 2>&1 && fail "anyone can ask it"
ask nobody POST /start keeper.sock > /dev/null 2>&1 && fail "anyone can start it"
[ "$(told /start keeper.sock)" = 409 ] || fail "a second one is not refused"
told /quit > /dev/null; until_ "stop" 20 stopped; until_ "end of the routes" 5 clean
sleep 6; stopped || fail "told to stop, it was started again"
[ "$(told /start keeper.sock)" = 204 ] || fail "its user cannot start it"
until_ "split tunnel after a start" 30 up; carries
say "its user reads its files, stops it and starts it, and can change none of them; nobody else can do either; stopped, it stays so"

was=$(kept); began=$(ms); kill -9 "$was"
again() { now=$(kept) && [ "$now" != "$was" ]; }
until_ "other process after a crash" 20 again; took=$(($(ms) - began))
until_ "split tunnel after a crash" 30 up; carries
grep -q "routes left by a run that did not exit cleanly" "$data/yamabiko.log" || fail "the one after a crash did not take out what was left"
say "killed: another ran $took ms later, and carries"

# The service itself starting anew is what it does when the system starts.
was=$(kept); k=$(keeper); began=$(ms); kill -9 "$k"
fresh() { now=$(keeper) && [ -n "$now" ] && [ "$now" != "$k" ]; }
until_ "new service" 30 fresh; until_ "yamabiko with it" 10 kept; took=$(($(ms) - began))
kill -0 "$was" 2> /dev/null && fail "the yamabiko of the service that was killed runs on"
until_ "split tunnel with the service" 30 up; carries
say "it starts with the service: $took ms after that was killed"

# And the system starts it before there is a network.
gw=$(route -n get default | awk '$1 == "gateway:" { print $2 }'); k=$(keeper); lines=$(wc -l < "$data/yamabiko.log")
route -n delete default > /dev/null; kill -9 "$k"; until_ "new service" 30 fresh; sleep 5
tail -n "+$((lines + 1))" "$data/yamabiko.log" | grep -q "waiting for the network" || fail "without a network it does not say that it waits for one"
began=$(ms); route -n add default "$gw" > /dev/null; until_ "split tunnel once there is a network" 20 up; took=$(($(ms) - began)); carries
say "started before there was a network, it is up $took ms after one came"

[ "$(told '/service?auto=0')" = 200 ] || fail "its user cannot have it wait to be asked"
says '"auto": *false' || fail "it does not say that it waits to be asked"
k=$(keeper); kill -9 "$k"; until_ "new service" 30 fresh; sleep 2
stopped || fail "it started with the service, which it was told not to"
[ "$(told /start keeper.sock)" = 204 ] || fail "it does not start when it is asked"
until_ "split tunnel, asked for" 30 up; until_ "answer" 5 says '"auto": *false'
say "told not to, it waits to be asked"

python3 -c 'import socket, sys; socket.socket(socket.AF_UNIX).bind(sys.argv[1])' "$data/left.sock"
"$B/yamabiko" -install || fail "-install over itself ended with $?"
[ ! -e "$data/left.sock" ] || fail "a socket that a run left is there still"
until_ "split tunnel after an update" 30 up; carries
says '"active": *"second"' || fail "an update lost its configuration"
says '"auto": *false' || fail "an update has it start with the system"
say "installed over itself, with the configuration it had"

"$B/yamabiko" -install -for daemon || fail "-install for another ended with $?"
sudo -u daemon cat "$data/yamabiko.toml" "$data/yamabiko.log" > /dev/null || fail "the one it is for now cannot read its files"
until_ "answer to the one it is for now" 10 ask daemon GET /status
user cat "$data/yamabiko.toml" > /dev/null 2>&1 && fail "the one it was for can read them still"
status > /dev/null 2>&1 && fail "the one it was for can ask it still"
"$B/yamabiko" -install || fail "-install ended with $?"
says '"active": *"second"' || until_ "answer to its user again" 10 says '"active": *"second"'
say "it is for whom it was installed for last, and nobody else"

was=$(kept)
"$B/yamabiko" -uninstall || fail "-uninstall ended with $?"
kill -0 "$was" 2> /dev/null && fail "yamabiko still runs"
clean || fail "the adapter or its routes are left"
[ -z "$(keeper)" ] || fail "the service is left"
for f in "$plist" "$program" "$data/keeper.sock" "$data/yamabiko.sock"; do [ ! -e "$f" ] || fail "$f is left"; done
[ -e "$data/yamabiko.toml" ] || fail "its configuration went with it"
say "taken away: no service, no program, no adapter and no route"
grep -v "^\s*$" "$data/yamabiko.log" | cut -c1-200 | head -60
echo PASS
