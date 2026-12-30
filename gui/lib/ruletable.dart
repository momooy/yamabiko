// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The table of rules in the settings: each line with its place, by which it is
// dragged to another, what it is about and where that goes; a line put in or
// changed; and where a connection would go by the table as it stands.

import 'dart:io';

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'machines.dart';
import 'namespage.dart';
import 'rail.dart';
import 'rules.dart';
import 'theme.dart';

/// A connection that is tried: what is said of it.
class Trial {
  String to = '', program = '', port = '', device = '', time = '';
  bool udp = false;
  int day = 0; // of the week, Monday being 1; 0: today

  /// As the core is asked. What is pasted may be a page's whole address.
  Map<String, String> get query {
    var host = to.trim().replaceFirst(RegExp(r'^\w+://'), '');
    host = host.split(RegExp(r'[/?#]')).first;
    var at = port.trim();
    if (RegExp(r'^([^:]+|\[.*\]):(\d+)$').firstMatch(host) case final m?) {
      host = m[1]!;
      if (at.isEmpty) at = m[2]!;
    }
    host = host.replaceAll(RegExp(r'[\[\]]'), '');
    return {
      InternetAddress.tryParse(host) == null ? 'name' : 'addr': host,
      if (at.isNotEmpty) 'port': at,
      if (udp) 'udp': '1',
      if (program.trim().isNotEmpty) 'app': program.trim(),
      if (device.trim().isNotEmpty) 'device': device.trim(),
      if (time.trim().isNotEmpty) 'time': time.trim(),
      if (day > 0) 'weekday': '$day',
    };
  }
}

/// What the monitor saw of it: which way it would go, by which line, by which
/// server; and of a script where in it that was said, for what time, and what
/// it has printed.
class Tried {
  final String way, by, exit, problem, at;
  final int line;
  final List<String> printed;
  Tried.fromJson(Map<String, dynamic> j)
      : way = '${j['way'] ?? ''}',
        by = '${j['by'] ?? ''}',
        exit = '${j['exit'] ?? ''}',
        problem = '${j['problem'] ?? ''}',
        at = '${j['at'] ?? ''}',
        line = (j['line'] as num?)?.toInt() ?? 0,
        printed = [for (final p in (j['printed'] as List?) ?? const []) '$p'];
}

/// yamabiko cannot have a configuration, and [why].
class Refused implements Exception {
  final String why;
  const Refused(this.why);
  @override
  String toString() => why;
}

/// What can be chosen in the table.
class RuleChoices {
  final List<String> kinds, lanes, servers;
  final bool first; // a rule may ask first
  final Exits exits; // by which a server is called
  const RuleChoices(
      {this.kinds = const [],
      this.lanes = const [],
      this.servers = const [],
      this.first = false,
      this.exits = const Exits()});

  /// The ways that one of [kind] can go: a line of Lua may say it itself.
  List<String> ways(String kind) => [
        if (kind == 'lua') '',
        ...Rule.ways,
        if (first && Rule.who.contains(kind)) 'ask',
        ...lanes,
        ...servers
      ];

  /// The lane or the server that [way] is, as it is written there: to the core
  /// large letters and small ones are the same.
  String named(String way) => [...lanes, ...servers].firstWhere(
      (n) => n.toLowerCase() == way.toLowerCase(),
      orElse: () => way);

  String word(String way) {
    final name = named(way);
    return servers.contains(name) ? exits.words(name) : wayWord(name);
  }
}

class RuleTable extends StatefulWidget {
  final List<Rule> rules;
  final RuleChoices choices;

  /// The home country, whose networks go direct before any rule unless there is
  /// one about it; '' for none.
  final String home;

  /// The rules that failed as they were asked, and why.
  final Map<String, String> failed;
  final bool readOnly;

  /// The devices behind this machine come into it too.
  final bool gateway;

  /// A doorbell: [rules] are others, and are to be looked at.
  final VoidCallback changed;

  /// The programs with a connection just now.
  final Future<List<String>> Function() programs;

