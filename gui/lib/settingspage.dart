// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The settings: the configuration as a form. The file itself is one switch
// away, for whoever would rather write it.

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:material_ui/material_ui.dart';
import 'package:flutter/services.dart';

import 'editing.dart';
import 'l10n.dart';
import 'machines.dart';
import 'main.dart';
import 'phone.dart';
import 'rail.dart';
import 'rules.dart';
import 'ruletable.dart';
import 'theme.dart';

/// The sections of the form, in the order the page lists them.
enum SettingsSection { servers, routing, names, mode, wire, repair, upkeep }

/// An exit's name and address, which are edited in a row.
class Pair {
  String a, b;
  Pair(this.a, this.b);
}

/// A lane, and the servers that it is set to.
class LaneSet {
  String name;
  String called; // by the rules
  final List<String> servers;
  LaneSet(this.name, this.servers) : called = name;
}

/// A length of time as the file writes it, taken apart: "15s" is (15, "s"),
/// and so is the program's own way of writing one, "1h0m0s" for (1, "h").
/// Null for one that takes two units ("1h30m"), which is then shown as it is.
(String number, String unit)? durationParts(String written) {
  final m =
      RegExp(r'^(?:(\d+)h)?(?:(\d+)m)?(?:(\d+)s)?$').firstMatch(written.trim());
  if (written.trim() == '0') return ('0', 's');
  if (m == null || written.trim().isEmpty) return null;
  final parts = [
    for (final (i, unit) in const [(1, 'h'), (2, 'm'), (3, 's')])
      if (m.group(i) != null && int.parse(m.group(i)!) != 0) (m.group(i)!, unit)
  ];
  if (parts.length > 1) return null;
  return parts.isEmpty ? ('0', 's') : parts.single;
}

/// The window the file names, taken apart: ("auto" | "none" | "range", lo, hi).
(String mode, String lo, String hi) windowParts(String written) {
  final w = written.trim().toLowerCase();
  final m = RegExp(r'^(\d+)\s*-\s*(\d+)$').firstMatch(w);
  if (m != null) return ('range', m.group(1)!, m.group(2)!);
  return (w == 'none' ? 'none' : 'auto', '', '');
}

/// What a node is reached over and dressed as, in a few words.
String nodeSummary(Map<String, dynamic> n) {
  final look = '${n['look'] ?? ''}';
  final transport = '${n['transport'] ?? 'udp'}';
  return [
    '${n['server'] ?? ''}',
    transport,
    if (look.isNotEmpty)
      '${n['sni'] ?? ''}'.isEmpty
          ? tr('as a visit to a site')
          : tr('as a visit to {site}', {'site': n['sni']})
    else if (n['obfs'] == true)
      tr('obfuscated'),
  ].join(' · ');
}

/// What is wrong with a node's fields, or null. The core says the same of the
/// link it would write; saying it here says it before anything is sent.
String? nodeProblem(Map<String, dynamic> n) {
  final name = '${n['name'] ?? ''}'.trim();
  final server = '${n['server'] ?? ''}'.trim();
  if (name.isEmpty) return tr('A server needs a name.');
  final port = int.tryParse(server.substring(server.lastIndexOf(':') + 1));
  if (!server.contains(':') || port == null || port <= 0 || port > 65535) {
    return tr('The address is host:port, as in example.org:443.');
  }
  return null;
}

/// What there is to say of the site a visit goes to, or of several, [cut]
/// being those that the network does not let through.
String siteHelp(Object? site, Object? cut) {
  final sites = '${site ?? ''}'.split(RegExp(r'[,\s]+')).where((s) => s != '');
  return cut is List && sites.isNotEmpty && sites.every(cut.contains)
      ? tr('The network cuts this one off: another is visited.')
      : tr('Empty: chosen, and changed where the network cuts it off. Of '
          'several, with commas, one that gets through is used.');
}

/// What a session can be dressed as: one of these, since the last leaves the
/// obfuscation nothing to hide.
Map<String, String> disguises() => {
      'none': tr('None'),
      'obfs': tr('Obfuscation'),
      'look': tr('As a visit to a site'),
    };

/// What a session can go over.
Map<String, String> transports() => {
      'udp': 'UDP',
      'faketcp': tr('Fake-TCP'),
      'faketcp-auto': tr('UDP, or fake-TCP where it is faster'),
    };

/// The name a visit to a site goes by over [transport]: QUIC where it opens
/// over UDP, TLS where it opens under TCP headers.
String lookOver(String transport) => transport == 'faketcp' ? 'tls' : 'quic';

/// Whether fake-TCP goes by a driver here, which has to be fetched.
bool fakeTcpByDriver = Platform.isWindows;

/// What choosing [transport] takes, at the server and on this system; null for nothing.
String? takenBy(String transport) => transport == 'udp'
    ? null
    : [
        tr('The server has to run with -transport auto.'),
        if (fakeTcpByDriver)
          tr('It needs WinDivert\'s two files beside yamabiko.exe, and a game\'s '
              'anti-cheat may refuse its driver.')
      ].join('\n');

class SettingsView extends StatefulWidget {
  final Api api;

  /// Called when settings were written that yamabiko reads when it starts.
  final VoidCallback? onSaved;

  /// A server's link to be added, which is asked about; and what is told that
  /// it was taken from there.
  final String? link;
  final VoidCallback? onTaken;

  /// Goes to what yamabiko says, where that has no tab.
  final VoidCallback? onLog;

  /// The section to be shown, and the credit return once it is: there is room
  /// for another.
  final SettingsSection? section;
  final VoidCallback? onSection;

  /// The servers that it runs with, and the rules that failed there.
  final Exits exits;
  final Map<String, String> failed;

  /// yamabiko is a service of Windows, whose control address is its own.
  final bool service;
  final bool readOnly;
  const SettingsView(
      {super.key,
      required this.api,
      this.service = false,
      this.readOnly = false,
      this.link,
      this.onTaken,
      this.onLog,
      this.section,
      this.onSection,
      this.exits = const Exits(),
      this.failed = const {},
      this.onSaved});
  @override
  State<SettingsView> createState() => _SettingsViewState();
}

/// Something in the form that cannot be sent as it stands, and the section
/// that has it.
class _Problem implements Exception {
  final SettingsSection section;
  final String what;
  _Problem(this.section, this.what);
  @override
  String toString() => what;
}

class _SettingsViewState extends State<SettingsView> with Editing {
  /// It is this phone's own yamabiko, which has the system's adapter: what
  /// is nothing to that is left out, and what the application is set to is
  /// here too.
  late final bool _phone = onPhone && !widget.api.afar;

  final TextEditingController _raw = TextEditingController();
  String _rawRead = ''; // the file as it was read
  Map<String, dynamic> _f = {};
  Map<String, dynamic> _given = {}; // the configuration, as it was read
  String _asRead = ''; // and what the form said of it
  // Counts the reads of the configuration: a field is keyed by it, so that a
  // field shows what was read last and not what stood in it before.
  int _loads = 0;
  bool _loading = true, _saving = false, _rawMode = false, _rawLoaded = false;
  bool _rawLoading = false;
  String? _note;
  bool _noteOk = true;
  SettingsSection _section = SettingsSection.servers;

  List<Pair> _exits = [];
  List<Map<String, dynamic>> _nodes = [];
  bool _nodesAsFields = false; // the core gave the nodes taken apart
  List<String> _links = []; // links given whole, to add
  List<LaneSet> _lanes = [];
  List<Rule> _rules = []; // all of them, in their order
  String _dnsMode = 'default';
  List<String> _dnsOwn = [];
  String _windowMode = 'auto', _windowLo = '', _windowHi = '';
  String _fecTarget = '';
  bool _fecTargetTyped = false; // untouched, the file's own figure goes back
  String _password = '';
  // Number fields that hold something that is no number, by what they are.
  final Map<String, String> _notNumbers = {};

  @override
  void initState() {
    super.initState();
    _goes();
    _load().then((_) => _linked());
  }

  /// Shows the section that was asked for.
  void _goes() {
    if (widget.section case final to?) {
      _section = to;
      _rawMode = false;
      widget.onSection?.call();
    }
  }

  /// Asks about a link that came from outside.
  void _linked() {
    final link = widget.link;
    if (link == null || !mounted || _loads == 0) return;
    widget.onTaken?.call();
    setState(() {
      _rawMode = false;
      _section = SettingsSection.servers;
    });
    _pasteLinks(link);
  }

  @override
  void dispose() {
    _raw.dispose();
    super.dispose();
  }

  @override
  void didUpdateWidget(SettingsView old) {
    super.didUpdateWidget(old);
    _goes();
    if (widget.link != null && widget.link != old.link) {
      WidgetsBinding.instance.addPostFrameCallback((_) => _linked());
    }
    if (old.readOnly && !widget.readOnly && !edited) {
      _rawMode ? _enterRaw() : _load();
    }
  }

  void _tell(String note, {required bool ok}) => setState(() {
        _note = note;
        _noteOk = ok;
      });

  List<String> _strs(Object? v) =>
      ((v as List?) ?? const []).map((e) => '$e').toList();

  Map<String, dynamic> get _defaults =>
      ((_f['defaults'] as Map?) ?? const {}).cast<String, dynamic>();

