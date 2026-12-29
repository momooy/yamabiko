// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// yamabiko — Flutter control panel for the tsubasa client (yamabiko-core).
//
// A thin UI over yamabiko-core's local HTTP control API:
//   GET  /status              -> { active, exits[], stats{...} }
//   POST /switch?exit=NAME      -> seamless exit switch, returns new status
//   GET  /config/fields        -> structured config JSON (for the form)
//   POST /config/fields (json)  -> compose + persist TOML (password preserved)
//   GET  /config               -> raw TOML  | POST /config (toml) -> save raw
//   GET/POST/DELETE /socks/keys -> the keys of devices | GET /socks/qr -> PNG
// The core owns the TUN + routing (runs elevated); this app only drives it.
// Override the core address with --dart-define=YAMABIKO_CONTROL=http://host:port.

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:material_ui/material_ui.dart';
import 'package:flutter/foundation.dart' show listEquals;
import 'package:flutter/services.dart' show SystemUiOverlayStyle, rootBundle;
import 'package:http/http.dart' as http;
import 'package:http/io_client.dart';
import 'package:launch_at_startup/launch_at_startup.dart';
import 'package:tray_manager/tray_manager.dart';
import 'package:window_manager/window_manager.dart';

import 'afar.dart';
import 'core.dart';
import 'devicespage.dart';
import 'editing.dart';
import 'firststart.dart';
import 'flowspage.dart';
import 'follow.dart';
import 'joining.dart' show isInvitation;
import 'journeys.dart';
import 'l10n.dart';
import 'logs.dart';
import 'machines.dart';
import 'machinespage.dart';
import 'namespage.dart';
import 'phone.dart';
import 'rail.dart';
import 'serverpage.dart';
import 'settingspage.dart';
import 'theme.dart';
import 'updating.dart';
import 'windowbar.dart';

export 'settingspage.dart' show SettingsView;

const String _controlGiven = String.fromEnvironment('YAMABIKO_CONTROL');

/// yamabiko, asked where YAMABIKO_CONTROL says, or where the configuration it
/// runs with does ([launcher]; without one, that beside the panel).
Api _asked(CoreLauncher? launcher) {
  if (_controlGiven.isNotEmpty) {
    return Api.at(_controlGiven, launcher: launcher);
  }
  final l = launcher ?? CoreLauncher.beside();
  return Api.at(l.control() ?? 'http://127.0.0.1:9301',
      beside: l.socket, launcher: launcher);
}

bool get _desktop => Platform.isWindows || Platform.isLinux || Platform.isMacOS;
bool _desktopReady = false;

/// The window's controls, once the system title bar has been taken off: the
/// panel's top bar is then the title bar. Null where the system keeps its own.
WindowControls? appWindow;
final ValueNotifier<bool> _windowMaximized = ValueNotifier<bool>(false);
final ValueNotifier<bool> _lights = ValueNotifier<bool>(true);

WindowControls _realWindow() => WindowControls(
      minimize: () => windowManager.minimize().ignore(),
      toggleMaximize: () async {
        if (await windowManager.isMaximized()) {
          await windowManager.unmaximize();
        } else {
          await windowManager.maximize();
        }
      },
      close: () => windowManager.close().ignore(),
      startDrag: () => windowManager.startDragging().ignore(),
      maximized: _windowMaximized,
      lights: Platform.isMacOS ? _lights : null,
    );

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await loadPanelVersion();
  if (onPhone) {
    final l = await phoneLauncher(); // says where the look is kept too
    look.value = const Look(0, null);
    await loadLook();
    await loadLang(orElse: systemLang());
    return runApp(YamabikoApp(
        home: HomeShell(
            api: Api('http://localhost', client: PhoneClient(), launcher: l),
            launcher: l)));
  }
  await loadLook();
  await loadLang();
  if (_desktop) {
    try {
      await windowManager.ensureInitialized();
      try {
        // No title bar of the system's: the bar across the top of the panel
        // moves the window and has its buttons (windowbar.dart). A Mac's
        // window is made so.
        if (Platform.isMacOS) {
          _lights.value = !await windowManager.isFullScreen();
        } else {
          await windowManager.setTitleBarStyle(TitleBarStyle.hidden);
        }
        _windowMaximized.value = await windowManager.isMaximized();
        appWindow = _realWindow();
      } catch (_) {/* the system's title bar stays */}
      try {
        launchAtStartup.setup(
            appName: 'yamabiko', appPath: Platform.resolvedExecutable);
      } catch (_) {/* startup integration is optional */}
      if (await _setupTray()) {
        await windowManager
            .setPreventClose(true); // close button -> hide to tray
        _desktopReady = true;
        // The tray's menu is the system's, outside the widget tree: it is
        // written again in the new language.
        lang.addListener(() => rebuildTrayMenu().ignore());
      }
    } catch (_) {
      /* run as a normal window if desktop integration is unavailable */
    }
  }
  runApp(const YamabikoApp());
}

// _setupTray installs the system-tray icon + menu (Show / Run at startup / Quit).
Future<bool> _setupTray() async {
  try {
    // A Mac's menu bar takes a picture, not an icon file.
    await trayManager
        .setIcon(Platform.isMacOS ? 'assets/mark.png' : 'assets/tray.ico');
    await trayManager.setToolTip('yamabiko');
    await rebuildTrayMenu();
    return true;
  } catch (_) {
    return false;
  }
}

Future<void> rebuildTrayMenu() async {
  var startup = false;
  try {
    startup = await launchAtStartup.isEnabled();
  } catch (_) {}
  await trayManager.setContextMenu(Menu(items: [
    MenuItem(key: 'show', label: tr('Show')),
    MenuItem.separator(),
    // On a Mac starting with the system is the system's to set (Login
    // Items): the plugin's way needs code of its own in the runner.
    if (!Platform.isMacOS) ...[
      MenuItem.checkbox(
          key: 'startup', label: tr('Run at startup'), checked: startup),
      MenuItem.separator(),
    ],
    MenuItem(key: 'quit', label: tr('Quit')),
  ]));
}

/// A page that is moved puts a phone's keyboard away.
class _Scrolls extends MaterialScrollBehavior {
  const _Scrolls();
  @override
  ScrollViewKeyboardDismissBehavior getKeyboardDismissBehavior(
          BuildContext context) =>
      onPhone
          ? ScrollViewKeyboardDismissBehavior.onDrag
          : ScrollViewKeyboardDismissBehavior.manual;
}

class YamabikoApp extends StatelessWidget {
  /// The page the app opens on; the panel itself unless a test supplies one
  /// that talks to a core of its own.
  final Widget? home;
  const YamabikoApp({super.key, this.home});
  @override
  Widget build(BuildContext context) {
    // A new line colour or night service comes through the theme; a new
    // language through LangScope, which rebuilds everything under it.
    return LangScope(
      child: ValueListenableBuilder<Look>(
        valueListenable: look,
        builder: (context, l, _) => MaterialApp(
          title: 'yamabiko',
          scrollBehavior: const _Scrolls(),
          debugShowCheckedModeBanner: false,
          theme: buildTheme(Look(l.line, l.night ?? false)),
          darkTheme: buildTheme(Look(l.line, l.night ?? true)),
          // The timetables have no room for the letters that a phone has for the few.
          builder: (context, app) => onPhone
              ? MediaQuery.withClampedTextScaling(
                  maxScaleFactor: 1.36, child: app!)
              : app!,
          home: OnScreen(child: home ?? HomeShell(window: appWindow)),
        ),
      ),
    );
  }
}

// ---------------------------------------------------------------------------
// API client
// ---------------------------------------------------------------------------

class Api {
  final String base;

  /// Where it is asked, as a person would say it.
  final String address;

  /// Another machine's: what its yamabiko reads when it starts it begins again
  /// with at once, and goes back from if it cannot be reached then.
  final bool afar;

  /// What reads the configuration while no yamabiko runs that would say it.
  final CoreLauncher? launcher;
  final http.Client _client;
  Api(this.base,
      {http.Client? client, String? address, this.afar = false, this.launcher})
      : _client = client ?? http.Client(),
        address = address ?? base.replaceFirst(RegExp(r'^https?://'), '');

  /// The core at [address]: `unix:PATH`, a socket file, or `http://ADDRESS`.
  /// There anybody on this machine can ask, and it only tells: what the panel
  /// does goes by the socket file [beside] the configuration, which one up to
  /// 313.05 does not have.
  factory Api.at(String address, {String? beside, CoreLauncher? launcher}) {
    final only = address.startsWith('unix:');
    final path = only ? address.substring(5) : beside;
    if (path == null) return Api(address, launcher: launcher);
    Future<Socket> connect(Uri uri) async {
      try {
        return await Socket.connect(
            InternetAddress(path, type: InternetAddressType.unix), 0);
      } catch (_) {
        if (only) rethrow;
        return Socket.connect(uri.host, uri.port);
      }
    }

    return Api(only ? 'http://localhost' : address,
        address: only ? address : null,
        launcher: launcher,
        client: IOClient(HttpClient()
          ..connectionFactory = (uri, proxyHost, proxyPort) async =>
              ConnectionTask.fromSocket(connect(uri), () {})));
  }

  void close() => _client.close();

  /// The same of another machine of the network, asked by way of this one. It
  /// is over with this one, and not closed itself.
  Api of(String machine) =>
      Api('$base/at/$machine', client: _client, address: machine, afar: true);

  /// Asks [path], and gives the answer as it comes.
  Future<http.StreamedResponse> stream(String method, String path,
      {Object? body}) {
    final r = http.Request(method, Uri.parse('$base$path'));
    if (body != null) {
      r.headers['Content-Type'] = 'application/json';
      r.body = jsonEncode(body);
    }
    return _client.send(r).within();
  }

  /// The same, whole: the status, and what was said.
  Future<(int, String)> send(String method, String path,
          {Object? body, Duration wait = const Duration(seconds: 12)}) =>
      Future(() async {
        final r = await stream(method, path, body: body);
        return (r.statusCode, await r.stream.bytesToString());
      }).within(wait);

  /// The machines of this one's network (GET /mesh).
  Future<Machines> machines([String? since]) async =>
      Machines.fromJson(await _news('/mesh', since));

