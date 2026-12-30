#!/bin/sh
# SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
#
# yamabiko as a service of a Linux with systemd, against the test exit on the same
# machine: installed, driven through its sockets by its user without an
# administrator's rights, started again after a crash and not after it was told to
# stop, started with the system or not, brought up to date, and taken away. It
# makes an adapter and routes, so it is for a machine of its own.
# Usage, by sudo from the user whose it is to be: tools/linux/e2e-service.sh DIR
# (DIR holds Linux builds of yamabiko and trialexit)
set -eu
B=$(cd "${1:?usage: e2e-service.sh DIR}" && pwd)
: "${SUDO_UID:?run this by sudo}"
pw="linux-e2e-not-a-secret"
unit=/etc/systemd/system/yamabiko.service
program=/usr/local/libexec/yamabiko
data=/var/lib/yamabiko
T=$(mktemp -d); chmod 755 "$T"
exit_pid= gw=
ms() { date +%s%3N; }
say() { echo "$(date +%T)  $*"; }
fail() { echo "FAIL: $*"; tail -40 "$data/yamabiko.log" "$T/exit.log"; systemctl status yamabiko --no-pager; ls -la "$data"; exit 1; }
[ ! -e "$unit" ] && [ ! -e "$data" ] || { echo "yamabiko is, or was, a service of this machine: this script would take its place"; exit 1; }
over() {
	[ -z "$exit_pid" ] || kill "$exit_pid"
	[ ! -e "$unit" ] || "$B/yamabiko" -uninstall
	[ -z "$gw" ] || ip route show default | grep -q . || ip route add $gw
	rm -rf "$data" "$T"
}
trap over EXIT
# until WHAT SECONDS COMMAND...
until_() {
	what=$1 n=$(($2 * 10)); shift 2
	while ! "$@" > /dev/null 2>&1; do n=$((n - 1)); [ $n -gt 0 ] || fail "no $what"; sleep 0.1; done
}
as() { who=$1; shift; setpriv --reuid "$who" --regid "$who" --clear-groups "$@"; }
user() { as "$SUDO_UID" "$@"; }
# ask WHO METHOD PATH [SOCKET]: the answer, and its status on the last line.
ask() { as "$1" curl -s -S --max-time 20 -X "$2" -w '\n%{http_code}\n' --unix-socket "$data/${4:-yamabiko.sock}" "http://localhost$3"; }
status() { ask "$SUDO_UID" GET /status; }
says() { status 2> /dev/null | grep -q "$1"; }
told() { ask "$SUDO_UID" POST "$1" "${2:-yamabiko.sock}" | tail -1; }
keeper() { systemctl show -P MainPID yamabiko | grep -v '^0$'; }
kept() { pgrep -P "$(keeper)"; }
stopped() { ! kept; }
nobody=$(id -u nobody)
by() { ip route get "$1" 2> /dev/null | sed -n 's/.* dev \([^ ]*\).*/\1/p'; }
up() { [ "$(by 203.0.113.5)" = yamabiko0 ]; }
clean() { [ ! -e /sys/class/net/yamabiko0 ] && ! up; }
carries() { got=$(echo "there and back" | timeout 3 nc -u -W 1 -w 2 203.0.113.50 7 || true); [ "$got" = "there and back" ] || fail "a UDP packet through the adapter came back as [$got]"; }

TSUBASA_PASSWORD=$pw "$B/trialexit" -listen 127.0.0.1:39792 > "$T/exit.log" 2>&1 &
exit_pid=$!
cat > "$T/y.toml" <<TOML
nodes = ["tsubasa://$pw@127.0.0.1:39793#first", "tsubasa://$pw@127.0.0.1:39792#second"]
active = "first"
tun-addr = "10.89.0.2/24"
dns = []
[route]
domestic = "none"
rules = ["cidr,203.0.113.0/24,proxy"]
ipv6 = "direct"
[names]
enabled = false
TOML
chown "$SUDO_UID" "$T/y.toml"

began=$(ms)
"$B/yamabiko" -install -config "$T/y.toml" || fail "-install ended with $?"
until_ "answer from the service" 20 says '"name": *"first"'
say "installed: it answers its user $(($(ms) - began)) ms after that began, and waits for the first server"
says '"auto": *true' || fail "it does not say that it starts with the system"
told '/switch?exit=second' > /dev/null
until_ "tunnel" 30 up; carries
say "a UDP packet through the adapter the service made, and its echo"

