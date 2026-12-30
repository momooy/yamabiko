// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// One's own machines: who is there, how far each is from each, and the ways
// from one out at another.

import 'dart:math';

import 'l10n.dart';

/// What the names of the network's machines end in, where an exit is one.
const insideSuffix = '.internal';

/// An exit that is a machine: which it is, and which it is by way of ('' for
/// none). Null for any other exit.
(String name, String by)? insideExit(String exit) {
  if (!exit.endsWith(insideSuffix)) return null;
  final name = exit.substring(0, exit.length - insideSuffix.length);
  final at = name.indexOf('>');
  return at < 0 ? (name, '') : (name.substring(at + 1), name.substring(0, at));
}

/// The exit that is the machine [name], by way of [by] if that is not ''.
String exitInside(String name, [String by = '']) =>
    '${by.isEmpty ? '' : '$by>'}$name$insideSuffix';

/// The exits a yamabiko has, each once. One of its configuration may be a
/// machine of the network as well: [machines] has its name there. Its own name
/// is for the way its link says then, and NAME.internal for whichever way the
/// network finds to the machine.
class Exits {
  final List<String> all;
  final Map<String, String> machines;
  const Exits([this.all = const [], this.machines = const {}]);

  /// The one of them that an exit is, however it is reached.
  String plain(String exit) {
    final name = insideExit(exit)?.$1;
    return name == null
        ? exit
        : machines.keys.where((e) => machines[e] == name).firstOrNull ??
            exitInside(name);
  }

  /// The machine that an exit is; null for one that is none.
  String? machine(String exit) => insideExit(exit)?.$1 ?? machines[exit];

  /// Whether there is none but machines: a yamabiko with those may go out by
  /// none of them, and is as its system has it then.
  bool get onlyInside => all.every((e) => insideExit(e) != null);

  /// How an exit is reached.
  static String how(String exit) => switch (insideExit(exit)) {
        null => tr('Non-stop'),
        (_, '') => tr('Automatic'),
        (_, final by) => tr('via {name}', {'name': by}),
      };

  /// An exit as it is said in a sentence.
  String words(String exit) {
    if (exit.isEmpty) return tr('Direct');
    final one = plain(exit), by = insideExit(exit)?.$2 ?? '';
    final name = one.contains('=') ? one.substring(0, one.indexOf('=')) : one;
    return by.isNotEmpty
        ? tr('{name} via {by}', {'name': name, 'by': by})
        : one == exit
            ? name
            : '$name · ${how(exit)}';
  }
}

/// One thing a key was given to: [what] on the machine [of] is ':PORT',
/// 'udp::PORT', 'ADDRESS:PORT' for what is behind it, or '*', to go out by it.
typedef Grant = ({String of, String what});

List<Grant> _grants(Object? of) => [
      for (final g in (of as List?) ?? const [])
        (of: '${(g as Map)['of'] ?? ''}', what: '${g['what'] ?? ''}')
    ];

/// The port of a [Grant.what] that is one of the machine's own; null for others.
int? grantPort(String what) =>
    what.startsWith(':') ? int.tryParse(what.substring(1)) : null;

/// A [Grant.what] as it is shown where nothing more is known of it.
String grantWords(String what) => what == '*'
    ? tr('Exit')
    : what.replaceFirst('udp::', 'UDP ').replaceFirst(RegExp('^:'), '');

/// How it is from one machine to another.
class Way {
  final double rttMs; // 0: the other end has measured it
  final double loss;
  final bool via; // there is none but by way of another
  final String by; // which, where that is known
  const Way(this.rttMs, this.loss, this.via, [this.by = '']);
}

class Machine {
  final String id, name, inside;
  final Set<String> can;
  final List<String> behind; // the networks the others reach by it
  final List<String> at; // where it is reached from outside
  final String runs; // its program and version, as it said last
  final int rank; // the how manyth it came
  final String by; // and by whose word, '' for the network's key

  /// It is somebody else's, let in to [only] some things.
  final bool guest;
  final List<Grant> only;
  final Map<String, Way> ways; // to those it has a session with, by their ids
  final String
      lost; // why this machine does not have it, as [lostWord] takes it
  const Machine(this.id, this.name,
      {this.inside = '',
      this.can = const {},
      this.behind = const [],
      this.at = const [],
      this.runs = '',
      this.rank = 0,
      this.by = '',
      this.guest = false,
      this.only = const [],
      this.ways = const {},
      this.lost = ''});

