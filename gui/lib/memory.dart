// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import 'dart:ffi';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

/// Lets go of the memory the panel has no use for just now: what it can read again,
/// and, on Windows, every page of it. Those it does use come back as they are touched.
void giveBack() {
  rootBundle.clear();
  PaintingBinding.instance.imageCache.clear();
  try {
    if (Platform.isWindows) {
      final system = DynamicLibrary.open('kernel32.dll');
      final self = system.lookupFunction<IntPtr Function(), int Function()>(
          'GetCurrentProcess')();
      system.lookupFunction<
          Int32 Function(IntPtr, IntPtr, IntPtr),
          int Function(
              int, int, int)>('SetProcessWorkingSetSize')(self, -1, -1);
    } else if (Platform.isLinux) {
      DynamicLibrary.process()
          .lookupFunction<Int32 Function(IntPtr), int Function(int)>(
              'malloc_trim')(0);
    }
  } catch (_) {/* it keeps what it has */}
}
