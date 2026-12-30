// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// route.rules, the table that says where connections go. It is an arbiter of
// fixed priority: it is read from the top, and the first line that fits has the
// connection. So a line that is changed stays where it is, and so does one that
// nothing here can read.

import 'dart:convert';

import 'l10n.dart';

/// A line of the table: what it is about, and where that goes.
class Rule {
  String kind; // '' for one that is not read, which is kept as it is written
  String what;

  /// direct, proxy, block, ask, or the name of a lane or a server; '' where a
  /// line of Lua says that itself.
  String way;
  bool off;
  final String _written;

  Rule(this.kind, this.what, this.way, {this.off = false}) : _written = '';
  Rule._(this._written, this.kind, this.what, this.way, this.off);

  static const _aliases = {
    'domain-suffix': 'suffix',
    'full': 'domain',
    'domain-keyword': 'keyword',
    'ip-cidr': 'cidr',
    'ip': 'cidr',
    'process-name': 'app',
  };

  /// The kinds that are about who connects, or to which port, and not about
  /// where to: of these alone it may be asked first.
  static const who = {'app', 'tree', 'port', 'tcp', 'udp', 'device', 'lua'};

  /// The ways that are there without a lane or a server.
  static const ways = ['direct', 'proxy', 'block'];

  factory Rule.parse(String written) {
    final off = written.trimLeft().startsWith('#');
    final text = written.trimLeft().substring(off ? 1 : 0);
    final first = text.indexOf(',');
    if (first >= 0) {
      var kind = text.substring(0, first).trim().toLowerCase();
      kind = _aliases[kind] ?? kind;
      final rest = text.substring(first + 1);
      final last = switch (rest.lastIndexOf(',')) {
        final i when kind == 'lua' && !_isWay(rest.substring(i + 1)) => -1,
        final i => i,
      };
      final what = (last < 0 ? rest : rest.substring(0, last)).trim();
      final way = last < 0 ? '' : rest.substring(last + 1).trim();
      if (allKinds.contains(kind) &&
          what.isNotEmpty &&
          (way.isNotEmpty || kind == 'lua')) {
        return Rule._(
            written,
            kind,
            what,
            switch (way.toLowerCase()) {
              'reject' => 'block',
              'smart' => 'proxy', // up to 313.43
              final w when w == 'ask' || ways.contains(w) => w,
              _ => way,
            },
            off);
      }
    }
    return Rule._(written, '', written.trim(), '', off);
  }

  /// Whether [text], behind the last comma of a line of Lua, is a way. A comma
  /// of Lua's own has the end of a bracket or of a text behind it.
  static bool _isWay(String text) {
    var open = 0;
    for (final c in text.split('')) {
      if ('([{'.contains(c)) open++;
      if (')]}'.contains(c) && --open < 0) return false;
    }
    return open == 0 && !text.contains(RegExp('[\'"]'));
  }

  bool get ofWho => who.contains(kind);

  /// The line, as it was written where nothing was changed.
  String get line {
    if (_written.isNotEmpty) {
      final was = Rule.parse(_written);
      if (was.off == off && was.says(this)) return _written.trim();
    }
    return [if (off) '# ', kind, ',', what.trim(), if (way.isNotEmpty) ',$way']
        .join();
  }

  /// Whether [other] is about the same, and has it go the same way.
  bool says(Rule other) =>
      kind == other.kind &&
      what == other.what &&
      way.toLowerCase() == other.way.toLowerCase();
}

/// What a program is known by: the last of its path, in small letters.
String programOf(String name) =>
    name.split(RegExp(r'[/\\]')).last.trim().toLowerCase();

/// What the way a rule sends things is called: a lane, or a server, by its name.
String wayWord(String way) => switch (way) {
      'direct' => tr('Direct'),
      'proxy' => tr('Tunnel'),
      'block' => tr('Block'),
      'ask' => tr('Ask first'),
      '' => tr('As it says'),
      _ => way,
    };

/// The rules of a configuration, as `/config/fields` has it.
List<Rule> rulesOf(Map<String, dynamic>? fields) => [
      for (final l in linesOf(fields)) Rule.parse(l),
    ];

List<String> linesOf(Map<String, dynamic>? fields) => [
      for (final l in (fields?['route_rules'] as List?) ?? const [])
        if ('$l'.trim().isNotEmpty) '$l'.trim()
    ];

