// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// Where a machine goes out, looked up as a journey is at a station: where to,
// then the ways there are, each with its changes and how long it takes.

import 'dart:math';

import 'package:material_ui/material_ui.dart';

import 'l10n.dart';
import 'machines.dart';
import 'rail.dart';
import 'theme.dart';

/// A journey as a line: a stop for each machine on it, and between two as much
/// of the line as it takes, against [longest], the longest there is beside it.
class JourneyLine extends StatelessWidget {
  static const double _least = 62;
  static double height(BuildContext context) => 24 + context.letters(16);

  final String from; // left out where it is empty
  final List<(String, double)> legs;
  final double longest;
  const JourneyLine(this.from, this.legs, {super.key, this.longest = 0});

  static String ms(double v) => v > 0 ? '${max(1, v.round())}' : '…';

  @override
  Widget build(BuildContext context) => LayoutBuilder(builder: (context, box) {
        final least = min(_least, (box.maxWidth - 16) / legs.length);
        // Room at the end for the last one's name.
        final room = max(0.0, box.maxWidth - 60 - legs.length * least);
        final most = max(longest, legs.fold(0.0, (n, l) => n + l.$2));
        final at = [8.0];
        for (final (_, far) in legs) {
          at.add(at.last + least + (most > 0 ? room * far / most : 0));
        }
        final line = context.lineColor;
        // A name has what is nearer to its stop than to another that has one.
        double end(int i) => i < 0 || i == 0 && from.isEmpty
            ? 0
            : i == legs.length
                ? box.maxWidth
                : (at[i] + at[i + 1]) / 2;
        Widget name(String text, int i) => Positioned(
            left: end(i - 1),
            width: end(i) - end(i - 1),
            top: 24,
            bottom: 0,
            child: CustomSingleChildLayout(
                delegate: _Under(at[i] - end(i - 1)),
                child: Text(text,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        fontSize: 12,
                        height: 1.2,
                        fontWeight: i == legs.length ? heavy : FontWeight.w500,
                        color: context.ink))));
        return SizedBox(
          height: height(context),
          child: Stack(clipBehavior: Clip.none, children: [
            Positioned.fill(
                child: CustomPaint(
                    painter: _StopsPainter(at, line, context.board))),
            if (from.isNotEmpty) name(from, 0),
            for (final (i, (to, far)) in legs.indexed) ...[
              Positioned(
                  left: at[i] + 8,
                  width: at[i + 1] - at[i] - 16,
                  top: 0,
                  child: Text(ms(far),
                      textAlign: TextAlign.center,
                      style: TextStyle(
                          fontSize: 10,
                          height: 1.1,
                          fontFeatures: const [FontFeature.tabularFigures()],
                          color: context.inkSoft))),
              name(to, i + 1),
            ],
          ]),
        );
      });
}

/// A name in the middle under its stop, as far as its room lets it.
class _Under extends SingleChildLayoutDelegate {
  final double stop;
  _Under(this.stop);

  @override
  BoxConstraints getConstraintsForChild(BoxConstraints room) => room.loosen();

  @override
  Offset getPositionForChild(Size room, Size name) => Offset(
      (stop - name.width / 2).clamp(0, max(0, room.width - name.width)), 0);

  @override
  bool shouldRelayout(_Under old) => old.stop != stop;
}

class _StopsPainter extends CustomPainter {
  final List<double> at;
  final Color line, board;
  _StopsPainter(this.at, this.line, this.board);

  @override
  void paint(Canvas canvas, Size size) {
    const y = 16.0;
    canvas.drawLine(
        Offset(at.first, y),
        Offset(at.last, y),
        Paint()
          ..color = line
          ..strokeWidth = 5
          ..strokeCap = StrokeCap.round);
    for (final x in at) {
      canvas.drawCircle(Offset(x, y), 6, Paint()..color = line);
      canvas.drawCircle(Offset(x, y), 3.2, Paint()..color = board);
    }
  }

  @override
  bool shouldRepaint(_StopsPainter old) =>
      old.at.toString() != at.toString() ||
      old.line != line ||
      old.board != board;
}

