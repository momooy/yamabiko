// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// One's own machines, as the strip over a train's door has the stations: how
// long it is to each, where to change, and what there is at each.

import 'package:material_ui/material_ui.dart';

import 'afar.dart';
import 'follow.dart';
import 'joining.dart';
import 'journeys.dart';
import 'l10n.dart';
import 'machines.dart';
import 'main.dart';
import 'rail.dart';
import 'serverpage.dart';
import 'sharing.dart';
import 'theme.dart';
import 'things.dart';

/// What a machine said of itself when it was asked.
class _Seen {
  final About? server; // null: another yamabiko
  final Exits exits;
  final String out;
  final String problem;
  final bool refused; // it is not to be seen to from here
  final DateTime when;
  _Seen(
      {this.server,
      this.exits = const Exits(),
      this.out = '',
      this.problem = '',
      this.refused = false})
      : when = DateTime.now();
}

class MachinesView extends StatefulWidget {
  final Api api;

  /// The exits of this machine's yamabiko, and the one in use.
  final Exits exits;
  final String active;
  final Future<void> Function(String exit) onSwitch;

  /// As of [JourneyDialog].
  final int? Function(String exit)? far;

  /// Has that known as it is now.
  final Future<void> Function()? check;

  /// Goes to this machine's own service.
  final VoidCallback onHere;

  /// As of [Beginning]; a share that is opened where this machine is in a
  /// network is asked about as one that is pasted there.
  final (String, bool)? line;
  final VoidCallback? onTaken;

  /// The pages of another machine's yamabiko.
  final Widget Function(Machine m, VoidCallback back) afar;
  const MachinesView(
      {super.key,
      required this.api,
      this.exits = const Exits(),
      this.active = '',
      required this.onSwitch,
      this.far,
      this.check,
      required this.onHere,
      this.line,
      this.onTaken,
      required this.afar});

  @override
  State<MachinesView> createState() => _MachinesViewState();
}

class _MachinesViewState extends State<MachinesView> with Follow {
  Machines? _net;
  String? _error;
  final Map<String, _Seen> _seen = {};
  final Map<String, List<Thing>> _things = {};
  final Map<String, DateTime> _thingsAt = {}; // when each was asked for them
  final Set<String> _asked = {}, _busy = {};
  String? _open; // the machine whose pages are shown

  @override
  Future<String?> ask(String? since) async {
    try {
      final n = await widget.api.machines(since);
      if (!mounted) return null;
      setState(() {
        _net = n;
        _error = null;
      });
      _receive();
      final can = n.here?.can ?? const {};
      for (final m in n.all) {
        if (!n.there.contains(m.id)) continue;
        if (m.id == n.self || can.contains('open')) {
          _findOn(m.name, here: m.id == n.self);
        }
        if (m.id != n.self && can.contains('manage')) _look(m.name);
      }
      for (final m in n.shared.expand((s) => s.machines)) {
        if (m.rttMs > 0) _findOn(m.name);
      }
      return n.since ?? '';
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
      return null;
    }
  }

  @override
  void didUpdateWidget(MachinesView old) {
    super.didUpdateWidget(old);
    if (widget.line != old.line) _receive();
  }

