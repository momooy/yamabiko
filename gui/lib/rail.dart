// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The boards the panel is made of: a station sign for the exit in use, a row of
// service marks for all of them, a board of tracks for a session with several
// paths, and a line map for a chain of relays.

import 'dart:math' as math;

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'machines.dart';
import 'theme.dart';

/// How something is running. The marks are the ones a railway's notice board
/// uses: a ring for normal service, a triangle for delays, a cross for none.
enum Service { normal, delayed, suspended, unknown }

/// ServiceMark draws the mark for a [Service].
class ServiceMark extends StatelessWidget {
  final Service service;
  final double size;
  const ServiceMark(this.service, {super.key, this.size = 26});

  @override
  Widget build(BuildContext context) {
    final color = switch (service) {
      Service.normal => context.running,
      Service.delayed => context.late,
      Service.suspended => context.stopped,
      Service.unknown => context.inkFaint,
    };
    return CustomPaint(
        size: Size.square(size), painter: _MarkPainter(service, color));
  }
}

class _MarkPainter extends CustomPainter {
  final Service service;
  final Color color;
  _MarkPainter(this.service, this.color);

  @override
  void paint(Canvas canvas, Size size) {
    final w = size.shortestSide;
    final stroke = Paint()
      ..color = color
      ..style = PaintingStyle.stroke
      ..strokeWidth = w * 0.14
      ..strokeCap = StrokeCap.round
      ..strokeJoin = StrokeJoin.round;
    final c = size.center(Offset.zero);
    final r = w * 0.38;
    switch (service) {
      case Service.normal:
        canvas.drawCircle(c, r, stroke);
      case Service.delayed:
        final top = Offset(c.dx, c.dy - r);
        final left = Offset(c.dx - r * 1.05, c.dy + r * 0.82);
        final right = Offset(c.dx + r * 1.05, c.dy + r * 0.82);
        canvas.drawPath(
            Path()
              ..moveTo(top.dx, top.dy)
              ..lineTo(right.dx, right.dy)
              ..lineTo(left.dx, left.dy)
              ..close(),
            stroke);
      case Service.suspended:
        canvas.drawLine(c + Offset(-r, -r), c + Offset(r, r), stroke);
        canvas.drawLine(c + Offset(r, -r), c + Offset(-r, r), stroke);
      case Service.unknown:
        canvas.drawLine(
            c + Offset(-r * 0.7, 0), c + Offset(r * 0.7, 0), stroke);
    }
  }

  @override
  bool shouldRepaint(_MarkPainter old) =>
      old.service != service || old.color != color;
}

/// A heading with the line colour as a bar on its left.
class BarHeading extends StatelessWidget {
  final String text;
  final Widget? trailing;
  const BarHeading(this.text, {super.key, this.trailing});

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(top: 22, bottom: 10),
        child: Row(children: [
          Container(
              width: 4,
              height: 18,
              decoration: BoxDecoration(
                  color: context.lineColor,
                  borderRadius: BorderRadius.circular(2))),
          const SizedBox(width: 9),
          Expanded(
              child: Text(text,
                  style: TextStyle(
                      fontSize: 15,
                      fontWeight: FontWeight.w700,
                      color: context.ink))),
          if (trailing != null) trailing!,
        ]),
      );
}

/// The heading of a page with something to find in it: the field is beside the
/// words, or under them where the window is narrow.
class FindHeading extends StatelessWidget {
  final String text, hint;
  final Widget said;
  final Key field;
  final TextEditingController find;
  final FocusNode focus;
  final VoidCallback changed;
  final List<Widget> more;
  const FindHeading(this.text,
      {super.key,
      required this.said,
      required this.field,
      required this.find,
      required this.focus,
      required this.hint,
      required this.changed,
      this.more = const []});

  @override
  Widget build(BuildContext context) {
    final field = SizedBox(
      height: 34,
      child: Field(
        key: this.field,
        controller: find,
        focusNode: focus,
        onChanged: (_) => changed(),
        style: const TextStyle(fontSize: 13),
        decoration: InputDecoration(
            isDense: true,
            prefixIcon: const Icon(Icons.search, size: 16),
            prefixIconConstraints:
                const BoxConstraints(minWidth: 32, minHeight: 0),
            hintText: hint,
            contentPadding:
                const EdgeInsets.symmetric(horizontal: 8, vertical: 8)),
      ),
    );
    if (!context.narrow) {
      return BarHeading(text,
          trailing: Row(mainAxisSize: MainAxisSize.min, children: [
            said,
            const SizedBox(width: 14),
            SizedBox(width: 220, child: field),
            ...more,
          ]));
    }
    return Column(children: [
      BarHeading(text, trailing: said),
      Row(children: [Expanded(child: field), ...more]),
      const SizedBox(height: 10),
    ]);
  }
}

/// The tinted, round-cornered ground a group of boards sits on.
class Ground extends StatelessWidget {
  final Widget child;
  final EdgeInsetsGeometry padding;
  const Ground(
      {super.key,
      required this.child,
      this.padding = const EdgeInsets.all(18)});

  @override
  Widget build(BuildContext context) => Container(
        padding: padding,
        decoration: BoxDecoration(
            color: context.ground, borderRadius: BorderRadius.circular(22)),
        child: child,
      );
}

/// Splits an exit as the core lists it -- "name=host:port" or a bare
/// "host:port" -- into what to show large and what to show small under it.
(String name, String address) exitParts(String exit) {
  final at = exit.indexOf('=');
  if (at <= 0) return (exit, '');
  return (exit.substring(0, at), exit.substring(at + 1));
}

/// An exit's name, as it is shown: a machine's with what its name ends in small.
class ExitName extends StatelessWidget {
  final String exit;
  final TextStyle style;
  const ExitName(this.exit, {super.key, required this.style});

  @override
  Widget build(BuildContext context) {
    final inside = insideExit(exit);
    return Text.rich(
        TextSpan(text: inside?.$1 ?? exitParts(exit).$1, children: [
          if (inside != null)
            TextSpan(
                text: insideSuffix,
                style: TextStyle(
                    fontSize: (style.fontSize ?? 14) * 0.72,
                    fontWeight: FontWeight.w400,
                    color:
                        (style.color ?? context.ink).withValues(alpha: 0.62))),
        ]),
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: style);
  }
}

/// How the exit in use is reached, and the way to have it otherwise.
class _RouteButton extends StatelessWidget {
  final String says;
  final VoidCallback onTap;
  const _RouteButton(this.says, this.onTap);

  @override
  Widget build(BuildContext context) => InkWell(
        key: const ValueKey('route'),
        borderRadius: BorderRadius.circular(3),
        onTap: onTap,
        child: Container(
          padding: const EdgeInsets.fromLTRB(7, 2, 3, 2),
          decoration: BoxDecoration(
              border: Border.all(color: context.lineColor),
              borderRadius: BorderRadius.circular(3)),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            Text(says,
                style: TextStyle(
                    fontSize: 12,
                    fontWeight: FontWeight.w700,
                    color: context.lineColor)),
            Icon(Icons.arrow_drop_down, size: 17, color: context.lineColor),
          ]),
        ),
      );
}

/// StationSign is the exit in use, drawn as a platform's station sign: its name
/// large, the line's band across the board, and the stations either side of it
/// -- the exits before and after it in the list, each a tap away.
class StationSign extends StatelessWidget {
  final Exits exits;
  final String active;
  final String? pending; // the exit being switched to, if any
  final void Function(String exit)? onSwitch;

  /// The active exit's address, when the core lists exits by name alone.
  final String? address;

  /// The session has moved to its post-quantum keys.
  final bool secured;

  /// Exits moved from whose connections are still finishing there, with how
  /// many each still carries.
  final Map<String, int> finishing;

  /// Asks for another way to it.
  final VoidCallback? onRoute;
  const StationSign(
      {super.key,
      required this.exits,
      required this.active,
      this.onRoute,
      this.pending,
      this.onSwitch,
      this.address,
      this.secured = false,
      this.finishing = const {}});