  /// Asks where a connection would go; null: nobody can say.
  final Future<Tried> Function(Trial trial)? attempt;

  /// What there is against the table with [rule] in it, in the place of [was]
  /// or as a new one.
  final Future<String?> Function(Rule rule, Rule? was) check;
  const RuleTable(
      {super.key,
      required this.rules,
      required this.choices,
      this.home = '',
      this.failed = const {},
      this.readOnly = false,
      this.gateway = false,
      required this.changed,
      required this.programs,
      required this.attempt,
      required this.check});

  @override
  State<RuleTable> createState() => _RuleTableState();
}

class _RuleTableState extends State<RuleTable> {
  final _find = TextEditingController();
  final _findFocus = FocusNode();
  final _trial = Trial();
  Tried? _tried;
  String? _why; // it could not be tried
  int _asked = 0; // scoreboard: the question that is out, by its number

  @override
  void didUpdateWidget(RuleTable old) {
    super.didUpdateWidget(old);
    if (!identical(old.rules, widget.rules) && _asked > 0) _try();
  }

  @override
  void dispose() {
    _find.dispose();
    _findFocus.dispose();
    super.dispose();
  }

  Rule? _home;

  /// The home country's rule where nobody has written one: it is the first.
  Rule? get _first {
    final home = widget.home;
    if (home.isEmpty ||
        widget.rules.any((r) =>
            !r.off && r.kind == 'country' && r.what.toLowerCase() == home)) {
      return null;
    }
    if (_home?.what != home ||
        _home!.way != 'direct' ||
        widget.rules.contains(_home)) {
      _home = Rule('country', home, 'direct');
    }
    return _home;
  }

  List<Rule> get _all => [if (_first case final home?) home, ...widget.rules];

  /// Has these be the table. The home country's is written where it is not what
  /// goes without saying.
  void _set(List<Rule> all) {
    if (identical(all.firstOrNull, _home) && _home!.way == 'direct') {
      all.removeAt(0);
    }
    setState(() => widget.rules
      ..clear()
      ..addAll(all));
    _changed();
  }

  List<Rule> get _shown {
    final want = _find.text.trim().toLowerCase();
    return [
      for (final r in _all)
        if ('${kindWord(r.kind)} ${r.what} ${widget.choices.word(r.way)}'
            .toLowerCase()
            .contains(want))
          r
    ];
  }

  void _changed() {
    widget.changed();
    if (_asked > 0) _try();
  }

  Future<void> _try() async {
    if (widget.attempt == null || _trial.to.trim().isEmpty) return;
    final n = ++_asked;
    Tried? tried;
    String? why;
    try {
      tried = await widget.attempt!(_trial);
    } catch (e) {
      why = faultWords('$e');
    }
    // An answer to an earlier one is dropped.
    if (mounted && n == _asked) {
      setState(() {
        _tried = tried;
        _why = why;
      });
    }
  }

  /// The line that the arbiter, which is the core, gave what was tried.
  Rule? get _has {
    final by = ruleParts(_tried?.by ?? '').$1;
    return _all.where((r) => by != null && !r.off && r.says(by)).firstOrNull;
  }

  Future<void> _edit([Rule? rule]) async {
    final said = await showDialog<RuleSaid>(
        context: context,
        builder: (_) => RuleDialog(
            rule: rule,
            place: rule == null ? null : widget.rules.indexOf(rule) + 1,
            choices: widget.choices,
            programs: widget.programs,
            check: widget.check));
    if (said == null || !mounted) return;
    final rules = widget.rules;
    setState(() {
      if (rule == null) {
        putRule(rules, said.rule!);
      } else {
        final was = rules.indexOf(rule);
        rules.removeAt(was);
        if (said.rule case final now?) {
          rules.insert(
              ((said.place ?? was + 1) - 1).clamp(0, rules.length), now);
        }
      }
    });
    _changed();
  }