  /// What yamabiko has at [path], or, to a question that is to [wait], once it
  /// has something else, however long that takes.
  Future<Map<String, dynamic>> _see(String path, bool wait) async {
    final asked = _client.get(Uri.parse('$base$path'));
    final r = await asked.within(wait ? null : const Duration(seconds: 5));
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode} ${r.body}'.trim();
    return jsonDecode(r.body) as Map<String, dynamic>;
  }

  /// The same, of what gives its answers a mark: [since] is that of the last.
  Future<Map<String, dynamic>> _news(String path, String? since) =>
      _see(since == null ? path : '$path?since=$since', since != null);

  Future<Status> status([String? since]) async =>
      Status.fromJson(await _news('/status', since));

  /// Moves to [name], an exit or a node, without a restart: the core reaches
  /// it beside the one in use and moves only once it answers (up to 20 s). For
  /// '', no exit, it begins anew, and is waited for.
  Future<Status> switchExit(String name) async {
    final r = await _client
        .post(Uri.parse('$base/switch?exit=${Uri.encodeQueryComponent(name)}'))
        .within(const Duration(seconds: 35));
    if (r.statusCode == 202 && name.isEmpty) {
      for (var tries = 0;; tries++) {
        await Future<void>.delayed(const Duration(milliseconds: 300));
        try {
          final s = await status();
          if (s.active.isEmpty) return s;
          if (tries > 60) throw r.body.trim();
        } catch (_) {
          if (tries > 60) rethrow;
        }
      }
    }
    if (r.statusCode == 202) throw RestartNeeded(r.body.trim());
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return Status.fromJson(jsonDecode(r.body) as Map<String, dynamic>);
  }

  /// Sets [lane] to the node [exit], without a restart: its new connections
  /// go there once the node answers, and nothing changes if it does not.
  Future<Status> switchLane(String lane, String exit) async {
    final r = await _client
        .post(Uri.parse('$base/switch?exit=${Uri.encodeQueryComponent(exit)}'
            '&lane=${Uri.encodeQueryComponent(lane)}'))
        .within(const Duration(seconds: 35));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return Status.fromJson(jsonDecode(r.body) as Map<String, dynamic>);
  }

  /// Records [name], a node in the configuration that the running yamabiko
  /// cannot move to, as the one it starts on. Returns what the core said.
  Future<String> startOn(String name) async {
    final r = await _client
        .post(Uri.parse('$base/switch?exit=${Uri.encodeQueryComponent(name)}'))
        .within(const Duration(seconds: 10));
    if (r.statusCode != 202) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return r.body.trim();
  }

  Future<Map<String, dynamic>> getFields() async {
    final http.Response r;
    try {
      r = await _client
          .get(Uri.parse('$base/config/fields'))
          .within(const Duration(seconds: 5));
    } on NoContact {
      if (launcher == null) rethrow;
      return launcher!.fields();
    }
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode} ${r.body}';
    return jsonDecode(r.body) as Map<String, dynamic>;
  }

  /// Writes the configuration. [anew]: what is changed is read when yamabiko
  /// starts.
  Future<String> saveFields(Map<String, dynamic> f, {bool anew = false}) async {
    if (anew && afar) {
      final (code, said) = await send('POST', '/set',
          body: f, wait: const Duration(seconds: 100));
      if (code != 200) throw said.trim().isEmpty ? 'HTTP $code' : said.trim();
      return tr('Saved and in effect.');
    }
    final r = await _client
        .post(Uri.parse('$base/config/fields'),
            headers: {'Content-Type': 'application/json'}, body: jsonEncode(f))
        .within(const Duration(seconds: 60)); // it is in effect by then
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return r.body.trim();
  }

  Future<String> getRaw() async {
    final http.Response r;
    try {
      r = await _client
          .get(Uri.parse('$base/config'))
          .within(const Duration(seconds: 5));
    } on NoContact {
      if (launcher == null) rethrow;
      return launcher!.text();
    }
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode}';
    return r.body;
  }

  Future<String> saveRaw(String toml) async {
    final r = await _client
        .post(Uri.parse('$base/config'),
            headers: {'Content-Type': 'text/plain'}, body: toml)
        .within(const Duration(seconds: 60));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return r.body.trim();
  }

  Future<String> importSubscription(String url) async {
    final r = await _client
        .post(Uri.parse(
            '$base/subscription?url=${Uri.encodeQueryComponent(url)}'))
        .within(const Duration(seconds: 20));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return r.body.trim();
  }

  /// What is under way (GET /flows).
  Future<FlowPage> flows([String? since]) async =>
      FlowPage.fromJson(await _news('/flows', since));

  /// Closes the connections to [name] and to what is under it, so that who had
  /// them opens others.
  Future<void> cutFlows(String name) async {
    final r = await _client
        .post(
            Uri.parse('$base/flows/cut?name=${Uri.encodeQueryComponent(name)}'))
        .within(const Duration(seconds: 5));
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode} ${r.body}';
  }

  Future<List<dynamic>> connections() async {
    final r = await _client
        .get(Uri.parse('$base/connections'))
        .within(const Duration(seconds: 5));
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode}';
    return (jsonDecode(r.body) as List?) ?? const [];
  }

  /// Asks yamabiko to stop, as an interrupt would; it puts the routes back
  /// and exits.
  Future<void> quit() async {
    final r = await _client
        .post(Uri.parse('$base/quit'))
        .within(const Duration(seconds: 5));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
  }

  /// Whether yamabiko, a service of the system, starts with it.
  Future<void> startWithSystem(bool yes) async {
    final r = await _client
        .post(Uri.parse('$base/service?auto=${yes ? 1 : 0}'))
        .within(const Duration(seconds: 5));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
  }

  /// Which way names have been going, and why (GET /names).
  Future<NamesReport> names([String? since]) async =>
      NamesReport.fromJson(await _news('/names', since));

  /// Which way a name would go, asking nobody (GET /names/try).
  Future<(String, String)> tryName(String name) async {
    final r = await _client
        .get(
            Uri.parse('$base/names/try?name=${Uri.encodeQueryComponent(name)}'))
        .within(const Duration(seconds: 5));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    final j = jsonDecode(r.body) as Map<String, dynamic>;
    return ('${j['verdict'] ?? ''}', '${j['by'] ?? ''}');
  }

  /// The lines yamabiko logged after the one numbered [after],
  /// [wait]ing for the first where there is none yet.
  Future<LogPage> logs(int after, {bool wait = false}) async =>
      LogPage.fromJson(await _see(
          wait ? '/logs?wait&after=$after' : '/logs?after=$after', wait));

  /// The keys devices give at the SOCKS5 entry (GET /socks/keys).
  Future<DeviceKeys> socksKeys([String? since]) async =>
      DeviceKeys.fromJson(await _news('/socks/keys', since));

  /// Makes a key [name], or revokes it, and gives the keys there are then.
  Future<DeviceKeys> setKey(String name, {required bool revoke}) async {
    final uri =
        Uri.parse('$base/socks/keys?name=${Uri.encodeQueryComponent(name)}');
    final r = await (revoke ? _client.delete(uri) : _client.post(uri))
        .within(const Duration(seconds: 8));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return DeviceKeys.fromJson(jsonDecode(r.body) as Map<String, dynamic>);
  }

  /// [text] as a QR code, a PNG (POST /qr).
  Future<Uint8List> qr(String text) async {
    final r = await _client
        .post(Uri.parse('$base/qr'), body: text)
        .within(const Duration(seconds: 8));
    if (r.statusCode != 200) throw r.body.trim();
    return r.bodyBytes;
  }

  /// The [link]-th link of the key [name] as a QR code, a PNG (GET /socks/qr).
  Future<Uint8List> socksQr(String name, int link) async {
    final r = await _client
        .get(Uri.parse(
            '$base/socks/qr?name=${Uri.encodeQueryComponent(name)}&i=$link'))
        .within(const Duration(seconds: 8));
    if (r.statusCode != 200) {
      throw r.body.trim().isEmpty ? 'HTTP ${r.statusCode}' : r.body.trim();
    }
    return r.bodyBytes;
  }

  Future<List<dynamic>> testNodes() async {
    final r = await _client
        .get(Uri.parse('$base/nodes'))
        .within(const Duration(seconds: 10));
    if (r.statusCode != 200) throw 'HTTP ${r.statusCode} ${r.body}';
    return (jsonDecode(r.body) as List?) ?? const [];
  }
}

/// A question had no answer in the time it was given.
class NoAnswer implements Exception {
  const NoAnswer();
  @override
  String toString() => tr('no answer');
}

/// There was no yamabiko to ask, or it went away before it had answered.
class NoContact implements Exception {
  /// What the system says of it.
  final String why;
  const NoContact(this.why);
  @override
  String toString() => tr('yamabiko does not answer');
}

extension _Within<T> on Future<T> {
  /// What is answered, within [time] if that is given; what else becomes of a
  /// question is for a person to read.
  Future<T> within([Duration? time]) async {
    try {
      return await (time == null ? this : timeout(time));
    } on TimeoutException {
      throw const NoAnswer();
    } on http.ClientException catch (e) {
      throw NoContact(e.message);
    }
  }
}

/// A core too old to move between nodes without a restart said so.
class RestartNeeded implements Exception {
  final String note;
  RestartNeeded(this.note);
}

/// The panel's own version, or empty when it could not be read.
String panelVersion = '';

/// Reads [panelVersion] from pubspec.yaml, an asset of the panel's: a release
/// 300.04 is 300.4.0 there.
Future<void> loadPanelVersion() async {
  try {
    final m = RegExp(r'^version: (\d+)\.(\d+)', multiLine: true)
        .firstMatch(await rootBundle.loadString('pubspec.yaml'));
    if (m != null) panelVersion = '${m[1]}.${m[2]!.padLeft(2, '0')}';
  } catch (_) {/* the panel does without */}
}

class Status {
  final String active;

  /// The version of the yamabiko that answered.
  final String version;
  final Exits exits;
  final Map<String, dynamic> stats;
  final List<dynamic> hops;
  final List<Track> tracks; // the session's paths, when it has more than one

  /// Exits or nodes moved from whose connections are finishing there.
  final Map<String, int> finishing;

  /// What the move that answered with this status did (POST /switch).
  final Map<String, dynamic>? moved;

  /// The server that is to answer before anything goes through the tunnel,
  /// and what came of the last try; null once one has.
  final (String name, String problem)? waiting;

  /// Whether yamabiko starts with the system, where it is a service of it.
  final bool? withSystem;

  /// What has been saved and is not in effect: the settings that wait for
  /// yamabiko to start again, and why others could not be had. Null of one
  /// that takes all of them when it starts, up to 313.05.
  final ({List<String> restart, String problem})? settings;

  /// The mark of this answer: a question with it is answered with the next.
  final String? since;

  /// The lanes of the configuration, each set to a node of its own.
  final List<Lane> lanes;

  /// The servers a client runs for, the one in use first, each with its
  /// session's paths. A core that reports none has the one in use and
  /// [tracks].
  final List<ServerRun> servers;
  Status(this.active, this.exits, this.stats, this.hops,
      [this.tracks = const [],
      this.finishing = const {},
      this.moved,
      this.lanes = const [],
      List<ServerRun>? servers,
      this.version = '',
      this.waiting,
      this.withSystem,
      int? score,
      this.since,
      this.settings])
      : servers = servers ??
            [
              if (tracks.isNotEmpty)
                ServerRun(
                    name: exitParts(active).$1,
                    inUse: true,
                    rttMs: _i(stats['min_rtt_ms']),
                    score: score,
                    tracks: tracks)
            ];

  /// Whether the board of tracks says more than the rest of the page: more
  /// than one server, a server with more than one track, or a score.
  bool get timetabled =>
      servers.length > 1 ||
      servers.any((s) => s.tracks.length > 1 || s.score != null);

  /// The application's bytes through the tunnel since the core started.
  int get bytesUp => _i(stats['bytes_up']);
  int get bytesDown => _i(stats['bytes_down']);

  /// The session has moved to its post-quantum keys.
  bool get secured => stats['secured'] == true;