/// Asks where a machine is to go out, and by way of which other: pops with the
/// exit chosen, as the core writes it ('' for [itself]), or with null.
class JourneyDialog extends StatefulWidget {
  final String title;

  /// The machine it is about; null for the one asked.
  final String? from;

  /// The exits there are, and the one it goes out at now.
  final Exits exits;
  final String now;

  /// It may go out where it stands, which is ''.
  final bool itself;

  /// The network, as it was last heard of if it was, and as it is.
  final Machines? net;
  final Future<Machines> Function() machines;

  /// How far an exit of the configuration is by its link, in ms, where that is
  /// known.
  final int? Function(String exit)? far;

  /// Over when that is known as it is now.
  final Future<void>? checked;
  const JourneyDialog(
      {super.key,
      required this.title,
      this.from,
      required this.exits,
      required this.now,
      this.itself = false,
      this.net,
      required this.machines,
      this.far,
      this.checked});

  @override
  State<JourneyDialog> createState() => _JourneyDialogState();
}

class _JourneyDialogState extends State<JourneyDialog> {
  late Machines? _net = widget.net;
  String? _error;
  late String _to = widget.exits.plain(widget.now);

  @override
  void initState() {
    super.initState();
    widget.machines().then((n) {
      if (mounted) setState(() => _net = n);
    }, onError: (Object e) {
      if (mounted) setState(() => _error = '$e');
    });
    widget.checked?.then((_) {
      if (mounted) setState(() {});
    });
  }

  Machine? get _from =>
      widget.from == null ? _net?.here : _net?.named(widget.from!);

  /// The ways there are to an exit, each with what the core calls it: as its
  /// link says, and to a machine those of the network.
  List<(String, Journey)> _waysTo(String exit) {
    final name = widget.exits.machine(exit), net = _net, from = _from;
    final to = name == null ? null : net?.named(name);
    final called = insideExit(exit)?.$1 ?? exitParts(exit).$1;
    return [
      if (insideExit(exit) == null || to == null || from == null)
        (
          exit,
          Journey(
              '',
              [
                if (exit.isNotEmpty)
                  (called, widget.far?.call(exit)?.toDouble() ?? 0)
              ],
              0)
        ),
      if (to != null && from != null)
        for (final j in net!.journeys(from, to))
          (
            exitInside(name!, j.by),
            Journey(
                j.by,
                [...j.legs.take(j.legs.length - 1), (called, j.legs.last.$2)],
                j.loss)
          ),
    ];
  }

  /// How far an exit is by the best of them that need not be chosen.
  double _far(String exit) => [
        for (final (_, j) in _waysTo(exit))
          if (j.by.isEmpty && j.ms > 0) j.ms
      ].fold(0, (least, ms) => least == 0 ? ms : min(least, ms));

