// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The names page: which way the names went that were asked for, and why.
// yamabiko reads the DNS questions on its adapter; a name goes the way a rule
// says, and one that no rule is about is sorted by asking what a domestic
// client would be told (GET /names).

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'rail.dart';
import 'rules.dart';
import 'theme.dart';
import 'follow.dart';

/// What became of one name.
class NameDecision {
  final String name, verdict, by, asked, routed, note;

  /// The registered part of the name: the name itself from a core that does
  /// not say.
  final String site;

  /// The lane a rule sends the name by; empty for the exit in use.
  final String lane;
  final List<String> addrs;
  final int count;
  final DateTime? at;
  const NameDecision(this.name, this.verdict, this.by, this.asked, this.routed,
      this.addrs, this.count, this.at,
      {this.note = '', this.lane = '', String? site})
      : site = site ?? name;

  factory NameDecision.fromJson(Map<String, dynamic> j) => NameDecision(
        '${j['name'] ?? ''}',
        '${j['verdict'] ?? ''}',
        '${j['by'] ?? ''}',
        '${j['asked'] ?? ''}',
        '${j['routed'] ?? ''}',
        ((j['addrs'] as List?) ?? const []).map((e) => '$e').toList(),
        (j['count'] as num?)?.toInt() ?? 0,
        DateTime.tryParse('${j['at'] ?? ''}')?.toLocal(),
        note: '${j['note'] ?? ''}',
        lane: '${j['lane'] ?? ''}',
        site: j['site'] as String?,
      );

  /// Whether [text] is in what a row says of the name.
  bool has(String text) =>
      [name, by, lane, ...addrs].any((s) => s.toLowerCase().contains(text));
}

/// GET /names.
class NamesReport {
  final bool enabled;
  final Map<String, dynamic> stats;
  final List<NameDecision> recent;
  final String? since; // its mark
  const NamesReport(this.enabled, this.stats, this.recent, [this.since]);

  factory NamesReport.fromJson(Map<String, dynamic> j) => NamesReport(
        j['enabled'] == true,
        (j['stats'] as Map?)?.cast<String, dynamic>() ?? const {},
        ((j['recent'] as List?) ?? const [])
            .map((e) =>
                NameDecision.fromJson((e as Map).cast<String, dynamic>()))
            .toList(),
        j['since'] as String?,
      );

  int stat(String k) => (stats[k] as num?)?.toInt() ?? 0;
}

/// The ways a verdict reads on the page: the word, and whether the name goes
/// through the tunnel (true), outside it (false), or nowhere (null).
(String, bool?) verdictWords(String verdict) => switch (verdict) {
      'direct' || 'domestic' => (tr('Direct'), false),
      'proxy' || 'foreign' => (tr('Tunnel'), true),
      'block' => (tr('Blocked'), null),
      _ => (tr('As its address'), null),
    };

/// Why a verdict was reached, in words.
String reason(String verdict, String by) {
  if (by == 'probe') {
    return verdict == 'domestic'
        ? tr('served domestically, by a probe')
        : tr('served from abroad, by a probe');
  }
  if (by == 'site') {
    return verdict == 'domestic'
        ? tr('served domestically, as the rest of its site')
        : tr('served from abroad, as the rest of its site');
  }
  if (by == "a name of this network's own") {
    return tr("a name of this network's own");
  }
  if (by.isEmpty) return tr('no rule covers it');
  final (rule, entry) = ruleParts(by);
  if (rule == null) return tr('rule {rule}', {'rule': by});
  // The file of a list, without the path or the address it is at.
  final value =
      rule.kind == 'list' ? rule.what.split(RegExp(r'[/\\]')).last : rule.what;
  return tr('rule {rule}', {
    'rule': [
      '${rule.kind == 'lua' ? 'Lua' : kindWord(rule.kind).toLowerCase()} $value',
      if (entry.isNotEmpty) entry
    ].join(' · ')
  });
}