  @override
  Widget build(BuildContext context) {
    final one = exits.plain(active), all = exits.all;
    final at = all.indexOf(one);
    final inside = insideExit(one);
    final (name, own) = active.isEmpty
        ? (tr('Direct'), tr('over its own connection'))
        : inside != null
            ? (inside.$1, '')
            : exitParts(one);
    final address = own.isNotEmpty
        ? own
        : (this.address != null && this.address != name ? this.address! : '');
    // With two exits the other one is simply the next station; with more, the
    // list is a loop line.
    String? prev, next;
    if (at >= 0 && all.length == 2) {
      next = all[1 - at];
    } else if (at >= 0 && all.length > 2) {
      prev = all[(at - 1 + all.length) % all.length];
      next = all[(at + 1) % all.length];
    }
    final line = context.lineColor;
    return Container(
      decoration: BoxDecoration(
        color: context.board,
        borderRadius: BorderRadius.circular(14),
        border: Border.all(color: context.rule),
        boxShadow: [
          BoxShadow(
              color:
                  Colors.black.withValues(alpha: context.isNight ? 0.30 : 0.06),
              blurRadius: 14,
              offset: const Offset(0, 4)),
        ],
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(mainAxisSize: MainAxisSize.min, children: [
        Padding(
          padding: const EdgeInsets.fromLTRB(24, 20, 24, 14),
          child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
            _Numbering(code: 'YB', number: at < 0 ? 0 : at + 1),
            const SizedBox(width: 8),
            Expanded(
              child: Column(children: [
                // A new station turns over like a departure board: the old
                // name goes up and out, the new one comes up from below.
                ClipRect(
                  child: AnimatedSwitcher(
                    duration: const Duration(milliseconds: 420),
                    switchInCurve: Curves.easeOutCubic,
                    switchOutCurve: Curves.easeInCubic,
                    transitionBuilder: (child, anim) {
                      final incoming = child.key == ValueKey('station:$name');
                      final slide = Tween<Offset>(
                              begin: incoming
                                  ? const Offset(0, 0.6)
                                  : const Offset(0, -0.6),
                              end: Offset.zero)
                          .animate(anim);
                      return FadeTransition(
                          opacity: anim,
                          child:
                              SlideTransition(position: slide, child: child));
                    },
                    // A long name is set smaller, down to 22, and from there on
                    // in two lines.
                    child: LayoutBuilder(
                      key: ValueKey('station:$name'),
                      builder: (context, box) => FittedBox(
                        fit: BoxFit.scaleDown,
                        child: ConstrainedBox(
                          constraints: BoxConstraints(
                              maxWidth:
                                  box.maxWidth * context.letters(38) / 22),
                          child: Text.rich(
                              TextSpan(text: name, children: [
                                if (inside != null)
                                  TextSpan(
                                      text: insideSuffix,
                                      style: TextStyle(
                                          fontSize: 19,
                                          letterSpacing: 0.4,
                                          fontWeight: FontWeight.w500,
                                          color: context.inkFaint)),
                              ]),
                              key: const ValueKey('station-name'),
                              maxLines: 2,
                              overflow: TextOverflow.ellipsis,
                              textAlign: TextAlign.center,
                              style: TextStyle(
                                  fontSize: 38,
                                  height: 1.1,
                                  fontWeight: heavy,
                                  letterSpacing: 1.5,
                                  color: context.ink)),
                        ),
                      ),
                    ),
                  ),
                ),
                AnimatedSize(
                  duration: const Duration(milliseconds: 250),
                  curve: Curves.easeOut,
                  child: pending != null
                      ? Padding(
                          padding: const EdgeInsets.only(top: 4),
                          child: Text(
                              tr('Changing to {name} …',
                                  {'name': exits.words(pending!)}),
                              key: const ValueKey('changing'),
                              style: TextStyle(
                                  fontSize: 13,
                                  letterSpacing: 0.6,
                                  fontWeight: FontWeight.w600,
                                  color: line)),
                        )
                      : address.isNotEmpty || onRoute != null
                          ? Padding(
                              padding: const EdgeInsets.only(top: 4),
                              child: Wrap(
                                  alignment: WrapAlignment.center,
                                  crossAxisAlignment: WrapCrossAlignment.center,
                                  spacing: 10,
                                  children: [
                                    if (address.isNotEmpty)
                                      Text(address,
                                          style: TextStyle(
                                              fontSize: 13,
                                              letterSpacing: 0.6,
                                              color: context.inkSoft)),
                                    if (onRoute != null)
                                      _RouteButton(
                                          active.isEmpty
                                              ? tr('Choose an exit')
                                              : Exits.how(active),
                                          onRoute!),
                                  ]),
                            )
                          : const SizedBox(width: double.infinity),
                ),
                AnimatedSize(
                  duration: const Duration(milliseconds: 300),
                  curve: Curves.easeOut,
                  child: finishing.isEmpty
                      ? const SizedBox(width: double.infinity)
                      : Padding(
                          padding: const EdgeInsets.only(top: 8),
                          child: Wrap(
                              spacing: 6,
                              runSpacing: 6,
                              alignment: WrapAlignment.center,
                              children: [
                                for (final f in finishing.entries)
                                  _FinishingChip(
                                      key: ValueKey('finishing:${f.key}'),
                                      exit: exits.words(f.key),
                                      connections: f.value),
                              ]),
                        ),
                ),
              ]),
            ),
            const SizedBox(width: 8),
            // As wide as the numbering on the left, so the name stays centred.
            SizedBox(
              width: 54,
              height: 54,
              child: secured
                  ? Tooltip(
                      message: tr(
                          'This session is under its post-quantum keys (ML-KEM-768)'),
                      child: Icon(Icons.verified_user_outlined,
                          key: const ValueKey('secured'),
                          size: 26,
                          color: line),
                    )
                  : null,
            ),
          ]),
        ),
        // The line's band, with the square that marks "you are here"; while
        // a move is under way, a train runs along it toward the next station.
        SizedBox(
          height: 26,
          width: double.infinity,
          child: Stack(alignment: Alignment.center, children: [
            Positioned.fill(child: ColoredBox(color: line)),
            if (pending != null)
              Positioned.fill(
                  child: _RunningTrain(
                      toTheRight: !(prev != null && prev == pending))),
            Container(
                width: 26,
                height: 26,
                color: context.board,
                alignment: Alignment.center,
                child: Container(width: 14, height: 14, color: line)),
          ]),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 6),
          child: Row(children: [
            Expanded(
                child: Align(
                    alignment: Alignment.centerLeft,
                    child: _Neighbour(
                        exit: prev,
                        toTheRight: false,
                        busy: prev != null && prev == pending,
                        onSwitch: onSwitch))),
            Expanded(
                child: Align(
                    alignment: Alignment.centerRight,
                    child: _Neighbour(
                        exit: next,
                        toTheRight: true,
                        busy: next != null && next == pending,
                        onSwitch: onSwitch))),
          ]),
        ),
      ]),
    );
  }
}

/// A light that runs along the line's band, again and again, while a move is
/// under way.
class _RunningTrain extends StatefulWidget {
  final bool toTheRight;
  const _RunningTrain({required this.toTheRight});

  @override
  State<_RunningTrain> createState() => _RunningTrainState();
}

class _RunningTrainState extends State<_RunningTrain>
    with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(
      vsync: this, duration: const Duration(milliseconds: 1100))
    ..repeat();

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          final t = Curves.easeInOut.transform(_c.value);
          final x = widget.toTheRight ? t : 1 - t;
          return Align(
            alignment: Alignment(x * 2 - 1, 0),
            child: Container(
              width: 56,
              height: 10,
              decoration: BoxDecoration(
                color: context.board.withValues(alpha: 0.85),
                borderRadius: BorderRadius.circular(5),
              ),
            ),
          );
        },
      );
}

/// A station moved from, with its connections still finishing there.
class _FinishingChip extends StatelessWidget {
  final String exit;
  final int connections;
  const _FinishingChip(
      {super.key, required this.exit, required this.connections});

  @override
  Widget build(BuildContext context) => Tooltip(
        message: tr(
            'Connections begun on {name} finish there; new ones go here.',
            {'name': exit}),
        child: Container(
          padding: const EdgeInsets.symmetric(horizontal: 10, vertical: 4),
          decoration: BoxDecoration(
            border: Border.all(color: context.rule),
            borderRadius: BorderRadius.circular(999),
          ),
          child: Text(
              connections == 1
                  ? tr('{name} · 1 connection finishing', {'name': exit})
                  : tr('{name} · {n} connections finishing',
                      {'name': exit, 'n': connections}),
              style: TextStyle(fontSize: 11.5, color: context.inkSoft)),
        ),
      );
}

/// The square a station's number goes in: the line's letters over the number.
class _Numbering extends StatelessWidget {
  final String code;
  final int number;
  const _Numbering({required this.code, required this.number});