  factory Status.fromJson(Map<String, dynamic> j) {
    final stats = (j['stats'] as Map<String, dynamic>?) ?? <String, dynamic>{};
    return Status(
      (j['active'] as String?) ?? '',
      Exits(((j['exits'] as List?) ?? const []).map((e) => '$e').toList(), {
        for (final e in ((j['machines'] as Map?) ?? const {}).entries)
          '${e.key}': '${e.value}'
      }),
      stats,
      (stats['hops'] as List?) ?? const [],
      ((j['paths'] as List?) ?? const [])
          .map((e) => Track.fromJson((e as Map).cast<String, dynamic>()))
          .toList(),
      {
        for (final f in ((j['finishing'] as List?) ?? const []))
          if (f is Map && f['name'] is String)
            f['name'] as String: (f['connections'] as num?)?.toInt() ?? 0,
      },
      (j['moved'] as Map?)?.cast<String, dynamic>(),
      ((j['lanes'] as List?) ?? const [])
          .map((e) => Lane.fromJson((e as Map).cast<String, dynamic>()))
          .toList(),
      j['servers'] is List
          ? (j['servers'] as List)
              .map(
                  (e) => ServerRun.fromJson((e as Map).cast<String, dynamic>()))
              .toList()
          : null,
      (j['version'] as String?) ?? '',
      switch (j['waiting']) {
        {'name': final String name} && final Map m => (
            name,
            '${m['problem'] ?? ''}'
          ),
        _ => null,
      },
      switch (j['service']) { {'auto': final bool auto} => auto, _ => null },
      (j['score'] as num?)?.toInt(),
      j['since'] as String?,
      switch (j['settings']) {
        {'restart': final List restart} && final Map m => (
            restart: [for (final k in restart) '$k'],
            problem: '${m['problem'] ?? ''}'
          ),
        _ => null,
      },
    );
  }
}

/// What came of a save, from what the core says of it.
String saidOfSave(String note) {
  if (note.isEmpty) return tr('Saved.');
  if (!note.contains(': in effect')) return note;
  return note.contains(': in effect, but') || note.contains('; not as saved')
      ? tr('Saved.') // a notice says the rest (Status.settings)
      : tr('Saved and in effect.');
}

/// A time the core wrote (RFC 3339) as this machine's date and time of day, or
/// "never" when there is none to read.
String whenText(String rfc3339) {
  final t = DateTime.tryParse(rfc3339)?.toLocal();
  if (t == null) return tr('never');
  String two(int v) => v.toString().padLeft(2, '0');
  return '${t.year}-${two(t.month)}-${two(t.day)} ${two(t.hour)}:${two(t.minute)}';
}

double _d(dynamic v) => (v as num?)?.toDouble() ?? 0;
int _i(dynamic v) => (v as num?)?.toInt() ?? 0;

// ---------------------------------------------------------------------------
// Shell with navigation
// ---------------------------------------------------------------------------

class HomeShell extends StatefulWidget {
  /// The core to talk to; the one at [controlBase] unless a test supplies its own.
  final Api? api;

  /// The clock rates are measured by; a test supplies one it can move.
  final DateTime Function() now;

  /// yamabiko itself, when it is installed beside the panel and can be started
  /// from here. Looked for at start unless a test supplies its own.
  final CoreLauncher? launcher;
  final bool findLauncher;

  /// The window's controls when the panel's top bar is its title bar; null
  /// when the system draws one.
  final WindowControls? window;

  /// Of another machine's yamabiko: which it is, and the way back from it.
  final Machine? afar;
  final VoidCallback? onBack;
  const HomeShell(
      {super.key,
      this.api,
      this.now = DateTime.now,
      this.launcher,
      this.findLauncher = true,
      this.window,
      this.afar,
      this.onBack});
  @override
  State<HomeShell> createState() => _HomeShellState();
}

/// The pages, in the order of their tabs.
enum _Tab { service, machines, apps, names, flows, logs, devices, settings }

