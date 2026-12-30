// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The first start: a server's link, the address of a subscription or the line of
// an invitation is all yamabiko asks for, and one that is to be with machines of
// its own alone gives none. What it makes of it is a configuration nobody has to
// see.

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'editing.dart';
import 'l10n.dart';
import 'rail.dart';
import 'theme.dart';

class FirstStart extends StatefulWidget {
  /// Starts yamabiko with what was pasted, '' for no server; what it throws is
  /// shown.
  final Future<void> Function(String pasted, String home, bool withSystem)
      begin;

  /// Whether yamabiko can be started with the system from here.
  final bool canStartWithSystem;

  /// The country this machine is set to, by its code.
  final Future<String> Function() home;

  /// What is pasted already, by what the application was opened by.
  final ValueNotifier<String?>? pasted;
  const FirstStart(
      {super.key,
      required this.begin,
      required this.canStartWithSystem,
      required this.home,
      this.pasted});

  @override
  State<FirstStart> createState() => _FirstStartState();
}

class _FirstStartState extends State<FirstStart> {
  final _pasted = TextEditingController();
  final _home = TextEditingController();
  // On Windows that saves being asked for rights at every start after this one.
  late bool _withSystem = widget.canStartWithSystem && !onMac && !onLinux;
  bool _busy = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    widget.home().then((code) {
      if (mounted && _home.text.isEmpty) _home.text = code.toUpperCase();
    }).ignore();
    widget.pasted?.addListener(_given);
    WidgetsBinding.instance.addPostFrameCallback((_) => _given());
  }

  void _given() {
    final given = widget.pasted?.value;
    if (given == null || !mounted) return;
    widget.pasted!.value = null;
    setState(() => _pasted.text = given);
  }

  @override
  void dispose() {
    widget.pasted?.removeListener(_given);
    _pasted.dispose();
    _home.dispose();
    super.dispose();
  }

  Future<void> _paste() async {
    final t = (await Clipboard.getData(Clipboard.kTextPlain))?.text?.trim();
    if (t != null && t.isNotEmpty && mounted) setState(() => _pasted.text = t);
  }

  Future<void> _begin(String pasted) async {
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await widget.begin(
          pasted.trim(), _home.text.trim().toLowerCase(), _withSystem);
    } catch (e) {
      if (mounted) setState(() => _error = '$e');
    }
    if (mounted) setState(() => _busy = false);
  }

  @override
  Widget build(BuildContext context) => Center(
        child: SingleChildScrollView(
          padding: EdgeInsets.symmetric(horizontal: context.side, vertical: 28),
          child: SizedBox(
            width: 560,
            child: Ground(
              child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Field(
                      key: const ValueKey('first-link'),
                      controller: _pasted,
                      autofocus: true,
                      minLines: 2,
                      maxLines: 5,
                      enabled: !_busy,
                      onChanged: (_) => setState(() {}),
                      style: const TextStyle(fontSize: 13),
                      decoration: InputDecoration(
                          labelText: tr("A server's link, the address of a "
                              'subscription, or an invitation'),
                          hintText:
                              'tsubasa://…  /  https://…  /  tsubasa-join:…',
                          suffixIcon: IconButton(
                              tooltip: tr('Paste'),
                              icon: const Icon(Icons.content_paste, size: 18),
                              onPressed: _busy ? null : _paste)),
                    ),
                    const SizedBox(height: 18),
                    Row(children: [
                      SizedBox(
                        width: 130,
                        child: Field(
                          key: const ValueKey('first-home'),
                          controller: _home,
                          enabled: !_busy,
                          maxLength: 2,
                          textCapitalization: TextCapitalization.characters,
                          style: const TextStyle(fontSize: 13),
                          decoration: InputDecoration(
                              labelText: tr('Home country'),
                              // In the field it is too long for it.
                              floatingLabelBehavior:
                                  FloatingLabelBehavior.always,
                              counterText: ''),
                        ),
                      ),
                      const SizedBox(width: 14),
                      Expanded(
                          child: Text(tr('Its networks stay off the tunnel.'),
                              style: TextStyle(
                                  fontSize: 12, color: context.inkSoft))),
                    ]),
                    const SizedBox(height: 16),
                    Row(children: [
                      FilledButton.icon(
                          key: const ValueKey('first-begin'),
                          onPressed: _busy || _pasted.text.trim().isEmpty
                              ? null
                              : () => _begin(_pasted.text),
                          icon: _busy
                              ? const SizedBox(
                                  width: 16,
                                  height: 16,
                                  child:
                                      CircularProgressIndicator(strokeWidth: 2))
                              : const Icon(Icons.play_arrow),
                          label: Text(tr('Start service'))),
                      if (widget.canStartWithSystem) ...[
                        const SizedBox(width: 18),
                        Flexible(
                            child: WithSystem(_withSystem,
                                onChanged: _busy
                                    ? null
                                    : (v) => setState(() => _withSystem = v))),
                      ],
                    ]),
                    const SizedBox(height: 8),
                    TextButton(
                        key: const ValueKey('first-none'),
                        onPressed: _busy ? null : () => _begin(''),
                        child: Text(tr('No server: only my own machines'))),
                    if (_error != null) ...[
                      const SizedBox(height: 14),
                      SelectableText(_error!,
                          style:
                              TextStyle(fontSize: 13, color: context.stopped)),
                    ],
                  ]),
            ),
          ),
        ),
      );
}

/// Whether yamabiko is to start with the system from now on.
class WithSystem extends StatelessWidget {
  final bool value;
  final ValueChanged<bool>? onChanged;
  const WithSystem(this.value, {super.key, required this.onChanged});

  @override
  Widget build(BuildContext context) => InkWell(
        key: const ValueKey('with-system'),
        onTap: onChanged == null ? null : () => onChanged!(!value),
        child: Padding(
          padding: const EdgeInsets.only(right: 8),
          child: Row(mainAxisSize: MainAxisSize.min, children: [
            Checkbox(
                value: value,
                onChanged: onChanged == null ? null : (v) => onChanged!(v!)),
            Flexible(
              child: Text(
                  onMac || onLinux
                      ? tr('Start with {system}', {'system': system})
                      : tr(
                          'Start with {system}, and ask for rights only this once',
                          {'system': system}),
                  style: const TextStyle(fontSize: 13)),
            ),
          ]),
        ),
      );
}
