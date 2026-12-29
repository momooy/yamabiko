// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// A server of the network, seen to from here: where its clients go out and who
// they are, what it is set to, its log, and its own commands.

import 'dart:async';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'afar.dart';
import 'editing.dart';
import 'flowspage.dart';
import 'follow.dart';
import 'journeys.dart';
import 'l10n.dart';
import 'logs.dart';
import 'machines.dart';
import 'main.dart';
import 'rail.dart';
import 'settingspage.dart' show FormTheme, Group, Setting;
import 'theme.dart';

/// The bar over the pages of another machine: in the line's colour whole, so
/// that nobody takes it for this one.
class AfarBar extends StatelessWidget {
  final String name, detail;
  final List<(String key, String label)> pages;
  final String page;
  final void Function(String key) onPage;
  final VoidCallback onBack;
  final Future<void> Function() onRestart;
  final bool busy;
  const AfarBar(
      {super.key,
      required this.name,
      this.detail = '',
      required this.pages,
      required this.page,
      required this.onPage,
      required this.onBack,
      required this.onRestart,
      this.busy = false});

  @override
  Widget build(BuildContext context) {
    final on = Theme.of(context).colorScheme.onPrimary;
    return Material(
      color: context.lineColor,
      child: Padding(
        padding: const EdgeInsets.fromLTRB(14, 6, 20, 0),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            IconButton(
                key: const ValueKey('afar-back'),
                tooltip: tr('My machines'),
                onPressed: onBack,
                icon: Icon(Icons.arrow_back, color: on)),
            const SizedBox(width: 4),
            Expanded(
                child: Wrap(
                    spacing: 16,
                    crossAxisAlignment: WrapCrossAlignment.center,
                    children: [
                  ExitName(exitInside(name),
                      style: TextStyle(
                          fontSize: 22,
                          fontWeight: heavy,
                          letterSpacing: 0.4,
                          color: on)),
                  Text(detail,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                          fontSize: 12, color: on.withValues(alpha: 0.85))),
                ])),
            const SizedBox(width: 12),
            OutlinedButton.icon(
              key: const ValueKey('afar-restart'),
              onPressed: busy ? null : onRestart,
              style: OutlinedButton.styleFrom(
                  foregroundColor: on,
                  disabledForegroundColor: on.withValues(alpha: 0.7),
                  visualDensity: VisualDensity.compact,
                  side: BorderSide(color: on.withValues(alpha: 0.7))),
              icon: busy
                  ? SizedBox(
                      width: 14,
                      height: 14,
                      child:
                          CircularProgressIndicator(strokeWidth: 2, color: on))
                  : const Icon(Icons.restart_alt, size: 17),
              label: Text(tr('Restart')),
            ),
          ]),
          SingleChildScrollView(
            scrollDirection: Axis.horizontal,
            child: Row(children: [
              for (final (key, label) in pages)
                InkWell(
                  key: ValueKey('afar:$key'),
                  onTap: () => onPage(key),
                  child: Container(
                    padding: const EdgeInsets.fromLTRB(14, 6, 14, 7),
                    decoration: BoxDecoration(
                        border: Border(
                            bottom: BorderSide(
                                width: 3,
                                color: key == page ? on : Colors.transparent))),
                    child: Text(label,
                        style: TextStyle(
                            fontSize: 13,
                            fontWeight:
                                key == page ? FontWeight.w700 : FontWeight.w500,
                            color:
                                on.withValues(alpha: key == page ? 1 : 0.8))),
                  ),
                ),
            ]),
          ),
        ]),
      ),
    );
  }
}

class ServerView extends StatefulWidget {
  final Api api; // at the server
  final Machine machine;
  final Machines net;
  final Future<Machines> Function() machines;
  final VoidCallback onBack;
  const ServerView(
      {super.key,
      required this.api,
      required this.machine,
      required this.net,
      required this.machines,
      required this.onBack});

  @override
  State<ServerView> createState() => _ServerViewState();
}

class _ServerViewState extends State<ServerView> {
  String _page = 'service';
  About? _about;
  String? _error;
  bool _again = false; // it is being started again

  String get _name => widget.machine.name;

