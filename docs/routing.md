# Routing: what goes through the tunnel and what does not

How yamabiko decides where each connection goes, and how to write the rules
that tell it. Run with its adapter (`tun-addr`), yamabiko does the whole of
this by itself, for every program on the machine: no other client is needed in
front of it. (As a proxy, `socks-listen`, it does none of it.)

- [An example](#an-example)
- [The order things are decided in](#the-order-things-are-decided-in)
- [Writing a rule](#writing-a-rule)
- [Which rule wins](#which-rule-wins)
- [Lists](#lists)
- [The home country](#the-home-country)
- [Names no rule covers](#names-no-rule-covers)
- [Another server for some of it: lanes](#another-server-for-some-of-it-lanes)
- [By application](#by-application)
- [Finding out why something went where it did](#finding-out-why-something-went-where-it-did)
- [Rules you already have](#rules-you-already-have)
- [What it does not do](#what-it-does-not-do)

## An example

```toml
[route]
domestic = "cn"
direct   = ["192.0.2.0/24"]
rules = [
  "suffix,example.com,direct",
  "domain,www.example.org,proxy",
  "keyword,tracker,block",
  "list,https://lists.example.org/video.txt,proxy",
  "list,my-sites.txt,direct",   # a file beside the configuration
]
```

Networks registered in the home country and `192.0.2.0/24` stay on your
ordinary connection. The rules then settle single names, and everything else
goes through the tunnel.

Releases up to 301.01 want the whole of `rules` on one line, and otherwise
refuse the configuration with `array missing closing ]`.

## The order things are decided in

1. **The name**, when an application asks for its address. A rule, or for a
   name no rule covers a probe, says which way the name goes. yamabiko then
   sees to it that the addresses in the answer go that way, with a route for a
   single address where one is needed.
2. **The address**, by the system's routes. The home country's networks,
   `route.direct`, the networks of lists that go direct and the addresses of
   names that go direct leave by your ordinary connection. yamabiko never sees
   those packets. All others enter its adapter.
3. **The application**, for what has entered the adapter: the lists in
   `[apps]`, then the address rules that say `direct`, `smart` or `proxy`.
4. **The lane**, for what is left for the tunnel: the name's, or else that of
   the narrowest network a rule or a list has for the address. With no lane it
   goes by the server in use.

So a rule about an address cannot bring back what a route has sent outside:
`cidr,203.0.113.0/24,proxy` changes nothing for a network of the home country.
A rule about the name can.

## Writing a rule

A rule is three fields with commas between them, `kind,value,way`, and nothing
after them.

| kind | also written | what it covers |
|---|---|---|
| `suffix,example.com,…` | `domain-suffix` | the name and every name under it |
| `domain,www.example.com,…` | `full` | that name alone |
| `keyword,tracker,…` | `domain-keyword` | every name with the word in it |
| `list,FILE,…` or `list,https://…,…` | | every name and network in the list |
| `cidr,203.0.113.0/24,…` | `ip-cidr`, `ip` | an address range |

| way | names and lists | `cidr` |
|---|---|---|
| `direct` | asked of the domestic resolvers, reached outside the tunnel | sent outside the tunnel |
| `proxy` | asked and reached through the tunnel, by the server in use | through the tunnel |
| `block` (or `reject`) | there is no such name; a list's networks are dropped | not taken: use a list |
| a lane's name | asked and reached by that lane's server | by that lane's server |
| `smart` | not taken | through the tunnel, DNS turned to `apps.smart-dns` |

Capitals do not matter. `*.example.com`, `+.example.com` and `.example.com`
all mean `example.com` and what is under it.

**`cidr` with `direct`, `smart` or `proxy` works on Windows and Linux only.**
It is done by the part that tells applications apart, which macOS and FreeBSD
do not have: a configuration with such a rule is refused there at the start.
`route.direct` keeps a range off the tunnel on every system, and is the
simpler way to say it. `cidr` with a lane's name works everywhere.

**Do not send your own resolvers outside.** yamabiko asks `1.1.1.1`, `8.8.8.8`
and `8.8.4.4` through the tunnel unless the configuration names others. A rule
such as `cidr,8.8.8.0/24,direct` takes those questions out of it.

## Which rule wins

For a name the most specific rule wins, whatever order the rules are in:

1. a `domain` rule for the name itself;
2. the longest `suffix` that covers it, from a rule or from a list;
3. the first keyword it contains, in the order written.

For one and the same suffix, a rule written out wins over a list, and of two
lists the later one wins.

For an address in the adapter:

- of the `cidr` rules that say `direct`, `smart` or `proxy`, **the first
  written** that holds the address wins, so write the narrow one before the
  wide one;
- of the `cidr` rules that name a lane, and the networks in lists, the
  narrowest wins; for the same width, the rule written out.

## Lists

A list is a text file with one entry to a line. These forms are read, and may
be mixed:

```text
example.com
+.example.com
DOMAIN-SUFFIX,example.com
DOMAIN,www.example.com
DOMAIN-KEYWORD,tracker
IP-CIDR,203.0.113.0/24
203.0.113.0/24
  - '+.example.com'
server=/example.com/192.0.2.53
```

That covers plain lists of names, the rule sets published as text or YAML
for rule-based clients, and dnsmasq configurations. Blank lines, comments (`#`, `//`, `;`) and
the line `payload:` are skipped.

- **Every name in a list covers what is under it**, `DOMAIN` lines too.
- **Rules of other kinds are passed over and counted in the log**: `IP-CIDR6`,
  `PROCESS-NAME`, `IP-ASN`, `DOMAIN-REGEX`, `GEOSITE`.
- **A line that is none of these fails the whole list**, and the error gives
  the line. A list half read would send the names it lost the wrong way.
- **`geosite.dat`, `.mrs` and `.srs` are binary and are not read**, nor is the
  source form with `domain:`, `full:` and `regexp:`. The same categories are
  published as text or YAML rule sets: use those.

**A file** is looked for beside the configuration, unless its path is
absolute. It is read at the start and when rules are saved from the panel or
the control address.

**An address** has to be `https`. The list is fetched once the tunnel is up.
A copy is kept in `fetched/` beside the configuration and fetched again when
it is a day old. `refresh = "6h"` names another age, `"0s"` fetches once and
never again. A start reads the copy and waits for nothing; before there is
one, the rule covers no names. A fetch that fails, or gives something that is
not a list, is said in the log and leaves the copy as it was.

## The home country

`route.domestic` takes a country's two-letter code. The networks registered to
that country get routes outside the tunnel. **Left out, it is `"cn"`**;
`"none"` keeps no country's networks out.

The table is built in, from what the five regional registries publish. It says
who holds a network, not where its machines are: a foreign company's servers
inside the country go through the tunnel, a domestic company's abroad do not,
until a rule or a probe says otherwise. It has IPv4 networks only.

## Names no rule covers

yamabiko asks a resolver, through the tunnel, what a client inside the home
country would be told. If the answer is an address that goes direct, the name
is taken for domestic: it is asked of the domestic resolvers and reached
outside the tunnel. Any other name stays inside. That holds for the other
names of the same site as well, and across restarts. After six hours another
probe looks, and nobody waits for it unless the site was not asked for in
more than a day.

A site it gets wrong needs one rule. `[names]` has `auto = false` to turn the
probe off, after which only rules decide about names. More on it is in the
README, under *How names are sorted*.

## Another server for some of it: lanes

```toml
nodes    = ["tsubasa://PASSWORD@main.example:15300?obfs=tls#main", "tsubasa://PASSWORD@media.example:15300?obfs=tls#far"]
active   = "main"
tun-addr = "10.9.0.2/24"

[lanes]
video = "far"

[route]
rules = [
  "list,https://lists.example.org/video.txt,video",
  "suffix,example.org,video",
  "cidr,198.51.100.0/24,video",
]
```

A lane is a name for a choice of server, here `video` for the node called
`far`. A rule that ends in the lane's name sends what it covers there; the
rest goes by `active`. Lanes need `nodes` (not `exits`) and the adapter. A
lane whose server does not answer is closed: its connections fail, and do not
leave by another server.

In a network of your own machines a lane may be set to one of those that take the
others' traffic out: `video = "attic.internal"`, or `"home>attic.internal"`, by way of
another.

## By application

```toml
[apps]
enabled = true
direct  = ["game.exe", "qbittorrent"]
```

Windows and Linux. An entry is the program's file name; capitals do not
matter, and on Windows the `.exe` belongs to it. `direct` programs leave by
your ordinary connection, `smart` ones go through the tunnel with their DNS
turned to `apps.smart-dns`, and all others go through the tunnel. An
application's group goes before a `cidr` rule.

## Finding out why something went where it did

- **The panel's Names page** lists the names asked for, which way each went,
  and the rule or probe that decided.
- **Ask about one name**, with `control = "127.0.0.1:9301"` in the
  configuration:

  ```sh
  curl "http://127.0.0.1:9301/names/try?name=www.example.com"
  ```

  answers `{"by":"suffix,example.com,direct","name":"www.example.com","verdict":"direct"}`.
  `by` is the rule, or `probe` or `site` for what a probe found. Both empty: no
  rule covers it and it has not been asked for yet.
- **The log** says at the start how many rules were read, and of each list
  fetched how many names and networks it held and how many lines were passed
  over.

A name that is not there at all was never seen. The application has encrypted
DNS of its own, or connects to an address without asking for a name; such a
connection goes by its address alone.

Rules saved from the panel or the control address take effect at once. After
editing the file by hand, restart yamabiko.

## Rules you already have

Rule-based clients write their rules in much the same way, and most of a set
carries over. yamabiko then takes that client's place rather than standing
behind it.

| there | here |
|---|---|
| `DOMAIN-SUFFIX`, `DOMAIN` and `DOMAIN-KEYWORD` lines with `DIRECT` or `REJECT` | the same lines, as they are |
| the same with a proxy or a group | the same, ending in `proxy` or a lane's name |
| `IP-CIDR,192.0.2.0/24,DIRECT,no-resolve` | an entry in `route.direct` |
| `GEOIP,CN,DIRECT` | `domestic = "cn"` |
| `RULE-SET` with a `rule-providers` entry | `list,https://…,way`, for a set in text or YAML |
| `GEOSITE,…` | the same category as a text or YAML set, in a `list` rule |
| `PROCESS-NAME,game.exe,DIRECT` | `direct` in `[apps]` |
| a `select` group | a lane |
| `MATCH,…` | nothing to write: the rest goes through the tunnel |

Rules there are read from the top and the first that matches wins. Here the
most specific one does, so an order that was arranged with care can be let go.

There are no made-up addresses to live with (fake-ip): an address an application
is told is one a resolver gave. Only a name that was not asked for in the last
hour is answered before the resolver has: at once, for one second, with an
address in 198.19.0.0/16 that stands for it. A connection to that begins by the
name, and the server asks the same resolver where to; whoever asks next is told
the real address. `at-once = false` in `[names]` has every name waited for.

## What it does not do

- **No other protocols.** A rule or a lane sends traffic to a tsubasa server.
  It cannot hand it to a SOCKS or HTTP proxy, or to a server of another kind.
- **No rules by port, by protocol or by regular expression.**
- **No choosing a lane's server by speed.** A lane keeps the server it is set
  to until you set another.
- **No IPv6 networks in lists or in `route.direct`.** What goes direct goes by
  IPv4.