List<String> linesFrom(Iterable<Rule> rules) => [
      for (final r in rules)
        if (r.what.trim().isNotEmpty) r.line
    ];

/// Puts a new line in: one about who connects before all others, and one about
/// where to before the first of those, which count as one.
void putRule(List<Rule> rules, Rule rule) {
  final at = rule.ofWho
      ? 0
      : rules.indexWhere((r) => r.kind.isNotEmpty && !r.off && !r.ofWho);
  rules.insert(at < 0 ? rules.length : at, rule);
}

/// Has [program] go by [way] from now on; null: as whatever has no rule.
void sendProgram(List<Rule> rules, String program, String? way) {
  final own = programRules(rules, program);
  if (way == null) {
    rules.removeWhere(own.contains);
  } else if (own.isEmpty) {
    putRule(rules, Rule('app', program, way));
  } else {
    own.first.way = way;
    rules.removeWhere(own.skip(1).contains);
  }
}

/// Those about [program]: the first counts.
List<Rule> programRules(List<Rule> rules, String program) => [
      for (final r in rules)
        if (r.kind == 'app' && !r.off && programOf(r.what) == program) r
    ];

/// The lines as they are [now], with what a page changed that had [read] them
/// and says [edited] by now. It takes out as W1C does, only what it has seen:
/// what was put in elsewhere since stays, and what was taken out there is gone.
List<String> linesWith(List<String> now,
    {required List<String> read, required List<String> edited}) {
  final out = [
    for (final l in edited)
      if (now.contains(l) || !read.contains(l)) l
  ];
  // Beside the nearest line that is there.
  int place(int i) {
    for (var d = 1; d < now.length; d++) {
      if (i >= d && out.contains(now[i - d])) {
        return out.indexOf(now[i - d]) + 1;
      }
      if (i + d < now.length && out.contains(now[i + d])) {
        return out.indexOf(now[i + d]);
      }
    }
    return 0;
  }

  for (final (i, l) in now.indexed) {
    if (!read.contains(l) && !out.contains(l)) out.insert(place(i), l);
  }
  return out;
}

/// The lanes of a configuration, each with the servers that it is set to: of
/// several it goes by the nearest.
Map<String, List<String>> lanesOf(Map<String, dynamic>? fields) => {
      for (final MapEntry(:key, :value)
          in ((fields?['lanes'] as Map?) ?? const {}).entries)
        '$key': [
          for (final e in value is List ? value : [value]) '$e'
        ]
    };

/// The servers of a configuration, by which a rule may send things as well.
List<String> serversOf(Map<String, dynamic>? fields) => [
      for (final n in (fields?['node_specs'] as List?) ?? const [])
        if (n is Map && '${n['name'] ?? ''}'.isNotEmpty) '${n['name']}'
    ];

/// The kinds of rules that the yamabiko can have that this is the configuration
/// of; one of up to 313.43 does not say.
List<String> kindsOf(Map<String, dynamic>? fields) => [
      for (final k in ((fields?['defaults'] as Map?)?['kinds'] as List?) ??
          const ['suffix', 'domain', 'keyword', 'list', 'cidr'])
        '$k'
    ];

/// Whether a rule may ask first: a yamabiko of up to 313.43 knows no such way.
bool asksFirst(Map<String, dynamic>? fields) =>
    ((fields?['defaults'] as Map?)?['ways'] as List?)?.contains('ask') ?? false;

/// The ways that a rule can say.
List<String> waysOf(Map<String, dynamic>? fields) => [
      ...Rule.ways,
      ...lanesOf(fields).keys.toList()..sort(),
      ...serversOf(fields)
    ];

/// The same as the configuration takes them, one server by itself.
Map<String, Object> lanesFrom(Map<String, List<String>> lanes) => {
      for (final MapEntry(:key, :value) in lanes.entries)
        key: value.length == 1 ? value.single : value
    };

/// The rule a verdict was reached by, and for one that is a list, the entry
/// in it: "list,cn.txt,direct (example.com)".
(Rule?, String) ruleParts(String by) {
  final m = RegExp(r'^((?:list|geosite),.*) \((.*)\)$').firstMatch(by);
  final rule = Rule.parse(m?[1] ?? by);
  return (rule.kind.isEmpty ? null : rule, m?[2] ?? '');
}

