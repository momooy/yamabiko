// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// A newer release: yamabiko is asked whether there is one, and what is older of
// one's own becomes it at a tap. The other machines go first, for they are
// reached by the yamabiko here, and this one last, with the panel.

import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:window_manager/window_manager.dart';

import 'afar.dart';
import 'core.dart';
import 'l10n.dart';
import 'main.dart';
import 'rail.dart';
import 'things.dart';

/// Whether a release is newer than a version, and the two can speak with one
/// another: every tenth generation both ends have to be of. Nothing is newer
/// than a build without a number. (As update.Newer in yamabiko has it.)
bool newer(String release, String than) {
  final number = RegExp(r'^(\d+)\.(\d+)');
  final a = number.firstMatch(release), b = number.firstMatch(than);
  if (a == null || b == null) return false;
  final of = int.parse(a[1]!), was = int.parse(b[1]!);
  return of ~/ 10 == was ~/ 10 &&
      (of > was || of == was && int.parse(a[2]!) > int.parse(b[2]!));
}

/// The panel is in a release with yamabiko, and becomes another with it.
bool panelIsReleased =
    Platform.isWindows || Platform.isMacOS || Platform.isLinux;

/// Opens what is in the panel's place by now, and ends the panel; a test looks on.
Future<void> Function() reopenPanel = () async {
  final exe = Platform.resolvedExecutable, app = exe.indexOf('.app/Contents/');
  await (app < 0
      // On Linux one that runs would come in front, and this one end.
      ? startProgram(exe, [if (Platform.isLinux) '--gapplication-replace'])
      : startProgram('/usr/bin/open', ['-n', exe.substring(0, app + 4)]));
  await windowManager.destroy();
};

/// The strip that says that there is a newer release, and has it taken.
class UpdateNotice extends StatefulWidget {
  final Api api;

  /// What the yamabiko here said last; null while it does not answer.
  final Status? status;

  /// The yamabiko beside the panel, which is updated with it.
  final CoreLauncher? launcher;

  /// Told that the yamabiko here begins anew, and that it has.
  final ValueChanged<bool> onAnew;

  /// Whether the panel has changes that were not saved.
  final bool Function() unsaved;
  final DateTime Function() now;
  const UpdateNotice(
      {super.key,
      required this.api,
      required this.status,
      required this.launcher,
      required this.onAnew,
      required this.unsaved,
      this.now = DateTime.now});

  @override
  State<UpdateNotice> createState() => _UpdateNoticeState();
}

class _UpdateNoticeState extends State<UpdateNotice> with WindowListener {
  static const _here = ''; // this machine, among the others by their names

  String _release = '', _declined = '';
  List<String> _older = const []; // the machines that can become it
  final _failed = <String>{};
  String? _at; // the one that does now
  String _count = '', _wrong = '';
  bool _ready = false; // only the panel is to be opened again

  bool _asking = false;
  String _askedOf = ''; // what ran here then
  DateTime? _asked;

  @override
  void initState() {
    super.initState();
    windowManager.addListener(this);
    _ask();
  }

  @override
  void dispose() {
    windowManager.removeListener(this);
    super.dispose();
  }

  @override
  void didUpdateWidget(UpdateNotice old) {
    super.didUpdateWidget(old);
    if (widget.status?.version != old.status?.version) _ask();
  }

  @override
  void onWindowFocus() {
    if (!_ready) {
      _ask();
    } else if (!widget.unsaved()) {
      reopenPanel();
    }
  }

  /// Asks for the newest release, where another yamabiko runs than when it was
  /// asked last, or that was a day ago.
  Future<void> _ask() async {
    final s = widget.status, now = widget.now();
    if (s == null || _asking || _at != null || _ready) return;
    if (_askedOf == s.version &&
        _asked != null &&
        now.difference(_asked!) < const Duration(days: 1)) {
      return;
    }
    _asking = true;
    _askedOf = s.version;
    _asked = now;
    try {
      final (release, here) = await widget.api.newest() ?? ('', false);
      final panel = panelIsReleased &&
          widget.launcher != null &&
          s.version == release &&
          newer(release, panelVersion);
      final older = [
        if (release.isNotEmpty && release != _declined) ...[
          ...await _others(release, s),
          if (here || panel) _here,
        ]
      ];
      if (mounted) {
        setState(() {
          _release = release;
          _older = older;
          _failed.clear();
          _wrong = '';
        });
      }
    } catch (_) {
      _asked = null; // it is asked again when the window is next looked at
    }
    _asking = false;
  }

