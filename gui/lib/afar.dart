// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What a server of the network answers, asked by way of the yamabiko here
// (/at/NAME/v1/...).

import 'dart:convert';

import 'flowspage.dart';
import 'l10n.dart';
import 'logs.dart';
import 'machines.dart';
import 'main.dart';

/// A machine's program, as it says itself.
class About {
  final String program, version, system;
  final DateTime? began;
  final String out; // where its clients go out, as an exit; '' where it stands
  final bool outThere; // and whether that can be reached just now
  final bool onTrial; // it goes back to what it was unless it is told to stay
  const About(this.program, this.version, this.system, this.began, this.out,
      this.outThere, this.onTrial);

  bool get server => program != 'yamabiko';

  factory About.fromJson(Map<String, dynamic> j) => About(
      '${j['program'] ?? ''}',
      '${j['version'] ?? ''}',
      '${j['system'] ?? ''}',
      DateTime.tryParse('${j['began']}'),
      '${j['out'] ?? ''}'.isEmpty ? '' : '${j['out']}$insideSuffix',
      j['out_is_there'] != false,
      j['on_trial'] == true);
}

/// One of the things a server is set to.
class ServerSetting {
  final String name, value, usual, usage;
  final bool onOff;
  final String fixed; // why it cannot be set from here, if it cannot
  const ServerSetting(
      this.name, this.value, this.usual, this.usage, this.onOff, this.fixed);

  factory ServerSetting.fromJson(Map<String, dynamic> j) => ServerSetting(
      '${j['name']}',
      '${j['value'] ?? ''}',
      '${j['default'] ?? ''}',
      '${j['usage'] ?? ''}',
      j['bool'] == true,
      '${j['fixed'] ?? ''}');
}

/// Who a server serves: a client with a password of its own, or a machine.
class Client {
  final String name;
  final bool machine;
  final int sessions, flows, up, down;
  const Client(
      this.name, this.machine, this.sessions, this.flows, this.up, this.down);

  /// The machines of the network are among a server's clients as "node ID". The
  /// name is null for one that is not in [net]: an invitation, or one put out.
  static (String? name, bool machine) told(String name, Machines net) {
    const node = 'node ';
    if (!name.startsWith(node)) return (name, false);
    final id = name.substring(node.length);
    return (net.all.where((m) => m.id == id).firstOrNull?.name, true);
  }
}

/// A machine does not let this one see to it.
class NotManaged implements Exception {
  const NotManaged();
  @override
  String toString() => tr('Cannot be managed from this machine.');
}

extension ServerApi on Api {
  Future<dynamic> _json(String method, String path,
      {Object? body, Duration wait = const Duration(seconds: 12)}) async {
    final (code, said) = await send(method, path, body: body, wait: wait);
    if (code == 403) throw const NotManaged();
    if (code != 200) throw _why(code, said);
    return said.isEmpty ? null : jsonDecode(said);
  }

  /// A server says what is wrong in JSON, and what is on the way to it in words.
  static String _why(int code, String said) {
    try {
      return '${(jsonDecode(said) as Map)['error']}';
    } catch (_) {
      return said.trim().isEmpty ? 'HTTP $code' : said.trim();
    }
  }

  /// What it is.
  Future<About> about() async =>
      About.fromJson(await _json('GET', '/v1/about') as Map<String, dynamic>);

  /// The newest release, and whether that is newer than what runs there. Null of
  /// one that cannot become another by itself: a phone's, or one too old for it.
  Future<(String release, bool newer)?> newest() async {
    final (code, said) =
        await send('GET', '/v1/update', wait: const Duration(seconds: 20));
    if (code == 403 || code == 404) return null;
    if (code != 200) throw _why(code, said);
    final j = jsonDecode(said) as Map;
    return ('${j['release'] ?? ''}', j['newer'] == true);
  }

  /// Has it become that ('' if it is). Another machine is it by the time of the
  /// answer. This one begins anew as it right after, for so long unless it is
  /// told to stay ([keep]).
  Future<(String release, Duration trial)> update() async {
    final j = await _json('POST', afar ? '/update' : '/v1/update',
        wait: const Duration(minutes: 20)) as Map;
    return (
      '${j['release'] ?? ''}',
      Duration(milliseconds: (j['trial_ms'] as num?)?.toInt() ?? 0)
    );
  }