  /// Reads the configuration into the form. [keepNote] leaves the line under
  /// the form saying what it says: the result of what led to this reload.
  Future<void> _load({bool keepNote = false}) async {
    if (!mounted) return;
    setState(() => _loading = true);
    try {
      final f = await widget.api.getFields();
      if (!mounted) return;
      _f = f;
      _loads++;
      _notNumbers.clear();
      _password = '';
      _exits = [
        for (final e in _strs(f['exits']))
          () {
            final (name, address) = exitParts(e);
            return address.isEmpty ? Pair('', name) : Pair(name, address);
          }()
      ];
      final specs = f['node_specs'];
      _nodesAsFields = specs is List;
      _nodes = [
        if (specs is List)
          for (final n in specs) Map<String, dynamic>.from(n as Map)
      ];
      _links = _nodesAsFields ? [] : _strs(f['nodes']);
      _lanes = [
        for (final MapEntry(:key, :value) in lanesOf(f).entries)
          LaneSet(key, value)
      ];
      _rules = rulesOf(f);
      final dns = _strs(f['dns']);
      final usual = _strs(_defaults['dns']);
      _dnsMode = dns.isEmpty
          ? (f['dns'] == null ? 'default' : 'system')
          : (usual.isNotEmpty && dns.join(',') == usual.join(',')
              ? 'default'
              : 'own');
      _dnsOwn = _dnsMode == 'own' ? dns : [];
      final (mode, lo, hi) = windowParts('${f['window'] ?? 'auto'}');
      _windowMode = mode;
      _windowLo = lo;
      _windowHi = hi;
      final target = (f['fec_target'] as num?)?.toDouble() ?? 0;
      _fecTarget = target > 0 ? _plain(target * 100) : '';
      _fecTargetTyped = false;
      _given = jsonDecode(jsonEncode(f));
      _asRead = _said;
      setState(() {
        _loading = false;
        if (!keepNote) _note = null;
      });
    } catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _note = tr('load failed: {error}', {'error': e});
        _noteOk = false;
      });
    }
  }

  /// A figure without the noughts and the rounding a double prints with.
  String _plain(double v) {
    final s = v.toStringAsFixed(6);
    return s.contains('.')
        ? s.replaceFirst(RegExp(r'0+$'), '').replaceFirst(RegExp(r'\.$'), '')
        : s;
  }

  Map<String, dynamic> _compose() {
    final out = Map<String, dynamic>.from(_f)..remove('defaults');
    if (_notNumbers.isNotEmpty) {
      final key = _notNumbers.keys.first;
      throw _Problem(_sectionOf(key),
          tr('{what} takes a whole number.', {'what': _notNumbers[key]}));
    }
    out['exits'] = [
      for (final e in _exits)
        if (e.a.trim().isNotEmpty || e.b.trim().isNotEmpty)
          () {
            if (e.a.trim().isEmpty || e.b.trim().isEmpty) {
              throw _Problem(SettingsSection.servers,
                  tr('An exit needs a name and an address.'));
            }
            return '${e.a.trim()}=${e.b.trim()}';
          }()
    ];
    if (_nodesAsFields) {
      for (final n in _nodes) {
        if (nodeProblem(n) case final p?) {
          throw _Problem(SettingsSection.servers, '${n['name']}: $p');
        }
      }
      out['node_specs'] = _nodes;
    }
    out['nodes'] = [
      for (final l in _links)
        if (l.trim().isNotEmpty) l.trim()
    ];
    if (_password.isNotEmpty) {
      out['password'] = _password;
    } else {
      out.remove('password');
    }
    // A name that is none of what yamabiko can start on is let go, and the
    // first is started on. A machine of the network is not for the form to know.
    final active = '${out['active'] ?? ''}';
    if (!_startable.contains(active) && insideExit(active) == null) {
      out['active'] = '';
    }
    final lanes = <String, List<String>>{};
    for (final l in _lanes) {
      if (l.name.trim().isEmpty && l.servers.isEmpty) continue;
      if (l.name.trim().isEmpty || l.servers.isEmpty) {
        throw _Problem(
            SettingsSection.routing, tr('A lane needs a name and a server.'));
      }
      lanes[l.name.trim()] = l.servers;
    }
    if (lanes.isEmpty) {
      out.remove('lanes');
    } else {
      out['lanes'] = lanesFrom(lanes);
    }
    out['route_rules'] = linesFrom(_rules);
    out['dns'] = switch (_dnsMode) {
      'system' => <String>[],
      'own' => _dnsOwn,
      _ => null,
    };
    if (_dnsMode == 'own' && _dnsOwn.isEmpty) {
      throw _Problem(SettingsSection.routing,
          tr('Name the resolvers the adapter is to have, or choose the usual ones.'));
    }
    if (_windowMode == 'range') {
      final lo = int.tryParse(_windowLo.trim()),
          hi = int.tryParse(_windowHi.trim());
      if (lo == null || hi == null || lo > hi) {
        throw _Problem(SettingsSection.wire,
            tr('The sizes dropped are two numbers, the smaller first.'));
      }
      out['window'] = '$lo-$hi';
    } else {
      out['window'] = _windowMode;
    }
    if (_fecTargetTyped) {
      if (_fecTarget.trim().isEmpty) {
        out['fec_target'] = 0;
      } else {
        final pct = double.tryParse(_fecTarget.trim());
        if (pct == null || pct <= 0 || pct >= 100) {
          throw _Problem(SettingsSection.repair,
              tr('The loss to be left is a percentage, such as 0.1.'));
        }
        out['fec_target'] = pct / 100;
      }
    }
    return out;
  }

  @override
  bool get edited => _rawEdited || _formEdited;

  bool get _rawEdited => _rawLoaded && _raw.text != _rawRead;

  bool get _formEdited => _loads > 0 && _said != _asRead;

  /// What the form says, to be compared with what it said when it was read.
  String get _said {
    try {
      return jsonEncode(_compose());
    } on _Problem catch (p) {
      return p.what;
    }
  }

  SettingsSection _sectionOf(String key) => switch (key) {
        'tun_mtu' => SettingsSection.mode,
        'fec_gen' || 'fec_min' => SettingsSection.repair,
        _ => SettingsSection.wire,
      };

  Future<void> _save() async {
    final Map<String, dynamic> out;
    try {
      out = _compose();
    } on _Problem catch (p) {
      setState(() {
        _section = p.section;
        _note = p.what;
        _noteOk = false;
      });
      return;
    }
    // What was written is read again: links given whole come back as
    // servers, and a password set is no longer in the form.
    await _write(() async {
      final sent = withChanges(
          await widget.api.getFields()
            ..remove('defaults'),
          read: _given,
          edited: out);
      final note = await widget.api.saveFields(sent, anew: true);
      // What the next save is compared with, should it not be read again.
      _given = sent;
      _asRead = _said;
      return note;
    }, reload: true);
  }

  Future<void> _saveRaw() async {
    if (!_rawLoaded || _rawLoading || _saving) return;
    final text = _raw.text;
    await _write(() async {
      // The whole file is written: not over what was saved since it was read.
      if (await widget.api.getRaw() != _rawRead) {
        throw tr('The file was changed elsewhere since it was read here. '
            'Reload it first.');
      }
      final note = await widget.api.saveRaw(text);
      _rawRead = text;
      return note;
    });
  }

  Future<void> _write(Future<String> Function() send,
      {bool reload = false}) async {
    setState(() => _saving = true);
    try {
      final note = await send();
      if (!widget.api.afar) widget.onSaved?.call();
      if (!mounted) return;
      _tell(saidOfSave(note), ok: true);
      if (reload) await _load(keepNote: true);
    } catch (e) {
      if (!mounted) return;
      _tell(ruleAndWhy('$e'), ok: false);
    } finally {
      if (mounted) setState(() => _saving = false);
    }
  }

  Future<void> _enterRaw() async {
    if (_rawLoading || _saving) return;
    setState(() {
      _rawMode = true;
      _rawLoaded = false;
      _rawLoading = true;
      _note = null;
    });
    try {
      final raw = await widget.api.getRaw();
      if (!mounted) return;
      _raw.text = _rawRead = raw;
      setState(() => _rawLoaded = true);
    } catch (e) {
      if (!mounted) return;
      _tell(tr('load failed: {error}', {'error': e}), ok: false);
    } finally {
      if (mounted) setState(() => _rawLoading = false);
    }
  }

  Future<void> _importSub() async {
    // What the configuration remembers of its subscription, if it has one.
    final known = (_f['sub_url'] ?? '').toString();
    final count = ((_f['sub_nodes'] as List?) ?? const []).length;
    final updated = whenText((_f['sub_updated'] ?? '').toString());
    final ctrl = TextEditingController(text: known);
    final url = await showDialog<String>(
      context: context,
      builder: (c) => AlertDialog(
        title: Text(tr('Subscription')),
        content: SizedBox(
          width: 460,
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Field(
                  key: const ValueKey('sub-url'),
                  controller: ctrl,
                  autofocus: known.isEmpty,
                  decoration: InputDecoration(
                      labelText: tr('Address'),
                      hintText: tr('https://… a list of tsubasa:// nodes')),
                ),
                const SizedBox(height: 12),
                if (known.isNotEmpty)
                  Text(
                      count == 1
                          ? tr('1 node from it, last fetched {when}',
                              {'when': updated})
                          : tr('{n} nodes from it, last fetched {when}',
                              {'n': count, 'when': updated}),
                      key: const ValueKey('sub-state'),
                      style: TextStyle(fontSize: 13, color: c.ink)),
                const SizedBox(height: 6),
                Text(
                    tr('Fetching replaces the nodes this subscription gave '
                        'before with the ones it gives now. Nodes added by hand '
                        'stay.'),
                    style: TextStyle(fontSize: 12, color: c.inkSoft)),
              ]),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(c), child: Text(tr('Cancel'))),
          FilledButton(
              onPressed: () => Navigator.pop(c, ctrl.text.trim()),
              child: Text(known.isEmpty ? tr('Fetch') : tr('Update'))),
        ],
      ),
    );
    ctrl.dispose();
    if (!mounted) return;
    if (url == null || url.isEmpty) return;
    _tell(tr('fetching the subscription…'), ok: true);
    try {
      final res = await widget.api.importSubscription(url);
      widget.onSaved?.call();
      if (!mounted) return;
      _tell(res.isEmpty ? tr('fetched') : res, ok: true);
      await _load(keepNote: true);
    } catch (e) {
      if (mounted) {
        _tell(
            tr('the subscription could not be fetched: {error}', {'error': e}),
            ok: false);
      }
    }
  }

  Future<void> _testNodes() async {
    _tell(tr('testing nodes…'), ok: true);
    try {
      final res = await widget.api.testNodes();
      if (!mounted) return;
      await showDialog<void>(
        context: context,
        builder: (c) => AlertDialog(
          title: Text(tr('Service status')),
          content: SizedBox(
            width: 360,
            child: res.isEmpty
                ? Text(tr('no nodes configured'))
                : Column(
                    mainAxisSize: MainAxisSize.min,
                    children: res.map((e) {
                      final n = (e as Map).cast<String, dynamic>();
                      final ok = (n['ok'] ?? false) as bool;
                      return ListTile(
                        dense: true,
                        leading: ServiceMark(
                            ok ? Service.normal : Service.suspended,
                            size: 20),
                        title: Text('${n['name'] ?? n['server']}'),
                        trailing: Text(
                            ok ? '${n['rtt_ms']} ms' : tr('no answer'),
                            style: const TextStyle(fontSize: 12)),
                      );
                    }).toList(),
                  ),
          ),
          actions: [
            TextButton(
                onPressed: () => Navigator.pop(c), child: Text(tr('Close'))),
          ],
        ),
      );
      if (mounted) setState(() => _note = null);
    } catch (e) {
      if (mounted) {
        _tell(tr('node test failed: {error}', {'error': e}), ok: false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final busy = _loading || _saving || _rawLoading, narrow = context.narrow;
    final reload = busy ? null : (_rawMode ? _enterRaw : _load);
    // A form that was never read has nothing to send: saved, it would write a
    // file of its blanks over the real one.
    final save =
        busy || widget.readOnly || (_rawMode ? !_rawLoaded : _loads == 0)
            ? null
            : (_rawMode ? _saveRaw : _save);
    return Keys(
      save: save,
      child: Padding(
        padding: EdgeInsets.fromLTRB(context.side, 18, context.side, 16),
        child: Column(crossAxisAlignment: CrossAxisAlignment.start, children: [
          Row(children: [
            // The file as it is written is not for another machine: one that
            // does not come up with it would be out of reach.
            if (!widget.api.afar)
              SegmentedButton<bool>(
                showSelectedIcon: !narrow,
                segments: [
                  ButtonSegment(
                      value: false,
                      label: Text(tr('Form')),
                      icon: narrow ? null : const Icon(Icons.tune)),
                  ButtonSegment(
                      value: true,
                      label: Text(narrow ? 'TOML' : tr('Raw TOML')),
                      icon: narrow ? null : const Icon(Icons.code)),
                ],
                selected: {_rawMode},
                onSelectionChanged: (_saving || _rawLoading)
                    ? null
                    : (s) {
                        // Each side is read again, but for one with changes
                        // of its own.
                        setState(() => _rawMode = s.first);
                        if (_rawMode && !_rawEdited) _enterRaw();
                        if (!_rawMode && !_formEdited) _load();
                      },
              ),
            const Spacer(),
            if (!_phone) // its file is this application's alone
              MediaQuery.sizeOf(context).width < 700
                  ? IconButton(
                      tooltip: tr('Reload'),
                      onPressed: reload,
                      icon: const Icon(Icons.refresh, size: 20))
                  : TextButton.icon(
                      onPressed: reload,
                      icon: const Icon(Icons.refresh, size: 18),
                      label: Text(tr('Reload'))),
            const SizedBox(width: 8),
            FilledButton.icon(
              onPressed: save,
              icon: _saving
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2))
                  : const Icon(Icons.save, size: 18),
              label: Text(tr('Save')),
            ),
          ]),
          const SizedBox(height: 12),
          Expanded(child: _rawMode ? _rawEditor() : _form()),
          if (_note != null) ...[
            const SizedBox(height: 10),
            Row(children: [
              Icon(_noteOk ? Icons.check_circle : Icons.error,
                  size: 16, color: _noteOk ? context.running : context.stopped),
              const SizedBox(width: 6),
              Expanded(
                  child: Text(_note!,
                      key: const ValueKey('settings-note'),
                      style: TextStyle(
                          fontSize: 12,
                          color: _noteOk ? context.inkSoft : context.stopped))),
            ]),
          ],
        ]),
      ),
    );
  }

  Widget _rawEditor() => Card(
        child: !_rawLoaded
            ? Center(
                child: _rawLoading
                    ? const CircularProgressIndicator()
                    : TextButton(
                        onPressed: _enterRaw,
                        child: Text(tr('Retry loading config'))))
            : Padding(
                padding: const EdgeInsets.all(12),
                child: Field(
                  controller: _raw,
                  readOnly: widget.readOnly,
                  expands: true,
                  maxLines: null,
                  style: mono.copyWith(fontSize: 13),
                  decoration: const InputDecoration.collapsed(
                      hintText: '# yamabiko.toml'),
                ),
              ),
      );

  (IconData, String) _sectionLook(SettingsSection s) => switch (s) {
        SettingsSection.servers => (Icons.dns_outlined, tr('Servers')),
        SettingsSection.routing => (Icons.alt_route, tr('Routing')),
        SettingsSection.names => (Icons.sell_outlined, tr('Names')),
        SettingsSection.mode => (
            Icons.lan_outlined,
            _phone ? tr('Tunnel') : tr('Adapter or proxy')
          ),
        SettingsSection.wire => (Icons.cable_outlined, tr('Wire')),
        SettingsSection.repair => (Icons.healing_outlined, tr('Loss repair')),
        SettingsSection.upkeep => (Icons.build_outlined, tr('Upkeep')),
      };

  Widget _form() {
    // Read again after a save, the form stays as it is until the answer.
    if (_loading && _loads == 0) {
      return const Center(child: CircularProgressIndicator());
    }
    return FormTheme(child: _sections());
  }

  // A settings column reads best at a width a line of help fits: wider, and a
  // row is a label at one edge and a switch at the other.
  static const double _widest = 860;

  Widget _sections() {
    return LayoutBuilder(builder: (context, box) {
      final wide = box.maxWidth >= 760;
      final groups = Align(
        alignment: Alignment.topLeft,
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: _widest),
          child: ReadOnly(
            on: widget.readOnly,
            child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: switch (_section) {
                  SettingsSection.servers => _servers(),
                  SettingsSection.routing => _routing(),
                  SettingsSection.names => _names(),
                  SettingsSection.mode => _mode(),
                  SettingsSection.wire => _wire(),
                  SettingsSection.repair => _repair(),
                  SettingsSection.upkeep => _upkeep(),
                }),
          ),
        ),
      );
      final body =
          CustomScrollView(key: ValueKey('section:${_section.name}'), slivers: [
        if (_section == SettingsSection.routing)
          SliverConstrainedCrossAxis(maxExtent: _widest, sliver: _table()),
        SliverToBoxAdapter(child: groups),
        const SliverToBoxAdapter(child: SizedBox(height: 12)),
      ]);
      if (!wide) {
        return Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              Wrap(spacing: 6, runSpacing: 6, children: [
                for (final s in SettingsSection.values)
                  ChoiceChip(
                    key: ValueKey('to:${s.name}'),
                    showCheckmark: false, // it would move those after it
                    label: Text(_sectionLook(s).$2),
                    selected: s == _section,
                    onSelected: (_) => setState(() => _section = s),
                  ),
              ]),
              const SizedBox(height: 4),
              Expanded(child: body),
            ]);
      }
      return Row(crossAxisAlignment: CrossAxisAlignment.start, children: [
        SizedBox(
          width: 196,
          child: SingleChildScrollView(
            child: Column(children: [
              for (final s in SettingsSection.values) _sectionTile(s),
            ]),
          ),
        ),
        const SizedBox(width: 24),
        Expanded(child: body),
      ]);
    });
  }

  Widget _sectionTile(SettingsSection s) {
    final (icon, title) = _sectionLook(s);
    final on = s == _section;
    return Padding(
      padding: const EdgeInsets.only(bottom: 2),
      child: Material(
        color: on ? context.ground : Colors.transparent,
        borderRadius: BorderRadius.circular(10),
        child: InkWell(
          key: ValueKey('to:${s.name}'),
          borderRadius: BorderRadius.circular(10),
          onTap: () => setState(() => _section = s),
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 10),
            child: Row(children: [
              Icon(icon,
                  size: 18, color: on ? context.lineColor : context.inkSoft),
              const SizedBox(width: 10),
              Expanded(
                  child: Text(title,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: TextStyle(
                          fontSize: 13,
                          fontWeight: on ? FontWeight.w700 : FontWeight.w400,
                          color: on ? context.ink : context.inkSoft))),
            ]),
          ),
        ),
      ),
    );
  }

  void _set(String key, Object? value) => setState(() => _f[key] = value);

  Widget _switch(String key, String label, String? help,
          {bool whenAbsent = false}) =>
      Setting(
          label: label,
          help: help,
          control: Switch(
              key: ValueKey('set:$key'),
              value: (_f[key] as bool?) ?? whenAbsent,
              onChanged: (v) => _set(key, v)));

  Widget _dropdown(
          String now, Map<String, String> options, ValueChanged<String> set,
          {Key? key, double width = 280}) =>
      SizedBox(
        width: width,
        child: DropdownButtonFormField<String>(
          key: key,
          isExpanded: true,
          initialValue: now,
          decoration: const InputDecoration(isDense: true),
          items: [
            // What the file says now is offered whatever it is, so that it
            // can be shown.
            for (final o in {...options.keys, now})
              DropdownMenuItem(
                  value: o,
                  child: Text(options[o] ?? o, overflow: TextOverflow.ellipsis))
          ],
          onChanged: (v) => set(v!),
        ),
      );

  Widget _choice(
          String key, String label, String? help, Map<String, String> options,
          {String? whenAbsent}) =>
      Setting(
          label: label,
          help: help,
          control: _dropdown('${_f[key] ?? whenAbsent ?? options.keys.first}',
              options, (v) => _set(key, v),
              key: ValueKey('set:$key#$_loads')));

  Widget _text(String key, String label, String? help, {String hint = ''}) =>
      Setting(
          label: label,
          help: help,
          control: SizedBox(
            width: 260,
            child: Field(
              key: ValueKey('set:$key#$_loads'),
              initialValue: '${_f[key] ?? ''}',
              decoration: InputDecoration(isDense: true, hintText: hint),
              onChanged: (v) => _f[key] = v.trim(),
            ),
          ));

  Widget _figure(String key, String initial, ValueChanged<String> onChanged,
          {String unit = '', double width = 140, TextInputType? keyboard}) =>
      SizedBox(
        width: width,
        child: Field(
          key: ValueKey('set:$key#$_loads'),
          initialValue: initial,
          keyboardType: keyboard,
          textAlign: TextAlign.right,
          decoration: InputDecoration(
              isDense: true, suffixText: unit.isEmpty ? null : unit),
          onChanged: onChanged,
        ),
      );

  Widget _number(String key, String label, String? help, {String unit = ''}) =>
      Setting(
          label: label,
          help: help,
          control: _figure(key, '${_f[key] ?? ''}', (v) {
            final n = int.tryParse(v.trim());
            if (n == null) {
              _notNumbers[key] = label;
            } else {
              _notNumbers.remove(key);
              _f[key] = n;
            }
          }, unit: unit, keyboard: TextInputType.number));

  /// [child], so wide; on a narrow page as wide as what is beside it.
  Widget _wide(double width, Widget child) => context.narrow
      ? Expanded(child: child)
      : SizedBox(width: width, child: child);

  Widget _remove(VoidCallback onPressed) => IconButton(
      tooltip: tr('Remove'),
      icon: const Icon(Icons.close, size: 18),
      onPressed: onPressed);

  Widget _addButton(String key, String label, VoidCallback onPressed) =>
      Padding(
        padding: const EdgeInsets.fromLTRB(8, 4, 8, 4),
        child: Align(
          alignment: Alignment.centerLeft,
          child: TextButton.icon(
              key: ValueKey(key),
              onPressed: onPressed,
              icon: const Icon(Icons.add, size: 18),
              label: Text(label)),
        ),
      );

  Widget _duration(String key, String label, String help,
          {String whenEmpty = ''}) =>
      Setting(
          label: label,
          help: help,
          control: DurationField(
            key: ValueKey('set:$key#$_loads'),
            written: '${_f[key] ?? ''}',
            whenEmpty: whenEmpty,
            onChanged: (v) => _f[key] = v,
          ));

  /// A row that leads on.
  Widget _to(String key, String label, VoidCallback onTap) => InkWell(
      key: ValueKey('open:$key'),
      onTap: onTap,
      child: Setting(
          label: label,
          control: Icon(Icons.chevron_right, color: context.inkSoft)));

  /// A list under a key of the fields. One that is absent stays absent until
  /// something is put in it, and is absent again when the last is taken out:
  /// the program's own list holds then, which [whenAbsent] shows.
  Widget _list(String key, String label, String help,
      {String hint = '', List<String> whenAbsent = const []}) {
    final items = _f[key] == null ? null : _strs(_f[key]);
    return Setting(
        label: label,
        help: help,
        below: ListEditor(
          key: ValueKey('set:$key'),
          items: items ?? const [],
          hint: hint,
          whenEmpty: whenAbsent.isEmpty
              ? null
              : tr('As it is: {list}', {'list': whenAbsent.join(', ')}),
          onChanged: (l) => setState(() {
            if (l.isEmpty) {
              _f.remove(key);
            } else {
              _f[key] = l;
            }
          }),
        ));
  }

  // What yamabiko can start on: with servers, links pasted in among them, a
  // server; without, an exit.
  List<String> get _startable =>
      _hasServers ? _nodeNames : [for (final e in _exits) e.a.trim()];

  bool get _hasServers =>
      _nodes.isNotEmpty || _links.any((l) => l.trim().isNotEmpty);

  String get _startsOn {
    final active = '${_f['active'] ?? ''}'.trim();
    final names = _startable;
    if (names.contains(active) || insideExit(active) != null) return active;
    return names.isEmpty ? '' : names.first;
  }

  Widget _startMark(String name) {
    final on = name.isNotEmpty && name == _startsOn;
    return IconButton(
      tooltip: on ? tr('yamabiko starts on this one') : tr('Start on this one'),
      visualDensity: VisualDensity.compact,
      icon: Icon(on ? Icons.radio_button_checked : Icons.radio_button_unchecked,
          size: 20, color: on ? context.lineColor : context.inkFaint),
      onPressed: name.isEmpty ? null : () => _set('active', name),
    );
  }

  Future<void> _editNode([int? at]) async {
    final spec = await showDialog<Map<String, dynamic>>(
        context: context,
        builder: (c) => NodeDialog(
                initial: at == null ? null : _nodes[at],
                cut: _f['look_cut'],
                taken: {
                  for (var i = 0; i < _nodes.length; i++)
                    if (i != at) '${_nodes[i]['name']}'
                }));
    if (spec == null || !mounted) return;
    setState(() {
      if (at == null) {
        _nodes.add(spec);
      } else {
        // Whatever names the node keeps naming it.
        final was = '${_nodes[at]['name']}', now = '${spec['name']}';
        if (was != now) {
          if ('${_f['active'] ?? ''}' == was) _f['active'] = now;
          for (final l in _lanes) {
            if (l.servers.indexOf(was) case final i when i >= 0) {
              l.servers[i] = now;
            }
          }
          _rename(was, now);
        }
        _nodes[at] = spec;
      }
    });
  }

  Future<void> _pasteLinks([String given = '']) async {
    final text = await showDialog<String>(
        context: context, builder: (c) => LinksDialog(given));
    if (text == null || !mounted) return;
    setState(() {
      for (final l in text.split('\n')) {
        if (l.trim().isNotEmpty && !_links.contains(l.trim())) {
          _links.add(l.trim());
        }
      }
    });
  }

  List<Widget> _servers() {
    final fromSub = _strs(_f['sub_nodes']).toSet();
    final written = _strs(_f['nodes']);
    return [
      Group(
        title: tr('Servers'),
        note: _proxyMode
            ? tr('As a proxy yamabiko does not go by servers yet: it goes by '
                'the exits below. Servers are for the adapter.')
            : tr('yamabiko starts on the one marked; the Service page '
                'moves between them.'),
        trailing: [
          TextButton.icon(
              onPressed: _saving ? null : _importSub,
              icon: context.narrow
                  ? null
                  : const Icon(Icons.cloud_download_outlined, size: 18),
              label: Text(tr('Subscription'))),
          TextButton.icon(
              onPressed: _saving ? null : _testNodes,
              icon: context.narrow
                  ? null
                  : const Icon(Icons.speed_outlined, size: 18),
              label: Text(tr('Test'))),
        ],
        children: [
          for (var i = 0; i < _nodes.length; i++)
            Padding(
              key: ValueKey('node:${_nodes[i]['name']}'),
              padding: const EdgeInsets.fromLTRB(6, 6, 8, 6),
              child: Row(children: [
                _startMark('${_nodes[i]['name']}'),
                const SizedBox(width: 4),
                Expanded(
                    child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                      Text('${_nodes[i]['name']}',
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style: TextStyle(
                              fontSize: 14,
                              fontWeight: FontWeight.w700,
                              color: context.ink)),
                      const SizedBox(height: 2),
                      Text(
                          [
                            nodeSummary(_nodes[i]),
                            // A node as the file has it, from the
                            // subscription's own list.
                            if (written.length == _nodes.length &&
                                fromSub.contains(written[i]))
                              tr('from the subscription'),
                          ].join(' · '),
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style:
                              TextStyle(fontSize: 12, color: context.inkSoft)),
                    ])),
                IconButton(
                    tooltip: tr('Edit'),
                    icon: const Icon(Icons.edit_outlined, size: 18),
                    onPressed: () => _editNode(i)),
                _remove(() => setState(() => _nodes.removeAt(i))),
              ]),
            ),
          if (_nodesAsFields)
            for (final l in _links)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 6, 8, 6),
                child: Row(children: [
                  Icon(Icons.link, size: 18, color: context.inkFaint),
                  const SizedBox(width: 10),
                  Expanded(
                      child: Text(l,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                          style:
                              TextStyle(fontSize: 12, color: context.inkSoft))),
                  Text(tr('added when saved'),
                      style: TextStyle(fontSize: 11, color: context.inkFaint)),
                  _remove(() => setState(() => _links.remove(l))),
                ]),
              ),
          if (!_nodesAsFields)
            Padding(
              padding: const EdgeInsets.all(12),
              child: Field(
                key: ValueKey('links-as-text#$_loads'),
                initialValue: _links.join('\n'),
                minLines: 2,
                maxLines: 6,
                decoration: InputDecoration(
                    isDense: true,
                    hintText: tr('tsubasa://… one link to a line')),
                onChanged: (v) => _links = v.split('\n'),
              ),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(8, 4, 8, 4),
            child: Wrap(children: [
              if (_nodesAsFields) ...[
                TextButton.icon(
                    key: const ValueKey('add-node'),
                    onPressed: () => _editNode(),
                    icon: const Icon(Icons.add, size: 18),
                    label: Text(tr('Add a server'))),
                TextButton.icon(
                    key: const ValueKey('add-links'),
                    onPressed: () => _pasteLinks(),
                    icon: const Icon(Icons.link, size: 18),
                    label: Text(tr('Add by link'))),
              ],
            ]),
          ),
        ],
      ),
      Group(
        title: tr('Exits that share one password'),
        note: !_proxyMode &&
                (_nodes.isNotEmpty || _links.any((l) => l.trim().isNotEmpty))
            ? tr('With servers above, these are not used.')
            : tr('The plain way: a name and an address each, with the '
                'password below and the transport of the Wire section.'),
        children: [
          for (final e in _exits)
            Padding(
              key: ObjectKey(e),
              padding: const EdgeInsets.fromLTRB(6, 6, 8, 6),
              child: Row(children: [
                _startMark(e.a.trim()),
                const SizedBox(width: 4),
                _wide(
                  180,
                  Field(
                    initialValue: e.a,
                    decoration:
                        InputDecoration(isDense: true, hintText: tr('name')),
                    onChanged: (v) => setState(() {
                      // The exit yamabiko starts on is that exit still.
                      if ('${_f['active'] ?? ''}' == e.a.trim() &&
                          e.a.trim().isNotEmpty) {
                        _f['active'] = v.trim();
                      }
                      e.a = v;
                    }),
                  ),
                ),
                const SizedBox(width: 10),
                Expanded(
                  child: Field(
                    initialValue: e.b,
                    decoration: const InputDecoration(
                        isDense: true, hintText: 'example.org:15300'),
                    onChanged: (v) => e.b = v,
                  ),
                ),
                _remove(() => setState(() => _exits.remove(e))),
              ]),
            ),
          _addButton('add-exit', tr('Add an exit'),
              () => setState(() => _exits.add(Pair('', '')))),
          Setting(
              label: tr('Password'),
              help: _f['has_password'] == true
                  ? tr('One is set. It is not shown; type another to change '
                      'it.')
                  : tr('None is set. Exits need it, and a server whose link '
                      'carries none.'),
              control: SizedBox(
                width: 260,
                child: Field(
                  key: ValueKey('set:password#$_loads'),
                  obscureText: true,
                  decoration: InputDecoration(
                      isDense: true,
                      hintText: _f['has_password'] == true
                          ? tr('unchanged')
                          : tr('the pre-shared key')),
                  onChanged: (v) => _password = v,
                ),
              )),
        ],
      ),
    ];
  }

  List<String> get _nodeNames => [for (final n in _nodes) '${n['name']}'];

  /// The rules that end in [was], a lane's name or a server's, end in [now].
  void _rename(String was, String now) {
    for (final r in _rules) {
      if (r.way.toLowerCase() == was.toLowerCase()) r.way = now;
    }
  }

  /// All rules, in their order.
  Widget _table() {
    final asks = _defaults['kinds'] is List && !_proxyMode && !widget.readOnly;
    final home = '${_f['domestic'] ?? ''}'.toLowerCase();
    return RuleTable(
        rules: _rules,
        home: home == 'none' || _proxyMode || !kindsOf(_f).contains('country')
            ? ''
            : home,
        choices: RuleChoices(kinds: [
          for (final k in kindsOf(_f))
            if (k != 'device' || _f['gateway_enabled'] == true) k
        ], lanes: [
          for (final l in _lanes)
            if (l.name.trim().isNotEmpty) l.name.trim()
        ], servers: [
          ..._nodeNames,
          // A machine of the network may take what others send out.
          for (final e in widget.exits.all)
            if (insideExit(e) != null) e
        ], first: asksFirst(_f), exits: widget.exits),
        failed: widget.failed,
        readOnly: widget.readOnly,
        gateway: _f['gateway_enabled'] == true,
        changed: () => setState(() {}),
        programs: _running,
        // On a phone it is asked by the rules in force: those here are the
        // application's to keep.
        attempt: !asks
            ? null
            : (trial) =>
                widget.api.tryRoute(trial.query, _phone ? null : _compose()),
        check: (rule, was) async =>
            asks && !_phone ? await _against(rule, was) : null);
  }

  /// What the core has against the table with [rule] in it. Any connection does
  /// for the driver: it is the table that is looked at.
  Future<String?> _against(Rule rule, Rule? was) async {
    final rules = [..._rules];
    was == null ? putRule(rules, rule) : rules[rules.indexOf(was)] = rule;
    try {
      final f = _compose()..['route_rules'] = linesFrom(rules);
      await widget.api.tryRoute({'name': 'example.com'}, f);
    } on Refused catch (e) {
      // It may be another that it does not take: that is said at the save.
      final (line, _) = fault(e.why);
      final said = Rule.parse(line);
      return said.kind == rule.kind && said.what == rule.what ||
              line.isEmpty && e.why.contains('"${rule.way}"')
          ? e.why
          : null;
    } catch (_) {/* nobody can say: the save does */}
    return null;
  }

  Future<List<String>> _running() => widget.api.connections().then(
      (all) => {for (final c in all) '${(c as Map)['app'] ?? ''}'}
          .where((p) => p.isNotEmpty && programRules(_rules, p).isEmpty)
          .toList()
        ..sort(),
      onError: (_) => <String>[]);

  /// A lane: its name, and its servers. One is changed by choosing another in
  /// its place; of several the lane goes by the nearest.
  Widget _lane(LaneSet lane) {
    Widget choice(String key, Widget child, ValueChanged<String> set) =>
        PopupMenuButton<String>(
            key: ValueKey(key),
            tooltip: tr('a server'),
            onSelected: (v) => setState(() => set(v)),
            itemBuilder: (_) => [
                  for (final n in _nodeNames)
                    if (!lane.servers.contains(n))
                      PopupMenuItem(value: n, child: Text(n))
                ],
            child: child);
    return Padding(
      key: ObjectKey(lane),
      padding: const EdgeInsets.fromLTRB(14, 6, 8, 6),
      child: Row(children: [
        _wide(
          200,
          Field(
            initialValue: lane.name,
            decoration: InputDecoration(isDense: true, hintText: tr('name')),
            onChanged: (v) => setState(() {
              // The rules that name it go on naming it, but not while what is
              // typed is another lane's name.
              final now = v.trim();
              if (now.isNotEmpty &&
                  !_lanes.any((l) => l != lane && l.name.trim() == now)) {
                _rename(lane.called, now);
                lane.called = now;
              }
              lane.name = v;
            }),
          ),
        ),
        const SizedBox(width: 10),
        Icon(Icons.arrow_forward, size: 16, color: context.inkFaint),
        const SizedBox(width: 10),
        Expanded(
          child: Wrap(
              spacing: 6,
              runSpacing: 6,
              crossAxisAlignment: WrapCrossAlignment.center,
              children: [
                for (final (i, s) in lane.servers.indexed)
                  choice(
                      'lane-node:${lane.name}:$s',
                      Chip(
                          label: Text(const Exits().words(s)),
                          onDeleted: () =>
                              setState(() => lane.servers.removeAt(i))),
                      (v) => lane.servers[i] = v),
                choice(
                    'lane-add:${lane.name}',
                    Padding(
                        padding: const EdgeInsets.all(8),
                        child: lane.servers.isEmpty
                            ? Text(tr('a server'),
                                style: TextStyle(color: context.lineColor))
                            : Icon(Icons.add,
                                size: 18, color: context.inkSoft)),
                    lane.servers.add),
              ]),
        ),
        _remove(() => setState(() => _lanes.remove(lane))),
      ]),
    );
  }

  List<Widget> _routing() => [
        Group(
            title: tr('Lanes'),
            note: _phone
                ? tr('A name for a server that rules go by, or for the nearest '
                    'of several.')
                : tr('A name for a server that rules go by, or for the nearest '
                    'of several. It needs servers and the adapter.'),
            children: [
              for (final l in _lanes) _lane(l),
              _addButton('add-lane', tr('Add a lane'),
                  () => setState(() => _lanes.add(LaneSet('', [])))),
            ]),
        Group(title: tr('What stays off the tunnel'), children: [
          _choice(
              'domestic',
              tr('Home country'),
              tr('The networks registered to it are kept off the tunnel, and '
                  'names are sorted as for a client there.'),
              {
                'none': tr('None'),
                for (final c in _strs(_defaults['countries']))
                  c: c.toUpperCase()
              },
              whenAbsent: 'cn'),
          _choice(
              'route_ipv6',
              tr('IPv6'),
              tr('Refused, applications fall back to IPv4 and nothing goes '
                  'round the tunnel; left alone, IPv6 goes out as it would '
                  'without yamabiko. Through the tunnel, this machine needs '
                  'an IPv6 address after its IPv4 one, in the network the '
                  'server gives its clients, and what goes direct goes by '
                  'IPv4.'),
              {
                'block': tr('Refused while the tunnel is up'),
                'direct': tr('Left to the network'),
                'tunnel': tr('Through the tunnel'),
              },
              whenAbsent: 'block'),
          _list('direct', tr('Networks that go direct as well'),
              tr('A home network or an office, for example.'),
              hint: '192.168.0.0/16'),
        ]),
        Group(title: tr('Lists'), children: [
          _duration(
              'route_refresh',
              tr('Lists at an address are fetched again after'),
              tr('A rule may name a list by its https address. A copy is '
                  'kept, and fetched again once it is this old. 0 fetches a '
                  'list once and keeps it.'),
              whenEmpty: '${_defaults['route_refresh'] ?? ''}'),
          if (_defaults['route_geosite'] case final String from)
            _text('route_geosite', tr('Categories are from'), null, hint: from),
        ]),
        Group(
            title:
                _phone ? tr('Who is asked') : tr('Resolvers for the adapter'),
            children: [
              Setting(
                  label: tr('Where names are asked'),
                  help: _phone
                      ? null
                      : tr(
                          'With resolvers of its own, the adapter asks through '
                          'the tunnel.'),
                  control: _dropdown(
                      _dnsMode,
                      {
                        'default': tr('The usual ones'),
                        'own': tr('These'),
                        'system': tr('The system\'s, left as they are'),
                      },
                      (v) => setState(() => _dnsMode = v),
                      key: ValueKey('set:dns-mode#$_loads'),
                      width: 260),
                  below: switch (_dnsMode) {
                    'own' => ListEditor(
                        key: const ValueKey('set:dns'),
                        items: _dnsOwn,
                        hint: '1.1.1.1',
                        onChanged: (l) => setState(() => _dnsOwn = l),
                      ),
                    'default' when _strs(_defaults['dns']).isNotEmpty => Text(
                        _strs(_defaults['dns']).join(', '),
                        style:
                            TextStyle(fontSize: 12, color: context.inkFaint)),
                    _ => null,
                  }),
            ]),
      ];

  List<Widget> _names() => [
        Group(
            title: tr('Sorting names'),
            note: _phone ? null : tr('With the adapter only.'),
            children: [
              _switch('names_enabled', tr('Sort names'),
                  tr('Off: by address alone.'),
                  whenAbsent: true),
              _switch(
                  'names_auto',
                  tr('Sort names that no rule covers'),
                  tr('A probe through the tunnel asks what a client on a '
                      'domestic network would be told, and the name goes '
                      'direct where the answer is domestic.'),
                  whenAbsent: true),
              _switch(
                  'names_remember',
                  tr('Keep what probes found'),
                  tr('Across restarts, encrypted for this user alone. Turned '
                      'off, what was kept is deleted.'),
                  whenAbsent: true),
              _switch(
                  'names_at_once',
                  tr('Do not wait for new names'),
                  tr('One not asked for in the last hour is answered at once, '
                      'by an address that stands for it until its own is here. '
                      'The first visit to a site is a round trip sooner. The '
                      'server has to be as new as this.'),
                  whenAbsent: true),
            ]),
        Group(title: tr('Who is asked'), children: [
          _list(
              'names_domestic',
              tr('Resolvers for names that go direct'),
              tr('Asked outside the tunnel. An address, or an https:// '
                  'address to ask over HTTPS.'),
              hint: '223.5.5.5',
              whenAbsent: _strs(_defaults['names_domestic'])),
          _list(
              'names_probe',
              tr('Resolvers for probes'),
              tr('Asked through the tunnel. They must honour the '
                  'client-subnet option. An https:// address is asked over '
                  'HTTPS, and is written with an address for its host.'),
              hint: '8.8.8.8',
              whenAbsent: _strs(_defaults['names_probe'])),
          _text(
              'names_subnet',
              tr('The network a probe asks for'),
              tr('A domestic network, /16 to /24: the probe asks what a '
                  'client there would be told.'),
              hint: '${_defaults['names_subnet'] ?? ''}'),
          _duration(
              'names_serve_stale',
              tr('Answers kept past their time'),
              tr('An answer through the tunnel is given again this long '
                  'after it ran out, while a new one is fetched. 0 keeps '
                  'none.'),
              whenEmpty: '${_defaults['names_serve_stale'] ?? ''}'),
        ]),
      ];

  bool get _proxyMode => proxyMode(_f);

  List<Widget> _mode() => [
        if (!_phone)
          Group(title: tr('How this machine uses the tunnel'), children: [
            Setting(
                label: tr('Mode'),
                help: _proxyMode
                    ? tr('A SOCKS5 and HTTP proxy: what is pointed at it goes '
                        'through the tunnel, the rest does not. No '
                        'administrator rights.')
                    : tr('A network adapter: everything on this machine goes '
                        'through the tunnel but what the routing keeps direct. '
                        'Needs administrator rights.'),
                control: SegmentedButton<bool>(
                  key: const ValueKey('set:mode'),
                  showSelectedIcon: false,
                  segments: [
                    ButtonSegment(value: false, label: Text(tr('Adapter'))),
                    ButtonSegment(value: true, label: Text(tr('Proxy'))),
                  ],
                  selected: {_proxyMode},
                  onSelectionChanged: (s) => setState(() {
                    // What is set for either waits while it is the other.
                    _f['mode'] = s.first ? 'proxy' : 'adapter';
                    if (s.first &&
                        '${_f['socks_listen'] ?? ''}'.trim().isEmpty) {
                      _loads++; // the address field shows what is set here
                      _f['socks_listen'] = '127.0.0.1:1080';
                    }
                  }),
                ),
                below: _proxyMode && _nodes.isNotEmpty
                    ? Text(
                        tr('As a proxy yamabiko does not go by servers yet: it '
                            'needs an exit that shares the password, and the '
                            'servers have to be taken out before this is '
                            'saved.'),
                        key: const ValueKey('proxy-needs-exits'),
                        style: TextStyle(fontSize: 12, color: context.late))
                    : null),
          ]),
        if (_proxyMode) ...[
          Group(title: tr('The proxy'), children: [
            _text(
                'socks_listen',
                tr('Listens at'),
                tr('127.0.0.1 serves this machine alone. 0.0.0.0 serves the '
                    'devices on its private networks too: the Devices page '
                    'gives each a key.'),
                hint: '127.0.0.1:1080'),
            _text('apps_smart_dns', tr('Where names are asked'),
                tr('Asked through the tunnel.'),
                hint: '1.1.1.1'),
            _list('socks_allow', tr('Networks served beside the private ones'),
                tr('Beyond the private networks a key is always asked.'),
                hint: '100.64.0.0/10'),
            _list('socks_no_key', tr('Devices that need no key'),
                tr('For what cannot give one: a television, a console.'),
                hint: '192.168.1.50'),
          ]),
        ] else ...[
          Group(title: tr('My machines'), children: [
            _switch(
                'mesh_find',
                tr('Find each other without a server'),
                tr('Where no machine can be reached directly, their addresses '
                    'are exchanged, encrypted, through the public table of '
                    'BitTorrent (DHT).'),
                whenAbsent: true),
          ]),
          Group(title: _phone ? tr('Tunnel') : tr('The adapter'), children: [
            _text(
                'tun_addr',
                tr('Address'),
                tr('This machine\'s address inside the tunnel, with its '
                    'network. Each client of an exit has its own. With IPv6 '
                    'through the tunnel, its IPv6 address follows after a '
                    'comma: 10.9.0.2/24,fd09::2/64.'),
                hint: '10.9.0.2/24'),
            _switch(
                'let_in',
                tr('Let connections in'),
                tr('From the other clients of a server that lets its clients '
                    'reach each other. Off, nothing at the server\'s side can '
                    'open a connection to this machine.')),
            if (!_phone) _text('tun', tr('Name'), null, hint: 'yamabiko0'),
            _number(
                'tun_mtu',
                tr('Largest packet'),
                tr('The adapter\'s MTU: what an application\'s packet may '
                    'measure before the tunnel wraps it.'),
                unit: 'B'),
          ]),
          if (!_phone)
            Group(
                title: tr('Gateway for the devices at home'),
                note: tr('On Linux. A device that takes this machine as its '
                    'gateway is carried as this machine\'s own traffic is.'),
                children: [
                  _switch(
                      'gateway_enabled',
                      tr('Carry the traffic of devices that route through this '
                          'machine'),
                      tr('Set the device\'s gateway and DNS server to this '
                          'machine\'s address, by hand or in the router.')),
                  _list(
                      'gateway_lan',
                      tr('Their networks'),
                      tr('Left empty: the private networks this machine is '
                          'on.'),
                      hint: '192.168.1.0/24'),
                ]),
        ],
        Group(
            title: tr('Streams'),
            note: tr('For an exit that takes streams. Others are served as '
                'packets whatever is set here.'),
            children: [
              _switch(
                  'streams_tcp',
                  tr('TCP as streams'),
                  tr('A TCP connection ends here and the exit opens its own, '
                      'the long way carried by the stream layer. Off, it '
                      'goes as packets through the tunnel.'),
                  whenAbsent: true),
              _switch(
                  'streams_udp',
                  tr('UDP as datagrams on streams'),
                  tr('For an exit that cannot forward UDP itself. As fast as '
                      'without, but games and calls rarely connect straight '
                      'to the other side. Needs an exit newer than 312.25.')),
              _switch(
                  'streams_http3',
                  tr('Let HTTP/3 through'),
                  tr('Off, browsers use TCP, which is faster through the '
                      'tunnel.')),
            ]),
      ];

  List<Widget> _wire() {
    final transport = '${_f['transport'] ?? 'udp'}';
    final disguise = '${_f['look'] ?? 'none'}' != 'none'
        ? 'look'
        : (_f['obfs_enabled'] == true ? 'obfs' : 'none');
    final looks = _hasServers
        ? _nodes.every((n) => '${n['look'] ?? ''}'.isNotEmpty)
        : disguise == 'look';
    void dress(String as, String over) => setState(() {
          _f['transport'] = over;
          _f['look'] = as == 'look' ? lookOver(over) : 'none';
          _f['obfs_enabled'] = as == 'obfs';
        });
    return [
      if (_hasServers)
        Group(
            title: tr('Transport and disguise'),
            note: tr('Each server has its own.'),
            trailing: [
              TextButton(
                  key: const ValueKey('to-servers'),
                  onPressed: () =>
                      setState(() => _section = SettingsSection.servers),
                  child: Text(tr('Servers'))),
            ],
            children: const [])
      else
        Group(title: tr('Transport and disguise'), children: [
          if (!_phone || transport != 'udp')
            Setting(
                label: tr('Transport'),
                help: takenBy(transport) ??
                    tr('UDP unless the path does not pass it.'),
                control: _dropdown(
                    transport, transports(), (v) => dress(disguise, v),
                    key: ValueKey('set:transport#$_loads'))),
          Setting(
              label: tr('Disguise'),
              help: tr('A server from 312.25 on follows it.'),
              control: _dropdown(
                  disguise, disguises(), (v) => dress(v, transport),
                  key: ValueKey('set:disguise#$_loads'))),
          // Only where a file says it: as it is, the connection decides.
          if (disguise == 'obfs' && '${_f['obfs_prefix'] ?? ''}'.isNotEmpty)
            _choice('obfs_prefix', tr('Each datagram begins'), null, {
              '': tr('As suits the connection'),
              'none': tr('With nothing fixed'),
              'tls': tr('As a TLS record')
            }),
          if (disguise == 'look')
            _text('look_name', tr('Site'),
                siteHelp(_f['look_name'], _f['look_cut']),
                hint: tr('Automatic')),
        ]),
      Group(title: tr('Paths and sessions'), children: [
        _number(
            'paths',
            tr('Paths'),
            tr('Each has its own source port, which routers may send another '
                'way. Traffic takes all that add speed.')),
        _duration(
            'hop',
            tr('A new session about every'),
            tr('From fresh source ports, with a handshake of its own; '
                'connections go on across it. Empty: 15 minutes for one that '
                'looks like a visit to a site, never for another. 0: never.'),
            whenEmpty: looks ? '15m' : ''),
        if (looks)
          _switch(
              'renew_flows',
              tr('When a flow is cut, go on by another'),
              tr('Some networks end each after a few dozen packets. Off, the '
                  'session is made anew.'),
              whenAbsent: true),
        _duration('keepalive', tr('Keepalive every'),
            tr('What an idle session sends so that the path keeps it.')),
        _number('mtu', tr('Largest datagram'), null, unit: 'B'),
        _text(
            'max_rate',
            tr('Upload at most'),
            tr('Your line\'s upload speed in bits a second, as 30M (k, M, '
                'G): what yamabiko sends as streams never goes faster. '
                'Empty: found as it goes.'),
            hint: '30M'),
        _text(
            'conn_window',
            tr('Connection window'),
            tr('The most yamabiko holds that applications have not read yet, '
                'as 32M (K, M, G). One download has up to half; more is faster '
                'over a long, fast path. Empty: 32M, or less under a memory '
                'limit.'),
            hint: '32M'),
      ]),
      Group(title: tr('Sizes the path drops'), children: [
        Setting(
            label: tr('Sizes to keep out of'),
            help: tr('Some paths drop datagrams of certain sizes.'),
            control: SegmentedButton<String>(
              key: const ValueKey('set:window'),
              showSelectedIcon: false,
              segments: [
                ButtonSegment(value: 'auto', label: Text(tr('Measured'))),
                ButtonSegment(value: 'none', label: Text(tr('None'))),
                ButtonSegment(value: 'range', label: Text(tr('These'))),
              ],
              selected: {_windowMode},
              onSelectionChanged: (s) => setState(() => _windowMode = s.first),
            ),
            below: _windowMode != 'range'
                ? null
                : Row(children: [
                    _figure('window-lo', _windowLo, (v) => _windowLo = v,
                        unit: 'B', width: 120),
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: 10),
                      child:
                          Text('–', style: TextStyle(color: context.inkSoft)),
                    ),
                    _figure('window-hi', _windowHi, (v) => _windowHi = v,
                        unit: 'B', width: 120),
                  ])),
        _choice(
            'policy',
            tr('A datagram of a dropped size'),
            null,
            {
              'auto': tr('Whichever costs less'),
              'padup': tr('Pad it'),
              'split': tr('Split it'),
            },
            whenAbsent: 'auto'),
        _switch(
            'calibrate',
            tr('Keep measuring'),
            tr('The sizes dropped are found at the start and followed as '
                'they change.'),
            whenAbsent: true),
        _switch('pmtu', tr('Find the largest size that passes whole'), null,
            whenAbsent: true),
        _switch('reorder', tr('Put packets back in order'),
            tr('On a path that reorders, the TCP inside resends for nothing.'),
            whenAbsent: true),
        _duration('reorder_hold', tr('Wait for a missing packet'),
            tr('Long enough for its repair to come. Empty: 40 ms.')),
        _number('reorder_depth', tr('Packets held behind a missing one'),
            tr('Past this the wait ends. Empty: 256.')),
      ]),
    ];
  }

  List<Widget> _repair() => [
        Group(
            title: tr('Repair packets'),
            note: tr('Lost packets are rebuilt from repair packets sent '
                'beside them, with no wait for a resend. Set on both ends.'),
            children: [
              _switch('fec_enabled', tr('Send repair packets'),
                  tr('As many as the loss measured calls for.')),
              _number('fec_gen', tr('Packets to a group'), null),
              _number(
                  'fec_min',
                  tr('Repairs to a group at least'),
                  tr('Sent even while nothing is lost. 0 leaves a clean path '
                      'without them.')),
              Setting(
                  label: tr('Loss to be left after repair'),
                  help: tr('Repairs are added until the loss comes under it. '
                      'Empty: the program\'s own figure.'),
                  control: _figure('fec_target', _fecTarget, (v) {
                    _fecTarget = v;
                    _fecTargetTyped = true;
                  }, unit: '%')),
              _switch('fec_harq',
                  tr('Ask again for what repair could not rebuild'), null,
                  whenAbsent: true),
            ]),
        Group(
            title: tr('Pacing'),
            note: tr('Experimental. Set on both ends.'),
            children: [
              _switch('cc_enabled', tr('Pace at the path\'s rate'),
                  tr('What the adapter carries as packets.')),
            ]),
      ];

  List<Widget> _upkeep() => [
        Group(
            title: _phone
                ? tr('This application')
                : tr('This panel and other tools'),
            children: [
              if (_phone && context.narrow) ...[
                // These are in the bar where that has the room.
                Setting(
                    label: tr('Language'),
                    control: _dropdown(
                        lang.value.name,
                        {for (final l in Lang.values) l.name: langNames[l]!},
                        (v) => saveLang(Lang.values.byName(v)),
                        key: const ValueKey('set:lang'),
                        width: 160)),
                _to('look', tr('Line colour'), () => pickLook(context)),
              ],
              if (widget.onLog case final to?) _to('log', tr('Log'), to),
              if (!_phone && !widget.service)
                _text(
                    'control',
                    tr('Control address'),
                    tr(
                        'unix:yamabiko.sock, a file beside this configuration '
                        'that only who may change it can use, or '
                        '127.0.0.1:PORT. Now: {address}.',
                        {'address': widget.api.address}),
                    hint: 'unix:yamabiko.sock'),
              if (!_phone)
                _text('metrics', tr('Metrics address'),
                    tr('Figures for Prometheus at /metrics. Empty: none.'),
                    hint: '127.0.0.1:9302'),
              _switch('verbose', tr('Say more in the log'), null),
            ]),
        Group(title: tr('On a timer'), children: [
          _duration(
              'autotune',
              tr('Choose the obfuscation\'s prefix again every'),
              tr('Both are tried and the better is kept. Needs obfuscation. '
                  'Empty: never.')),
          _duration(
              'report',
              tr('Write the path\'s figures to the log every'),
              tr('Loss, delay and what repair did, as a summary. Empty: '
                  'never.')),
        ]),
      ];
}