/// Every kind there is, in the order that a choice has them.
const allKinds = [
  'app',
  'tree',
  'suffix',
  'domain',
  'keyword',
  'list',
  'geosite',
  'cidr',
  'country',
  'port',
  'tcp',
  'udp',
  'device',
  'lua',
];

/// What a rule's kind is called.
String kindWord(String kind) => switch (kind) {
      'app' => tr('Program'),
      'tree' => tr('Program tree'),
      'suffix' => tr('Suffix'),
      'domain' => tr('Exact name'),
      'keyword' => tr('Keyword'),
      'list' => tr('List'),
      'geosite' => tr('Category'),
      'cidr' => tr('Network'),
      'country' => tr('Country'),
      'port' => tr('Port'),
      'tcp' => tr('TCP port'),
      'udp' => tr('UDP port'),
      'device' => tr('Device'),
      'lua' => 'Lua',
      _ => kind,
    };

/// What one of [kind] is about, for example. A line of Lua may say itself where
/// that goes.
String kindHint(String kind, [String way = 'direct']) => switch (kind) {
      'app' => 'game.exe',
      'tree' => 'claude.exe',
      'suffix' || 'domain' => 'example.com',
      'keyword' => 'tracker',
      'list' => 'cn.txt · https://…',
      'geosite' => 'netflix',
      'cidr' => '203.0.113.0/24',
      'country' => 'jp',
      'port' || 'tcp' || 'udp' => '22 · 6881-6999 · *',
      'device' => '192.168.1.50',
      'lua' when way.isEmpty => "country == 'jp' and 'Tokyo'",
      'lua' => "app == 'chrome.exe' and udp",
      _ => '',
    };

/// And what is to be known of it.
String kindHelp(String kind, [String way = 'direct']) => switch (kind) {
      'app' => tr('By its file name. A script goes by its own, as fetch.py.'),
      'tree' => tr('The program, and all that it starts.'),
      'suffix' => tr('The name and all under it.'),
      'keyword' => tr('Names with this in them.'),
      'list' => tr('A file beside the configuration, or an https address.'),
      'geosite' => tr('A category of the community\'s lists: netflix, openai, '
          'category-ads-all.'),
      'country' => tr('The networks registered there.'),
      'device' => tr('A device that has this machine for its gateway.'),
      'lua' when way.isEmpty => tr('In Lua, what it goes by: \'Tokyo\', or '
          '\'direct\'. Or a file, as route.lua.'),
      'lua' => tr('In Lua, true of the connections it is about. Or a file, '
          'as office.lua.'),
      _ => '',
    };

/// The words that Lua has here, and what it may ask of a connection, or of a
/// server, with a text for each.
const luaWords = [
  'host',
  'site',
  'addr',
  'country',
  'port',
  'tcp',
  'udp',
  'app',
  'path',
  'script',
  'device',
  'time',
  'weekday',
];
const luaQuestions = [
  'suffix',
  'list',
  'geosite',
  'cidr',
  'tree',
  'up',
  'rtt',
];

/// What the core says is wrong with a rule, in the panel's words, and the rule
/// where it says which. What is not known here is as it says it.
(String rule, String why) fault(String said) {
  var why = said.replaceFirst('composed config invalid: ', '').trim();
  var rule = '';
  if (RegExp(r'^(?:route )?rule ("(?:[^"\\]|\\.)*")[:,]? ').firstMatch(why)
      case final m?) {
    rule = _unquoted(m[1]!);
    why = why.substring(m.end);
  }
  return (rule, _said(why) ?? (rule.isEmpty ? said : why));
}

/// [why] in the panel's words, beat by beat: what is behind the one that was
/// read is read as the next. Null where it is not known here.
String? _said(String why) {
  for (final MapEntry(key: pattern, value: words) in _faults.entries) {
    if (pattern.firstMatch(why) case final m?) {
      final rest = why.substring(m.end);
      return words({
        for (final name in m.groupNames) name: m.namedGroup(name),
        'why': _said(rest) ?? rest
      });
    }
  }
  return null;
}

String faultWords(String said) => fault(said).$2;

