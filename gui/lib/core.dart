// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// Starting the core from the panel. The panel and yamabiko itself are two
// programs: yamabiko owns the adapter and the routes and needs administrator
// rights for them, the panel only talks to it. When the two are installed side
// by side the panel can start yamabiko, asking the system for those rights
// where its configuration needs them. On Windows it can make it a service,
// which asks for them once; on a Mac, and on a Linux with systemd, it is one
// from the first start that needs them.

import 'dart:convert';
import 'dart:io';

/// Where yamabiko and its configuration are, if the panel can find them.
class CoreLauncher {
  final String core;
  final String config;

  /// There is no configuration at [config] yet: [begin] makes it.
  final bool first;

  /// yamabiko is a service of this system, and [config] is the service's.
  /// [core] is the one beside the panel all the same, which may be newer.
  final bool service;
  const CoreLauncher(this.core, this.config,
      {this.first = false, this.service = false});

  /// Where yamabiko (`yamabiko.exe` on Windows) and `yamabiko.toml` would be,
  /// beside the panel's own executable; `YAMABIKO_CORE` and `YAMABIKO_CONFIG`
  /// name them outright.
  ///
  /// On a Mac the panel is an application bundle, which is not a place to
  /// keep what changes: yamabiko is among the bundle's helpers
  /// (`Contents/Helpers/yamabiko`), and the configuration in the user's
  /// `Library/Application Support/yamabiko`. On Linux that is among the user's
  /// others as well, in `~/.config/yamabiko`.
  static CoreLauncher beside({
    Map<String, String>? environment,
    String? panelExecutable,
    bool? windows,
    bool? mac,
  }) {
    final env = environment ?? Platform.environment;
    final onWindows = windows ?? Platform.isWindows;
    final onMac = mac ?? (windows == null && Platform.isMacOS);
    final sep = onWindows ? r'\' : '/';
    final dir = _dirOf(panelExecutable ?? Platform.resolvedExecutable, sep);
    final core = env['YAMABIKO_CORE'] ??
        (onMac
            ? '${_dirOf(dir, sep)}/Helpers/yamabiko'
            : '$dir$sep${onWindows ? 'yamabiko.exe' : 'yamabiko'}');
    final config = env['YAMABIKO_CONFIG'] ??
        (onWindows
            ? '$dir${sep}yamabiko.toml'
            : '${onMac ? '${env['HOME'] ?? ''}/Library/Application Support' : _configHome(env)}/yamabiko/yamabiko.toml');
    return CoreLauncher(core, config);
  }

  /// Where a user of Linux keeps configurations.
  static String _configHome(Map<String, String> env) =>
      switch (env['XDG_CONFIG_HOME']) {
        final set? when set.isNotEmpty => set,
        _ => '${env['HOME'] ?? ''}/.config'
      };

  // Where yamabiko puts itself as a service, and its configuration
  // (service_darwin.go, service_linux.go).
  static const _onMac = (
    '/Library/PrivilegedHelperTools/yamabiko',
    '/Library/Application Support/yamabiko/yamabiko.toml'
  );
  static const _onLinux =
      ('/usr/local/libexec/yamabiko', '/var/lib/yamabiko/yamabiko.toml');

  /// Whether what needs rights is made a service by its first start, and is
  /// started by the panel from then on without any (keeper.go).
  static final bool keeps = Platform.isMacOS ||
      Platform.isLinux && Directory('/run/systemd/system').existsSync();

  /// The service, where yamabiko is one, or what is [beside] the panel. Null
  /// when there is no yamabiko.
  static CoreLauncher? find({
    Map<String, String>? environment,
    String? panelExecutable,
    bool? windows,
    bool? mac,
    bool Function(String path)? exists,
  }) {
    final env = environment ?? Platform.environment;
    final there = exists ?? (String p) => File(p).existsSync();
    final l = beside(
        environment: env,
        panelExecutable: panelExecutable,
        windows: windows,
        mac: mac);
    final onWindows = windows ?? Platform.isWindows;
    final onMac = mac ?? (windows == null && Platform.isMacOS);
    if (env['YAMABIKO_CORE'] == null && env['YAMABIKO_CONFIG'] == null) {
      final (its, data) = onMac
          ? _onMac
          : onWindows
              ? (
                  '${env['ProgramFiles'] ?? r'C:\Program Files'}\\yamabiko\\yamabiko.exe',
                  '${env['ProgramData'] ?? r'C:\ProgramData'}\\yamabiko\\yamabiko.toml'
                )
              : _onLinux;
      if (there(its) && there(data)) {
        return CoreLauncher(there(l.core) ? l.core : its, data, service: true);
      }
    }
    if (!there(l.core)) return null;
    return CoreLauncher(l.core, l.config, first: !there(l.config));
  }

