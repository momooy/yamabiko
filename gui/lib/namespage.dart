// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The names page: which way names go, and the rules that say so. yamabiko reads
// the DNS questions on its adapter; a name a rule names goes the way the rule
// says, and a name no rule names is sorted by asking what a domestic client
// would be told (GET /names, GET /names/try, the rules in route.rules).

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'rail.dart';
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
      'direct' => (tr('Direct'), false),
      'domestic' => (tr('Direct'), false),
      'proxy' => (tr('Tunnel'), true),
      'foreign' => (tr('Tunnel'), true),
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
  if (by.isEmpty) return tr('no rule covers it');
  final (rule, entry) = ruleParts(by);
  if (rule == null) return tr('rule {rule}', {'rule': by});
  // The file of a list, without the path or the address it is at.
  final value = rule.kind == 'list'
      ? rule.value.split(RegExp(r'[/\\]')).last
      : rule.value;
  return tr('rule {rule}', {
    'rule': [
      '${kindWord(rule.kind).toLowerCase()} $value',
      if (entry.isNotEmpty) entry
    ].join(' · ')
  });
}

/// The rule a verdict was reached by, and for one that is a list, the entry
/// in it: "list,cn.txt,direct (example.com)".
(NameRule?, String) ruleParts(String by) {
  final m = RegExp(r'^(.*?)(?: \((.*)\))?$').firstMatch(by)!;
  return (NameRule.parse(m[1]!), m[2] ?? '');
}

/// The rule to change to send [d]'s site another way: the one written out that
/// says where the name goes, if it is about this site and no other; else a new
/// one, for the site, or for what a list has of it that is longer, since of
/// two rules the longer wins.
NameRule ruleFor(NameDecision d, List<NameRule> rules) {
  final (by, entry) = ruleParts(d.by);
  bool within(String name) => name == d.site || name.endsWith('.${d.site}');
  if (by != null && (by.kind == 'suffix' || by.kind == 'domain')) {
    for (final r in rules) {
      if (r.line == by.line && within(r.value)) return r;
    }
  }
  final named = d.name == entry || d.name.endsWith('.$entry');
  return NameRule('suffix', named && within(entry) ? entry : d.site, 'direct');
}

/// One rule about names, as the editor holds it.
class NameRule {
  String kind; // suffix, domain, keyword, list
  String value;
  String verdict; // direct, proxy, block, or the name of a lane
  NameRule(this.kind, this.value, this.verdict);

  static const kinds = ['suffix', 'domain', 'keyword', 'list'];
  static const verdicts = ['direct', 'proxy', 'block'];
  static const _aliases = {
    'domain-suffix': 'suffix',
    'full': 'domain',
    'domain-keyword': 'keyword',
    'reject': 'block',
  };

  /// A route.rules line as a rule about names; null for a rule about
  /// addresses, which the editor leaves as it is.
  static NameRule? parse(String line) {
    final parts = line.split(',');
    if (parts.length != 3) return null;
    var kind = parts[0].trim().toLowerCase();
    kind = _aliases[kind] ?? kind;
    if (!kinds.contains(kind)) return null;
    var verdict = parts[2].trim().toLowerCase();
    verdict = _aliases[verdict] ?? verdict;
    return NameRule(kind, parts[1].trim(), verdict);
  }

  String get line => '$kind,${value.trim()},$verdict';
}

/// What a rule's kind is called on the page.
String kindWord(String kind) => switch (kind) {
      'suffix' => tr('Suffix'),
      'domain' => tr('Exact name'),
      'keyword' => tr('Keyword'),
      'list' => tr('List'),
      _ => kind,
    };

/// What the way a rule sends things is called: a lane by its own name.
String wayWord(String way) => switch (way) {
      'direct' => tr('Direct'),
      'proxy' => tr('Tunnel'),
      'smart' => tr('Smart'),
      'block' => tr('Block'),
      _ => way,
    };

/// route.rules with its rules about names replaced by [rules]; the rules about
/// addresses keep their place, first.
List<String> mergeRules(List<String> existing, List<NameRule> rules) => [
      for (final l in existing)
        if (l.trim().isNotEmpty && NameRule.parse(l) == null) l,
      for (final r in rules)
        if (r.value.trim().isNotEmpty) r.line,
    ];

