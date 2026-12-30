// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// How machines come to be with one another: one begins, the others come in by
// a line that is pasted once, and any of them is changed or put out by one
// that came before it.

import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'machines.dart';
import 'main.dart';

import 'settingspage.dart' show FormTheme, ListEditor;
import 'sharing.dart' show ReceiveDialog;
import 'theme.dart';

extension NetworkApi on Api {
  Future<Map<String, dynamic>> _mesh(String path, Map<String, Object?> ask,
      [String key = '']) async {
    final (code, said) = await send('POST', '/mesh$path',
        body: {...ask, if (key.isNotEmpty) 'key': key});
    if (code != 200) throw networkWrong(code, said);
    return (said.trim().isEmpty ? null : jsonDecode(said) as Map?)
            ?.cast<String, dynamic>() ??
        const {};
  }

  /// Makes a network of this machine alone, and gives its key, which is kept
  /// nowhere.
  Future<String> beginNetwork(String name) async =>
      '${(await _mesh('/new', {'name': name}))['key']}';

  Future<void> joinNetwork(String line, String name) =>
      _mesh('/join', {'line': line, if (name.isNotEmpty) 'name': name});
  Future<void> leaveNetwork() => _mesh('/leave', const {});

  /// A line that brings one machine in, today. This machine calls it at [at],
  /// if that is given; else it has to find one of those that are here.
  Future<String> invite(String can, [String at = '']) async =>
      '${(await _mesh('', {
            'do': 'invite',
            'can': can,
            if (at.isNotEmpty) 'at': [at]
          }))['Line']}';

  /// A line that lets somebody else's machine in to these, and nothing more.
  Future<String> share(List<Grant> only) async =>
      '${(await _mesh('', {'do': 'share', 'only': _only(only)}))['Line']}';

  /// Has a machine of somebody else's reach these from now on.
  Future<void> regrant(String id, List<Grant> only) =>
      _mesh('', {'do': 'change', 'who': id, 'only': _only(only)});

  static List<Map<String, String>> _only(List<Grant> only) => [
        for (final g in only) {'of': g.of, 'what': g.what}
      ];

  /// Gives back what somebody else has shared.
  Future<void> dropShare(String id) => _mesh('/leave', {'shared': id});

  /// The machines that would go with one that is put out, (id, name).
  Future<List<(String, String)>> goWith(String id) async => [
        for (final m in ((await _mesh('', {'do': 'with', 'who': id}))['With']
                as List?) ??
            const [])
          ('${(m as Map)['ID']}', '${m['Name']}')
      ];

  /// Has a machine be as [now] says it, and as it was in what that leaves out.
  Future<void> changeMachine(String id, Map<String, Object?> now, String key) =>
      _mesh('', {'do': 'change', 'who': id, ...now}, key);

  /// Puts a machine out, or an invitation; [stay] are to stay of those that
  /// would go with it.
  Future<void> putOut(String id,
          {List<String> stay = const [], String key = ''}) =>
      _mesh('', {'do': 'out', 'who': id, 'stay': stay}, key);
}

/// What the core says is wrong, in the panel's words where it has some.
String networkWrong(int code, String said) {
  bool has(String s) => said.contains(s);
  if (code == 409) return tr('Another machine has this name.');
  if (has('reached from outside')) {
    return tr('No machine in this network can be reached from the '
        'internet yet, so a new one could not connect. Add a '
        'server first.');
  }
  if (has('came before this machine')) {
    return tr('It joined before this machine: changing it takes the '
        'network key.');
  }
  if (has('begins with "tsubasa-join')) {
    return tr('Neither an invitation nor a share.');
  }
  if (has('another network\'s key') || has('begins with "tsubasa-owner')) {
    return tr('Not the key of this network.');
  }
  if (has('cut short')) return tr('The text is incomplete. Copy all of it.');
  return said.trim().isEmpty ? 'HTTP $code' : said.trim();
}

final _named = RegExp(r'^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$');

/// This machine's name, as the system has it; a test gives another.
String systemName = Platform.localHostname;

/// The same, if it can be one here.
String hostName() {
  final host = systemName.split('.').first.toLowerCase();
  return _named.hasMatch(host) ? host : '';
}

/// Whether what was pasted is the line of an invitation or of a share, and no
/// server's link.
bool isInvitation(String pasted) =>
    RegExp(r'^\s*tsubasa-(join|share):').hasMatch(pasted);