  /// Whether the configuration is changed from here while no yamabiko runs that
  /// would write it.
  bool get writes => false;

  /// Whether it can be made a service, which it is not yet.
  bool get canBeService => (Platform.isWindows || keeps) && !service;

  /// The country this machine is set to, by its code; empty when it does not
  /// say.
  Future<String> home() async {
    if (Platform.isLinux) {
      // By its clock: many a Linux speaks American English wherever it is.
      try {
        final zone =
            (await Link('/etc/localtime').target()).split('/zoneinfo/').last;
        for (final l
            in await File('/usr/share/zoneinfo/zone.tab').readAsLines()) {
          final of = l.split('\t');
          if (of.length > 2 && of[2] == zone) return of[0].toLowerCase();
        }
      } catch (_) {/* the language says it, perhaps */}
    }
    if (Platform.isWindows) {
      try {
        final r = await Process.run('reg.exe',
            ['query', r'HKCU\Control Panel\International\Geo', '/v', 'Name']);
        final m = RegExp(r'REG_SZ\s+([A-Za-z]{2})\s').firstMatch('${r.stdout}');
        if (m != null) return m.group(1)!.toLowerCase();
      } catch (_) {/* the language says it, perhaps */}
    }
    return RegExp(r'[-_]([A-Z]{2})(?=[.@]|$)')
            .firstMatch(Platform.localeName)
            ?.group(1)
            ?.toLowerCase() ??
        '';
  }