/// What a form is drawn in: its fields are of a size with the words beside
/// them, and a field's hint is faint enough not to be taken for what it holds.
class FormTheme extends StatelessWidget {
  final Widget child;
  const FormTheme({super.key, required this.child});

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final field = theme.textTheme.bodyLarge?.copyWith(fontSize: 14);
    return Theme(
      data: theme.copyWith(
        textTheme:
            theme.textTheme.copyWith(bodyLarge: field, titleMedium: field),
        inputDecorationTheme: theme.inputDecorationTheme.copyWith(
          isDense: true,
          contentPadding:
              const EdgeInsets.symmetric(horizontal: 12, vertical: 12),
          hintStyle: TextStyle(fontSize: 14, color: context.inkFaint),
        ),
      ),
      child: child,
    );
  }
}

/// A group of settings under a heading: what they have in common said once,
/// then each on a row of its own.
class Group extends StatelessWidget {
  final String title;
  final String? note;
  final List<Widget> trailing;
  final List<Widget> children;
  const Group(
      {super.key,
      required this.title,
      this.note,
      this.trailing = const [],
      required this.children});

  @override
  Widget build(BuildContext context) =>
      Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: [
        BarHeading(title,
            trailing: trailing.isEmpty
                ? null
                : Row(mainAxisSize: MainAxisSize.min, children: trailing)),
        if (note != null)
          Padding(
            padding: const EdgeInsets.only(bottom: 10),
            child: Text(note!,
                style: TextStyle(
                    fontSize: 12, height: 1.4, color: context.inkSoft)),
          ),
        if (children.isNotEmpty)
          Container(
            decoration: BoxDecoration(
                color: context.board,
                borderRadius: BorderRadius.circular(12),
                border: Border.all(color: context.rule)),
            clipBehavior: Clip.antiAlias,
            child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  for (var i = 0; i < children.length; i++) ...[
                    if (i > 0) const Divider(height: 1),
                    children[i],
                  ],
                ]),
          ),
      ]);
}