/// An address and port as a person types one, with the port [orElse] if it was
/// left out; null for what is none.
String? atPort(String typed, {int? orElse = 15300}) {
  final t = typed.trim();
  InternetAddress? ip(String s) => InternetAddress.tryParse(s);
  if (ip(t) case final a?) {
    if (orElse == null) return null;
    return a.type == InternetAddressType.IPv6 ? '[$t]:$orElse' : '$t:$orElse';
  }
  final cut = t.lastIndexOf(':');
  if (cut < 0) return null;
  final port = int.tryParse(t.substring(cut + 1));
  final host = t.substring(0, cut);
  final six = host.startsWith('[') && host.endsWith(']');
  final a = ip(six ? host.substring(1, host.length - 1) : host);
  return a == null || port == null || port < 1 || port > 65535 ? null : t;
}

/// A machine's name, which is a part of an address.
class NameField extends StatelessWidget {
  final TextEditingController controller;
  final VoidCallback changed;
  const NameField(this.controller, {super.key, required this.changed});

  static bool good(String name) => _named.hasMatch(name);

  @override
  Widget build(BuildContext context) {
    final name = controller.text;
    return Field(
        controller: controller,
        onChanged: (_) => changed(),
        inputFormatters: [
          TextInputFormatter.withFunction(
              (_, now) => now.copyWith(text: now.text.toLowerCase()))
        ],
        decoration: InputDecoration(
            isDense: true,
            labelText: tr('Name'),
            helperText: name.isEmpty ? '' : '$name$insideSuffix',
            errorText: name.isEmpty || good(name)
                ? null
                : tr('a–z, digits and - only')));
  }
}

/// Text to be taken elsewhere whole.
class Taken extends StatelessWidget {
  final String text;
  const Taken(this.text, {super.key});

  @override
  Widget build(BuildContext context) => Container(
        padding: const EdgeInsets.fromLTRB(12, 8, 6, 8),
        decoration: BoxDecoration(
            color: context.board, border: Border.all(color: context.rule)),
        child: Row(children: [
          Expanded(
              child:
                  SelectableText(text, maxLines: 7, minLines: 1, style: mono)),
          CopyButton(text),
        ]),
      );
}

class CopyButton extends StatefulWidget {
  final String text;
  const CopyButton(this.text, {super.key});

  @override
  State<CopyButton> createState() => _CopyButtonState();
}

class _CopyButtonState extends State<CopyButton> {
  bool _done = false;

  @override
  Widget build(BuildContext context) => IconButton(
      key: const ValueKey('copy'),
      tooltip: _done ? tr('Copied') : tr('Copy'),
      iconSize: 18,
      onPressed: () {
        Clipboard.setData(ClipboardData(text: widget.text));
        setState(() => _done = true);
      },
      icon: Icon(_done ? Icons.check : Icons.copy,
          color: _done ? context.running : context.inkSoft));
}

/// A machine that is with no others: it comes in by an invitation, or begins.
class Beginning extends StatefulWidget {
  final Api api;

  /// A line to come in by, and whether at once: one pasted where yamabiko was
  /// not running yet; and what is told that it was taken from there.
  final (String, bool)? line;
  final VoidCallback? onTaken;
  const Beginning(this.api, {super.key, this.line, this.onTaken});

  @override
  State<Beginning> createState() => _BeginningState();
}

