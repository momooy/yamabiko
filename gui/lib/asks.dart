// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What a rule has asked about before a program may connect to it: the questions,
// above whatever page is shown until something is said of them, and what was
// said, which can be changed. Meanwhile there is backpressure: the connection
// waits.

import 'dart:async';

import 'package:material_ui/material_ui.dart';

import 'l10n.dart';
import 'main.dart';
import 'namespage.dart';
import 'phone.dart';
import 'rail.dart';
import 'theme.dart';

/// What is asked about, and answered, once: a program, or a device, by its name
/// and the site that it is to connect to.
typedef Wish = ({String who, String what});

/// A wish of which nothing was said yet, by the first connection that had it.
class Question {
  final Wish wish;
  final String host, app, exe;
  final String script; // that app, an interpreter, runs
  final int port, held; // held: the connections that wait for it now
  final bool udp;
  Question.fromJson(Map<String, dynamic> j)
      : wish = (who: '${j['who'] ?? ''}', what: '${j['what'] ?? ''}'),
        host = '${j['host'] ?? ''}',
        app = '${j['app'] ?? ''}',
        exe = '${j['exe'] ?? ''}',
        script = '${j['script'] ?? ''}',
        port = (j['port'] as num?)?.toInt() ?? 0,
        held = (j['held'] as num?)?.toInt() ?? 0,
        udp = j['udp'] == true;

  /// Where it is to connect to, and at which port.
  String get to => '${host.isEmpty ? wish.what : host}:$port';

  /// What connects: a script by its own name, and of a program that was started
  /// by the one that is asked about, that one.
  String get program => script.isNotEmpty
      ? script.split('/').last
      : app.isEmpty
          ? whoOf(wish)
          : app;
  String get from => [
        if (wish.who.isNotEmpty && wish.who != program && app.isNotEmpty)
          tr('started by {name}', {'name': wish.who}),
        if (script.isNotEmpty) tr('run by {name}', {'name': app})
      ].join(' · ');
}

/// Whose a wish is, as it is called where nobody knows.
String whoOf(Wish w) => w.who.isNotEmpty
    ? w.who
    : onPhone
        ? tr('An application')
        : tr('unknown program');

/// What was said of a wish.
class Answer {
  final Wish wish;
  final bool yes;
  final String? at; // as the core writes a time
  Answer.fromJson(Map<String, dynamic> j)
      : wish = (who: '${j['who'] ?? ''}', what: '${j['what'] ?? ''}'),
        yes = j['yes'] == true,
        at = j['at'] as String?;
}

/// Both, as yamabiko has them (GET /asks).
class AskReport {
  final List<Question> asked;
  final List<Answer> said;
  final String? since;
  const AskReport(this.asked, this.said, [this.since]);

  factory AskReport.fromJson(Map<String, dynamic> j) => AskReport(
      [for (final q in (j['asked'] as List?) ?? const []) Question.fromJson(q)],
      [for (final a in (j['said'] as List?) ?? const []) Answer.fromJson(a)],
      j['since'] as String?);
}

/// What is said of a wish: that it may be, or not, from now on; or nothing, and
/// it is asked again.
enum Say { yes, no, nothing }

/// Follows what is asked for as long as it is [on], seen or not: a program waits.
/// To who listens it is a doorbell: what is new is looked up here.
class Asks extends ChangeNotifier {
  final Future<AskReport> Function(String? since) read;
  final Future<void> Function(Wish wish, Say say) tell;
  final DateTime Function() now;
  Asks({required this.read, required this.tell, this.now = DateTime.now});

  AskReport? _report;
  final Map<Wish, DateTime> _later = {};
  bool _on = false, _asking = false, _over = false;
  Timer? _next;

  bool get on => _on;

  /// There are rules that ask, or none any more.
  set on(bool on) {
    if (on == _on) return;
    _on = on;
    _next?.cancel();
    if (on) {
      _go();
    } else {
      _take(null);
    }
  }

  List<Question> get asked => _report?.asked ?? const [];
  List<Answer> get said => _report?.said ?? const [];

