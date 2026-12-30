// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// How the panel looks. yamabiko and tsubasa are named for two Shinkansen
// services, and the panel is drawn the way a railway draws things for its
// passengers: white boards, one line colour, plain marks for "running",
// "delayed" and "suspended". The colour is the line's; choosing another line
// re-colours the whole panel.

import 'dart:io';

import 'package:material_ui/material_ui.dart';

import 'l10n.dart';

/// A line colour the panel can wear, named for a train service.
class Line {
  final String name;
  final String kana;
  final Color color;
  const Line(this.name, this.kana, this.color);
}

const List<Line> kLines = [
  Line('Yamabiko', 'やまびこ', Color(0xFF008803)),
  Line('Tsubasa', 'つばさ', Color(0xFF6A3D9A)),
  Line('Hayabusa', 'はやぶさ', Color(0xFF00866B)),
  Line('Komachi', 'こまち', Color(0xFFC8102E)),
  Line('Kagayaki', 'かがやき', Color(0xFF1F4E9D)),
  Line('Toki', 'とき', Color(0xFFD9457A)),
];

/// The chosen line and whether the panel is in its night colours; null: as the
/// system is.
class Look {
  final int line;
  final bool? night;
  const Look(this.line, this.night);

  Line get lineOf => kLines[line.clamp(0, kLines.length - 1)];
}

/// Persisted across launches and watched by the app, so a change re-colours the
/// running panel at once.
final ValueNotifier<Look> look = ValueNotifier<Look>(const Look(0, false));

/// The directory the panel keeps its settings in, when not the usual one: a
/// test points this at one of its own, so that it never writes over the user's.
String? settingsDir;

/// The file a setting of the panel's is kept in: under APPDATA on Windows,
/// ~/.config elsewhere.
String settingsFile(String name) {
  final env = Platform.environment;
  final sep = Platform.pathSeparator;
  final base =
      env['APPDATA'] ?? (env['HOME'] != null ? '${env['HOME']}/.config' : '.');
  return '${settingsDir ?? '$base${sep}yamabiko'}$sep$name';
}

String _lookFile() => settingsFile('look');

/// parseLook reads what saveLook wrote: "line night", two small integers, the
/// second 2 for as the system is. Anything else is the default look.
Look parseLook(String text) {
  final parts = text.trim().split(RegExp(r'\s+'));
  if (parts.length != 2) return const Look(0, false);
  final line = int.tryParse(parts[0]);
  final night = int.tryParse(parts[1]);
  if (line == null || night == null || line < 0 || line >= kLines.length) {
    return const Look(0, false);
  }
  return Look(line, night == 2 ? null : night == 1);
}

Future<void> loadLook() async {
  try {
    final f = File(_lookFile());
    if (await f.exists()) look.value = parseLook(await f.readAsString());
  } catch (_) {
    /* the default look */
  }
}

Future<void> saveLook(Look value) async {
  look.value = value;
  try {
    final f = File(_lookFile());
    await f.parent.create(recursive: true);
    final night = switch (value.night) { null => 2, true => 1, false => 0 };
    await f.writeAsString('${value.line} $night');
  } catch (_) {
    /* best effort: the look still applies to this run */
  }
}

/// The colours a board is drawn in, taken from the theme so that every widget
/// follows the line and the time of day.
extension BoardColors on BuildContext {
  ColorScheme get _scheme => Theme.of(this).colorScheme;
  bool get isNight => Theme.of(this).brightness == Brightness.dark;

  /// The line colour.
  Color get lineColor => _scheme.primary;

  /// Text, and two lighter weights of it for labels and for hints.
  Color get ink => _scheme.onSurface;
  Color get inkSoft => _scheme.onSurface.withValues(alpha: 0.64);
  Color get inkFaint => _scheme.onSurface.withValues(alpha: 0.55);

  /// A board's face, the tinted ground boards sit on, and the rule between rows.
  Color get board => _scheme.surface;
  Color get ground => _scheme.surfaceContainerLow;
  Color get rule => _scheme.outlineVariant;

  /// Running, running late, not running.
  Color get running =>
      isNight ? const Color(0xFF4CC764) : const Color(0xFF008803);
  Color get late => isNight ? const Color(0xFFF2B13A) : const Color(0xFFD98200);
  Color get stopped =>
      isNight ? const Color(0xFFFF6B57) : const Color(0xFFE5381E);
}

/// How much room the window has.
extension Room on BuildContext {
  /// A phone's, or what a window beside another is left.
  bool get narrow => MediaQuery.sizeOf(this).width < 600;

  /// What a page keeps clear at its sides.
  double get side => narrow ? 16 : 28;

  /// The width of a column that takes [width] by letters of the usual size.
  double letters(double width) => MediaQuery.textScalerOf(this).scale(width);
}