class _BeginningState extends State<Beginning> {
  final _line = TextEditingController();
  final _name = TextEditingController(text: hostName());
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _take();
  }

  @override
  void didUpdateWidget(Beginning old) {
    super.didUpdateWidget(old);
    if (widget.line != old.line) _take();
  }

  void _take() {
    if (widget.line == null) return;
    final (line, now) = widget.line!;
    _line.text = line.trim();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (!mounted) return;
      widget.onTaken?.call();
      // Without a name that can be one here a person is to give it first.
      if (now && NameField.good(_name.text)) _join();
    });
  }

  @override
  void dispose() {
    _line.dispose();
    _name.dispose();
    super.dispose();
  }

  Future<void> _join() => _do(() async {
        await widget.api.joinNetwork(_line.text.trim(), _name.text);
        _line.clear(); // a share leaves this page as it is
      });

  Future<void> _do(Future<void> Function() what) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await what();
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy = false);
  }

  Future<void> _begin() => _do(() async {
        final key = await widget.api.beginNetwork(_name.text);
        if (!mounted) return;
        await showDialog<void>(
            context: context,
            barrierDismissible: false,
            builder: (_) => KeyDialog(key));
      });

  @override
  Widget build(BuildContext context) {
    final good = !_busy && NameField.good(_name.text);
    void changed() => setState(() {});
    Widget half(String title, String about, List<Widget> children) => Padding(
          padding: const EdgeInsets.fromLTRB(20, 16, 20, 20),
          child:
              Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(title,
                style: TextStyle(
                    fontSize: 16, fontWeight: heavy, color: context.ink)),
            const SizedBox(height: 4),
            Text(about,
                style: TextStyle(
                    fontSize: 12, height: 1.4, color: context.inkSoft)),
            const SizedBox(height: 14),
            ...children,
          ]),
        );
    final comes = half(tr('Join'),
        tr('Paste an invitation from another machine, or a share.'), [
      Field(
          key: const ValueKey('net-line'),
          controller: _line,
          minLines: 3,
          maxLines: 5,
          onChanged: (_) => changed(),
          style: mono,
          decoration: const InputDecoration(hintText: 'tsubasa-join:…')),
      const SizedBox(height: 14),
      FilledButton(
          key: const ValueKey('net-join'),
          onPressed: !good || _line.text.trim().isEmpty ? null : _join,
          child: Text(tr('Join'))),
    ]);
    final begins = half(tr('New network'),
        tr('This machine is the first in it; add others afterwards.'), [
      OutlinedButton(
          key: const ValueKey('net-new'),
          onPressed: good ? _begin : null,
          child: Text(tr('Create'))),
    ]);
    return FormTheme(
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      const SizedBox(height: 8),
      SizedBox(
          width: 280,
          child: NameField(_name,
              key: const ValueKey('net-name'), changed: changed)),
      const SizedBox(height: 10),
      LayoutBuilder(builder: (context, box) {
        final side = box.maxWidth > 760;
        return Container(
          width: double.infinity,
          decoration: BoxDecoration(
              color: context.board,
              border: Border.all(color: context.lineColor)),
          child: side
              ? IntrinsicHeight(
                  child: Row(
                      crossAxisAlignment: CrossAxisAlignment.stretch,
                      children: [
                        Expanded(flex: 3, child: comes),
                        VerticalDivider(width: 1, color: context.rule),
                        Expanded(flex: 2, child: begins),
                      ]),
                )
              : Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [comes, const Divider(height: 1), begins]),
        );
      }),
      if (_error != null)
        Padding(
            padding: const EdgeInsets.only(top: 10),
            child: Text(_error!,
                key: const ValueKey('net-error'),
                style: TextStyle(fontSize: 12.5, color: context.stopped))),
    ]));
  }
}

/// The key of a network that has just begun. It is not shown again.
class KeyDialog extends StatefulWidget {
  final String text;
  const KeyDialog(this.text, {super.key});

  @override
  State<KeyDialog> createState() => _KeyDialogState();
}

class _KeyDialogState extends State<KeyDialog> {
  bool _kept = false;

  @override
  Widget build(BuildContext context) => PopScope(
        canPop: _kept,
        child: AlertDialog(
          title: Text(tr('Save the network key')),
          content: SizedBox(
            width: 480,
            child: Column(
                mainAxisSize: MainAxisSize.min,
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(
                      tr('It is shown only once. Whoever holds it controls the '
                          'network. It recovers the network if all its machines are '
                          'lost.'),
                      style: TextStyle(
                          fontSize: 13, height: 1.45, color: context.inkSoft)),
                  const SizedBox(height: 12),
                  Taken(widget.text),
                  const SizedBox(height: 8),
                  CheckboxListTile(
                      key: const ValueKey('key-kept'),
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      controlAffinity: ListTileControlAffinity.leading,
                      value: _kept,
                      onChanged: (v) => setState(() => _kept = v ?? false),
                      title: Text(
                          tr('Saved in a safe place other than this machine'))),
                ]),
          ),
          actions: [
            FilledButton(
                key: const ValueKey('key-done'),
                onPressed: _kept ? () => Navigator.pop(context) : null,
                child: Text(tr('Done'))),
          ],
        ),
      );
}