  @override
  Widget build(BuildContext context) {
    return AlertDialog(
      title: Text(widget.title),
      content: SizedBox(
        width: 620,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                Wrap(spacing: 8, runSpacing: 8, children: [
                  if (widget.itself) _place(''),
                  for (final e in widget.exits.all) _place(e),
                ]),
                const SizedBox(height: 14),
                AnimatedSize(
                    duration: const Duration(milliseconds: 180),
                    alignment: Alignment.topCenter,
                    curve: Curves.easeOut,
                    child: _ways()),
                if (_error != null)
                  Padding(
                      padding: const EdgeInsets.only(top: 10),
                      child: Text(_error!,
                          style:
                              TextStyle(fontSize: 12, color: context.stopped))),
              ]),
        ),
      ),
      actions: [
        TextButton(
            onPressed: () => Navigator.pop(context), child: Text(tr('Cancel'))),
      ],
    );
  }

  /// A place to go out, as a button of a ticket machine.
  Widget _place(String exit) {
    final on = exit == _to, line = context.lineColor;
    final ink = on ? Theme.of(context).colorScheme.onPrimary : context.ink;
    final far = exit.isEmpty ? 0.0 : _far(exit);
    return Material(
      color: on ? line : context.board,
      shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(3),
          side: BorderSide(color: on ? line : context.rule)),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        key: ValueKey('to:$exit'),
        onTap: () => setState(() => _to = exit),
        child: Container(
          constraints: const BoxConstraints(minWidth: 104),
          padding: const EdgeInsets.fromLTRB(12, 7, 12, 7),
          child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                exit.isEmpty
                    ? Text(tr('Direct'),
                        style: TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w700,
                            color: ink))
                    : ExitName(exit,
                        style: TextStyle(
                            fontSize: 14,
                            fontWeight: FontWeight.w700,
                            color: ink)),
                Text(
                    exit.isEmpty
                        ? tr('over its own connection')
                        : far > 0
                            ? '${JourneyLine.ms(far)} ms'
                            : '–',
                    style: TextStyle(
                        fontSize: 11,
                        height: 1.3,
                        color: ink.withValues(alpha: 0.75))),
              ]),
        ),
      ),
    );
  }

  Widget _ways() {
    if (widget.exits.machine(_to) != null && _net == null && _error == null) {
      return const SizedBox(
          height: 60,
          child: Center(
              child: SizedBox(
                  width: 20,
                  height: 20,
                  child: CircularProgressIndicator(strokeWidth: 2.5))));
    }
    final ways = _waysTo(_to);
    final longest = ways.fold(0.0, (n, w) => max(n, w.$2.ms));
    // The quickest is said to be that where it is better than the first, which
    // need not be chosen, by 5 ms and a tenth: less a path does all the time.
    final first = ways.first.$2.ms;
    final best =
        ways.map((w) => w.$2.ms).where((ms) => ms > 0).fold(first, min);
    final least =
        first - best >= max(5, first / 10) ? best : double.negativeInfinity;
    return Container(
      decoration: BoxDecoration(border: Border.all(color: context.lineColor)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        for (final (i, (exit, w)) in ways.indexed)
          _way(exit, w, i, _from?.name ?? tr('This machine'), longest,
              w.ms == least),
      ]),
    );
  }

  Widget _way(
      String exit, Journey w, int i, String from, double longest, bool least) {
    final now = exit == widget.now;
    final plates = Wrap(
        alignment: WrapAlignment.end,
        spacing: 4,
        runSpacing: 4,
        children: [
          if (now)
            Plate(tr('In use'),
                color: context.lineColor,
                on: Theme.of(context).colorScheme.onPrimary),
          if (least) Plate(tr('Fastest'), color: context.lineColor),
          if (w.by.isEmpty && widget.exits.machine(exit) != null)
            Plate(Exits.how(exit), color: context.inkSoft),
          if (w.loss >= 0.005)
            Plate(tr('{pct} % lost', {'pct': (w.loss * 100).round()}),
                color: context.late),
        ]);
    return Material(
      color: i.isEven
          ? context.lineColor.withValues(alpha: context.isNight ? 0.13 : 0.07)
          : context.board,
      child: InkWell(
        key: ValueKey('way:$exit'),
        onTap: () => Navigator.pop(context, exit),
        child: Padding(
          padding: const EdgeInsets.fromLTRB(14, 9, 12, 9),
          child: Row(children: [
            SizedBox(
              width: context.letters(74),
              child: Text.rich(
                  TextSpan(children: [
                    TextSpan(
                        text: w.ms > 0 ? JourneyLine.ms(w.ms) : '–',
                        style: TextStyle(fontSize: 24, fontWeight: heavy)),
                    const TextSpan(text: ' ms', style: TextStyle(fontSize: 11)),
                  ]),
                  style: TextStyle(
                      height: 1.1,
                      color: context.ink,
                      fontFeatures: const [FontFeature.tabularFigures()])),
            ),
            Expanded(
                child: _to.isEmpty
                    ? Text(tr('over its own connection'),
                        style: TextStyle(fontSize: 13, color: context.inkSoft))
                    // In a narrow window the plates are under the line, and where
                    // it begins is said by the title.
                    : context.narrow
                        ? Column(
                            crossAxisAlignment: CrossAxisAlignment.end,
                            children: [
                                JourneyLine('', w.legs, longest: longest),
                                plates
                              ])
                        : JourneyLine(from, w.legs, longest: longest)),
            if (!context.narrow || _to.isEmpty)
              SizedBox(width: context.letters(104), child: plates),
          ]),
        ),
      ),
    );
  }
}