class NamesView extends StatefulWidget {
  final Future<NamesReport> Function([String? since]) report;
  final Future<(String verdict, String by)> Function(String name) tryName;
  final Future<Map<String, dynamic>> Function() getFields;
  final Future<String> Function(Map<String, dynamic>) saveFields;

  /// Called after a save of settings that wait for a restart.
  final VoidCallback? onSaved;
  final bool readOnly;

  /// There is no yamabiko that sorts them just now.
  final bool atRest;
  const NamesView(
      {super.key,
      required this.report,
      required this.tryName,
      required this.getFields,
      required this.saveFields,
      this.readOnly = false,
      this.atRest = false,
      this.onSaved});

  @override
  State<NamesView> createState() => _NamesViewState();
}

class _NamesViewState extends State<NamesView> with Editing, Follow {
  NamesReport? _report;
  String? _error;

  final _find = TextEditingController();
  final _findFocus = FocusNode();
  String? _tried;

  // The rules are shown, and not the recent names: there are none at rest.
  late bool _ofRules = widget.atRest;
  List<NameRule> _rules = [];
  List<NameRule> _found = []; // of them, those the find field finds
  Map<String, dynamic>? _fields;
  bool _dirty = false, _saving = false;
  String? _note;
  bool _noteOk = true;

  @override
  void initState() {
    super.initState();
    _loadRules();
  }

  @override
  void didUpdateWidget(NamesView old) {
    super.didUpdateWidget(old);
    if (old.readOnly && !widget.readOnly && !edited) _loadRules();
  }

  @override
  bool get edited => _dirty;

  String get _wanted => _find.text.trim().toLowerCase();

  /// The rules the find field finds, gone through when it changes and not as
  /// one of them is typed in, which would take the row away under the typing.
  void _sift() => _found = [
        for (final r in _rules)
          if (r.line.toLowerCase().contains(_wanted)) r
      ];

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