/// What a machine that is brought in may do, in a word.
String kindWord(Set<String> can) =>
    can.contains('admit') || can.contains('open') || can.contains('manage')
        ? tr('Personal computer')
        : tr('Server');

/// When something of today or tomorrow ends: the year goes without saying.
String dayOf(DateTime? t) =>
    t == null ? '' : whenText(t.toIso8601String()).substring(5);

/// Brings a machine in: which kind it is, then the ticket it comes by.
class InviteDialog extends StatefulWidget {
  final Api api;
  const InviteDialog(this.api, {super.key});

  @override
  State<InviteDialog> createState() => _InviteDialogState();
}

class _InviteDialogState extends State<InviteDialog> {
  String? _can, _line, _error;
  bool _busy = false;
  final _at = TextEditingController();

  @override
  void dispose() {
    _at.dispose();
    super.dispose();
  }

  Future<void> _ask() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      final line = await widget.api
          .invite(_can!, _can == 'server' ? atPort(_at.text) ?? '' : '');
      if (mounted) setState(() => _line = line);
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy = false);
  }

  void _pick(String can) {
    setState(() {
      _can = can;
      _error = null;
    });
    if (can != 'server') _ask();
  }

  @override
  Widget build(BuildContext context) {
    final line = _line;
    return FormTheme(
        child: AlertDialog(
      title: Text(tr('Add a machine')),
      content: SizedBox(
        width: 580,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: line != null
                  ? _ticket(line)
                  : [
                      ..._kinds(),
                      if (_can == 'server') _address(),
                      if (_error != null)
                        Text(_error!,
                            key: const ValueKey('invite-error'),
                            style: TextStyle(
                                fontSize: 12.5,
                                height: 1.4,
                                color: context.stopped)),
                    ]),
        ),
      ),
      actions: [
        TextButton(
            onPressed: () => Navigator.pop(context),
            child: Text(line == null ? tr('Cancel') : tr('Close'))),
        if (line == null && _can == 'server')
          FilledButton(
              key: const ValueKey('invite-go'),
              onPressed: _placed ? _ask : null,
              child: Text(tr('Next'))),
      ],
    ));
  }

  /// Where a server is may be left out: it finds the others itself then.
  bool get _placed =>
      !_busy && (_at.text.trim().isEmpty || atPort(_at.text) != null);

  Widget _address() => Padding(
        padding: const EdgeInsets.only(top: 4, bottom: 12),
        child: Field(
            key: const ValueKey('invite-at'),
            controller: _at,
            autofocus: true,
            onChanged: (_) => setState(() {}),
            onFieldSubmitted: (_) => _placed ? _ask() : null,
            decoration: InputDecoration(
                isDense: true,
                labelText: tr('IP address'),
                hintText: '203.0.113.7:15300',
                helperText: tr('Optional. This machine then connects to it '
                    'there. Default port: 15300.'))),
      );

  List<Widget> _kinds() => [
        for (final (can, icon, title, about) in [
          (
            'own',
            Icons.computer_outlined,
            tr('Personal computer'),
            tr('Reaches and manages the other machines, and can add more.')
          ),
          (
            'server',
            Icons.dns_outlined,
            tr('Server'),
            tr('Relays traffic for the other machines and serves as their '
                'exit. It cannot reach them itself.')
          ),
        ]) ...[
          Material(
            color: context.board,
            shape: RoundedRectangleBorder(
                side: BorderSide(
                    color: _can == can ? context.lineColor : context.rule,
                    width: _can == can ? 2 : 1)),
            child: InkWell(
              key: ValueKey('invite:$can'),
              onTap: _busy ? null : () => _pick(can),
              child: Padding(
                padding: const EdgeInsets.fromLTRB(16, 14, 14, 14),
                child: Row(children: [
                  Icon(icon, size: 26, color: context.lineColor),
                  const SizedBox(width: 16),
                  Expanded(
                    child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(title,
                              style: TextStyle(
                                  fontSize: 15,
                                  fontWeight: FontWeight.w700,
                                  color: context.ink)),
                          const SizedBox(height: 2),
                          Text(about,
                              style: TextStyle(
                                  fontSize: 12,
                                  height: 1.4,
                                  color: context.inkSoft)),
                        ]),
                  ),
                  _busy && _can == can
                      ? const SizedBox(
                          width: 18,
                          height: 18,
                          child: CircularProgressIndicator(strokeWidth: 2))
                      : Icon(Icons.chevron_right, color: context.inkFaint),
                ]),
              ),
            ),
          ),
          const SizedBox(height: 10),
        ],
      ];

  List<Widget> _ticket(String line) {
    final server = _can == 'server';
    return [
      Ticket(
          server ? 'tsubasa-tun mesh join $_dir $line' : line,
          kindWord({if (server) 'relay' else 'open'}),
          DateTime.now().add(const Duration(days: 1))),
      const SizedBox(height: 14),
      if (server)
        Text(
            tr(
                'Run this on the server as root, then start the server '
                'with -mesh {dir}.',
                {'dir': _dir}),
            style: TextStyle(fontSize: 13, height: 1.4, color: context.ink))
      else
        Scanned(
            widget.api,
            line,
            tr('Paste it on the Machines page of the other machine, or scan '
                'the code with a phone.')),
    ];
  }

  static const _dir = '/etc/tsubasa/mesh';
}