  @override
  void initState() {
    super.initState();
    _ask();
  }

  Future<void> _ask() async {
    try {
      final a = await widget.api.about();
      if (mounted) {
        setState(() {
          _about = a;
          _error = null;
        });
      }
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
    }
  }

  Future<void> _restart() async {
    setState(() => _again = true);
    try {
      await widget.api.beginAgain();
      await _ask();
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
    }
    if (mounted) setState(() => _again = false);
  }

  static String _since(DateTime? began) {
    if (began == null) return '';
    final up = DateTime.now().toUtc().difference(began.toUtc());
    return up.inDays > 0
        ? tr('up {n} d', {'n': up.inDays})
        : up.inHours > 0
            ? tr('up {n} h', {'n': up.inHours})
            : tr('up {n} min', {'n': up.inMinutes});
  }

  @override
  Widget build(BuildContext context) {
    final a = _about;
    return Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
      AfarBar(
        name: _name,
        detail: a == null
            ? ''
            : [
                '${tr('Server')} ${a.version}',
                a.system,
                widget.machine.inside,
                _since(a.began),
              ].where((s) => s.isNotEmpty).join('  ·  '),
        pages: [
          ('service', tr('Service')),
          ('settings', tr('Settings')),
          ('flows', tr('Connections')),
          ('log', tr('Log')),
          ('commands', tr('Commands')),
        ],
        page: _page,
        onPage: (p) => setState(() => _page = p),
        onBack: widget.onBack,
        busy: _again,
        onRestart: _restart,
      ),
      if (_error != null)
        Padding(
            padding: EdgeInsets.fromLTRB(context.side, 10, context.side, 0),
            child: Text(_error!,
                style: TextStyle(fontSize: 12, color: context.stopped))),
      Expanded(
        child: switch (_page) {
          'settings' => ServerSettingsView(
              key: const ValueKey('server-settings'),
              api: widget.api,
              onSet: _ask),
          'flows' => FlowsView.of(
              key: const ValueKey('server-flows'),
              whose: tr('Client'),
              read: ([_]) => widget.api.clientFlows(widget.net, a?.out ?? '')),
          'log' => LogsView(
              key: const ValueKey('server-log'), read: widget.api.serverLogs),
          'commands' => CommandsView(
              api: widget.api,
              at: widget.machine.at.firstOrNull ?? '',
              program: 'tsubasa-tun'),
          _ => _ServicePage(
              api: widget.api,
              machine: widget.machine,
              net: widget.net,
              machines: widget.machines,
              about: a,
              onChanged: _ask),
        },
      ),
    ]);
  }
}

/// Where the clients go out, and who they are.
class _ServicePage extends StatefulWidget {
  final Api api;
  final Machine machine;
  final Machines net;
  final Future<Machines> Function() machines;
  final About? about;
  final Future<void> Function() onChanged;
  const _ServicePage(
      {required this.api,
      required this.machine,
      required this.net,
      required this.machines,
      required this.about,
      required this.onChanged});

  @override
  State<_ServicePage> createState() => _ServicePageState();
}

class _ServicePageState extends State<_ServicePage> with Follow {
  List<Client>? _clients;
  Map<String, (double down, double up)> _rates = const {};
  DateTime? _at;
  String? _error;
  bool _moving = false;

  @override
  Future<String?> ask(String? since) async {
    try {
      final now = await widget.api.clients(widget.net);
      if (!mounted) return null;
      final at = DateTime.now();
      final secs = _at == null ? 0.0 : at.difference(_at!).inMicroseconds / 1e6;
      final was = {for (final c in _clients ?? const <Client>[]) c.name: c};
      setState(() {
        _rates = {
          if (secs > 0)
            for (final c in now)
              if (was[c.name] case final b?)
                c.name: (
                  (c.down - b.down).clamp(0, 1 << 60) / secs,
                  (c.up - b.up).clamp(0, 1 << 60) / secs
                )
        };
        _clients = now;
        _at = at;
        _error = null;
      });
      return '';
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
      return null;
    }
  }

