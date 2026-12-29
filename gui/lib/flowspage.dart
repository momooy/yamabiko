// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The connections page: what each program is connected to just now, by which
// way and how fast (GET /flows), the busiest first; and the way a site goes,
// changed where it is seen.

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'namespage.dart';
import 'phone.dart';
import 'rail.dart';
import 'theme.dart';
import 'follow.dart';

/// One connection, as yamabiko has it.
class Flow {
  final String id, app, exe, from, name, site, addr, exit, lane, problem;
  final bool counted;
  final int up, down;
  final Duration age, idle;
  const Flow(
      {required this.id,
      this.app = '',
      this.exe = '',
      this.from = '',
      this.name = '',
      this.site = '',
      required this.addr,
      this.exit = '',
      this.lane = '',
      this.problem = '',
      this.counted = false,
      this.up = 0,
      this.down = 0,
      this.age = Duration.zero,
      this.idle = Duration.zero});

  factory Flow.fromJson(Map<String, dynamic> j) {
    String s(String k) => '${j[k] ?? ''}';
    int n(String k) => (j[k] as num?)?.toInt() ?? 0;
    return Flow(
        id: s('id'),
        app: s('app'),
        exe: s('exe'),
        from: s('from'),
        name: s('name'),
        site: s('site'),
        addr: s('addr'),
        exit: s('exit'),
        lane: s('lane'),
        problem: s('problem'),
        counted: j['counted'] == true,
        up: n('up'),
        down: n('down'),
        age: Duration(milliseconds: n('age_ms')),
        idle: Duration(milliseconds: n('idle_ms')));
  }

  bool get tunnel => exit.isNotEmpty;

  /// Whose it is: a program, or another machine's address.
  String get whose => app.isNotEmpty ? app : from;

  /// Where it goes, as a person would say it.
  String get to => name.isNotEmpty ? name : addr;

  bool has(String text) => [app, from, name, addr, exit, lane]
      .any((s) => s.toLowerCase().contains(text));
}

/// GET /flows.
class FlowPage {
  final int at; // the core's clock, in milliseconds
  final List<Flow> flows;
  final String? since; // its mark
  const FlowPage(this.at, this.flows, [this.since]);

  factory FlowPage.fromJson(Map<String, dynamic> j) => FlowPage(
      (j['at_ms'] as num?)?.toInt() ?? 0,
      [for (final f in (j['flows'] as List?) ?? const []) Flow.fromJson(f)],
      j['since'] as String?);
}

/// The connections of one program, or of one program to one site by one way.
class _Group {
  final String key;
  final List<Flow> flows = [];
  final Map<String, _Group> places = {};
  double down = 0, up = 0; // bytes a second
  _Group(this.key);

  void add(Flow f, (double, double) rate) {
    flows.add(f);
    down += rate.$1;
    up += rate.$2;
  }

  int get amount => flows.fold(0, (n, f) => n + f.down + f.up);
  Iterable<Flow> get failed => flows.where((f) => f.problem.isNotEmpty);

  /// What a site's row is called: the name, where all have the same.
  String get title => flows.every((f) => f.to == flows.first.to)
      ? flows.first.to
      : flows.first.site;
}

enum _Which { all, tunnel, direct, failed }

class FlowsView extends StatefulWidget {
  final Future<FlowPage> Function([String? since]) read;

  /// Closes the connections to a name and to what is under it.
  final Future<void> Function(String name) cut;

  /// Whether names are sorted, so that a rule about one does something.
  final Future<bool> Function() sorted;
  final Future<(String verdict, String by)> Function(String name) tryName;
  final Future<Map<String, dynamic>> Function() getFields;
  final Future<String> Function(Map<String, dynamic>) saveFields;

  /// What whose connections these are is called, where it is no program.
  final String? whose;
  const FlowsView(
      {super.key,
      required this.read,
      required this.cut,
      required this.sorted,
      required this.tryName,
      required this.getFields,
      required this.saveFields})
      : whose = null;

  /// The connections of others, which are looked at and not changed.
  const FlowsView.of(
      {super.key, required String this.whose, required this.read})
      : cut = _none1,
        sorted = _never,
        tryName = _none2,
        getFields = _none3,
        saveFields = _none4;

  static Future<bool> _never() async => false;
  static Future<void> _none1(String _) async {}
  static Future<(String, String)> _none2(String _) async => ('', '');
  static Future<Map<String, dynamic>> _none3() async => const {};
  static Future<String> _none4(Map<String, dynamic> _) async => '';

