// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What is asked is put to whoever is at this computer while the window is not
// in front: Windows and the desktops of Linux show a notification with the two
// answers on it, and a Mac's Dock has the icon jump. There is one at a time, and
// the arbiter goes by age: the oldest question that was not seen yet has it.

import 'dart:convert';

import 'package:flutter/services.dart';

import 'asks.dart';
import 'l10n.dart';

class Caller {
  /// The runner's side (windows/runner/notice.cpp, linux/runner/notice.cc,
  /// macos/Runner).
  static const channel = MethodChannel('yamabiko/notice');

  final Asks asks;

  /// Brings the window in front.
  final Future<void> Function() open;

  /// So many questions are open: the tray says so.
  final void Function(int n) waiting;

  bool _front;
  final Set<Wish> _seen = {}; // in the window, or put aside
  Question? _called; // the one that is shown now
  bool _answers = false; // just now: the next one makes no sound
  int _calls = 0, _n = 0;

  Caller(this.asks,
      {required this.open, required this.waiting, bool front = true})
      : _front = front {
    asks.addListener(_look);
    channel.setMethodCallHandler((c) async {
      if (c.method == 'pressed') await _pressed('${c.arguments}');
    });
  }

  void dispose() {
    asks.removeListener(_look);
    channel.setMethodCallHandler(null);
    _show(null);
  }

  /// The window is in front, or no longer.
  set front(bool front) {
    if (front == _front) return;
    _front = front;
    _look();
  }

  void _look() {
    final open = asks.open;
    if (open.length != _n) waiting(_n = open.length);
    // One that is asked anew after it was answered is new.
    _seen.retainAll({for (final q in asks.asked) q.wish});
    if (_front) _seen.addAll({for (final q in open) q.wish});
    final next = open.where((q) => !_seen.contains(q.wish)).firstOrNull;
    // One that was put aside stays with the system's others until it is seen.
    final still = !_front && open.any((q) => q.wish == _called?.wish);
    if (next != null ? next.wish != _called?.wish : !still) _show(next);
  }

  void _show(Question? q) {
    if (q == null && _called == null) return;
    if ((_called = q) == null) {
      channel.invokeMethod('hide').ignore();
    } else {
      final call = ++_calls;
      final (title, under) = _words(q!, _n - 1);
      channel
          .invokeMethod(
              'show',
              onLinux
                  ? [title, under, tr('Allow'), tr('Block'), _answers, call]
                  : [toast(q, call, _n - 1, quiet: _answers), 'later $call'])
          .ignore();
    }
    _answers = false;
  }

  static (String, String) _words(Question q, int more) => (
        '${q.program} → ${q.to}',
        [
          if (q.from.isNotEmpty) q.from,
          if (more > 0) tr('{n} more', {'n': more})
        ].join(' · ')
      );

  /// What was pressed: an answer, the notification itself, or that it is to go;
  /// and of which call that is.
  Future<void> _pressed(String what) async {
    final [said, call] = what.split(' ');
    final q = _called;
    if (q == null || int.parse(call) != _calls) return;
    switch (said) {
      case 'yes' || 'no':
        _answers = true;
        try {
          await asks.say(q.wish, said == 'yes' ? Say.yes : Say.no);
        } catch (_) {
          _answers = false;
          await open(); // it is there still
        }
      case 'open':
        await open();
      default: // not now, nor the others that wait
        _seen.addAll({for (final q in asks.open) q.wish});
    }
  }

  /// The notification, as Windows takes it. It stays until something is said.
  static String toast(Question q, int call, int more, {bool quiet = false}) {
    final x = const HtmlEscape(HtmlEscapeMode.attribute).convert;
    final (title, under) = _words(q, more);
    return '<toast scenario="reminder" launch="open $call">'
        '<visual><binding template="ToastGeneric">'
        '<text>${x(title)}</text>'
        '${under.isEmpty ? '' : '<text>${x(under)}</text>'}'
        '</binding></visual><actions>'
        '<action content="${x(tr('Allow'))}" arguments="yes $call"/>'
        '<action content="${x(tr('Block'))}" arguments="no $call"/>'
        '</actions>${quiet ? '<audio silent="true"/>' : ''}</toast>';
  }
}