  Future<void> _route() async {
    final a = widget.about!, m = widget.machine;
    final to = await showDialog<String>(
        context: context,
        builder: (_) => JourneyDialog(
            title: tr('Exit for the clients of {name}', {'name': m.name}),
            from: m.name,
            exits: Exits([
              for (final e in widget.net.all)
                if (e.exit && e.id != m.id) exitInside(e.name)
            ]),
            now: a.out,
            itself: true,
            net: widget.net,
            machines: widget.machines));
    if (to == null || to == a.out || !mounted) return;
    setState(() => _moving = true);
    try {
      await widget.api.clientsOut(to);
      await widget.onChanged();
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(behavior: SnackBarBehavior.floating, content: Text('$e')));
      }
    }
    if (mounted) setState(() => _moving = false);
  }

  @override
  Widget build(BuildContext context) {
    final a = widget.about, inside = insideExit(a?.out ?? '');
    final to = inside == null ? null : widget.net.named(inside.$1);
    final way = to == null
        ? null
        : widget.net
            .journeys(widget.machine, to)
            .where((j) => j.by == inside!.$2)
            .firstOrNull;
    return ListView(
        padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 28),
        children: [
          BarHeading(tr('Exit for its clients'),
              trailing: OutlinedButton.icon(
                  key: const ValueKey('server-route'),
                  onPressed: a == null || _moving ? null : _route,
                  icon: _moving
                      ? const SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.alt_route, size: 16),
                  label: Text(tr('Change')))),
          Container(
            padding: const EdgeInsets.fromLTRB(18, 14, 18, 12),
            decoration: BoxDecoration(
                color: context.board,
                border: Border.all(color: context.lineColor)),
            child: a == null
                ? SizedBox(height: JourneyLine.height(context))
                : a.out.isEmpty
                    ? SizedBox(
                        height: JourneyLine.height(context),
                        child: Align(
                            alignment: Alignment.centerLeft,
                            child: Text(tr('Direct, over its own connection.'),
                                style: TextStyle(
                                    fontSize: 14, color: context.ink))))
                    : Row(children: [
                        Expanded(
                            child: JourneyLine(
                                context.narrow ? '' : widget.machine.name,
                                way == null || way.legs.isEmpty
                                    ? [
                                        if (inside!.$2.isNotEmpty)
                                          (inside.$2, 0),
                                        (inside.$1, 0)
                                      ]
                                    : way.legs)),
                        if (!a.outThere)
                          Text(tr('unreachable'),
                              style: TextStyle(
                                  fontSize: 12.5, color: context.stopped)),
                      ]),
          ),
          BarHeading(tr('Clients'),
              trailing: _error == null
                  ? null
                  : Text(tr('no contact'),
                      style: TextStyle(fontSize: 12, color: context.stopped))),
          _table(),
        ]);
  }

  static const double _rate = 104, _all = 92;

  Widget _table() {
    final scheme = Theme.of(context).colorScheme;
    Widget cells(Widget name, Widget down, Widget up, Widget all) =>
        LayoutBuilder(
            builder: (context, box) => Row(children: [
                  Expanded(child: name),
                  SizedBox(width: context.letters(_rate), child: down),
                  if (box.maxWidth > context.letters(420))
                    SizedBox(width: context.letters(_rate), child: up),
                  if (box.maxWidth > context.letters(560))
                    SizedBox(width: context.letters(_all), child: all),
                ]));
    Widget right(String text, [TextStyle? style]) => Text(text,
        textAlign: TextAlign.right,
        maxLines: 1,
        style: TextStyle(
            fontSize: 13,
            color: context.ink,
            fontFeatures: const [FontFeature.tabularFigures()]).merge(style));
    final head = TextStyle(fontSize: 10, height: 1.2, color: context.inkSoft);
    String speed(double v) =>
        v < 13 ? '' : '${rateParts(v).$1} ${rateParts(v).$2}';
    // Those with something open first, then by what they have had.
    final all = [...?_clients]..sort((a, b) {
        final by = (b.sessions > 0 ? 1 : 0) - (a.sessions > 0 ? 1 : 0);
        return by != 0 ? by : (b.up + b.down).compareTo(a.up + a.down);
      });
    return Container(
      decoration: BoxDecoration(
          color: context.board, border: Border.all(color: context.rule)),
      child: Column(children: [
        Ruled(
            shaded: false,
            tallest: 19,
            hour: context.lineColor,
            child: cells(
                Text(tr('Client'), style: head),
                right(tr('Down'), head),
                right(tr('Up'), head),
                right(tr('In all'), head))),
        if (_clients != null && all.isEmpty)
          Padding(
              padding: const EdgeInsets.all(16),
              child: Text(tr('None yet.'),
                  style: TextStyle(fontSize: 13, color: context.inkSoft))),
        for (final (i, c) in all.indexed)
          Ruled(
            key: ValueKey('client:${c.name}'),
            shaded: i.isEven,
            hour: c.sessions > 0 ? context.lineColor : Ruled.pale(context),
            number: Text('${c.flows}',
                style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: c.sessions > 0 ? scheme.onPrimary : context.ink)),
            child: cells(
                Row(children: [
                  Flexible(
                    child: Text(
                        c.name.isEmpty
                            ? tr('with the shared password')
                            : c.name,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w700,
                            color: c.sessions > 0
                                ? context.ink
                                : context.inkFaint)),
                  ),
                  if (c.machine) ...[
                    const SizedBox(width: 6),
                    Plate(tr('Machine'), color: context.inkSoft),
                  ],
                ]),
                right(speed(_rates[c.name]?.$1 ?? 0)),
                right(speed(_rates[c.name]?.$2 ?? 0)),
                right(c.up + c.down > 0 ? amount(c.up + c.down) : '',
                    TextStyle(fontSize: 12, color: context.inkSoft))),
          ),
      ]),
    );
  }
}