  @override
  State<FlowsView> createState() => _FlowsViewState();
}

class _FlowsViewState extends State<FlowsView> with Follow {
  FlowPage? _page;
  String? _error;

  final _find = TextEditingController();
  final _findFocus = FocusNode();
  _Which _which = _Which.all;
  final Set<String> _open = {}; // the programs whose sites are shown
  final Set<String> _whole = {}; // and of those, the ones with every site
  List<String>?
      _lanes; // the lanes a site may be sent by; null: none may be sent
  bool _sending = false;

  /// Bytes a second, (down, up), of each connection between the last two reads.
  Map<String, (double, double)> _rates = const {};

  /// How busy each group has been lately, and the place that gives it in the
  /// list. The places are given anew every few seconds, and not under the
  /// pointer: what one is about to click stays where it is.
  final Map<String, double> _heat = {};
  final Map<String, int> _place = {};
  int _reads = 0;
  bool _pointed = false;

  @override
  void initState() {
    super.initState();
    _waysToo();
  }

  @override
  void dispose() {
    _find.dispose();
    _findFocus.dispose();
    super.dispose();
  }

  Future<void> _waysToo() async {
    try {
      if (!await widget.sorted()) return;
      final f = await widget.getFields();
      if (mounted) {
        setState(() => _lanes = [
              for (final k in ((f['lanes'] as Map?) ?? const {}).keys) '$k'
            ]..sort());
      }
    } catch (_) {/* the ways are shown, and not changed */}
  }

  @override
  Future<String?> ask(String? since) async {
    try {
      final page = await widget.read(since);
      if (!mounted) return null;
      final was = _page;
      final secs = was == null ? 0.0 : (page.at - was.at) / 1000;
      final before = {for (final f in was?.flows ?? const <Flow>[]) f.id: f};
      setState(() {
        _rates = {
          if (secs > 0)
            for (final f in page.flows)
              // One not seen before has carried what it has since then.
              f.id: (
                (f.down - (before[f.id]?.down ?? 0)).clamp(0, 1 << 60) / secs,
                (f.up - (before[f.id]?.up ?? 0)).clamp(0, 1 << 60) / secs
              )
        };
        _page = page;
        _error = null;
        _warm();
      });
      return page.since ?? '';
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
      return null;
    }
  }

  /// Nothing has carried anything since: the speeds are none, and what was
  /// busy cools.
  @override
  bool still() {
    setState(() {
      _rates = const {};
      _warm();
    });
    return _heat.values.any((h) => h >= 1);
  }

  void _warm() {
    final now = <String, double>{};
    for (final g in _group((_) => true).values) {
      now[g.key] = g.down + g.up;
      for (final p in g.places.values) {
        now[p.key] = p.down + p.up;
      }
    }
    _heat.removeWhere((k, _) => !now.containsKey(k));
    for (final e in now.entries) {
      _heat[e.key] = 0.7 * (_heat[e.key] ?? e.value) + 0.3 * e.value;
    }
    if (_reads++ % 5 > 1 || _pointed) return;
    final keys = _heat.keys.toList()
      ..sort((a, b) {
        final by = _heat[b]!.compareTo(_heat[a]!);
        return by != 0 ? by : a.compareTo(b);
      });
    _place
      ..clear()
      ..addAll({for (final (i, k) in keys.indexed) k: i});
  }

  bool _is(_Which w, Flow f) => switch (w) {
        _Which.all => true,
        _Which.tunnel => f.tunnel,
        _Which.direct => !f.tunnel,
        _Which.failed => f.problem.isNotEmpty,
      };

  Map<String, _Group> _group(bool Function(Flow) want) {
    final out = <String, _Group>{};
    for (final f in _page?.flows ?? const <Flow>[]) {
      if (!want(f)) continue;
      final rate = _rates[f.id] ?? (0.0, 0.0);
      final whose = f.app.isNotEmpty ? 'app ${f.app}' : 'from ${f.from}';
      final g = out.putIfAbsent(whose, () => _Group(whose))..add(f, rate);
      final where =
          '$whose ${f.site.isNotEmpty ? f.site : f.addr} ${f.exit} ${f.lane}';
      g.places.putIfAbsent(where, () => _Group(where)).add(f, rate);
    }
    return out;
  }

  List<_Group> _inOrder(Iterable<_Group> of) {
    const last = 1 << 30;
    return of.toList()
      ..sort((a, b) {
        final by = (_place[a.key] ?? last).compareTo(_place[b.key] ?? last);
        return by != 0 ? by : a.key.compareTo(b.key);
      });
  }