/// One setting: what it is and what it does on the left, its control on the
/// right; the control under the words where the page is narrow. [below] is
/// for a control too wide for the side: a list, a pair of fields.
class Setting extends StatelessWidget {
  final String label;
  final String? help;
  final Widget? control;
  final Widget? below;
  const Setting(
      {super.key, required this.label, this.help, this.control, this.below});

  @override
  Widget build(BuildContext context) {
    final words = Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        mainAxisSize: MainAxisSize.min,
        children: [
          Text(label, style: TextStyle(fontSize: 14, color: context.ink)),
          if (help != null) ...[
            const SizedBox(height: 3),
            Text(help!,
                style: TextStyle(
                    fontSize: 12, height: 1.35, color: context.inkSoft)),
          ],
        ]);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 12, 16, 12),
      child: LayoutBuilder(builder: (context, box) {
        // There is room for a switch beside the words on any page.
        final narrow =
            box.maxWidth < 520 && control is! Switch && control is! Icon;
        return Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            mainAxisSize: MainAxisSize.min,
            children: [
              if (control == null || narrow)
                words
              else
                Row(children: [
                  Expanded(child: words),
                  SizedBox(width: context.narrow ? 12 : 24),
                  control!,
                ]),
              if (control != null && narrow) ...[
                const SizedBox(height: 8),
                control!,
              ],
              if (below != null) ...[
                const SizedBox(height: 10),
                below!,
              ],
            ]);
      }),
    );
  }
}

