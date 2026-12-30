// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What the pages with something to fill in share: what was changed and not
// saved stays while another page is looked at, a save writes what was changed
// and leaves the rest as it is by then, and the keys for finding and saving.

import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import 'rules.dart';

/// The state of a page whose changes wait for a save.
mixin Editing<T extends StatefulWidget> on State<T> {
  /// Something was changed on the page and is not saved.
  bool get edited;
}

/// What is under it is there to be looked at while [on], and not to be changed.
class ReadOnly extends StatelessWidget {
  final bool on;
  final Widget child;
  const ReadOnly({super.key, required this.on, required this.child});

  @override
  Widget build(BuildContext context) => ExcludeFocus(
      excluding: on,
      child: AbsorbPointer(
          absorbing: on, child: Opacity(opacity: on ? 0.6 : 1, child: child)));
}

/// The configuration as it is [now], with what differs between how a form was
/// [read] and what it says since ([edited]) put into it.
Map<String, dynamic> withChanges(Map<String, dynamic> now,
    {required Map<String, dynamic> read,
    required Map<String, dynamic> edited}) {
  final out = {...now};
  for (final k in {...read.keys, ...edited.keys}) {
    if (jsonEncode(read[k]) == jsonEncode(edited[k])) continue;
    if (k == 'route_rules') {
      // which other pages change too, line by line
      out[k] =
          linesWith(linesOf(now), read: linesOf(read), edited: linesOf(edited));
    } else if (edited.containsKey(k)) {
      out[k] = edited[k];
    } else {
      out.remove(k);
    }
  }
  return out;
}

/// A field. What it holds is a name, an address or a figure, which a phone is
/// not to make words of.
class Field extends TextFormField {
  Field(
      {super.key,
      super.controller,
      super.initialValue,
      super.focusNode,
      super.decoration,
      super.keyboardType,
      super.textCapitalization,
      super.style,
      super.textAlign,
      super.autofocus,
      super.readOnly,
      super.obscureText,
      super.enabled,
      super.minLines,
      super.maxLines,
      super.expands,
      super.maxLength,
      super.inputFormatters,
      super.onChanged,
      super.onFieldSubmitted})
      : super(
            autocorrect: false,
            enableSuggestions: false,
            smartDashesType: SmartDashesType.disabled,
            smartQuotesType: SmartQuotesType.disabled);
}

/// Ctrl+F (Cmd on a Mac or an iPad) goes to a page's find field, and Ctrl+S saves it.
class Keys extends StatelessWidget {
  final FocusNode? find;
  final VoidCallback? save;
  final Widget child;
  const Keys({super.key, this.find, this.save, required this.child});

  static final _apple = Platform.isMacOS || Platform.isIOS;

  @override
  Widget build(BuildContext context) {
    SingleActivator on(LogicalKeyboardKey key) =>
        SingleActivator(key, control: !_apple, meta: _apple);
    return CallbackShortcuts(
      bindings: {
        if (find case final f?) on(LogicalKeyboardKey.keyF): f.requestFocus,
        if (save case final s?) on(LogicalKeyboardKey.keyS): s,
      },
      child: Focus(autofocus: true, child: child),
    );
  }
}

/// Whether yamabiko is a proxy by the configuration [f], and has no adapter:
/// what its mode says; without it, where an address is set for one.
bool proxyMode(Map<String, dynamic> f) => switch (f['mode']) {
      'proxy' => true,
      'adapter' => false,
      _ => '${f['socks_listen'] ?? ''}'.trim().isNotEmpty,
    };