  @override
  Widget build(BuildContext context) => Container(
        width: 54,
        height: 54,
        decoration: BoxDecoration(
            border: Border.all(color: context.lineColor, width: 4),
            borderRadius: BorderRadius.circular(9),
            color: context.board),
        child: Column(mainAxisAlignment: MainAxisAlignment.center, children: [
          Text(code,
              style: TextStyle(
                  fontSize: 12,
                  height: 1.0,
                  fontWeight: heavy,
                  color: context.ink)),
          Text(number == 0 ? '--' : number.toString().padLeft(2, '0'),
              style: TextStyle(
                  fontSize: 19,
                  height: 1.1,
                  fontWeight: heavy,
                  color: context.ink)),
        ]),
      );
}

class _Neighbour extends StatelessWidget {
  final String? exit;
  final bool toTheRight;
  final bool busy;
  final void Function(String exit)? onSwitch;
  const _Neighbour(
      {required this.exit,
      required this.toTheRight,
      required this.busy,
      this.onSwitch});

  @override
  Widget build(BuildContext context) {
    if (exit == null) return const SizedBox(height: 36);
    final name = const Exits().words(exit!);
    final arrow = busy
        ? const SizedBox(
            width: 14,
            height: 14,
            child: CircularProgressIndicator(strokeWidth: 2))
        : Icon(toTheRight ? Icons.arrow_forward : Icons.arrow_back,
            size: 18, color: context.lineColor);
    final label = Flexible(
        child: Text(name,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
                fontSize: 15,
                fontWeight: FontWeight.w600,
                color: context.ink)));
    return TextButton(
      onPressed: onSwitch == null || busy ? null : () => onSwitch!(exit!),
      child: Row(mainAxisSize: MainAxisSize.min, children: [
        if (!toTheRight) ...[arrow, const SizedBox(width: 8)],
        label,
        if (toTheRight) ...[const SizedBox(width: 8), arrow],
      ]),
    );
  }
}

/// One exit on the service board: its name, its mark, and a line of detail.
class ServiceTile extends StatelessWidget {
  final String name;
  final Service service;
  final String detail;
  final bool inUse;
  final bool busy;
  final VoidCallback? onTap;
  const ServiceTile(
      {super.key,
      required this.name,
      required this.service,
      required this.detail,
      this.inUse = false,
      this.busy = false,
      this.onTap});

  @override
  Widget build(BuildContext context) {
    final line = context.lineColor;
    return Material(
      color: context.board,
      shape: RoundedRectangleBorder(
          borderRadius: BorderRadius.circular(12),
          side: BorderSide(
              color: inUse ? line : context.rule, width: inUse ? 2 : 1)),
      clipBehavior: Clip.antiAlias,
      child: InkWell(
        onTap: onTap,
        child: SizedBox(
          width: 132,
          child: Padding(
            padding: const EdgeInsets.fromLTRB(10, 10, 10, 9),
            child: Column(mainAxisSize: MainAxisSize.min, children: [
              ExitName(name,
                  style: TextStyle(
                      fontSize: 14,
                      fontWeight: FontWeight.w700,
                      color: context.ink)),
              const SizedBox(height: 7),
              busy
                  ? const SizedBox(
                      width: 26,
                      height: 26,
                      child: Padding(
                          padding: EdgeInsets.all(3),
                          child: CircularProgressIndicator(strokeWidth: 2.5)))
                  : ServiceMark(service),
              const SizedBox(height: 6),
              Text(detail,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(fontSize: 11, color: context.inkSoft)),
            ]),
          ),
        ),
      ),
    );
  }
}

/// One figure of the line's condition.
class Figure extends StatelessWidget {
  final String label;
  final String value;
  final String unit;
  final String? note;
  final double width;
  const Figure(
      {super.key,
      required this.label,
      required this.value,
      required this.unit,
      this.note,
      this.width = 178});

  @override
  Widget build(BuildContext context) => Container(
        width: width,
        // At least this tall, and taller if a value has to wrap.
        constraints: const BoxConstraints(minHeight: 106),
        padding: const EdgeInsets.fromLTRB(16, 13, 16, 10),
        decoration: BoxDecoration(
            color: context.board,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: context.rule)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Text(label, style: TextStyle(fontSize: 12, color: context.inkSoft)),
          const SizedBox(height: 6),
          // One run of text, so that a long value wraps instead of pushing its
          // unit off the board.
          Text.rich(TextSpan(children: [
            TextSpan(
                text: value,
                style: TextStyle(
                    fontSize: 25,
                    fontWeight: FontWeight.w700,
                    color: context.ink,
                    fontFeatures: const [FontFeature.tabularFigures()])),
            if (unit.isNotEmpty)
              TextSpan(
                  text: ' $unit',
                  style: TextStyle(fontSize: 12, color: context.inkSoft)),
          ])),
          if (note != null) ...[
            const SizedBox(height: 3),
            Text(note!,
                style: TextStyle(fontSize: 11, color: context.inkFaint)),
          ],
        ]),
      );
}

/// FigureRow lays figures out in as many equal columns as fit, so that a row is
/// filled to both edges at any window width.
class FigureRow extends StatelessWidget {
  final List<Figure Function(double width)> figures;
  const FigureRow(this.figures, {super.key});

  static const double gap = 12, narrowest = 164;

  @override
  Widget build(BuildContext context) => LayoutBuilder(builder: (context, box) {
        // As many columns as fit, then as few as fill the same number of rows:
        // eight figures where six fit make two rows of four, not six and two.
        final fit = ((box.maxWidth + gap) / (narrowest + gap))
            .floor()
            .clamp(1, figures.length);
        final rows = (figures.length / fit).ceil();
        final columns = (figures.length / rows).ceil();
        final width = (box.maxWidth - gap * (columns - 1)) / columns;
        return Wrap(spacing: gap, runSpacing: gap, children: [
          for (final f in figures) f(width.floorToDouble()),
        ]);
      });
}

/// One path of a session that has several, as the core reports it.
class Track {
  final int id;
  final bool active;
  final bool dead;
  final double? loss, lossIn; // out and in, 0..1; null until measured
  final int rttMs;
  final int sent;
  final int received;
  const Track(
      {required this.id,
      required this.active,
      required this.dead,
      required this.loss,
      this.lossIn,
      required this.rttMs,
      required this.sent,
      required this.received});

  factory Track.fromJson(Map<String, dynamic> j) => Track(
        id: (j['id'] as num?)?.toInt() ?? 0,
        active: j['active'] == true || j['active_in'] == true,
        dead: j['dead'] == true,
        loss: (j['loss'] as num?)?.toDouble(),
        lossIn: (j['loss_in'] as num?)?.toDouble(),
        rttMs: (j['rtt_ms'] as num?)?.toInt() ?? 0,
        sent: (j['sent'] as num?)?.toInt() ?? 0,
        received: (j['received'] as num?)?.toInt() ?? 0,
      );

  Service get service =>
      dead ? Service.suspended : (measured ? Service.normal : Service.unknown);

  bool get measured => loss != null || lossIn != null;

  /// What it loses each way, or as a whole from a core that says no more.
  String get lost {
    String pct(double? v) => v == null ? '–' : (v * 100).toStringAsFixed(1);
    return lossIn == null
        ? tr('{pct} % lost', {'pct': pct(loss)})
        : tr('lost ↑{up} ↓{down} %', {'up': pct(loss), 'down': pct(lossIn)});
  }

  String get state => dead
      ? tr('Out of service')
      : (active
          ? tr('In service')
          : (measured ? tr('Standby') : tr('Being measured')));
}

/// One exit or node a client runs for, as the core reports it: the one in
/// use, a lane's, or both, with its session's paths.
class ServerRun {
  final String name;
  final bool inUse;
  final List<String> lanes;
  final int rttMs;
  final int? connections; // null: the core does not say
  final int? score; // of its line, out of 100; null: nothing measured yet
  final List<Track> tracks;
  const ServerRun(
      {required this.name,
      this.inUse = false,
      this.lanes = const [],
      this.rttMs = 0,
      this.connections,
      this.score,
      this.tracks = const []});

