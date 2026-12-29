// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0

import 'package:flutter/widgets.dart';

/// What the screen says, in the language of the phone: Chinese where that is
/// its language, English otherwise.
class Strings {
  const Strings._({
    required this.subtitle,
    required this.coreMissing,
    required this.configuration,
    required this.paste,
    required this.example,
    required this.start,
    required this.stop,
    required this.stopped,
    required this.starting,
    required this.listeningOn,
    required this.ended,
    required this.didNotStart,
    required this.notInBuild,
    required this.restarted,
    required this.fetchLabel,
    required this.fetch,
    required this.fetching,
    required this.startFirst,
    required this.notUrl,
    required this.failed,
    required this.log,
    required this.nothingYet,
    required this.clear,
    required this.copyReport,
    required this.reportCopied,
    required this.note,
  });

  final String subtitle;
  final String coreMissing;
  final String configuration;
  final String paste;
  final String example;
  final String start;
  final String stop;
  final String stopped;
  final String starting;
  final String Function(String at) listeningOn;
  final String Function(String why) ended;
  final String Function(String why) didNotStart;
  final String notInBuild;
  final String restarted;
  final String fetchLabel;
  final String fetch;
  final String fetching;
  final String startFirst;
  final String notUrl;
  final String Function(String why) failed;
  final String log;
  final String nothingYet;
  final String clear;
  final String copyReport;
  final String reportCopied;
  final String note;

  static Strings of(BuildContext context) =>
      Localizations.localeOf(context).languageCode == 'zh' ? zh : en;

  static final en = Strings._(
    subtitle: 'trial',
    coreMissing: 'core: not loaded',
    configuration: 'Configuration (proxy mode)',
    paste: 'Paste',
    example: 'Example',
    start: 'Start',
    stop: 'Stop',
    stopped: 'stopped',
    starting: 'starting…',
    listeningOn: (at) => 'listening on $at',
    ended: (why) => 'ended: $why',
    didNotStart: (why) => 'did not start: $why',
    notInBuild: 'the core is not part of this build',
    restarted: 'started again after the application was in the background',
    fetchLabel: 'Fetch through the proxy',
    fetch: 'Fetch',
    fetching: 'fetching…',
    startFirst: 'start the proxy first',
    notUrl: 'not a URL',
    failed: (why) => 'failed: $why',
    log: 'Log',
    nothingYet: '(nothing yet)',
    clear: 'Clear',
    copyReport: 'Copy a report',
    reportCopied:
        'Report copied: the password and the addresses are left out of it',
    note: 'No VPN is opened. Only what this screen fetches goes through the tunnel, and only while the application is in front.',
  );

  static final zh = Strings._(
    subtitle: '试用',
    coreMissing: '内核：未加载',
    configuration: '配置（代理模式）',
    paste: '粘贴',
    example: '示例',
    start: '启动',
    stop: '停止',
    stopped: '已停止',
    starting: '正在启动…',
    listeningOn: (at) => '监听 $at',
    ended: (why) => '已结束：$why',
    didNotStart: (why) => '未能启动：$why',
    notInBuild: '此构建不含内核',
    restarted: '应用回到前台后已重新启动',
    fetchLabel: '通过代理抓取',
    fetch: '抓取',
    fetching: '正在抓取…',
    startFirst: '请先启动代理',
    notUrl: '不是网址',
    failed: (why) => '失败：$why',
    log: '日志',
    nothingYet: '（暂无内容）',
    clear: '清空',
    copyReport: '复制报告',
    reportCopied: '报告已复制：其中不含密码和地址',
    note: '不会开启 VPN。仅本页面抓取的流量经隧道，且仅在应用处于前台时有效。',
  );
}
