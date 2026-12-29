// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// Something on one machine, given to somebody else: they are sent a line, and
// reach that and nothing more. And what others have given this machine.

import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'joining.dart';
import 'l10n.dart';
import 'machines.dart';
import 'main.dart';
import 'settingspage.dart' show FormTheme, ListEditor;
import 'theme.dart';
import 'things.dart';

/// What a person means by a port or an address, as a key has it (Grant.what):
/// 8080, udp:5353, 192.168.1.5:445. Null for what is none.
String? grantOf(String typed) {
  final t = typed.trim().toLowerCase();
  bool port(String s) => switch (int.tryParse(s)) {
        final n? => n > 0 && n < 65536,
        null => false,
      };
  if (port(t.replaceFirst(':', ''))) return ':${t.replaceFirst(':', '')}';
  if (t.startsWith('udp:')) {
    final n = t.substring(4).replaceFirst(':', '');
    return port(n) ? 'udp::$n' : null;
  }
  return atPort(t, orElse: null);
}

/// The same, as it is shown: a thing by its name where the machine's are known.
String grantName(Grant g, List<Thing>? its) {
  final port = grantPort(g.what);
  return its?.where((t) => t.known && t.port == port).firstOrNull?.name ??
      grantWords(g.what);
}

/// Asks what of [machine] is to be shared and with whom, and gives the ticket.
class ShareDialog extends StatefulWidget {
  final Api api;
  final Machines net;
  final Machine machine;
  final List<Thing> things;
  const ShareDialog(this.api, this.net, this.machine, this.things, {super.key});

  @override
  State<ShareDialog> createState() => _ShareDialogState();
}

class _ShareDialogState extends State<ShareDialog> {
  final Set<String> _picked = {};
  List<String> _typed = const [];
  bool _all = false, _busy = false;
  Machine? _to; // null: somebody new
  String? _line, _error;

  List<String> get _wrong => [
        for (final t in _typed)
          if (grantOf(t) == null) t
      ];

  Future<void> _share() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    final only = <Grant>{
      ...?_to?.only,
      for (final what in _picked.followedBy(_typed.map((t) => grantOf(t)!)))
        (of: widget.machine.name, what: what)
    }.toList();
    try {
      if (_to case final to?) {
        await widget.api.regrant(to.id, only);
        if (mounted) Navigator.pop(context);
        return;
      }
      _line = await widget.api.share(only);
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy = false);
  }

  @override
  Widget build(BuildContext context) {
    final line = _line, wrong = _wrong;
    return FormTheme(
        child: AlertDialog(
      title: Text(tr('Share from {name}', {'name': widget.machine.name})),
      content: SizedBox(
        width: 580,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: line != null ? _ticket(line) : _choice(wrong)),
        ),
      ),
      actions: [
        TextButton(
            onPressed: () => Navigator.pop(context),
            child: Text(line == null ? tr('Cancel') : tr('Close'))),
        if (line == null)
          FilledButton(
              key: const ValueKey('share-go'),
              onPressed:
                  _busy || wrong.isNotEmpty || _picked.isEmpty && _typed.isEmpty
                      ? null
                      : _share,
              child: Text(_to == null ? tr('Next') : tr('Share'))),
      ],
    ));
  }

  List<Widget> _choice(List<String> wrong) {
    final known = widget.things.where((t) => t.known);
    final others = widget.things.where((t) => !t.known).toList();
    Widget box(String what, IconData icon, String name, [String at = '']) =>
        CheckboxListTile(
            key: ValueKey('share:$what'),
            dense: true,
            visualDensity: VisualDensity.compact,
            contentPadding: EdgeInsets.zero,
            controlAffinity: ListTileControlAffinity.leading,
            value: _picked.contains(what),
            onChanged: (v) => setState(
                () => v ?? false ? _picked.add(what) : _picked.remove(what)),
            title: Row(children: [
              Icon(icon, size: 17, color: context.lineColor),
              const SizedBox(width: 9),
              Flexible(
                  child: Text(name,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(
                          fontSize: 14, fontWeight: FontWeight.w600))),
              const SizedBox(width: 9),
              Text(at, style: TextStyle(fontSize: 12, color: context.inkFaint)),
            ]));
    Widget label(String text) => Padding(
        padding: const EdgeInsets.only(top: 16, bottom: 8),
        child: Text(text,
            style: TextStyle(
                fontSize: 13,
                fontWeight: FontWeight.w700,
                color: context.ink)));
    return [
      Text(tr('Only what is ticked can be reached.'),
          style: TextStyle(fontSize: 13, color: context.inkSoft)),
      const SizedBox(height: 6),
      for (final t in known) box(':${t.port}', t.icon, t.name, '${t.port}'),
      if (widget.machine.exit)
        box('*', Icons.public, tr('Exit'), tr('internet access through it')),
      if (_all)
        for (final t in others)
          box(':${t.port}', t.icon, t.name == '${t.port}' ? '' : t.name,
              '${t.port}')
      else if (others.isNotEmpty)
        TextButton(
            key: const ValueKey('share-more'),
            onPressed: () => setState(() => _all = true),
            child: Text(tr('Other ports ({n})', {'n': others.length}))),
      label(tr('Another port or address')),
      ListEditor(
          key: const ValueKey('share-other'),
          items: _typed,
          hint: '8080 · udp:5353 · 192.168.1.5:445',
          width: 320,
          onChanged: (l) => setState(() => _typed = l)),
      if (wrong.isNotEmpty)
        Text(tr('Not a port or an address: {what}', {'what': wrong.join(', ')}),
            key: const ValueKey('share-wrong'),
            style: TextStyle(fontSize: 12.5, color: context.stopped)),
      if (widget.net.guests.isNotEmpty) ...[
        label(tr('Shared with')),
        SizedBox(
          width: 280,
          child: DropdownButtonFormField<String>(
              key: const ValueKey('share-to'),
              initialValue: '',
              items: [
                DropdownMenuItem(value: '', child: Text(tr('Someone new'))),
                for (final g in widget.net.guests)
                  DropdownMenuItem(value: g.id, child: Text(g.name)),
              ],
              onChanged: (id) => setState(() => _to =
                  widget.net.guests.where((g) => g.id == id).firstOrNull)),
        ),
      ],
      if (_error != null)
        Padding(
            padding: const EdgeInsets.only(top: 10),
            child: Text(_error!,
                key: const ValueKey('share-error'),
                style: TextStyle(fontSize: 12.5, color: context.stopped))),
    ];
  }

  List<Widget> _ticket(String line) => [
        Ticket(line, tr('Share'), DateTime.now().add(const Duration(days: 1))),
        const SizedBox(height: 14),
        Scanned(
            widget.api,
            line,
            tr('Send it to them. They paste it on the Machines page of '
                'yamabiko, or scan the code with a phone.')),
      ];
}