  /// Sends the site of [f] by [way] from now on, and has its programs connect
  /// to it anew.
  Future<void> _send(Flow f, String way) async {
    setState(() => _sending = true);
    String said;
    try {
      final (verdict, by) = await widget.tryName(f.name);
      final fields = await widget.getFields();
      final lines = [
        for (final l in (fields['route_rules'] as List?) ?? const []) '$l'
      ];
      final rules = [
        for (final l in lines)
          if (NameRule.parse(l) case final r?) r
      ];
      final rule = ruleFor(
          NameDecision(f.name, verdict, by, '', '', const [], 1, null,
              site: f.site),
          rules);
      if (!rules.contains(rule)) rules.insert(0, rule);
      rule.verdict = way;
      fields['route_rules'] = mergeRules(lines, rules);
      await widget.saveFields(fields);
      await widget.cut(rule.value);
      said = '${rule.value} → ${wayWord(way)}';
      await ask(null);
    } catch (e) {
      said = '$e';
    }
    if (!mounted) return;
    setState(() => _sending = false);
    ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(behavior: SnackBarBehavior.floating, content: Text(said)));
  }

  @override
  Widget build(BuildContext context) {
    final want = _find.text.trim().toLowerCase();
    final all = [
      for (final f in _page?.flows ?? const <Flow>[])
        if (want.isEmpty || f.has(want)) f
    ];
    int count(_Which w) => all.where((f) => _is(w, f)).length;
    final which = count(_which) == 0 ? _Which.all : _which;
    final programs = _inOrder(
        _group((f) => (want.isEmpty || f.has(want)) && _is(which, f)).values);
    var down = 0.0, up = 0.0;
    for (final (d, u) in _rates.values) {
      down += d;
      up += u;
    }
    // On a phone nobody says whose a connection is, and all are its own.
    final flat = programs.isEmpty
        ? onPhone && widget.whose == null
        : programs.every((g) => g.flows.first.whose.isEmpty);
    // Looked for, or what is wrong: every site of it is what was asked.
    final spread = flat || want.isNotEmpty || which == _Which.failed;
    final rows = <Widget>[
      for (final g in programs) ...[
        if (!flat)
          _Row(
            key: ValueKey(g.key),
            head: true,
            group: g,
            title: switch (g.flows.first.whose) {
              '' => tr('unknown program'),
              final w => w.replaceFirst(RegExp(r'\.exe$'), '')
            },
            hint: g.flows.first.exe,
            under: spread || _open.contains(g.key) ? '' : _sites(g),
            problem: spread || _open.contains(g.key) || g.failed.isEmpty
                ? ''
                : '${tr('Not reached')} ${g.failed.length}',
            open: spread ? null : _open.contains(g.key),
            onTap: spread
                ? null
                : () => setState(() => _open.contains(g.key)
                    ? _open.remove(g.key)
                    : _open.add(g.key)),
            way: Wrap(spacing: 5, runSpacing: 3, children: [
              for (final (way, color) in _ways(context, g))
                Plate(way, color: color)
            ]),
          ),
        if (spread || _open.contains(g.key))
          for (final p in _inOrder(g.places.values)
              .take(spread || _whole.contains(g.key) ? 1 << 30 : _few))
            _Row(
              key: ValueKey(p.key),
              group: p,
              title: p.title,
              hint: p.flows.map((f) => f.addr).toSet().take(6).join('\n'),
              problem: _wrong(p),
              way: WayChip(
                  key: ValueKey('send:${p.title}'),
                  text: _wayOf(p.flows.first),
                  color: p.flows.first.tunnel ? context.lineColor : context.ink,
                  about: tr(
                      '{name} and all under it', {'name': p.flows.first.site}),
                  ways: [...NameRule.verdicts, ...?_lanes],
                  onWay:
                      _lanes == null || _sending || p.flows.first.name.isEmpty
                          ? null
                          : (way) => _send(p.flows.first, way)),
            ),
        if (!spread &&
            _open.contains(g.key) &&
            !_whole.contains(g.key) &&
            g.places.length > _few)
          _More(tr('{n} more', {'n': g.places.length - _few}),
              onTap: () => setState(() => _whole.add(g.key))),
      ],
    ];
    return Keys(
      find: _findFocus,
      child: Padding(
        padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 20),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          FindHeading(tr('Connections'),
              said: Text(
                  _error != null
                      ? tr('no contact')
                      : '↓ ${rateParts(down).join(' ')}   ↑ ${rateParts(up).join(' ')}',
                  key: const ValueKey('flow-rate'),
                  style: TextStyle(
                      fontSize: 12,
                      fontFeatures: const [FontFeature.tabularFigures()],
                      color:
                          _error != null ? context.stopped : context.inkSoft)),
              field: const ValueKey('conn-find'),
              find: _find,
              focus: _findFocus,
              hint: widget.whose == null && !flat
                  ? tr('Program or address')
                  : tr('Find'),
              changed: () => setState(() {})),
          if (widget.whose == null) ...[
            Wrap(spacing: 8, children: [
              for (final w in _Which.values)
                if (w != _Which.failed || count(w) > 0)
                  ChoiceChip(
                      key: ValueKey('which:${w.name}'),
                      label: Text(
                          '${switch (w) {
                            _Which.all => tr('All'),
                            _Which.tunnel => tr('Tunnel'),
                            _Which.direct => tr('Direct'),
                            _Which.failed => tr('Not reached')
                          }} ${count(w)}',
                          style: w == _Which.failed
                              ? TextStyle(color: context.stopped)
                              : null),
                      selected: which == w,
                      onSelected: (_) => setState(() => _which = w)),
            ]),
            const SizedBox(height: 12),
          ],
          Expanded(
            child: MouseRegion(
              onEnter: (_) => _pointed = true,
              onExit: (_) => _pointed = false,
              child: Container(
                clipBehavior: Clip.antiAlias,
                decoration: BoxDecoration(
                    color: context.board,
                    border: Border.all(color: context.rule)),
                child: Column(children: [
                  _Heads(widget.whose ?? (flat ? tr('Site') : tr('Program'))),
                  Expanded(
                    child: rows.isEmpty
                        ? Center(
                            child: Text(
                                want.isEmpty
                                    ? tr('No connections just now.')
                                    : tr('no connection matches'),
                                style: TextStyle(color: context.inkFaint)))
                        : ListView.builder(
                            itemCount: rows.length,
                            itemBuilder: (_, i) => rows[i]),
                  ),
                ]),
              ),
            ),
          ),
        ]),
      ),
    );
  }

  static const _few = 8;

  static String _wayOf(Flow f) => !f.tunnel
      ? tr('Direct')
      : f.lane.isEmpty
          ? f.exit
          : '${f.exit} · ${f.lane}';

  /// The ways a program's connections go, those of most first.
  Iterable<(String, Color)> _ways(BuildContext context, _Group g) {
    final n = <String, int>{}, color = <String, Color>{};
    for (final f in g.flows) {
      final way = f.tunnel ? f.exit : tr('Direct');
      n[way] = (n[way] ?? 0) + 1;
      color[way] = f.tunnel ? context.lineColor : context.ink;
    }
    final by = n.keys.toList()..sort((a, b) => n[b]!.compareTo(n[a]!));
    return by.take(3).map((w) => (w, color[w]!));
  }

  /// What a program is connected to, in a line.
  String _sites(_Group g) {
    final names =
        <String>{for (final p in _inOrder(g.places.values)) p.title}.toList();
    final shown = names.take(3).join(', ');
    return names.length <= 3
        ? shown
        : tr('{names} and {n} more', {'names': shown, 'n': names.length - 3});
  }

  static String _wrong(_Group p) {
    final failed = p.failed.toList();
    if (failed.isEmpty) return '';
    final why = failed.first.problem;
    final said = why == 'no answer'
        ? tr('no answer')
        : why.contains('reset') && failed.first.tunnel
            ? tr('the server could not reach it')
            : why;
    return failed.length == p.flows.length
        ? said
        : tr('{n} of {all}: {why}',
            {'n': failed.length, 'all': p.flows.length, 'why': said});
  }
}