/// A length of time as a number and its unit. One the file writes another way
/// ("1h30m") is shown and edited as it is written. Empty is a value of its
/// own: the file then names none, and [whenEmpty] is what holds.
class DurationField extends StatefulWidget {
  final String written;
  final String whenEmpty;
  final ValueChanged<String> onChanged;
  const DurationField(
      {super.key,
      required this.written,
      this.whenEmpty = '',
      required this.onChanged});

  @override
  State<DurationField> createState() => _DurationFieldState();
}

class _DurationFieldState extends State<DurationField> {
  late String _number, _unit;
  late final bool _asWritten; // not a number and a unit: edited as text

  @override
  void initState() {
    super.initState();
    final parts = durationParts(widget.written);
    _asWritten = parts == null && widget.written.trim().isNotEmpty;
    _number = parts?.$1 ?? '';
    // An empty field takes the unit of what holds when it is empty.
    _unit = parts?.$2 ?? durationParts(widget.whenEmpty)?.$2 ?? 'm';
  }

  void _say() =>
      widget.onChanged(_number.trim().isEmpty ? '' : '${_number.trim()}$_unit');

  @override
  Widget build(BuildContext context) {
    if (_asWritten) {
      return SizedBox(
        width: 200,
        child: Field(
          initialValue: widget.written,
          decoration: const InputDecoration(isDense: true),
          onChanged: (v) => widget.onChanged(v.trim()),
        ),
      );
    }
    return Row(mainAxisSize: MainAxisSize.min, children: [
      SizedBox(
        width: 84,
        child: Field(
          initialValue: _number,
          textAlign: TextAlign.right,
          keyboardType: TextInputType.number,
          inputFormatters: [FilteringTextInputFormatter.digitsOnly],
          decoration: InputDecoration(
              isDense: true, hintText: durationParts(widget.whenEmpty)?.$1),
          onChanged: (v) {
            _number = v;
            _say();
          },
        ),
      ),
      const SizedBox(width: 8),
      SizedBox(
        width: 128,
        child: DropdownButtonFormField<String>(
          isExpanded: true,
          initialValue: _unit,
          decoration: const InputDecoration(isDense: true),
          items: [
            DropdownMenuItem(value: 's', child: Text(tr('seconds'))),
            DropdownMenuItem(value: 'm', child: Text(tr('minutes'))),
            DropdownMenuItem(value: 'h', child: Text(tr('hours'))),
          ],
          onChanged: (v) {
            setState(() => _unit = v ?? _unit);
            _say();
          },
        ),
      ),
    ]);
  }
}