/// Asks for a line that somebody else has sent.
class ReceiveDialog extends StatefulWidget {
  final Api api;

  /// What this machine is called there.
  final String name;

  /// The line, where it is here already.
  final String line;
  const ReceiveDialog(this.api, this.name, {super.key, this.line = ''});

  @override
  State<ReceiveDialog> createState() => _ReceiveDialogState();
}

class _ReceiveDialogState extends State<ReceiveDialog> {
  late final _line = TextEditingController(text: widget.line);
  bool _busy = false;
  String? _error;

  @override
  void dispose() {
    _line.dispose();
    super.dispose();
  }

  Future<void> _take() async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.api.joinNetwork(_line.text.trim(), widget.name);
      if (mounted) Navigator.pop(context);
      return;
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy = false);
  }

  @override
  Widget build(BuildContext context) => FormTheme(
          child: AlertDialog(
        title: Text(tr('Receive a share')),
        content: SizedBox(
          width: 480,
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Field(
                    key: const ValueKey('receive-line'),
                    controller: _line,
                    autofocus: widget.line.isEmpty,
                    minLines: 3,
                    maxLines: 6,
                    onChanged: (_) => setState(() {}),
                    style: mono,
                    decoration: InputDecoration(
                        hintText: tr('Paste what you were sent'))),
                if (_error != null)
                  Padding(
                      padding: const EdgeInsets.only(top: 10),
                      child: Text(_error!,
                          key: const ValueKey('receive-error'),
                          style: TextStyle(
                              fontSize: 12.5, color: context.stopped))),
              ]),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: Text(tr('Cancel'))),
          FilledButton(
              key: const ValueKey('receive-go'),
              onPressed: _busy || _line.text.trim().isEmpty ? null : _take,
              child: Text(tr('Receive'))),
        ],
      ));
}

/// Those who were given something, and the tickets nobody has used yet.
class GuestBoard extends StatefulWidget {
  final Api api;
  final Machines net;

  /// What is on each machine, by its name.
  final Map<String, List<Thing>> things;
  const GuestBoard(this.api, this.net, this.things, {super.key});

  static bool any(Machines n) =>
      n.guests.isNotEmpty || n.invitations.any((i) => i.guest);

  @override
  State<GuestBoard> createState() => _GuestBoardState();
}

class _GuestBoardState extends State<GuestBoard> {
  final Set<String> _busy = {};
  String? _error;