  Future<void> _loadRules() async {
    try {
      final f = await widget.getFields();
      if (!mounted) return;
      setState(() {
        _fields = f;
        _rules = [
          for (final l in ((f['route_rules'] as List?) ?? const []))
            if (NameRule.parse('$l') case final r?) r
        ];
        _dirty = false;
        _sift();
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _note = tr('the rules could not be read: {error}', {'error': e});
          _noteOk = false;
        });
      }
    }
  }

  /// The lanes of the configuration, which a rule may name.
  List<String> get _lanes => [
        for (final k in ((_fields?['lanes'] as Map?) ?? const {}).keys) '$k'
      ]..sort();

  Future<void> _ask() async {
    final name = _find.text.trim();
    if (name.isEmpty) return;
    try {
      final (verdict, by) = await widget.tryName(name);
      final (word, _) = verdictWords(verdict);
      setState(() => _tried = verdict.isEmpty
          ? tr(
              '{name}: no rule covers it, and it has not been probed yet. It '
              'is sorted the first time it is looked up.',
              {'name': name})
          : '$name: $word — ${reason(verdict, by)}');
    } catch (e) {
      setState(() => _tried = '$name: $e');
    }
  }

  /// Sends the site of [d] by [way], from now on.
  Future<void> _send(NameDecision d, String way) async {
    final rule = ruleFor(d, _rules);
    setState(() {
      if (!_rules.contains(rule)) _rules.insert(0, rule);
      rule.verdict = way;
      _dirty = true;
      _sift();
    });
    await _save(said: '${rule.value} → ${wayWord(way)}');
  }

  Future<void> _save({bool? enabled, String? said}) async {
    final f = _fields;
    if (f == null || _saving) return;
    setState(() => _saving = true);
    try {
      final out = await widget.getFields(); // as it is by now
      if (_dirty) {
        out['route_rules'] = mergeRules(
            [for (final l in (out['route_rules'] as List?) ?? const []) '$l'],
            _rules);
      }
      if (enabled != null) out['names_enabled'] = enabled;
      final note = await widget.saveFields(out);
      // Rules take effect at once; turning the desk on waits for a restart.
      if (enabled != null) widget.onSaved?.call();
      if (!mounted) return;
      setState(() {
        _note = [
          if (said != null) said,
          note.contains('took effect at once')
              ? tr('Saved. The rules are in effect.')
              : note
        ].join(' · ');
        _noteOk = !note.contains('NOT');
      });
      await _loadRules();
    } catch (e) {
      if (mounted) {
        setState(() {
          _note = '$e';
          _noteOk = false;
        });
      }
    } finally {
      if (mounted) setState(() => _saving = false);
    }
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
                onPressed: _saving ? null : () => _save(enabled: true),
                child: Text(tr('Turn it on (takes a restart)'))),
        ]),
      ));
    }
    final all = r?.recent ?? const <NameDecision>[];
    final recent = [
      for (final d in all)
        if (d.has(_wanted)) d
    ];
    String count(int found, int of) => found == of ? '$of' : '$found / $of';
    return Keys(
      find: _findFocus,
      save: _dirty && !_saving && !widget.readOnly ? _save : null,
      child: CustomScrollView(slivers: [
        SliverPadding(
          padding: EdgeInsets.symmetric(horizontal: context.side),
          sliver: SliverList.list(children: [
            BarHeading(tr('Names'),
                trailing: Text(
                    _error != null && !widget.atRest
                        ? tr('no contact')
                        : tr('sorted at the DNS question'),
                    style: TextStyle(
                        fontSize: 12,
                        color: _error != null && !widget.atRest
                            ? context.stopped
                            : context.inkSoft))),
            if (r != null) _figures(r),
            const SizedBox(height: 18),
            Row(children: [
              Expanded(
                child: Field(
                  key: const ValueKey('try-name'),
                  controller: _find,
                  focusNode: _findFocus,
                  onChanged: (_) => setState(() {
                    _tried = null;
                    _sift();
                  }),
                  onFieldSubmitted: (_) => _ask(),
                  decoration: InputDecoration(
                      isDense: true,
                      prefixIcon: const Icon(Icons.search, size: 18),
                      hintText: context.narrow
                          ? tr('Find')
                          : tr('Find, or Enter to ask which way a name '
                              'would go')),
                ),
              ),
              const SizedBox(width: 10),
              FilledButton(
                  onPressed: widget.atRest ? null : _ask,
                  child: Text(tr('Ask'))),
            ]),
            if (_tried != null)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(_tried!,
                    key: const ValueKey('tried'),
                    style: TextStyle(fontSize: 13, color: context.ink)),
              ),
            const SizedBox(height: 14),
            Wrap(
                alignment: WrapAlignment.spaceBetween,
                crossAxisAlignment: WrapCrossAlignment.center,
                runSpacing: 8,
                children: [
                  SegmentedButton<bool>(
                    showSelectedIcon: false,
                    segments: [
                      ButtonSegment(
                          value: false,
                          label: Text(
                              '${tr('Recent')} ${count(recent.length, all.length)}')),
                      ButtonSegment(
                          value: true,
                          label: Text(
                              '${tr('Rules')} ${count(_found.length, _rules.length)}')),
                    ],
                    selected: {_ofRules},
                    onSelectionChanged: (s) =>
                        setState(() => _ofRules = s.first),
                  ),
                  if (_ofRules || _dirty)
                    Row(mainAxisSize: MainAxisSize.min, children: [
                      if (_dirty)
                        TextButton(
                            onPressed: _saving ? null : _loadRules,
                            child: Text(tr('Reload'))),
                      TextButton.icon(
                          key: const ValueKey('add-rule'),
                          onPressed:
                              _fields == null || widget.readOnly ? null : _add,
                          icon: const Icon(Icons.add, size: 18),
                          label: Text(tr('Add a rule'))),
                      const SizedBox(width: 6),
                      FilledButton(
                          key: const ValueKey('save-rules'),
                          onPressed: _dirty && !_saving && !widget.readOnly
                              ? _save
                              : null,
                          child: Text(tr('Save rules'))),
                    ]),
                ]),
            if (_note != null)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(_note!,
                    key: const ValueKey('names-note'),
                    style: TextStyle(
                        fontSize: 12,
                        color: _noteOk ? context.inkSoft : context.stopped)),
              ),
            if (_ofRules)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: Text(
                    tr('The most specific rule wins: an exact name, then the '
                        'longest suffix, then a keyword.'),
                    style: TextStyle(fontSize: 12, color: context.inkSoft)),
              ),
            const SizedBox(height: 10),
            if ((_ofRules ? _found : recent).isEmpty)
              Text(
                  _wanted.isEmpty && !_ofRules
                      ? tr('No names looked up yet.')
                      : tr('nothing found'),
                  style: TextStyle(color: context.inkFaint)),
          ]),
        ),
        SliverPadding(
          padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 28),
          sliver: _ofRules
              ? SliverList.builder(
                  itemCount: _found.length,
                  itemBuilder: (context, i) => ReadOnly(
                      on: widget.readOnly, child: _ruleRow(_found[i], i)))
              : DecoratedSliver(
                  decoration: BoxDecoration(
                      color: context.board,
                      borderRadius: BorderRadius.circular(12),
                      border: Border.all(
                          color: recent.isEmpty
                              ? Colors.transparent
                              : context.rule)),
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

  /// One more rule, first, about what the find field says if it says anything.
  void _add() => setState(() {
        final rule = NameRule('suffix', _find.text.trim(), 'direct');
        _rules.insert(0, rule);
        _found = [rule, ..._found];
        _ofRules = _dirty = true;
      });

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

  Widget _ruleRow(NameRule rule, int i) {
    final kind = DropdownButton<String>(
      isExpanded: true,
      value: rule.kind,
      items: [
        for (final k in NameRule.kinds)
          DropdownMenuItem(value: k, child: Text(kindWord(k)))
      ],
      onChanged: (v) => setState(() {
        rule.kind = v ?? rule.kind;
        _dirty = true;
      }),
    );
    final value = Field(
      key: ValueKey('rule-value-$i'),
      initialValue: rule.value,
      decoration: InputDecoration(
          isDense: true,
          // A list is a file beside the config, or an address.
          hintText: rule.kind == 'list' ? 'cn.txt · https://…' : 'example.com'),
      onChanged: (v) => setState(() {
        rule.value = v;
        _dirty = true;
      }),
    );
    final way = DropdownButton<String>(
      isExpanded: true,
      value: rule.verdict,
      items: [
        // The verdicts, then the configuration's lanes; and what the
        // rule says now, whatever it is, so that it can be shown.
        for (final v in {...NameRule.verdicts, ..._lanes, rule.verdict})
          DropdownMenuItem(
              value: v,
              child: Text(wayWord(v), overflow: TextOverflow.ellipsis))
      ],
      onChanged: (v) => setState(() {
        rule.verdict = v ?? rule.verdict;
        _dirty = true;
      }),
    );
    final away = IconButton(
      tooltip: tr('Remove'),
      icon: const Icon(Icons.close, size: 18),
      onPressed: () => setState(() {
        _rules.remove(rule);
        _found = [..._found]..remove(rule);
        _dirty = true;
      }),
    );
    return Padding(
      key: ObjectKey(rule),
      padding: EdgeInsets.only(bottom: context.narrow ? 16 : 6),
      child: context.narrow
          ? Column(children: [
              Row(children: [Expanded(child: value), away]),
              Row(children: [
                Expanded(child: kind),
                const SizedBox(width: 20),
                Expanded(child: way),
                const SizedBox(width: 40),
              ]),
            ])
          : Row(children: [
              SizedBox(width: 120, child: kind),
              const SizedBox(width: 10),
              Expanded(child: value),
              const SizedBox(width: 10),
              SizedBox(width: 110, child: way),
              away,
            ]),
    );
  }

  Widget _decisionRow(NameDecision d) {
    final (word, tunnel) = verdictWords(d.verdict);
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
              about: switch (ruleFor(d, _rules)) {
                NameRule(kind: 'domain', :final value) => value,
                final rule =>
                  tr('{name} and all under it', {'name': rule.value})
              },
              ways: [...NameRule.verdicts, ..._lanes],
              onWay:
                  _fields == null || _saving ? null : (way) => _send(d, way)),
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

/// Which way something goes, and a menu of the ways it could, [about] whom it
/// is said at its top. Without [onWay] there is nothing to choose.
class WayChip extends StatelessWidget {
  final String text, about;
  final Color color;
  final List<String> ways;
  final ValueChanged<String>? onWay;
  const WayChip(
      {super.key,
      required this.text,
      required this.color,
      required this.about,
      required this.ways,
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
      tooltip: tr('Choose which way it goes'),
      onSelected: onWay,
      itemBuilder: (context) => [
        PopupMenuItem(
            enabled: false,
            height: 34,
            child: Text(about,
                style: TextStyle(fontSize: 12, color: context.inkSoft))),
        for (final way in ways)
          PopupMenuItem(value: way, height: 40, child: Text(wayWord(way))),
      ],
      child: chip,
    );
  }
}