/// A list to add to and take from: what it holds as chips, and a field that
/// adds what is typed at Enter or at its button.
class ListEditor extends StatefulWidget {
  final List<String> items;
  final String hint;
  final String? whenEmpty;
  final double width; // of the field
  final ValueChanged<List<String>> onChanged;
  const ListEditor(
      {super.key,
      required this.items,
      this.hint = '',
      this.whenEmpty,
      this.width = 240,
      required this.onChanged});

  @override
  State<ListEditor> createState() => _ListEditorState();
}

class _ListEditorState extends State<ListEditor> {
  final TextEditingController _new = TextEditingController();

  @override
  void dispose() {
    _new.dispose();
    super.dispose();
  }

  void _add() {
    // Several at once, as they are pasted: by commas, spaces or lines.
    final given = _new.text
        .split(RegExp(r'[\s,]+'))
        .where((s) => s.isNotEmpty && !widget.items.contains(s))
        .toList();
    if (given.isEmpty) return;
    _new.clear();
    widget.onChanged([...widget.items, ...given]);
  }

  @override
  Widget build(BuildContext context) => Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          mainAxisSize: MainAxisSize.min,
          children: [
            if (widget.items.isNotEmpty)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Wrap(spacing: 6, runSpacing: 6, children: [
                  for (final item in widget.items)
                    InputChip(
                      label: Text(item, style: const TextStyle(fontSize: 13)),
                      visualDensity: VisualDensity.compact,
                      onDeleted: () =>
                          widget.onChanged([...widget.items]..remove(item)),
                    ),
                ]),
              )
            else if (widget.whenEmpty != null)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(widget.whenEmpty!,
                    style: TextStyle(fontSize: 12, color: context.inkFaint)),
              ),
            Row(mainAxisSize: MainAxisSize.min, children: [
              Flexible(
                child: SizedBox(
                  width: widget.width,
                  child: Field(
                    controller: _new,
                    decoration:
                        InputDecoration(isDense: true, hintText: widget.hint),
                    onFieldSubmitted: (_) => _add(),
                  ),
                ),
              ),
              const SizedBox(width: 8),
              IconButton(
                  tooltip: tr('Add'),
                  icon: const Icon(Icons.add, size: 20),
                  onPressed: _add),
            ]),
          ]);
}

