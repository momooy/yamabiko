// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The devices page: the keys other devices on the network give to use this
// machine's SOCKS5 entry, each with the address to type in or to scan. A key
// is made and revoked here without a restart (GET, POST and DELETE
// /socks/keys, GET /socks/qr).

import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';

import 'editing.dart';
import 'l10n.dart';
import 'rail.dart';
import 'theme.dart';
import 'follow.dart';

/// One device's key: its name, and the links that carry the key, one for each
/// address of this machine and each of the two protocols.
class DeviceKey {
  final String name;
  final List<String> links;
  const DeviceKey(this.name, this.links);
}

/// GET /socks/keys.
class DeviceKeys {
  /// Where the SOCKS5 entry listens; empty when there is none.
  final String listen;
  final List<DeviceKey> keys;
  final String? since; // the answer's mark
  const DeviceKeys(this.listen, this.keys, [this.since]);

  factory DeviceKeys.fromJson(Map<String, dynamic> j) => DeviceKeys(
        '${j['listen'] ?? ''}'.trim(),
        [
          for (final k in (j['keys'] as List?) ?? const [])
            DeviceKey('${(k as Map)['name'] ?? ''}',
                ((k['links'] as List?) ?? const []).map((e) => '$e').toList())
        ],
        j['since'] as String?,
      );

  bool get hasEntry => listen.isNotEmpty;

  /// Whether the entry listens on this machine alone, where no other device
  /// reaches it.
  bool get thisMachineOnly {
    final colon = listen.lastIndexOf(':');
    if (colon < 0) return false;
    final host = listen.substring(0, colon).replaceAll(RegExp(r'[\[\]]'), '');
    if (host.toLowerCase() == 'localhost') return true;
    return InternetAddress.tryParse(host)?.isLoopback ?? false;
  }
}

/// A link taken apart: socks5://NAME:KEY@HOST:PORT.
class LinkParts {
  final String scheme, user, key, host;
  final int port;
  const LinkParts(this.scheme, this.user, this.key, this.host, this.port);

  static LinkParts? parse(String link) {
    final u = Uri.tryParse(link);
    if (u == null || u.host.isEmpty || !u.hasPort) return null;
    final at = u.userInfo.indexOf(':');
    if (at < 0) return null;
    return LinkParts(u.scheme, u.userInfo.substring(0, at),
        u.userInfo.substring(at + 1), u.host, u.port);
  }

  /// The protocol as a client's settings name it.
  String get protocol => scheme == 'socks5' ? 'SOCKS5' : scheme.toUpperCase();

  /// The link with the key covered, but for the few characters that tell one
  /// key from another.
  String get covered {
    final h = host.contains(':') ? '[$host]' : host;
    return '$scheme://$user:${coverKey(key)}@$h:$port';
  }
}

/// A key with all but its first characters covered.
String coverKey(String key) =>
    key.length <= 7 ? '•' * key.length : '${key.substring(0, 7)}••••••••';

final _nameOk = RegExp(r'^[A-Za-z0-9_-]{1,64}$');

class DevicesView extends StatefulWidget {
  final Future<DeviceKeys> Function([String? since]) load;
  final Future<DeviceKeys> Function(String name) add;
  final Future<DeviceKeys> Function(String name) revoke;

  /// The [link]-th link of the key [name] as a QR code, a PNG.
  final Future<Uint8List> Function(String name, int link) qr;
  const DevicesView(
      {super.key,
      required this.load,
      required this.add,
      required this.revoke,
      required this.qr});

  @override
  State<DevicesView> createState() => _DevicesViewState();
}

class _DevicesViewState extends State<DevicesView> with Follow {
  DeviceKeys? _keys;
  String? _error;
  bool _busy = false;

  final _name = TextEditingController();
  String? _note;
  bool _noteOk = true;

  /// The key whose card is open, which of its links is shown, and whether
  /// the key itself is in plain sight.
  String? _open;
  int _link = 0;
  bool _plain = false;

  /// The codes fetched so far, by key, link number and the link's own text:
  /// a link that changes (this machine got another address) is fetched anew.
  final _codes = <String, Future<Uint8List>>{};

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  void _take(DeviceKeys k) {
    _keys = k;
    _error = null;
    if (_open != null && !k.keys.any((e) => e.name == _open)) _open = null;
    final open = k.keys.where((e) => e.name == _open).firstOrNull;
    if (open != null && _link >= open.links.length) _link = 0;
  }