  @override
  Widget build(BuildContext context) {
    final shown = _shown, all = _find.text.trim().isEmpty;
    return SliverMainAxisGroup(slivers: [
      SliverToBoxAdapter(
        child:
            Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
          FindHeading(tr('Rules'),
              said: Text(
                  all
                      ? '${widget.rules.length}'
                      : '${shown.length} / ${widget.rules.length}',
                  style: TextStyle(fontSize: 12, color: context.inkSoft)),
              field: const ValueKey('find-rule'),
              find: _find,
              focus: _findFocus,
              hint: tr('Find'),
              changed: () => setState(() {}),
              more: [
                const SizedBox(width: 8),
                TextButton.icon(
                    key: const ValueKey('add-rule'),
                    onPressed: widget.readOnly ? null : _edit,
                    icon: const Icon(Icons.add, size: 18),
                    label: Text(tr('Add'))),
              ]),
          Padding(
            padding: const EdgeInsets.only(bottom: 10),
            child: Text(
                tr('Read from the top: the first that fits counts. Among those '
                    'about names and networks it is the closest, wherever it '
                    'stands.'),
                style: TextStyle(
                    fontSize: 12, height: 1.4, color: context.inkSoft)),
          ),
          if (widget.attempt != null) _strip(),
          Container(
            decoration: BoxDecoration(
                color: context.board, border: Border.all(color: context.rule)),
            child: Heads(
              child: Row(children: [
                Expanded(child: Text(tr('About'))),
                const SizedBox(width: 10),
                SizedBox(
                    width: context.narrow ? _narrowWay : _way,
                    child: Text(tr('Goes by'))),
              ]),
            ),
          ),
        ]),
      ),
      SliverReorderableList(
        itemCount: shown.length,
        // At the eop of a drag, with the place as it is once the line is out.
        onReorderItem: (from, to) {
          final all = _all;
          _set(all..insert(to, all.removeAt(from)));
        },
        proxyDecorator: (child, _, __) =>
            Material(elevation: 6, color: context.board, child: child),
        itemBuilder: (context, i) =>
            _row(shown[i], i, dragged: all && !widget.readOnly),
      ),
      SliverToBoxAdapter(
        child: Container(
          height: shown.isEmpty ? 46 : 1,
          alignment: Alignment.center,
          decoration: BoxDecoration(
              color: context.board,
              border: Border(
                  left: BorderSide(color: context.rule),
                  right: BorderSide(color: context.rule),
                  bottom: BorderSide(color: context.rule))),
          child: shown.isEmpty
              ? Text(all ? tr('None') : tr('nothing found'),
                  style: TextStyle(fontSize: 13, color: context.inkFaint))
              : null,
        ),
      ),
    ]);
  }

  /// Whether it may be the time that says where one goes.
  bool get _timed => widget.rules.any((r) => !r.off && r.kind == 'lua');

  /// The driver, where a made-up connection is put in, and under it what the
  /// monitor saw of that.
  Widget _strip() {
    Widget field(String key, String hint, ValueChanged<String> set,
            {double? width, TextInputType? keyboard}) =>
        SizedBox(
          width: width,
          height: 34,
          child: Field(
              key: ValueKey('try-$key'),
              keyboardType: keyboard,
              style: const TextStyle(fontSize: 13),
              decoration: InputDecoration(
                  isDense: true,
                  hintText: hint,
                  contentPadding:
                      const EdgeInsets.symmetric(horizontal: 10, vertical: 8)),
              onChanged: set,
              onFieldSubmitted: (_) => _try()),
        );
    Widget choice<T>(String key, double width, T now, Map<T, String> words,
            ValueChanged<T> set) =>
        SizedBox(
          width: width,
          child: DropdownButton<T>(
              key: ValueKey('try-$key'),
              isExpanded: true,
              isDense: true,
              underline: const SizedBox.shrink(),
              style: Theme.of(context)
                  .textTheme
                  .bodyMedium!
                  .copyWith(fontSize: 13, color: context.ink),
              value: now,
              items: [
                for (final MapEntry(:key, :value) in words.entries)
                  DropdownMenuItem(value: key, child: Text(value)),
              ],
              onChanged: (v) {
                setState(() => set(v as T));
                if (_asked > 0) _try();
              }),
        );
    final to = field('to', tr('name or address'), (v) => _trial.to = v);
    final more = [
      if (widget.choices.kinds.contains('app'))
        field('app', tr('Program'), (v) => _trial.program = v, width: 140),
      if (widget.gateway)
        field('device', '192.168.1.50', (v) => _trial.device = v, width: 140),
      field('port', '443', (v) => _trial.port = v,
          width: 76, keyboard: TextInputType.number),
      choice('udp', 64, _trial.udp, const {false: 'TCP', true: 'UDP'},
          (v) => _trial.udp = v),
      if (_timed) ...[
        field('time', '21:30', (v) => _trial.time = v, width: 76),
        choice(
            'day',
            72,
            _trial.day,
            [
              tr('Today'),
              tr('Mon'),
              tr('Tue'),
              tr('Wed'),
              tr('Thu'),
              tr('Fri'),
              tr('Sat'),
              tr('Sun')
            ].asMap(),
            (v) => _trial.day = v),
      ],
    ];
    final ask = FilledButton.tonal(
        key: const ValueKey('try'),
        style: FilledButton.styleFrom(
            minimumSize: const Size(0, 34),
            padding: const EdgeInsets.symmetric(horizontal: 14),
            tapTargetSize: MaterialTapTargetSize.shrinkWrap),
        onPressed: _try,
        child: Text(tr('Try it')));
    // One line where the address has 200 left beside what else there is.
    final wide = 640 + (widget.gateway ? 148 : 0) + (_timed ? 164 : 0);
    return Padding(
      padding: const EdgeInsets.only(bottom: 10),
      child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: 4,
          children: [
            LayoutBuilder(
                builder: (context, box) => box.maxWidth < wide
                    ? Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        spacing: 8,
                        children: [
                            Row(
                                spacing: 8,
                                children: [Expanded(child: to), ask]),
                            Wrap(
                                spacing: 8,
                                runSpacing: 8,
                                crossAxisAlignment: WrapCrossAlignment.center,
                                children: more),
                          ])
                    : Row(
                        spacing: 8,
                        children: [Expanded(child: to), ...more, ask])),
            if (_tried != null || _why != null)
              Padding(
                padding: const EdgeInsets.only(top: 4),
                child: Text(_why ?? _answer(_tried!),
                    key: const ValueKey('tried'),
                    style: TextStyle(
                        fontSize: 13,
                        fontWeight: FontWeight.w600,
                        color: _why != null || _tried!.problem.isNotEmpty
                            ? context.stopped
                            : context.ink)),
              ),
            if (_tried case final t? when _timed) ...[
              for (final line in t.printed)
                Text(line,
                    maxLines: 2,
                    overflow: TextOverflow.ellipsis,
                    style: mono.copyWith(color: context.inkSoft)),
              if (t.at.isNotEmpty)
                Text(tr('Tried for {at}', {'at': t.at}),
                    style: TextStyle(fontSize: 11, color: context.inkSoft)),
            ],
          ]),
    );
  }

  String _answer(Tried t) {
    final exits = widget.choices.exits, word = widget.choices.word;
    final way = switch (t.way.isEmpty ? 'proxy' : t.way) {
      '?' => '', // which is why there is a problem
      final way when t.exit.isEmpty => word(way),
      'proxy' => exits.words(t.exit),
      final lane => {word(lane), exits.words(t.exit)}.join(' · '),
    };
    final by = switch (_has) {
      final r? when identical(r, _first) => tr('Home country'),
      final r? => tr('No. {n}', {'n': widget.rules.indexOf(r) + 1}),
      _ => reason(t.way == 'direct' ? 'domestic' : 'foreign', t.by),
    };
    return [
      by,
      if (t.line > 0) ' · ${tr('line {n}', {'n': t.line})}',
      if (way.isNotEmpty) ' → $way',
      if (t.problem.isNotEmpty) ' · ${faultWords(t.problem)}'
    ].join();
  }

  static const double _kind = 104, _way = 158, _narrowWay = 128;

  Widget _row(Rule rule, int i, {required bool dragged}) {
    final place = widget.rules.indexOf(rule) + 1, home = place == 0;
    final read = rule.kind.isNotEmpty, on = read && !rule.off;
    final failed = widget.failed.entries
        .where((e) => on && (ruleParts(e.key).$1?.says(rule) ?? false))
        .firstOrNull;
    final ink = on ? context.ink : context.inkFaint;
    final kind = Text(read ? kindWord(rule.kind) : '',
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(fontSize: 12, color: on ? context.inkSoft : ink));
    final what = Text(rule.what,
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: rule.kind == 'lua'
            ? mono.copyWith(fontSize: 12, color: ink)
            : TextStyle(fontSize: 13, color: ink));
    final tried = identical(rule, _has);
    final number = tried ? Theme.of(context).colorScheme.onPrimary : ink;
    return Container(
      key: ObjectKey(rule),
      decoration: BoxDecoration(
          color: context.board,
          border: Border(
              left: BorderSide(color: context.rule),
              right: BorderSide(color: context.rule),
              top: i == 0 ? BorderSide.none : BorderSide(color: context.rule))),
      child: InkWell(
        onTap: widget.readOnly || home ? null : () => _edit(rule),
        child: Ruled(
          shaded: tried,
          hour: tried ? context.lineColor : Ruled.pale(context),
          number: ReorderableDragStartListener(
            index: i,
            enabled: dragged,
            child: MouseRegion(
              cursor: dragged ? SystemMouseCursors.grab : MouseCursor.defer,
              child: Container(
                color: Colors.transparent, // so that all of it is taken hold of
                alignment: Alignment.center,
                child: home
                    ? Icon(Icons.home_outlined, size: 16, color: number)
                    : hourText(place, number),
              ),
            ),
          ),
          child: Padding(
            padding: const EdgeInsets.symmetric(vertical: 6),
            child: Row(children: [
              if (!context.narrow) SizedBox(width: _kind, child: kind),
              Expanded(
                child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (context.narrow && read) kind,
                      what,
                      if (home)
                        Text(
                            tr('Goes before the rules. Drag it to give it '
                                'another place.'),
                            style: TextStyle(
                                fontSize: 11, color: context.inkSoft)),
                      if (failed != null)
                        Text(faultWords(failed.value),
                            style: TextStyle(
                                fontSize: 11, color: context.stopped)),
                    ]),
              ),
              const SizedBox(width: 10),
              SizedBox(
                width: context.narrow ? _narrowWay : _way,
                child: !read
                    ? null
                    : rule.off
                        ? Align(
                            alignment: Alignment.centerLeft,
                            child: Plate(tr('Off'), color: context.inkFaint))
                        : WayChip(
                            key: ValueKey('rule-way:$place'),
                            text: widget.choices.word(rule.way),
                            color: wayColor(context, rule.way),
                            about: rule.what,
                            ways: widget.choices.ways(rule.kind),
                            word: widget.choices.word,
                            onWay: widget.readOnly
                                ? null
                                : (way) {
                                    final all = _all;
                                    rule.way = way;
                                    _set(all);
                                  }),
              ),
            ]),
          ),
        ),
      ),
    );
  }
}