  Future<void> keep() => _json('POST', '/v1/settings/keep');

  /// What it is set to, and why nothing of it can be changed if so.
  Future<(List<ServerSetting>, String)> serverSettings() async {
    final j = await _json('GET', '/v1/settings') as Map<String, dynamic>;
    return (
      [
        for (final s in (j['settings'] as List?) ?? const [])
          ServerSetting.fromJson((s as Map).cast<String, dynamic>())
      ],
      '${j['fixed'] ?? ''}'
    );
  }

  /// Sets it to [changes], null for what it would be without; over once it has
  /// been reached again with them. False: by way of another machine alone.
  Future<bool> setServer(Map<String, String?> changes) async =>
      (await _json('POST', '/set',
          body: changes,
          wait: const Duration(seconds: 100)) as Map?)?['straight'] !=
      false;

  /// Has its clients go out at [exit], '' for where it stands.
  Future<void> clientsOut(String exit) => _json('POST', '/v1/out', body: {
        'out': exit.isEmpty
            ? ''
            : exit.substring(0, exit.length - insideSuffix.length)
      });

  /// Has it begin again, and waits for it to be there.
  Future<void> beginAgain() async {
    final was = (await about()).began;
    await _json('POST', '/v1/restart');
    for (final end = DateTime.now().add(const Duration(seconds: 30));;) {
      await Future<void>.delayed(const Duration(milliseconds: 500));
      try {
        if ((await about()).began != was) return;
      } catch (_) {
        if (DateTime.now().isAfter(end)) rethrow;
      }
    }
  }

  Future<List<Client>> clients(Machines net) async {
    int n(Object? v) => (v as num?)?.toInt() ?? 0;
    return [
      for (final u in await _json('GET', '/v1/users') as List)
        if (Client.told('${(u as Map)['name']}', net)
            case (final name?, final machine))
          Client(name, machine, n(u['sessions']), n(u['flows']),
              n(u['bytes_from_client']), n(u['bytes_to_client']))
    ];
  }

  /// What it has open for each of them, in the shape of this machine's own.
  Future<FlowPage> clientFlows(Machines net, String out) async =>
      FlowPage(DateTime.now().millisecondsSinceEpoch, [
        for (final f in await _json('GET', '/v1/flows') as List)
          _flow((f as Map).cast<String, dynamic>(), net, out)
      ]);

  static Flow _flow(Map<String, dynamic> f, Machines net, String out) {
    final (whose, machine) = Client.told('${f['user']}', net);
    final to = '${f['to']}';
    final cut = to.lastIndexOf(':');
    final host = cut < 0 ? to : to.substring(0, cut);
    return Flow(
        id: '${f['user']} ${f['kind']} $to ${f['opened']}',
        app: whose ?? '',
        name: host,
        site: host,
        addr: to,
        exit: machine ? '' : out, // a machine has chosen this one to go out at
        counted: true,
        up: (f['bytes_from_client'] as num?)?.toInt() ?? 0,
        down: (f['bytes_to_client'] as num?)?.toInt() ?? 0);
  }

  Future<LogPage> serverLogs(int after, {bool wait = false}) async =>
      LogPage.fromJson(await _json(
          'GET', '/v1/logs?after=$after${wait ? '&wait=1' : ''}',
          wait: wait ? const Duration(hours: 1) : const Duration(seconds: 12)));

  /// Runs the server's own program there with [args], and gives what it says
  /// as it says it. Who stops listening stops it.
  Stream<String> run(List<String> args) async* {
    final r = await stream('POST', '/v1/run', body: {'args': args});
    if (r.statusCode != 200) {
      throw _why(r.statusCode, await r.stream.bytesToString());
    }
    yield* r.stream.transform(const Utf8Decoder(allowMalformed: true));
  }
}

/// A command line as a person types it, taken apart: by its spaces, but for
/// what is between quotes.
List<String> words(String line) => [
      for (final m
          in RegExp(r'''(?:[^\s"']+|"[^"]*"|'[^']*')+''').allMatches(line))
        m[0]!.replaceAllMapped(
            RegExp(r'''"([^"]*)"|'([^']*)' '''.trim()), (q) => q[1] ?? q[2]!)
    ];