  factory ServerRun.fromJson(Map<String, dynamic> j) => ServerRun(
        name: exitParts((j['name'] as String?) ?? '').$1,
        inUse: j['in_use'] == true,
        lanes: ((j['lanes'] as List?) ?? const [])
            .map((e) => e.toString())
            .toList(),
        rttMs: (j['rtt_ms'] as num?)?.toInt() ?? 0,
        connections: (j['connections'] as num?)?.toInt(),
        score: (j['score'] as num?)?.toInt(),
        tracks: ((j['paths'] as List?) ?? const [])
            .map((e) => Track.fromJson((e as Map).cast<String, dynamic>()))
            .toList(),
      );

  /// Where a track's history is kept: by the server's name and its number.
  String keyOf(Track t) => '$name#${t.id}';
}

/// TrackBoard is the servers that run, drawn as a station's departure
/// timetable: each server a table under a band in the line's colour, as each
/// direction has on the poster, and each of its tracks a row, its number in
/// the column the poster gives the hours and its round trip in the large
/// figures it gives the minutes. Tables sit side by side as many as fit.
class TrackBoard extends StatelessWidget {
  final List<ServerRun> servers;
  final Exits exits;

  /// What each track carried at each poll of the last while, in datagrams a
  /// second both ways, oldest first, by [ServerRun.keyOf].
  final Map<String, List<double>> carried;
  const TrackBoard(this.servers,
      {super.key, this.exits = const Exits(), this.carried = const {}});

  static const double gap = 14, narrowest = 300;

  /// The most any track carried at a poll: the top of every track's strip, so
  /// that one track's can be read against another's, on any server.
  double get scale {
    var top = 0.0;
    for (final samples in carried.values) {
      for (final v in samples) {
        if (v > top) top = v;
      }
    }
    return top;
  }

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.all(gap),
        decoration: BoxDecoration(
            color: context.board,
            borderRadius: BorderRadius.circular(12),
            border: Border.all(color: context.rule)),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          LayoutBuilder(builder: (context, box) {
            // As many columns as fit, then as few as fill the same rows.
            final fit = ((box.maxWidth + gap) / (narrowest + gap))
                .floor()
                .clamp(1, servers.length);
            final rows = (servers.length / fit).ceil();
            final columns = (servers.length / rows).ceil();
            final width = ((box.maxWidth - gap * (columns - 1)) / columns)
                .floorToDouble();
            // The tables of a row run as many rows as its longest, as the
            // poster's do: a server with fewer tracks has empty rows.
            final rowsOf = <ServerRun, int>{};
            for (var i = 0; i < servers.length; i += columns) {
              final chunk = servers.skip(i).take(columns);
              final most = chunk.map((s) => s.tracks.length).fold(0, math.max);
              for (final s in chunk) {
                rowsOf[s] = most;
              }
            }
            return Wrap(spacing: gap, runSpacing: gap, children: [
              for (final s in servers)
                SizedBox(
                    width: width,
                    child: _Timetable(s, exits,
                        rows: rowsOf[s]!, carried: carried, scale: scale)),
            ]);
          }),
          // The poster's remarks: how a server with several tracks uses them.
          if (servers.any((s) => s.tracks.length > 1))
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child:
                  Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
                Plate(tr('Remarks'), color: context.inkSoft),
                const SizedBox(width: 8),
                Expanded(
                    child: Text(
                        tr('Traffic takes every track that adds speed.'),
                        style: TextStyle(
                            fontSize: 11.5,
                            height: 1.4,
                            color: context.inkSoft))),
              ]),
            ),
        ]),
      );
}

/// A small square-cornered plate, as the ones that name a kind of train:
/// filled with [color] where [on] is what is written on it, else outlined.
class Plate extends StatelessWidget {
  final String text;
  final Color color;
  final Color? on;
  const Plate(this.text, {super.key, required this.color, this.on});

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.symmetric(horizontal: 5, vertical: 1),
        decoration: BoxDecoration(
            color: on == null ? null : color,
            border: Border.all(color: color),
            borderRadius: BorderRadius.circular(2)),
        child: Text(text,
            maxLines: 1,
            overflow: TextOverflow.ellipsis,
            style: TextStyle(
                fontSize: 11,
                height: 1.25,
                fontWeight: FontWeight.w700,
                color: on ?? color)),
      );
}

class _Timetable extends StatelessWidget {
  final ServerRun server;
  final Exits exits;
  final Map<String, List<double>> carried;
  final double scale;
  final int rows;
  const _Timetable(this.server, this.exits,
      {required this.rows, required this.carried, required this.scale});

  @override
  Widget build(BuildContext context) {
    final line = context.lineColor, one = exits.plain(server.name);
    final onLine = Theme.of(context).colorScheme.onPrimary;
    // The name large and the words around it small, on whichever side of it
    // the language has them.
    final around = tr('for {name}', {'name': '\n'}).split('\n');
    const small = TextStyle(fontSize: 12, fontWeight: FontWeight.w600);
    return Container(
      key: ValueKey('timetable:${server.name}'),
      decoration: BoxDecoration(border: Border.all(color: line)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        Container(
          color: line,
          padding: const EdgeInsets.fromLTRB(10, 7, 12, 8),
          child: Row(children: [
            Expanded(
              child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    // Which way the server goes, where the poster has "up" or
                    // "down": the exit in use, the lanes set to it, or both.
                    Row(children: [
                      if (server.inUse) ...[
                        Plate(tr('In use'), color: onLine, on: line),
                        const SizedBox(width: 5),
                      ],
                      if (one != server.name) ...[
                        Plate(Exits.how(server.name), color: onLine),
                        const SizedBox(width: 5),
                      ],
                      if (server.lanes.isNotEmpty) ...[
                        Flexible(
                            child:
                                Plate(server.lanes.join(' · '), color: onLine)),
                        const SizedBox(width: 5),
                      ],
                      const SizedBox(width: 3),
                      Flexible(
                        flex: 2,
                        child: Text.rich(
                            TextSpan(children: [
                              TextSpan(text: around.first, style: small),
                              TextSpan(text: one),
                              TextSpan(text: around.last, style: small),
                            ]),
                            overflow: TextOverflow.ellipsis,
                            maxLines: 1,
                            style: TextStyle(
                                fontSize: 18,
                                height: 1.2,
                                fontWeight: heavy,
                                letterSpacing: 0.4,
                                color: onLine)),
                      ),
                    ]),
                    const SizedBox(height: 2),
                    Text(
                        switch (server.connections) {
                          null => '',
                          1 => tr('1 connection'),
                          final n => tr('{n} connections', {'n': n}),
                        },
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: TextStyle(
                            fontSize: 11,
                            height: 1.2,
                            color: onLine.withValues(alpha: 0.85))),
                  ]),
            ),
            // The score of its line, once there is one; each track has its own
            // round trip below.
            if (server.score != null || server.rttMs > 0)
              Text.rich(
                  TextSpan(children: [
                    TextSpan(
                        text: '${server.score ?? server.rttMs}',
                        style: TextStyle(fontSize: 24, fontWeight: heavy)),
                    TextSpan(
                        text: ' ${server.score == null ? 'ms' : tr('/ 100')}',
                        style: const TextStyle(fontSize: 11)),
                  ]),
                  style: TextStyle(
                      color: onLine,
                      fontFeatures: const [FontFeature.tabularFigures()])),
          ]),
        ),
        const _TrackHeads(),
        for (var i = 0; i < rows; i++)
          if (i < server.tracks.length)
            _TrackRow(server.tracks[i],
                key: ValueKey('track:${server.keyOf(server.tracks[i])}'),
                shaded: i.isEven,
                samples: carried[server.keyOf(server.tracks[i])] ?? const [],
                paintKey: 'carried:${server.keyOf(server.tracks[i])}',
                scale: scale)
          else
            Ruled(shaded: i.isEven, hour: Ruled.pale(context)),
      ]),
    );
  }
}

/// One row of a timetable: the column of hours down its left edge, unbroken
/// from row to row, and a tint across every other row.
class Ruled extends StatelessWidget {
  static const double height = 42, hours = 38;

  /// The column's colour where nothing leaves.
  static Color pale(BuildContext context) => Color.alphaBlend(
      context.lineColor.withValues(alpha: context.isNight ? 0.30 : 0.22),
      context.board);

  final bool shaded;
  final bool lined; // off from the row above it
  final Color hour;
  final Widget? number;
  final double tallest;
  final Widget child;
  const Ruled(
      {super.key,
      required this.shaded,
      this.lined = false,
      required this.hour,
      this.number,
      this.tallest = height,
      this.child = const SizedBox.shrink()});