/// What was said of a line: what it is now, null where it is to go, and the
/// place that it is to have.
typedef RuleSaid = ({Rule? rule, int? place});

/// Asks for a new line, or for what one is to be.
class RuleDialog extends StatefulWidget {
  final Rule? rule;
  final int? place;
  final RuleChoices choices;
  final Future<List<String>> Function() programs;
  final Future<String?> Function(Rule rule, Rule? was) check;
  const RuleDialog(
      {super.key,
      this.rule,
      this.place,
      required this.choices,
      required this.programs,
      required this.check});

  @override
  State<RuleDialog> createState() => _RuleDialogState();
}

class _RuleDialogState extends State<RuleDialog> {
  late String _kind = widget.rule?.kind ??
      (widget.choices.kinds.contains('app') ? 'app' : 'suffix');
  late String _way = widget.choices.named(widget.rule?.way ?? 'direct');
  late bool _off = widget.rule?.off ?? false;
  late final _what = TextEditingController(text: widget.rule?.what);
  late final _place = TextEditingController(text: '${widget.place ?? ''}');
  late final Future<List<String>> _running = widget.programs();
  bool get _programs => _kind == 'app' || _kind == 'tree';
  String? _why;
  bool _checking = false;

  @override
  void dispose() {
    _what.dispose();
    _place.dispose();
    super.dispose();
  }