/// Both, as they are said where no rule is shown.
String ruleAndWhy(String said) {
  final (rule, why) = fault(said);
  return rule.isEmpty ? why : '$rule: $why';
}

String _sentences(List<String> all) =>
    all.join(lang.value == Lang.en ? ' ' : '');

/// What the core has in quotes, without them.
String _unquoted(String text) {
  if (!text.startsWith('"')) return text.replaceAll("'", '');
  try {
    return jsonDecode(text) as String;
  } on FormatException {
    return text.replaceAll('"', '');
  }
}

Map<String, String> _bare(Map<String, String?> m) =>
    m.map((name, text) => MapEntry(name, _unquoted(text ?? '')));

/// What the core says is wrong, and the panel's words for it. What a group of
/// the pattern has goes into them by its name, and as {why} what the core says
/// behind all of that, in the panel's words too.
final _faults = <RegExp, String Function(Map<String, String?> m)>{
  RegExp(r'^line (?<n>\d+): (?!what is meant)'): (m) =>
      tr('Line {n}: {why}', m),
  // For coverage, connections of all sorts are tried as it is saved.
  RegExp(r'^fails for one of (?:no program that is known|(?<who>.*?)'
      r"(?:, a device's,)?) to (?<to>.*?)(?:, of no name)? "
      r'at (?<at>\d\d:\d\d): '): (m) =>
      tr('It fails for some connections ({what}): {why}', {
        ...m,
        'what': '${m['who'] ?? tr('unknown program')} → ${m['to']}, ${m['at']}'
      }),
  // What it asks is as a rule of its own.
  RegExp(r'''^(?<asks>\w+\('[^']*'\)): (?:rule "(?:[^"\\]|\\.)*": )?'''): (m) =>
      '${m['asks']}: ${m['why']}',
  RegExp(r'a rule goes by (?<name>".*?"), which is no exit and no lane'
      r'(?:; is it (?<near>".*?")\?)?'): (m) =>
      _sentences([
        tr('There is no server and no lane {name}.', _bare(m)),
        if (m['near'] case final near?)
          tr('Is it {name}?', {'name': _unquoted(near)}),
      ]),
  RegExp('there is no such category|a category is one word'): (_) =>
      tr('There is no such category.'),
  RegExp(r'^(?<what>".*") is not a domain name'): (m) =>
      tr('{what} is not a domain name.', _bare(m)),
  RegExp('a keyword is a run of characters without spaces'): (_) =>
      tr('A keyword has no spaces.'),
  RegExp(r'^(?<what>".*") is not a network'): (m) =>
      tr('{what} is not a network, as 203.0.113.0/24 is.', _bare(m)),
  RegExp(r'''there is no country (?<what>["'].*?["'])'''): (m) =>
      tr('There is no country {what}. One is two letters, as jp is.', _bare(m)),
  RegExp(r'^(?<what>".*") is no port'): (m) => tr(
      '{what} is no port. One is 22, several are 6881-6999, and * is any.',
      _bare(m)),
  RegExp(r'''^(?<what>".*") is not an address of a device's'''): (m) => tr(
      '{what} is not the address of a device, as 192.168.1.50 is.', _bare(m)),
  RegExp('a list at an address is fetched over https'): (_) =>
      tr('A list at an address is fetched over https.'),
  RegExp(r'open (?<path>.*?): (?:The system cannot find|no such file)'): (m) =>
      tr('There is no file {name}.',
          {'name': m['path']!.split(RegExp(r'[/\\]')).last}),
  RegExp(r'^(?<a>&&|\|\||!=) is (?<b>and|or|~=) in Lua'): (m) =>
      tr('{a} is {b} in Lua.', m),
  RegExp(r'^(?<name>\w+) is given, not set'): (m) =>
      tr('To compare {name} is ==.', m),
  RegExp(r'^(?<name>\w+) would be kept'): (m) =>
      tr('{name} needs local before it.', m),
  RegExp(r'^there is no (?<name>".*?") here: .* in quotes, (?<quoted>.*)'):
      (m) => tr(
          'There is no word {name}. A server or a lane is written in quotes: '
          '{quoted}.',
          {..._bare(m), 'quoted': m['quoted']}),
  RegExp(r'^there is no (?<name>".*?") here: it is (?<word>\w+), in small '
      'letters'): (m) =>
      tr('There is no word {name}. It is {word}, in lower case.', _bare(m)),
  RegExp(r'^there is no (?<name>".*?") here: is it (?<near>".*?")\?'): (m) =>
      _sentences([
        tr('There is no word {name}.', _bare(m)),
        tr('Is it {name}?', {'name': _unquoted(m['near']!)})
      ]),
  RegExp(r'^there is no (?<name>".*?") here; there are (?<words>.*)'): (m) =>
      tr('There is no word {name}. There are {words}.', {
        ..._bare(m),
        'words': m['words']!.replaceFirst(', and ', ', ')
      }),
  RegExp('^it is one condition'): (_) =>
      tr('It is one condition: two are joined by and, not by a comma.'),
  RegExp('^a quote is not closed'): (_) => tr('A quote is not closed.'),
  RegExp('^something is missing at its end'): (_) =>
      tr('Something is missing at the end.'),
  RegExp(r'what is meant by (?<what>.*)\?$'): (m) =>
      tr('What is meant by {what}?', m),
  RegExp('only a rule about who connects can have it asked'): (_) =>
      tr('Only a rule about who connects can ask first.'),
  RegExp('there is nobody here to ask'): (_) => tr('Nobody can be asked here.'),
  RegExp('^must be |^there is no kind of rule'): (_) => tr('It is not a rule.'),
  RegExp(r'(?<name>".*?") is what a rule already says, and cannot name a lane'):
      (m) => tr('{name} cannot name a lane.', _bare(m)),
  RegExp("a lane's name is|invalid key"): (_) =>
      tr('A lane\'s name has letters, digits, - and _, 32 at most.'),
  RegExp('^it says yes or no'): (_) =>
      tr('It says yes or no: choose a way for it.'),
  RegExp(r'^it says (?<name>".+?"), which is no exit'): (m) => tr(
      '{name} is no server and no lane that is written out in it.', _bare(m)),
  RegExp(r'^it says |^the \d+\. of what it says'): (_) =>
      tr('What it says is not where to go.'),
  // Of Lua, as it is saved.
  RegExp('^there is nothing in it'): (_) => tr('It is empty.'),
  RegExp('^else if is one word'): (_) => tr('Write elseif as one word.'),
  RegExp('^not is of what is right behind it'): (_) =>
      tr('not applies only to what follows it. Write ~= instead.'),
  RegExp(r'^a table of (?<n>\d+) is made anew'): (m) => tr(
      'A table of {n} is built for every connection. Put the names in a '
      'file, and use list(\'names.txt\').',
      m),
  RegExp(r'^(?<name>\w+) has to have what it asks about written out'): (m) =>
      tr('{name} needs its text written out: {name}(\'…\').', m),
  RegExp(r'^there is nothing \(nil\) of which (?<name>.*) could be taken'):
      (m) => tr('There is no value to take {name} from.', m),
  RegExp(r'^attempt to compare (?<a>\w+) with (?<b>\w+)'): (m) =>
      tr('{a} cannot be compared with {b}.', m),
  RegExp(r'^cannot perform (?<what>\w+) operation between (?<a>\w+) and '
      r'(?<b>\w+)'): (m) =>
      tr('{a} and {b} cannot be put together ({what}).', m),
  RegExp('^attempt to call a non-function'): (_) =>
      tr('What is called there is not a function.'),
  RegExp('^a pattern ends in %'): (_) => tr('A pattern cannot end in %.'),
  RegExp(r'^(?<what>%.|\(\)) (?:in a pattern|within \[ \]) is not there'):
      (m) => tr('{what} cannot be used in a pattern.', m),
  RegExp(r'^a \[ in a pattern has no \]'): (_) =>
      tr('A [ in the pattern has no ].'),
  RegExp(r"^the pattern '(?<what>.*)' cannot be read"): (m) =>
      tr('The pattern {what} cannot be read.', m),
  // Of a word, against something that it never is.
  RegExp(r'^(?<name>\w+) is a number: (?<n>\d+), without quotes'): (m) =>
      tr('{name} is a number: {n}, without quotes.', m),
  RegExp('^weekday is a number from'): (_) =>
      tr('weekday is a number from 1, Monday, to 7.'),
  RegExp(r'^(?<name>\w+) is a number from (?<from>\d+) to (?<to>\d+)'): (m) =>
      tr('{name} is a number from {from} to {to}.', m),
  RegExp(r'^(?<name>\w+) is true or false'): (m) =>
      tr('{name} is true or false. Write {name}, or not {name}.', m),
  RegExp(r'^(?<name>\w+) is a text, in quotes'): (m) =>
      tr('{name} is text, in quotes.', m),
  RegExp(r"^(?<name>\w+) is all in small letters: '(?<what>.*)'"): (m) =>
      tr('{name} is in lower case: {what}.', m),
  RegExp('^path has / between its parts'): (_) =>
      tr('path has / between its parts, on Windows too.'),
  RegExp("^app is the name of the program's file alone"): (_) =>
      tr('app is the file name alone. The whole path is path.'),
  RegExp("^time is as '07:30' is"): (_) => tr('time is written as \'07:30\'.'),
  RegExp(r"^(?<name>\w+) is one address; cidr\('(?<what>.*)'\)"): (m) =>
      tr('{name} is one address. For a network write cidr(\'{what}\').', m),
  RegExp('^device is one address; for a network'): (_) =>
      tr('device is one address. For a network add a rule of the kind '
          'Device.'),
  RegExp(r"^(?<name>\w+) is an address, as '"): (m) =>
      tr('{name} is an address, as 192.168.1.50.', m),
  RegExp('is as it is asked for, where a name of other letters'): (_) =>
      tr('A name in other letters is written as it is asked for, '
          'beginning with xn--.'),
  RegExp(r"^a [*] is nothing but that; suffix\('(?<what>.*)'\)"): (m) => tr(
      '* has no meaning here. For the name and all under it write '
      'suffix(\'{what}\').',
      m),
  RegExp('^host is a name alone'): (_) =>
      tr('host is the name alone, as www.example.com.'),
  RegExp(r"^site is '(?<site>.*?)' of that; host == '(?<what>.*?)'"): (m) => tr(
      'The site of that is {site}. For the name alone write host == '
      '\'{what}\'.',
      m),
  RegExp(r"^a [.] in a pattern is any character; suffix\('(?<what>.*)'\)"):
      (m) => tr(
          '. in a pattern is any character. For the name and all under it '
          'write suffix(\'{what}\').',
          m),
  RegExp('^port 53 is that of questions about names'): (_) =>
      tr('Port 53 is DNS, which yamabiko answers itself. Use a rule about '
          'names.'),
  // Of a script's scoreboard: the comments in it that say where one must go.
  RegExp(r'^(?<name>\w+)= is nothing that a connection is described by; there '
      r'are (?<words>.*)'): (m) =>
      tr('There is no {name}=. There are {words}.', m),
  RegExp(r'^(?<name>".*") is no exit and no lane'): (m) =>
      tr('There is no server and no lane {name}.', _bare(m)),
  RegExp('^where that goes is for its address to say'): (_) =>
      tr('Its address decides. Add addr=.'),
  RegExp(r'^that is to go by (?<want>.*?), and goes by (?<goes>.*?)'
      r'(?:, by the rule (?<rule>".*")(?:, line (?<n>\d+))?)?$'): (m) =>
      _sentences([
        tr('It should go by {want}, and goes by {goes}.',
            {'want': wayWord(m['want']!), 'goes': wayWord(m['goes']!)}),
        if (m['rule'] case final rule?)
          tr('That is by the rule {rule}.', {
            'rule': [
              _unquoted(rule),
              if (m['n'] != null) tr('line {n}', m)
            ].join(' · ')
          })
      ]),
  RegExp('^that is to go by (?<want>.*?), and '): (m) =>
      tr('It should go by {want}: {why}', {...m, 'want': wayWord(m['want']!)}),
  RegExp(r'^(?<what>\w+=\S*) is no (?:address|port|time|day)'): (m) =>
      tr('{what} is not valid.', m),
  RegExp('^host= or addr= says where to'): (_) =>
      tr('It needs host= or addr=.'),
  RegExp('^it waits for the first answer of a server'): (_) =>
      tr('A server has yet to answer.'),
  RegExp('^it goes round and round'): (_) =>
      tr('It goes round without an end.'),
  RegExp('^it is for its address to say'): (_) =>
      tr('Its address decides, and that is not known.'),
};