  /// The other machines that can become it: the nearest first, and last the one
  /// that this one goes out at.
  Future<List<String>> _others(String release, Status s) async {
    final List<String> all;
    try {
      final net = await widget.api.machines();
      all = [
        if (net.here?.can.contains('manage') ?? false)
          for (final m in net.all)
            if (m.id != net.self &&
                net.there.contains(m.id) &&
                newer(release, m.runs.split(' ').last))
              m.name
      ];
    } catch (_) {
      return const []; // it is of no network
    }
    final can = await Future.wait([
      for (final m in all)
        () async {
          try {
            return (await widget.api.of(m).newest())?.$2 ?? false;
          } catch (_) {
            return true; // it says why when it is to
          }
        }()
    ]);
    final out = s.exits.machine(s.active);
    final names = [
      for (final (i, m) in all.indexed)
        if (can[i]) m
    ];
    return names.remove(out) ? [...names, out!] : names;
  }

  /// Those that are next: all that did not fail, or if there is no other, those.
  List<String> get _next {
    final rest = [
      for (final m in _older)
        if (!_failed.contains(m)) m
    ];
    return rest.isEmpty ? _older : rest;
  }

  Future<void> _go() async {
    final next = _next;
    for (final (i, m) in next.indexed) {
      setState(() {
        _at = m;
        _wrong = '';
        _count = next.length > 1 ? '  ${i + 1} / ${next.length}' : '';
      });
      try {
        await (m == _here ? _become() : widget.api.of(m).update());
      } catch (e) {
        if (!mounted) return;
        setState(() {
          _at = null;
          _failed.add(m);
          _wrong = m == _here
              ? tr('This machine could not be updated: {error}', {'error': e})
              : tr('{name} could not be updated: {error}',
                  {'name': m, 'error': '$e'.replaceFirst('$m: ', '')});
        });
        return;
      }
      if (!mounted) return;
      _older = [..._older]..remove(m);
      _failed.remove(m);
    }
    setState(() {
      _at = null;
      _ready = next.last == _here && panelIsReleased;
    });
    // At once, or when somebody looks at the window again (onWindowFocus).
    if (_ready && !widget.unsaved() && TickerMode.valuesOf(context).enabled) {
      await reopenPanel();
    }
  }

  /// The yamabiko here becomes it, and stays it once what this machine went out
  /// by is there again. Where that is not the one beside the panel, but a service,
  /// that is updated as well.
  Future<void> _become() async {
    final api = widget.api, l = widget.launcher;
    final was = await api.about(), before = await api.status();
    final (release, trial) = await api.update();
    if (release.isNotEmpty) {
      widget.onAnew(true);
      try {
        await _settle(api, was,
            goesOut: before.active.isNotEmpty && before.waiting == null,
            by: widget.now().add(trial + const Duration(seconds: 10)));
      } finally {
        widget.onAnew(false);
      }
    }
    if (panelIsReleased && l != null && newer(_release, await l.version())) {
      await l.update();
    }
  }

  Future<void> _settle(Api api, About was,
      {required bool goesOut, required DateTime by}) async {
    for (Object wrong = const NoAnswer();;) {
      await Future<void>.delayed(const Duration(milliseconds: 300));
      About? now;
      try {
        now = await api.about();
        if (now.began != was.began &&
            now.onTrial &&
            (!goesOut || (await api.status()).waiting == null)) {
          return await api.keep();
        }
      } catch (e) {
        wrong = e; // it may be letting go of what the one before had
      }
      if (now != null && now.began != was.began && !now.onTrial) {
        throw tr(
            'it did not run as it should and is {version} again. Its log says why.',
            {'version': was.version});
      }
      if (widget.now().isAfter(by)) throw wrong;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (_ready) {
      return RestartNotice(
          says: tr(
              'Version {release} is installed. Reopen the panel to finish.',
              {'release': _release}),
          does: tr('Reopen'),
          onRestart: reopenPanel);
    }
    if (_at case final at?) {
      return RestartNotice(
          says: (at == _here
                  ? tr('Updating this machine …')
                  : tr('Updating {name} …', {'name': at})) +
              _count,
          onRestart: null,
          busy: true);
    }
    if (_older.isEmpty) return const SizedBox.shrink();
    return RestartNotice(
        says: _wrong.isNotEmpty
            ? _wrong
            : _older.length == 1 && _older.single == _here
                ? tr('Version {release} is out.', {'release': _release})
                : tr('Version {release} is out, for {names}.', {
                    'release': _release,
                    'names': [
                      for (final m in _older)
                        m == _here ? tr('this machine') : m
                    ].join(lang.value == Lang.en ? ', ' : '、')
                  }),
        does: _wrong.isEmpty
            ? tr('Update')
            : _failed.length < _older.length
                ? tr('Continue')
                : tr('Try again'),
        onRestart: _go,
        onDismiss: () => setState(() {
              _declined = _release;
              _older = const [];
            }));
  }
}