  @override
  Widget build(BuildContext context) => DecoratedBox(
        decoration: BoxDecoration(
            border: lined ? Border(top: BorderSide(color: context.rule)) : null),
        child: Container(
          // As tall as an empty row, and taller where larger text needs it.
          constraints: BoxConstraints(minHeight: tallest),
          color: shaded
              ? context.lineColor
                  .withValues(alpha: context.isNight ? 0.13 : 0.07)
              : null,
          child: Stack(alignment: Alignment.centerLeft, children: [
            Positioned(
                left: 0,
                top: 0,
                bottom: 0,
                width: hours,
                child: ColoredBox(color: hour, child: Center(child: number))),
            Padding(
                padding: const EdgeInsets.only(left: hours + 12, right: 12),
                child: child),
          ]),
        ),
      );
}

/// How many, in the column of hours.
Text hourText(int n, Color color) => Text('$n',
    style: TextStyle(fontSize: 12, fontWeight: FontWeight.w700, color: color));

/// What each column of a table is, once at its top, so that what is under it
/// stands alone.
class Heads extends StatelessWidget {
  final Widget? number;
  final Widget child;
  const Heads({super.key, this.number, required this.child});

  @override
  Widget build(BuildContext context) => DefaultTextStyle.merge(
        maxLines: 1,
        overflow: TextOverflow.ellipsis,
        style: TextStyle(fontSize: 10, height: 1.2, color: context.inkSoft),
        child: Ruled(
            shaded: false,
            tallest: 19,
            hour: context.lineColor,
            number: number,
            child: child),
      );
}

class _TrackHeads extends StatelessWidget {
  const _TrackHeads();

  @override
  Widget build(BuildContext context) => DecoratedBox(
        decoration: BoxDecoration(
            border: Border(
                bottom: BorderSide(
                    color: context.lineColor.withValues(alpha: 0.45)))),
        child: Heads(
          number: Text(tr('Track'),
              style: TextStyle(color: Theme.of(context).colorScheme.onPrimary)),
          child: Row(children: [
            SizedBox(
                width: _TrackRow.figures,
                child: Text('${tr('Round trip')} ms')),
            SizedBox(width: _TrackRow.words, child: Text(tr('State'))),
            Expanded(child: Text(tr('last 2 minutes'))),
          ]),
        ),
      );
}

class _TrackRow extends StatelessWidget {
  static const double figures = 82, words = 108;

  final Track track;
  final bool shaded;
  final List<double> samples;
  final String paintKey;
  final double scale;
  const _TrackRow(this.track,
      {super.key,
      required this.shaded,
      required this.samples,
      required this.paintKey,
      required this.scale});

  @override
  Widget build(BuildContext context) {
    final line = context.lineColor;
    final quiet = track.dead || !track.active;
    const tabular = [FontFeature.tabularFigures()];
    return Ruled(
      shaded: shaded,
      // The track's number where the poster has the hour: the line's colour
      // where the track carries traffic, pale where it does not.
      hour: quiet ? Ruled.pale(context) : line,
      number: Text('${track.id + 1}',
          style: TextStyle(
              fontSize: 18,
              fontWeight: heavy,
              color: quiet
                  ? context.inkSoft
                  : Theme.of(context).colorScheme.onPrimary)),
      child: Row(children: [
        // The round trip in the large figures the poster gives the minutes,
        // and small beside them what it says of a train.
        SizedBox(
          width: figures,
          child: Text(track.rttMs > 0 ? '${track.rttMs}' : '—',
              maxLines: 1,
              style: TextStyle(
                  fontSize: 26,
                  height: 1.0,
                  fontWeight: FontWeight.w700,
                  color: track.dead
                      ? context.inkFaint
                      : (track.active ? context.ink : context.inkSoft),
                  fontFeatures: tabular)),
        ),
        SizedBox(
          width: words,
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(track.state,
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        fontSize: 11.5,
                        height: 1.3,
                        fontWeight: quiet ? FontWeight.w500 : FontWeight.w700,
                        color: track.dead
                            ? context.stopped
                            : (quiet ? context.inkSoft : context.ink))),
                if (track.measured)
                  Text(track.lost,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                          fontSize: 10.5,
                          height: 1.3,
                          color: context.inkSoft,
                          fontFeatures: tabular)),
              ]),
        ),
        Expanded(
          child: Tooltip(
            message: tr('What this track carried, last 2 minutes'),
            waitDuration: const Duration(milliseconds: 400),
            child: SizedBox(
              height: 26,
              child: CustomPaint(
                  key: ValueKey(paintKey),
                  painter: CarriedPainter(
                      samples: samples,
                      scale: scale,
                      color: track.dead
                          ? context.inkFaint
                          : (track.active ? line : context.inkSoft),
                      rail: context.rule)),
            ),
          ),
        ),
      ]),
    );
  }
}

/// CarriedPainter draws a track as a rail along the bottom and, on it, what
/// the track carried at each poll: newest at the right edge, as the traffic
/// chart under the boards has it, and against a scale the tracks share.
class CarriedPainter extends CustomPainter {
  /// Datagrams a second, oldest first.
  final List<double> samples;

  /// What the full height stands for; nothing is drawn over the rail at 0.
  final double scale;

  /// How many samples the width holds; with fewer, the left is rail alone.
  static const capacity = 120;
  final Color color, rail;
  CarriedPainter(
      {required this.samples,
      required this.scale,
      required this.color,
      required this.rail});

  @override
  void paint(Canvas canvas, Size size) {
    final base = size.height - 1;
    canvas.drawLine(
        Offset(0, base),
        Offset(size.width, base),
        Paint()
          ..color = rail
          ..strokeWidth = 2
          ..strokeCap = StrokeCap.round);
    final n = samples.length > capacity ? capacity : samples.length;
    if (n == 0 || scale <= 0 || size.width < 40) return;
    final from = samples.length - n;
    // A track that carried too little to rise a pixel off its rail is drawn
    // as the rail alone: a line lying on it says nothing.
    var most = 0.0;
    for (var i = from; i < samples.length; i++) {
      if (samples[i] > most) most = samples[i];
    }
    if (most / scale * (base - 1) < 1) return;
    final step = size.width / (capacity - 1);
    double x(int i) => size.width - (n - 1 - i) * step;
    double y(double v) => base - (v / scale).clamp(0.0, 1.0) * (base - 1);
    final line = Path()..moveTo(x(0), y(samples[from]));
    for (var i = 1; i < n; i++) {
      line.lineTo(x(i), y(samples[from + i]));
    }
    final area = Path.from(line)
      ..lineTo(x(n - 1), base)
      ..lineTo(x(0), base)
      ..close();
    canvas.drawPath(area, Paint()..color = color.withValues(alpha: 0.16));
    canvas.drawPath(
        line,
        Paint()
          ..color = color
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.6
          ..strokeJoin = StrokeJoin.round);
  }

  @override
  bool shouldRepaint(CarriedPainter old) =>
      old.samples != samples ||
      old.scale != scale ||
      old.color != color ||
      old.rail != rail;
}

/// A lane, as the core reports it: a name for a choice of exit, which a rule
/// names to send what it rules by that exit.
class Lane {
  final String name;
  final String exit; // the node it is set to
  final String on; // the node that has its new connections; empty: closed
  final bool closed;
  final double loss; // 0..1, as that node's session measures it
  final int refused; // packets refused while it was closed
  final List<String> among; // the nodes that it goes by the nearest of
  final bool own; // it is a node's own, for the rules that name that
  const Lane(
      {required this.name,
      required this.exit,
      this.among = const [],
      this.own = false,
      this.on = '',
      this.closed = false,
      this.loss = 0,
      this.refused = 0});

  factory Lane.fromJson(Map<String, dynamic> j) => Lane(
        name: '${j['name'] ?? ''}',
        exit: '${j['exit'] ?? ''}',
        on: '${j['on'] ?? ''}',
        closed: j['closed'] == true,
        loss: (j['loss'] as num?)?.toDouble() ?? 0,
        refused: (j['refused'] as num?)?.toInt() ?? 0,
        among: [for (final e in (j['among'] as List?) ?? const []) '$e'],
        own: j['own'] == true,
      );

  /// A closed lane carries nothing; one still on another node than the one
  /// it is set to is waiting for that node to answer.
  Service get service => closed
      ? Service.suspended
      : (on != exit ? Service.delayed : Service.normal);

