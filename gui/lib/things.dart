// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What there is on a machine for another to open, a tap away: a page, a shared
// folder, its screen.

import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'l10n.dart';
import 'machines.dart';
import 'main.dart';
import 'phone.dart';
import 'theme.dart';

/// Something that listens on a machine (GET /things).
class Thing {
  final int port;
  final String program; // whose it is, by the name of its file

  /// 'http' or 'https' where it has a page, 'ssh', 'smb', 'rdp', 'vnc'; '' for
  /// what is not known.
  final String speaks;
  final String title; // of its page

  /// For one that is known by the key to it alone, what that says (Grant.what).
  final String? key;
  const Thing(this.port,
      {this.program = '', this.speaks = '', this.title = '', this.key});

  Thing.given(String what) : this(grantPort(what) ?? 0, key: what);

  factory Thing.fromJson(Map<String, dynamic> j) => Thing(
        (j['port'] as num?)?.toInt() ?? 0,
        program: '${j['program'] ?? ''}',
        speaks: '${j['speaks'] ?? ''}',
        title: '${j['title'] ?? ''}'.trim(),
      );

  bool get page => speaks == 'http' || speaks == 'https';
  bool get known => speaks.isNotEmpty || key != null;

  String get name => switch (speaks) {
        'smb' => tr('Shared folders'),
        'rdp' => tr('Remote desktop'),
        'ssh' => 'SSH',
        'vnc' => 'VNC',
        _ when key != null => grantWords(key!),
        _ => title.isNotEmpty
            ? title
            : program.isNotEmpty
                ? program
                : '$port',
      };

  IconData get icon => switch (speaks) {
        'http' || 'https' => Icons.language,
        'smb' => Icons.folder_shared_outlined,
        'rdp' || 'vnc' => Icons.desktop_windows_outlined,
        'ssh' => Icons.terminal,
        _ => Icons.settings_ethernet,
      };

  /// Where it is on [host], as it is typed or pasted where it is wanted.
  String at(String host) => switch (speaks) {
        'http' when port == 80 => 'http://$host/',
        'https' when port == 443 => 'https://$host/',
        'http' || 'https' => '$speaks://$host:$port/',
        'smb' when Platform.isWindows => '\\\\$host',
        'smb' => 'smb://$host/',
        'ssh' when port == 22 => 'ssh $host',
        'ssh' => 'ssh -p $port $host',
        _ when key != null && !key!.startsWith(':') =>
          key!.replaceFirst('udp:', host),
        _ => '$host:$port',
      };

  /// What has a phone open it, by the application it has for that.
  String? link(String host) => switch (speaks) {
        'http' || 'https' || 'smb' => at(host),
        'ssh' || 'vnc' => '$speaks://$host:$port',
        'rdp' => 'rdp://full%20address=s:$host:$port',
        _ => null,
      };

  /// The program that opens it here, and what that is given; null where there
  /// is none for certain.
  (String, List<String>)? opener(String host) {
    final place = at(host);
    if (page || speaks == 'smb') {
      return (
        Platform.isWindows
            ? 'explorer.exe'
            : Platform.isMacOS
                ? 'open'
                : 'xdg-open',
        [place]
      );
    }
    if (speaks == 'rdp' && Platform.isWindows) {
      return ('mstsc.exe', ['/v:$place']);
    }
    if (speaks == 'vnc' && Platform.isMacOS) return ('open', ['vnc://$place']);
    if ((speaks == 'rdp' || speaks == 'vnc') && Platform.isLinux) {
      return ('xdg-open', ['$speaks://$place']);
    }
    return null;
  }
}

/// Whether a Linux desktop has a program for addresses of a kind.
Future<bool> _opens(String kind) async => '${(await Process.run('xdg-mime', [
          'query',
          'default',
          'x-scheme-handler/$kind'
        ])).stdout}'
        .trim()
        .isNotEmpty;

/// Starts a program that is none of the panel's own; a test looks on.
Future<void> Function(String exe, List<String> args) startProgram =
    (exe, args) => Process.start(exe, args, mode: ProcessStartMode.detached);