extension on (String, String) {
  String join(String by) => '${$1}$by${$2}';
}

/// A program, or a site it is connected to, ruled as the timetable is: how
/// many connections in the column, then the name, the way and the figures.
class _Row extends StatelessWidget {
  final bool head;
  final _Group group;
  final String title, hint, under, problem;
  final Widget way;
  final bool? open; // null: it does not open
  final VoidCallback? onTap;
  const _Row(
      {super.key,
      this.head = false,
      required this.group,
      required this.title,
      this.hint = '',
      this.under = '',
      this.problem = '',
      required this.way,
      this.open,
      this.onTap});

  static const double ways = 176, rate = 104, amounts = 84;
  static bool _slim(BoxConstraints box) => box.maxWidth < 460;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    Widget figure(String text, double width, [Color? color]) => SizedBox(
        width: context.letters(width),
        child: Text(text,
            textAlign: TextAlign.right,
            maxLines: 1,
            style: TextStyle(
                fontSize: head ? 13 : 12,
                fontWeight: head ? FontWeight.w600 : FontWeight.w400,
                fontFeatures: const [FontFeature.tabularFigures()],
                color: color ?? context.ink)));
    String speed(double v) => v < 13 ? '' : rateParts(v).join(' ');
    final row = Ruled(
      shaded: !head,
      hour: head ? context.lineColor : Ruled.pale(context),
      number: Text('${group.flows.length}',
          style: TextStyle(
              fontSize: 12,
              fontWeight: FontWeight.w700,
              color: head ? scheme.onPrimary : context.ink)),
      child: LayoutBuilder(builder: (context, box) {
        // The figures leave a narrow window from the right, and the way goes
        // under the name.
        final full = box.maxWidth > 700, some = box.maxWidth > 520;
        final slim = _slim(box);
        return Padding(
          padding: const EdgeInsets.symmetric(vertical: 5),
          child: Row(children: [
            SizedBox(
                width: 20,
                child: open == null
                    ? null
                    : Icon(open! ? Icons.expand_more : Icons.chevron_right,
                        size: 18, color: context.inkSoft)),
            Expanded(
              child: Tooltip(
                message: hint,
                child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(title,
                          key: ValueKey('flow:$title'),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              fontSize: head ? 14 : 13,
                              fontWeight:
                                  head ? FontWeight.w700 : FontWeight.w400,
                              color: context.ink)),
                      if (under.isNotEmpty)
                        Text(under,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                                fontSize: 11, color: context.inkSoft)),
                      if (problem.isNotEmpty)
                        Text(problem,
                            maxLines: 1,
                            overflow: TextOverflow.ellipsis,
                            style: TextStyle(
                                fontSize: 11, color: context.stopped)),
                      if (slim)
                        Padding(
                            padding: const EdgeInsets.symmetric(vertical: 3),
                            child: SizedBox(width: ways, child: way)),
                    ]),
              ),
            ),
            const SizedBox(width: 10),
            if (!slim) SizedBox(width: ways, child: way),
            figure(speed(group.down), slim ? 88 : rate),
            if (some) figure(speed(group.up), rate),
            if (full)
              figure(group.amount > 0 ? amount(group.amount) : '', amounts,
                  context.inkSoft),
          ]),
        );
      }),
    );
    return DecoratedBox(
      decoration:
          BoxDecoration(border: Border(top: BorderSide(color: context.rule))),
      child: onTap == null ? row : InkWell(onTap: onTap, child: row),
    );
  }
}

