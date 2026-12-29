// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The panel's own title bar. The window has no system title bar: the bar
// across the top of the panel is what the window is moved by, and carries
// the three buttons a title bar has. On a Mac those are the system's own, which
// the window puts at the bar's left end (macos/Runner/MainFlutterWindow.swift).

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

import 'l10n.dart';
import 'theme.dart';

/// What the bar asks of the window it is in. The panel's real window answers
/// through window_manager; a test supplies its own.
class WindowControls {
  final VoidCallback minimize, toggleMaximize, close, startDrag;

  /// Whether the window fills the screen now: the middle button then offers
  /// to restore it.
  final ValueListenable<bool> maximized;

  /// Whether the system's own buttons are there, where it has some: a Mac's
  /// go while the window has a screen to itself. Null: the bar has its own.
  final ValueListenable<bool>? lights;
  const WindowControls(
      {required this.minimize,
      required this.toggleMaximize,
      required this.close,
      required this.startDrag,
      required this.maximized,
      this.lights});
}

/// The bar across the top, with what the window needs of it; [window] is null
/// where the system keeps a title bar of its own.
class TitleBar extends StatelessWidget {
  final WindowControls? window;
  final Widget child;
  const TitleBar(this.window, {super.key, required this.child});

  @override
  Widget build(BuildContext context) {
    Widget within(double left, double right, Widget child) =>
        Padding(padding: EdgeInsets.fromLTRB(left, 8, right, 4), child: child);
    final window = this.window, lights = window?.lights;
    if (window == null) return within(22, 16, child);
    return Stack(children: [
      Positioned.fill(child: WindowDragArea(window)),
      if (lights == null) ...[
        within(22, 146, child), // clear of the three buttons, 46 wide each
        Positioned(top: 0, right: 0, child: CaptionButtons(window)),
      ] else
        ValueListenableBuilder<bool>(
            valueListenable: lights,
            builder: (context, there, child) =>
                within(there ? 98 : 22, 16, child!),
            child: child),
    ]);
  }
}

/// The part of the bar that nothing else covers: dragging it moves the
/// window, and a double click fills the screen or restores the window, as on
/// a title bar. It lies under the bar's buttons, which take their own clicks.
class WindowDragArea extends StatelessWidget {
  final WindowControls window;
  const WindowDragArea(this.window, {super.key});

  @override
  Widget build(BuildContext context) => GestureDetector(
        key: const ValueKey('window-drag'),
        behavior: HitTestBehavior.opaque,
        onPanStart: (_) => window.startDrag(),
        onDoubleTap: window.toggleMaximize,
      );
}

/// Minimise, maximise or restore, close: flush in the bar's top right corner.
class CaptionButtons extends StatelessWidget {
  final WindowControls window;
  const CaptionButtons(this.window, {super.key});

  @override
  Widget build(BuildContext context) => ValueListenableBuilder<bool>(
        valueListenable: window.maximized,
        builder: (context, max, _) =>
            Row(mainAxisSize: MainAxisSize.min, children: [
          _CaptionButton(
              key: const ValueKey('window-minimize'),
              icon: Icons.remove,
              tooltip: tr('Minimise'),
              onTap: window.minimize),
          _CaptionButton(
              key: const ValueKey('window-maximize'),
              icon: max ? Icons.filter_none : Icons.crop_square,
              iconSize: max ? 13 : 15,
              tooltip: max ? tr('Restore') : tr('Maximise'),
              onTap: window.toggleMaximize),
          _CaptionButton(
              key: const ValueKey('window-close'),
              icon: Icons.close,
              tooltip: tr('Close'),
              danger: true,
              onTap: window.close),
        ]),
      );
}

class _CaptionButton extends StatefulWidget {
  final IconData icon;
  final double iconSize;
  final String tooltip;
  final bool danger;
  final VoidCallback onTap;
  const _CaptionButton(
      {super.key,
      required this.icon,
      required this.tooltip,
      required this.onTap,
      this.iconSize = 16,
      this.danger = false});

  @override
  State<_CaptionButton> createState() => _CaptionButtonState();
}

class _CaptionButtonState extends State<_CaptionButton> {
  bool _over = false;

  @override
  Widget build(BuildContext context) {
    // The close button turns the red a title bar's does; the others take a
    // wash of the ink.
    final back = !_over
        ? Colors.transparent
        : widget.danger
            ? const Color(0xFFC42B1C)
            : context.ink.withValues(alpha: 0.08);
    final fore = _over && widget.danger ? Colors.white : context.inkSoft;
    return Tooltip(
      message: widget.tooltip,
      waitDuration: const Duration(milliseconds: 700),
      child: MouseRegion(
        onEnter: (_) => setState(() => _over = true),
        onExit: (_) => setState(() => _over = false),
        child: GestureDetector(
          behavior: HitTestBehavior.opaque,
          onTap: widget.onTap,
          child: Container(
            width: 46,
            height: 32,
            color: back,
            alignment: Alignment.center,
            child: Icon(widget.icon, size: widget.iconSize, color: fore),
          ),
        ),
      ),
    );
  }
}