/// What the server is set to. The few that change how it is reached and how
/// fast it is have words of their own; the rest are as the program has them.
class ServerSettingsView extends StatefulWidget {
  final Api api;
  final Future<void> Function() onSet;
  const ServerSettingsView({super.key, required this.api, required this.onSet});

  @override
  State<ServerSettingsView> createState() => _ServerSettingsViewState();
}

class _ServerSettingsViewState extends State<ServerSettingsView> {
  List<ServerSetting>? _all;
  String _fixed = '';
  final Map<String, String?> _set = {}; // null: as if it had none
  final _find = TextEditingController();
  int _loads = 0;
  DateTime? _trying;
  Timer? _tick;
  String? _said;
  bool _good = true;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _tick?.cancel();
    _find.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final (all, fixed) = await widget.api.serverSettings();
      if (!mounted) return;
      setState(() {
        _all = all;
        _fixed = fixed;
        _set.clear();
        _loads++;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _said = '$e';
          _good = false;
        });
      }
    }
  }

  Future<void> _apply() async {
    setState(() {
      _trying = DateTime.now();
      _said = null;
    });
    _tick = Timer.periodic(
        const Duration(seconds: 1), (_) => mounted ? setState(() {}) : null);
    String said;
    var good = true;
    try {
      final straight = await widget.api.setServer(Map.of(_set));
      said = straight
          ? tr('The new settings are in effect.')
          : tr('The new settings are in effect, but it can now be reached '
              'only via another machine: check that the new port is open.');
      good = straight;
      await _load();
      await widget.onSet();
    } catch (e) {
      said = _refusal('$e');
      good = false;
    }
    _tick?.cancel();
    if (!mounted) return;
    setState(() {
      _trying = null;
      _said = said;
      _good = good;
    });
  }

  /// Why it does not run with them, in the panel's words where it has some.
  static String _refusal(String said) {
    if (said.contains('gone back') || said.contains('goes back')) {
      return tr('It could not be reached with the new settings and has '
          'returned to the old ones. Its log gives the reason.');
    }
    final m =
        RegExp(r'would not begin with that: (?:[\d/]+ [\d:]+ )?(?:\S+: )?')
            .firstMatch(said);
    return m == null
        ? said
        : tr('It cannot start with these settings: {why}',
            {'why': said.substring(m.end)});
  }

  ServerSetting? _of(String name) =>
      _all?.where((s) => s.name == name).firstOrNull;

  String _value(ServerSetting s) =>
      _set.containsKey(s.name) ? _set[s.name] ?? s.usual : s.value;

  void _change(ServerSetting s, String value) => setState(() {
        if (value == s.value) {
          _set.remove(s.name);
        } else {
          _set[s.name] = value == s.usual ? null : value;
        }
      });

  bool _canSet(ServerSetting s) =>
      _fixed.isEmpty && s.fixed.isEmpty && _trying == null;

  static List<String> get _known => [
        'transport',
        'listen',
        'max-rate',
        'look-site',
        'streams',
        'gateway',
        'fec'
      ];

  /// One of the few with words of its own; nothing where the server has none.
  List<Widget> _known1(String name, String label, String help,
      {Map<String, String>? options, String hint = ''}) {
    final s = _of(name);
    if (s == null) return const [];
    return [
      Setting(
          label: label,
          help: s.fixed.isEmpty ? help : s.fixed,
          control: options == null
              ? _control(s, hint: hint)
              : SizedBox(
                  width: 280,
                  child: DropdownButtonFormField<String>(
                      key: ValueKey('server:$name#$_loads'),
                      isExpanded: true,
                      initialValue: _value(s),
                      items: [
                        for (final o in {...options.keys, s.value})
                          DropdownMenuItem(
                              value: o,
                              child: Text(options[o] ?? o,
                                  overflow: TextOverflow.ellipsis))
                      ],
                      onChanged: _canSet(s) ? (v) => _change(s, v!) : null)))
    ];
  }

  Widget _control(ServerSetting s, {String hint = '', double width = 280}) =>
      s.onOff
          ? Switch(
              key: ValueKey('server:${s.name}'),
              value: _value(s) == 'true',
              onChanged: _canSet(s) ? (v) => _change(s, '$v') : null)
          : SizedBox(
              width: width,
              child: Field(
                key: ValueKey('server:${s.name}#$_loads'),
                initialValue: s.value,
                enabled: _canSet(s),
                decoration: InputDecoration(
                    isDense: true, hintText: hint.isEmpty ? s.usual : hint),
                onChanged: (v) => _change(s, v.trim()),
              ));

  @override
  Widget build(BuildContext context) {
    final all = _all;
    if (all == null) {
      return Center(
          child: _said == null
              ? const CircularProgressIndicator()
              : Text(_said!, style: TextStyle(color: context.stopped)));
    }
    final want = _find.text.trim().toLowerCase();
    final rest = [
      for (final s in all)
        if (!_known.contains(s.name) &&
            (want.isEmpty ||
                '${s.name} ${s.usage}'.toLowerCase().contains(want)))
          s
    ]..sort((a, b) {
        // What somebody has set first.
        final by = (b.value != b.usual ? 1 : 0) - (a.value != a.usual ? 1 : 0);
        return by != 0 ? by : a.name.compareTo(b.name);
      });
    final secs =
        _trying == null ? 0 : DateTime.now().difference(_trying!).inSeconds;
    return FormTheme(
      child: Column(children: [
        Expanded(
          child: ListView(
              padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 20),
              children: [
                Align(
                  alignment: Alignment.topLeft,
                  child: ConstrainedBox(
                    constraints: const BoxConstraints(maxWidth: 940),
                    child: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        children: [
                          Group(
                              title: tr('Mode'),
                              note: _fixed.isEmpty ? null : _fixed,
                              children: [
                                ..._known1('transport', tr('Transport'),
                                    tr('What the server accepts; each client chooses.'),
                                    options: {
                                      'udp': 'UDP',
                                      'faketcp': tr('Fake-TCP'),
                                      'auto': tr('UDP and fake-TCP'),
                                    }),
                                ..._known1('listen', tr('Listens at'),
                                    tr('One port or a range, such as :15300-15310.'),
                                    hint: ':15300'),
                                ..._known1(
                                    'max-rate',
                                    tr('Speed limit'),
                                    tr('For everything it sends: the speed of its line, such as '
                                        '200M.'),
                                    hint: tr('none')),
                                ..._known1(
                                    'look-site',
                                    tr('Site shown to probes'),
                                    tr('A probe is answered with this site. Empty: the site each '
                                        'client names.'),
                                    hint: 'www.example.org:443'),
                                ..._known1('streams', tr('TCP as streams'),
                                    tr('Off, downloads are slow on a path that loses packets.')),
                                ..._known1('gateway', tr('Internet exit'),
                                    tr('For traffic that goes as packets: DNS, games, ping.')),
                                ..._known1('fec', tr('Loss repair'),
                                    tr('For traffic that goes as packets.')),
                              ]),
                          Group(title: tr('Other settings'), trailing: [
                            SizedBox(
                              width: 220,
                              height: 34,
                              child: Field(
                                key: const ValueKey('server-find'),
                                controller: _find,
                                onChanged: (_) => setState(() {}),
                                style: const TextStyle(fontSize: 13),
                                decoration: InputDecoration(
                                    isDense: true,
                                    prefixIcon:
                                        const Icon(Icons.search, size: 16),
                                    prefixIconConstraints: const BoxConstraints(
                                        minWidth: 32, minHeight: 0),
                                    hintText: tr('Find'),
                                    contentPadding: const EdgeInsets.symmetric(
                                        horizontal: 8, vertical: 8)),
                              ),
                            ),
                          ], children: [
                            for (final s in rest)
                              _Plain(s,
                                  changed: _set.containsKey(s.name),
                                  control: _control(s, width: 240)),
                          ]),
                        ]),
                  ),
                ),
              ]),
        ),
        if (_set.isNotEmpty || _trying != null || _said != null)
          Container(
            padding: EdgeInsets.fromLTRB(context.side, 10, context.side, 12),
            decoration: BoxDecoration(
                color: context.board,
                border: Border(top: BorderSide(color: context.rule))),
            child: Row(children: [
              Expanded(
                child: Text(
                    _trying != null
                        ? tr('Restarting with the new settings … {n} s',
                            {'n': secs})
                        : _said ??
                            tr(
                                'Applying restarts the server. If it cannot be reached '
                                'afterwards, it returns to the old settings within a '
                                'minute.'),
                    key: const ValueKey('server-note'),
                    style: TextStyle(
                        fontSize: 12.5,
                        height: 1.35,
                        color: _said == null || _good
                            ? context.inkSoft
                            : context.stopped)),
              ),
              const SizedBox(width: 16),
              if (_set.isNotEmpty && _trying == null) ...[
                TextButton(
                    onPressed: () => setState(() {
                          _set.clear();
                          _said = null;
                          _loads++;
                        }),
                    child: Text(tr('Undo'))),
                const SizedBox(width: 8),
              ],
              FilledButton.icon(
                  key: const ValueKey('server-apply'),
                  onPressed: _set.isEmpty || _trying != null ? null : _apply,
                  icon: _trying != null
                      ? const SizedBox(
                          width: 14,
                          height: 14,
                          child: CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.check, size: 18),
                  label: Text(_set.length == 1
                      ? tr('Apply 1 change')
                      : tr('Apply {n} changes', {'n': _set.length}))),
            ]),
          ),
      ]),
    );
  }
}