  /// Asks about a line that came while this machine is in a network.
  void _receive() {
    final n = _net, line = widget.line;
    if (line == null || n == null || n.state != 'in') return;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted || widget.line != line) return;
      widget.onTaken?.call();
      showDialog<void>(
          context: context,
          builder: (_) =>
              ReceiveDialog(widget.api, n.here!.name, line: line.$1));
    });
  }

  /// Asks what there is on a machine, unless it was just now.
  Future<void> _findOn(String name, {bool here = false}) async {
    final was = _thingsAt[name], now = DateTime.now();
    if (was != null && now.difference(was) < const Duration(minutes: 1)) return;
    _thingsAt[name] = now;
    try {
      final its = await (here ? widget.api : widget.api.of(name)).things();
      if (mounted) setState(() => _things[name] = its);
    } catch (_) {
      _thingsAt.remove(name); // with the next news of the network
    }
  }

  /// Asks a machine what it is and where it goes out, unless it was just now.
  Future<void> _look(String name, {bool again = false}) async {
    final was = _seen[name];
    if (_asked.contains(name) ||
        !again &&
            was != null &&
            DateTime.now().difference(was.when) < const Duration(minutes: 1)) {
      return;
    }
    _asked.add(name);
    _Seen now;
    try {
      final at = widget.api.of(name);
      final about = await at.about();
      if (about.server) {
        now = _Seen(server: about, out: about.out);
      } else {
        final s = await at.status();
        now = _Seen(exits: s.exits, out: s.active);
      }
    } on NoContact {
      _asked.remove(name);
      return; // it is this machine's own yamabiko that did not answer
    } catch (e) {
      now = _Seen(problem: '$e', refused: e is NotManaged);
    }
    _asked.remove(name);
    if (mounted) setState(() => _seen[name] = now);
  }

  /// Whether a machine is a server, by what it says or said last.
  bool? _server(Machine m) {
    final s = _seen[m.name];
    if (s != null && s.problem.isEmpty) return s.server != null;
    return m.runs.isEmpty ? null : !m.runs.startsWith('yamabiko');
  }

  void _show(Machine m) =>
      m.id == _net!.self ? widget.onHere() : setState(() => _open = m.name);

  Future<void> _route(Machine m) async {
    final here = m.id == _net!.self, seen = _seen[m.name];
    final server = !here && seen?.server != null;
    final now = here ? widget.active : seen!.out;
    final checked = here ? widget.check?.call() : null;
    final to = await showDialog<String>(
        context: context,
        builder: (_) => JourneyDialog(
              title: server
                  ? tr('Exit for the clients of {name}', {'name': m.name})
                  : here
                      ? tr('Exit for this machine')
                      : tr('Exit for {name}', {'name': m.name}),
              from: m.name,
              exits: here
                  ? widget.exits
                  : server
                      ? Exits([
                          for (final e in _net!.all)
                            if (e.exit && e.id != m.id) exitInside(e.name)
                        ])
                      : seen!.exits,
              now: now,
              itself: server || (here ? widget.exits : seen!.exits).onlyInside,
              net: _net,
              machines: widget.api.machines,
              far: here ? widget.far : null,
              checked: checked,
            ));
    if (to == null || to == now || !mounted) return;
    setState(() => _busy.add(m.name));
    try {
      if (here) {
        await widget.onSwitch(to);
      } else {
        final at = widget.api.of(m.name);
        await (server ? at.clientsOut(to) : at.switchExit(to));
        await _look(m.name, again: true);
      }
    } catch (e) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(behavior: SnackBarBehavior.floating, content: Text('$e')));
      }
    }
    if (mounted) setState(() => _busy.remove(m.name));
  }

  @override
  Widget build(BuildContext context) {
    final n = _net, open = n?.named(_open ?? '');
    if (open != null) {
      void back() {
        setState(() => _open = null);
        _look(open.name, again: true);
      }

      if (!(_server(open) ?? true)) return widget.afar(open, back);
      return ServerView(
          key: ValueKey('server:${open.name}'),
          api: widget.api.of(open.name),
          machine: open,
          net: n!,
          machines: widget.api.machines,
          onBack: back);
    }
    return ListView(
        padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 28),
        children: [
          BarHeading(tr('My machines'),
              trailing: n == null || n.state != 'in'
                  ? null
                  : Text(
                      tr('{n} of {all} online', {
                        'n': n.all.where((m) => n.there.contains(m.id)).length,
                        'all': n.all.length
                      }),
                      style: TextStyle(fontSize: 12, color: context.inkSoft))),
          if (n != null)
            ...switch (n.state) {
              'in' => [_board(n), Comings(widget.api, n)],
              'off' => [
                  Beginning(widget.api,
                      line: widget.line, onTaken: widget.onTaken)
                ],
              'coming' => [
                  _alone(
                      tr('Joining …'),
                      lostWord(n.lost) ??
                          tr('An invitation is for one machine and valid for '
                              'a day. If this one fails, request another.'),
                      tr('Cancel'),
                      waits: true)
                ],
              'late' => [
                  _alone(
                      tr('This invitation is no longer valid'),
                      tr('It was used, has expired or was withdrawn. Request '
                          'another.'),
                      tr('Join again'))
                ],
              'out' => [
                  _alone(
                      tr('This machine was removed from the network'),
                      tr('A new invitation lets it join again.'),
                      tr('Join again'))
                ],
              _ => [
                  Text(
                      tr('Needs yamabiko to run as a network adapter (Settings).'),
                      style: TextStyle(fontSize: 12, color: context.inkSoft))
                ],
            },
          if (n != null && n.shared.isNotEmpty) ...[
            BarHeading(tr('Shared by others')),
            _sharedBoard(n.shared),
          ],
          if (n != null && GuestBoard.any(n)) ...[
            BarHeading(tr('Shared with others')),
            GuestBoard(widget.api, n, _things),
          ],
          for (final wrong in [_error ?? '', n?.error ?? ''])
            if (wrong.isNotEmpty)
              Padding(
                  padding: const EdgeInsets.only(top: 8),
                  child: Text(wrong,
                      style: TextStyle(fontSize: 12, color: context.stopped))),
        ]);
  }

  /// This machine is not with the others, and what ends that.
  Widget _alone(String title, String about, String does,
          {bool waits = false}) =>
      Container(
        padding: const EdgeInsets.fromLTRB(20, 16, 16, 16),
        decoration: BoxDecoration(
            color: context.board, border: Border.all(color: context.lineColor)),
        child: Row(children: [
          if (waits) ...[
            const SizedBox(
                width: 18,
                height: 18,
                child: CircularProgressIndicator(strokeWidth: 2.5)),
            const SizedBox(width: 16),
          ],
          Expanded(
            child:
                Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(title,
                  style: TextStyle(
                      fontSize: 16, fontWeight: heavy, color: context.ink)),
              const SizedBox(height: 3),
              Text(about,
                  style: TextStyle(
                      fontSize: 12, height: 1.4, color: context.inkSoft)),
            ]),
          ),
          const SizedBox(width: 12),
          TextButton(
              key: const ValueKey('net-clear'),
              onPressed: () async {
                try {
                  await widget.api.leaveNetwork();
                } catch (e) {
                  if (mounted) setState(() => _error = '$e');
                }
              },
              child: Text(does)),
        ]),
      );

  Widget _board(Machines n) {
    // Down the line as they stand: under each, those that are reached by it.
    final under = <String, List<Machine>>{}, line = <Machine>[];
    for (final m in n.all) {
      final by = n.changeFor(m);
      by == null || n.changeFor(by) != null
          ? line.add(m)
          : (under[by.id] ??= []).add(m);
    }
    final there = line.where((m) => n.there.contains(m.id)).length;
    final rows = <Widget>[];
    for (final (i, m) in line.indexed) {
      final its = under[m.id] ?? const <Machine>[];
      final on = i < there;
      rows.add(_row(n, m, rows.length,
          _Strip(up: on && i > 0, down: i + 1 < there, forks: its.isNotEmpty)));
      for (final (j, b) in its.indexed) {
        rows.add(_row(
            n,
            b,
            rows.length,
            _Strip(
                branch: true, past: i + 1 < there, down: j + 1 < its.length)));
      }
    }
    return Container(
      decoration: BoxDecoration(
          color: context.board, border: Border.all(color: context.lineColor)),
      clipBehavior: Clip.antiAlias,
      child: Column(children: [_heads(), ...rows]),
    );
  }

  /// The machines of others: a line of another company's, on the same map.
  Widget _sharedBoard(List<Share> shares) => Container(
        decoration: BoxDecoration(
            color: context.board, border: Border.all(color: context.lineColor)),
        child: Column(children: [
          for (final (i, s) in shares.indexed) ...[
            if (i > 0) Divider(height: 1, color: context.rule),
            if (s.state != 'in')
              _sharedRow(s, null, true, true)
            else
              for (final (j, m) in s.machines.indexed)
                _sharedRow(s, m, j == 0, j == s.machines.length - 1),
          ],
        ]),
      );

  Widget _sharedRow(Share s, SharedMachine? m, bool first, bool last) {
    final there = (m?.rttMs ?? 0) > 0;
    final things = m == null ? null : _things[m.name];
    final shown = {for (final t in things ?? const <Thing>[]) ':${t.port}'};
    final small = TextStyle(fontSize: 11.5, color: context.inkSoft);
    return Stack(key: ValueKey('shared:${m?.name ?? s.id}'), children: [
      Positioned(
          left: 0,
          top: 0,
          bottom: 0,
          width: _Strip.width,
          child: CustomPaint(
              painter: _OtherLinePainter(!first, !last, there, context.inkSoft,
                  context.board, context.inkFaint))),
      Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        SizedBox(
          height: _tall,
          child: _cells(
            const SizedBox(),
            m == null
                ? const SizedBox()
                : there
                    ? Text(JourneyLine.ms(m.rttMs),
                        style: TextStyle(
                            fontSize: 25,
                            fontWeight: heavy,
                            fontFeatures: const [FontFeature.tabularFigures()],
                            color: context.ink))
                    : Text(tr('Offline'), style: small),
            m == null
                ? Text(
                    switch (s.state) {
                      'out' => tr('No longer shared'),
                      'late' => tr('This share was used, has expired or was '
                          'withdrawn.'),
                      'off' => s.error,
                      _ => lostWord(s.lost) ?? tr('Connecting …'),
                    },
                    maxLines: 3,
                    style: TextStyle(
                        fontSize: lostWord(s.lost) == null ? 14 : 12,
                        color: context.inkSoft))
                : Text(m.name,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        fontSize: 17,
                        fontWeight: heavy,
                        letterSpacing: 0.3,
                        color: there ? context.ink : context.inkFaint)),
            Wrap(children: [
              if (m != null && m.exit)
                Plate(tr('Exit'), color: context.inkSoft),
            ]),
            const SizedBox(),
            const SizedBox(),
            Align(
              alignment: Alignment.centerRight,
              child: first
                  ? IconButton(
                      key: ValueKey('drop:${s.id}'),
                      tooltip: tr('Remove this share'),
                      visualDensity: VisualDensity.compact,
                      iconSize: 17,
                      onPressed: () async {
                        try {
                          await widget.api.dropShare(s.id);
                        } catch (e) {
                          if (mounted) setState(() => _error = '$e');
                        }
                      },
                      icon: Icon(Icons.close, color: context.inkFaint))
                  : null,
            ),
          ),
        ),
        if (m != null && there)
          Padding(
            padding: EdgeInsets.fromLTRB(_Strip.width + _far, 0, 12, 11),
            child: ThingsRow(m.name, [
              ...?things,
              // What it cannot say itself: another port, or one behind it.
              for (final what in m.only)
                if (what != '*' && !shown.contains(what)) Thing.given(what),
            ]),
          ),
      ]),
    ]);
  }

  static const double _plates = 158, _tall = 56;
  double get _far => context.narrow ? 62 : 88;
  double get _more => _net?.admits ?? false ? (context.narrow ? 40 : 110) : 30;

  Widget _heads() {
    final on = Theme.of(context).colorScheme.onPrimary;
    Widget head(String text) => Text(text,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(fontSize: 11, height: 1.2, color: on));
    return Container(
      color: context.lineColor,
      padding: const EdgeInsets.only(top: 5, bottom: 5),
      child: _cells(
          const SizedBox(),
          head(context.narrow ? 'ms' : '${tr('Round trip')} ms'),
          head(tr('Machine')),
          const SizedBox(),
          head(tr('Networks behind it')),
          head(tr('Exit')),
          const SizedBox()),
    );
  }

  Widget _cells(Widget strip, Widget far, Widget name, Widget plates,
          Widget behind, Widget out, Widget more) =>
      LayoutBuilder(builder: (context, box) {
        final full = box.maxWidth > 900, some = box.maxWidth > 660;
        return Row(children: [
          SizedBox(width: _Strip.width, child: strip),
          SizedBox(width: _far, child: far),
          Expanded(flex: 5, child: name),
          if (some) SizedBox(width: _plates, child: plates),
          if (full) Expanded(flex: 4, child: behind),
          Expanded(flex: 5, child: out),
          SizedBox(width: _more, child: more),
        ]);
      });

  Widget _row(Machines n, Machine m, int at, _Strip strip) {
    final here = m.id == n.self, there = n.there.contains(m.id);
    final way = n.here == null || here ? null : n.between(n.here!, m);
    final seen = _seen[m.name], server = _server(m);
    final things = _things[m.name] ?? const <Thing>[];
    final runs = here
        ? tr('This machine')
        : m.runs.isNotEmpty
            ? m.runs
                .replaceFirst('tsubasa-tun', tr('Server'))
                .replaceFirst('yamabiko', 'yamabiko')
            : switch (server) {
                null => '',
                true => '${tr('Server')} ${seen?.server?.version ?? ''}',
                false => 'yamabiko',
              };
    final small =
        TextStyle(fontSize: 11.5, height: 1.3, color: context.inkSoft);
    final managed = here || seen != null && seen.problem.isEmpty && there;
    void dialog(Widget d) =>
        showDialog<void>(context: context, builder: (_) => d);
    void share() => dialog(ShareDialog(widget.api, n, m, things));
    void edit() => dialog(MachineDialog(widget.api, n, m));
    return Material(
      key: ValueKey('machine:${m.name}'),
      color: at.isOdd
          ? Color.alphaBlend(
              context.lineColor
                  .withValues(alpha: context.isNight ? 0.13 : 0.07),
              context.board)
          : context.board,
      child: InkWell(
        onTap: here || there && seen != null && !seen.refused
            ? () => _show(m)
            : null,
        child: Stack(children: [
          Positioned(
              left: 0,
              top: 0,
              bottom: 0,
              width: _Strip.width,
              child: CustomPaint(
                  painter: _StripPainter(
                      strip,
                      here
                          ? _Stop.here
                          : there
                              ? _Stop.there
                              : _Stop.gone,
                      context.lineColor,
                      context.board,
                      context.inkFaint))),
          Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            SizedBox(
              height: _tall,
              child: _cells(
                const SizedBox(),
                here
                    ? const SizedBox()
                    : !there
                        ? Tooltip(
                            message: lostWord(m.lost) ?? '',
                            child: Text(
                                m.lost == 'routers'
                                    ? tr('No direct way')
                                    : tr('Offline'),
                                style: small))
                        : Text(way == null ? '–' : JourneyLine.ms(way.rttMs),
                            style: TextStyle(
                                fontSize: 25,
                                fontWeight: heavy,
                                fontFeatures: const [
                                  FontFeature.tabularFigures()
                                ],
                                color: context.ink)),
                Column(
                    mainAxisAlignment: MainAxisAlignment.center,
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(m.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              fontSize: 17,
                              height: 1.2,
                              fontWeight: heavy,
                              letterSpacing: 0.3,
                              color: there ? context.ink : context.inkFaint)),
                      Text(
                          [
                            if (runs.isNotEmpty) runs.trim(),
                            if (way?.via ?? false)
                              way!.by.isEmpty
                                  ? tr('via another machine')
                                  : tr('via {name}', {'name': way.by}),
                            if ((way?.loss ?? 0) >= 0.005)
                              tr('{pct} % lost',
                                  {'pct': (way!.loss * 100).round()}),
                          ].join(' · '),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: small),
                    ]),
                Wrap(spacing: 4, runSpacing: 4, children: [
                  if (m.relay) Plate(tr('Relay'), color: context.inkSoft),
                  if (m.exit) Plate(tr('Exit'), color: context.inkSoft),
                ]),
                Text(m.behind.join(', '),
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(fontSize: 12.5, color: context.ink)),
                managed && (here || there)
                    ? _out(
                        m,
                        here ? widget.exits : seen!.exits,
                        here ? widget.active : seen!.out,
                        seen?.server?.outThere ?? true)
                    : Text(there ? seen?.problem ?? '' : '',
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: small),
                n.admits && context.narrow
                    ? PopupMenuButton<VoidCallback>(
                        key: ValueKey('more:${m.name}'),
                        tooltip: tr('Edit or remove'),
                        icon: Icon(Icons.more_vert,
                            size: 20, color: context.inkFaint),
                        onSelected: (does) => does(),
                        itemBuilder: (_) => [
                          PopupMenuItem(
                              value: share,
                              child: Text(tr('Share what is on it'))),
                          PopupMenuItem(
                              value: edit, child: Text(tr('Edit or remove'))),
                        ],
                      )
                    : Row(children: [
                        if (n.admits) ...[
                          IconButton(
                              key: ValueKey('share:${m.name}'),
                              tooltip: tr('Share what is on it'),
                              visualDensity: VisualDensity.compact,
                              iconSize: 16,
                              onPressed: share,
                              icon: Icon(Icons.group_add_outlined,
                                  color: context.inkFaint)),
                          IconButton(
                              key: ValueKey('edit:${m.name}'),
                              tooltip: tr('Edit or remove'),
                              visualDensity: VisualDensity.compact,
                              iconSize: 16,
                              onPressed: edit,
                              icon: Icon(Icons.edit_outlined,
                                  color: context.inkFaint)),
                        ],
                        if (managed)
                          Icon(Icons.chevron_right,
                              size: 20, color: context.inkFaint),
                      ]),
              ),
            ),
            if (there && things.isNotEmpty)
              Padding(
                  padding: EdgeInsets.fromLTRB(_Strip.width + _far, 0, 12, 11),
                  child: ThingsRow(m.name, things, given: {
                    for (final g in n.guests.expand((g) => g.only))
                      if (g.of == m.name)
                        if (grantPort(g.what) case final port?) port
                  })),
          ]),
        ]),
      ),
    );
  }

  /// Where a machine goes out: a button, to have it go out elsewhere.
  Widget _out(Machine m, Exits exits, String exit, bool there) {
    final by = insideExit(exit)?.$2 ?? '';
    return Align(
      alignment: Alignment.centerLeft,
      child: InkWell(
        key: ValueKey('out:${m.name}'),
        borderRadius: BorderRadius.circular(4),
        // While it is changing a tap is for nothing, and not for the row.
        onTap: () => _busy.contains(m.name) ? null : _route(m),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(6, 5, 2, 5),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            Flexible(
              child: Column(
                  mainAxisSize: MainAxisSize.min,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    exit.isEmpty
                        ? Text(tr('Direct'),
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                                fontSize: 13.5, color: context.inkSoft))
                        : ExitName(exits.plain(exit),
                            style: TextStyle(
                                fontSize: 13.5,
                                fontWeight: FontWeight.w700,
                                color: there ? context.ink : context.stopped)),
                    if (by.isNotEmpty)
                      Text(tr('via {name}', {'name': by}),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              fontSize: 11,
                              height: 1.3,
                              color: context.inkSoft)),
                  ]),
            ),
            _busy.contains(m.name)
                ? const Padding(
                    padding: EdgeInsets.only(left: 8, right: 4),
                    child: SizedBox(
                        width: 13,
                        height: 13,
                        child: CircularProgressIndicator(strokeWidth: 2)))
                : Icon(Icons.arrow_drop_down, size: 20, color: context.inkSoft),
          ]),
        ),
      ),
    );
  }
}