class _HomeShellState extends State<HomeShell>
    with TrayListener, WindowListener, Follow {
  late Api _api = widget.api ?? _asked(_launcher);
  _Tab _at = _Tab.service;

  /// The line of an invitation or a share, and whether it was pasted here: one
  /// that the application was opened by is taken when a person says so.
  (String, bool)? _line;

  String? _link; // of a server that the application was opened by

  /// It is this phone's own yamabiko.
  late final bool _phone = onPhone && widget.afar == null;

  /// The pages whose changes wait for a save.
  final _editing = {
    for (final t in [_Tab.apps, _Tab.names, _Tab.settings])
      t: GlobalKey<Editing>()
  };
  // The machines' page has been opened: it stays, with the machine it shows.
  bool _machinesToo = false;
  Status? _status;
  String? _error;
  bool _switching = false;
  String? _pending; // exit we are switching TO (drives the chip spinner)
  String? _laneBusy; // the lane being set to another node
  // What the last check of every exit found, by exit as the core names it.
  Map<String, NodeCheck> _checks = const {};
  // The names it checked, in the configuration's order: with nodes, more of
  // them than the one exit yamabiko is running on.
  List<String> _checked = const [];
  Set<String> _checkedOf = const {}; // the exits there were then
  bool _checking = false;
  Future<void>? _check; // while they are
  DateTime? _checkedAt;
  // The rates between the last two polls, in bytes a second.
  double? _rateUp, _rateDown;
  DateTime? _polledAt;
  // The rates of the last two minutes, (down, up), for the chart.
  final List<(double, double)> _history = [];
  static const _historyLength = 120;
  final Map<String, List<double>> _carried = {};
  int _misses = 0; // polls in a row that got no answer
  late CoreLauncher? _launcher =
      widget.launcher ?? (widget.findLauncher ? CoreLauncher.find() : null);
  // The version of the yamabiko beside the panel, where a service runs.
  String _beside = '';
  // Start it with the system, says the board that offers to start it.
  bool _withSystem = false;
  bool _starting = false;
  bool _stopping = false;
  // yamabiko was stopped from here: the board says that, not that it failed.
  bool _stoppedHere = false;
  // Settings were saved that yamabiko reads only when it starts, and it does not
  // say so itself (Status.settings).
  bool _restartDue = false;
  // What it says, once it was put off: no notice of that until it is another.
  List<String> _later = const [];
  String _heard = '';
  bool _anew = false; // it begins anew, as another release
  // The servers of the configuration, while there is no yamabiko that runs.
  List<(String name, bool first)>? _atRest;

  /// Stops yamabiko and waits for it to be gone. True when it is.
  Future<bool> _stopCore() async {
    if (_stopping) return false;
    setState(() => _stopping = true);
    var gone = false;
    try {
      await _api.quit();
      for (var i = 0; i < 25 && mounted && !gone; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 200));
        try {
          await _api.status();
        } catch (_) {
          gone = true;
        }
      }
      if (!gone && mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            content: Text(tr('yamabiko was asked to stop and still answers'))));
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            content: Text(
                tr('yamabiko could not be stopped: {error}', {'error': e}))));
      }
    }
    if (mounted) {
      setState(() {
        _stopping = false;
        if (gone) {
          _forget();
          _stoppedHere = true;
          _restartDue = false;
        }
      });
    }
    return gone;
  }

  /// Has yamabiko begin again, which is how it takes the settings that it is
  /// made with. One that can does it by itself, and keeps the rights it has.
  Future<void> _restartCore() async {
    if (widget.afar != null || _status?.settings != null && !_phone) {
      setState(() => _starting = true);
      try {
        await _api.beginAgain();
        _restartDue = false;
      } catch (e) {
        if (mounted) {
          ScaffoldMessenger.of(context)
              .showSnackBar(SnackBar(content: Text('$e')));
        }
      }
      if (mounted) setState(() => _starting = false);
      return;
    }
    if (_launcher == null) return;
    if (!await _stopCore()) return;
    // Let the old one finish closing its adapter and ports.
    await Future<void>.delayed(const Duration(milliseconds: 300));
    await _startCore();
  }

  /// Drops what was known of a core that is gone.
  void _forget() {
    _status = null;
    _rateUp = _rateDown = null;
    _polledAt = null;
    _history.clear();
    _carried.clear();
    _checks = const {};
    _checked = const [];
    _checkedOf = const {};
    _checkedAt = null;
  }

  /// Starts yamabiko and gives it a few seconds to come up before saying so.
  Future<void> _startCore() =>
      _withSystem ? _install() : _start((l) => l.start());

  /// Makes yamabiko a service of the system, with the configuration it has now,
  /// and starts it; one that is a service is brought up to the yamabiko
  /// beside the panel.
  Future<void> _install() =>
      _start((l) => l.install(from: l.service ? null : l.config));

  /// Does [how], which starts yamabiko one way or another, says so if it does
  /// not come about, and gives yamabiko a few seconds to answer.
  Future<void> _start(Future<CoreLauncher?> Function(CoreLauncher) how,
      {bool say = true}) async {
    final launcher = _launcher;
    if (launcher == null || _starting) return;
    setState(() => _starting = true);
    Object? failed;
    try {
      _runBy(await how(launcher));
    } catch (e) {
      failed = e;
      // A first start may have got as far as the configuration.
      if (widget.findLauncher && !_phone) _runBy(CoreLauncher.find());
      if (mounted && (say || !(_launcher?.first ?? false))) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            content: Text(
                tr('yamabiko could not be started: {error}', {'error': e}))));
      }
    }
    for (var i = 0;
        i < 12 && mounted && _status == null && failed == null;
        i++) {
      await Future<void>.delayed(const Duration(milliseconds: 500));
      await _poll();
    }
    if (mounted) setState(() => _starting = false);
    if (failed != null && !say) throw failed;
  }

  /// yamabiko is started by [launcher] from now on, and may answer elsewhere.
  void _runBy(CoreLauncher? launcher) {
    if (!mounted) return;
    setState(() {
      _launcher = launcher;
      _withSystem = false;
      if (widget.api == null) {
        _api.close();
        _api = _asked(launcher);
      }
      _atRest = null;
    });
    _askVersion();
  }

  Future<void> _askVersion() async {
    if (!(_launcher?.service ?? false)) return;
    final v = await _launcher!.version();
    if (mounted) setState(() => _beside = v);
  }

  /// Whether yamabiko starts with the system: a service of it is told, and one
  /// that is none is made one.
  Future<void> _startWithSystem(bool yes) async {
    if (!_launcher!.service) return _install();
    try {
      await _api.startWithSystem(yes);
      await _poll();
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$e')));
      }
    }
  }

  Future<void> _removeService() async {
    try {
      final l = await _launcher!.remove();
      _runBy(l);
      if (mounted) setState(() => _stoppedHere = true);
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$e')));
      }
    }
  }

  @override
  void initState() {
    super.initState();
    if (_desktopReady) {
      trayManager.addListener(this);
      windowManager.addListener(this);
    }
    if (_phone) {
      vpn.addListener(_vpnNow);
      opened.addListener(_openedNow);
      WidgetsBinding.instance.addPostFrameCallback((_) => _openedNow());
    }
    _askVersion();
  }

  /// The VPN is otherwise than it was, by whoever's doing.
  void _vpnNow() {
    setState(() {
      if (vpn.value.$1 != Vpn.on) _forget();
    });
    _poll();
  }

  void _openedNow() {
    final line = opened.value;
    if (line == null || !mounted || _launcher!.first) return; // FirstStart's
    opened.value = null;
    setState(() {
      if (isInvitation(line)) {
        _line = (line, false);
        _at = _Tab.machines;
      } else {
        _link = line;
        _at = _Tab.settings;
      }
    });
    if (_status == null && _line != null) _startCore();
  }

  /// Asks the core to try every exit once: a handshake each, so this is done
  /// when the panel opens and when asked, not on a timer.
  Future<void> _checkExits() =>
      _check ??= _checkThem().whenComplete(() => _check = null);

  Future<void> _checkThem() async {
    if (_status == null && !_phone) return;
    _checkedOf = {...?_status?.exits.all};
    setState(() => _checking = true);
    try {
      final res = await _api.testNodes();
      final checks = <String, NodeCheck>{};
      final names = <String>[];
      for (final e in res) {
        final c = NodeCheck.fromJson((e as Map).cast<String, dynamic>());
        checks[c.name] = c;
        checks[c.server] = c;
        if (c.name.isNotEmpty) names.add(c.name);
      }
      if (mounted) {
        setState(() {
          _checked = names;
          _checks = checks;
          _checkedAt = DateTime.now();
        });
      }
    } catch (_) {
      /* the board keeps its last marks */
    } finally {
      if (mounted) setState(() => _checking = false);
    }
  }

  @override
  void dispose() {
    if (_desktopReady) {
      trayManager.removeListener(this);
      windowManager.removeListener(this);
    }
    if (_phone) {
      vpn.removeListener(_vpnNow);
      opened.removeListener(_openedNow);
    }
    if (widget.api == null) _api.close();
    super.dispose();
  }

  // --- system tray / window-to-tray ---
  @override
  void onWindowMaximize() => _windowMaximized.value = true;

  @override
  void onWindowUnmaximize() => _windowMaximized.value = false;

  @override
  void onWindowEnterFullScreen() => _lights.value = false;

  @override
  void onWindowLeaveFullScreen() => _lights.value = true;

  @override
  void onWindowClose() async {
    await windowManager.hide(); // minimise to tray instead of quitting
  }

  @override
  void onTrayIconMouseDown() {
    windowManager.show();
    windowManager.focus();
  }

  @override
  void onTrayIconRightMouseDown() {
    trayManager.popUpContextMenu();
  }

  @override
  void onTrayMenuItemClick(MenuItem item) async {
    switch (item.key) {
      case 'show':
        await windowManager.show();
        await windowManager.focus();
        break;
      case 'startup':
        try {
          if (await launchAtStartup.isEnabled()) {
            await launchAtStartup.disable();
          } else {
            await launchAtStartup.enable();
          }
        } catch (_) {}
        await rebuildTrayMenu();
        break;
      case 'quit':
        await windowManager.destroy(); // to close it is not to end a Mac's
        break;
    }
  }

  /// Asks how yamabiko is now, whatever it said before.
  Future<void> _poll() => ask(null);

  @override
  Future<String?> ask(String? since) async {
    try {
      final s = await _api.status(since);
      if (!mounted) return null;
      final fresh = _checkedAt == null && _status == null ||
          !_checkedOf.containsAll(s.exits.all);
      setState(() {
        _take(s);
        _error = null;
        _misses = 0;
        _stoppedHere = false;
      });
      if (fresh) _checkExits();
      return s.since ?? '';
    } catch (e) {
      if (mounted) {
        setState(() {
          _error = e is NoContact ? e.why : '$e';
          // One missed answer is a hiccup; three in a row and the figures on
          // the board are no longer anyone's: take them down.
          if (++_misses >= 3 && _status != null && !_anew) _forget();
        });
        if (_status == null && _atRest == null) _lookAtRest();
      }
      return null;
    }
  }

  Future<void> _lookAtRest() async {
    final l = _launcher;
    if (l == null || l.first) return;
    _atRest ??= const [];
    try {
      final servers = serversOf(await l.fields());
      if (mounted) setState(() => _atRest = servers);
    } catch (_) {/* the board does without */}
  }

  /// What it said last it would say now: nothing has gone either way since.
  /// The strips move on until there is nothing on them.
  @override
  bool still() {
    final s = _status;
    if (s == null) return false;
    setState(() => _take(s));
    return _history.any((r) => r.$1 > 0 || r.$2 > 0) ||
        _carried.values.any((samples) => samples.any((n) => n > 0));
  }

  /// Takes [s] for what holds now, and from what it was before the rates.
  void _take(Status s) {
    final now = widget.now();
    final prev = _status;
    final secs = _polledAt == null
        ? 0.0
        : now.difference(_polledAt!).inMicroseconds / 1e6;
    // A core that was restarted counts from nothing again: no rate then,
    // rather than a negative one.
    if (prev != null &&
        secs > 0.2 &&
        s.bytesUp >= prev.bytesUp &&
        s.bytesDown >= prev.bytesDown) {
      _rateUp = (s.bytesUp - prev.bytesUp) / secs;
      _rateDown = (s.bytesDown - prev.bytesDown) / secs;
      _history.add((_rateDown!, _rateUp!));
      if (_history.length > _historyLength) _history.removeAt(0);
    } else {
      _rateUp = _rateDown = null;
    }
    if (prev != null && secs > 0.2) {
      final before = {
        for (final r in prev.servers)
          for (final t in r.tracks) r.keyOf(t): t
      };
      final keys = {
        for (final r in s.servers)
          for (final t in r.tracks) r.keyOf(t)
      };
      _carried.removeWhere((key, _) => !keys.contains(key));
      for (final r in s.servers) {
        for (final t in r.tracks) {
          // A session made anew counts from nothing: what it has counted is
          // then what it carried since.
          final b = before[r.keyOf(t)];
          final now = t.sent + t.received;
          final was = b == null ? now : b.sent + b.received;
          final samples = _carried.putIfAbsent(r.keyOf(t), () => []);
          samples.add((now >= was ? now - was : now) / secs);
          if (samples.length > _historyLength) samples.removeAt(0);
        }
      }
    }
    _polledAt = now;
    _status = s;
    _atRest = null;
  }

  Future<void> _switchTo(String name) async {
    if (_switching || name == _status?.active) return;
    setState(() {
      _switching = true;
      _pending = name;
    });
    try {
      final s = await _api.switchExit(name);
      if (mounted) {
        setState(() {
          _status = s;
          _error = null;
        });
        final m = s.moved;
        if (m != null && m['already'] != true) {
          final took = ((m['took_ms'] as num?) ?? 0) / 1000;
          final carried = (m['carried'] as num?)?.toInt() ?? 0;
          final from = s.exits.words('${m['from'] ?? ''}');
          final to = s.exits.words(name);
          final args = {
            'name': to,
            'secs': took.toStringAsFixed(1),
            'from': from,
            'n': carried
          };
          ScaffoldMessenger.of(context).showSnackBar(SnackBar(
              behavior: SnackBarBehavior.floating,
              content: Text(switch (carried) {
                0 => tr('Now at {name}, in {secs} s.', args),
                1 => tr(
                    'Now at {name}, in {secs} s. A connection under way '
                    'finishes at {from}.',
                    args),
                _ => tr(
                    'Now at {name}, in {secs} s. {n} connections under way '
                    'finish at {from}.',
                    args),
              })));
        }
      }
    } on RestartNeeded {
      // An older core moves between nodes only when it starts.
      if (mounted) await _startOn(name);
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            behavior: SnackBarBehavior.floating,
            content: Text('$e'.startsWith('could not reach')
                ? tr('Could not reach {name}: nothing changed.',
                    {'name': (_status?.exits ?? const Exits()).words(name)})
                : tr('The move failed: {error}', {'error': e}))));
      }
    } finally {
      if (mounted) {
        setState(() {
          _switching = false;
          _pending = null;
        });
      }
    }
  }

  /// Has [name] be the one that yamabiko starts on.
  Future<void> _choose(String name) async {
    try {
      await _api.startOn(name);
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text('$e')));
      }
    }
    await _lookAtRest();
  }

  /// Sets a lane to another node.
  Future<void> _setLane(String lane, String exit) async {
    if (_laneBusy != null) return;
    setState(() => _laneBusy = lane);
    try {
      final s = await _api.switchLane(lane, exit);
      if (mounted) {
        setState(() => _status = s);
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            behavior: SnackBarBehavior.floating,
            content: Text(tr('Lane {lane} is now at {name}.',
                {'lane': lane, 'name': s.exits.words(exit)}))));
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            behavior: SnackBarBehavior.floating,
            content: Text('$e'.startsWith('could not reach')
                ? tr('Could not reach {name}: nothing changed.',
                    {'name': (_status?.exits ?? const Exits()).words(exit)})
                : tr('The move failed: {error}', {'error': e}))));
      }
    } finally {
      if (mounted) setState(() => _laneBusy = null);
    }
  }

  /// Moves to a node the running yamabiko cannot switch to: nodes each have
  /// their own password and transport, so this is recorded and takes a restart.
  Future<void> _startOn(String name) async {
    final canRestart = _launcher != null;
    final go = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(tr('Move to {name}', {'name': name})),
        content: SizedBox(
          width: 400,
          child: Text(canRestart
              ? tr('yamabiko restarts to move between nodes. The tunnel is '
                  'down for a few seconds while it does.')
              : tr(
                  'yamabiko moves between nodes when it starts. This records '
                  '{name} as the node to start on; restart yamabiko to move.',
                  {'name': name})),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(c, false),
              child: Text(tr('Cancel'))),
          FilledButton(
              onPressed: () => Navigator.pop(c, true),
              child: Text(canRestart
                  ? tr('Restart on {name}', {'name': name})
                  : tr('Record'))),
        ],
      ),
    );
    if (go != true || !mounted) return;
    try {
      await _api.startOn(name);
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(
            content: Text(tr('could not move: {error}', {'error': e}))));
      }
      return;
    }
    if (canRestart) {
      await _restartCore();
    } else if (mounted) {
      setState(() => _restartDue = true);
    }
  }

  int? _far(String exit) =>
      (_checks[exitParts(exit).$1] ?? _checks[exit])?.rttMs;

  /// Asks where this machine, or one lane of it, is to go out.
  Future<void> _route([Lane? lane]) async {
    final s = _status;
    if (s == null) return;
    final now = lane?.exit ?? s.active, checked = _checkExits();
    final to = await showDialog<String>(
        context: context,
        builder: (_) => JourneyDialog(
            title: switch (lane?.name ?? widget.afar?.name) {
              null => tr('Exit for this machine'),
              final name => tr('Exit for {name}', {'name': name}),
            },
            exits: s.exits,
            now: now,
            itself: lane == null && s.exits.onlyInside,
            machines: _api.machines,
            far: _far,
            checked: checked));
    if (to == null || to == now || !mounted) return;
    await (lane == null ? _switchTo(to) : _setLane(lane.name, to));
  }

  bool get _readOnly => _status == null && !(_launcher?.writes ?? false);

  Widget _page(_Tab i) => switch (i) {
        _ when _status == null && (_launcher?.first ?? false) => FirstStart(
            canStartWithSystem: _launcher!.canBeService,
            home: _launcher!.home,
            pasted: opened,
            begin: (pasted, home, withSystem) async {
              // An invitation is for the network, when there is a yamabiko to
              // take it: it begins without a server.
              _line = isInvitation(pasted) ? (pasted, true) : null;
              final server = _line == null ? pasted : '';
              await _start(
                  (l) => l.begin(server, home: home, withSystem: withSystem),
                  say: false);
              if (mounted && server.isEmpty) {
                setState(() => _at = _Tab.machines);
              }
            }),
        // What these show is in the VPN.
        _Tab.machines ||
        _Tab.flows ||
        _Tab.logs when _phone && _status == null =>
          AtRest(starting: _starting, onStart: _startCore),
        _Tab.service => DashboardView(
            status: _status,
            atRest: _atRest ?? const [],
            error: _phone ? vpn.value.$2 : (_stoppedHere ? null : _error),
            address: _phone ? '' : _api.address,
            switching: _switching,
            pending: _pending,
            onSwitch: _switchTo,
            onLane: _setLane,
            onRoute: _route,
            laneBusy: _laneBusy,
            onRetry: _poll,
            checks: _checks,
            checking: _checking,
            checkedAt: _checkedAt,
            onCheck: _checkExits,
            checked: _checked,
            onStartOn: _stopping || _starting ? null : _startOn,
            onChoose: _phone ? _choose : null,
            rateUp: _rateUp,
            rateDown: _rateDown,
            history: List.of(_history),
            carried: {
              for (final e in _carried.entries) e.key: List.of(e.value)
            },
            onStart: _launcher == null ? null : _startCore,
            withSystem: _withSystem,
            onWithSystem: (_launcher?.canBeService ?? false)
                ? (v) => setState(() => _withSystem = v)
                : null,
            starting: _starting || _phone && vpn.value.$1 == Vpn.starting,
            stoppedHere: _stoppedHere || _phone && vpn.value.$1 == Vpn.off,
          ),
        _Tab.machines => MachinesView(
            api: _api,
            exits: _status?.exits ?? const Exits(),
            active: _status?.active ?? '',
            onSwitch: _switchTo,
            far: _far,
            check: _checkExits,
            onHere: () => setState(() => _at = _Tab.service),
            line: _line,
            onTaken: () => setState(() => _line = null),
            afar: (m, back) => HomeShell(
                key: ValueKey('at:${m.name}'),
                api: _api.of(m.name),
                now: widget.now,
                findLauncher: false,
                afar: m,
                onBack: back)),
        _Tab.apps => AppsView(
            key: _editing[i], api: _api, readOnly: _readOnly, onSaved: _saved),
        _Tab.names => NamesView(
            key: _editing[i],
            readOnly: _readOnly,
            atRest: _status == null,
            report: _api.names,
            tryName: _api.tryName,
            getFields: _api.getFields,
            saveFields: _api.saveFields,
            onSaved: _saved),
        _Tab.flows => FlowsView(
            read: _api.flows,
            cut: _api.cutFlows,
            sorted: () async => (await _api.names()).enabled,
            tryName: _api.tryName,
            getFields: _api.getFields,
            saveFields: _api.saveFields),
        _Tab.logs => LogsView(read: _api.logs, onDisk: _launcher?.lastLines),
        _Tab.devices => DevicesView(
            load: _api.socksKeys,
            add: (name) => _api.setKey(name, revoke: false),
            revoke: (name) => _api.setKey(name, revoke: true),
            qr: _api.socksQr),
        _Tab.settings => SettingsView(
            key: _editing[i],
            api: _api,
            readOnly: _readOnly,
            link: _link,
            onTaken: () => setState(() => _link = null),
            onLog: _phone && context.narrow
                ? () => setState(() => _at = _Tab.logs)
                : null,
            service: _status?.withSystem != null,
            onSaved: _saved),
      };

  @override
  Widget build(BuildContext context) {
    final connected = _status != null && _error == null;
    // Until there is a configuration there is one thing to do.
    final first = _status == null && (_launcher?.first ?? false);
    // A page with changes not saved stays, as it is, behind the one shown.
    final unsaved = [
      for (final MapEntry(key: i, value: page) in _editing.entries)
        if (i != _at && (page.currentState?.edited ?? false)) i
    ];
    final kept = [
      if (_machinesToo && _at != _Tab.machines) _Tab.machines,
      ...unsaved
    ];
    final tabs = {
      _Tab.service: (Icons.train_outlined, tr('Service')),
      if (widget.afar == null)
        _Tab.machines: (Icons.hub_outlined, tr('Machines')),
      _Tab.apps: (Icons.alt_route, tr('Apps')),
      _Tab.names: (Icons.dns_outlined, tr('Names')),
      _Tab.flows: (Icons.lan_outlined, tr('Connections')),
      _Tab.logs: (Icons.receipt_long_outlined, tr('Log')),
      _Tab.devices: (Icons.devices_other_outlined, tr('Devices')),
      _Tab.settings: (Icons.tune, tr('Settings')),
    };
    final narrow = _phone && context.narrow;
    if (_phone) {
      tabs
        ..remove(_Tab.apps) // the system does not say whose a connection is
        ..remove(_Tab.devices);
      if (narrow) tabs.remove(_Tab.logs); // the settings lead there
    }
    void to(_Tab t) => setState(() {
          _at = t;
          _machinesToo |= t == _Tab.machines;
        });
    final settings = _status?.settings;
    final waits = settings == null || listEquals(settings.restart, _later)
        ? const <String>[]
        : settings.restart;
    final pages = [
      if (widget.afar == null && !_phone)
        UpdateNotice(
            api: _api,
            status: _status,
            launcher: _launcher,
            now: widget.now,
            onAnew: (yes) => _anew = yes,
            unsaved: () =>
                _editing.values.any((p) => p.currentState?.edited ?? false)),
      if (_readOnly && _launcher != null && !first && _editing.containsKey(_at))
        RestartNotice(
            says:
                tr('yamabiko is not running. Its configuration is read-only.'),
            does: tr('Start service'),
            onRestart: _starting ? null : _startCore,
            busy: _starting),
      if (connected && (_restartDue || waits.isNotEmpty))
        RestartNotice(
          says: _restartDue
              ? null
              : tr(
                  'Saved. Some of it takes effect when yamabiko starts again.'),
          onRestart:
              _launcher == null && widget.afar == null && settings == null ||
                      _stopping ||
                      _starting
                  ? null
                  : _restartCore,
          onDismiss: () => setState(() {
            _restartDue = false;
            _later = settings?.restart ?? const [];
          }),
        ),
      if (connected &&
          settings != null &&
          settings.problem.isNotEmpty &&
          settings.problem != _heard)
        RestartNotice(
            says: tr(
                'The new settings are not in effect yet, and yamabiko goes on by those before: {why}',
                {'why': settings.problem}),
            onRestart: null,
            onDismiss: () => setState(() => _heard = settings.problem)),
      if (connected &&
          _beside.isNotEmpty &&
          _status!.withSystem != null &&
          _status!.version != _beside &&
          !newer(_status!.version, _beside))
        RestartNotice(
          says: tr('Version {beside} is beside this panel, and {runs} runs.',
              {'beside': _beside, 'runs': _status!.version}),
          does: tr('Update'),
          onRestart: _stopping || _starting ? null : _update,
          onDismiss: () => setState(() => _beside = ''),
        ),
      Expanded(
        child: Stack(fit: StackFit.expand, children: [
          for (final i in [...kept, _at])
            Visibility(
              key: ValueKey('page:${i.name}'),
              visible: i == _at,
              maintainState: true,
              child: ExcludeFocus(excluding: i != _at, child: _page(i)),
            ),
        ]),
      ),
    ];
    if (widget.afar case final m?) {
      return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        AfarBar(
            name: m.name,
            detail: [
              'yamabiko ${_status?.version ?? ''}'.trim(),
              m.inside,
              if (_error != null) tr('No contact'),
            ].where((s) => s.isNotEmpty).join('  ·  '),
            pages: [for (final e in tabs.entries) (e.key.name, e.value.$2)],
            page: _at.name,
            onPage: (k) => to(_Tab.values.byName(k)),
            busy: _starting,
            onRestart: _restartCore,
            onBack: widget.onBack!),
        ...pages,
      ]);
    }
    // The logo: its lettering is dark, so night service has a copy with the
    // lettering light. It takes no clicks: the window is moved by it as by the
    // empty bar around it.
    final name = Stack(children: [
      IgnorePointer(
        child: Image.asset(
            context.isNight ? 'assets/logo-night.png' : 'assets/logo.png',
            key: const ValueKey('logo'),
            width: 105,
            height: 64,
            filterQuality: FilterQuality.medium,
            semanticLabel: 'yamabiko'),
      ),
      // The version after the name, as a train's number is.
      Positioned(
        right: 1,
        bottom: 8,
        child: TrainNumber(
            core: connected ? _status!.version : '', panel: panelVersion),
      ),
    ]);
    final run = RunSwitch(vpn.value.$1,
        reaching: _status?.waiting != null,
        onChanged: (on) => on ? _startCore() : _stopCore());
    // Two groups with the bar's free space between them: where to go, and
    // what the core and the panel are set to. The tabs scroll sideways in a
    // window too narrow for them all.
    final bar = Row(
      mainAxisAlignment: MainAxisAlignment.spaceBetween,
      children: [
        Flexible(
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            name,
            const SizedBox(width: 28),
            Flexible(
              child: SingleChildScrollView(
                scrollDirection: Axis.horizontal,
                child: Row(mainAxisSize: MainAxisSize.min, children: [
                  if (!first)
                    for (final MapEntry(key: t, value: (icon, label))
                        in tabs.entries)
                      TopTab(
                          icon: icon,
                          label: label,
                          selected: _at == t,
                          unsaved: unsaved.contains(t),
                          onTap: () => to(t)),
                ]),
              ),
            ),
          ]),
        ),
        Row(mainAxisSize: MainAxisSize.min, children: [
          const SizedBox(width: 12),
          if (_phone && !first)
            run
          else if (!first)
            CorePill(
              connected,
              busy: _stopping
                  ? tr('Stopping')
                  : (_starting ? tr('Starting') : null),
              reaching: _status?.waiting != null,
              onStop: connected ? _stopCore : null,
              onRestart: connected && _launcher != null ? _restartCore : null,
              withSystem: _status?.withSystem ?? false,
              onWithSystem: connected &&
                      ((_launcher?.canBeService ?? false) ||
                          _status!.withSystem != null)
                  ? _startWithSystem
                  : null,
              onRemove: (_launcher?.service ?? false) ? _removeService : null,
            ),
          const SizedBox(width: 6),
          // Each language is offered in its own words, so that someone who
          // cannot read the one shown can still find theirs. A choice
          // applies at once.
          PopupMenuButton<Lang>(
            key: const ValueKey('lang-menu'),
            icon: const Icon(Icons.translate),
            tooltip: tr('Language'),
            onSelected: saveLang,
            itemBuilder: (context) => [
              for (final l in Lang.values)
                PopupMenuItem<Lang>(
                  key: ValueKey('lang-${l.name}'),
                  value: l,
                  child: Row(children: [
                    SizedBox(
                        width: 26,
                        child: l == lang.value
                            ? Icon(Icons.check,
                                size: 18, color: context.lineColor)
                            : null),
                    Text(langNames[l]!),
                  ]),
                ),
            ],
          ),
          IconButton(
            icon: const Icon(Icons.palette_outlined),
            tooltip: tr('Line colour'),
            onPressed: () => pickLook(context),
          ),
        ]),
      ],
    );
    final shell = Scaffold(
      body: Column(children: [
        // The bar across the top: the name, where to go, and whether the core
        // is answering. Where the window has no title bar of the system's it
        // is the title bar too.
        Container(
          decoration: BoxDecoration(
              color: context.board,
              border: Border(bottom: BorderSide(color: context.rule))),
          child: SafeArea(
            bottom: false,
            child: TitleBar(widget.window,
                child: narrow
                    ? Row(
                        mainAxisAlignment: MainAxisAlignment.spaceBetween,
                        children: [name, if (!first) run])
                    : bar),
          ),
        ),
        Expanded(
          child: Builder(
              builder: (context) => MediaQuery.removePadding(
                  context: context,
                  removeTop: true, // that is the bar's
                  child: SafeArea(child: Column(children: pages)))),
        ),
      ]),
      bottomNavigationBar: narrow && !first
          ? TabsBelow(tabs,
              at: _at == _Tab.logs ? _Tab.settings : _at,
              unsaved: unsaved,
              to: to)
          : null,
    );
    if (!_phone) return shell;
    return AnnotatedRegion<SystemUiOverlayStyle>(
        value: context.isNight
            ? SystemUiOverlayStyle.light
            : SystemUiOverlayStyle.dark,
        child: shell);
  }

  void _saved() {
    if (!mounted) return;
    setState(() {
      _restartDue = _status?.settings == null;
      _later = const [];
      _heard = '';
    });
    if (_status == null) _lookAtRest();
  }

  /// Puts the yamabiko beside the panel in the service's place.
  Future<void> _update() async {
    await _install();
    await _poll();
  }
}