/// An invitation, as the ticket it is: for one machine, and for today.
class Ticket extends StatelessWidget {
  static const double _stub = 150;

  final String line, kind;
  final DateTime? until;
  const Ticket(this.line, this.kind, this.until, {super.key});

  @override
  Widget build(BuildContext context) {
    final ink = context.lineColor;
    return CustomPaint(
      painter: _TicketPainter(
          ink,
          Color.alphaBlend(ink.withValues(alpha: context.isNight ? 0.16 : 0.08),
              context.board)),
      child: IntrinsicHeight(
        child: Row(children: [
          Expanded(
            child: Padding(
              padding: const EdgeInsets.fromLTRB(20, 14, 6, 14),
              child: Row(children: [
                Expanded(
                    child: SelectableText(line,
                        key: const ValueKey('ticket-line'),
                        style: mono.copyWith(color: context.ink))),
                CopyButton(line),
              ]),
            ),
          ),
          SizedBox(
            width: _stub,
            child: Padding(
              padding: const EdgeInsets.fromLTRB(16, 14, 14, 14),
              child: Column(
                  mainAxisAlignment: MainAxisAlignment.center,
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Text(kind,
                        style: TextStyle(
                            fontSize: 19,
                            height: 1.2,
                            fontWeight: heavy,
                            color: ink)),
                    const SizedBox(height: 6),
                    Text(tr('for one machine'),
                        style: TextStyle(fontSize: 12, color: context.ink)),
                    Text(tr('valid until {when}', {'when': dayOf(until)}),
                        style: TextStyle(
                            fontSize: 12,
                            color: context.ink,
                            fontFeatures: const [
                              FontFeature.tabularFigures()
                            ])),
                  ]),
            ),
          ),
        ]),
      ),
    );
  }
}

/// A line as a code for a phone's camera, beside what is to be done with it.
/// One that is too long for a code goes without.
class Scanned extends StatefulWidget {
  final Api api;
  final String line, about;
  const Scanned(this.api, this.line, this.about, {super.key});

  @override
  State<Scanned> createState() => _ScannedState();
}

class _ScannedState extends State<Scanned> {
  late final Future<Uint8List> _code = widget.api.qr(widget.line);

  @override
  Widget build(BuildContext context) => FutureBuilder(
      future: _code,
      builder: (context, code) => Row(children: [
            if (code.data case final png?) ...[
              Image.memory(png,
                  key: const ValueKey('line-code'),
                  width: 148,
                  height: 148,
                  filterQuality: FilterQuality.none),
              const SizedBox(width: 18),
            ],
            Expanded(
                child: Text(widget.about,
                    style: TextStyle(
                        fontSize: 13, height: 1.45, color: context.ink))),
          ]));
}

/// A ticket's outline, with a bite out of each edge where the stub comes off.
class _TicketPainter extends CustomPainter {
  final Color ink, paper;
  _TicketPainter(this.ink, this.paper);