  Future<void> _do(String id, Future<void> Function() what) async {
    setState(() {
      _busy.add(id);
      _error = null;
    });
    try {
      await what();
    } catch (e) {
      _error = '$e';
    }
    if (mounted) setState(() => _busy.remove(id));
  }

  Future<void> _stop(Machine g) async {
    final sure = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
              title: Text(tr('Stop sharing with {name}?', {'name': g.name})),
              content: Text(tr('It loses access at once.'),
                  style: const TextStyle(fontSize: 13)),
              actions: [
                TextButton(
                    onPressed: () => Navigator.pop(context, false),
                    child: Text(tr('Cancel'))),
                FilledButton(
                    key: const ValueKey('stop-go'),
                    onPressed: () => Navigator.pop(context, true),
                    style: FilledButton.styleFrom(
                        backgroundColor: context.stopped,
                        foregroundColor: Colors.white),
                    child: Text(tr('Stop sharing'))),
              ],
            ));
    if (sure ?? false) await _do(g.id, () => widget.api.putOut(g.id));
  }

  @override
  Widget build(BuildContext context) {
    final n = widget.net;
    final rows = <Widget>[
      for (final g in n.guests)
        _row(
            g.id,
            g.name,
            n.there.contains(g.id) ? '' : tr('Offline'),
            g.only,
            n.admits && g.only.length > 1
                ? (x) => _do(g.id,
                    () => widget.api.regrant(g.id, [...g.only]..remove(x)))
                : null,
            tr('Stop sharing'),
            () => _stop(g)),
      for (final i in n.invitations)
        if (i.guest)
          _row(
              i.id,
              tr('Not used yet'),
              tr('valid until {when}', {'when': dayOf(i.until)}),
              i.only,
              null,
              tr('Withdraw'),
              () => _do(i.id, () => widget.api.putOut(i.id))),
    ];
    return Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
      Container(
        decoration: BoxDecoration(
            color: context.board, border: Border.all(color: context.lineColor)),
        child: Column(children: [
          for (final (i, r) in rows.indexed) ...[
            if (i > 0) Divider(height: 1, color: context.rule),
            r,
          ],
        ]),
      ),
      if (_error != null)
        Padding(
            padding: const EdgeInsets.only(top: 6),
            child: Text(_error!,
                style: TextStyle(fontSize: 12.5, color: context.stopped))),
    ]);
  }

  Widget _row(String id, String name, String state, List<Grant> only,
          void Function(Grant)? less, String ends, VoidCallback end) =>
      Padding(
        key: ValueKey('guest:$id'),
        padding: const EdgeInsets.fromLTRB(16, 9, 8, 9),
        child: Row(children: [
          Icon(Icons.confirmation_number_outlined,
              size: 20, color: context.lineColor),
          const SizedBox(width: 14),
          Expanded(
            flex: 2,
            child:
                Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
              Text(name,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      fontSize: 14.5,
                      fontWeight: FontWeight.w700,
                      color: context.ink)),
              if (state.isNotEmpty)
                Text(state,
                    style: TextStyle(fontSize: 11.5, color: context.inkSoft)),
            ]),
          ),
          Expanded(
            flex: 5,
            child: Wrap(spacing: 6, runSpacing: 6, children: [
              for (final g in only)
                _Given('${grantName(g, widget.things[g.of])} · ${g.of}',
                    key: ValueKey('given:$id:${g.of}${g.what}'),
                    less: less == null || _busy.contains(id)
                        ? null
                        : () => less(g)),
            ]),
          ),
          if (widget.net.admits)
            TextButton(
                key: ValueKey('end:$id'),
                onPressed: _busy.contains(id) ? null : end,
                style:
                    TextButton.styleFrom(visualDensity: VisualDensity.compact),
                child: Text(ends)),
        ]),
      );
}

/// One thing that somebody has, and what takes it back.
class _Given extends StatelessWidget {
  final String text;
  final VoidCallback? less;
  const _Given(this.text, {super.key, this.less});

  @override
  Widget build(BuildContext context) => Container(
        padding: EdgeInsets.fromLTRB(8, 3, less == null ? 8 : 4, 3),
        decoration: BoxDecoration(
            border: Border.all(color: context.rule),
            borderRadius: BorderRadius.circular(3)),
        child: Row(mainAxisSize: MainAxisSize.min, children: [
          Flexible(
              child: Text(text,
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: TextStyle(
                      fontSize: 12,
                      height: 1.3,
                      fontWeight: FontWeight.w600,
                      color: context.ink))),
          if (less != null)
            InkWell(
              onTap: less,
              child: Padding(
                padding: const EdgeInsets.only(left: 5),
                child: Icon(Icons.close, size: 14, color: context.inkFaint),
              ),
            ),
        ]),
      );
}
