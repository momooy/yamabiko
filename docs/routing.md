# Routing: what goes through the tunnel and what does not

How yamabiko decides where each connection goes, and how to write the rules
that tell it. Run with its adapter (`tun-addr`), yamabiko does the whole of
this by itself, for every program on the machine: no other client is needed in
front of it. (As a proxy, `socks-listen`, it does none of it.)

- [An example](#an-example)
- [Which rule has a connection](#which-rule-has-a-connection)
- [Writing a rule](#writing-a-rule)
- [Asking first](#asking-first)
- [Rules in Lua](#rules-in-lua)
- [Lists](#lists)
- [Categories](#categories)
- [The home country](#the-home-country)
- [Names no rule covers](#names-no-rule-covers)
- [Another server for some of it: lanes](#another-server-for-some-of-it-lanes)
- [When it is decided, and what that costs](#when-it-is-decided-and-what-that-costs)
- [Finding out why something went where it did](#finding-out-why-something-went-where-it-did)
- [Rules you already have](#rules-you-already-have)
- [What it does not do](#what-it-does-not-do)

## An example

```toml
nodes  = ["tsubasa://…#Tokyo", "tsubasa://…#Osaka", "tsubasa://…#Home"]
active = "Tokyo"                 # where everything goes that no rule is about

[lanes]
video = ["Tokyo", "Osaka"]       # of several servers, the nearest that answers

[route]
domestic = "cn"                  # this country's networks stay on your ordinary connection
rules = [                        # from the top: the first that fits
  "app,mail.exe,Home",           # a program, always by the same server
  "suffix,example.com,direct",   # a site
  "geosite,netflix,video",       # a whole kind of site
  "list,https://lists.example.org/ads.txt,block",
  "port,22,Osaka",               # a port
  "device,192.168.1.50,video",   # a TV, where this machine is its gateway
  "lua,app == 'chrome.exe' and udp and port == 443,block",   # several things at once
  "lua,site == 'example.net' and hour < 7,Osaka",            # the time of day
]
```

Releases up to 301.01 want the whole of `rules` on one line, and otherwise
refuse the configuration with `array missing closing ]`.

## Which rule has a connection

**From the top, the first rule that fits.** Put what is to win higher up. In the panel
the rules are a table (*Settings*, *Routing*), in which a line is dragged to its place by its
number:

![The rules in the panel, with a connection tried by them](../gui/docs/rules.png)

**Rules about names and networks count as one.** Where the first that fits is
one of those, the one that says it most closely has the connection, wherever it
is written, so that a rule for one site need not be put above that for a whole
list:

1. a `domain` rule for the name itself;
2. the longest `suffix` that covers it, from a rule, a list or a category;
3. the first keyword it contains, or pattern it fits, in the order written;
4. the narrowest network that its address is in;
5. a `country`.

For one and the same name or network a rule written out wins over a list, and of
two lists the later one.

**The home country comes before all of them.** What is in its networks, or is
sorted as a site of it, goes direct and never enters yamabiko, and no rule about
a program, a port or a device is asked. A rule about the name of such a site is.
To have it otherwise, write the country's rule in the place that it is to have (in the
panel drag its line, the one with a house, below another):

```toml
rules = ["app,mail.exe,Home", "country,cn,direct"]
```

Now the mail goes by `Home` whatever country it connects to, and what else is of
`cn` goes direct. All of that country's traffic comes into yamabiko then, which
has to look at who sends it. The same is needed for a rule that is to stop a program,
or have it asked about, there too.

A device behind this machine that a rule names to `block` or to `ask` is the exception:
all that it sends comes in, of the home country too, and the rule holds wherever it
connects to. What others send goes as before.

## Writing a rule

A rule is three fields with commas between them, `kind,what,way`. (One in Lua may
be without the last.)

| kind | also written | what it covers |
|---|---|---|
| `suffix,example.com,…` | `domain-suffix` | the name and every name under it |
| `domain,www.example.com,…` | `full` | that name alone |
| `keyword,tracker,…` | `domain-keyword` | every name with the word in it |
| `list,FILE,…` or `list,https://…,…` | | every name and network in the [list](#lists) |
| `geosite,netflix,…` | | the names of a [category](#categories) |
| `cidr,203.0.113.0/24,…` | `ip-cidr`, `ip` | an address range |
| `country,jp,…` | | the networks registered in a country |
| `app,chrome.exe,…` | `process-name` | a program, by its file name (Windows, Linux). A script is known by its own, too: `app,fetch.py,…` |
| `tree,claude.exe,…` | | a program and whatever it has started |
| `port,22,…` | | a port that is connected to; `6881-6999` is several, `*` any |
| `tcp,…,…` and `udp,…,…` | | the same, of TCP or of UDP alone |
| `device,192.168.1.50,…` | | a device, or a network of them, that has this machine for its gateway (Linux) |
| `lua,CONDITION,…` | | whatever a condition [in Lua](#rules-in-lua) is true of |
| `lua,FILE.lua` or `lua,TEXT` | | what it says itself [where to](#rules-in-lua) |

| way | |
|---|---|
| `direct` | outside the tunnel; a name is asked of the domestic resolvers |
| `proxy` | through the tunnel, by the server in use |
| `block` (or `reject`) | nowhere: there is no such name, or the connection is refused |
| the name of a server | by that server, whichever is in use |
| the name of a [lane](#another-server-for-some-of-it-lanes) | by the lane's |
| `ask` | it waits until you have said whether it [may be](#asking-first) |

Capitals do not matter. `*.example.com`, `+.example.com` and `.example.com`
all mean `example.com` and what is under it. A server that does not answer has
its connections fail, and they do not leave by another.

On a Mac and on FreeBSD what goes `direct` has to be ruled by its name or its
network, above any rule about who connects: there yamabiko cannot send a single
connection out beside the tunnel. A phone does not say which program a connection
is of, and has no `app` and no `tree`.

## Asking first

A rule about who connects (`app`, `tree`, `device`, `port`, `tcp`, `udp`, `lua`) may
end in `ask`. What it is about waits then until you have said whether it may be:

```toml
rules = [
  "suffix,github.com,proxy",   # known, and not asked about
  "tree,claude.exe,ask",       # an agent, and whatever it starts
  "geosite,netflix,video",
]
```

It is asked once for a program and a site, and what you say holds from then on,
after a restart as well. With a yes the rules below say where the connection goes,
as if this one were not there. With a no it is refused. Change your mind, and what is
open by the old word ends.

![What is asked, above the panel's page, and what was said before](../gui/docs/asks.png)

- **To answer**, have the panel run; in the tray is enough. A question is above every page
  until it is answered, and while the window is not in front Windows shows a notification
  with both answers on it. (A Mac's Dock has the icon jump, and on a phone it is seen in
  the application alone.) What you have said is on the *Connections* page, under *Asked*,
  where each can be changed, or taken back to be asked again.
- **Without the panel** `yamabiko -ask` in a terminal has the questions as they arise, and
  `/asks` at the control address has them for other programs.
- **The program sees a slow connection.** It has begun, and what the program has
  sent is kept. One that gives up after ten seconds, say, finds the way open when it tries
  again.
- **Nothing else waits.** Other programs have what any rule about a program costs
  ([below](#when-it-is-decided-and-what-that-costs)), and what is under way nothing.
- **Which site it is** the program says itself, in the first words of TLS or HTTP:
  one address may be that of many. Where it says nothing, it is the name last asked for with that
  address.
- **It is no wall.** It shows what a program does, and stops what you did not mean.
  One that means harm can go by another program, or answer in your place: it is you to the system.
- What the system itself sends outside, as the home country's networks, does not come
  by here and is not asked about ([above](#which-rule-has-a-connection)).
- A script is asked about by its own name, `fetch.py`, whatever runs it: a yes to one is none to another.

## Rules in Lua

What the other kinds cannot say, a line of Lua can. With a way behind it, it is a
condition, and what it is true of goes there:

```toml
rules = [
  "lua,app == 'chrome.exe' and udp and port == 443,block",
  "lua,path:find('/steamapps/'),direct",
  "lua,host:match('^ads%d+%.'),block",
  "lua,(hour >= 23 or hour < 7) and weekday < 6,Osaka",
]
```

With none it says itself where to, in the line or in a file beside the
configuration:

```toml
rules = [
  "lua,route.lua",
  "lua,country == 'jp' and (hour >= 19 and 'Osaka' or 'Tokyo')",
]
```

```lua
-- route.lua

-- never by this machine's own line
if app == 'qbittorrent.exe' then return { 'Home', 'block' } end

-- an agent, and whatever it starts; at night there is nobody to answer
if tree('claude.exe') and not suffix('github.com') then
  if time >= '23:30' or time < '08:00' then return 'block' end
  return 'ask'
end

-- the children's tablet
-- device=192.168.1.50 host=www.example.com time=22:00 -> block
if device == '192.168.1.50' and (time >= '21:30' or time < '07:00') then return 'block' end

-- films by whichever is nearer
if geosite('netflix') then return rtt('Osaka') < rtt('Tokyo') and 'Osaka' or 'Tokyo' end
```

- It says a way as the last field of a rule has it: `'direct'`, `'proxy'`, `'block'`,
  `'ask'`, a server's name or a lane's.
- Of several, `{ 'Home', 'Tokyo', 'direct' }`, the first counts whose server answers.
- Where it says nothing (`nil`, `false`, or to the end without a `return`) the next
  rule is looked at.

These words are there:

| word | |
|---|---|
| `host`, `site` | the name asked for, and its registered part: `www.example.com`, `example.com`. Empty where none is known |
| `addr`, `country` | where it goes: `'203.0.113.9'`, `'jp'` |
| `port`, `tcp`, `udp` | a number, and true or false |
| `app`, `path` | the program: its file name, `'chrome.exe'`, and where that is, `'c:/program files/google/chrome/application/chrome.exe'`. With `/` on Windows too |
| `script` | what an interpreter runs: with `app == 'python3.13'` say `'/home/me/fetch.py'`, as it was started. Empty for any other program |
| `device` | the address of the device behind this one; empty for this machine itself |
| `time` | the time here, `'07:30'`: always two digits and two, so that `time >= '21:30'` is what it looks like |
| `hour`, `minute`, `weekday` | the same as numbers; Monday is 1 |

What is text is in small letters, all of it. And these questions, each with what it is about
written out in quotes:

| question | |
|---|---|
| `suffix('example.com')`, `list('work.txt')`, `geosite('netflix')`, `cidr('203.0.113.0/24')`, `tree('claude.exe')` | whether a rule of that kind would be about the connection |
| `up('Tokyo')` | whether a server, or a lane's, answers |
| `rtt('Tokyo')` | how far it is, in milliseconds as its session measures it by now; more than any number while it does not answer |

- To compare is `==`, and unlike is `~=`; `and`, `or` and `not` join them.
- Text stands in single quotes, for the rule itself has double ones; or the other way round.
- **A line of the script can say what must hold**, as the one about the tablet does:
  `-- device=192.168.1.50 host=www.example.com time=22:00 -> block`. Such lines are tried by all
  the rules each time those are saved or the script is edited, and what breaks one is not gone by. Before the
  arrow there may be `host`, `addr`, `port`, `udp=1`, `app`, `path`, `script`, `device`, `time` and `weekday`.
- **What is wrong is said as you save**: a word that there is not, a comparison that never holds
  (`app == 'Steam.exe'`, `port == '443'`), a server's name with a letter off, and a script that
  fails for connections of some sort, which are all tried before.
- **A file that you edit is gone by at once**, from a connection or two later, with nothing to save. If
  there is a mistake in it, what was before holds, and the log and `/status` say what is wrong.
- **To see what it does**, try a connection ([below](#finding-out-why-something-went-where-it-did)):
  the answer has the line of the script. `print(app, host)` writes a line in the log, or in that answer.
- It is asked once for a connection, and what it says holds as long as that lasts. But a script
  that says `'block'` from some time on ends what is open as that comes. The time is that of the machine's
  own clock, also after its zone has changed, and on a router that has it in `/etc/TZ`.
- A server that has not answered yet, as yamabiko starts, is waited for, for five seconds at most: nothing goes
  by the second of several, or straight, only because it was early.
- yamabiko keeps a session with each server that a script names.
- It keeps nothing from one connection to the next, opens no file and runs no program. A long list of names
  belongs in a file for `list('…')`, for what is written out in a script is made anew each time.
- `find`, `match`, `gmatch` and `gsub` take time only as the text is long, whatever name a page asks for. For that
  `%b`, `%f` and `%1` within a pattern are not there.

## Lists

A list is a text file with one entry to a line. These forms are read, and may
be mixed:

```text
example.com
+.example.com
DOMAIN-SUFFIX,example.com
DOMAIN,www.example.com
DOMAIN-KEYWORD,tracker
DOMAIN-REGEX,^ads\d+\.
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
  `PROCESS-NAME`, `IP-ASN`, `GEOSITE`.
- **A line that is none of these fails the whole list**, and the error gives
  the line. A list half read would send the names it lost the wrong way.
- **`.mrs` and `.srs` are binary and are not read.** What they have is in the
  categories, or published as text or YAML.

**A file** is looked for beside the configuration, unless its path is
absolute. It is read at the start and when rules are saved from the panel or
the control address.

**An address** has to be `https`. The list is fetched once the tunnel is up.
A copy is kept in `fetched/` beside the configuration and fetched again when
it is a day old. `refresh = "6h"` names another age, `"0s"` fetches once and
never again. A start reads the copy and waits for nothing; before there is
one, the rule covers no names. A fetch that fails, or gives something that is
not a list, is said in the log and leaves the copy as it was.

## Categories

`geosite,netflix,video` is about all names of a category, of the
[community's lists](https://github.com/v2fly/domain-list-community), where
[each file](https://github.com/v2fly/domain-list-community/tree/master/data) is one:
`netflix`, `openai`, `category-ads-all`. `google@cn` is those of `google` that are
marked `cn` there.

They come in one file, `geosite.dat`, which is fetched and kept as a list is, once a
rule asks for one. `geosite = "https://…"` or `geosite = "geosite.dat"` under
`[route]` names another, or one beside the configuration.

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

A name that only your own network can know, `nas.lan` or one under `.home.arpa`, `.local` and
the like, is asked of that network's resolver and goes direct.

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

A lane's name is of letters, digits, `-` and `_`. One with letters that are not
English stands in quotes: `"vidéo" = "far"`.

**Of several servers the nearest is taken**: `video = ["far", "farther"]`. yamabiko
keeps a session with each and goes by the shortest round trip of those that answer.
It leaves one for another that is nearer by more than 10 ms and by more than what
either varies by, so that a site does not see your address change for nothing; and
within a few seconds where the one in use answers no more. What is under way stays
where it began. Choosing a server for the lane on the panel sets it to that one alone.

In a network of your own machines a lane may be set to one of those that take the
others' traffic out: `video = "attic.internal"`, or `"home>attic.internal"`, by way of
another.

## When it is decided, and what that costs

As early as it can be, for what is decided early costs nothing later:

- **When a name is asked for**, if its rule is about the name and none above it is
  about who connects. A route is made where one is needed. What goes direct is
  carried by the system from then on and never enters yamabiko.
- **By the system's routes** for networks: the home country's, `route.direct`, and
  those that a rule or a list has go direct.
- **At a connection's first packet**, once, for all others. What was decided holds
  as long as the connection lasts.

A rule is looked at only if none above it fits, and what it asks for is found out only
then. A name, a port or a time takes a few millionths of a second. Whose a connection
is the system is asked, and a new one waits for the answer: a tenth of a millisecond on
Linux, a third on Windows with a few hundred connections open. (On a Linux without
sock_diag or control groups, a small router's say, some milliseconds.)

What goes direct by a rule about who connects, or below one, is sent out by yamabiko
itself, and not by the system alone.

Such a program had its sites' addresses through the tunnel, for nobody knew yet who asked, and those
are near the server. So for HTTP and HTTPS yamabiko asks the domestic resolvers too, by the name that the program
says as it connects. If the site is in the home country as well, both addresses are tried
at once, and the first that answers is taken: a game is downloaded from next door, and nothing takes longer.

A rule about a program holds for all it opens, except to the home country (see above).
On the panel's Connections page each program has the choice in its row, and what it has
under way begins again there. Up to 313.43 the table `[apps]` had this,
in three lists. `direct` is still read, and written as rules when the panel saves the
configuration.

## Finding out why something went where it did

- **The panel's Names page** lists the names asked for, which way each went,
  and the rule or probe that decided. Its Connections page has what each program is
  connected to, and under a site the rule that it goes by (`/flows` at the control address). A connection
  that a rule has go nowhere is there for a minute, with the rule and the script's line.
- **Ask where a connection would go**: in the panel above the table of rules, which answers
  by the lines as they stand there, saved or not; or, with `control = "127.0.0.1:9301"` in the
  configuration:

  ```sh
  curl "http://127.0.0.1:9301/route/try?name=www.example.com&app=chrome.exe&port=443"
  ```

  answers `{"by":"suffix,example.com,far","exit":"far","problem":"","way":"far", …}`.
  `udp=1`, `addr=`, `device=`, `script=`, `time=21:30` and `weekday=6` may be said too. `by` is the rule, or `probe` or
  `site` for what a probe found; empty, no rule is about it. Of a script `line` is where in it that
  was decided, and `printed` what it has printed; `at` is the time that it was tried for. Sent as a POST with what
  `/config/fields` takes, it answers by those rules, and nothing is saved.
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
| `IP-CIDR,192.0.2.0/24,DIRECT,no-resolve` | the same, without `no-resolve` |
| `GEOIP,CN,DIRECT` | `domestic = "cn"`, or `country,cn,direct` in the place it is to have |
| `GEOIP,JP,…` | `country,jp,…` |
| `RULE-SET` with a `rule-providers` entry | `list,https://…,way`, for a set in text or YAML |
| `GEOSITE,netflix,…` | the same line |
| `PROCESS-NAME,game.exe,…` | the same line |
| `DST-PORT,22,…` and `NETWORK,udp,…` | `port,22,…` and `udp,*,…` |
| `SRC-IP-CIDR,192.168.1.50/32,…` | `device,192.168.1.50,…` |
| `AND,((…),(…)),…`, `PROCESS-PATH,…` | a `lua` rule |
| a `select` group | a lane, or the server itself |
| a `url-test` group | a lane of several servers |
| a `fallback` group | several ways that a `lua` rule says |
| `MATCH,…` | nothing to write: the rest goes through the tunnel |

Rules there are read from the top and the first that matches wins. So are they here,
but that among names and networks the closest does.

There are no made-up addresses to live with (fake-ip): an address an application
is told is one a resolver gave. Only a name that was not asked for in the last
hour is answered before the resolver has: at once, for one second, with an
address in 198.19.0.0/16 that stands for it. A connection to that begins by the
name, and the server asks the same resolver where to; whoever asks next is told
the real address. `at-once = false` in `[names]` has every name waited for.

## What it does not do

- **No other protocols.** A rule or a lane sends traffic to a tsubasa server.
  It cannot hand it to a SOCKS or HTTP proxy, or to a server of another kind.
- **No choosing a server by how fast a site is from there.** A lane of several
  goes by how far the servers are from you.
- **No IPv6 networks in lists or in `route.direct`.** What goes direct goes by
  IPv4.
