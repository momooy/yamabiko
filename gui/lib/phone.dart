// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The panel as an application on a phone or a tablet. yamabiko runs there in
// the system's VPN, a process that nobody but the application it came with can
// ask, and that is not there while the VPN is off. So the configuration is the
// application's, and is changed with the VPN on or off; the VPN is given it at
// its start, and again when it has changed. What the system is asked for is in
// mobile/vpn/App.

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:http/http.dart' as http;
import 'package:material_ui/material_ui.dart';

import 'core.dart';
import 'joining.dart' show systemName;
import 'l10n.dart';
import 'rail.dart';
import 'theme.dart';

/// Whether it is one; a test says so.
bool onPhone = Platform.isIOS;

const _app = MethodChannel('yamabiko');

enum Vpn { off, starting, on, stopping }

/// How the VPN is and, where it has ended by itself, why.
final vpn = ValueNotifier<(Vpn, String)>((Vpn.off, ''));

/// What the application was opened by, scanned with the camera or tapped
/// elsewhere: the line of an invitation or of a share, or a server's link.
final opened = ValueNotifier<String?>(null);

/// Hears what the application says from now on, and gives what starts yamabiko.
Future<CoreLauncher> phoneLauncher() async {
  void vpnIs(Object? now) {
    final [String state, String why] = (now as List).cast<String>();
    vpn.value = (
      Vpn.values.byName(state),
      why == 'memory'
          ? tr('The system ended the VPN, most likely for the memory it took.')
          : why
    );
  }

  _app.setMethodCallHandler((call) async => switch (call.method) {
        'vpn' => vpnIs(call.arguments),
        _ => opened.value = call.arguments as String,
      });
  final now = (await _app.invokeMapMethod<String, Object?>('hello'))!;
  settingsDir = now['folder'] as String;
  systemName = now['name'] as String;
  vpnIs(now['vpn']);
  opened.value = now['opened'] as String?;
  PhoneLauncher.none = now['configured'] != true;
  PhoneLauncher._home = '${now['home']}'.toLowerCase();
  return const PhoneLauncher();
}

/// Has the system open an address, by whatever it has for it.
Future<bool> openOutside(String address) async =>
    await _app.invokeMethod<bool>('open', address) ?? false;

/// Asks yamabiko: what runs in the VPN, or the application of what is its own
/// and, while the VPN is not on, of what it can say as well.
class PhoneClient extends http.BaseClient {
  static const _own = {'/config', '/config/fields', '/subscription', '/qr'};
  static const _too = {'/switch', '/nodes'};

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) async {
    final path = request.url.path, on = vpn.value.$1 == Vpn.on;
    final chooses = path == '/switch', own = _own.contains(path);
    final whom = own || !on && _too.contains(path) ? 'settings' : 'tunnel';
    final what = {
      'method': request.method,
      'target': '${request.url}'.substring(request.url.origin.length),
      'body': await utf8.decodeStream(request.finalize()),
    };
    Future<Map<String, Object?>?> ask(String whom) =>
        _app.invokeMapMethod<String, Object?>(whom, what);
    try {
      if (path == '/quit') {
        await _app.invokeMethod<void>('stop');
        return http.StreamedResponse(const Stream.empty(), 200);
      }
      var answer = await ask(whom);
      if (answer == null && request.method == 'GET' && vpn.value.$1 == Vpn.on) {
        answer = await ask(whom); // the application was put aside meanwhile
      }
      if (answer == null) throw http.ClientException('', request.url);
      final status = answer['status']! as int;
      var body = answer['body']! as Uint8List;
      if (request.method == 'POST' && status < 300 && (own || chooses)) {
        // What was chosen in the VPN is the choice for its next start too.
        if (chooses && on) await ask('settings');
        final took = await _app.invokeMethod<String>('apply');
        // The application says that it was saved, and the VPN whether it is in effect.
        if (path.startsWith('/config')) {
          body = utf8.encode(took == null ? '' : ': $took');
        }
      }
      return http.StreamedResponse(Stream.value(body), status,
          headers: const {'content-type': 'text/plain; charset=utf-8'});
    } on PlatformException catch (e) {
      throw http.ClientException(e.message ?? e.code, request.url);
    }
  }
}

/// Starts yamabiko by turning the VPN on.
class PhoneLauncher extends CoreLauncher {
  const PhoneLauncher() : super('', '');

  /// There is no configuration yet.
  static bool none = false;
  @override
  bool get first => none;
  @override
  bool get writes => true;
  @override
  bool get canBeService => false;

  static String _home = '';
  @override
  Future<String> home() async => _home;

  static Future<void> _do(String what, [Object? with_]) async {
    try {
      await _app.invokeMethod<void>(what, with_);
    } on PlatformException catch (e) {
      final why = e.message ?? '';
      throw StartFailed(why.isEmpty ? tr('no answer') : why);
    }
  }

  @override
  Future<CoreLauncher> start() async {
    await _do('start');
    return this;
  }

  @override
  Future<CoreLauncher> begin(String pasted,
      {required String home, required bool withSystem}) async {
    await _do('first', {'pasted': pasted, 'home': home});
    none = false;
    return start();
  }

  @override
  Future<Map<String, dynamic>> fields() async =>
      jsonDecode(await _read('/config/fields'));
  @override
  Future<String> text() => _read('/config');
  Future<String> _read(String path) =>
      PhoneClient().read(Uri.parse('http://localhost$path'));
}

/// The VPN's switch, and how it is.
class RunSwitch extends StatelessWidget {
  final Vpn now;

  /// It is on, and no server has answered it yet.
  final bool reaching;
  final ValueChanged<bool> onChanged;
  const RunSwitch(this.now,
      {super.key, this.reaching = false, required this.onChanged});

  @override
  Widget build(BuildContext context) =>
      Row(mainAxisSize: MainAxisSize.min, children: [
        Text(
            switch (now) {
              Vpn.off => tr('Stopped'),
              Vpn.starting => tr('Starting'),
              Vpn.stopping => tr('Stopping'),
              Vpn.on => reaching ? tr('Connecting') : tr('In service'),
            },
            style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w700,
                color: now != Vpn.on
                    ? context.inkSoft
                    : reaching
                        ? context.late
                        : context.running)),
        const SizedBox(width: 10),
        Switch(
            key: const ValueKey('run'),
            value: now == Vpn.on || now == Vpn.starting,
            onChanged: now == Vpn.off || now == Vpn.on ? onChanged : null),
      ]);
}

/// The tabs below the pages, where a thumb is.
class TabsBelow<T> extends StatelessWidget {
  final Map<T, (IconData, String)> tabs;
  final T at;
  final Iterable<T> unsaved;
  final ValueChanged<T> to;
  const TabsBelow(this.tabs,
      {super.key, required this.at, required this.unsaved, required this.to});

  @override
  Widget build(BuildContext context) => Container(
        decoration: BoxDecoration(
            color: context.board,
            border: Border(top: BorderSide(color: context.rule))),
        child: SafeArea(
          top: false,
          child: Row(children: [
            for (final MapEntry(key: t, value: (icon, label)) in tabs.entries)
              Expanded(
                child: TopTab(
                    icon: icon,
                    label: label,
                    selected: at == t,
                    unsaved: unsaved.contains(t),
                    shares: true,
                    onTap: () => to(t)),
              ),
          ]),
        ),
      );
}