class _More extends StatelessWidget {
  final String text;
  final VoidCallback onTap;
  const _More(this.text, {required this.onTap});

  @override
  Widget build(BuildContext context) => InkWell(
        onTap: onTap,
        child: Ruled(
          shaded: true,
          tallest: 30,
          hour: Ruled.pale(context),
          child: Padding(
            padding: const EdgeInsets.only(left: 20),
            child: Text(text,
                style: TextStyle(fontSize: 12, color: context.lineColor)),
          ),
        ),
      );
}

/// What each column is, once at the top.
class _Heads extends StatelessWidget {
  final String whose;
  const _Heads(this.whose);

  @override
  Widget build(BuildContext context) {
    Text head(String text, [Color? color]) => Text(text,
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(
            fontSize: 10, height: 1.2, color: color ?? context.inkSoft));
    Widget right(String text, double width) => SizedBox(
        width: context.letters(width),
        child: Align(alignment: Alignment.centerRight, child: head(text)));
    return Ruled(
      shaded: false,
      tallest: 19,
      hour: context.lineColor,
      child: LayoutBuilder(
        builder: (context, box) => Row(children: [
          const SizedBox(width: 20),
          Expanded(child: head(whose)),
          const SizedBox(width: 10),
          if (!_Row._slim(box))
            SizedBox(width: _Row.ways, child: head(tr('Goes by'))),
          right(tr('Down'), _Row.rate),
          if (box.maxWidth > 520) right(tr('Up'), _Row.rate),
          if (box.maxWidth > 700) right(tr('In all'), _Row.amounts),
        ]),
      ),
    );
  }
}