/// Links given whole, one to a line: gives back what was typed, or nothing.
class LinksDialog extends StatefulWidget {
  /// What is there already.
  final String given;
  const LinksDialog(this.given, {super.key});

  @override
  State<LinksDialog> createState() => _LinksDialogState();
}

class _LinksDialogState extends State<LinksDialog> {
  late final _links = TextEditingController(text: widget.given);

  @override
  void dispose() {
    _links.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
        title: Text(tr('Add servers by their links')),
        content: SizedBox(
          width: 520,
          child: Field(
            key: const ValueKey('links'),
            controller: _links,
            autofocus: true,
            minLines: 3,
            maxLines: 8,
            decoration:
                InputDecoration(hintText: tr('tsubasa://… one link to a line')),
          ),
        ),
        actions: [
          TextButton(
              onPressed: () => Navigator.pop(context),
              child: Text(tr('Cancel'))),
          FilledButton(
              onPressed: () => Navigator.pop(context, _links.text),
              child: Text(tr('Add'))),
        ],
      );
}

/// A server's fields in a dialog: gives back the fields, or nothing.
class NodeDialog extends StatefulWidget {
  final Map<String, dynamic>? initial;

  /// The names the other servers have.
  final Set<String> taken;
  final Object? cut;
  const NodeDialog({super.key, this.initial, this.taken = const {}, this.cut});