  static List<String> _list(Object? of) =>
      [for (final v in (of as List?) ?? const []) '$v'];

  factory Machine.fromJson(Map<String, dynamic> j) => Machine(
        '${j['id'] ?? ''}',
        '${j['name'] ?? ''}',
        inside: '${j['inside'] ?? ''}',
        can: '${j['can'] ?? ''}'.split(',').toSet(),
        behind: _list(j['behind']),
        at: _list(j['signed_at']),
        runs: '${j['runs'] ?? ''}',
        rank: (j['rank'] as num?)?.toInt() ?? 0,
        by: '${j['by'] ?? ''}',
        guest: j['guest'] == true,
        only: _grants(j['only']),
        ways: {
          for (final l in (j['links'] as List?) ?? const [])
            '${(l as Map)['to']}': Way(
                (l['rtt_ms'] as num?)?.toDouble() ?? 0,
                (l['loss'] as num?)?.toDouble() ?? 0,
                l['via'] == true,
                '${l['by'] ?? ''}')
        },
        lost: '${j['lost'] ?? ''}',
      );

  bool get relay => can.contains('relay');
  bool get exit => can.contains('exit');
}

/// Why a machine that is looked for is not had, as far as this one can tell:
/// null while it cannot.
String? lostWord(String why) => switch (why) {
      'network' => tr('No answer from the internet. The connection here may be '
          'down, or not let UDP through.'),
      'other' => tr('The other machine does not answer. Check that it is on '
          'and yamabiko runs there.'),
      'routers' => tr('The routers in between do not allow a direct '
          'connection. Turn on IPv6 at both ends, or add a server to the '
          'network.'),
      _ => null,
    };

/// A machine of somebody else's network, of which this one has a key to some.
class SharedMachine {
  final String name;
  final List<String> only; // as Grant.what
  final double rttMs; // 0: it is not reached
  const SharedMachine(this.name, this.only, this.rttMs);

  bool get exit => only.contains('*');
}

/// What somebody else has given this machine a key to: 'coming' until it has
/// been reached, 'in', 'out' once it was taken back, 'late' where the line was
/// good no longer, and 'off' with an [error].
class Share {
  final String id, state, error, lost;
  final List<SharedMachine> machines;
  const Share(this.id, this.state, this.error, this.machines, [this.lost = '']);

  factory Share.fromJson(Map<String, dynamic> j) => Share(
      '${j['id'] ?? ''}',
      '${j['state'] ?? ''}',
      '${j['error'] ?? ''}',
      [
        for (final m in (j['machines'] as List?) ?? const [])
          SharedMachine('${(m as Map)['name'] ?? ''}', Machine._list(m['only']),
              (m['rtt_ms'] as num?)?.toDouble() ?? 0)
      ],
      '${j['lost'] ?? ''}');
}

/// A way from one machine out at another: the machines on it after the first,
/// each with how far it is from the one before.
class Journey {
  /// The machine it is held to, '' where it is left to find its own way.
  final String by;
  final List<(String name, double ms)> legs;
  final double loss;
  const Journey(this.by, this.legs, this.loss);

  double get ms => legs.fold(0, (sum, l) => sum + l.$2);
}

/// An invitation nobody has come by yet: for a machine of one's own, or for a
/// [guest], to [only] some things.
class Invitation {
  final String id;
  final Set<String> can;
  final DateTime? until;
  final bool guest;
  final List<Grant> only;
  final String lost; // as a machine's, of who comes by it
  const Invitation(this.id, this.can, this.until,
      [this.guest = false, this.only = const [], this.lost = '']);
}

/// The network as a machine of it has it (GET /mesh).
class Machines {
  /// 'none' where there is no adapter to have one on, 'off', 'coming' from an
  /// invitation until another machine is reached, 'late' where that was good no
  /// longer, 'in', and 'out' once it was put out.
  final String state;
  final String self, error;
  final List<Machine> all; // this one, the nearest first, who is not there
  final Set<String> there; // the ids of those that are, guests among them
  final List<Machine> guests; // the machines of others, let in to some things
  final List<Invitation> invitations;
  final List<Share> shared; // what others have let this one in to
  final String? since;
  const Machines(this.state, this.self, this.error, this.all, this.there,
      this.guests, this.invitations, this.shared, this.since);