extension ThingsApi on Api {
  /// What is on a machine, those first that are looked at.
  Future<List<Thing>> things() async {
    final (code, said) = await send('GET', '/things');
    if (code != 200) throw said.trim();
    const order = ['http', 'https', 'smb', 'rdp', 'vnc', 'ssh', ''];
    return [
      for (final t
          in ((jsonDecode(said) as Map)['things'] as List?) ?? const [])
        Thing.fromJson((t as Map).cast<String, dynamic>())
    ]..sort((a, b) {
        final c = order.indexOf(a.speaks).compareTo(order.indexOf(b.speaks));
        return c != 0 ? c : a.port.compareTo(b.port);
      });
  }
}

/// A machine's things in a row, as a line's map has under a station what there
/// is at it. What is not known is behind the last, by its number.
class ThingsRow extends StatelessWidget {
  final String machine;
  final List<Thing> things;

  /// The ports of those that somebody else has been let in to.
  final Set<int> given;
  const ThingsRow(this.machine, this.things,
      {super.key, this.given = const {}});

  String get _host => '$machine$insideSuffix';

  Future<void> _open(BuildContext context, Thing t) async {
    if (onPhone) {
      final link = t.link(_host);
      final opens = link != null && await openOutside(link);
      if (!opens && context.mounted) _copy(context, t);
      return;
    }
    final with_ = t.opener(_host);
    if (with_ == null) return _copy(context, t);
    try {
      if (Platform.isLinux && !t.page && !await _opens(t.speaks)) throw t;
      await startProgram(with_.$1, with_.$2);
    } catch (_) {
      if (context.mounted) _copy(context, t);
    }
  }

  void _copy(BuildContext context, Thing t) {
    final place = t.at(_host);
    Clipboard.setData(ClipboardData(text: place));
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(
        behavior: SnackBarBehavior.floating,
        content: Text(tr('Copied: {what}', {'what': place}))));
  }

  @override
  Widget build(BuildContext context) {
    final known = things.where((t) => t.known);
    final others = things.where((t) => !t.known).toList();
    return Wrap(spacing: 6, runSpacing: 6, children: [
      for (final t in known)
        _Facility(
            key: ValueKey('thing:$machine:${t.key ?? t.port}'),
            icon: t.icon,
            text: t.name,
            tip: t.at(_host),
            given: given.contains(t.port),
            onTap: () => _open(context, t)),
      if (others.isNotEmpty)
        PopupMenuButton<Thing>(
          key: ValueKey('things:$machine'),
          tooltip: tr('Other ports'),
          position: PopupMenuPosition.under,
          onSelected: (t) => _copy(context, t),
          itemBuilder: (_) => [
            for (final t in others)
              PopupMenuItem(
                  value: t,
                  height: 34,
                  child: Text.rich(
                      TextSpan(children: [
                        TextSpan(
                            text: '${t.port}  ',
                            style: const TextStyle(
                                fontWeight: FontWeight.w700,
                                fontFeatures: [FontFeature.tabularFigures()])),
                        TextSpan(text: t.program),
                      ]),
                      style: TextStyle(fontSize: 13, color: context.ink))),
          ],
          child: _Facility(text: '+${others.length}'),
        ),
    ]);
  }
}

class _Facility extends StatelessWidget {
  final IconData? icon;
  final String text;
  final String? tip;
  final bool given;
  final VoidCallback? onTap;
  const _Facility(
      {super.key,
      this.icon,
      required this.text,
      this.tip,
      this.given = false,
      this.onTap});

  @override
  Widget build(BuildContext context) {
    final line = context.lineColor;
    final sign = Container(
      constraints: const BoxConstraints(maxWidth: 220),
      padding: const EdgeInsets.fromLTRB(7, 3, 8, 3),
      child: Row(mainAxisSize: MainAxisSize.min, children: [
        if (icon != null) ...[
          Icon(icon, size: 14, color: line),
          const SizedBox(width: 5),
        ],
        Flexible(
          child: Text(text,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: TextStyle(
                  fontSize: 12,
                  height: 1.3,
                  fontWeight: FontWeight.w600,
                  color: icon == null ? context.inkSoft : context.ink)),
        ),
        if (given) ...[
          const SizedBox(width: 6),
          Icon(Icons.group_outlined, size: 14, color: context.inkSoft),
        ],
      ]),
    );
    final shape = RoundedRectangleBorder(
        side: BorderSide(color: icon == null ? context.rule : line),
        borderRadius: BorderRadius.circular(3));
    final button = Material(
        color: context.board,
        shape: shape,
        child: onTap == null
            ? sign
            : InkWell(customBorder: shape, onTap: onTap, child: sign));
    return tip == null ? button : Tooltip(message: tip!, child: button);
  }
}