  /// Those to be put to whoever is here. One that was put off comes again when
  /// a program waits for it after that.
  List<Question> get open => [
        for (final q in asked)
          if (switch (_later[q.wish]) {
            null => true,
            final at => q.held > 0 && now().difference(at) > _quiet
          })
            q
      ];
  static const _quiet = Duration(minutes: 10);

  void putOff(Iterable<Question> those) {
    for (final q in those) {
      _later[q.wish] = now();
    }
    notifyListeners();
  }

  /// What is said is here again once yamabiko tells of it.
  Future<void> say(Wish wish, Say say) async {
    await tell(wish, say);
    _later.remove(wish);
  }

  void _take(AskReport? r) {
    if (_over) return;
    _report = r;
    notifyListeners();
  }

  Future<void> _go() async {
    if (_asking || !_on) return;
    _asking = true;
    AskReport? r;
    try {
      r = await read(_report?.since);
    } catch (_) {/* it is asked again in a while */}
    _asking = false;
    if (!_on) return;
    _take(r);
    _next = Timer(r == null ? const Duration(seconds: 3) : _breath, _go);
  }

  /// Before the next question, so that the rest of a burst is in one answer.
  static const _breath = Duration(milliseconds: 100);

  @override
  void dispose() {
    _over = true;
    _on = false;
    _next?.cancel();
    super.dispose();
  }
}

/// The questions, above the page: each with how many connections wait for its
/// answer, and the answers there are.
class AskBoard extends StatefulWidget {
  final Asks asks;
  const AskBoard(this.asks, {super.key});

  @override
  State<AskBoard> createState() => _AskBoardState();
}

class _AskBoardState extends State<AskBoard> {
  List<Wish> _were = const [];
  Timer? _settles; // debounce: another has come under the pointer just now
  final Set<Wish> _busy = {}; // scoreboard: the answers that are on their way

  @override
  void initState() {
    super.initState();
    widget.asks.addListener(_changed);
    _were = [for (final q in widget.asks.open) q.wish];
  }

  @override
  void dispose() {
    widget.asks.removeListener(_changed);
    _settles?.cancel();
    super.dispose();
  }

  void _changed() {
    final now = [for (final q in widget.asks.open) q.wish];
    _busy.retainAll(now);
    // Another at the end moves none of those before it.
    final moved = now.length < _were.length ||
        [for (final (i, w) in _were.indexed) w != now[i]].contains(true);
    if (moved) {
      _settles?.cancel();
      _settles = Timer(const Duration(milliseconds: 400), () {});
    }
    setState(() => _were = now);
  }

  /// Does [what], but not at a click that was meant for the row before.
  VoidCallback _click(VoidCallback what) => () {
        if (!(_settles?.isActive ?? false)) what();
      };