/// A setting by the program's own name for it, and its own words.
class _Plain extends StatelessWidget {
  final ServerSetting s;
  final bool changed;
  final Widget control;
  const _Plain(this.s, {required this.changed, required this.control});

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.fromLTRB(16, 9, 16, 9),
        child: Row(crossAxisAlignment: CrossAxisAlignment.center, children: [
          Expanded(
            child:
                Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(s.name,
                  style: mono.copyWith(
                      fontSize: 13,
                      fontWeight: changed || s.value != s.usual
                          ? FontWeight.w700
                          : FontWeight.w400,
                      color: changed ? context.lineColor : context.ink)),
              const SizedBox(height: 2),
              Text(s.fixed.isEmpty ? s.usage : s.fixed,
                  maxLines: 2,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      fontSize: 11.5, height: 1.35, color: context.inkSoft)),
            ]),
          ),
          const SizedBox(width: 20),
          control,
        ]),
      );
}

/// The server's own program, run there with what is typed.
class CommandsView extends StatefulWidget {
  final Api api;
  final String at, program;
  const CommandsView(
      {super.key, required this.api, required this.at, required this.program});

  @override
  State<CommandsView> createState() => _CommandsViewState();
}

class _CommandsViewState extends State<CommandsView> {
  final _line = TextEditingController(), _scroll = ScrollController();
  final _said = StringBuffer();
  StreamSubscription<String>? _runs;