  @override
  void paint(Canvas canvas, Size size) {
    const bite = 7.0;
    final at = size.width - Ticket._stub;
    final edge = Path()
      ..moveTo(0, 0)
      ..lineTo(at - bite, 0)
      ..arcToPoint(Offset(at + bite, 0),
          radius: const Radius.circular(bite), clockwise: false)
      ..lineTo(size.width, 0)
      ..lineTo(size.width, size.height)
      ..lineTo(at + bite, size.height)
      ..arcToPoint(Offset(at - bite, size.height),
          radius: const Radius.circular(bite), clockwise: false)
      ..lineTo(0, size.height)
      ..close();
    canvas.drawPath(edge, Paint()..color = paper);
    canvas.drawPath(
        edge,
        Paint()
          ..color = ink
          ..style = PaintingStyle.stroke
          ..strokeWidth = 1.2);
    for (var y = bite + 5; y < size.height - bite - 3; y += 8) {
      canvas.drawLine(
          Offset(at, y),
          Offset(at, y + 4),
          Paint()
            ..color = ink
            ..strokeWidth = 1.2);
    }
  }

  @override
  bool shouldRepaint(_TicketPainter old) =>
      old.ink != ink || old.paper != paper;
}

/// A machine of the network, changed or put out.
class MachineDialog extends StatefulWidget {
  final Api api;
  final Machines net;
  final Machine machine;
  const MachineDialog(this.api, this.net, this.machine, {super.key});

  @override
  State<MachineDialog> createState() => _MachineDialogState();
}

class _MachineDialogState extends State<MachineDialog> {
  late final Machine _m = widget.machine;
  late final _name = TextEditingController(text: _m.name);
  final _key = TextEditingController();
  late final Set<String> _can = {..._m.can};
  late List<String> _behind = _m.behind, _at = _m.at;
  bool _busy = false;
  String? _error;

  /// What it may do is not this machine's to say: that takes the network's key.
  /// Of itself a machine says its name and its address.
  late final bool _locked = !widget.net.changes(_m);
  late final bool _own = _m.id == widget.net.self;

  @override
  void dispose() {
    _name.dispose();
    _key.dispose();
    super.dispose();
  }

  static bool _same(Iterable<String> a, Iterable<String> b) =>
      a.length == b.length && a.toSet().containsAll(b);

  Map<String, Object?> get _changes => {
        if (_name.text != _m.name) 'name': _name.text,
        if (!_same(_can, _m.can)) 'can': _can.join(','),
        if (!_same(_behind, _m.behind)) 'behind': _behind,
        if (!_same(_at, _m.at)) 'at': _at,
      };