  // Keys are also made on the command line, and addresses change.
  @override
  Future<String?> ask(String? since) async {
    try {
      final k = await widget.load(since);
      if (!mounted || _busy) return null;
      setState(() => _take(k));
      return k.since ?? '';
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
      return null;
    }
  }

  Future<void> _make() async {
    final name = _name.text.trim();
    if (_busy) return;
    if (!_nameOk.hasMatch(name)) {
      setState(() {
        _note = tr('A name is letters, digits, - and _: the device the key is '
            'for, such as phone or tv.');
        _noteOk = false;
      });
      return;
    }
    setState(() => _busy = true);
    try {
      final k = await widget.add(name);
      if (!mounted) return;
      setState(() {
        _take(k);
        _name.clear();
        // The new key's card opens on its code, ready to scan.
        _open = name;
        _link = 0;
        _plain = false;
        _note = tr('The key for {name} is ready to use.', {'name': name});
        _noteOk = true;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _note = '$e';
          _noteOk = false;
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<void> _revoke(String name) async {
    if (_busy) return;
    final go = await showDialog<bool>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(tr('Revoke the key of {name}?', {'name': name})),
        content: SizedBox(
          width: 400,
          child: Text((_keys?.keys.length ?? 0) == 1
              ? tr('This is the last key. With no keys, any device on this '
                  'network may use the entry without one.')
              : tr('The device is shut out within seconds. The other keys '
                  'stay as they are.')),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(c, false),
              child: Text(tr('Cancel'))),
          FilledButton(
              key: const ValueKey('confirm-revoke'),
              onPressed: () => Navigator.pop(c, true),
              child: Text(tr('Revoke'))),
        ],
      ),
    );
    if (go != true || !mounted) return;
    setState(() => _busy = true);
    try {
      final k = await widget.revoke(name);
      if (!mounted) return;
      setState(() {
        _take(k);
        _codes.removeWhere((key, _) => key.startsWith('$name\n'));
        _note = tr('The key of {name} is revoked.', {'name': name});
        _noteOk = true;
      });
    } catch (e) {
      if (mounted) {
        setState(() {
          _note = '$e';
          _noteOk = false;
        });
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Future<Uint8List> _code(DeviceKey k, int i) =>
      _codes.putIfAbsent('${k.name}\n$i\n${k.links[i]}', () {
        final f = widget.qr(k.name, i);
        // A fetch that failed is not kept: the next look asks again.
        f.then<void>((_) {}, onError: (_) {
          _codes.remove('${k.name}\n$i\n${k.links[i]}');
        });
        return f;
      });

  void _copy(String text, String note) {
    Clipboard.setData(ClipboardData(text: text));
    setState(() {
      _note = note;
      _noteOk = true;
    });
  }

  @override
  Widget build(BuildContext context) {
    final k = _keys;
    final soft = TextStyle(fontSize: 12, color: context.inkSoft);
    return ListView(
      padding: EdgeInsets.fromLTRB(context.side, 0, context.side, 28),
      children: [
        BarHeading(tr('Devices'),
            trailing: Text(
                _error != null
                    ? tr('no contact')
                    : k == null
                        ? ''
                        : !k.hasEntry
                            ? tr('no SOCKS5 entry')
                            : tr('SOCKS5 entry at {address}',
                                {'address': k.listen}),
                key: const ValueKey('devices-entry'),
                style: TextStyle(
                    fontSize: 12,
                    color:
                        _error != null ? context.stopped : context.inkSoft))),
        Text(
            tr('Phones, televisions and other machines on this network can use '
                'the tunnel through this one, by its SOCKS5 entry. With no '
                'keys, any device on the network may. Once there is a key, '
                'every device but this machine has to give one.'),
            style: soft),
        if (k != null && !k.hasEntry)
          _Notice(
              key: const ValueKey('devices-no-entry'),
              text: tr('This yamabiko runs as a network adapter and has no '
                  'SOCKS5 entry, so there is nothing for a device to connect '
                  'to. A machine that shares its tunnel runs with '
                  'socks-listen (for example 0.0.0.0:1080) in place of '
                  'tun-addr.'))
        else if (k != null && k.thisMachineOnly)
          _Notice(
              key: const ValueKey('devices-loopback'),
              text: tr(
                  'The entry listens at {address}, which only this machine '
                  'reaches. For other devices, set socks-listen to an '
                  'address the network reaches, for example 0.0.0.0:1080, '
                  'and restart.',
                  {'address': k.listen})),
        BarHeading(tr('A key for a device')),
        Row(children: [
          Expanded(
            child: Field(
              key: const ValueKey('device-name'),
              controller: _name,
              enabled: k != null,
              onFieldSubmitted: (_) => _make(),
              decoration: InputDecoration(
                  isDense: true, hintText: tr('phone, tv, laptop …')),
            ),
          ),
          const SizedBox(width: 10),
          FilledButton(
              key: const ValueKey('make-key'),
              onPressed: k == null || _busy ? null : _make,
              child: Text(tr('Make a key'))),
        ]),
        Padding(
          padding: const EdgeInsets.only(top: 8),
          child: Text(
              _note ??
                  (k != null && k.keys.isEmpty
                      ? tr('The first key closes the entry to every device '
                          'that has none.')
                      : tr('One key for each device: revoking it shuts out '
                          'that device alone.')),
              key: const ValueKey('devices-note'),
              style: TextStyle(
                  fontSize: 12,
                  color: _note != null && !_noteOk
                      ? context.stopped
                      : context.inkSoft)),
        ),
        BarHeading(tr('Keys'),
            trailing: Text(tr('{n} devices', {'n': k?.keys.length ?? 0}),
                style: soft)),
        if (k == null)
          Text(_error ?? '', style: TextStyle(color: context.inkFaint))
        else if (k.keys.isEmpty)
          Text(tr('No keys yet.'), style: TextStyle(color: context.inkFaint))
        else
          for (final key in k.keys) _card(k, key),
      ],
    );
  }

  Widget _card(DeviceKeys all, DeviceKey k) {
    final open = _open == k.name;
    return Container(
      key: ValueKey('device-${k.name}'),
      margin: const EdgeInsets.only(bottom: 10),
      decoration: BoxDecoration(
          color: context.board,
          borderRadius: BorderRadius.circular(12),
          border: Border.all(
              color: open ? context.lineColor : context.rule,
              width: open ? 1.5 : 1)),
      clipBehavior: Clip.antiAlias,
      child: Column(children: [
        InkWell(
          onTap: () => setState(() {
            _open = open ? null : k.name;
            _link = 0;
            _plain = false;
          }),
          child: Padding(
            padding: const EdgeInsets.fromLTRB(14, 8, 8, 8),
            child: Row(children: [
              // A ticket's stub: the line's colour down the card's edge.
              Container(
                  width: 6,
                  height: 30,
                  decoration: BoxDecoration(
                      color: context.lineColor,
                      borderRadius: BorderRadius.circular(3))),
              const SizedBox(width: 12),
              Icon(Icons.devices_other_outlined,
                  size: 20, color: context.inkSoft),
              const SizedBox(width: 10),
              Expanded(
                child: Text(k.name,
                    overflow: TextOverflow.ellipsis,
                    style: TextStyle(
                        fontSize: 15,
                        fontWeight: FontWeight.w700,
                        color: context.ink)),
              ),
              TextButton(
                  key: ValueKey('revoke-${k.name}'),
                  onPressed: _busy ? null : () => _revoke(k.name),
                  style: TextButton.styleFrom(foregroundColor: context.stopped),
                  child: Text(tr('Revoke'))),
              Icon(open ? Icons.expand_less : Icons.expand_more,
                  color: context.inkSoft),
              const SizedBox(width: 6),
            ]),
          ),
        ),
        AnimatedSize(
          duration: const Duration(milliseconds: 180),
          curve: Curves.easeOutCubic,
          alignment: Alignment.topCenter,
          child: open ? _opened(k) : const SizedBox(width: double.infinity),
        ),
      ]),
    );
  }

  Widget _opened(DeviceKey k) {
    final soft = TextStyle(fontSize: 12, color: context.inkSoft);
    if (k.links.isEmpty) {
      return Container(
        width: double.infinity,
        padding: const EdgeInsets.fromLTRB(16, 12, 16, 14),
        decoration:
            BoxDecoration(border: Border(top: BorderSide(color: context.rule))),
        child: Text(
            tr('There is no address to give this device yet: other devices '
                'cannot reach the entry, or this machine is not on a private '
                'network now.'),
            key: const ValueKey('device-no-links'),
            style: soft),
      );
    }
    final i = _link.clamp(0, k.links.length - 1);
    final link = k.links[i];
    final parts = LinkParts.parse(link);
    return Container(
      padding: const EdgeInsets.fromLTRB(16, 14, 16, 16),
      decoration:
          BoxDecoration(border: Border(top: BorderSide(color: context.rule))),
      child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        // The code is dark on white whatever the panel's colours: that is
        // what a camera reads.
        Container(
          width: 172,
          height: 172,
          padding: const EdgeInsets.all(6),
          decoration: BoxDecoration(
              color: Colors.white,
              borderRadius: BorderRadius.circular(10),
              border: Border.all(color: context.rule)),
          child: FutureBuilder<Uint8List>(
            key: ValueKey('code-${k.name}-$i-$link'),
            future: _code(k, i),
            builder: (c, s) {
              if (s.hasData) {
                return Image.memory(s.data!,
                    key: const ValueKey('device-code'),
                    filterQuality: FilterQuality.none,
                    fit: BoxFit.contain,
                    semanticLabel: tr('QR code'));
              }
              return Center(
                  child: s.hasError
                      ? Text(tr('no code'),
                          style: const TextStyle(
                              fontSize: 12, color: Color(0xFF777777)))
                      : const SizedBox(
                          width: 18,
                          height: 18,
                          child: CircularProgressIndicator(strokeWidth: 2)));
            },
          ),
        ),
        const SizedBox(width: 18),
        Expanded(
          child:
              Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
            Wrap(spacing: 6, runSpacing: 6, children: [
              for (var j = 0; j < k.links.length; j++)
                if (LinkParts.parse(k.links[j]) case final p?)
                  ChoiceChip(
                    key: ValueKey('link-$j'),
                    label: Text('${p.protocol} · ${p.host}'),
                    labelStyle: const TextStyle(fontSize: 12),
                    visualDensity: VisualDensity.compact,
                    selected: j == i,
                    onSelected: (_) => setState(() => _link = j),
                  ),
            ]),
            const SizedBox(height: 12),
            if (parts != null) ...[
              _field(tr('Server'), parts.host),
              _field(tr('Port'), '${parts.port}'),
              _field(tr('User name'), parts.user),
              _field(tr('Password'), _plain ? parts.key : coverKey(parts.key),
                  valueKey: const ValueKey('device-key')),
            ],
            const SizedBox(height: 10),
            Wrap(spacing: 8, runSpacing: 6, children: [
              OutlinedButton.icon(
                  key: const ValueKey('copy-link'),
                  onPressed: () => _copy(link, tr('The link is copied.')),
                  icon: const Icon(Icons.link, size: 16),
                  label: Text(tr('Copy the link'))),
              if (parts != null)
                OutlinedButton.icon(
                    key: const ValueKey('copy-key'),
                    onPressed: () => _copy(parts.key, tr('The key is copied.')),
                    icon: const Icon(Icons.key_outlined, size: 16),
                    label: Text(tr('Copy the key'))),
              TextButton.icon(
                  key: const ValueKey('show-key'),
                  onPressed: () => setState(() => _plain = !_plain),
                  icon: Icon(
                      _plain
                          ? Icons.visibility_off_outlined
                          : Icons.visibility_outlined,
                      size: 16),
                  label: Text(_plain ? tr('Hide the key') : tr('Show'))),
            ]),
            const SizedBox(height: 8),
            Text(
                tr('Scan the code with the device, or type these into its '
                    'proxy settings. The key is the password.'),
                style: soft),
          ]),
        ),
      ]),
    );
  }

  Widget _field(String label, String value, {Key? valueKey}) => Padding(
        padding: const EdgeInsets.only(bottom: 3),
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          SizedBox(
              width: 96,
              child: Text(label,
                  style: TextStyle(fontSize: 12, color: context.inkSoft))),
          Expanded(
            child: SelectableText(value,
                key: valueKey,
                style: mono.copyWith(fontSize: 13, color: context.ink)),
          ),
        ]),
      );
}

/// A note that something stands between the devices and the entry.
class _Notice extends StatelessWidget {
  final String text;
  const _Notice({super.key, required this.text});

  @override
  Widget build(BuildContext context) => Container(
        margin: const EdgeInsets.only(top: 12),
        padding: const EdgeInsets.fromLTRB(12, 10, 12, 10),
        decoration: BoxDecoration(
            color: context.late.withValues(alpha: 0.10),
            borderRadius: BorderRadius.circular(10),
            border: Border.all(color: context.late.withValues(alpha: 0.55))),
        child: Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Icon(Icons.info_outline, size: 18, color: context.late),
          const SizedBox(width: 10),
          Expanded(
              child: Text(text,
                  style: TextStyle(fontSize: 13, color: context.ink))),
        ]),
      );
}