/// The rule to change to send [d]'s site another way: the one written out that
/// says where the name goes, if it is about this site and no other; else one
/// for the site, or for what a list has of it that is longer, since of two
/// rules the arbiter takes the longer. It is a new one where there is none.
Rule ruleFor(NameDecision d, List<Rule> rules) {
  final (by, entry) = ruleParts(d.by);
  bool within(String name) => name == d.site || name.endsWith('.${d.site}');
  if (by != null && (by.kind == 'suffix' || by.kind == 'domain')) {
    for (final r in rules) {
      if (!r.off && r.says(by) && within(r.what)) return r;
    }
  }
  final named = d.name == entry || d.name.endsWith('.$entry');
  final about = named && within(entry) ? entry : d.site;
  return rules
          .where((r) =>
              !r.off && r.kind == 'suffix' && r.what.toLowerCase() == about)
          .firstOrNull ??
      Rule('suffix', about, 'direct');
}

/// Has [d]'s site go by [way] from now on, and gives the rule that says so.
Rule sendSite(List<Rule> rules, NameDecision d, String way) {
  final rule = ruleFor(d, rules);
  if (!rules.contains(rule)) putRule(rules, rule);
  return rule..way = way;
}

class NamesView extends StatefulWidget {
  final Future<NamesReport> Function([String? since]) report;
  final Future<Map<String, dynamic>> Function() getFields;
  final Future<String> Function(Map<String, dynamic>) saveFields;

  /// Called after a save of settings that wait for a restart.
  final VoidCallback? onSaved;

  /// Goes to the table of rules.
  final VoidCallback? onRules;
  final bool readOnly;

  /// There is no yamabiko that sorts them just now.
  final bool atRest;
  const NamesView(
      {super.key,
      required this.report,
      required this.getFields,
      required this.saveFields,
      this.readOnly = false,
      this.atRest = false,
      this.onRules,
      this.onSaved});

  @override
  State<NamesView> createState() => _NamesViewState();
}

class _NamesViewState extends State<NamesView> with Follow {
  NamesReport? _report;
  String? _error;

  final _find = TextEditingController();
  final _findFocus = FocusNode();
  Map<String, dynamic>? _fields;
  bool _saving = false;
  String? _note;
  bool _noteOk = true;

  @override
  void initState() {
    super.initState();
    _waysToo();
  }

  @override
  void didUpdateWidget(NamesView old) {
    super.didUpdateWidget(old);
    if (old.readOnly && !widget.readOnly) _waysToo();
  }

  @override
  void dispose() {
    _find.dispose();
    _findFocus.dispose();
    super.dispose();
  }

  @override
  Future<String?> ask(String? since) async {
    try {
      final r = await widget.report(since);
      if (mounted) {
        setState(() {
          _report = r;
          _error = null;
        });
      }
      return r.since ?? '';
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
      return null;
    }
  }

  Future<void> _waysToo() async {
    try {
      final f = await widget.getFields();
      if (mounted) setState(() => _fields = f);
    } catch (_) {/* the ways are shown, and not changed */}
  }

  /// Has [change] made to the configuration as it is by now, and says [said].
  Future<void> _change(
      String said, void Function(Map<String, dynamic> f) change) async {
    if (_saving) return;
    setState(() => _saving = true);
    String note;
    var ok = true;
    try {
      final f = await widget.getFields();
      change(f);
      final answer = await widget.saveFields(f);
      ok = !answer.contains('NOT');
      note = ok ? said : answer;
      _fields = f;
    } catch (e) {
      note = faultWords('$e');
      ok = false;
    }
    if (!mounted) return;
    setState(() {
      _saving = false;
      _note = note;
      _noteOk = ok;
    });
  }