  String get state => closed
      ? tr('Closed: {exit} has not answered', {'exit': exit})
      : (on != exit
          ? tr('At {on} until {exit} answers', {'on': on, 'exit': exit})
          : tr('In service'));

  /// What the lane's node loses, or what the lane refused while closed; none
  /// when there is nothing to say.
  String? get figure => closed
      ? (refused > 0 ? tr('{n} refused', {'n': refused}) : null)
      : (loss > 0
          ? tr('{pct} % lost', {'pct': (loss * 100).toStringAsFixed(1)})
          : null);
}

/// LaneBoard lists the lanes: where each is set, how it is doing, and the
/// choice of the node to set it to.
class LaneBoard extends StatelessWidget {
  final List<Lane> lanes;

  /// The nodes a lane can be set to.
  final Exits exits;

  /// The lane being set just now.
  final String? busy;
  final void Function(String lane, String exit)? onSet;

  /// Asks for a lane's way out, by way of another machine too.
  final void Function(Lane lane)? onRoute;
  const LaneBoard(this.lanes,
      {super.key,
      this.exits = const Exits(),
      this.busy,
      this.onSet,
      this.onRoute});

  @override
  Widget build(BuildContext context) {
    TextStyle cell({bool strong = false, Color? color}) => TextStyle(
        fontSize: 13,
        fontWeight: strong ? FontWeight.w700 : FontWeight.w400,
        color: color ?? context.ink,
        fontFeatures: const [FontFeature.tabularFigures()]);
    Widget name(Lane l) => Text(l.name,
        overflow: TextOverflow.ellipsis, style: cell(strong: true));
    Widget state(Lane l, double size) => Text.rich(
        TextSpan(children: [
          TextSpan(text: l.state),
          if (l.among.length > 1)
            TextSpan(
                text: '  ·  ${tr('nearest of {n}', {'n': l.among.length})}'),
          if (l.figure != null)
            TextSpan(
                text: '  ·  ${l.figure}',
                style: TextStyle(
                    color: l.closed ? context.stopped : context.inkFaint)),
        ]),
        overflow: TextOverflow.ellipsis,
        maxLines: 1,
        style: cell(color: l.closed ? context.stopped : context.inkSoft)
            .copyWith(fontSize: size));
    return Container(
      decoration: BoxDecoration(
          color: context.board,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: context.rule)),
      clipBehavior: Clip.antiAlias,
      child: Column(children: [
        for (var i = 0; i < lanes.length; i++) ...[
          if (i > 0) const Divider(),
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 6),
            child: Row(children: [
              SizedBox(
                  width: 22, child: ServiceMark(lanes[i].service, size: 20)),
              const SizedBox(width: 10),
              if (context.narrow)
                Expanded(
                    child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [name(lanes[i]), state(lanes[i], 11)]))
              else ...[
                SizedBox(width: 110, child: name(lanes[i])),
                Expanded(
                    child: Stack(alignment: Alignment.centerLeft, children: [
                  Positioned.fill(
                      child: CustomPaint(
                          key: ValueKey('reach:${lanes[i].name}'),
                          painter: ReachPainter(lanes[i].service,
                              color: switch (lanes[i].service) {
                                Service.normal => context.lineColor,
                                Service.delayed => context.late,
                                _ => context.stopped,
                              }))),
                  Container(
                      color: context.board,
                      padding: const EdgeInsets.only(right: 12),
                      child: state(lanes[i], 13)),
                ])),
              ],
              const SizedBox(width: 10),
              SizedBox(
                width: context.narrow ? 140 : 170,
                child: busy == lanes[i].name
                    ? const Center(
                        child: SizedBox(
                            width: 16,
                            height: 16,
                            child: CircularProgressIndicator(strokeWidth: 2)))
                    : DropdownButton<String>(
                        key: ValueKey('lane:${lanes[i].name}'),
                        isExpanded: true,
                        isDense: true,
                        underline: const SizedBox.shrink(),
                        value: lanes[i].exit,
                        items: [
                          // The node it is set to is offered even when the
                          // configuration no longer has it.
                          for (final e in {...exits.all, lanes[i].exit})
                            DropdownMenuItem(
                                value: e,
                                child: Text(exits.words(e),
                                    overflow: TextOverflow.ellipsis,
                                    style: cell()))
                        ],
                        onChanged: onSet == null || busy != null
                            ? null
                            : (e) {
                                // (Of several it is to be that one alone.)
                                if (e != null &&
                                    (e != lanes[i].exit ||
                                        lanes[i].among.length > 1)) {
                                  onSet!(lanes[i].name, e);
                                }
                              },
                      ),
              ),
              if (onRoute != null)
                IconButton(
                    key: ValueKey('route:${lanes[i].name}'),
                    tooltip: tr('Choose a route'),
                    visualDensity: VisualDensity.compact,
                    onPressed: busy == null ? () => onRoute!(lanes[i]) : null,
                    icon: Icon(Icons.alt_route,
                        size: 18, color: context.inkSoft)),
            ]),
          ),
        ],
      ]),
    );
  }
}

/// ReachPainter draws a lane across its row as a line: whole to a station at
/// the right end where the lane is at the node it is set to, in dashes where
/// it waits for that node at another, and in dashes to a buffer stop short of
/// the end where it is closed.
class ReachPainter extends CustomPainter {
  final Service service;
  final Color color;
  ReachPainter(this.service, {required this.color});

  @override
  void paint(Canvas canvas, Size size) {
    if (size.width < 40) return;
    final y = size.height / 2;
    final stroke = Paint()
      ..color = color.withValues(alpha: 0.55)
      ..strokeWidth = 2
      ..strokeCap = StrokeCap.round;
    const station = 4.0;
    final closed = service == Service.suspended;
    final end = closed ? size.width * 0.5 : size.width - 2 * station - 2;
    if (service == Service.normal) {
      canvas.drawLine(Offset(2, y), Offset(end, y), stroke);
    } else {
      for (var x = 2.0; x < end; x += 10) {
        canvas.drawLine(Offset(x, y), Offset(math.min(x + 5, end), y), stroke);
      }
    }
    if (closed) {
      canvas.drawLine(Offset(end + 3, y - 6), Offset(end + 3, y + 6),
          stroke..strokeWidth = 3);
      return;
    }
    canvas.drawCircle(
        Offset(end + station + 1, y),
        station,
        Paint()
          ..color = color
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2);
  }

  @override
  bool shouldRepaint(ReachPainter old) =>
      old.service != service || old.color != color;
}

/// A stop on a [LineMap].
class Stop {
  final String name;
  final String detail;
  const Stop(this.name, this.detail);
}

/// LineMap draws a chain of relays as a line with its stops: this machine at
/// one end, the exit at the other.
class LineMap extends StatelessWidget {
  final List<Stop> stops;
  const LineMap(this.stops, {super.key});

  @override
  Widget build(BuildContext context) {
    return Container(
      padding: const EdgeInsets.fromLTRB(18, 16, 18, 14),
      decoration: BoxDecoration(
          color: context.board,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: context.rule)),
      child: LayoutBuilder(builder: (context, box) {
        final width = math.max(box.maxWidth, stops.length * 110.0);
        return SingleChildScrollView(
          scrollDirection: Axis.horizontal,
          child: SizedBox(
            width: width,
            child: Column(children: [
              SizedBox(
                height: 22,
                child: CustomPaint(
                    size: Size(width, 22),
                    painter: _LinePainter(
                        stops.length, context.lineColor, context.board)),
              ),
              const SizedBox(height: 8),
              Row(children: [
                for (final s in stops)
                  Expanded(
                    child: Column(children: [
                      Text(s.name,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              fontSize: 13,
                              fontWeight: FontWeight.w700,
                              color: context.ink)),
                      const SizedBox(height: 2),
                      Text(s.detail,
                          maxLines: 2,
                          textAlign: TextAlign.center,
                          style:
                              TextStyle(fontSize: 11, color: context.inkSoft)),
                    ]),
                  ),
              ]),
            ]),
          ),
        );
      }),
    );
  }
}

class _LinePainter extends CustomPainter {
  final int stops;
  final Color line;
  final Color board;
  _LinePainter(this.stops, this.line, this.board);