/// The servers that a configuration has ([Api.getFields]), and whether each is
/// the one that yamabiko starts on.
List<(String name, bool first)> serversOf(Map<String, dynamic> fields) {
  final nodes = (fields['node_specs'] as List?) ?? const [];
  final names = [
    if (nodes.isEmpty)
      for (final e in (fields['exits'] as List?) ?? const [])
        exitParts('$e').$1,
    for (final n in nodes) '${(n as Map)['name']}'
  ];
  final active = '${fields['active'] ?? ''}';
  return [
    for (final (i, name) in names.indexed)
      (name, active.isEmpty ? i == 0 : name == active)
  ];
}

/// What a check of one exit found.
class NodeCheck {
  final String name;
  final String server;
  final bool ok;
  final int rttMs;

  /// It goes under TCP headers, and a check asks over UDP alone: no answer says nothing.
  final bool underTcp;
  const NodeCheck(this.name, this.server, this.ok, this.rttMs,
      {this.underTcp = false});

  factory NodeCheck.fromJson(Map<String, dynamic> j) => NodeCheck(
        (j['name'] ?? '').toString(),
        (j['server'] ?? '').toString(),
        j['ok'] == true,
        (j['rtt_ms'] as num?)?.toInt() ?? 0,
        underTcp: '${j['transport']}'.startsWith('faketcp'),
      );