  @override
  Widget build(BuildContext context) {
    final r = _report;
    if (r != null && !r.enabled) {
      return Center(
          child: Padding(
        padding: EdgeInsets.symmetric(horizontal: context.side),
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          Text(tr('Names are not sorted'),
              style: TextStyle(
                  fontSize: 18,
                  fontWeight: FontWeight.w700,
                  color: context.ink)),
          const SizedBox(height: 8),
          SizedBox(
            width: 460,
            child: Text(
                tr('Every name goes the way its address goes. Sorting is off, '
                    'or yamabiko runs as a local proxy, which does not sort '
                    'names.'),
                textAlign: TextAlign.center,
                style: TextStyle(color: context.inkSoft)),
          ),
          const SizedBox(height: 16),
          if (_fields != null)
            OutlinedButton(
                onPressed: _saving
                    ? null
                    : () =>
                        _change(tr('Saved.'), (f) => f['names_enabled'] = true)
                            .then((_) => widget.onSaved?.call()),
                child: Text(tr('Turn it on (takes a restart)'))),
          if (_note != null) ...[const SizedBox(height: 8), _said()],
        ]),
      ));
    }
    final want = _find.text.trim().toLowerCase();
    final recent = [
      for (final d in r?.recent ?? const <NameDecision>[])
        if (d.has(want)) d
    ];
    return Keys(
      find: _findFocus,
      child: CustomScrollView(slivers: [
        SliverPadding(
          padding: EdgeInsets.symmetric(horizontal: context.side),
          sliver: SliverList.list(children: [
            FindHeading(tr('Names'),
                said: Text(
                    _error != null && !widget.atRest
                        ? tr('no contact')
                        : tr('sorted at the DNS question'),
                    style: TextStyle(
                        fontSize: 12,
                        color: _error != null && !widget.atRest
                            ? context.stopped
                            : context.inkSoft)),
                field: const ValueKey('find-name'),
                find: _find,
                focus: _findFocus,
                hint: tr('Find'),
                changed: () => setState(() {}),
                more: [
                  if (widget.onRules != null) ...[
                    const SizedBox(width: 8),
                    TextButton(
                        key: const ValueKey('rules'),
                        onPressed: widget.onRules,
                        child: Text(tr('Rules'))),
                  ],
                ]),
            if (r != null) _figures(r),
            if (_note != null)
              Padding(padding: const EdgeInsets.only(top: 12), child: _said()),
            const SizedBox(height: 14),
            if (recent.isEmpty)
              Text(
                  want.isEmpty
                      ? tr('No names looked up yet.')
                      : tr('nothing found'),
                  style: TextStyle(color: context.inkFaint)),
          ]),
        ),
        SliverPadding(
          padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 28),
          sliver: DecoratedSliver(
            decoration: BoxDecoration(
                color: context.board,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(
                    color: recent.isEmpty ? Colors.transparent : context.rule)),
            sliver: SliverList.separated(
                itemCount: recent.length,
                separatorBuilder: (context, _) =>
                    Divider(height: 1, color: context.rule),
                itemBuilder: (context, i) => _decisionRow(recent[i])),
          ),
        ),
      ]),
    );
  }

  Widget _said() => Text(_note!,
      key: const ValueKey('names-note'),
      style: TextStyle(
          fontSize: 12, color: _noteOk ? context.inkSoft : context.stopped));

  Widget _figures(NamesReport r) => FigureRow([
        (w) => Figure(
            width: w,
            label: tr('Direct'),
            value: '${r.stat('direct') + r.stat('domestic')}',
            unit: tr('questions'),
            note: tr('{n} sorted by a probe', {'n': r.stat('domestic')})),
        (w) => Figure(
            width: w,
            label: tr('Tunnel'),
            value: '${r.stat('proxy') + r.stat('foreign')}',
            unit: tr('questions'),
            note: tr('{n} sorted by a probe', {'n': r.stat('foreign')})),
        (w) => Figure(
            width: w,
            label: tr('Blocked'),
            value: '${r.stat('blocked')}',
            unit: '',
            note: tr('{n} IPv6 questions answered empty',
                {'n': r.stat('refused6')})),
        (w) => Figure(
            width: w,
            label: tr('Probes'),
            value: '${r.stat('probes')}',
            unit: '',
            note: r.stat('rechecked') > 0
                ? tr(
                    '{n} names sorted with their site · {checked} answers '
                    'checked, {corrected} corrected',
                    {
                        'n': r.stat('by_site'),
                        'checked': r.stat('rechecked'),
                        'corrected': r.stat('corrected')
                      })
                : tr('{n} names sorted with their site',
                    {'n': r.stat('by_site')})),
        (w) => Figure(
            width: w,
            label: tr('Routes added'),
            value: '${r.stat('routes_direct') + r.stat('routes_tunnel')}',
            unit: '',
            note: r.stat('route_errors') > 0
                ? tr('{out} out, {in} in, {failed} failed', {
                    'out': r.stat('routes_direct'),
                    'in': r.stat('routes_tunnel'),
                    'failed': r.stat('route_errors')
                  })
                : tr('{out} out, {in} in', {
                    'out': r.stat('routes_direct'),
                    'in': r.stat('routes_tunnel')
                  })),
      ]);

  Widget _decisionRow(NameDecision d) {
    final (word, tunnel) = verdictWords(d.verdict);
    final own = ruleFor(d, rulesOf(_fields));
    // Through the tunnel is the line's colour; outside it, plain ink; a block,
    // the colour of a stop. The line colours include green, so "direct" must
    // not be the green of "running" too.
    final color = switch (tunnel) {
      true => context.lineColor,
      false => context.ink,
      null => d.verdict == 'block' ? context.stopped : context.inkFaint,
    };
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 9),
      child: Row(children: [
        SizedBox(
          width: 132,
          child: WayChip(
              key: ValueKey('way:${d.name}'),
              text: d.lane.isEmpty ? word : '$word · ${d.lane}',
              color: color,
              about: own.kind == 'domain'
                  ? own.what
                  : tr('{name} and all under it', {'name': own.what}),
              ways: waysOf(_fields),
              onWay: _fields == null || _saving || widget.readOnly
                  ? null
                  : (way) => _change('${own.what} → ${wayWord(way)}', (f) {
                        final rules = rulesOf(f);
                        sendSite(rules, d, way);
                        f['route_rules'] = linesFrom(rules);
                      })),
        ),
        const SizedBox(width: 14),
        Expanded(
          child:
              Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(d.name,
                style: TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w600,
                    color: context.ink)),
            Text(
                [
                  reason(d.verdict, d.by),
                  if (d.note.isNotEmpty) d.note,
                  if (d.routed.isNotEmpty)
                    d.routed == 'tunnel'
                        ? tr('a route into the tunnel')
                        : tr('a route out of the tunnel'),
                  if (d.addrs.isNotEmpty) d.addrs.join(' '),
                ].join(' · '),
                style: TextStyle(fontSize: 11, color: context.inkSoft)),
          ]),
        ),
        Text(d.count > 1 ? '×${d.count}' : '',
            style: TextStyle(fontSize: 11, color: context.inkFaint)),
      ]),
    );
  }
}