user cat "$data/yamabiko.toml" "$data/yamabiko.log" > /dev/null || fail "its user cannot read its configuration and its log"
user touch "$data/new" 2> /dev/null && fail "its user can put a file beside it"
user rm -f "$data/yamabiko.toml" 2> /dev/null && fail "its user can take its configuration away"
user sh -c ": >> '$program'" 2> /dev/null && fail "its user can write to its program"
as "$nobody" cat "$data/yamabiko.toml" > /dev/null 2>&1 && fail "anyone can read its configuration, which has the servers' passwords"
as "$nobody" cat "$data/yamabiko.log" > /dev/null 2>&1 && fail "anyone can read its log"
ask "$nobody" GET /status > /dev/null 2>&1 && fail "anyone can ask it"
ask "$nobody" POST /start keeper.sock > /dev/null 2>&1 && fail "anyone can start it"
[ "$(told /start keeper.sock)" = 409 ] || fail "a second one is not refused"
told /quit > /dev/null; until_ "stop" 20 stopped; until_ "end of the routes" 5 clean
sleep 6; stopped || fail "told to stop, it was started again"
# The log begins again when it is long, and stays its user's.
head -c 1100000 /dev/zero | tr '\0' '\n' >> "$data/yamabiko.log"
[ "$(told /start keeper.sock)" = 204 ] || fail "its user cannot start it"
until_ "tunnel after a start" 30 up; carries
[ -e "$data/yamabiko.log.old" ] && user grep -q "split tunnel up" "$data/yamabiko.log" || fail "its user cannot read the log that was begun again"
say "its user reads its files, stops it and starts it, and can put none in their place; nobody else can do either; stopped, it stays so"

was=$(kept); began=$(ms); kill -9 "$was"
again() { now=$(kept) && [ "$now" != "$was" ]; }
until_ "other process after a crash" 20 again; took=$(($(ms) - began))
until_ "tunnel after a crash" 30 up; carries
say "killed: another ran $took ms later, and carries"

# The service itself starting anew is what it does when the system starts.
was=$(kept); k=$(keeper); began=$(ms); kill -9 "$k"
fresh() { now=$(keeper) && [ "$now" != "$k" ]; }
until_ "new service" 30 fresh; until_ "yamabiko with it" 10 kept; took=$(($(ms) - began))
kill -0 "$was" 2> /dev/null && fail "the yamabiko of the service that was killed runs on"
until_ "tunnel with the service" 30 up; carries
say "it starts with the service: $took ms after that was killed"

# And the system starts it before there is a network.
gw=$(ip route show default | head -1); lines=$(wc -l < "$data/yamabiko.log")
systemctl stop yamabiko; clean || fail "the adapter or its routes are left when the system stops it"
ip route del $gw; systemctl start yamabiko; sleep 5
tail -n "+$((lines + 1))" "$data/yamabiko.log" | grep -q "waiting for the network" || fail "without a network it does not say that it waits for one"
began=$(ms); ip route add $gw; until_ "tunnel once there is a network" 20 up; took=$(($(ms) - began)); carries
say "started before there was a network, it is up $took ms after one came"

[ "$(told '/service?auto=0')" = 200 ] || fail "its user cannot have it wait to be asked"
says '"auto": *false' || fail "it does not say that it waits to be asked"
systemctl restart yamabiko; sleep 2
stopped || fail "it started with the service, which it was told not to"
[ "$(told /start keeper.sock)" = 204 ] || fail "it does not start when it is asked"
until_ "tunnel, asked for" 30 up; until_ "answer" 5 says '"auto": *false'
say "told not to, it waits to be asked"

"$B/yamabiko" -install || fail "-install over itself ended with $?"
until_ "tunnel after an update" 30 up; carries
says '"active": *"second"' || fail "an update lost its configuration"
says '"auto": *false' || fail "an update has it start with the system"
say "installed over itself, with the configuration it had"

"$B/yamabiko" -install -for daemon || fail "-install for another ended with $?"
as "$(id -u daemon)" cat "$data/yamabiko.toml" "$data/yamabiko.log" > /dev/null || fail "the one it is for now cannot read its files"
until_ "answer to the one it is for now" 10 ask "$(id -u daemon)" GET /status
user cat "$data/yamabiko.toml" > /dev/null 2>&1 && fail "the one it was for can read them still"
status > /dev/null 2>&1 && fail "the one it was for can ask it still"
"$B/yamabiko" -install || fail "-install ended with $?"
until_ "answer to its user again" 10 says '"active": *"second"'
say "it is for whom it was installed for last, and nobody else"

was=$(kept)
"$B/yamabiko" -uninstall || fail "-uninstall ended with $?"
kill -0 "$was" 2> /dev/null && fail "yamabiko still runs"
clean || fail "the adapter or its routes are left"
systemctl cat yamabiko > /dev/null 2>&1 && fail "the service is left"
for f in "$unit" "$program" "$data/keeper.sock" "$data/yamabiko.sock"; do [ ! -e "$f" ] || fail "$f is left"; done
[ -e "$data/yamabiko.toml" ] || fail "its configuration went with it"
say "taken away: no service, no program, no adapter and no route"

printf '[Service]\nExecStart=/usr/local/bin/yamabiko -config /etc/tsubasa/yamabiko.toml\n' > "$unit"
"$B/yamabiko" -install 2> "$T/said" && fail "it wrote over a service that somebody else made"
grep -q "yamabiko did not make it" "$T/said" || fail "it does not say why: $(cat "$T/said")"
rm "$unit"
say "a service of that name that somebody else made is left alone"
grep -v "^\s*$" "$data/yamabiko.log" | cut -c1-200 | head -60
echo PASS