  @override
  State<NodeDialog> createState() => _NodeDialogState();
}

class _NodeDialogState extends State<NodeDialog> {
  late final Map<String, dynamic> _n = {
    'name': '',
    'server': '',
    'password': '',
    'transport': 'udp',
    'obfs': true,
    'obfs_prefix': 'tls',
    'sni': '',
    'look': '',
    ...?widget.initial,
  };
  bool _shown = false;
  String? _problem;

  String get _disguise => '${_n['look']}'.isNotEmpty
      ? 'look'
      : (_n['obfs'] == true ? 'obfs' : 'none');

  void _setDisguise(String d) => setState(() {
        _n['look'] = d == 'look' ? lookOver('${_n['transport']}') : '';
        _n['obfs'] = d == 'obfs';
        _n['obfs_prefix'] = d == 'obfs' ? 'tls' : '';
      });

  void _done() {
    for (final k in ['name', 'server', 'sni']) {
      _n[k] = '${_n[k]}'.trim();
    }
    final problem = nodeProblem(_n) ??
        (widget.taken.contains(_n['name'])
            ? tr('Another server has that name.')
            : null);
    if (problem != null) {
      setState(() => _problem = problem);
      return;
    }
    Navigator.pop(context, _n);
  }

  Widget _field(String key, String label,
          {String hint = '', bool secret = false, String? helper}) =>
      Padding(
        padding: const EdgeInsets.only(bottom: 12),
        child: Field(
          key: ValueKey('node-$key'),
          initialValue: '${_n[key] ?? ''}',
          obscureText: secret && !_shown,
          decoration: InputDecoration(
              isDense: true,
              labelText: label,
              hintText: hint,
              helperText: helper,
              helperMaxLines: 2,
              suffixIcon: !secret
                  ? null
                  : IconButton(
                      tooltip: _shown ? tr('Hide') : tr('Show'),
                      icon: Icon(
                          _shown ? Icons.visibility_off : Icons.visibility,
                          size: 18),
                      onPressed: () => setState(() => _shown = !_shown))),
          onChanged: (v) => _n[key] = v,
        ),
      );

  @override
  Widget build(BuildContext context) {
    final transport = '${_n['transport']}';
    return AlertDialog(
      title: Text(widget.initial == null ? tr('Add a server') : tr('Server')),
      content: SizedBox(
        width: 460,
        child: SingleChildScrollView(
          child: Column(
              mainAxisSize: MainAxisSize.min,
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                const SizedBox(height: 4),
                _field('name', tr('Name'), hint: tr('what to call it')),
                _field('server', tr('Address'), hint: 'example.org:443'),
                _field('password', tr('Password'),
                    secret: true,
                    helper: tr('Empty: the password the exits share.')),
                if (!onPhone || transport != 'udp')
                  Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: DropdownButtonFormField<String>(
                      key: const ValueKey('node-transport'),
                      isExpanded: true,
                      initialValue: transport,
                      decoration: InputDecoration(
                          isDense: true,
                          labelText: tr('Transport'),
                          helperText: takenBy(transport),
                          helperMaxLines: 3),
                      items: [
                        for (final t in transports().entries)
                          DropdownMenuItem(value: t.key, child: Text(t.value)),
                      ],
                      onChanged: (v) {
                        _n['transport'] = v ?? transport;
                        _setDisguise(_disguise);
                      },
                    ),
                  ),
                Padding(
                  padding: const EdgeInsets.only(bottom: 12),
                  child: DropdownButtonFormField<String>(
                    key: ValueKey('node-disguise:$transport'),
                    isExpanded: true,
                    initialValue: _disguise,
                    decoration: InputDecoration(
                        isDense: true,
                        labelText: tr('Disguise'),
                        helperText: tr('A server from 312.25 on follows it.')),
                    items: [
                      for (final d in disguises().entries)
                        DropdownMenuItem(value: d.key, child: Text(d.value)),
                    ],
                    onChanged: (v) => _setDisguise(v ?? _disguise),
                  ),
                ),
                if (_disguise == 'look')
                  _field('sni', tr('Site'),
                      hint: tr('Automatic'),
                      helper: siteHelp(_n['sni'], widget.cut)),
                if (_problem != null)
                  Text(_problem!,
                      key: const ValueKey('node-problem'),
                      style: TextStyle(fontSize: 12, color: context.stopped)),
              ]),
        ),
      ),
      actions: [
        TextButton(
            onPressed: () => Navigator.pop(context), child: Text(tr('Cancel'))),
        FilledButton(
            key: const ValueKey('node-done'),
            onPressed: _done,
            child: Text(widget.initial == null ? tr('Add') : tr('Done'))),
      ],
    );
  }
}