  @override
  void paint(Canvas canvas, Size size) {
    if (stops == 0) return;
    final seg = size.width / stops;
    final y = size.height / 2;
    final first = seg / 2, last = size.width - seg / 2;
    canvas.drawLine(
        Offset(first, y),
        Offset(last, y),
        Paint()
          ..color = line
          ..strokeWidth = 8
          ..strokeCap = StrokeCap.round);
    for (var i = 0; i < stops; i++) {
      final c = Offset(first + seg * i, y);
      canvas.drawCircle(c, 9, Paint()..color = line);
      canvas.drawCircle(c, 5, Paint()..color = board);
    }
  }

  @override
  bool shouldRepaint(_LinePainter old) =>
      old.stops != stops || old.line != line || old.board != board;
}

/// A rate in bytes a second, as a figure's value and unit.
(String value, String unit) rateParts(double? bytesPerSecond) {
  if (bytesPerSecond == null) return ('—', 'Mbit/s');
  final bits = bytesPerSecond * 8;
  if (bits >= 1e6) return ((bits / 1e6).toStringAsFixed(1), 'Mbit/s');
  if (bits >= 1e3) return ((bits / 1e3).toStringAsFixed(0), 'kbit/s');
  return ('0', 'kbit/s');
}

/// An amount of bytes in the largest unit that keeps it above one.
String amount(int bytes) {
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  var v = bytes.toDouble();
  var u = 0;
  while (v >= 1024 && u < units.length - 1) {
    v /= 1024;
    u++;
  }
  return '${v.toStringAsFixed(u == 0 ? 0 : 1)} ${units[u]}';
}

/// The pill at the top right: is the core answering. While it is, the pill
/// opens a menu to stop it or start it again.
class CorePill extends StatelessWidget {
  final bool online;

  /// It answers, and no server has answered it yet.
  final bool reaching;

  /// What is being done to the core just now ("Stopping"), if anything.
  final String? busy;
  final VoidCallback? onStop, onRestart;

  /// Whether it starts with Windows, where [onWithSystem] can say so; and
  /// what takes it out of the services of Windows again.
  final bool withSystem;
  final ValueChanged<bool>? onWithSystem;
  final VoidCallback? onRemove;
  const CorePill(this.online,
      {super.key,
      this.reaching = false,
      this.busy,
      this.onStop,
      this.onRestart,
      this.withSystem = false,
      this.onWithSystem,
      this.onRemove});

  @override
  Widget build(BuildContext context) {
    final color = !online
        ? context.stopped
        : reaching
            ? context.late
            : context.running;
    final menu = busy == null &&
        (onStop != null ||
            onRestart != null ||
            onWithSystem != null ||
            onRemove != null);
    final pill = Container(
      padding: EdgeInsets.fromLTRB(12, 6, menu ? 6 : 12, 6),
      decoration: BoxDecoration(
          color: color.withValues(alpha: 0.10),
          borderRadius: BorderRadius.circular(20),
          border: Border.all(color: color.withValues(alpha: 0.45))),
      child: Row(mainAxisSize: MainAxisSize.min, children: [
        if (busy != null)
          SizedBox(
              width: 10,
              height: 10,
              child: CircularProgressIndicator(strokeWidth: 1.6, color: color))
        else
          Container(
              width: 8,
              height: 8,
              decoration: BoxDecoration(color: color, shape: BoxShape.circle)),
        const SizedBox(width: 7),
        Text(
            busy ??
                (!online
                    ? tr('No contact')
                    : reaching
                        ? tr('Connecting')
                        : tr('In service')),
            style: TextStyle(
                fontSize: 12, fontWeight: FontWeight.w600, color: context.ink)),
        if (menu) Icon(Icons.arrow_drop_down, size: 18, color: context.inkSoft),
      ]),
    );
    if (!menu) return pill;
    return PopupMenuButton<String>(
      key: const ValueKey('core-menu'),
      tooltip: tr('Service'),
      position: PopupMenuPosition.under,
      onSelected: (v) => switch (v) {
        'stop' => onStop?.call(),
        'restart' => onRestart?.call(),
        'system' => onWithSystem?.call(!withSystem),
        _ => onRemove?.call(),
      },
      itemBuilder: (c) => [
        if (onRestart != null)
          PopupMenuItem(
              value: 'restart',
              child: ListTile(
                  dense: true,
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Icons.restart_alt),
                  title: Text(tr('Restart service')))),
        if (onStop != null)
          PopupMenuItem(
              value: 'stop',
              child: ListTile(
                  dense: true,
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Icons.stop_circle_outlined),
                  title: Text(tr('Stop service')))),
        if (onWithSystem != null)
          PopupMenuItem(
              value: 'system',
              child: ListTile(
                  dense: true,
                  contentPadding: EdgeInsets.zero,
                  leading: Icon(withSystem
                      ? Icons.check_box
                      : Icons.check_box_outline_blank),
                  title: Text(tr('Start with {system}', {'system': system})))),
        if (onRemove != null)
          PopupMenuItem(
              value: 'remove',
              child: ListTile(
                  dense: true,
                  contentPadding: EdgeInsets.zero,
                  leading: const Icon(Icons.delete_outline),
                  title: Text(tr('Remove from the services of {system}',
                      {'system': system})))),
      ],
      child: pill,
    );
  }
}

/// The version, written under the name on the logo: that of the yamabiko which
/// runs, or the panel's own while none answers. The two are installed apart
/// and may differ, so a pointer held over it is told both.
class TrainNumber extends StatelessWidget {
  final String core, panel; // empty: not known
  const TrainNumber({super.key, required this.core, required this.panel});

  @override
  Widget build(BuildContext context) => Tooltip(
        message: [
          if (core.isNotEmpty) 'yamabiko $core',
          if (panel.isNotEmpty) tr('panel {version}', {'version': panel}),
        ].join(' · '),
        child: Text(core.isNotEmpty ? core : panel,
            key: const ValueKey('version'),
            style: TextStyle(
                fontStyle: FontStyle.italic, // as the name's lettering
                fontSize: 11,
                height: 1.1,
                fontWeight: FontWeight.w600,
                color: context.inkSoft,
                fontFeatures: const [FontFeature.tabularFigures()])),
      );
}

/// The strip under the bar after settings were saved: yamabiko reads them when
/// it starts, so they wait for a restart.
class RestartNotice extends StatelessWidget {
  /// Restarts yamabiko; null when the panel cannot start it itself.
  final VoidCallback? onRestart;
  final VoidCallback? onDismiss;

  /// What it says and what its button does, where it is another reason.
  final String? says, does;
  final IconData icon;

  /// What it says is under way.
  final bool busy;
  const RestartNotice(
      {super.key,
      required this.onRestart,
      this.onDismiss,
      this.says,
      this.does,
      this.icon = Icons.restart_alt,
      this.busy = false});

  @override
  Widget build(BuildContext context) => Container(
        width: double.infinity,
        padding: EdgeInsets.fromLTRB(context.side, 6, 16, 6),
        decoration: BoxDecoration(
            color: context.late.withValues(alpha: 0.12),
            border: Border(bottom: BorderSide(color: context.rule))),
        child: Row(children: [
          busy
              ? SizedBox(
                  width: 18,
                  height: 18,
                  child: CircularProgressIndicator(
                      strokeWidth: 2, color: context.late))
              : Icon(Icons.info_outline, size: 18, color: context.late),
          const SizedBox(width: 10),
          Expanded(
              child: Text(
                  says ??
                      (onRestart != null
                          ? tr(
                              'Saved. yamabiko takes its settings when it starts.')
                          : tr(
                              'Saved. Restart yamabiko for the settings to take effect.')),
                  style: TextStyle(fontSize: 13, color: context.ink))),
          if (onRestart != null)
            FilledButton.tonalIcon(
                onPressed: onRestart,
                icon: Icon(icon, size: 18),
                label: Text(does ?? tr('Restart service'))),
          // As tall with nothing to press.
          onDismiss == null
              ? const SizedBox(height: 48)
              : IconButton(
                  tooltip: tr('Later'),
                  icon: const Icon(Icons.close, size: 18),
                  onPressed: onDismiss),
        ]),
      );
}

/// The server that is to answer before anything goes through the tunnel, and
/// what came of the last try.
class Waiting extends StatelessWidget {
  final String name, problem;
  const Waiting(this.name, this.problem, {super.key});