  /// Closes, if the core has nothing against it. Until that has answered there
  /// is backpressure: nothing more is taken.
  Future<void> _done() async {
    if (_checking || _what.text.trim().isEmpty) return;
    final what = _programs ? programOf(_what.text) : _what.text;
    final rule = Rule(
        _kind, what.trim().replaceAll(RegExp(r'\s*\n\s*'), ' '), _way,
        off: _off);
    setState(() => _checking = true);
    final why = _off ? null : await widget.check(rule, widget.rule);
    if (!mounted) return;
    if (why == null) {
      Navigator.pop<RuleSaid>(
          context, (rule: rule, place: int.tryParse(_place.text.trim())));
    } else {
      setState(() {
        _checking = false;
        _why = faultWords(why);
      });
    }
  }

  /// Puts a question there, of a server with the first there is, and of what
  /// else with the cursor where that is said.
  void _ask(String question) {
    final c = widget.choices;
    final of = question == 'up' || question == 'rtt'
        ? c.servers.followedBy(c.lanes).firstOrNull ?? ''
        : '';
    _put("$question('$of')", back: of.isEmpty ? 3 : 0);
  }

  /// Puts [word] where the cursor is, and that [back] from its end.
  void _put(String word, {int back = 0}) {
    final at = _what.selection.isValid
        ? _what.selection
        : TextSelection.collapsed(offset: _what.text.length);
    final before = at.textBefore(_what.text), after = at.textAfter(_what.text);
    final gap = before.isEmpty || before.endsWith(' ') ? '' : ' ';
    _what.value = TextEditingValue(
        text: '$before$gap$word $after',
        selection: TextSelection.collapsed(
            offset: before.length + gap.length + word.length + 1 - back));
  }