  Future<void> _do(Future<void> Function() what) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await what();
      if (mounted) Navigator.pop(context);
      return;
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy = false);
  }

  Future<void> _out() async {
    setState(() => _busy = true);
    List<(String, String)>? its;
    try {
      its = await widget.api.goWith(_m.id);
    } catch (e) {
      _error = '$e';
    }
    if (!mounted) return;
    setState(() => _busy = false);
    if (its == null) return;
    final stay = await showDialog<List<String>>(
        context: context, builder: (_) => OutDialog(_m.name, its!));
    if (stay == null || !mounted) return;
    await _do(
        () => widget.api.putOut(_m.id, stay: stay, key: _key.text.trim()));
  }

  @override
  Widget build(BuildContext context) {
    void changed() => setState(() {});
    final open = !_locked || _key.text.trim().isNotEmpty;
    final asks = _changes;
    final may = !_busy &&
        (open ||
            _own && !asks.containsKey('can') && !asks.containsKey('behind'));
    Widget part(String title, Widget child, [String? about]) => Padding(
          padding: const EdgeInsets.only(top: 18),
          child:
              Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Text(title,
                style: TextStyle(
                    fontSize: 13,
                    fontWeight: FontWeight.w700,
                    color: context.ink)),
            if (about != null)
              Padding(
                padding: const EdgeInsets.only(top: 2, bottom: 8),
                child: Text(about,
                    style: TextStyle(
                        fontSize: 12, height: 1.35, color: context.inkSoft)),
              ),
            child,
          ]),
        );
    return FormTheme(
        child: AlertDialog(
      title: Text(_m.name),
      content: SizedBox(
        width: 540,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                const SizedBox(height: 4),
                SizedBox(
                    width: 280,
                    child: NameField(_name,
                        key: const ValueKey('machine-name'), changed: changed)),
                part(
                    tr('Permissions'),
                    LayoutBuilder(
                        builder: (context, box) => Wrap(children: [
                              for (final (right, words) in [
                                ('open', tr('Reach other machines')),
                                ('relay', tr('Relay for other machines')),
                                ('leave', tr('Use other machines as exits')),
                                ('exit', tr('Be an exit for other machines')),
                                ('manage', tr('Manage other machines')),
                                ('admit', tr('Add and remove machines')),
                              ])
                                SizedBox(
                                  width: box.maxWidth / 2,
                                  child: CheckboxListTile(
                                      key: ValueKey('may:$right'),
                                      dense: true,
                                      visualDensity: VisualDensity.compact,
                                      contentPadding: EdgeInsets.zero,
                                      controlAffinity:
                                          ListTileControlAffinity.leading,
                                      value: _can.contains(right),
                                      onChanged: open
                                          ? (v) => setState(() => v ?? false
                                              ? _can.add(right)
                                              : _can.remove(right))
                                          : null,
                                      title: Text(words,
                                          style:
                                              const TextStyle(fontSize: 13))),
                                ),
                            ]))),
                part(
                    tr('Networks behind it'),
                    ListEditor(
                        key: const ValueKey('machine-behind'),
                        items: _behind,
                        hint: '192.168.1.0/24',
                        onChanged: (l) => setState(() => _behind = l)),
                    tr('Other machines reach them via this one.')),
                part(
                    tr('Public address'),
                    ListEditor(
                        key: const ValueKey('machine-at'),
                        items: _at,
                        hint: '203.0.113.7:15300',
                        onChanged: (l) => setState(() => _at = l)),
                    tr('Needed where a router forwards a port to it. A server '
                        'with a public address of its own needs none.')),
                if (_locked)
                  part(
                      tr('Network key'),
                      Field(
                          key: const ValueKey('machine-key'),
                          controller: _key,
                          obscureText: true,
                          onChanged: (_) => changed(),
                          style: mono,
                          decoration: const InputDecoration(
                              isDense: true, hintText: 'tsubasa-owner:…')),
                      _own
                          ? tr(
                              'Needed only to change its permissions or the networks '
                              'behind it.')
                          : tr(
                              'Needed because it joined before this machine.')),
                if (_error != null)
                  Padding(
                      padding: const EdgeInsets.only(top: 12),
                      child: Text(_error!,
                          key: const ValueKey('machine-error'),
                          style: TextStyle(
                              fontSize: 12.5, color: context.stopped))),
              ]),
        ),
      ),
      actions: [
        if (!_own)
          TextButton(
              key: const ValueKey('machine-out'),
              onPressed: may ? _out : null,
              style: TextButton.styleFrom(foregroundColor: context.stopped),
              child: Text(tr('Remove from network'))),
        TextButton(
            onPressed: () => Navigator.pop(context), child: Text(tr('Cancel'))),
        FilledButton(
            key: const ValueKey('machine-save'),
            onPressed: may && NameField.good(_name.text) && asks.isNotEmpty
                ? () => _do(() =>
                    widget.api.changeMachine(_m.id, _changes, _key.text.trim()))
                : null,
            child: Text(tr('Save'))),
      ],
    ));
  }
}

/// Asks whether a machine is to go, and which are to stay of [its], those that
/// would go with it, (id, name): pops with their ids.
class OutDialog extends StatefulWidget {
  final String name;
  final List<(String, String)> its;
  const OutDialog(this.name, this.its, {super.key});

  @override
  State<OutDialog> createState() => _OutDialogState();
}

class _OutDialogState extends State<OutDialog> {
  late final Set<String> _stay = {for (final (id, _) in widget.its) id};

  @override
  Widget build(BuildContext context) => AlertDialog(
        title:
            Text(tr('Remove {name} from the network?', {'name': widget.name})),
        content: SizedBox(
          width: 420,
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(
                    widget.its.isEmpty
                        ? tr(
                            'It will no longer reach the other machines. To return, it '
                            'has to be added again.')
                        : tr(
                            'It will no longer reach the other machines. It added the '
                            'machines below; those ticked stay.'),
                    style: TextStyle(
                        fontSize: 13, height: 1.45, color: context.inkSoft)),
                for (final (id, name) in widget.its)
                  CheckboxListTile(
                      key: ValueKey('stay:$name'),
                      dense: true,
                      contentPadding: EdgeInsets.zero,
                      controlAffinity: ListTileControlAffinity.leading,
                      value: _stay.contains(id),
                      onChanged: (v) => setState(
                          () => v ?? false ? _stay.add(id) : _stay.remove(id)),
                      title: Text(name)),
              ]),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: Text(tr('Cancel'))),
          FilledButton(
              key: const ValueKey('out-go'),
              onPressed: () => Navigator.pop(context, _stay.toList()),
              style: FilledButton.styleFrom(
                  backgroundColor: context.stopped,
                  foregroundColor: Colors.white),
              child: Text(tr('Remove from network'))),
        ],
      );
}