/// What of the line there is beside a machine: on from the one above, on to
/// the one below; on a branch, whether the line goes [past]; and whether one
/// leaves it here.
class _Strip {
  static const double width = 56;

  final bool up, down, branch, past, forks;
  const _Strip(
      {this.up = false,
      this.down = false,
      this.branch = false,
      this.past = false,
      this.forks = false});
}

enum _Stop { here, there, gone }

/// Another company's line, as a map has it: in black and white.
class _OtherLinePainter extends CustomPainter {
  final bool up, down, there;
  final Color line, board, gone;
  _OtherLinePainter(
      this.up, this.down, this.there, this.line, this.board, this.gone);

  @override
  void paint(Canvas canvas, Size size) {
    const x = 20.0, y = _MachinesViewState._tall / 2;
    final from = up ? 0.0 : y, to = down ? size.height : y;
    if (to > from) {
      final wide = Paint()..color = line;
      canvas.drawRect(Rect.fromLTRB(x - 4.5, from, x + 4.5, to), wide);
      final white = Paint()..color = board;
      for (var at = from + 2; at < to; at += 16) {
        canvas.drawRect(
            Rect.fromLTRB(x - 3, at, x + 3, (at + 8).clamp(at, to)), white);
      }
    }
    canvas.drawCircle(
        const Offset(x, y), 9.5, Paint()..color = there ? line : gone);
    canvas.drawCircle(
        const Offset(x, y), there ? 5.5 : 8, Paint()..color = board);
  }

