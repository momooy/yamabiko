// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// What a Linux desktop is told of the panel, which comes as a folder that is
// unpacked anywhere. By the file written here it is among the applications, and
// its windows and its notifications have its name and picture.

import 'dart:io';

import 'package:flutter/services.dart';

/// As the runner has it (linux/CMakeLists.txt).
const appId = 'io.github.afk-in-rl.yamabiko';

/// Puts the panel at [exe] among the user's applications, where it is not among
/// everybody's.
Future<void> introduce(String exe, {Map<String, String>? environment}) async {
  final env = environment ?? Platform.environment;
  String set(String name, String without) =>
      switch (env[name]) { final v? when v.isNotEmpty => v, _ => without };
  final file = 'applications/$appId.desktop';
  for (final d
      in set('XDG_DATA_DIRS', '/usr/local/share:/usr/share').split(':')) {
    if (await File('$d/$file').exists()) return;
  }
  final own =
      File('${set('XDG_DATA_HOME', '${env['HOME']}/.local/share')}/$file');
  final text = entry(exe);
  if (await own.exists() && await own.readAsString() == text) return;
  await own.parent.create(recursive: true);
  await own.writeAsString(text);
}

/// The file: TryExec has it out of the menus once the folder is gone.
String entry(String exe) {
  String line(String s) => s.replaceAll(r'\', r'\\');
  return '[Desktop Entry]\n'
      'Type=Application\n'
      'Name=yamabiko\n'
      'GenericName=VPN\n'
      'Exec=${line(quoted(exe))}\n'
      'TryExec=${line(exe)}\n'
      'Icon=${line('${File(exe).parent.path}/data/flutter_assets/assets/icon.png')}\n'
      'Categories=Network;\n'
      'StartupNotify=true\n';
}

/// A program's path as Exec has it.
String quoted(String exe) =>
    '"${exe.replaceAllMapped(RegExp(r'["`$\\]'), (m) => '\\${m[0]}').replaceAll('%', '%%')}"';

/// Whether the tray's icon is anywhere to be seen: GNOME by itself has no place
/// for one.
Future<bool> trayShown() async =>
    !Platform.isLinux ||
    (await const MethodChannel('tray_manager').invokeMethod<bool>('isShown') ??
        false);