/// The colour of a way: a block's is that of a stop.
Color wayColor(BuildContext context, String way) => switch (way) {
      'direct' => context.ink,
      'block' => context.stopped,
      'ask' => context.late,
      _ => context.lineColor,
    };

/// Which way something goes, and a menu of the ways it could, [about] whom it
/// is said at its top. Without [onWay] there is nothing to choose.
class WayChip extends StatelessWidget {
  final String text, about;
  final Color color;
  final List<String> ways;
  final String Function(String way) word;
  final String? tip; // what the menu is for, where it is something else
  final ValueChanged<String>? onWay;
  const WayChip(
      {super.key,
      required this.text,
      required this.color,
      required this.about,
      required this.ways,
      this.word = wayWord,
      this.tip,
      required this.onWay});

  @override
  Widget build(BuildContext context) {
    final chip = Container(
      padding: EdgeInsets.fromLTRB(8, 3, onWay == null ? 8 : 2, 3),
      decoration: BoxDecoration(
          color: color.withValues(alpha: 0.12),
          borderRadius: BorderRadius.circular(6),
          border: Border.all(color: color.withValues(alpha: 0.5))),
      child: Row(children: [
        Expanded(
          child: Text(text,
              textAlign: TextAlign.center,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                  fontSize: 12, fontWeight: FontWeight.w700, color: color)),
        ),
        if (onWay != null) Icon(Icons.arrow_drop_down, size: 16, color: color),
      ]),
    );
    if (onWay == null) return chip;
    return PopupMenuButton<String>(
      tooltip: tip ?? tr('Choose which way it goes'),
      onSelected: onWay,
      itemBuilder: (context) => [
        PopupMenuItem(
            enabled: false,
            height: 34,
            child: Text(about,
                style: TextStyle(fontSize: 12, color: context.inkSoft))),
        for (final way in ways)
          PopupMenuItem(value: way, height: 40, child: Text(word(way))),
      ],
      child: chip,
    );
  }
}