  /// An exit that answers within this is running normally; slower is a delay.
  static const slowMs = 400;

  Service get service => !ok
      ? (underTcp ? Service.unknown : Service.suspended)
      : (rttMs >= slowMs ? Service.delayed : Service.normal);

  String get detail =>
      ok ? '$rttMs ms' : (underTcp ? tr('not checked') : tr('no answer'));
}

/// Asks what the panel is to look like, which it does at once.
Future<void> pickLook(BuildContext context) => showDialog<void>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: Text(tr('Line colour')),
        content: ValueListenableBuilder<Look>(
          valueListenable: look,
          builder: (c, cur, _) => SizedBox(
            width: 380,
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              Wrap(
                spacing: 10,
                runSpacing: 10,
                children: [
                  for (var i = 0; i < kLines.length; i++)
                    _LineChoice(
                        line: kLines[i],
                        selected: i == cur.line,
                        onTap: () => saveLook(Look(i, cur.night))),
                ],
              ),
              const SizedBox(height: 18),
              SegmentedButton<bool?>(
                key: const ValueKey('night'),
                showSelectedIcon: false,
                segments: [
                  ButtonSegment(value: false, label: Text(tr('Day'))),
                  ButtonSegment(value: true, label: Text(tr('Night'))),
                  ButtonSegment(value: null, label: Text(tr('As the system'))),
                ],
                selected: {cur.night},
                onSelectionChanged: (s) => saveLook(Look(cur.line, s.first)),
              ),
            ]),
          ),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(ctx), child: Text(tr('Close'))),
        ],
      ),
    );

class _LineChoice extends StatelessWidget {
  final Line line;
  final bool selected;
  final VoidCallback onTap;
  const _LineChoice(
      {required this.line, required this.selected, required this.onTap});

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: onTap,
        borderRadius: BorderRadius.circular(10),
        child: Container(
          width: 118,
          padding: const EdgeInsets.fromLTRB(10, 8, 10, 8),
          decoration: BoxDecoration(
              borderRadius: BorderRadius.circular(10),
              border: Border.all(
                  color: selected ? line.color : context.rule,
                  width: selected ? 2 : 1)),
          child: Row(children: [
            Container(
                width: 8,
                height: 30,
                decoration: BoxDecoration(
                    color: line.color, borderRadius: BorderRadius.circular(3))),
            const SizedBox(width: 9),
            // Cut short rather than overflow the tile, should the system's
            // text be scaled up.
            Expanded(
              child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(line.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: const TextStyle(
                            fontSize: 13, fontWeight: FontWeight.w700)),
                    Text(line.kana,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(fontSize: 10, color: context.inkSoft)),
                  ]),
            ),
          ]),
        ),
      );
}

// ---------------------------------------------------------------------------
// Dashboard
// ---------------------------------------------------------------------------

/// Starts yamabiko.
class StartButton extends StatelessWidget {
  final bool starting;
  final VoidCallback? onStart;
  const StartButton({super.key, required this.starting, required this.onStart});

  @override
  Widget build(BuildContext context) => FilledButton.icon(
      onPressed: starting ? null : onStart,
      icon: starting
          ? const SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(strokeWidth: 2))
          : const Icon(Icons.play_arrow),
      label: Text(tr('Start service')));
}

/// There is no yamabiko to ask, and what ends that.
class AtRest extends StatelessWidget {
  /// It was stopped, and has not failed.
  final bool stoppedHere;

  /// Where it was asked, if that is anything to a person.
  final String address;
  final String? error;
  final bool starting;
  final VoidCallback? onStart, onRetry;
  final bool withSystem;
  final ValueChanged<bool>? onWithSystem;
  const AtRest(
      {super.key,
      this.stoppedHere = true,
      this.address = '',
      this.error,
      this.starting = false,
      required this.onStart,
      this.onRetry,
      this.withSystem = false,
      this.onWithSystem});

  @override
  Widget build(BuildContext context) => Center(
          child: Padding(
        padding: EdgeInsets.symmetric(horizontal: context.side),
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          ServiceMark(stoppedHere ? Service.unknown : Service.suspended,
              size: 56),
          const SizedBox(height: 14),
          Text(stoppedHere ? tr('Service stopped') : tr('Service suspended'),
              style:
                  const TextStyle(fontSize: 20, fontWeight: FontWeight.w700)),
          if (address.isNotEmpty) ...[
            const SizedBox(height: 6),
            Text(
                stoppedHere
                    ? tr('yamabiko was stopped from this panel.')
                    : tr('yamabiko does not answer at\n{address}',
                        {'address': address}),
                textAlign: TextAlign.center,
                style: TextStyle(color: context.inkSoft)),
          ],
          if (error case final why? when why.isNotEmpty) ...[
            const SizedBox(height: 8),
            Text(why,
                key: const ValueKey('ended'),
                textAlign: TextAlign.center,
                style: TextStyle(color: context.stopped)),
          ],
          const SizedBox(height: 18),
          Row(mainAxisSize: MainAxisSize.min, children: [
            if (onStart != null)
              StartButton(starting: starting, onStart: onStart),
            if (onRetry != null) ...[
              const SizedBox(width: 10),
              OutlinedButton.icon(
                  onPressed: onRetry,
                  icon: const Icon(Icons.refresh),
                  label: Text(tr('Try again'))),
            ],
          ]),
          const SizedBox(height: 16),
          if (onStart == null)
            SizedBox(
              width: 460,
              child: Text(
                  tr('Start yamabiko with control = "unix:yamabiko.sock" in '
                      'its configuration, or put it beside this panel to '
                      'start it from here.'),
                  textAlign: TextAlign.center,
                  style: TextStyle(fontSize: 12, color: context.inkFaint)),
            )
          else if (onWithSystem != null)
            WithSystem(withSystem, onChanged: starting ? null : onWithSystem),
        ]),
      ));
}

class DashboardView extends StatelessWidget {
  final Status? status;
  final String? error;
  final bool switching;
  final String? pending;
  final void Function(String) onSwitch;

  /// Asks for another way out, of a lane or of all the rest.
  final void Function([Lane? lane])? onRoute;

  /// Sets a lane to a node; [laneBusy] is the lane being set just now.
  final void Function(String lane, String exit)? onLane;
  final String? laneBusy;
  final Future<void> Function() onRetry;
  final Map<String, NodeCheck> checks;
  final bool checking;
  final DateTime? checkedAt;
  final Future<void> Function()? onCheck;

  /// The names the last check covered, in the configuration's order. Those
  /// that are not among the status's exits are nodes yamabiko can start on
  /// but not switch to; [onStartOn] moves to one.
  final List<String> checked;
  final void Function(String name)? onStartOn;
  final double? rateUp,
      rateDown; // bytes a second, once two polls have been made
  /// The rates before these, (down, up), oldest first.
  final List<(double, double)> history;

  /// What each track carried over the same while, by its id, oldest first.
  final Map<String, List<double>> carried;

  /// yamabiko is not answering because it was stopped from this panel.
  final bool stoppedHere;

  /// The servers there are while yamabiko does not run, and the one that it
  /// starts on.
  final List<(String name, bool first)> atRest;

  /// Has another of them be that, where it is for the panel to say.
  final void Function(String name)? onChoose;

  /// Starts yamabiko, when the panel knows where it is; null when it does not.
  final Future<void> Function()? onStart;
  final bool starting;

  /// Whether it is to start with Windows from then on; asked where
  /// [onWithSystem] is there to take the answer.
  final bool withSystem;
  final ValueChanged<bool>? onWithSystem;

  /// Where yamabiko is asked.
  final String address;
  const DashboardView({
    super.key,
    required this.status,
    required this.error,
    required this.switching,
    required this.pending,
    required this.onSwitch,
    this.onRoute,
    this.onLane,
    this.laneBusy,
    required this.onRetry,
    this.checks = const {},
    this.checking = false,
    this.checkedAt,
    this.onCheck,
    this.checked = const [],
    this.onStartOn,
    this.rateUp,
    this.rateDown,
    this.history = const [],
    this.carried = const {},
    this.atRest = const [],
    this.onChoose,
    this.onStart,
    this.starting = false,
    this.withSystem = false,
    this.onWithSystem,
    this.address = '',
    this.stoppedHere = false,
  });