  @override
  bool shouldRepaint(_OtherLinePainter old) =>
      old.up != up ||
      old.down != down ||
      old.there != there ||
      old.line != line ||
      old.board != board;
}

class _StripPainter extends CustomPainter {
  final _Strip strip;
  final _Stop stop;
  final Color line, board, gone;
  _StripPainter(this.strip, this.stop, this.line, this.board, this.gone);

  @override
  void paint(Canvas canvas, Size size) {
    const main = 20.0, side = 41.0;
    final x = strip.branch ? side : main;
    const y = _MachinesViewState._tall / 2;
    final wide = Paint()
      ..color = line
      ..strokeWidth = 9
      ..style = PaintingStyle.stroke;
    void down(double x, double from, double to) =>
        canvas.drawLine(Offset(x, from), Offset(x, to), wide);
    if (strip.up) down(main, 0, y);
    if (!strip.branch && strip.down || strip.past) {
      down(main, strip.past ? 0 : y, size.height);
    }
    if (strip.forks) {
      canvas.drawPath(
          Path()
            ..moveTo(main, y)
            ..cubicTo(
                main, y + 20, side, size.height - 20, side, size.height + 1),
          wide);
    }
    if (strip.branch) down(side, 0, strip.down ? size.height : y);
    final at = Offset(x, y);
    switch (stop) {
      case _Stop.here:
        // The square of "you are here", as on the station's sign.
        canvas.drawRect(Rect.fromCenter(center: at, width: 21, height: 21),
            Paint()..color = line);
        canvas.drawRect(Rect.fromCenter(center: at, width: 11, height: 11),
            Paint()..color = board);
      case _Stop.there:
        canvas.drawCircle(at, 9.5, Paint()..color = line);
        canvas.drawCircle(at, 5.5, Paint()..color = board);
      case _Stop.gone:
        canvas.drawCircle(
            at,
            7,
            Paint()
              ..color = gone
              ..style = PaintingStyle.stroke
              ..strokeWidth = 1.6);
    }
  }

  @override
  bool shouldRepaint(_StripPainter old) =>
      old.strip != strip ||
      old.stop != stop ||
      old.line != line ||
      old.board != board;
}