  String _next(String path, String name) {
    final sep = path.contains(r'\') ? r'\' : '/';
    return '${_dirOf(path, sep)}$sep$name';
  }

  /// Where yamabiko keeps its log on disk.
  String get log => _next(config, 'yamabiko.log');

  /// The socket file by which yamabiko is driven where the configuration names
  /// an address and port: beside that, and called as it is.
  String get socket =>
      '${config.replaceFirst(RegExp(r'\.[^.\\/]*$'), '')}.sock';

  /// Where yamabiko answers, if its configuration says. A service answers
  /// beside its configuration, whatever that says.
  String? control() {
    if (service) return 'unix:$socket';
    try {
      return controlIn(File(config).readAsStringSync(), config);
    } catch (_) {
      return null; // none there, or not ours to read
    }
  }

  /// The end of the log on disk: what there is to read when yamabiko is gone.
  Future<List<String>> lastLines() async {
    final f = File(log);
    final long = await f.length() - (64 << 10);
    final bytes =
        await f.openRead(long > 0 ? long : 0).expand((b) => b).toList();
    final lines =
        const LineSplitter().convert(utf8.decode(bytes, allowMalformed: true));
    return long > 0 ? lines.sublist(1) : lines;
  }

  static String _dirOf(String path, String sep) {
    final cut = path.lastIndexOf(sep);
    return cut < 0 ? '.' : path.substring(0, cut);
  }

  /// Where the configuration at [configPath] says yamabiko answers
  /// (`control`): `unix:PATH`, PATH taken from the configuration's directory
  /// where it is relative, as yamabiko takes it, or `http://ADDRESS`. Null
  /// where it names none.
  static String? controlIn(String toml, String configPath, {bool? windows}) {
    final onWindows = windows ?? Platform.isWindows;
    for (final raw in toml.split('\n')) {
      final line = raw.trim();
      if (line.startsWith('[')) break; // the key is a top-level one
      final m = RegExp(r'''^control\s*=\s*["']([^"']*)["']''').firstMatch(line);
      if (m == null) continue;
      final addr = m.group(1)!.trim();
      if (addr.isEmpty) return null;
      if (!addr.startsWith('unix:')) return 'http://$addr';
      final path = addr.substring(5);
      final absolute = onWindows
          ? RegExp(r'^([A-Za-z]:)?[\\/]').hasMatch(path)
          : path.startsWith('/');
      if (absolute) return addr;
      final sep = onWindows ? r'\' : '/';
      return 'unix:${_dirOf(configPath, sep)}$sep$path';
    }
    return null;
  }

  /// Whether a configuration makes yamabiko create a network adapter, which is
  /// what needs administrator rights. One that only listens as a local proxy
  /// does not: as `mode` says, or without it where `socks-listen` is set.
  static bool needsRights(String toml) {
    String? mode, listen;
    for (final raw in toml.split('\n')) {
      final line = raw.trim();
      if (line.startsWith('[')) break; // the keys are top-level ones
      final m = RegExp(r'''^(mode|socks-listen)\s*=\s*["']([^"']*)["']''')
          .firstMatch(line);
      if (m?.group(1) == 'mode') mode = m!.group(2);
      if (m?.group(1) == 'socks-listen') listen = m!.group(2)!.trim();
    }
    return mode == 'adapter' || (listen ?? '').isEmpty;
  }

  /// The command that starts yamabiko: directly, or through the system's
  /// prompt for administrator rights.
  (String executable, List<String> arguments) command(
      {required bool windows, required bool withRights}) {
    if (!withRights) return (core, ['-config', config, '-log', log]);
    if (!windows) return ('pkexec', [core, '-config', config, '-log', log]);
    return _powerShell(
        'Start-Process -FilePath ${_q(core)} -ArgumentList ${_given([
          '-config',
          '"$config"',
          '-log',
          '"$log"'
        ])} '
        '-Verb RunAs -WindowStyle Hidden');
  }

  static String _q(String s) => "'${s.replaceAll("'", "''")}'";

  // Start-Process joins its arguments with spaces and quotes none of them, so
  // a path with a space in it carries its own double quotes.
  static String _given(List<String> args) => args.map(_q).join(',');

  static (String, List<String>) _powerShell(String what) => (
        'powershell.exe',
        [
          '-NoProfile',
          '-NonInteractive',
          '-WindowStyle',
          'Hidden',
          '-Command',
          what
        ]
      );

  /// The command that has yamabiko make itself a service ([args] `-install`)
  /// or take itself away, with an administrator's rights, and ends as it did.
  /// The rights may be another user's, so it is told whose the service is: on
  /// a Mac and on Linux [user], by his number.
  (String executable, List<String> arguments) serviceCommand(List<String> args,
      {String? user, bool? mac}) {
    if (user != null && !(mac ?? Platform.isMacOS)) {
      return ('pkexec', [core, ...args, '-for', user]);
    }
    if (user != null) {
      // The system's own prompt for an administrator's password, which
      // osascript shows for a shell command.
      final line = [core, ...args, '-for', user]
          .map((s) => "'${s.replaceAll("'", "'\\''")}'")
          .join(' ')
          .replaceAll(r'\', r'\\')
          .replaceAll('"', r'\"');
      return (
        'osascript',
        ['-e', 'do shell script "$line" with administrator privileges']
      );
    }
    return _powerShell(r"$ErrorActionPreference = 'Stop'; "
        r'$me = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value; '
        '\$p = Start-Process -FilePath ${_q(core)} -ArgumentList ${_given(args)},${_q('-for')},\$me '
        r'-Verb RunAs -WindowStyle Hidden -Wait -PassThru; exit $p.ExitCode');
  }

  /// Runs [serviceCommand]. What went wrong is on the errors of osascript or
  /// pkexec, or of PowerShell where the rights were not given, and else the last
  /// thing in the service's log.
  Future<void> _asService(List<String> args) async {
    final (exe, given) = serviceCommand(args,
        user: Platform.isWindows
            ? null
            : '${(await Process.run('id', ['-u'])).stdout}'.trim());
    final ProcessResult r;
    try {
      r = await Process.run(exe, given);
    } on ProcessException catch (e) {
      throw StartFailed(
          '$exe, which asks for an administrator\'s rights, does not run: ${e.message}');
    }
    if (r.exitCode == 0) return;
    if (Platform.isLinux && '${r.stderr}'.contains('authentication agent')) {
      throw const StartFailed("this desktop has nothing that asks for an "
          "administrator's password (a polkit agent)");
    }
    var said =
        Platform.isWindows ? _firstLine('${r.stderr}') : whyNot('${r.stderr}');
    if (said.isEmpty && Platform.isWindows) {
      try {
        final data = Platform.environment['ProgramData'] ?? r'C:\ProgramData';
        said = whyNot(
            (await CoreLauncher(core, '$data\\yamabiko\\yamabiko.toml')
                    .lastLines())
                .last);
      } catch (_) {}
    }
    throw StartFailed(said.isEmpty ? 'status ${r.exitCode}' : said);
  }

  /// The last thing in [said], less what osascript, pkexec or the log has
  /// around it: what a command that failed said itself, or that the prompt was
  /// refused.
  static String whyNot(String said) => said
      .split(RegExp(r'[\r\n]+'))
      .map((l) => l
          .trim()
          .replaceFirst(
              RegExp(r'^(\d+:\d+: execution error|'
                  r'Error executing command as another user): '),
              '')
          .replaceFirst(RegExp(r' \(-?\d+\)$'), '')
          .replaceFirst(
              RegExp(r'^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d (yamabiko: )?'), ''))
      .lastWhere((l) => l.isNotEmpty, orElse: () => '');

  /// Starts yamabiko: at once where it needs no rights, and where it does,
  /// once the system's prompt for them has been answered. Whether yamabiko
  /// came up shows in the panel's next poll. Throws if the command could not
  /// be run, or if the rights were not given.
  ///
  /// Where what needs rights is made a service by its first start ([keeps]) the
  /// launcher of what there is now is returned.
  Future<CoreLauncher> start() async {
    if (service && Platform.isWindows) {
      await _startService();
      return this;
    }
    if (service) {
      // Where the system has it no more, it is put back.
      final there = await askKeeper(_next(config, 'keeper.sock'));
      return there ? this : await install();
    }
    final withRights = needsRights(await File(config).readAsString());
    if (keeps && withRights) {
      return install(from: config, withSystem: false);
    }
    final (exe, args) =
        command(windows: Platform.isWindows, withRights: withRights);
    if (Platform.isWindows && withRights) {
      await askThrough(exe, args);
    } else {
      await Process.start(exe, args, mode: ProcessStartMode.detached);
    }
    return this;
  }

  static Future<void> _startService() async {
    for (var i = 0;; i++) {
      final r = await Process.run('sc.exe', ['start', 'yamabiko']);
      if (r.exitCode == 0) return;
      // 1056: it runs. One told to stop does until its adapter is closed.
      if (r.exitCode != 1056) throw StartFailed(_firstLine('${r.stdout}'));
      if (i == 30) return;
      await Future<void>.delayed(const Duration(milliseconds: 300));
    }
  }

  /// Has the part of the service that is always there on a Mac and on Linux
  /// start yamabiko (keeper.go), by the socket it listens on for its user. False
  /// if none does.
  static Future<bool> askKeeper(String socket) async {
    final at = InternetAddress(socket, type: InternetAddressType.unix);
    for (var i = 0;; i++) {
      final String said;
      try {
        final s = await Socket.connect(at, 0);
        s.write('POST /start HTTP/1.0\r\nContent-Length: 0\r\n\r\n');
        said = await utf8.decoder.bind(s).join();
        s.destroy();
      } on SocketException {
        return false;
      }
      if (said.startsWith(RegExp(r'HTTP/1\.\d 204'))) return true;
      // 409: it runs. One told to stop does until its adapter is closed.
      if (!said.startsWith(RegExp(r'HTTP/1\.\d 409'))) {
        throw StartFailed(said.split('\n').last.trim());
      }
      if (i == 30) return true;
      await Future<void>.delayed(const Duration(milliseconds: 300));
    }
  }

  /// Runs the program that asks Windows for rights, PowerShell, and waits for it
  /// to end, which it does when the prompt has been answered: yamabiko is then
  /// started by the system and outlives both.
  ///
  /// It is not started detached, as yamabiko itself is. PowerShell is a
  /// console program and a detached process has no console: started so it
  /// runs nothing and ends at once with a status of 0 (Windows 11, Windows
  /// PowerShell 5.1). Started attached it is given no window to show, and its
  /// status says whether the rights were given.
  static Future<void> askThrough(String exe, List<String> args) async {
    final r = await Process.run(exe, args);
    if (r.exitCode == 0) return;
    final said = _firstLine('${r.stderr}');
    throw StartFailed(
        'administrator rights were not given, or yamabiko could not be '
        'started: ${said.isEmpty ? 'status ${r.exitCode}' : said}');
  }

  static String _firstLine(String text) => text
      .split('\n')
      .map((l) => l.trim())
      .firstWhere((l) => l.isNotEmpty, orElse: () => '');

  /// Makes yamabiko a service of this system and starts it: with the
  /// configuration at [from], or, where it is one already, with the programs
  /// beside the panel in place of the ones it has. It starts [withSystem] from
  /// then on, or, where there is a keeper, only from the panel.
  Future<CoreLauncher> install({String? from, bool withSystem = true}) async {
    await _asService([
      '-install',
      if (from != null) ...[
        '-config',
        // Start-Process joins its arguments with spaces (see _given).
        Platform.isWindows ? '"$from"' : from
      ],
      if (!withSystem) '-by-hand',
    ]);
    // The service, whatever this was told to look at instead.
    final now = find(
            environment: {...Platform.environment}
              ..remove('YAMABIKO_CORE')
              ..remove('YAMABIKO_CONFIG')) ??
        this;
    if (!Platform.isWindows && now.service && from == config) {
      // Nothing reads this one any more. Who opens it finds the one that is read.
      await File(config).delete();
      await Link(config).create(now.config);
    }
    return now;
  }

  /// Takes the service away. Its configuration comes back to where it was
  /// before (see [CoreLauncher.beside]), and yamabiko is started from there;
  /// one that is there is kept as yamabiko.toml.old.
  Future<CoreLauncher?> remove() async {
    await _asService(['-uninstall']);
    final text = await File(config).readAsString();
    final beside = File(CoreLauncher.beside().config);
    await beside.parent.create(recursive: true);
    if (await FileSystemEntity.isLink(beside.path)) {
      await beside.delete();
    } else if (await beside.exists() && await beside.readAsString() != text) {
      await beside.rename('${beside.path}.old');
    }
    await beside.create();
    if (!Platform.isWindows) {
      await Process.run('chmod', ['600', beside.path]); // passwords are in it
    }
    await beside.writeAsString(text);
    return find();
  }

  /// The first start: makes a configuration of what was [pasted] -- the links
  /// of servers, or the address of a subscription -- and starts yamabiko with
  /// it, [withSystem] as a service; where it [keeps] it is one in any case.
  /// [home] is a country's code, or empty.
  Future<CoreLauncher> begin(String pasted,
      {required String home, required bool withSystem}) async {
    // A service has a configuration of its own: this one is on its way there.
    final dir = withSystem || keeps
        ? await Directory.systemTemp.createTemp('yamabiko')
        : null;
    try {
      final to = dir == null
          ? config
          : '${dir.path}${Platform.pathSeparator}yamabiko.toml';
      await File(to).parent.create(recursive: true);
      final p = await Process.start(core,
          ['-init', '-config', to, '-home', home.isEmpty ? 'none' : home]);
      // On its standard input: a command line is there for everyone to read,
      // and a link has a password in it.
      p.stdin.write(pasted);
      await p.stdin.close();
      final said = await Future.wait([
        for (final s in [p.stderr, p.stdout])
          s.transform(const Utf8Decoder(allowMalformed: true)).join()
      ]);
      if (await p.exitCode != 0) {
        throw StartFailed(
            _firstLine(said.first).replaceFirst('yamabiko: ', ''));
      }
      if (dir != null) return await install(from: to, withSystem: withSystem);
      return await CoreLauncher(core, config).start();
    } finally {
      await dir?.delete(recursive: true);
    }
  }

  /// The configuration as a yamabiko that runs would have it for the forms.
  Future<Map<String, dynamic>> fields() async {
    final r = await Process.run(core, ['-config', config, '-fields'],
        stdoutEncoding: utf8, stderrEncoding: utf8);
    if (r.exitCode != 0) throw StartFailed(whyNot('${r.stderr}'));
    return jsonDecode('${r.stdout}') as Map<String, dynamic>;
  }

  /// And as it is written.
  Future<String> text() => File(config).readAsString();

  /// Has [core] put the newest release in its own place, and in the panel's.
  Future<void> update() async {
    final r = await Process.run(core, ['-update']);
    if (r.exitCode != 0) {
      throw StartFailed(_firstLine('${r.stderr}')
          .replaceFirst(RegExp(r'^yamabiko: (-update: )?'), ''));
    }
  }

  /// The version of [core], as it says it; empty when it does not.
  Future<String> version() async {
    try {
      final r = await Process.run(core, ['-version']);
      return RegExp(r'^yamabiko (\S+)').firstMatch('${r.stdout}')?.group(1) ??
          '';
    } catch (_) {
      return '';
    }
  }
}

/// Why yamabiko was not started, in words for the person at the panel.
class StartFailed implements Exception {
  final String why;
  const StartFailed(this.why);
  @override
  String toString() => why;
}