/// Under the machines: one more, the invitations that wait, and the way out of
/// it all.
class Comings extends StatefulWidget {
  final Api api;
  final Machines net;
  const Comings(this.api, this.net, {super.key});

  @override
  State<Comings> createState() => _ComingsState();
}

class _ComingsState extends State<Comings> {
  final Set<String> _ending = {};
  bool _leaving = false;
  String? _error;

  Future<void> _end(Invitation i) async {
    setState(() => _ending.add(i.id));
    try {
      await widget.api.putOut(i.id);
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _ending.remove(i.id));
  }

  Future<void> _leave() async {
    final sure = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
              title: Text(tr('Leave the network?')),
              content: SizedBox(
                  width: 380,
                  child: Text(
                      tr('This machine will need a new invitation to return.'),
                      style: const TextStyle(fontSize: 13, height: 1.45))),
              actions: [
                TextButton(
                    onPressed: () => Navigator.pop(context, false),
                    child: Text(tr('Cancel'))),
                FilledButton(
                    key: const ValueKey('leave-go'),
                    onPressed: () => Navigator.pop(context, true),
                    child: Text(tr('Leave network'))),
              ],
            ));
    if (sure != true || !mounted) return;
    setState(() => _leaving = true);
    try {
      await widget.api.leaveNetwork();
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _leaving = false);
  }

  @override
  Widget build(BuildContext context) => Padding(
        padding: const EdgeInsets.only(top: 14),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          for (final i in widget.net.invitations.where((i) => !i.guest))
            Padding(
              key: ValueKey('invited:${i.id}'),
              padding: const EdgeInsets.only(bottom: 6),
              child: Row(children: [
                Icon(Icons.confirmation_number_outlined,
                    size: 18, color: context.lineColor),
                const SizedBox(width: 8),
                Flexible(
                  child: Text(
                      '${tr('Invitation')} · ${kindWord(i.can)} · '
                      '${tr('valid until {when}', {'when': dayOf(i.until)})}',
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(fontSize: 13, color: context.ink)),
                ),
                const SizedBox(width: 6),
                if (widget.net.admits)
                  TextButton(
                      key: ValueKey('end:${i.id}'),
                      onPressed: _ending.contains(i.id) ? null : () => _end(i),
                      style: TextButton.styleFrom(
                          visualDensity: VisualDensity.compact),
                      child: Text(tr('Withdraw'))),
              ]),
            ),
          if (widget.net.invitations.any((i) => i.lost == 'routers'))
            Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Text(lostWord('routers')!,
                  style: TextStyle(
                      fontSize: 12, height: 1.4, color: context.inkSoft)),
            ),
          SizedBox(
            width: double.infinity,
            child: Wrap(
                alignment: WrapAlignment.spaceBetween,
                runSpacing: 8,
                children: [
                  Wrap(spacing: 8, runSpacing: 8, children: [
                    if (widget.net.admits)
                      FilledButton.icon(
                          key: const ValueKey('net-add'),
                          onPressed: () => showDialog<void>(
                              context: context,
                              builder: (_) => InviteDialog(widget.api)),
                          icon: const Icon(Icons.add, size: 18),
                          label: Text(tr('Add a machine'))),
                    OutlinedButton(
                        key: const ValueKey('receive'),
                        onPressed: () => showDialog<void>(
                            context: context,
                            builder: (_) => ReceiveDialog(
                                widget.api, widget.net.here!.name)),
                        child: Text(tr('Receive a share'))),
                  ]),
                  TextButton(
                      key: const ValueKey('net-leave'),
                      onPressed: _leaving ? null : _leave,
                      child: Text(tr('Leave network'))),
                ]),
          ),
          if (_error != null)
            Padding(
                padding: const EdgeInsets.only(top: 6),
                child: Text(_error!,
                    style: TextStyle(fontSize: 12.5, color: context.stopped))),
        ]),
      );
}