  Future<void> _say(Question q, Say say) async {
    setState(() => _busy.add(q.wish));
    try {
      await widget.asks.say(q.wish, say);
    } catch (e) {
      if (!mounted) return;
      setState(() => _busy.remove(q.wish));
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text('$e')));
    }
  }

  @override
  Widget build(BuildContext context) {
    final open = widget.asks.open;
    if (open.isEmpty) return const SizedBox.shrink();
    return Container(
      key: const ValueKey('asks'),
      padding: EdgeInsets.fromLTRB(context.side, 10, context.side, 10),
      decoration: BoxDecoration(
          color: context.late.withValues(alpha: 0.12),
          border: Border(bottom: BorderSide(color: context.rule))),
      child: Container(
        decoration: BoxDecoration(
            color: context.board, border: Border.all(color: context.rule)),
        child: Column(mainAxisSize: MainAxisSize.min, children: [
          Ruled(
            shaded: false,
            tallest: 30,
            hour: context.late,
            child: Row(children: [
              Expanded(
                child: Text('${tr('Waiting for an answer')}  ${open.length}',
                    style: TextStyle(
                        fontSize: 12,
                        fontWeight: FontWeight.w700,
                        color: context.ink)),
              ),
              if (open.length > 1)
                TextButton(
                    key: const ValueKey('ask-later-all'),
                    style: TextButton.styleFrom(
                        minimumSize: const Size(0, 28),
                        tapTargetSize: MaterialTapTargetSize.shrinkWrap),
                    onPressed: _click(() => widget.asks.putOff(open)),
                    child: Text(tr('All later'),
                        style: const TextStyle(fontSize: 12))),
            ]),
          ),
          // Several leave room for the page.
          ConstrainedBox(
            constraints: BoxConstraints(maxHeight: context.narrow ? 220 : 168),
            child: SingleChildScrollView(
              child: Column(children: [for (final q in open) _row(q)]),
            ),
          ),
        ]),
      ),
    );
  }

  Widget _row(Question q) {
    final busy = _busy.contains(q.wish);
    final button = ButtonStyle(
        minimumSize: const WidgetStatePropertyAll(Size(64, 34)),
        padding: const WidgetStatePropertyAll(
            EdgeInsets.symmetric(horizontal: 16, vertical: 6)),
        tapTargetSize: MaterialTapTargetSize.shrinkWrap,
        textStyle: WidgetStatePropertyAll(Theme.of(context)
            .textTheme
            .labelLarge!
            .copyWith(fontSize: 13, fontWeight: FontWeight.w600)));
    final site = q.to.indexOf(q.wish.what);
    final says = Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text.rich(TextSpan(
              style: TextStyle(fontSize: 13, color: context.inkSoft),
              children: [
                TextSpan(
                    text: q.program,
                    style: TextStyle(
                        fontSize: 14,
                        fontWeight: FontWeight.w700,
                        color: context.ink)),
                const TextSpan(text: '  →  '),
                // The site is what the answer is for, whatever is before it.
                if (site > 0) TextSpan(text: q.to.substring(0, site)),
                TextSpan(
                    text: site < 0 ? q.to : q.wish.what,
                    style: TextStyle(
                        fontWeight: FontWeight.w600, color: context.ink)),
                if (site >= 0)
                  TextSpan(text: q.to.substring(site + q.wish.what.length)),
                if (q.udp) const TextSpan(text: '  UDP'),
              ])),
          if (q.from.isNotEmpty)
            Text(q.from,
                style: TextStyle(fontSize: 11, color: context.inkSoft)),
        ]);
    final answers = Row(mainAxisSize: MainAxisSize.min, children: [
      OutlinedButton(
          key: ValueKey('ask-no:${q.wish.what}'),
          style: button.copyWith(
              foregroundColor: WidgetStatePropertyAll(context.stopped),
              side: WidgetStatePropertyAll(
                  BorderSide(color: context.stopped.withValues(alpha: 0.6)))),
          onPressed: busy ? null : _click(() => _say(q, Say.no)),
          child: Text(tr('Block'))),
      const SizedBox(width: 8),
      FilledButton(
          key: ValueKey('ask-yes:${q.wish.what}'),
          style: button,
          onPressed: busy ? null : _click(() => _say(q, Say.yes)),
          child: Text(tr('Allow'))),
      IconButton(
          key: ValueKey('ask-later:${q.wish.what}'),
          tooltip: tr('Later'),
          visualDensity: VisualDensity.compact,
          icon: const Icon(Icons.close, size: 18),
          onPressed: _click(() => widget.asks.putOff([q]))),
    ]);
    return Ruled(
      key: ValueKey('ask:${q.wish.who} ${q.wish.what}'),
      lined: true,
      shaded: false,
      hour: q.held > 0
          ? context.late
          : Color.alphaBlend(
              context.late.withValues(alpha: 0.3), context.board),
      number: q.held > 0 ? hourText(q.held, context.board) : null,
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: Tooltip(
          message: q.script.isEmpty ? q.exe : q.script,
          child: context.narrow
              ? Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                      says,
                      const SizedBox(height: 6),
                      Align(alignment: Alignment.centerRight, child: answers),
                    ])
              : Row(children: [
                  Expanded(child: says),
                  const SizedBox(width: 12),
                  answers,
                ]),
        ),
      ),
    );
  }
}