/// The fonts text falls back to, by language. Latin first; then, for the
/// characters Chinese and Japanese share, a font of the language shown, so
/// that a line is not set half in one country's letterforms and half in the
/// other's.
List<String> fontFallback(Lang l) => switch (l) {
      Lang.zh => const [
          'Segoe UI',
          '.AppleSystemUIFont',
          ..._onLinux,
          'Microsoft YaHei UI',
          'Microsoft YaHei',
          'PingFang SC',
          'Noto Sans SC',
          'Noto Sans CJK SC',
        ],
      _ => const [
          'Segoe UI',
          '.AppleSystemUIFont',
          ..._onLinux,
          'Yu Gothic UI',
          'Meiryo',
          'Hiragino Sans',
          'Noto Sans JP',
          'Noto Sans CJK JP',
        ],
    };

/// What its desktops are written in: Ubuntu's, GNOME's now and before, KDE's.
const _onLinux = [
  'Ubuntu Sans',
  'Ubuntu',
  'Adwaita Sans',
  'Cantarell',
  'Noto Sans'
];

/// The heaviest letters. Apple's Chinese and Japanese ones go no further than 600, and what the
/// engine makes of those for 800 has gaps where strokes cross.
final FontWeight heavy =
    Platform.isIOS || Platform.isMacOS ? FontWeight.w700 : FontWeight.w800;

/// What a program says or is told: every letter is as wide as the next.
const mono = TextStyle(
    fontSize: 12,
    height: 1.4,
    fontFamily: 'Consolas',
    fontFamilyFallback: [
      'Menlo',
      'Cascadia Mono',
      'DejaVu Sans Mono',
      'monospace'
    ]);

ThemeData buildTheme(Look l) {
  final line = l.lineOf.color;
  final night = l.night ?? false;
  final surface = night ? const Color(0xFF141816) : Colors.white;
  final onSurface = night ? const Color(0xFFECEFEC) : const Color(0xFF202020);
  final accent = night ? Color.lerp(line, Colors.white, 0.28)! : line;
  final ground =
      Color.alphaBlend(accent.withValues(alpha: night ? 0.10 : 0.06), surface);
  final scheme = ColorScheme.fromSeed(
          seedColor: line,
          brightness: night ? Brightness.dark : Brightness.light)
      .copyWith(
    primary: accent,
    onPrimary: night ? const Color(0xFF0B120D) : Colors.white,
    surface: surface,
    onSurface: onSurface,
    surfaceContainerLow: ground,
    surfaceContainer: ground,
    surfaceContainerHigh: ground,
    surfaceContainerHighest: ground,
    outline: night ? const Color(0xFF5B635D) : const Color(0xFFB9BFB9),
    outlineVariant: night ? const Color(0xFF2B322D) : const Color(0xFFDDDDDD),
    error: night ? const Color(0xFFFF6B57) : const Color(0xFFE5381E),
  );
  final radius = BorderRadius.circular(10);
  final field = OutlineInputBorder(
      borderRadius: radius, borderSide: BorderSide(color: scheme.outline));
  return ThemeData(
    colorScheme: scheme,
    useMaterial3: true,
    scaffoldBackgroundColor: surface,
    fontFamilyFallback: fontFallback(lang.value),
    dividerTheme:
        DividerThemeData(color: scheme.outlineVariant, thickness: 1, space: 1),
    cardTheme: CardThemeData(
      color: surface,
      elevation: 0,
      margin: EdgeInsets.zero,
      shape: RoundedRectangleBorder(
        borderRadius: BorderRadius.circular(16),
        side: BorderSide(color: scheme.outlineVariant),
      ),
    ),
    filledButtonTheme: FilledButtonThemeData(
      style: FilledButton.styleFrom(
        shape: const StadiumBorder(),
        padding: const EdgeInsets.symmetric(horizontal: 20, vertical: 12),
      ),
    ),
    outlinedButtonTheme: OutlinedButtonThemeData(
      style: OutlinedButton.styleFrom(
        shape: const StadiumBorder(),
        side: BorderSide(color: accent),
        padding: const EdgeInsets.symmetric(horizontal: 18, vertical: 12),
      ),
    ),
    textButtonTheme: TextButtonThemeData(
      style: TextButton.styleFrom(shape: const StadiumBorder()),
    ),
    inputDecorationTheme: InputDecorationTheme(
      border: field,
      enabledBorder: field,
      focusedBorder: OutlineInputBorder(
          borderRadius: radius,
          borderSide: BorderSide(color: accent, width: 2)),
      filled: true,
      fillColor: surface,
    ),
    chipTheme: ChipThemeData(
      shape: StadiumBorder(side: BorderSide(color: scheme.outlineVariant)),
      backgroundColor: surface,
      side: BorderSide(color: scheme.outlineVariant),
    ),
    dialogTheme: DialogThemeData(
      insetPadding: const EdgeInsets.symmetric(horizontal: 16, vertical: 24),
      backgroundColor: surface,
      surfaceTintColor: Colors.transparent,
      shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(20)),
    ),
    snackBarTheme: const SnackBarThemeData(behavior: SnackBarBehavior.floating),
  );
}
