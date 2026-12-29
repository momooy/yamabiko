// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// How a page is kept as yamabiko has it: told when there is something new,
// not asking every second.

import 'dart:async';

import 'package:material_ui/material_ui.dart';
import 'package:window_manager/window_manager.dart';

import 'memory.dart';

/// Lets what is under it rest while nobody can see it, the window being behind
/// the tray or minimised: its pages ask nothing, and nothing in it moves.
class OnScreen extends StatefulWidget {
  final Widget child;

  /// Called when nobody has seen it for a while, and once its start is over: that
  /// takes far more memory than what follows.
  final VoidCallback settled;
  const OnScreen({super.key, required this.child, this.settled = giveBack});

  @override
  State<OnScreen> createState() => _OnScreenState();
}

class _OnScreenState extends State<OnScreen> with WindowListener {
  bool _hidden = false, _small = false; // as the window says, on Windows
  bool _away = false; // and as the application does, on a Mac
  Timer? _rest;
  late final AppLifecycleListener _life;

  @override
  void initState() {
    super.initState();
    windowManager.addListener(this);
    _rest = Timer(const Duration(seconds: 15), widget.settled);
    _life = AppLifecycleListener(
        onStateChange: (s) => _set(() => _away =
            s != AppLifecycleState.resumed && s != AppLifecycleState.inactive));
  }

  void _set(VoidCallback change) {
    setState(change);
    _rest?.cancel();
    if (!_seen) _rest = Timer(const Duration(seconds: 5), widget.settled);
  }

  bool get _seen => !_hidden && !_small && !_away;

  @override
  void dispose() {
    windowManager.removeListener(this);
    _life.dispose();
    _rest?.cancel();
    super.dispose();
  }

  @override
  void onWindowEvent(String eventName) {
    final (hidden, small) = switch (eventName) {
      'hide' => (true, _small),
      'show' => (false, _small),
      'minimize' => (_hidden, true),
      'restore' || 'maximize' => (_hidden, false),
      _ => (_hidden, _small),
    };
    if (hidden == _hidden && small == _small) return;
    _set(() {
      _hidden = hidden;
      _small = small;
    });
  }

  @override
  Widget build(BuildContext context) =>
      TickerMode(enabled: _seen, child: widget.child);
}

/// Keeps what a page shows as yamabiko has it. A question says which answer
/// the page has, and yamabiko answers it once there is another. So nothing is
/// asked while nothing changes, or while nobody looks at the page.
mixin Follow<T extends StatefulWidget> on State<T> {
  /// Asks and shows the answer. Returns its mark, which is [since] in the next
  /// question: null where there was no answer, and '' for one without a mark,
  /// a yamabiko's from before there were any. The next is answered at once.
  Future<String?> ask(String? since);

  /// Nothing has come for a while since the last answer: what it said of
  /// speeds is over. Says whether to be called again in a second.
  bool still() => false;

  String? _since;
  int _missed = 0;
  bool _asking = false, _seen = true;
  Timer? _next, _rest;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    final was = _seen;
    _seen = TickerMode.valuesOf(context).enabled; // in front, and on screen
    if (_seen && !was) _restIn(const Duration(seconds: 1));
    _goOn();
  }

  @override
  void dispose() {
    _next?.cancel();
    _rest?.cancel();
    super.dispose();
  }

  Future<void> _goOn() async {
    if (_asking || _next != null || !_seen || !mounted) return;
    _asking = true;
    final mark = await ask(_since);
    _asking = false;
    if (!mounted) return;
    _since = mark == '' ? null : mark;
    _missed = mark == null ? _missed + 1 : 0;
    if (mark == null) {
      _rest?.cancel();
    } else {
      _restIn(const Duration(milliseconds: 1500));
    }
    // Figures that change all the time are read once a second, and a yamabiko
    // that does not answer is looked for less often after a while.
    _next = Timer(Duration(seconds: _missed > 3 ? 3 : 1), () {
      _next = null;
      _goOn();
    });
  }

  void _restIn(Duration d) {
    _rest?.cancel();
    _rest = Timer(d, () {
      if (_seen && still()) _restIn(const Duration(seconds: 1));
    });
  }
}