  @override
  Widget build(BuildContext context) {
    if (status == null) {
      if (onChoose != null && atRest.isNotEmpty) return _toStart(context);
      final stopped = AtRest(
          stoppedHere: stoppedHere,
          address: address,
          error: error,
          starting: starting,
          onStart: onStart,
          onRetry: onRetry,
          withSystem: withSystem,
          onWithSystem: onWithSystem);
      if (atRest.isEmpty) return stopped;
      return ListView(
          padding: EdgeInsets.fromLTRB(context.side, 44, context.side, 32),
          children: [
            stopped,
            const SizedBox(height: 14),
            BarHeading(tr('Servers'),
                trailing: Text('${atRest.length}',
                    style: TextStyle(fontSize: 12, color: context.inkSoft))),
            Wrap(spacing: 10, runSpacing: 10, children: [
              for (final (name, first) in atRest)
                ServiceTile(
                    key: ValueKey('rest:$name'),
                    name: name,
                    service: Service.unknown,
                    detail: tr('not checked'),
                    inUse: first),
            ]),
          ]);
    }
    final s = status!;
    final st = s.stats;
    final rtt = _d(st['rtt_ms']), minRtt = _d(st['min_rtt_ms']);
    final bw = _d(st['btlbw_mbps']);
    final lo = _i(st['window_lo']), hi = _i(st['window_hi']);
    final exits = s.exits.all, active = s.exits.plain(s.active);
    // Where one is a machine, there may be more ways to it.
    final route = exits.any((e) => s.exits.machine(e) != null) ? onRoute : null;
    final running = {for (final e in exits) exitParts(e).$1, ...exits};
    final elsewhere = [
      for (final name in checked)
        if (!running.contains(name) && insideExit(name) == null) name
    ];
    return ListView(
      padding: EdgeInsets.fromLTRB(context.side, 22, context.side, 32),
      children: [
        if (s.waiting case (final name, final problem)) ...[
          Waiting(name, problem),
          const SizedBox(height: 14),
        ],
        // Every exit and how it is running, as a railway posts its lines.
        if (exits.isNotEmpty || elsewhere.isNotEmpty)
          _board(context, [
            for (final e in exits)
              Builder(builder: (context) {
                final (name, address) = exitParts(e);
                // The one in use as it is reached.
                final c = (e == active ? checks[s.active] : null) ??
                    checks[name] ??
                    checks[address] ??
                    checks[e];
                return ServiceTile(
                  key: ValueKey('exit:$e'),
                  name: e,
                  service: c?.service ?? Service.unknown,
                  detail: c?.detail ??
                      (e == active ? tr('in use') : tr('not checked')),
                  inUse: e == active,
                  busy: switching && e == s.exits.plain(pending ?? ''),
                  onTap: switching || e == s.active ? null : () => onSwitch(e),
                );
              }),
            // Nodes in the configuration that this run is not connected
            // through: moving to one takes a restart.
            for (final name in elsewhere)
              ServiceTile(
                key: ValueKey('node:$name'),
                name: name,
                service: checks[name]?.service ?? Service.unknown,
                detail: tr('{detail} · restart',
                    {'detail': checks[name]?.detail ?? tr('not checked')}),
                onTap: onStartOn == null ? null : () => onStartOn!(name),
              ),
          ]),
        if (exits.isNotEmpty || elsewhere.isNotEmpty)
          const SizedBox(height: 18),
        StationSign(
          exits: s.exits,
          active: s.active,
          onRoute: switching ? null : route,
          pending: switching ? pending : null,
          onSwitch: switching ? null : onSwitch,
          address: checks[exitParts(s.active).$1]?.server,
          secured: s.secured,
          finishing: s.finishing,
        ),
        if (s.lanes.isNotEmpty) ...[
          BarHeading(tr('Lanes')),
          LaneBoard(s.lanes,
              exits: s.exits, busy: laneBusy, onSet: onLane, onRoute: route),
        ],
        if (s.timetabled) ...[
          BarHeading(tr('Tracks'),
              trailing: Text(
                  tr('{n} of {all} in service', {
                    'n': s.servers
                        .expand((r) => r.tracks)
                        .where((t) => t.active)
                        .length,
                    'all': s.servers.expand((r) => r.tracks).length
                  }),
                  style: TextStyle(fontSize: 12, color: context.inkSoft))),
          TrackBoard(s.servers, exits: s.exits, carried: carried),
        ],
        if (active.isNotEmpty) ...[
          BarHeading(tr('Line')),
          RateChart(history),
          const SizedBox(height: 12),
          FigureRow([
            (w) => Figure(
                width: w,
                label: tr('Down'),
                value: rateParts(rateDown).$1,
                unit: rateParts(rateDown).$2,
                note: tr('{amount} in all', {'amount': amount(s.bytesDown)})),
            (w) => Figure(
                width: w,
                label: tr('Up'),
                value: rateParts(rateUp).$1,
                unit: rateParts(rateUp).$2,
                note: tr('{amount} in all', {'amount': amount(s.bytesUp)})),
            (w) => Figure(
                width: w,
                label: tr('Round trip'),
                value: rtt > 0 ? rtt.toStringAsFixed(1) : '—',
                unit: 'ms',
                note: minRtt > 0
                    ? tr('shortest {ms} ms', {'ms': minRtt.toStringAsFixed(1)})
                    : tr('not measured on this session')),
            (w) => Figure(
                width: w,
                label: tr('Capacity'),
                value: bw > 0 ? bw.toStringAsFixed(1) : '—',
                unit: 'Mbit/s'),
            (w) => Figure(
                width: w,
                label: tr('Lost inbound'),
                value: _d(st['loss_pct']).toStringAsFixed(2),
                unit: '%'),
            (w) => Figure(
                width: w,
                label: tr('Repaired'),
                value: '${_i(st['recovered'])}',
                unit: tr('of {n}', {'n': _i(st['delivered'])})),
            (w) => Figure(
                width: w,
                label: tr('Sizes dropped'),
                value: lo == 0 && hi == 0 ? tr('none') : '$lo–$hi',
                unit: lo == 0 && hi == 0 ? '' : 'B'),
            (w) => Figure(
                width: w,
                label: tr('Largest datagram'),
                value: '${_i(st['max_wire'])}',
                unit: 'B'),
          ]),
        ],
        if (s.hops.isNotEmpty) ...[
          BarHeading(tr('Route')),
          LineMap([
            Stop(tr('here'), ''),
            for (final h in s.hops)
              () {
                final m = (h as Map).cast<String, dynamic>();
                return Stop(
                    tr('hop {n}', {'n': _i(m['hop'])}),
                    '${_d(m['min_rtt_ms']).toStringAsFixed(0)} ms · '
                    '${tr('{pct} % lost', {
                          'pct': _d(m['loss_pct']).toStringAsFixed(1)
                        })}');
              }(),
          ]),
        ],
      ],
    );
  }

  /// Every server and how it is, as a railway posts its lines.
  Widget _board(BuildContext context, List<Widget> tiles) => Ground(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            Expanded(
                child: Wrap(
                    spacing: 12,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                  Text(tr('Service status'),
                      style: TextStyle(
                          fontSize: 15,
                          fontWeight: FontWeight.w700,
                          color: context.ink)),
                  Text(
                      checkedAt == null
                          ? tr('not checked yet')
                          : tr('as of {time}', {'time': _clock(checkedAt!)}),
                      style: TextStyle(fontSize: 12, color: context.inkSoft)),
                ])),
            const SizedBox(width: 12),
            OutlinedButton.icon(
              onPressed: checking || onCheck == null ? null : onCheck,
              icon: checking
                  ? const SizedBox(
                      width: 14,
                      height: 14,
                      child: CircularProgressIndicator(strokeWidth: 2))
                  : const Icon(Icons.refresh, size: 16),
              label: Text(tr('Check')),
            ),
          ]),
          const SizedBox(height: 12),
          LayoutBuilder(builder: (context, box) {
            // On a narrow page they fill their row.
            final n = ((box.maxWidth + 10) / 120).floor();
            final width = (box.maxWidth - 10 * (n - 1)) / n;
            return Wrap(spacing: 10, runSpacing: 10, children: [
              for (final t in tiles)
                context.narrow ? SizedBox(width: width, child: t) : t
            ]);
          }),
        ]),
      );

  /// The servers there are, and the one to start on, while that can be chosen.
  Widget _toStart(BuildContext context) {
    final chosen =
        atRest.firstWhere((s) => s.$2, orElse: () => atRest.first).$1;
    return ListView(
        padding: EdgeInsets.fromLTRB(context.side, 22, context.side, 32),
        children: [
          _board(context, [
            for (final (name, _) in atRest)
              ServiceTile(
                  key: ValueKey('rest:$name'),
                  name: name,
                  service: checks[name]?.service ?? Service.unknown,
                  detail: checks[name]?.detail ?? tr('not checked'),
                  inUse: name == chosen,
                  onTap: starting ? null : () => onChoose!(name)),
          ]),
          const SizedBox(height: 18),
          StationSign(
              exits: Exits([for (final (name, _) in atRest) name]),
              active: chosen,
              address: checks[chosen]?.server,
              onSwitch: starting ? null : onChoose),
          const SizedBox(height: 22),
          Center(child: StartButton(starting: starting, onStart: onStart)),
          if (error case final why? when why.isNotEmpty) ...[
            const SizedBox(height: 14),
            Text(why,
                key: const ValueKey('ended'),
                textAlign: TextAlign.center,
                style: TextStyle(color: context.stopped)),
          ],
        ]);
  }

  static String _clock(DateTime t) =>
      '${t.hour.toString().padLeft(2, '0')}:${t.minute.toString().padLeft(2, '0')}';
}

// ---------------------------------------------------------------------------
// Per-app routing — 3-column drag board (model B)
// ---------------------------------------------------------------------------

/// Asks for an application: one of those with a connection just now, picked, or
/// any by the name of its program.
class _AddApp extends StatefulWidget {
  final Future<List<String>> running;
  const _AddApp({required this.running});
  @override
  State<_AddApp> createState() => _AddAppState();
}

class _AddAppState extends State<_AddApp> {
  final _name = TextEditingController();

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  void _take(String name) => Navigator.pop(context, name.trim());

  @override
  Widget build(BuildContext context) => AlertDialog(
        title: Text(tr('Add application')),
        content: SizedBox(
          width: 460,
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Field(
                    controller: _name,
                    autofocus: true,
                    onFieldSubmitted: _take,
                    decoration: InputDecoration(
                        hintText: tr('executable, e.g. cs2.exe'))),
                FutureBuilder(
                    future: widget.running,
                    builder: (context, now) => (now.data ?? const []).isEmpty
                        ? const SizedBox.shrink()
                        : Flexible(
                            child: SingleChildScrollView(
                              padding: const EdgeInsets.only(top: 16),
                              child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(tr('Connected now'),
                                        style: TextStyle(
                                            fontSize: 12,
                                            color: context.inkSoft)),
                                    const SizedBox(height: 8),
                                    Wrap(spacing: 6, runSpacing: 6, children: [
                                      for (final app in now.data!)
                                        ActionChip(
                                            label: Text(app),
                                            onPressed: () => _take(app)),
                                    ]),
                                  ]),
                            ),
                          )),
              ]),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: Text(tr('Cancel'))),
          FilledButton(
              onPressed: () => _take(_name.text), child: Text(tr('Add'))),
        ],
      );
}