/// What was said, a program's together, and what nothing was said of yet: each
/// can be said anew.
class AnswerTable extends StatelessWidget {
  final Asks asks;
  final String want; // that is looked for, in small letters
  const AnswerTable(this.asks, {super.key, this.want = ''});

  static const double _chip = 132;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
      listenable: asks,
      builder: (context, _) {
        final by = <String, List<(Wish, bool?, String?)>>{};
        for (final (w, yes, at) in [
          for (final q in asks.asked) (q.wish, null, null),
          for (final a in asks.said) (a.wish, a.yes, a.at),
        ]) {
          if ('${whoOf(w)} ${w.what}'.toLowerCase().contains(want)) {
            by.putIfAbsent(w.who, () => []).add((w, yes, at));
          }
        }
        if (by.isEmpty) {
          return Center(
              child: Text(want.isEmpty ? tr('None') : tr('nothing found'),
                  style: TextStyle(color: context.inkFaint)));
        }
        final rows = [
          for (final who in by.keys.toList()..sort()) ...[
            _program(context, who, by[who]!.length),
            for (final (w, yes, at) in by[who]!) _row(context, w, yes, at),
          ]
        ];
        return Column(children: [
          Heads(
              child: _columns(context, Text(tr('Program')), Text(tr('Answer')),
                  Text(tr('Time')))),
          Expanded(
              child: ListView.builder(
                  itemCount: rows.length, itemBuilder: (_, i) => rows[i])),
        ]);
      });

  Widget _columns(BuildContext context, Widget what, Widget answer,
          [Widget? at]) =>
      Row(children: [
        Expanded(child: what),
        const SizedBox(width: 10),
        SizedBox(width: _chip, child: answer),
        if (!context.narrow)
          SizedBox(
              width: context.letters(118),
              child: Align(alignment: Alignment.centerRight, child: at)),
      ]);

  Widget _program(BuildContext context, String who, int n) => Ruled(
        lined: true,
        shaded: false,
        hour: context.lineColor,
        number: hourText(n, Theme.of(context).colorScheme.onPrimary),
        child: Text(whoOf((who: who, what: '')),
            style: TextStyle(
                fontSize: 14, fontWeight: FontWeight.w700, color: context.ink)),
      );

  Widget _row(BuildContext context, Wish w, bool? yes, String? at) {
    final (said, color) = switch (yes) {
      null => (tr('Not answered'), context.late),
      true => (tr('Allowed'), context.ink),
      false => (tr('Blocked'), context.stopped)
    };
    return Ruled(
      lined: true,
      shaded: true,
      hour: Ruled.pale(context),
      child: Padding(
        padding: const EdgeInsets.symmetric(vertical: 6),
        child: _columns(
            context,
            Text(w.what, style: TextStyle(fontSize: 13, color: context.ink)),
            WayChip(
                key: ValueKey('said:${w.who} ${w.what}'),
                text: said,
                color: color,
                about: '${whoOf(w)} → ${w.what}',
                tip: tr('Change the answer'),
                ways: [
                  for (final s in Say.values)
                    if (yes != null || s != Say.nothing) s.name
                ],
                word: (s) => switch (Say.values.byName(s)) {
                      Say.yes => tr('Allow'),
                      Say.no => tr('Block'),
                      Say.nothing => tr('Ask again')
                    },
                onWay: (s) => _say(context, w, Say.values.byName(s))),
            at == null
                ? null
                : Text(whenText(at),
                    style: TextStyle(
                        fontSize: 12,
                        fontFeatures: const [FontFeature.tabularFigures()],
                        color: context.inkSoft))),
      ),
    );
  }

  Future<void> _say(BuildContext context, Wish w, Say say) async {
    final to = ScaffoldMessenger.of(context);
    try {
      await asks.say(w, say);
    } catch (e) {
      to.showSnackBar(SnackBar(content: Text('$e')));
    }
  }
}