  @override
  void dispose() {
    _runs?.cancel();
    _line.dispose();
    _scroll.dispose();
    super.dispose();
  }

  void _run(String line) {
    final args = words(line);
    if (args.isEmpty || _runs != null) return;
    void say(String text) {
      if (!mounted) return;
      setState(() => _said.write(text));
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (_scroll.hasClients) {
          _scroll.jumpTo(_scroll.position.maxScrollExtent);
        }
      });
    }

    void over() {
      _runs = null;
      if (mounted) setState(() {});
    }

    say('${_said.isEmpty ? '' : '\n'}\$ ${widget.program} ${line.trim()}\n');
    setState(() => _runs =
            widget.api.run(args).listen(say, onDone: over, onError: (Object e) {
          say('$e\n');
          over();
        }, cancelOnError: true));
  }

  void _stop() {
    _runs?.cancel();
    setState(() {
      _runs = null;
      _said.write('[${tr('stopped')}]\n');
    });
  }

  static final _mono = mono.copyWith(fontSize: 12.5, height: 1.5);

  @override
  Widget build(BuildContext context) {
    final host = widget.at.contains(':')
        ? widget.at.substring(0, widget.at.lastIndexOf(':'))
        : widget.at;
    return Padding(
      padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 20),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        BarHeading(tr('Commands')),
        Row(children: [
          Text(widget.program,
              style: _mono.copyWith(
                  fontWeight: FontWeight.w700, color: context.ink)),
          const SizedBox(width: 10),
          Expanded(
            child: Field(
              key: const ValueKey('command'),
              controller: _line,
              style: _mono,
              autofocus: true,
              onChanged: (_) => setState(() {}),
              onFieldSubmitted: _run,
              decoration:
                  const InputDecoration(isDense: true, hintText: '-help'),
            ),
          ),
          const SizedBox(width: 10),
          _runs == null
              ? FilledButton.icon(
                  key: const ValueKey('command-run'),
                  onPressed:
                      _line.text.trim().isEmpty ? null : () => _run(_line.text),
                  icon: const Icon(Icons.play_arrow, size: 18),
                  label: Text(tr('Run')))
              : FilledButton.tonalIcon(
                  key: const ValueKey('command-stop'),
                  onPressed: _stop,
                  icon: const Icon(Icons.stop, size: 18),
                  label: Text(tr('Stop'))),
        ]),
        const SizedBox(height: 10),
        Wrap(spacing: 8, runSpacing: 6, children: [
          for (final (label, line) in [
            (tr('Client links'), '-link ${host.isEmpty ? '…' : host}'),
            (tr('Version'), '-version'),
            (tr('Options'), '-help'),
          ])
            ActionChip(
                key: ValueKey('ready:$line'),
                label: Text(label),
                onPressed: _runs != null
                    ? null
                    : () {
                        _line.text = line;
                        if (!line.contains('…')) _run(line);
                        setState(() {});
                      }),
        ]),
        const SizedBox(height: 12),
        Expanded(
          child: Container(
            padding: const EdgeInsets.fromLTRB(14, 10, 6, 10),
            decoration: BoxDecoration(
                color: context.board, border: Border.all(color: context.rule)),
            child: Stack(children: [
              SelectionArea(
                child: SingleChildScrollView(
                  controller: _scroll,
                  child: SizedBox(
                      width: double.infinity,
                      child: Text(_said.toString(),
                          key: const ValueKey('command-said'),
                          style: _mono.copyWith(color: context.ink))),
                ),
              ),
              if (_said.isNotEmpty)
                Positioned(
                    top: 0,
                    right: 0,
                    child: IconButton(
                        tooltip: tr('Copy'),
                        iconSize: 18,
                        onPressed: () => Clipboard.setData(
                            ClipboardData(text: _said.toString())),
                        icon: Icon(Icons.copy, color: context.inkSoft))),
            ]),
          ),
        ),
      ]),
    );
  }
}