  factory Machines.fromJson(Map<String, dynamic> j) {
    final self = '${j['self'] ?? ''}';
    final all = [
      for (final n in (j['nodes'] as List?) ?? const [])
        if ((n as Map)['can'] != 'out')
          Machine.fromJson(n.cast<String, dynamic>())
    ];
    // Who is there is who this machine reaches, over however many others: a
    // machine that has gone leaves its last word behind, and that is of then.
    final by = {for (final m in all) m.id: m};
    final there = {if (by.containsKey(self)) self}, next = [...there];
    while (next.isNotEmpty) {
      for (final id in by[next.removeLast()]!.ways.keys) {
        if (by.containsKey(id) && there.add(id)) next.add(id);
      }
    }
    final guests = [
      for (final m in all)
        if (m.guest) m
    ];
    all.removeWhere((m) => m.guest);
    double far(Machine m) => m.id == self
        ? -1
        : !there.contains(m.id)
            ? double.infinity
            : _between(by[self], m)?.rttMs ?? 1e6;
    all.sort((a, b) {
      final c = far(a).compareTo(far(b));
      return c != 0 ? c : a.name.compareTo(b.name);
    });
    return Machines(
        '${j['state'] ?? 'off'}',
        self,
        '${j['error'] ?? ''}',
        all,
        there,
        guests,
        [
          for (final i in (j['invitations'] as List?) ?? const [])
            Invitation(
                '${(i as Map)['id']}',
                '${i['can'] ?? ''}'.split(',').toSet(),
                DateTime.tryParse('${i['until']}'),
                i['guest'] == true,
                _grants(i['only']),
                '${i['lost'] ?? ''}')
        ],
        [
          for (final s in (j['shared'] as List?) ?? const [])
            Share.fromJson((s as Map).cast<String, dynamic>())
        ],
        j['since'] as String?);
  }

  Machine? get here => all.where((m) => m.id == self).firstOrNull;

  /// Why none of the others is had, for a machine that has yet to come in.
  String get lost =>
      all.map((m) => m.lost).firstWhere((l) => l.isNotEmpty, orElse: () => '');

  /// Whether this machine may bring others in, and may change [m].
  bool get admits => here?.can.contains('admit') ?? false;
  bool changes(Machine m) => admits && m.rank > here!.rank;
  Machine? named(String name) => all.where((m) => m.name == name).firstOrNull;

  /// The way between two, of which one may have measured it alone.
  static Way? _between(Machine? a, Machine b) {
    final to = a?.ways[b.id], back = b.ways[a?.id];
    if (to == null || back == null) return to ?? back;
    return Way(max(to.rttMs, back.rttMs), max(to.loss, back.loss),
        to.via || back.via, to.by.isEmpty ? back.by : to.by);
  }

  Way? between(Machine a, Machine b) =>
      there.contains(a.id) && there.contains(b.id) ? _between(a, b) : null;

  /// How a machine is reached from this one by way of another, where it is.
  Machine? changeFor(Machine m) {
    final w = here == null ? null : between(here!, m);
    return w == null || !w.via || w.by.isEmpty ? null : named(w.by);
  }

  /// The ways there are from [from] out at [to]: the one it finds by itself,
  /// then those by way of each machine that hands on what others send, the
  /// quickest first.
  List<Journey> journeys(Machine from, Machine to) {
    final own = between(from, to);
    final by = own != null && own.via ? named(own.by) : null;
    final half = by == null ? null : between(from, by);
    return [
      Journey(
          '',
          [
            if (own != null && half != null) ...[
              (by!.name, half.rttMs),
              (to.name, max(0, own.rttMs - half.rttMs)),
            ] else
              (to.name, own?.rttMs ?? 0),
          ],
          own?.loss ?? 0),
      ...[
        for (final m in all)
          if (m.relay && m.id != from.id && m.id != to.id)
            if ((between(from, m), between(m, to)) case (final a?, final b?)
                when !a.via && !b.via && a.rttMs > 0 && b.rttMs > 0)
              Journey(m.name, [(m.name, a.rttMs), (to.name, b.rttMs)],
                  1 - (1 - a.loss) * (1 - b.loss))
      ]..sort((a, b) => a.ms.compareTo(b.ms)),
    ];
  }
}