  @override
  Widget build(BuildContext context) {
    final c = widget.choices;
    // What it is [now] is offered whether or not it is one of [all].
    Widget choice(Key key, String label, String now, Iterable<String> all,
            String Function(String) word, ValueChanged<String> set,
            {String? help}) =>
        DropdownButtonFormField<String>(
            key: key,
            initialValue: now,
            isExpanded: true,
            decoration: InputDecoration(
                isDense: true,
                labelText: label,
                helperText: help,
                helperMaxLines: 3),
            items: [
              for (final one in {...all, now})
                DropdownMenuItem(
                    value: one,
                    child: Text(word(one), overflow: TextOverflow.ellipsis))
            ],
            onChanged: (v) => setState(() {
                  set(v!);
                  _why = null;
                }));
    final help = kindHelp(_kind, _way);
    return AlertDialog(
      title: Text(widget.rule == null
          ? tr('Add a rule')
          : tr('No. {n}', {'n': widget.place})),
      content: SizedBox(
        width: 480,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                choice(const ValueKey('rule-kind'), tr('Kind'), _kind,
                    allKinds.where(c.kinds.contains), kindWord, (v) {
                  _kind = v;
                  if (!c.ways(v).contains(_way)) _way = 'direct';
                }),
                const SizedBox(height: 14),
                Field(
                    key: const ValueKey('rule-what'),
                    controller: _what,
                    autofocus: widget.rule == null,
                    minLines: _kind == 'lua' ? 2 : 1,
                    maxLines: _kind == 'lua' ? 6 : 1,
                    style: _kind == 'lua' ? mono.copyWith(fontSize: 13) : null,
                    decoration: InputDecoration(
                        isDense: true,
                        hintText: kindHint(_kind, _way),
                        helperText: help.isEmpty ? null : help,
                        helperMaxLines: 3,
                        errorText: _why,
                        errorMaxLines: 4),
                    onChanged: (_) {
                      if (_why != null) setState(() => _why = null);
                    },
                    onFieldSubmitted: (_) => _done()),
                if (_kind == 'lua') ...[
                  const SizedBox(height: 10),
                  Wrap(spacing: 5, runSpacing: 5, children: [
                    for (final w in luaWords) _Word(w, () => _put(w)),
                    for (final q in luaQuestions)
                      _Word("$q('…')", () => _ask(q)),
                  ]),
                ],
                if (_programs)
                  FutureBuilder(
                      future: _running,
                      builder: (_, now) => (now.data ?? const []).isEmpty
                          ? const SizedBox.shrink()
                          : Padding(
                              padding: const EdgeInsets.only(top: 12),
                              child: Column(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    Text(tr('Connected now'),
                                        style: TextStyle(
                                            fontSize: 12,
                                            color: context.inkSoft)),
                                    const SizedBox(height: 6),
                                    Wrap(spacing: 6, runSpacing: 6, children: [
                                      for (final p in now.data!)
                                        ActionChip(
                                            visualDensity:
                                                VisualDensity.compact,
                                            label: Text(p),
                                            onPressed: () => _what.text = p),
                                    ]),
                                  ]),
                            )),
                const SizedBox(height: 14),
                KeyedSubtree(
                  key: const ValueKey('rule-way'),
                  child: choice(
                      ValueKey(_kind == 'lua'), // its ways are others
                      tr('Goes by'),
                      _way,
                      c.ways(_kind),
                      c.word,
                      (v) => _way = v,
                      help: _way == 'ask'
                          ? tr('Asked once for each site. Once allowed, it '
                              'goes by the rules below.')
                          : null),
                ),
                if (widget.rule != null) ...[
                  const SizedBox(height: 14),
                  Row(children: [
                    SizedBox(
                      width: 96,
                      child: Field(
                          key: const ValueKey('rule-place'),
                          controller: _place,
                          keyboardType: TextInputType.number,
                          decoration: InputDecoration(
                              isDense: true, labelText: tr('Place'))),
                    ),
                    const Spacer(),
                    Text(tr('On')),
                    const SizedBox(width: 6),
                    Switch(
                        key: const ValueKey('rule-on'),
                        value: !_off,
                        onChanged: (v) => setState(() => _off = !v)),
                  ]),
                ],
              ]),
        ),
      ),
      actions: [
        if (widget.rule != null)
          TextButton(
              onPressed: () =>
                  Navigator.pop<RuleSaid>(context, (rule: null, place: null)),
              child:
                  Text(tr('Remove'), style: TextStyle(color: context.stopped))),
        TextButton(
            onPressed: () => Navigator.pop(context), child: Text(tr('Cancel'))),
        FilledButton(
            key: const ValueKey('rule-done'),
            onPressed: _checking ? null : _done,
            child: Text(widget.rule == null ? tr('Add') : tr('Done'))),
      ],
    );
  }
}

/// A word that Lua has here, to be put in at a click.
class _Word extends StatelessWidget {
  final String word;
  final VoidCallback onTap;
  const _Word(this.word, this.onTap);

  @override
  Widget build(BuildContext context) => Material(
        color: context.ground,
        shape: RoundedRectangleBorder(
            side: BorderSide(color: context.rule),
            borderRadius: BorderRadius.circular(5)),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 7, vertical: 5),
            child: Text(word, style: mono.copyWith(color: context.ink)),
          ),
        ),
      );
}