  @override
  Widget build(BuildContext context) => Ground(
        child: Row(children: [
          SizedBox(
              width: 16,
              height: 16,
              child: CircularProgressIndicator(
                  strokeWidth: 2, color: context.late)),
          const SizedBox(width: 14),
          Expanded(
            child:
                Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(tr('Connecting to {name}', {'name': name}),
                  style: TextStyle(
                      fontSize: 15,
                      fontWeight: FontWeight.w700,
                      color: context.ink)),
              if (problem.isNotEmpty)
                Text(problem,
                    style: TextStyle(fontSize: 12, color: context.inkSoft)),
            ]),
          ),
        ]),
      );
}

/// One entry of the bar across the top: an icon over its name, with the line's
/// colour under the one that is open.
class TopTab extends StatelessWidget {
  final IconData icon;
  final String label;
  final bool selected;

  /// The page has changes that wait to be saved.
  final bool unsaved;

  /// It is as wide as it is given, and its label no larger than fits there.
  final bool shares;
  final VoidCallback onTap;
  const TopTab(
      {super.key,
      required this.icon,
      required this.label,
      required this.selected,
      this.unsaved = false,
      this.shares = false,
      required this.onTap});

  /// How wide the mark under the selected tab is.
  static const double _markWidth = 34;

  @override
  Widget build(BuildContext context) {
    final color = selected ? context.lineColor : context.inkSoft;
    const size = 12.0;
    // A tab is as wide selected as not: as wide as its label set bold, or as
    // the mark under it where that is wider. Left to its contents it grew
    // when chosen (bold letters are wider, and the mark grows from nothing),
    // and the tabs beside it moved over as it did.
    final bold = TextPainter(
      text: TextSpan(
          text: label,
          style: DefaultTextStyle.of(context).style.merge(
              const TextStyle(fontSize: size, fontWeight: FontWeight.w700))),
      textDirection: Directionality.of(context),
      textScaler: MediaQuery.textScalerOf(context),
      maxLines: 1,
    )..layout();
    final width = shares
        ? double.infinity
        : math.max(bold.width, _markWidth).ceilToDouble();
    bold.dispose();
    return InkWell(
      onTap: onTap,
      borderRadius: BorderRadius.circular(10),
      child: Padding(
        padding: EdgeInsets.symmetric(horizontal: shares ? 3 : 16, vertical: 6),
        child: SizedBox(
          width: width,
          child: Column(mainAxisSize: MainAxisSize.min, children: [
            Tooltip(
              message: unsaved ? tr('Changes here are not saved') : '',
              child: Badge(
                  isLabelVisible: unsaved,
                  backgroundColor: context.late,
                  child: Icon(icon, size: 24, color: color)),
            ),
            const SizedBox(height: 3),
            FittedBox(
              fit: BoxFit.scaleDown,
              child: Text(label,
                  maxLines: 1,
                  softWrap: false,
                  style: TextStyle(
                      fontSize: size,
                      fontWeight: selected ? FontWeight.w700 : FontWeight.w500,
                      color: selected ? context.ink : context.inkSoft)),
            ),
            const SizedBox(height: 5),
            SizedBox(
              width: _markWidth,
              height: 3,
              child: Center(
                child: AnimatedContainer(
                    duration: const Duration(milliseconds: 160),
                    width: selected ? _markWidth : 0,
                    height: 3,
                    decoration: BoxDecoration(
                        color: context.lineColor,
                        borderRadius: BorderRadius.circular(2))),
              ),
            ),
          ]),
        ),
      ),
    );
  }
}

/// A rate in bytes a second as one piece of text.
String rateLabel(double bytesPerSecond) {
  final (value, unit) = rateParts(bytesPerSecond);
  return '$value $unit';
}

/// The top of a chart's scale for a largest rate (both in bytes a second): the
/// next of 1, 2, 5 times a power of ten in bits, and never under 100 kbit/s so
/// that an idle line draws flat instead of magnifying its noise.
double chartScale(double largest) {
  final bits = largest * 8;
  var step = 1e5; // the least scale: 100 kbit/s
  while (true) {
    for (final m in const [1, 2, 5]) {
      if (bits <= step * m) return step * m / 8;
    }
    step *= 10;
  }
}

/// The rates of the last while, newest at the right edge: down as the line's
/// colour over a tint, up as a thinner line in another colour.
class RateChart extends StatelessWidget {
  /// (down, up) in bytes a second, oldest first.
  final List<(double, double)> samples;

  /// How many samples the width holds; with fewer, the left is empty.
  final int capacity;

  /// What the width stands for, in words; the last two minutes when not given.
  final String? span;
  const RateChart(this.samples, {super.key, this.capacity = 120, this.span});

  /// The scale the samples are drawn against.
  double get scale {
    var top = 0.0;
    for (final (down, up) in samples) {
      if (down > top) top = down;
      if (up > top) top = up;
    }
    return chartScale(top);
  }

  @override
  Widget build(BuildContext context) {
    final up = context.late;
    Widget key(Color c, String text) =>
        Row(mainAxisSize: MainAxisSize.min, children: [
          Container(
              width: 10,
              height: 3,
              decoration: BoxDecoration(
                  color: c, borderRadius: BorderRadius.circular(2))),
          const SizedBox(width: 5),
          Text(text, style: TextStyle(fontSize: 11, color: context.inkSoft)),
        ]);
    return Container(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 10),
      decoration: BoxDecoration(
          color: context.board,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(color: context.rule)),
      child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
        Row(children: [
          Text(tr('Traffic'),
              style: TextStyle(fontSize: 12, color: context.inkSoft)),
          const SizedBox(width: 10),
          Text(tr('to {rate}', {'rate': rateLabel(scale)}),
              key: const ValueKey('chart-scale'),
              style: TextStyle(fontSize: 11, color: context.inkFaint)),
          const Spacer(),
          key(context.lineColor, tr('Down')),
          const SizedBox(width: 12),
          key(up, tr('Up')),
          const SizedBox(width: 12),
          Text(span ?? tr('last 2 minutes'),
              style: TextStyle(fontSize: 11, color: context.inkFaint)),
        ]),
        const SizedBox(height: 8),
        SizedBox(
          height: 84,
          width: double.infinity,
          child: CustomPaint(
              painter: _RatePainter(
                  samples: samples,
                  capacity: capacity,
                  scale: scale,
                  down: context.lineColor,
                  up: up,
                  rule: context.rule)),
        ),
      ]),
    );
  }
}

class _RatePainter extends CustomPainter {
  final List<(double, double)> samples;
  final int capacity;
  final double scale;
  final Color down, up, rule;
  _RatePainter(
      {required this.samples,
      required this.capacity,
      required this.scale,
      required this.down,
      required this.up,
      required this.rule});

  @override
  void paint(Canvas canvas, Size size) {
    final grid = Paint()
      ..color = rule
      ..strokeWidth = 1;
    for (final f in const [0.0, 0.5, 1.0]) {
      final y = (size.height - 1) * f + 0.5;
      canvas.drawLine(Offset(0, y), Offset(size.width, y), grid);
    }
    final n = samples.length > capacity ? capacity : samples.length;
    if (n == 0) return;
    final from = samples.length - n;
    final step = size.width / (capacity - 1);
    double x(int i) => size.width - (n - 1 - i) * step;
    double y(double v) =>
        size.height - (v / scale).clamp(0.0, 1.0) * (size.height - 2) - 1;
    Path line(double Function((double, double)) pick) {
      final p = Path()..moveTo(x(0), y(pick(samples[from])));
      for (var i = 1; i < n; i++) {
        p.lineTo(x(i), y(pick(samples[from + i])));
      }
      return p;
    }

    final downLine = line((s) => s.$1);
    final area = Path.from(downLine)
      ..lineTo(x(n - 1), size.height)
      ..lineTo(x(0), size.height)
      ..close();
    canvas.drawPath(area, Paint()..color = down.withValues(alpha: 0.14));
    canvas.drawPath(
        downLine,
        Paint()
          ..color = down
          ..style = PaintingStyle.stroke
          ..strokeWidth = 2
          ..strokeJoin = StrokeJoin.round);
    canvas.drawPath(
        line((s) => s.$2),
        Paint()
          ..color = up
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.6
          ..strokeJoin = StrokeJoin.round);
    if (n == 1) {
      // One sample is a point, not a line: mark it so it can be seen.
      canvas.drawCircle(
          Offset(x(0), y(samples[from].$1)), 2.5, Paint()..color = down);
    }
  }

  @override
  bool shouldRepaint(_RatePainter old) =>
      old.samples != samples ||
      old.scale != scale ||
      old.down != down ||
      old.up != up ||
      old.rule != rule;
}