class AppsView extends StatefulWidget {
  final Api api;

  /// Called when the board was written to the configuration.
  final VoidCallback? onSaved;
  final bool readOnly;
  const AppsView(
      {super.key, required this.api, this.readOnly = false, this.onSaved});
  @override
  State<AppsView> createState() => _AppsViewState();
}

class _AppsViewState extends State<AppsView> with Editing {
  Map<String, dynamic> _f = {}; // the configuration, as it was read
  String _asRead = ''; // and what the page said of it
  final List<String> _direct = [], _smart = [], _proxy = [];
  bool _enabled = false;
  final TextEditingController _dns = TextEditingController(text: '1.1.1.1');
  bool _loading = true, _saving = false;
  String? _note;
  bool _noteOk = true;

  @override
  void initState() {
    super.initState();
    _asRead = jsonEncode(_compose());
    _load();
  }

  @override
  void dispose() {
    _dns.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(AppsView old) {
    super.didUpdateWidget(old);
    if (old.readOnly && !widget.readOnly && !edited) _load();
  }

  List<String> _strs(dynamic v) =>
      ((v as List?) ?? const []).map((e) => e.toString()).toList();

  Future<void> _load() async {
    if (!mounted) return;
    setState(() => _loading = true);
    try {
      final f = await widget.api.getFields();
      if (!mounted) return;
      _f = f;
      _direct
        ..clear()
        ..addAll(_strs(f['apps_direct']));
      _smart
        ..clear()
        ..addAll(_strs(f['apps_smart']));
      _proxy
        ..clear()
        ..addAll(_strs(f['apps_proxy']));
      _enabled = (f['apps_enabled'] as bool?) ?? false;
      _dns.text = (f['apps_smart_dns'] as String?)?.trim().isNotEmpty == true
          ? (f['apps_smart_dns'] as String).trim()
          : '1.1.1.1';
      _asRead = jsonEncode(_compose());
      setState(() {
        _loading = false;
        _note = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _note = tr('load failed: {error}', {'error': e});
        _noteOk = false;
      });
    }
  }

  Map<String, dynamic> _compose() => {
        ..._f,
        'apps_enabled': _enabled,
        'apps_smart_dns':
            _dns.text.trim().isEmpty ? '1.1.1.1' : _dns.text.trim(),
        'apps_direct': [..._direct],
        'apps_smart': [..._smart],
        'apps_proxy': [..._proxy],
      };

  @override
  bool get edited => !_loading && jsonEncode(_compose()) != _asRead;

  void _move(String app, List<String> target) {
    setState(() {
      _direct.remove(app);
      _smart.remove(app);
      _proxy.remove(app);
      if (!target.contains(app)) target.add(app);
    });
  }

  void _removeApp(String app) {
    setState(() {
      _direct.remove(app);
      _smart.remove(app);
      _proxy.remove(app);
    });
  }

  Future<void> _addDialog() async {
    final name = await showDialog<String>(
        context: context,
        builder: (_) => _AddApp(
            running: widget.api.connections().then(
                (all) => ({for (final c in all) '${(c as Map)['app'] ?? ''}'}
                      ..removeAll(['', ..._direct, ..._smart, ..._proxy]))
                    .toList()
                  ..sort(),
                onError: (_) => <String>[])));
    if (!mounted || name == null || name.isEmpty) return;
    if (![..._direct, ..._smart, ..._proxy].contains(name)) {
      setState(() => _direct.add(name));
    }
  }

  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      final out = _compose();
      final note = await widget.api.saveFields(
          withChanges(await widget.api.getFields(), read: _f, edited: out),
          anew: true);
      _f = out;
      _asRead = jsonEncode(out);
      if (!widget.api.afar) widget.onSaved?.call();
      if (!mounted) return;
      setState(() {
        _note = saidOfSave(note);
        _noteOk = true;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _note = '$e';
        _noteOk = false;
      });
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) return const Center(child: CircularProgressIndicator());
    final save = _saving || widget.readOnly ? null : _save;
    final add = widget.readOnly ? null : _addDialog, narrow = context.narrow;
    final columns = [
      _column(tr('Direct'), tr('bypass tunnel'), _direct, context.inkSoft),
      _column(tr('Smart'), tr('overseas DNS + tunnel'), _smart, context.late),
      _column(tr('Proxy'), tr('fully tunnelled'), _proxy, context.lineColor),
    ];
    final about = Text(
        tr('Smart apps resolve via this overseas resolver (foreign '
            'IPs). Direct apps bypass the tunnel, straight out the '
            'physical NIC.'),
        style: TextStyle(fontSize: 11, color: context.inkSoft));
    final on = Row(mainAxisSize: MainAxisSize.min, children: [
      Switch(
          value: _enabled,
          onChanged:
              widget.readOnly ? null : (v) => setState(() => _enabled = v)),
      const SizedBox(width: 4),
      Text(_enabled ? tr('Per-app routing ON') : tr('Per-app routing OFF'),
          style: const TextStyle(fontSize: 13)),
    ]);
    final dns = Row(mainAxisSize: MainAxisSize.min, children: [
      Text(tr('Smart DNS'),
          style: TextStyle(fontSize: 12, color: context.inkSoft)),
      const SizedBox(width: 8),
      SizedBox(
        width: 150,
        child: Field(
          controller: _dns,
          readOnly: widget.readOnly,
          decoration: const InputDecoration(isDense: true, hintText: '1.1.1.1'),
        ),
      ),
    ]);
    final set = [
      if (narrow) ...[
        on,
        const SizedBox(height: 6),
        dns,
        const SizedBox(height: 6),
        about
      ] else
        Row(children: [
          on,
          const SizedBox(width: 24),
          dns,
          const SizedBox(width: 12),
          Expanded(child: about),
        ]),
      const SizedBox(height: 12),
    ];
    return Keys(
      save: save,
      child: Padding(
        padding: EdgeInsets.fromLTRB(context.side, 18, context.side, 16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            Expanded(
              child: Text(tr('Routing by application'),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      fontSize: 15,
                      fontWeight: FontWeight.w700,
                      color: context.ink)),
            ),
            if (narrow) ...[
              IconButton(
                  tooltip: tr('Reload'),
                  onPressed: _load,
                  icon: const Icon(Icons.refresh, size: 20)),
              IconButton(
                  tooltip: tr('Add app'),
                  onPressed: add,
                  icon: const Icon(Icons.add, size: 20)),
            ] else ...[
              TextButton.icon(
                  onPressed: _load,
                  icon: const Icon(Icons.refresh, size: 18),
                  label: Text(tr('Reload'))),
              const SizedBox(width: 8),
              OutlinedButton.icon(
                  onPressed: add,
                  icon: const Icon(Icons.add, size: 18),
                  label: Text(tr('Add app'))),
            ],
            const SizedBox(width: 8),
            FilledButton.icon(
              onPressed: save,
              icon: _saving
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2))
                  : const Icon(Icons.save, size: 18),
              label: Text(tr('Save')),
            ),
          ]),
          const SizedBox(height: 6),
          if (narrow)
            Expanded(
                child: ListView(children: [
              ...set,
              for (final c in columns)
                Padding(padding: const EdgeInsets.only(bottom: 12), child: c),
            ]))
          else ...[
            Text(
                tr('Drag apps between columns. Direct = bypass tunnel · Smart = '
                    'overseas DNS + tunnel · Proxy = fully tunnelled.'),
                style: TextStyle(fontSize: 12, color: context.inkSoft)),
            const SizedBox(height: 10),
            ...set,
            Expanded(
              child: Row(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    for (final (i, c) in columns.indexed) ...[
                      if (i > 0) const SizedBox(width: 12),
                      Expanded(child: c),
                    ]
                  ]),
            ),
          ],
          if (_note != null) ...[
            const SizedBox(height: 10),
            Row(children: [
              Icon(_noteOk ? Icons.check_circle : Icons.error,
                  size: 16, color: _noteOk ? context.running : context.stopped),
              const SizedBox(width: 6),
              Expanded(
                  child: Text(_note!,
                      style: TextStyle(
                          fontSize: 12,
                          color: _noteOk ? context.inkSoft : context.stopped))),
            ]),
          ],
        ]),
      ),
    );
  }

  Widget _column(String title, String sub, List<String> list, Color accent) {
    return DragTarget<String>(
      onAcceptWithDetails: (d) => _move(d.data, list),
      builder: (ctx, cand, rej) {
        final hot = cand.isNotEmpty;
        return Card(
          color: hot
              ? Color.alphaBlend(accent.withValues(alpha: 0.14), context.board)
              : null,
          child:
              Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(14, 12, 14, 2),
              child: Row(children: [
                Container(
                    width: 4,
                    height: 16,
                    decoration: BoxDecoration(
                        color: accent, borderRadius: BorderRadius.circular(2))),
                const SizedBox(width: 8),
                Text(title,
                    style: const TextStyle(fontWeight: FontWeight.w700)),
                const SizedBox(width: 8),
                Text('${list.length}',
                    style: TextStyle(fontSize: 12, color: context.inkSoft)),
              ]),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(14, 0, 14, 4),
              child: Text(sub,
                  style: TextStyle(fontSize: 11, color: context.inkSoft)),
            ),
            const Divider(height: 1),
            if (context.narrow)
              Padding(
                padding: const EdgeInsets.all(12),
                child: Wrap(spacing: 8, runSpacing: 8, children: [
                  for (final app in list)
                    PopupMenuButton<List<String>>(
                        key: ValueKey('move:$app'),
                        enabled: !widget.readOnly,
                        onSelected: (to) => _move(app, to),
                        itemBuilder: (_) => [
                              for (final (to, word) in [
                                (_direct, tr('Direct')),
                                (_smart, tr('Smart')),
                                (_proxy, tr('Proxy'))
                              ])
                                PopupMenuItem(value: to, child: Text(word))
                            ],
                        child: _staticChip(app)),
                ]),
              )
            else
              Expanded(
                child: SingleChildScrollView(
                  padding: const EdgeInsets.all(12),
                  child: list.isEmpty
                      ? Padding(
                          padding: const EdgeInsets.only(top: 24),
                          child: Text(tr('drop apps here'),
                              style: TextStyle(
                                  fontSize: 12, color: context.inkFaint)))
                      : Wrap(
                          spacing: 8,
                          runSpacing: 8,
                          children: list.map(_chip).toList()),
                ),
              ),
          ]),
        );
      },
    );
  }

  Widget _chip(String app) => widget.readOnly
      ? _staticChip(app)
      : Draggable<String>(
          data: app,
          feedback: Material(
              color: Colors.transparent, child: Chip(label: Text(app))),
          childWhenDragging: Opacity(opacity: 0.3, child: _staticChip(app)),
          child: _staticChip(app),
        );

  Widget _staticChip(String app) => Chip(
        label: Text(app),
        onDeleted: widget.readOnly ? null : () => _removeApp(app),
        visualDensity: VisualDensity.compact,
      );
}
