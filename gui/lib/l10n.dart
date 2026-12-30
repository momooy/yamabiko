// SPDX-License-Identifier: PolyForm-Noncommercial-1.0.0
//
// The panel's words, in English, Chinese and Japanese. The English text is its
// own key: tr('Check') is "Check" in English and what a language's table gives
// for it otherwise, so the code reads as the English panel does, and a string
// a table has no entry for still shows, in English. Another language is
// another value of [Lang] and another table in [tables].

import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';

import 'theme.dart';

/// A language the panel speaks, in the order the picker offers them. The
/// names are the languages' ISO 639-1 codes, which is how a choice is written
/// down.
enum Lang { en, zh, ja }

/// Each language by its own name, as the picker offers it: someone looking for
/// their language finds it written the way they write it.
const Map<Lang, String> langNames = {
  Lang.en: 'English',
  Lang.zh: '中文',
  Lang.ja: '日本語',
};

/// The panel's language: English until another is chosen. Persisted across
/// launches and watched by [LangScope], so a change re-words the running
/// panel at once.
final ValueNotifier<Lang> lang = ValueNotifier<Lang>(Lang.en);

/// The tables, by language. English is the keys themselves and needs none.
const Map<Lang, Map<String, String>> tables = {Lang.zh: zh, Lang.ja: ja};

final _placeholder = RegExp(r'\{(\w+)\}');

/// [english] in the panel's language, with each `{name}` in it replaced by
/// `args['name']`. A placeholder with no value in [args] is left as it is.
String tr(String english, [Map<String, Object?> args = const {}]) {
  final text = tables[lang.value]?[english] ?? english;
  if (args.isEmpty) return text;
  // One pass over the text: a value that itself holds braces is not read as
  // another placeholder.
  return text.replaceAllMapped(_placeholder, (m) {
    final k = m.group(1)!;
    return args.containsKey(k) ? '${args[k]}' : m.group(0)!;
  });
}

/// Whether the panel is on a Mac, or on Linux, and what it calls the system that
/// yamabiko can be a service of.
bool get onMac => defaultTargetPlatform == TargetPlatform.macOS;
bool get onLinux => defaultTargetPlatform == TargetPlatform.linux;
String get system => onMac
    ? 'macOS'
    : onLinux
        ? 'Linux'
        : 'Windows';

/// parseLang reads what saveLang wrote: a language's code. Anything else is
/// null, and the panel is in English.
Lang? parseLang(String text) {
  final code = text.trim();
  for (final l in Lang.values) {
    if (l.name == code) return l;
  }
  return null;
}

/// The first of the languages the system is set to that the panel speaks.
Lang? systemLang() => PlatformDispatcher.instance.locales
    .map((l) => parseLang(l.languageCode))
    .nonNulls
    .firstOrNull;

/// Sets [lang] to the language chosen in the panel, or to [orElse] or English
/// when none was chosen yet.
Future<void> loadLang({Lang? orElse}) async {
  Lang? chosen;
  try {
    final f = File(settingsFile('lang'));
    if (await f.exists()) chosen = parseLang(await f.readAsString());
  } catch (_) {
    /* English */
  }
  lang.value = chosen ?? orElse ?? Lang.en;
}

/// Sets [lang] and writes it down. The file is a few bytes, written at once:
/// the choice is on disk before the panel draws its next frame.
void saveLang(Lang value) {
  lang.value = value;
  try {
    final f = File(settingsFile('lang'));
    f.parent.createSync(recursive: true);
    f.writeAsStringSync(value.name);
  } catch (_) {
    /* best effort: the language still applies to this run */
  }
}

/// LangScope rebuilds everything under it when the language changes. tr()
/// reads [lang] directly, not through the widget tree, so a widget that was
/// not rebuilt -- a const one, or one whose parent passed it nothing new --
/// would keep its old words. This marks every element below for a rebuild,
/// which keeps all their state: the polls, the chart's history, an open dialog.
class LangScope extends StatefulWidget {
  final Widget child;
  const LangScope({super.key, required this.child});

  @override
  State<LangScope> createState() => _LangScopeState();
}

class _LangScopeState extends State<LangScope> {
  @override
  void initState() {
    super.initState();
    lang.addListener(_changed);
  }

  @override
  void dispose() {
    lang.removeListener(_changed);
    super.dispose();
  }

  void _changed() {
    void mark(Element e) {
      e.markNeedsBuild();
      e.visitChildren(mark);
    }

    (context as Element).visitChildren(mark);
  }

  @override
  Widget build(BuildContext context) => widget.child;
}

/// The Japanese table: each English text the panel shows, and what it shows
/// for it in Japanese.
const Map<String, String> ja = {
  // The bar across the top, the tray and the look.
  'Service': '運行',
  'Names': 'ドメイン',
  'Connections': '接続',
  'Log': 'ログ',
  'Settings': '設定',
  'In service': '運行中',
  'No contact': '応答なし',
  'Stopping': '停止処理中',
  'Starting': '起動中',
  'Restart service': '再起動',
  'Stop service': '運行停止',
  'Line colour': 'ラインカラー',
  'Day': 'ライト',
  'Night': 'ダーク',
  'As the system': 'システムに合わせる',
  'panel {version}': 'パネル {version}',
  'Language': '言語',
  'Close': '閉じる',
  'Minimise': '最小化',
  'Maximise': '最大化',
  'Restore': '元に戻す',
  'Show': '表示',
  'Run at startup': 'ログイン時に起動',
  'Quit': '終了',
  'Saved. yamabiko takes its settings when it starts.':
      '保存しました。設定は yamabiko の起動時に反映されます。',
  'Saved.': '保存しました。',
  'Saved. Some of it takes effect when yamabiko starts again.':
      '保存しました。一部の設定は再起動後に反映されます。',
  'The new settings are not in effect yet, and yamabiko goes on by those before: {why}':
      '新しい設定はまだ反映されておらず、以前の設定で動作しています：{why}',
  'Saved. Restart yamabiko for the settings to take effect.':
      '保存しました。設定を反映するには yamabiko を再起動してください。',
  'Later': '後で',
  'Changes here are not saved': '未保存の変更があります',
  'yamabiko was asked to stop and still answers':
      'yamabiko に停止を要求しましたが、まだ応答しています',
  'yamabiko could not be stopped: {error}': 'yamabiko を停止できませんでした：{error}',
  'yamabiko could not be started: {error}': 'yamabiko を起動できませんでした：{error}',

  // The service page.
  'Service stopped': '運行停止中',
  'Stopped': '停止中',
  'The system ended the VPN, most likely for the memory it took.':
      'システムが VPN を終了しました。メモリの使いすぎが原因と考えられます。',
  'Service suspended': '運転見合わせ',
  'yamabiko was stopped from this panel.': 'yamabiko はこのパネルから停止されました。',
  'yamabiko does not answer at\n{address}':
      '次のアドレスで yamabiko が応答しません：\n{address}',
  'Start service': '運行開始',
  'Try again': '再試行',
  'Start yamabiko with control = "unix:yamabiko.sock" in its configuration, or put it beside this panel to start it from here.':
      '設定に control = "unix:yamabiko.sock" を指定して yamabiko を起動するか、このパネルと同じフォルダーに置いてここから起動してください。',
  'Paste': '貼り付け',
  'Its networks stay off the tunnel.': 'この国のネットワークはトンネルを通しません。',
  'Start with {system}': '{system} と同時に開始',
  'Start with {system}, and ask for rights only this once':
      '{system} と同時に開始（権限の確認は今回だけ）',
  'Remove from the services of {system}': '{system} のサービスから削除',
  'Connecting': '接続中',
  'Connecting to {name}': '{name} に接続しています',
  'Version {beside} is beside this panel, and {runs} runs.':
      'このパネルと同じフォルダーにあるのは {beside}、動作中は {runs} です。',
  'Service status': '運行状況',
  'not checked yet': '未確認',
  'as of {time}': '{time} 現在',
  'Check': '確認',
  'in use': '使用中',
  'not checked': '未確認',
  'no answer': '応答なし',
  '{detail} · restart': '{detail} · 要再起動',
  'Changing to {name} …': '{name} へ乗り換え中…',
  'This session is under its post-quantum keys (ML-KEM-768)':
      'このセッションは耐量子鍵（ML-KEM-768）で保護されています',
  'Connections begun on {name} finish there; new ones go here.':
      '{name} で始まった接続はそちらで完了し、新しい接続はこちらを通ります。',
  '{name} · 1 connection finishing': '{name} · 接続 1 件が完了待ち',
  '{name} · {n} connections finishing': '{name} · 接続 {n} 件が完了待ち',
  'Now at {name}, in {secs} s.': '{name} に乗り換えました（{secs} 秒）。',
  'Now at {name}, in {secs} s. A connection under way finishes at {from}.':
      '{name} に乗り換えました（{secs} 秒）。進行中の接続 1 件は {from} で完了します。',
  'Now at {name}, in {secs} s. {n} connections under way finish at {from}.':
      '{name} に乗り換えました（{secs} 秒）。進行中の接続 {n} 件は {from} で完了します。',
  'Could not reach {name}: nothing changed.': '{name} に到達できませんでした。変更はありません。',
  'The move failed: {error}': '乗り換えに失敗しました：{error}',
  'Move to {name}': '{name} へ乗り換え',
  'yamabiko restarts to move between nodes. The tunnel is down for a few seconds while it does.':
      'ノード間の移動には yamabiko の再起動が必要です。その間、数秒間トンネルが切断されます。',
  'yamabiko moves between nodes when it starts. This records {name} as the node to start on; restart yamabiko to move.':
      'yamabiko がノードを移動するのは起動時です。{name} を起動時のノードとして記録します。移動するには yamabiko を再起動してください。',
  'Cancel': 'キャンセル',
  'Restart on {name}': '再起動して {name} へ',
  'Record': '記録する',
  'could not move: {error}': '移動できませんでした：{error}',
  'Tracks': '番線',
  'Track': '番線',
  'State': '状態',
  'Remarks': '記事',
  'Traffic takes every track that adds speed.': '速くなる番線はすべて使用します。',
  '/ 100': '点',
  'Lanes': '支線',
  'Closed: {exit} has not answered': '運休中：{exit} から応答がありません',
  'At {on} until {exit} answers': '{exit} が応答するまで {on} を経由',
  'Lane {lane} is now at {name}.': '支線 {lane} は {name} 経由になりました。',
  '{n} of {all} in service': '運行中 {n} / {all}',
  'In use': '使用中',
  'for {name}': '{name} 方面',
  '1 connection': '接続 1 件',
  '{n} connections': '接続 {n} 件',
  'Out of service': '使用停止',
  'Being measured': '測定中',
  'Standby': '待機',
  'What this track carried, last 2 minutes': 'この番線が運んだ量（直近 2 分間）',
  '{n} refused': '拒否 {n} 件',
  '{pct} % lost': '損失 {pct} %',
  'lost ↑{up} ↓{down} %': '損失 ↑{up} ↓{down} %',
  'Line': '回線',
  'Traffic': 'トラフィック',
  'to {rate}': '最大 {rate}',
  'last 2 minutes': '直近 2 分間',
  'Down': '下り',
  'Up': '上り',
  '{amount} in all': '累計 {amount}',
  'Round trip': '往復時間',
  'shortest {ms} ms': '最短 {ms} ms',
  'not measured on this session': 'このセッションでは未測定',
  'Capacity': '推定帯域',
  'Lost inbound': '受信損失',
  'Repaired': '修復',
  'of {n}': '/ {n}',
  'Sizes dropped': '破棄されるサイズ',
  'none': 'なし',
  'Largest datagram': '最大データグラム',
  'Upload at most': 'アップロードの上限',
  'Your line\'s upload speed in bits a second, as 30M (k, M, G): what yamabiko sends as streams never goes faster. Empty: found as it goes.':
      '回線の上り速度（ビット毎秒、30M のように k・M・G で）。yamabiko がストリームで送る速さはこれを超えません。空欄なら自動で見つけます。',
  'Connection window': '接続ウィンドウ',
  'The most yamabiko holds that applications have not read yet, as 32M (K, M, G). One download has up to half; more is faster over a long, fast path. Empty: 32M, or less under a memory limit.':
      'アプリがまだ読んでいないデータを yamabiko が預かる上限です。32M のように書きます（K・M・G）。1 本のダウンロードが使えるのは半分までで、遠くて速い経路では大きいほど速くなります。空欄なら 32M、メモリの上限があればそれより小さくなります。',
  'Route': '経路',
  'here': 'このマシン',
  'hop {n}': 'ホップ {n}',

  'Add': '追加',
  'Direct': '直結',
  'Proxy': 'プロキシ',

  // The names page.
  'Tunnel': 'トンネル',
  'Blocked': 'ブロック',
  'As its address': 'アドレスに従う',
  'served domestically, by a probe': '国内から配信（プローブで判定）',
  'served from abroad, by a probe': '国外から配信（プローブで判定）',
  "a name of this network's own": 'このネットワーク内の名前',
  'served domestically, as the rest of its site': '国内から配信（同じサイトに合わせて）',
  'served from abroad, as the rest of its site': '国外から配信（同じサイトに合わせて）',
  'no rule covers it': '該当するルールなし',
  'rule {rule}': 'ルール：{rule}',
  'Names are not sorted': 'ドメイン名は振り分けられていません',
  'Every name goes the way its address goes. Sorting is off, or yamabiko runs as a local proxy, which does not sort names.':
      'どのドメイン名も、そのアドレスと同じ経路を通ります。ドメイン名の振り分けがオフになっているか、yamabiko がローカルプロキシとして動作しています（この場合、振り分けは行われません）。',
  'Turn it on (takes a restart)': 'オンにする（再起動が必要）',
  'no contact': '応答なし',
  'sorted at the DNS question': 'DNS の問い合わせで振り分け',
  'questions': '件',
  '{n} sorted by a probe': 'うちプローブで判定 {n} 件',
  '{n} IPv6 questions answered empty': 'IPv6 の問い合わせ {n} 件に空の応答',
  'Probes': 'プローブ',
  '{n} names sorted with their site · {checked} answers checked, {corrected} corrected':
      'サイトに合わせて振り分け {n} 件 · 応答の再確認 {checked} 件、訂正 {corrected} 件',
  '{n} names sorted with their site': 'サイトに合わせて振り分け {n} 件',
  'Routes added': '作成したルート',
  '{out} out, {in} in, {failed} failed': 'トンネル外 {out}、トンネル内 {in}、失敗 {failed}',
  '{out} out, {in} in': 'トンネル外 {out}、トンネル内 {in}',
  'nothing found': '見つかりません',
  'Choose which way it goes': '行き先を選ぶ',
  '{name} and all under it': '{name} とその配下すべて',
  'Suffix': 'サフィックス',
  'Exact name': '完全一致',
  'Keyword': 'キーワード',
  'List': '一覧',
  'Block': 'ブロック',
  'Connected now': '接続中',
  'The file was changed elsewhere since it was read here. Reload it first.':
      '読み込んだ後にファイルが別の場所で変更されています。先に再読み込みしてください。',
  'Rules': 'ルール',
  'Sort names that no rule covers': 'ルールにない名前も振り分ける',
  'Add a rule': 'ルールを追加',
  'Remove': '削除',
  'No names looked up yet.': 'まだ問い合わせはありません。',
  'a route into the tunnel': 'トンネル内へのルート',
  'a route out of the tunnel': 'トンネル外へのルート',

  // The connections page.
  'Default': '既定',
  'Program or address': 'プログラムまたはアドレス',
  'No connections just now.': '現在、接続はありません。',
  'All': 'すべて',
  'Not reached': '接続不可',
  'Program': 'プログラム',
  'Goes by': '経由',
  'In all': '累計',
  '{n} more': '他 {n} 件',
  '{names} and {n} more': '{names} ほか {n} 件',
  'unknown program': '不明なプログラム',
  'the server could not reach it': 'サーバーから接続できません',
  '{n} of {all}: {why}': '{all} 件中 {n} 件：{why}',
  'no connection matches': '一致する接続はありません',

  // The log page.
  '1 line': '1 行',
  '{n} lines': '{n} 行',
  '{shown} of {n} lines': '{n} 行中 {shown} 行',
  'Find in the log': 'ログを検索',
  'Follow': '自動スクロール',
  'Copy what is shown': '表示中の行をコピー',
  'yamabiko does not answer': 'yamabiko が応答しません',
  'nothing logged yet': 'まだログはありません',
  'no line matches': '一致する行はありません',

  // The devices page.
  'Devices': '機器',
  'no SOCKS5 entry': 'SOCKS5 入口なし',
  'SOCKS5 entry at {address}': 'SOCKS5 入口：{address}',
  'Phones, televisions and other machines on this network can use the tunnel through this one, by its SOCKS5 entry. With no keys, any device on the network may. Once there is a key, every device but this machine has to give one.':
      '同じネットワークにあるスマートフォンやテレビなどの機器は、このマシンの SOCKS5 入口を通してトンネルを利用できます。キーがない間は、ネットワーク上のどの機器でも利用できます。キーを 1 つでも作成すると、このマシン以外のすべての機器にキーが必要になります。',
  'This yamabiko runs as a network adapter and has no SOCKS5 entry, so there is nothing for a device to connect to. A machine that shares its tunnel runs with socks-listen (for example 0.0.0.0:1080) in place of tun-addr.':
      'この yamabiko はネットワークアダプターとして動作しており、SOCKS5 入口がないため、ほかの機器の接続先がありません。トンネルを共有するマシンでは、tun-addr の代わりに socks-listen（例：0.0.0.0:1080）を設定して実行します。',
  'The entry listens at {address}, which only this machine reaches. For other devices, set socks-listen to an address the network reaches, for example 0.0.0.0:1080, and restart.':
      '入口は {address} で待ち受けており、このマシンからしか到達できません。ほかの機器から使うには、socks-listen をネットワークから到達できるアドレス（例：0.0.0.0:1080）に設定して再起動してください。',
  'A key for a device': '機器用のキー',
  'phone, tv, laptop …': 'phone、tv、laptop …',
  'Make a key': 'キーを作成',
  'A name is letters, digits, - and _: the device the key is for, such as phone or tv.':
      '名前に使えるのは英数字と - と _ です。phone や tv のように、キーを使う機器の名前を付けます。',
  'The key for {name} is ready to use.': '{name} のキーを作成しました。すぐに使えます。',
  'The first key closes the entry to every device that has none.':
      '最初のキーを作成すると、キーのない機器はすべて入口を使えなくなります。',
  'One key for each device: revoking it shuts out that device alone.':
      'キーは機器ごとに 1 つです。失効させると、その機器だけが使えなくなります。',
  'Keys': 'キー',
  '{n} devices': '{n} 台',
  'No keys yet.': 'キーはまだありません。',
  'Revoke': '失効',
  'Revoke the key of {name}?': '{name} のキーを失効させますか？',
  'This is the last key. With no keys, any device on this network may use the entry without one.':
      'これが最後のキーです。キーがなくなると、このネットワーク上のどの機器もキーなしで入口を使えるようになります。',
  'The device is shut out within seconds. The other keys stay as they are.':
      'この機器は数秒以内に使えなくなります。ほかのキーはそのままです。',
  'The key of {name} is revoked.': '{name} のキーを失効させました。',
  'There is no address to give this device yet: other devices cannot reach the entry, or this machine is not on a private network now.':
      'この機器に伝えるアドレスがまだありません。ほかの機器から入口に到達できないか、このマシンが現在プライベートネットワークに接続していません。',
  'QR code': 'QR コード',
  'no code': 'コードなし',
  'Server': 'サーバー',
  'Port': 'ポート',
  'User name': 'ユーザー名',
  'Password': 'パスワード',
  'Copy the link': 'リンクをコピー',
  'Copy the key': 'キーをコピー',
  'The link is copied.': 'リンクをコピーしました。',
  'The key is copied.': 'キーをコピーしました。',
  'Hide the key': 'キーを隠す',
  'Scan the code with the device, or type these into its proxy settings. The key is the password.':
      '機器でコードを読み取るか、機器のプロキシ設定にこれらを入力します。キーがパスワードです。',
  // The settings page.
  'Form': 'フォーム',
  'Raw TOML': 'TOML を直接編集',
  'Subscription': 'サブスクリプション',
  'Test': 'テスト',
  'Reload': '再読み込み',
  'Save': '保存',
  'load failed: {error}': '読み込みに失敗しました：{error}',
  'Retry loading config': '設定を再読み込み',
  'Address': 'アドレス',
  'https://… a list of tsubasa:// nodes': 'https://…（tsubasa:// ノードの一覧）',
  '1 node from it, last fetched {when}': 'ここからのノード 1 件、最終取得 {when}',
  '{n} nodes from it, last fetched {when}': 'ここからのノード {n} 件、最終取得 {when}',
  'never': 'なし',
  'Fetching replaces the nodes this subscription gave before with the ones it gives now. Nodes added by hand stay.':
      '取得すると、このサブスクリプションから以前に追加されたノードが最新のものに置き換わります。手動で追加したノードはそのまま残ります。',
  'Fetch': '取得',
  'Update': '更新',
  'fetching the subscription…': 'サブスクリプションを取得しています…',
  'fetched': '取得しました',
  'the subscription could not be fetched: {error}':
      'サブスクリプションを取得できませんでした：{error}',
  'testing nodes…': 'ノードをテストしています…',
  'no nodes configured': 'ノードが設定されていません',
  'node test failed: {error}': 'ノードのテストに失敗しました：{error}',
  'Transport': 'トランスポート',
  'Paths': '経路数',
  'Obfuscation': '難読化',

  // The settings page, section by section.
  'as a visit to {site}': '{site} の閲覧に見せる',
  'as a visit to a site': 'サイトの閲覧に見せる',
  'obfuscated': '難読化あり',
  'A server needs a name.': 'サーバーには名前が必要です。',
  'The address is host:port, as in example.org:443.':
      'アドレスは host:port の形で指定します（例：example.org:443）。',
  '{what} takes a whole number.': '「{what}」には整数を入力してください。',
  'An exit needs a name and an address.': '出口には名前とアドレスが必要です。',
  'A lane needs a name and a server.': '支線には名前とサーバーが必要です。',
  'Name the resolvers the adapter is to have, or choose the usual ones.':
      'アダプターに設定するリゾルバーを指定するか、「既定のもの」を選んでください。',
  'The sizes dropped are two numbers, the smaller first.':
      '破棄されるサイズは 2 つの数値で、小さいほうを先に指定します。',
  'The loss to be left is a percentage, such as 0.1.':
      '残してよい損失率はパーセントで指定します（例：0.1）。',
  'Servers': 'サーバー',
  'Routing': '経路',
  'Adapter or proxy': 'アダプター／プロキシ',
  'Wire': '伝送',
  'Loss repair': '損失の修復',
  'Upkeep': '保守',
  'As it is: {list}': '現在の設定：{list}',
  'yamabiko starts on this one': 'yamabiko はこれで起動します',
  'Start on this one': 'これで起動する',
  'Add servers by their links': 'リンクでサーバーを追加',
  'tsubasa://… one link to a line': 'tsubasa://…（1 行に 1 リンク）',
  'yamabiko starts on the one marked; the Service page moves between them.':
      'yamabiko は印の付いたもので起動します。切り替えは「運行」ページで行います。',
  'from the subscription': 'サブスクリプションから',
  'Edit': '編集',
  'added when saved': '保存時に追加',
  'Add a server': 'サーバーを追加',
  'Add by link': 'リンクで追加',
  'Exits that share one password': 'パスワードを共有する出口',
  'With servers above, these are not used.': '上にサーバーがある場合、これらは使われません。',
  'The plain way: a name and an address each, with the password below and the transport of the Wire section.':
      '簡単な方法：出口ごとに名前とアドレスだけを書き、下のパスワードと「伝送」の転送方式を使います。',
  'name': '名前',
  'Add an exit': '出口を追加',
  'One is set. It is not shown; type another to change it.':
      '設定済みです。表示はされません。変更するには新しいものを入力してください。',
  'None is set. Exits need it, and a server whose link carries none.':
      '未設定です。出口と、リンクにパスワードのないサーバーに必要です。',
  'unchanged': '変更なし',
  'the pre-shared key': '事前共有キー',
  'What stays off the tunnel': 'トンネルを通さないもの',
  'Home country': '国内とみなす国',
  'The networks registered to it are kept off the tunnel, and names are sorted as for a client there.':
      'その国に登録されたネットワークはトンネルを通さず、名前はその国のクライアントとして振り分けます。',
  'IPv6': 'IPv6',
  'Refused, applications fall back to IPv4 and nothing goes round the tunnel; left alone, IPv6 goes out as it would without yamabiko. Through the tunnel, this machine needs an IPv6 address after its IPv4 one, in the network the server gives its clients, and what goes direct goes by IPv4.':
      '拒否すると、アプリは IPv4 に切り替わり、トンネルを迂回する通信はなくなります。任せると、IPv6 は yamabiko がないときと同じように出ていきます。トンネル経由にする場合は、この端末の IPv4 アドレスの後ろに IPv6 アドレス（サーバーがクライアントに割り当てるネットワークのもの）を書きます。直結するものは IPv4 で通ります。',
  'Refused while the tunnel is up': 'トンネル稼働中は拒否',
  'Left to the network': 'ネットワークに任せる',
  'Through the tunnel': 'トンネル経由',
  'Networks that go direct as well': 'ほかに直結するネットワーク',
  'A home network or an office, for example.': '自宅や職場のネットワークなど。',
  'a server': 'サーバーを選択',
  // The table of rules.
  'A category of the community\'s lists: netflix, openai, category-ads-all.':
      'コミュニティの一覧にあるカテゴリです（netflix、openai、category-ads-all など）。',
  'A device that has this machine for its gateway.': 'このマシンをゲートウェイにしている端末です。',
  'A file beside the configuration, or an https address.':
      '設定ファイルと同じ場所のファイル、または https のアドレスです。',
  'A keyword has no spaces.': 'キーワードに空白は使えません。',
  'A list at an address is fetched over https.': 'アドレスで指定する一覧は https だけです。',
  'A quote is not closed.': '引用符が閉じていません。',
  'About': '対象',
  'Kind': '種類',
  'On': 'オン',
  'Off': 'オフ',
  'Categories are from': 'カテゴリの取得元',
  'Country': '国',
  'Device': '端末',
  'In Lua, true of the connections it is about. Or a file, as office.lua.':
      'Lua の式で、対象の接続のとき真になるものです。office.lua のようなファイル名でもかまいません。',
  'Is it {name}?': '{name} ではありませんか？',
  'It goes round without an end.': '終わらない繰り返しです。',
  'It is one condition: two are joined by and, not by a comma.':
      '条件は 1 つです。2 つの条件はカンマではなく and でつなぎます。',
  'Its address decides, and that is not known.': 'アドレスで決まりますが、アドレスがわかりません。',
  'Names with this in them.': 'この語を含むドメイン名です。',
  'Network': 'ネットワーク',
  'No. {n}': '{n} 番',
  'Place': '順番',
  'Read from the top: the first that fits counts. Among those about names and networks it is the closest, wherever it stands.':
      '上から順に調べ、最初に当てはまるルールを使います。ドメイン名とネットワークのルールの間では、位置にかかわらず、より具体的なものを使います。',
  'Something is missing at the end.': '末尾に何かが足りません。',
  'TCP port': 'TCP ポート',
  'UDP port': 'UDP ポート',
  'The name and all under it.': 'そのドメイン名と、その下のすべてです。',
  'The networks registered there.': 'その国に登録されたネットワークです。',
  'There is no country {what}. One is two letters, as jp is.':
      '国 {what} はありません。jp のように 2 文字で書きます。',
  'There is no file {name}.': 'ファイル {name} がありません。',
  'There is no server and no lane {name}.': '{name} というサーバーも支線もありません。',
  'There is no such category.': 'そのカテゴリはありません。',
  'There is no word {name}. There are {words}.':
      '{name} という語はありません。使えるのは {words} です。',
  'To compare {name} is ==.': '{name} を比べるには == を使います。',
  'Try it': '試す',
  'What is meant by {what}?': '{what} の意味がわかりません。',
  'name or address': 'ドメイン名またはアドレス',
  'With the adapter only.': 'アダプター使用時のみ。',
  '{a} is {b} in Lua.': 'Lua では {a} を {b} と書きます。',
  '{name} needs local before it.': '{name} の前に local が必要です。',
  '{what} is no port. One is 22, several are 6881-6999, and * is any.':
      '{what} はポートではありません。1 つなら 22、範囲なら 6881-6999、* はすべてです。',
  '{what} is not a domain name.': '{what} はドメイン名ではありません。',
  '{what} is not a network, as 203.0.113.0/24 is.':
      '{what} はネットワークではありません。203.0.113.0/24 のように書きます。',
  '{what} is not the address of a device, as 192.168.1.50 is.':
      '{what} は端末のアドレスではありません。192.168.1.50 のように書きます。',
  'A name for a server that rules go by, or for the nearest of several.':
      'ルールで使うサーバーの名前です。複数なら最も近いものを使います。',
  'A name for a server that rules go by, or for the nearest of several. It needs servers and the adapter.':
      'ルールで使うサーバーの名前です。複数なら最も近いものを使います。サーバーとアダプターが必要です。',
  'It is not a rule.': 'ルールではありません。',
  '{name} cannot name a lane.': '{name} は支線の名前にできません。',
  'A lane\'s name has letters, digits, - and _, 32 at most.':
      '支線の名前に使えるのは文字、数字、-、_ で、32 文字までです。',
  'As it says': 'スクリプトの指定',
  'In Lua, what it goes by: \'Tokyo\', or \'direct\'. Or a file, as route.lua.':
      'Lua で行き先（\'Tokyo\'、\'direct\' など）を返します。route.lua のようなファイル名でもかまいません。',
  'It says yes or no: choose a way for it.': '真偽だけが返ります。経由を選んでください。',
  '{name} is no server and no lane that is written out in it.':
      '{name} は、スクリプトに書かれたサーバーや支線ではありません。',
  'What it says is not where to go.': 'スクリプトが返したものは行き先ではありません。',
  // What is asked first.
  'An application': 'アプリケーション',
  'started by {name}': '{name} が起動',
  'Waiting for an answer': '回答待ち',
  'All later': 'すべて後で',
  'Allow': '許可',
  'Allowed': '許可済み',
  'Not answered': '未回答',
  'Ask again': '次回確認する',
  'Change the answer': '回答を変更',
  'Asked': '確認',
  'Ask first': '先に確認',
  'Program tree': 'プログラムと子',
  'The program, and all that it starts.': 'そのプログラムと、そこから起動するすべてのプログラムです。',
  'Asked once for each site. Once allowed, it goes by the rules below.':
      'サイトごとに 1 度確認します。許可すると、下のルールに従います。',
  'Only a rule about who connects can ask first.':
      '先に確認できるのは、プログラム、ポート、端末、Lua のルールだけです。',
  'Nobody can be asked here.': 'ここでは確認できません。',
  'Answer': '回答',
  'Time': '日時',
  // What is wrong with a line of Lua.
  'By its file name. A script goes by its own, as fetch.py.':
      'ファイル名で指定します。スクリプトは fetch.py のように、それ自体の名前で指定します。',
  'Line {n}: {why}': '{n} 行目：{why}',
  'line {n}': '{n} 行目',
  'It fails for some connections ({what}): {why}': '一部の接続で失敗します（{what}）：{why}',
  'There is no word {name}.': '{name} という語はありません。',
  'There is no word {name}. A server or a lane is written in quotes: {quoted}.':
      '{name} という語はありません。サーバーや支線の名前は引用符で囲みます：{quoted}。',
  'There is no word {name}. It is {word}, in lower case.':
      '{name} という語はありません。小文字で {word} と書きます。',
  'It is empty.': '内容がありません。',
  'Write elseif as one word.': 'elseif は 1 語で書きます。',
  'not applies only to what follows it. Write ~= instead.':
      'not は直後の語にだけかかります。~= を使ってください。',
  'A table of {n} is built for every connection. Put the names in a file, and use list(\'names.txt\').':
      '{n} 件の表が接続のたびに作り直されます。名前はファイルに入れ、list(\'names.txt\') で調べてください。',
  '{name} needs its text written out: {name}(\'…\').':
      '{name} には文字列をそのまま書きます：{name}(\'…\')。',
  'There is no value to take {name} from.': '{name} を取り出す値がありません。',
  '{a} cannot be compared with {b}.': '{a} と {b} は比べられません。',
  'A pattern cannot end in %.': 'パターンの末尾に % は使えません。',
  '{what} cannot be used in a pattern.': 'パターンに {what} は使えません。',
  'A [ in the pattern has no ].': 'パターンの [ に対応する ] がありません。',
  'The pattern {what} cannot be read.': 'パターン {what} を読み取れません。',
  '{name} is a number: {n}, without quotes.': '{name} は数値です。引用符なしで {n} と書きます。',
  'weekday is a number from 1, Monday, to 7.': 'weekday は 1（月曜）から 7 までの数値です。',
  '{name} is a number from {from} to {to}.': '{name} は {from} から {to} までの数値です。',
  '{name} is true or false. Write {name}, or not {name}.':
      '{name} は真偽です。{name} または not {name} と書きます。',
  '{name} is text, in quotes.': '{name} は文字列です。引用符で囲みます。',
  '{name} is in lower case: {what}.': '{name} は小文字です。{what} と書きます。',
  'path has / between its parts, on Windows too.':
      'path の区切りは、Windows でも / です。',
  'app is the file name alone. The whole path is path.':
      'app はファイル名だけです。フルパスは path を使います。',
  'time is written as \'07:30\'.': 'time は \'07:30\' のように書きます。',
  '{name} is one address. For a network write cidr(\'{what}\').':
      '{name} は 1 つのアドレスです。ネットワークは cidr(\'{what}\') と書きます。',
  'device is one address. For a network add a rule of the kind Device.':
      'device は 1 つのアドレスです。ネットワークには「端末」のルールを追加してください。',
  '{name} is an address, as 192.168.1.50.': '{name} は 192.168.1.50 のようなアドレスです。',
  'A name in other letters is written as it is asked for, beginning with xn--.':
      '英字以外のドメイン名は xn-- で始まる形で書きます。',
  '* has no meaning here. For the name and all under it write suffix(\'{what}\').':
      'ここでは * に特別な意味はありません。その下のすべてを含めるには suffix(\'{what}\') と書きます。',
  'host is the name alone, as www.example.com.':
      'host は www.example.com のようなドメイン名だけです。',
  'The site of that is {site}. For the name alone write host == \'{what}\'.':
      'そのサイトは {site} です。そのドメイン名だけなら host == \'{what}\' と書きます。',
  '. in a pattern is any character. For the name and all under it write suffix(\'{what}\').':
      'パターンの . は任意の 1 文字です。その下のすべてを含めるには suffix(\'{what}\') と書きます。',
  'Port 53 is DNS, which yamabiko answers itself. Use a rule about names.':
      'ポート 53 は DNS で、yamabiko が自分で応答します。ドメイン名のルールを使ってください。',
  'There is no {name}=. There are {words}.': '{name}= はありません。使えるのは {words} です。',
  'Its address decides. Add addr=.': 'アドレスで決まります。addr= を加えてください。',
  'It should go by {want}, and goes by {goes}.': '{want} を通るはずが、{goes} を通ります。',
  'It should go by {want}: {why}': '{want} を通るはずです：{why}',
  '{what} is not valid.': '{what} は正しくありません。',
  'It needs host= or addr=.': 'host= または addr= が必要です。',
  'A server has yet to answer.': 'サーバーの応答を待っています。',
  '{a} and {b} cannot be put together ({what}).':
      '{a} と {b} は組み合わせられません（{what}）。',
  'What is called there is not a function.': '呼び出しているのは関数ではありません。',
  'That is by the rule {rule}.': 'ルール {rule} によります。',
  'run by {name}': '{name} で実行',
  'Goes before the rules. Drag it to give it another place.':
      'ほかのルールより先に使います。ドラッグで順番を変えられます。',
  'Today': '今日',
  'Mon': '月',
  'Tue': '火',
  'Wed': '水',
  'Thu': '木',
  'Fri': '金',
  'Sat': '土',
  'Sun': '日',
  'Tried for {at}': '{at} として試しました',
  'The rules as they are now cannot be used, and those before hold: {why}':
      'いまのルールは使えないため、前のルールのまま動いています：{why}',
  'Blocked by your answer': '回答によりブロック',
  'Too many connections wait': '待っている接続が多すぎます',
  'nearest of {n}': '{n} 台のうち最も近いもの',
  'Add a lane': '支線を追加',
  'Resolvers for the adapter': 'アダプターのリゾルバー',
  'Asked through the tunnel.': 'トンネル経由で問い合わせます。',
  'Where names are asked': 'ドメイン名の問い合わせ先',
  'With resolvers of its own, the adapter asks through the tunnel.':
      'アダプターにリゾルバーを設定すると、トンネル経由で問い合わせます。',
  'The usual ones': '既定のもの',
  'These': '指定する',
  'The system\'s, left as they are': 'システムの設定のまま',
  'Sorting names': 'ドメイン名の振り分け',
  'Sort names': 'ドメイン名で振り分ける',
  'Off: by address alone.': 'オフの場合はアドレスだけで振り分けます。',
  'A probe through the tunnel asks what a client on a domestic network would be told, and the name goes direct where the answer is domestic.':
      'トンネル経由のプローブで、国内ネットワークのクライアントならどう答えられるかを尋ね、答えが国内なら直結にします。',
  'Keep what probes found': 'プローブの結果を保存',
  'Across restarts, encrypted for this user alone. Turned off, what was kept is deleted.':
      '再起動後も保持し、このユーザー専用に暗号化します。オフにすると、保存済みのものは削除されます。',
  'Do not wait for new names': '初めての名前を待たない',
  'One not asked for in the last hour is answered at once, by an address that stands for it until its own is here. The first visit to a site is a round trip sooner. The server has to be as new as this.':
      'ここ 1 時間に問い合わせのなかった名前には、本当のアドレスが届くまで代わりのアドレスをすぐに返します。初めて開くサイトが 1 往復ぶん早く開きます。サーバーもこの版以降である必要があります。',
  'Who is asked': '問い合わせ先',
  'Resolvers for names that go direct': '直結するドメイン名のリゾルバー',
  'Asked outside the tunnel. An address, or an https:// address to ask over HTTPS.':
      'トンネルの外で問い合わせます。アドレス、または HTTPS で問い合わせる https:// のアドレスを書きます。',
  'Resolvers for probes': 'プローブ用のリゾルバー',
  'Asked through the tunnel. They must honour the client-subnet option. An https:// address is asked over HTTPS, and is written with an address for its host.':
      'トンネル経由で問い合わせます。クライアントサブネット（ECS）オプションに対応している必要があります。https:// のアドレスは HTTPS で問い合わせ、ホストはアドレスで書きます。',
  'The network a probe asks for': 'プローブで名乗るネットワーク',
  'A domestic network, /16 to /24: the probe asks what a client there would be told.':
      '国内のネットワーク（/16〜/24）。プローブは、そこのクライアントならどう答えられるかを尋ねます。',
  'Category': 'カテゴリ',
  'Lists': '一覧',
  'Lists at an address are fetched again after': 'アドレスで指定した一覧を取得し直す間隔',
  'A rule may name a list by its https address. A copy is kept, and fetched again once it is this old. 0 fetches a list once and keeps it.':
      'ルールでは一覧を https のアドレスで指定できます。コピーを保存し、この時間が過ぎると取得し直します。0 なら一度だけ取得してそのまま使います。',
  'Answers kept past their time': '期限切れの応答を使い続ける時間',
  'An answer through the tunnel is given again this long after it ran out, while a new one is fetched. 0 keeps none.':
      'トンネル経由の応答は、期限が切れてもこの時間だけ再利用し、その間に新しい応答を取得します。0 なら保持しません。',
  'How this machine uses the tunnel': 'このマシンでのトンネルの使い方',
  'Mode': 'モード',
  'A SOCKS5 and HTTP proxy: what is pointed at it goes through the tunnel, the rest does not. No administrator rights.':
      'SOCKS5／HTTP プロキシ：それに向けた通信だけがトンネルを通ります。管理者権限は不要です。',
  'A network adapter: everything on this machine goes through the tunnel but what the routing keeps direct. Needs administrator rights.':
      'ネットワークアダプター：経路設定で直結にしたもの以外、このマシンのすべての通信がトンネルを通ります。管理者権限が必要です。',
  'Adapter': 'アダプター',
  'The proxy': 'プロキシの設定',
  'Listens at': '待ち受けアドレス',
  '127.0.0.1 serves this machine alone. 0.0.0.0 serves the devices on its private networks too: the Devices page gives each a key.':
      '127.0.0.1 はこのマシン専用です。0.0.0.0 にすると、同じプライベートネットワークの機器も使えます。「機器」ページで機器ごとにキーを発行します。',
  'Networks served beside the private ones': 'プライベートネットワーク以外に提供するネットワーク',
  'Beyond the private networks a key is always asked.':
      'プライベートネットワークの外では、必ずキーを求めます。',
  'Devices that need no key': 'キーが不要な機器',
  'For what cannot give one: a television, a console.':
      'キーを入力できない機器（テレビやゲーム機）用です。',
  'The adapter': 'アダプターの設定',
  'This machine\'s address inside the tunnel, with its network. Each client of an exit has its own. With IPv6 through the tunnel, its IPv6 address follows after a comma: 10.9.0.2/24,fd09::2/64.':
      'トンネル内でのこのマシンのアドレスとネットワーク。同じ出口のクライアントはそれぞれ別のものを使います。IPv6 をトンネル経由にする場合は、カンマの後ろに IPv6 アドレスを書きます：10.9.0.2/24,fd09::2/64。',
  'Name': '名前',
  'Let connections in': '着信を許可',
  'From the other clients of a server that lets its clients reach each other. Off, nothing at the server\'s side can open a connection to this machine.':
      '同じサーバーのほかのクライアントから、この端末への接続を許可します（サーバーがクライアント間の通信を許可している場合）。オフのとき、サーバー側からこの端末へは接続できません。',
  'Largest packet': '最大パケット',
  'The adapter\'s MTU: what an application\'s packet may measure before the tunnel wraps it.':
      'アダプターの MTU。トンネルが包む前の、アプリのパケットの最大サイズです。',
  'Gateway for the devices at home': '家庭内機器のゲートウェイ',
  'On Linux. A device that takes this machine as its gateway is carried as this machine\'s own traffic is.':
      'Linux のみ。このマシンをゲートウェイにした機器の通信は、このマシン自身の通信と同じように運ばれます。',
  'Carry the traffic of devices that route through this machine':
      'このマシンを経由する機器の通信を運ぶ',
  'Set the device\'s gateway and DNS server to this machine\'s address, by hand or in the router.':
      '機器のゲートウェイと DNS サーバーを、手動またはルーターでこのマシンのアドレスに設定します。',
  'Their networks': '機器のネットワーク',
  'Left empty: the private networks this machine is on.':
      '空欄の場合：このマシンが属するプライベートネットワーク。',
  'Streams': 'ストリーム',
  'For an exit that takes streams. Others are served as packets whatever is set here.':
      'ストリームに対応した出口向けです。それ以外の出口には、ここの設定にかかわらずパケットで送ります。',
  'TCP as streams': 'TCP をストリームで送る',
  'A TCP connection ends here and the exit opens its own, the long way carried by the stream layer. Off, it goes as packets through the tunnel.':
      'TCP 接続はここで終端し、出口が別の接続を開きます。長い区間はストリーム層が運びます。オフにすると、パケットのままトンネルを通ります。',
  'UDP as datagrams on streams': 'UDP をストリーム上のデータグラムで送る',
  'For an exit that cannot forward UDP itself. As fast as without, but games and calls rarely connect straight to the other side. Needs an exit newer than 312.25.':
      '出口が UDP を転送できない場合に使用します。速度はオフのときと同等ですが、ゲームや通話は相手と直接接続できないことが多くなります。312.25 より新しい出口が必要です。',
  'Let HTTP/3 through': 'HTTP/3 を通す',
  'Off, browsers use TCP, which is faster through the tunnel.':
      'オフのとき、ブラウザーは TCP を使います。トンネル経由ではその方が速くなります。',
  'Transport and disguise': '転送方式と偽装',
  'Each server has its own.': 'サーバーごとに設定します。',
  'UDP unless the path does not pass it.': '経路が UDP を通さない場合を除き、UDP を使います。',
  'The server has to run with -transport auto.':
      'サーバーも -transport auto で動かす必要があります。',
  'It needs WinDivert\'s two files beside yamabiko.exe, and a game\'s anti-cheat may refuse its driver.':
      'WinDivert の 2 つのファイルを yamabiko.exe と同じフォルダーに置く必要があります。ゲームのアンチチートがそのドライバーを拒むことがあります。',
  'Fake-TCP': 'fake-TCP',
  'UDP, or fake-TCP where it is faster': 'UDP、速ければ fake-TCP',
  'A server from 312.25 on follows it.': 'サーバーが合わせます（312.25 以降）。',
  'Each datagram begins': '各データグラムの先頭',
  'As suits the connection': '接続に合わせる',
  'With nothing fixed': '固定の内容なし',
  'As a TLS record': 'TLS レコード風',
  'As a visit to a site': 'サイトの閲覧に見せる',
  'None': 'なし',
  'Site': 'サイト',
  'Empty: chosen, and changed where the network cuts it off. Of several, with commas, one that gets through is used.':
      '空欄の場合は自動で選び、遮断されると切り替えます。カンマ区切りで複数入力すると、通るものを使います。',
  'The network cuts this one off: another is visited.':
      'このサイト名はネットワークに遮断されるため、別のサイトを使用しています。',
  'Paths and sessions': '経路とセッション',
  'Each has its own source port, which routers may send another way. Traffic takes all that add speed.':
      '経路ごとに送信元ポートが異なり、別のルートを通ることがあります。速くなる経路はすべて使います。',
  'A new session about every': '新しいセッションに切り替える間隔（おおよそ）',
  'From fresh source ports, with a handshake of its own; connections go on across it. Empty: 15 minutes for one that looks like a visit to a site, never for another. 0: never.':
      '新しい送信元ポートと独自のハンドシェイクで作り直します。接続はそのまま続きます。空欄：サイトの閲覧に見せるものは約 15 分、それ以外は切り替えない。0：切り替えない。',
  'When a flow is cut, go on by another': 'フローが切られたら別のフローで続ける',
  'Some networks end each after a few dozen packets. Off, the session is made anew.':
      '数十パケットでフローを切るネットワークがあります。オフの場合、切られるとセッションを作り直します。',
  'Keepalive every': 'キープアライブの間隔',
  'What an idle session sends so that the path keeps it.':
      'アイドル中のセッションを経路に保持させるために送ります。',
  'Sizes the path drops': '経路が破棄するサイズ',
  'Sizes to keep out of': '避けるサイズ',
  'Some paths drop datagrams of certain sizes.': '経路によっては特定のサイズのデータグラムを破棄します。',
  'Measured': '自動検出',
  'A datagram of a dropped size': '破棄されるサイズのデータグラム',
  'Whichever costs less': 'コストの小さいほう',
  'Pad it': '詰める',
  'Split it': '分割する',
  'Keep measuring': '測定を続ける',
  'The sizes dropped are found at the start and followed as they change.':
      '破棄されるサイズを起動時に調べ、変化に追従します。',
  'Find the largest size that passes whole': '分割されずに通る最大サイズを探す',
  'Wait for a missing packet': '欠けたパケットを待つ時間',
  'Long enough for its repair to come. Empty: 40 ms.':
      '修復パケットが届くだけの長さにします。空欄なら 40 ms。',
  'Packets held behind a missing one': '欠けたパケットの後ろに溜める数',
  'Past this the wait ends. Empty: 256.': '超えると待つのをやめます。空欄なら 256。',
  'Put packets back in order': 'パケットの順序を戻す',
  'On a path that reorders, the TCP inside resends for nothing.':
      '順序が入れ替わると、内側の TCP が無駄に再送します。',
  'Repair packets': '修復パケット',
  'Lost packets are rebuilt from repair packets sent beside them, with no wait for a resend. Set on both ends.':
      '失われたパケットを、一緒に送る修復パケットから再構成し、再送を待ちません。両端で設定します。',
  'Send repair packets': '修復パケットを送る',
  'As many as the loss measured calls for.': '測定した損失に応じた数を送ります。',
  'Packets to a group': '1 グループのパケット数',
  'Repairs to a group at least': '1 グループあたりの最小修復数',
  'Sent even while nothing is lost. 0 leaves a clean path without them.':
      '損失がなくても送ります。0 なら、損失のない経路では送りません。',
  'Loss to be left after repair': '修復後に残してよい損失率',
  'Repairs are added until the loss comes under it. Empty: the program\'s own figure.':
      '損失がこれを下回るまで修復を増やします。空欄：既定値。',
  'Ask again for what repair could not rebuild': '修復できなかった分を再要求する',
  'Pacing': 'ペーシング',
  'Experimental. Set on both ends.': '実験的機能です。両端で設定します。',
  'Pace at the path\'s rate': '経路のレートでペーシングする',
  'What the adapter carries as packets.': 'アダプターがパケットのまま運ぶ通信が対象です。',
  'This panel and other tools': 'このパネルとほかのツール',
  'This application': 'このアプリ',
  'Control address': '制御アドレス',
  'unix:yamabiko.sock, a file beside this configuration that only who may change it can use, or 127.0.0.1:PORT. Now: {address}.':
      'unix:yamabiko.sock（この設定ファイルの隣に置かれ、設定を変更できる人だけが使えます）か、127.0.0.1:ポート番号。現在は {address} です。',
  'Metrics address': 'メトリクスのアドレス',
  'Figures for Prometheus at /metrics. Empty: none.':
      'Prometheus 用の数値を /metrics で提供します。空欄：提供しない。',
  'Say more in the log': '詳細ログ',
  'On a timer': '定期的に行うこと',
  'Choose the obfuscation\'s prefix again every': '難読化の先頭の形を選び直す間隔',
  'Both are tried and the better is kept. Needs obfuscation. Empty: never.':
      '両方を試し、良いほうを残します。難読化が必要です。空欄：行わない。',
  'Write the path\'s figures to the log every': '経路の数値をログに書く間隔',
  'Loss, delay and what repair did, as a summary. Empty: never.':
      '損失、遅延、修復の結果をまとめて書きます。空欄：書かない。',
  'seconds': '秒',
  'minutes': '分',
  'hours': '時間',
  'Another server has that name.': '同じ名前のサーバーがあります。',
  'Hide': '隠す',
  'what to call it': '呼び名',
  'Empty: the password the exits share.': '空欄：出口が共有しているパスワードを使います。',
  'Disguise': '偽装',
  'Done': '完了',

  // The settings page, section by section.
  'As a proxy yamabiko does not go by servers yet: it goes by the exits below. Servers are for the adapter.':
      'プロキシとして使う場合、yamabiko はまだサーバーを使えません。下の出口を使います。サーバーはアダプター用です。',
  'As a proxy yamabiko does not go by servers yet: it needs an exit that shares the password, and the servers have to be taken out before this is saved.':
      'プロキシとして使う場合、yamabiko はまだサーバーを使えません。パスワードを共有する出口が必要で、保存する前にサーバーを取り除く必要があります。',
  'Machines': '端末',
  'My machines': '自分の端末',
  '{n} of {all} online': 'オンライン {n} / {all}',
  'Needs yamabiko to run as a network adapter (Settings).':
      'yamabiko をネットワークアダプターとして動かす必要があります（設定）。',
  'Machine': '端末',
  'Networks behind it': '配下のネットワーク',
  'Exit': '出口',
  'This machine': 'この端末',
  'Offline': 'オフライン',
  'via another machine': '別の端末を経由',
  'via {name}': '{name} 経由',
  '{name} via {by}': '{name}（{by} 経由）',
  'Relay': '中継',
  'over its own connection': '自身の回線を使用',
  'Direct, over its own connection.': '直結（自身の回線を使用）。',
  'Exit for {name}': '{name} の出口',
  'Exit for this machine': 'この端末の出口',
  'Exit for the clients of {name}': '{name} のクライアントの出口',
  'Non-stop': '直通',
  'Automatic': '自動',
  'Fastest': '最速',
  'Choose a route': '経路を選択',
  'Exit for its clients': 'クライアントの出口',
  'Change': '変更',
  'unreachable': '接続できません',
  'Clients': 'クライアント',
  'Client': 'クライアント',
  'None yet.': 'まだありません。',
  'with the shared password': '共通パスワードを使用',
  'Restart': '再起動',
  'up {n} d': '稼働 {n} 日',
  'up {n} h': '稼働 {n} 時間',
  'up {n} min': '稼働 {n} 分',
  'Commands': 'コマンド',
  'What the server accepts; each client chooses.':
      '受け付ける方式です。各クライアントがこの中から選びます。',
  'UDP and fake-TCP': 'UDP と fake-TCP',
  'One port or a range, such as :15300-15310.': 'ポート番号または範囲（例：:15300-15310）。',
  'Speed limit': '速度の上限',
  'For everything it sends: the speed of its line, such as 200M.':
      '送信全体の上限です。回線の速度を指定します（例：200M）。',
  'Site shown to probes': '外部に見せるサイト',
  'A probe is answered with this site. Empty: the site each client names.':
      '探査に対してこのサイトで応答します。空欄：各クライアントが指定したサイト。',
  'Off, downloads are slow on a path that loses packets.':
      'オフにすると、損失のある経路でダウンロードが大幅に遅くなります。',
  'Internet exit': 'インターネットへの出口',
  'For traffic that goes as packets: DNS, games, ping.':
      'パケットのまま運ぶ通信（DNS、ゲーム、ping）が対象です。',
  'For traffic that goes as packets.': 'パケットのまま運ぶ通信が対象です。',
  'Other settings': 'その他の設定',
  'Find': '検索',
  'Applying restarts the server. If it cannot be reached afterwards, it returns to the old settings within a minute.':
      '適用するとサーバーが再起動します。接続できない場合は、1 分以内に自動で元の設定に戻ります。',
  'Restarting with the new settings … {n} s': '新しい設定で再起動中… {n} 秒',
  'The new settings are in effect.': '新しい設定が有効になりました。',
  'The new settings are in effect, but it can now be reached only via another machine: check that the new port is open.':
      '新しい設定が有効になりましたが、現在は別の端末を経由しないと接続できません。新しいポートが開いているか確認してください。',
  'Saved and in effect.': '保存して反映しました。',
  'Undo': '元に戻す',
  'Apply 1 change': '1 件の変更を適用',
  'Apply {n} changes': '{n} 件の変更を適用',
  'Run': '実行',
  'Stop': '停止',
  'stopped': '停止しました',
  'Client links': 'クライアント用リンク',
  'Version': 'バージョン',
  'Options': 'オプション一覧',
  'Copy': 'コピー',
  'Cannot be managed from this machine.': 'この端末からは管理できません。',
  'It could not be reached with the new settings and has returned to the old ones. Its log gives the reason.':
      '新しい設定では接続できず、元の設定に戻りました。理由はログにあります。',
  'It cannot start with these settings: {why}': 'この設定では起動できません：{why}',
  'Another machine has this name.': '同じ名前の端末があります。',
  'It joined before this machine: changing it takes the network key.':
      'この端末より先に参加した端末です。変更にはネットワークキーが必要です。',
  'Not the key of this network.': 'このネットワークのキーではありません。',
  'The text is incomplete. Copy all of it.': '内容が途中で切れています。全体をコピーしてください。',
  'a–z, digits and - only': '使用できるのは英小文字、数字、- です',
  'Copied': 'コピーしました',
  'Join': '参加',
  'New network': 'ネットワークを新規作成',
  'This machine is the first in it; add others afterwards.':
      'この端末が 1 台目になります。ほかの端末は後から追加します。',
  'Create': '作成',
  'Save the network key': 'ネットワークキーを保存してください',
  'It is shown only once. Whoever holds it controls the network. It recovers the network if all its machines are lost.':
      '表示されるのは一度だけです。このキーを持つ人はネットワーク全体を管理できます。すべての端末を失ったときの復旧に使用します。',
  'Saved in a safe place other than this machine': 'この端末以外の安全な場所に保存しました',
  'Personal computer': '個人用パソコン',
  'Add a machine': '端末を追加',
  'Reaches and manages the other machines, and can add more.':
      'ほかの端末への接続と管理、端末の追加ができます。',
  'Relays traffic for the other machines and serves as their exit. It cannot reach them itself.':
      'ほかの端末の通信を中継し、出口になります。ほかの端末には接続できません。',
  'Run this on the server as root, then start the server with -mesh {dir}.':
      'サーバーで root として実行し、その後 -mesh {dir} を付けてサーバーを起動します。',
  'for one machine': '1 台限り',
  'valid until {when}': '{when} まで有効',
  'Permissions': '権限',
  'Reach other machines': 'ほかの端末に接続',
  'Relay for other machines': 'ほかの端末の通信を中継',
  'Use other machines as exits': 'ほかの端末を出口として使用',
  'Be an exit for other machines': 'ほかの端末の出口になる',
  'Manage other machines': 'ほかの端末を管理',
  'Add and remove machines': '端末の追加と除外',
  'Other machines reach them via this one.': 'ほかの端末はこの端末を経由して接続します。',
  'Public address': '外部アドレス',
  'Needed where a router forwards a port to it. A server with a public address of its own needs none.':
      'ルーターがポートを転送している場合に指定します。グローバルアドレスを持つサーバーでは不要です。',
  'Network key': 'ネットワークキー',
  'Needed because it joined before this machine.': 'この端末より先に参加した端末の変更に必要です。',
  'Remove from network': 'ネットワークから除外',
  'Remove {name} from the network?': '{name} をネットワークから除外しますか？',
  'It will no longer reach the other machines. To return, it has to be added again.':
      '除外すると、ほかの端末に接続できなくなります。元に戻すには、もう一度追加してください。',
  'It will no longer reach the other machines. It added the machines below; those ticked stay.':
      '除外すると、ほかの端末に接続できなくなります。次の端末はこの端末が追加したものです。チェックした端末は残ります。',
  'Leave the network?': 'ネットワークから退出しますか？',
  'This machine will need a new invitation to return.': '再び参加するには、新しい招待が必要です。',
  'Leave network': 'ネットワークから退出',
  'Invitation': '招待',
  'Withdraw': '取り消し',
  'Joining …': '参加処理中…',
  'An invitation is for one machine and valid for a day. If this one fails, request another.':
      '招待は 1 台限り、有効期間は 1 日です。参加できない場合は、新しい招待を発行してください。',
  'No answer from the internet. The connection here may be down, or not let UDP through.':
      'インターネットから応答がありません。この回線が切れているか、UDP が通らない可能性があります。',
  'The other machine does not answer. Check that it is on and yamabiko runs there.':
      '相手の端末が応答しません。電源が入っていて、yamabiko が動作しているか確認してください。',
  'The routers in between do not allow a direct connection. Turn on IPv6 at both ends, or add a server to the network.':
      'ルーターの制限により直接接続できません。両側で IPv6 を有効にするか、ネットワークにサーバーを追加してください。',
  'No direct way': '直接接続不可',
  'This machine was removed from the network': 'この端末はネットワークから除外されました',
  'A new invitation lets it join again.': '新しい招待で再び参加できます。',
  'Join again': '再参加',
  'Edit or remove': '変更・除外',
  'No machine in this network can be reached from the internet yet, so a new one could not connect. Add a server first.':
      'インターネットから接続できる端末がまだないため、新しい端末は参加できません。先にサーバーを追加してください。',
  'Next': '次へ',
  'IP address': 'IP アドレス',
  'Needed only to change its permissions or the networks behind it.':
      '権限または配下のネットワークを変更する場合にのみ必要です。',
  'Choose an exit': '出口を選択',
  'Shared folders': '共有フォルダー',
  'Remote desktop': 'リモートデスクトップ',
  'Other ports': 'その他のポート',
  'Copied: {what}': 'コピーしました：{what}',
  'Share': '共有',
  'Share from {name}': '{name} のサービスを共有',
  'Share what is on it': 'サービスを共有',
  'Only what is ticked can be reached.': 'チェックした項目にのみ接続できます。',
  'internet access through it': 'この端末を経由したインターネット接続',
  'Other ports ({n})': 'その他のポート（{n}）',
  'Another port or address': 'その他のポートまたはアドレス',
  'Not a port or an address: {what}': 'ポートまたはアドレスとして無効です：{what}',
  'Shared with': '共有先',
  'Someone new': '新しい相手',
  'Send it to them. They paste it on the Machines page of yamabiko, or scan the code with a phone.':
      '相手に送ってください。相手は yamabiko の「端末」ページに貼り付けるか、スマートフォンでコードを読み取ります。',
  'Paste it on the Machines page of the other machine, or scan the code with a phone.':
      '追加する端末の yamabiko で「端末」ページに貼り付けるか、スマートフォンでコードを読み取ります。',
  'Receive a share': '共有を受け取る',
  'Receive': '受け取る',
  'Paste what you were sent': '受け取った内容を貼り付け',
  'Stop sharing with {name}?': '{name} との共有を停止しますか？',
  'It loses access at once.': '相手はすぐに接続できなくなります。',
  'Stop sharing': '共有を停止',
  'Not used yet': '未使用',
  'Shared by others': '共有された端末',
  'Shared with others': 'ほかの人との共有',
  'No longer shared': '共有は終了しました',
  'Connecting …': '接続中…',
  'Remove this share': 'この共有を削除',
  'Neither an invitation nor a share.': '招待または共有として無効です。',
  'Paste an invitation from another machine, or a share.':
      '別の端末の招待、またはほかの人からの共有を貼り付けます。',
  'This share was used, has expired or was withdrawn.':
      'この共有は使用済み、期限切れ、または取り消されています。',
  'This invitation is no longer valid': '招待は無効です',
  'It was used, has expired or was withdrawn. Request another.':
      '使用済み、期限切れ、または取り消されています。新しい招待を発行してください。',
  'Optional. This machine then connects to it there. Default port: 15300.':
      '任意。指定するとこの端末から接続します。既定のポートは 15300 です。',
  'Find each other without a server': 'サーバーなしで互いを検索',
  'Where no machine can be reached directly, their addresses are exchanged, encrypted, through the public table of BitTorrent (DHT).':
      '直接接続できる端末がない場合、BitTorrent の公開ネットワーク（DHT）で暗号化したアドレスを交換します。',
  'A server\'s link, the address of a subscription, or an invitation':
      'サーバーのリンク、サブスクリプションのアドレス、または招待・共有',
  'No server: only my own machines': 'サーバーなしで、自分の端末だけに接続',
  'Version {release} is out.': '{release} が公開されました。',
  'Version {release} is out, for {names}.':
      '{release} が公開されました。更新できる端末: {names}',
  'this machine': 'この端末',
  'Updating this machine …': 'この端末を更新しています…',
  'Updating {name} …': '{name} を更新しています…',
  'This machine could not be updated: {error}': 'この端末を更新できませんでした: {error}',
  '{name} could not be updated: {error}': '{name} を更新できませんでした: {error}',
  'it did not run as it should and is {version} again. Its log says why.':
      '正常に動作しなかったため {version} に戻しました。原因はログにあります。',
  'Version {release} is installed. Reopen the panel to finish.':
      '{release} をインストールしました。パネルを開き直すと更新が完了します。',
  'Reopen': '開き直す',
  'Continue': '続ける',
  'yamabiko is not running. Its configuration is read-only.':
      'yamabiko は停止中です。設定は表示のみです。',
};

/// The Chinese table (Simplified), key for key what the Japanese one has.
const Map<String, String> zh = {
  // The bar across the top, the tray and the look.
  'Service': '运行',
  'Names': '域名',
  'Connections': '连接',
  'Log': '日志',
  'Settings': '设置',
  'In service': '运行中',
  'No contact': '无响应',
  'Stopping': '正在停止',
  'Starting': '正在启动',
  'Restart service': '重新启动',
  'Stop service': '停止运行',
  'Line colour': '线路颜色',
  'Day': '浅色',
  'Night': '深色',
  'As the system': '跟随系统',
  'panel {version}': '面板 {version}',
  'Language': '语言',
  'Close': '关闭',
  'Minimise': '最小化',
  'Maximise': '最大化',
  'Restore': '还原',
  'Show': '显示',
  'Run at startup': '开机启动',
  'Quit': '退出',
  'Saved. yamabiko takes its settings when it starts.':
      '已保存。设置在 yamabiko 启动时生效。',
  'Saved.': '已保存。',
  'Saved. Some of it takes effect when yamabiko starts again.':
      '已保存，部分设置需重启后生效。',
  'The new settings are not in effect yet, and yamabiko goes on by those before: {why}':
      '新设置尚未生效，仍按原设置运行：{why}',
  'Saved. Restart yamabiko for the settings to take effect.':
      '已保存。重新启动 yamabiko 后设置生效。',
  'Later': '稍后',
  'Changes here are not saved': '有未保存的修改',
  'yamabiko was asked to stop and still answers': '已要求 yamabiko 停止，但它仍在响应',
  'yamabiko could not be stopped: {error}': '无法停止 yamabiko：{error}',
  'yamabiko could not be started: {error}': '无法启动 yamabiko：{error}',
  // The service page.
  'Service stopped': '已停止运行',
  'Stopped': '已停止',
  'The system ended the VPN, most likely for the memory it took.':
      'VPN 已被系统终止，可能是内存占用超过了系统限制。',
  'Service suspended': '运行中断',
  'yamabiko was stopped from this panel.': '已从本面板停止 yamabiko。',
  'yamabiko does not answer at\n{address}': 'yamabiko 在以下地址没有响应：\n{address}',
  'Start service': '开始运行',
  'Try again': '重试',
  'Start yamabiko with control = "unix:yamabiko.sock" in its configuration, or put it beside this panel to start it from here.':
      '请在配置中加入 control = "unix:yamabiko.sock" 后启动 yamabiko，或将其放入本面板所在的文件夹，再从这里启动。',
  'Paste': '粘贴',
  'Its networks stay off the tunnel.': '该国的网段直连。',
  'Start with {system}': '随 {system} 启动',
  'Start with {system}, and ask for rights only this once':
      '随 {system} 启动，仅需授权一次',
  'Remove from the services of {system}': '从 {system} 服务中移除',
  'Connecting': '正在连接',
  'Connecting to {name}': '正在连接 {name}',
  'Version {beside} is beside this panel, and {runs} runs.':
      '面板所在文件夹中为 {beside}，正在运行的为 {runs}。',
  'Service status': '运行状况',
  'not checked yet': '尚未检查',
  'as of {time}': '截至 {time}',
  'Check': '检查',
  'in use': '使用中',
  'not checked': '未检查',
  'no answer': '无响应',
  '{detail} · restart': '{detail} · 需重启',
  'Changing to {name} …': '正在换乘到 {name} …',
  'This session is under its post-quantum keys (ML-KEM-768)':
      '本会话已受抗量子密钥（ML-KEM-768）保护',
  'Connections begun on {name} finish there; new ones go here.':
      '已有连接继续经 {name}，直至结束；新连接经当前出口。',
  '{name} · 1 connection finishing': '{name} · 1 个连接尚未结束',
  '{name} · {n} connections finishing': '{name} · {n} 个连接尚未结束',
  'Now at {name}, in {secs} s.': '已换乘到 {name}（{secs} 秒）。',
  'Now at {name}, in {secs} s. A connection under way finishes at {from}.':
      '已换乘到 {name}（{secs} 秒）。1 个已有连接仍经 {from}，直至结束。',
  'Now at {name}, in {secs} s. {n} connections under way finish at {from}.':
      '已换乘到 {name}（{secs} 秒）。{n} 个已有连接仍经 {from}，直至结束。',
  'Could not reach {name}: nothing changed.': '无法连接 {name}，未作更改。',
  'The move failed: {error}': '换乘失败：{error}',
  'Move to {name}': '换乘到 {name}',
  'yamabiko restarts to move between nodes. The tunnel is down for a few seconds while it does.':
      '切换节点需要重新启动 yamabiko，期间隧道将中断数秒。',
  'yamabiko moves between nodes when it starts. This records {name} as the node to start on; restart yamabiko to move.':
      'yamabiko 仅在启动时切换节点。{name} 将记录为启动节点，重新启动 yamabiko 后生效。',
  'Cancel': '取消',
  'Restart on {name}': '重启并换乘到 {name}',
  'Record': '记录',
  'could not move: {error}': '无法换乘：{error}',
  'Tracks': '轨道',
  'Track': '轨道',
  'State': '状态',
  'Remarks': '附注',
  'Traffic takes every track that adds speed.': '能提高速度的轨道同时使用。',
  '/ 100': '分',
  'Lanes': '分线',
  'Closed: {exit} has not answered': '停运：{exit} 没有应答',
  'At {on} until {exit} answers': '暂经 {on}，等待 {exit} 应答',
  'Lane {lane} is now at {name}.': '分线 {lane} 已切换到 {name}。',
  '{n} of {all} in service': '{n} / {all} 运行中',
  'In use': '使用中',
  'for {name}': '{name} 方向',
  '1 connection': '1 个连接',
  '{n} connections': '{n} 个连接',
  'Out of service': '停用',
  'Being measured': '测量中',
  'Standby': '备用',
  'What this track carried, last 2 minutes': '这条轨道最近 2 分钟的流量',
  '{n} refused': '已拒绝 {n} 个包',
  '{pct} % lost': '丢包 {pct} %',
  'lost ↑{up} ↓{down} %': '丢包 ↑{up} ↓{down} %',
  'Line': '线路',
  'Traffic': '流量',
  'to {rate}': '最高 {rate}',
  'last 2 minutes': '最近 2 分钟',
  'Down': '下行',
  'Up': '上行',
  '{amount} in all': '累计 {amount}',
  'Round trip': '往返时间',
  'shortest {ms} ms': '最短 {ms} ms',
  'not measured on this session': '本会话尚未测量',
  'Capacity': '估计带宽',
  'Lost inbound': '入站丢包',
  'Repaired': '已修复',
  'of {n}': '/ {n}',
  'Sizes dropped': '被丢弃的包长',
  'none': '无',
  'Largest datagram': '最大数据报',
  'Upload at most': '上传上限',
  'Your line\'s upload speed in bits a second, as 30M (k, M, G): what yamabiko sends as streams never goes faster. Empty: found as it goes.':
      '线路的上行带宽，单位为比特每秒，可用 k、M、G，例如 30M。yamabiko 以流发送的速率不超过此值。留空：自动测定。',
  'Connection window': '连接窗口',
  'The most yamabiko holds that applications have not read yet, as 32M (K, M, G). One download has up to half; more is faster over a long, fast path. Empty: 32M, or less under a memory limit.':
      '为应用暂存的未读数据上限，可用 K、M、G，例如 32M。单个下载最多占用一半；延迟高、带宽大的线路上，调大可提高速度。留空：32M，设有内存上限时更小。',
  'Route': '路径',
  'here': '本机',
  'hop {n}': '第 {n} 跳',
  'Add': '添加',
  'Direct': '直连',
  'Proxy': '代理',
  // The names page.
  'Tunnel': '隧道',
  'Blocked': '已拦截',
  'As its address': '按地址',
  'served domestically, by a probe': '境内（探测判定）',
  'served from abroad, by a probe': '境外（探测判定）',
  "a name of this network's own": '本地网络自己的域名',
  'served domestically, as the rest of its site': '境内（与同站点一致）',
  'served from abroad, as the rest of its site': '境外（与同站点一致）',
  'no rule covers it': '没有匹配的规则',
  'rule {rule}': '规则：{rule}',
  'Names are not sorted': '域名未分流',
  'Every name goes the way its address goes. Sorting is off, or yamabiko runs as a local proxy, which does not sort names.':
      '所有域名均按其地址分流。域名分流已关闭，或 yamabiko 以代理模式运行（该模式不支持域名分流）。',
  'Turn it on (takes a restart)': '开启（需重启）',
  'no contact': '无响应',
  'sorted at the DNS question': '在 DNS 查询时分流',
  'questions': '次查询',
  '{n} sorted by a probe': '其中 {n} 次由探测判定',
  '{n} IPv6 questions answered empty': '{n} 次 IPv6 查询返回空应答',
  'Probes': '探测',
  '{n} names sorted with their site · {checked} answers checked, {corrected} corrected':
      '{n} 个域名随站点分流 · 复查应答 {checked} 次，纠正 {corrected} 次',
  '{n} names sorted with their site': '{n} 个域名随站点分流',
  'Routes added': '已加路由',
  '{out} out, {in} in, {failed} failed': '隧道外 {out}，隧道内 {in}，失败 {failed}',
  '{out} out, {in} in': '隧道外 {out}，隧道内 {in}',
  'nothing found': '未找到',
  'Choose which way it goes': '选择去向',
  '{name} and all under it': '{name} 及其下所有域名',
  'Suffix': '后缀',
  'Exact name': '完整域名',
  'Keyword': '关键字',
  'List': '名单',
  'Block': '拦截',
  'Connected now': '正在联网',
  'The file was changed elsewhere since it was read here. Reload it first.':
      '文件已在别处修改，请先重新加载。',
  'Rules': '规则',
  'Sort names that no rule covers': '自动分流未匹配规则的域名',
  'Add a rule': '添加规则',
  'Remove': '删除',
  'No names looked up yet.': '暂无查询。',
  'a route into the tunnel': '经隧道的路由',
  'a route out of the tunnel': '不经隧道的路由',
  // The connections page.
  'Default': '默认',
  'Program or address': '程序或地址',
  'No connections just now.': '当前没有连接。',
  'All': '全部',
  'Not reached': '无法连接',
  'Program': '程序',
  'Goes by': '经由',
  'In all': '累计',
  '{n} more': '另有 {n} 个',
  '{names} and {n} more': '{names} 等，另有 {n} 个',
  'unknown program': '未知程序',
  'the server could not reach it': '服务器无法连接该地址',
  '{n} of {all}: {why}': '{all} 条中有 {n} 条：{why}',
  'no connection matches': '没有匹配的连接',
  // The log page.
  '1 line': '1 行',
  '{n} lines': '{n} 行',
  '{shown} of {n} lines': '{n} 行中的 {shown} 行',
  'Find in the log': '在日志中查找',
  'Follow': '自动滚动',
  'Copy what is shown': '复制当前显示的行',
  'yamabiko does not answer': 'yamabiko 没有响应',
  'nothing logged yet': '暂无日志',
  'no line matches': '没有匹配的行',
  // The devices page.
  'Devices': '设备',
  'no SOCKS5 entry': '没有 SOCKS5 入口',
  'SOCKS5 entry at {address}': 'SOCKS5 入口：{address}',
  'Phones, televisions and other machines on this network can use the tunnel through this one, by its SOCKS5 entry. With no keys, any device on the network may. Once there is a key, every device but this machine has to give one.':
      '同一网络中的手机、电视等设备可通过本机的 SOCKS5 入口使用隧道。未创建密钥时，网络中的任何设备均可使用；创建密钥后，除本机外的设备都必须提供密钥。',
  'This yamabiko runs as a network adapter and has no SOCKS5 entry, so there is nothing for a device to connect to. A machine that shares its tunnel runs with socks-listen (for example 0.0.0.0:1080) in place of tun-addr.':
      '当前 yamabiko 以网卡模式运行，没有 SOCKS5 入口，其他设备无法连接。如需共享隧道，请在配置中以 socks-listen（例如 0.0.0.0:1080）代替 tun-addr。',
  'The entry listens at {address}, which only this machine reaches. For other devices, set socks-listen to an address the network reaches, for example 0.0.0.0:1080, and restart.':
      '入口监听于 {address}，仅本机可以访问。如需供其他设备使用，请将 socks-listen 设为网络可达的地址（例如 0.0.0.0:1080）并重新启动。',
  'A key for a device': '设备密钥',
  'phone, tv, laptop …': 'phone、tv、laptop …',
  'Make a key': '生成密钥',
  'A name is letters, digits, - and _: the device the key is for, such as phone or tv.':
      '名称仅限字母、数字、- 和 _，用于标明使用该密钥的设备，例如 phone 或 tv。',
  'The key for {name} is ready to use.': '{name} 的密钥已生成，可立即使用。',
  'The first key closes the entry to every device that has none.':
      '生成第一个密钥后，没有密钥的设备将无法使用入口。',
  'One key for each device: revoking it shuts out that device alone.':
      '每台设备使用各自的密钥，吊销仅影响该设备。',
  'Keys': '密钥',
  '{n} devices': '{n} 台',
  'No keys yet.': '暂无密钥。',
  'Revoke': '吊销',
  'Revoke the key of {name}?': '吊销 {name} 的密钥？',
  'This is the last key. With no keys, any device on this network may use the entry without one.':
      '这是最后一个密钥。吊销后，本网络中的任何设备无需密钥即可使用入口。',
  'The device is shut out within seconds. The other keys stay as they are.':
      '该设备将在数秒内无法使用入口，其他密钥不受影响。',
  'The key of {name} is revoked.': '已吊销 {name} 的密钥。',
  'There is no address to give this device yet: other devices cannot reach the entry, or this machine is not on a private network now.':
      '暂无可提供给该设备的地址：其他设备无法访问此入口，或本机当前不在任何私有网络中。',
  'QR code': '二维码',
  'no code': '无二维码',
  'Server': '服务器',
  'Port': '端口',
  'User name': '用户名',
  'Password': '密码',
  'Copy the link': '复制链接',
  'Copy the key': '复制密钥',
  'The link is copied.': '已复制链接。',
  'The key is copied.': '已复制密钥。',
  'Hide the key': '隐藏密钥',
  'Scan the code with the device, or type these into its proxy settings. The key is the password.':
      '用设备扫描二维码，或将上述信息填入其代理设置。密钥即密码。',
  // The settings page.
  'Form': '表单',
  'Raw TOML': '直接编辑 TOML',
  'Subscription': '订阅',
  'Test': '测试',
  'Reload': '重新加载',
  'Save': '保存',
  'load failed: {error}': '加载失败：{error}',
  'Retry loading config': '重新加载配置',
  'Address': '地址',
  'https://… a list of tsubasa:// nodes': 'https://…（tsubasa:// 节点列表）',
  '1 node from it, last fetched {when}': '提供 1 个节点，上次获取：{when}',
  '{n} nodes from it, last fetched {when}': '提供 {n} 个节点，上次获取：{when}',
  'never': '从未',
  'Fetching replaces the nodes this subscription gave before with the ones it gives now. Nodes added by hand stay.':
      '获取后，此订阅先前提供的节点将替换为当前提供的节点。手动添加的节点不受影响。',
  'Fetch': '获取',
  'Update': '更新',
  'fetching the subscription…': '正在获取订阅…',
  'fetched': '已获取',
  'the subscription could not be fetched: {error}': '无法获取订阅：{error}',
  'testing nodes…': '正在测试节点…',
  'no nodes configured': '未配置节点',
  'node test failed: {error}': '节点测试失败：{error}',
  'Transport': '传输',
  'Paths': '路径数',
  'Obfuscation': '混淆',

  // The settings page, section by section.
  'as a visit to {site}': '伪装为访问 {site}',
  'as a visit to a site': '伪装为访问网站',
  'obfuscated': '已混淆',
  'A server needs a name.': '服务器需要一个名称。',
  'The address is host:port, as in example.org:443.':
      '地址格式为 主机:端口，例如 example.org:443。',
  '{what} takes a whole number.': '“{what}”应为整数。',
  'An exit needs a name and an address.': '出口需要名称和地址。',
  'A lane needs a name and a server.': '分线需要名称和服务器。',
  'Name the resolvers the adapter is to have, or choose the usual ones.':
      '请填写网卡使用的解析器，或选择“常用解析器”。',
  'The sizes dropped are two numbers, the smaller first.':
      '被丢弃的长度范围应填两个数，较小的在前。',
  'The loss to be left is a percentage, such as 0.1.': '允许剩余的丢包率应为百分数，例如 0.1。',
  'Servers': '服务器',
  'Routing': '分流',
  'Adapter or proxy': '网卡或代理',
  'Wire': '传输',
  'Loss repair': '丢包修复',
  'Upkeep': '维护',
  'As it is: {list}': '当前使用：{list}',
  'yamabiko starts on this one': 'yamabiko 启动时使用此服务器',
  'Start on this one': '启动时使用此服务器',
  'Add servers by their links': '通过链接添加服务器',
  'tsubasa://… one link to a line': 'tsubasa://…（每行一个链接）',
  'yamabiko starts on the one marked; the Service page moves between them.':
      'yamabiko 启动时使用选中的服务器，可在“运行”页切换。',
  'from the subscription': '来自订阅',
  'Edit': '编辑',
  'added when saved': '保存时添加',
  'Add a server': '添加服务器',
  'Add by link': '通过链接添加',
  'Exits that share one password': '共用一个密码的出口',
  'With servers above, these are not used.': '已添加服务器时，不使用这些出口。',
  'The plain way: a name and an address each, with the password below and the transport of the Wire section.':
      '简易方式：每个出口填写名称和地址，使用下面的密码和“传输”分区中的传输方式。',
  'name': '名称',
  'Add an exit': '添加出口',
  'One is set. It is not shown; type another to change it.':
      '已设置，不予显示。如需修改，请输入新密码。',
  'None is set. Exits need it, and a server whose link carries none.':
      '尚未设置。出口以及链接中不含密码的服务器需要此密码。',
  'unchanged': '不修改',
  'the pre-shared key': '预共享密钥',
  'What stays off the tunnel': '不经隧道的流量',
  'Home country': '所在国家',
  'The networks registered to it are kept off the tunnel, and names are sorted as for a client there.':
      '登记在该国的网段不经隧道，域名按该国客户端的解析结果分流。',
  'IPv6': 'IPv6',
  'Refused, applications fall back to IPv4 and nothing goes round the tunnel; left alone, IPv6 goes out as it would without yamabiko. Through the tunnel, this machine needs an IPv6 address after its IPv4 one, in the network the server gives its clients, and what goes direct goes by IPv4.':
      '拒绝：应用改用 IPv4，没有流量绕过隧道。由本地网络处理：IPv6 直接发出，与未运行 yamabiko 时相同。经隧道：需在本机的 IPv4 地址之后填写一个 IPv6 地址（取自服务端分配给客户端的网段），直连流量仅使用 IPv4。',
  'Refused while the tunnel is up': '隧道开启时拒绝',
  'Left to the network': '由本地网络处理',
  'Through the tunnel': '经隧道',
  'Networks that go direct as well': '其他直连网段',
  'A home network or an office, for example.': '例如家庭或办公室的网络。',
  'a server': '选择服务器',
  // The table of rules.
  'A category of the community\'s lists: netflix, openai, category-ads-all.':
      '社区名单中的分类，例如 netflix、openai、category-ads-all。',
  'A device that has this machine for its gateway.': '以本机为网关的设备。',
  'A file beside the configuration, or an https address.':
      '配置旁边的文件，或 https 网址。',
  'A keyword has no spaces.': '关键字不能有空格。',
  'A list at an address is fetched over https.': '网址名单只能用 https。',
  'A quote is not closed.': '引号没有成对。',
  'About': '匹配',
  'Kind': '种类',
  'On': '启用',
  'Off': '停用',
  'Categories are from': '分类文件的网址',
  'Country': '国家',
  'Device': '设备',
  'In Lua, true of the connections it is about. Or a file, as office.lua.':
      '用 Lua 写，对匹配的连接为真。也可以填文件名，例如 office.lua。',
  'Is it {name}?': '是不是 {name}？',
  'It goes round without an end.': '循环没有结束。',
  'It is one condition: two are joined by and, not by a comma.':
      '只能是一个条件：两个条件用 and 连接，不用逗号。',
  'Its address decides, and that is not known.': '由地址决定，而地址未知。',
  'Names with this in them.': '含有该词的域名。',
  'Network': '网段',
  'No. {n}': '第 {n} 条',
  'Place': '次序',
  'Read from the top: the first that fits counts. Among those about names and networks it is the closest, wherever it stands.':
      '从上往下，先匹配的生效。域名和网段的规则之间，更具体的生效，不论位置。',
  'Something is missing at the end.': '末尾缺少内容。',
  'TCP port': 'TCP 端口',
  'UDP port': 'UDP 端口',
  'The name and all under it.': '该域名及其所有子域名。',
  'The networks registered there.': '登记在该国的网段。',
  'There is no country {what}. One is two letters, as jp is.':
      '没有国家 {what}。国家用两个字母，例如 jp。',
  'There is no file {name}.': '没有文件 {name}。',
  'There is no server and no lane {name}.': '没有名为 {name} 的服务器或分线。',
  'There is no such category.': '没有这个分类。',
  'There is no word {name}. There are {words}.': '没有 {name} 这个词，可用的有 {words}。',
  'To compare {name} is ==.': '比较 {name} 要用 ==。',
  'Try it': '试一条',
  'What is meant by {what}?': '看不懂 {what}。',
  'name or address': '域名或地址',
  'With the adapter only.': '仅网卡模式。',
  '{a} is {b} in Lua.': 'Lua 中 {a} 写作 {b}。',
  '{name} needs local before it.': '{name} 前面要加 local。',
  '{what} is no port. One is 22, several are 6881-6999, and * is any.':
      '{what} 不是端口。一个写 22，一段写 6881-6999，* 表示任意。',
  '{what} is not a domain name.': '{what} 不是域名。',
  '{what} is not a network, as 203.0.113.0/24 is.':
      '{what} 不是网段，应如 203.0.113.0/24。',
  '{what} is not the address of a device, as 192.168.1.50 is.':
      '{what} 不是设备地址，应如 192.168.1.50。',
  'A name for a server that rules go by, or for the nearest of several.':
      '供规则使用的服务器名称；设多台时用最近的一台。',
  'A name for a server that rules go by, or for the nearest of several. It needs servers and the adapter.':
      '供规则使用的服务器名称；设多台时用最近的一台。需要已添加服务器，并使用网卡模式。',
  'It is not a rule.': '不是规则。',
  '{name} cannot name a lane.': '{name} 不能用作分线名称。',
  'A lane\'s name has letters, digits, - and _, 32 at most.':
      '分线名称只能用文字、数字、- 和 _，最多 32 个字符。',
  'As it says': '由脚本决定',
  'In Lua, what it goes by: \'Tokyo\', or \'direct\'. Or a file, as route.lua.':
      '用 Lua 写，得出去向，例如 \'Tokyo\'、\'direct\'。也可以填文件名，例如 route.lua。',
  'It says yes or no: choose a way for it.': '结果只有真假，请选择经由。',
  '{name} is no server and no lane that is written out in it.':
      '{name} 不是脚本中写明的服务器或分线。',
  'What it says is not where to go.': '脚本给出的不是去向。',
  // What is asked first.
  'An application': '某个应用',
  'started by {name}': '由 {name} 启动',
  'Waiting for an answer': '等待答复',
  'All later': '全部稍后',
  'Allow': '放行',
  'Allowed': '已放行',
  'Not answered': '未答复',
  'Ask again': '下次询问',
  'Change the answer': '更改答复',
  'Asked': '询问',
  'Ask first': '先询问',
  'Program tree': '程序及子程序',
  'The program, and all that it starts.': '该程序及其启动的所有程序。',
  'Asked once for each site. Once allowed, it goes by the rules below.':
      '每个网站询问一次；放行后按下方的规则处理。',
  'Only a rule about who connects can ask first.': '只有按程序、端口、设备或 Lua 的规则可以先询问。',
  'Nobody can be asked here.': '当前无法询问。',
  'Answer': '答复',
  'Time': '时间',
  // What is wrong with a line of Lua.
  'By its file name. A script goes by its own, as fetch.py.':
      '按文件名。脚本按自身的文件名，例如 fetch.py。',
  'Line {n}: {why}': '第 {n} 行：{why}',
  'line {n}': '第 {n} 行',
  'It fails for some connections ({what}): {why}': '部分连接会出错（{what}）：{why}',
  'There is no word {name}.': '没有 {name} 这个词。',
  'There is no word {name}. A server or a lane is written in quotes: {quoted}.':
      '没有 {name} 这个词。服务器和分线的名称要加引号：{quoted}。',
  'There is no word {name}. It is {word}, in lower case.':
      '没有 {name} 这个词，应为小写的 {word}。',
  'It is empty.': '内容为空。',
  'Write elseif as one word.': 'elseif 要连写。',
  'not applies only to what follows it. Write ~= instead.':
      'not 只作用于紧跟其后的词，请改用 ~=。',
  'A table of {n} is built for every connection. Put the names in a file, and use list(\'names.txt\').':
      '{n} 项的表会在每次连接时重建。请把名称放进文件，用 list(\'names.txt\') 查询。',
  '{name} needs its text written out: {name}(\'…\').':
      '{name} 的内容要直接写出：{name}(\'…\')。',
  'There is no value to take {name} from.': '没有可以取 {name} 的值。',
  '{a} cannot be compared with {b}.': '{a} 不能与 {b} 比较。',
  'A pattern cannot end in %.': '模式不能以 % 结尾。',
  '{what} cannot be used in a pattern.': '模式中不能使用 {what}。',
  'A [ in the pattern has no ].': '模式中的 [ 没有对应的 ]。',
  'The pattern {what} cannot be read.': '模式 {what} 无法识别。',
  '{name} is a number: {n}, without quotes.': '{name} 是数字，写 {n}，不加引号。',
  'weekday is a number from 1, Monday, to 7.': 'weekday 是 1 到 7 的数字，星期一为 1。',
  '{name} is a number from {from} to {to}.': '{name} 是 {from} 到 {to} 的数字。',
  '{name} is true or false. Write {name}, or not {name}.':
      '{name} 只有真假，直接写 {name} 或 not {name}。',
  '{name} is text, in quotes.': '{name} 是文字，要加引号。',
  '{name} is in lower case: {what}.': '{name} 是小写的，应为 {what}。',
  'path has / between its parts, on Windows too.': 'path 用 / 分隔，Windows 上也一样。',
  'app is the file name alone. The whole path is path.':
      'app 只是文件名，完整路径用 path。',
  'time is written as \'07:30\'.': 'time 写作 \'07:30\'。',
  '{name} is one address. For a network write cidr(\'{what}\').':
      '{name} 是单个地址，网段用 cidr(\'{what}\')。',
  'device is one address. For a network add a rule of the kind Device.':
      'device 是单个地址，网段请另加一条“设备”规则。',
  '{name} is an address, as 192.168.1.50.': '{name} 是地址，例如 192.168.1.50。',
  'A name in other letters is written as it is asked for, beginning with xn--.':
      '非英文域名要写成以 xn-- 开头的形式。',
  '* has no meaning here. For the name and all under it write suffix(\'{what}\').':
      '这里的 * 没有特殊含义。要包含所有子域名，请用 suffix(\'{what}\')。',
  'host is the name alone, as www.example.com.':
      'host 只是域名，例如 www.example.com。',
  'The site of that is {site}. For the name alone write host == \'{what}\'.':
      '它的站点是 {site}。只匹配该域名请用 host == \'{what}\'。',
  '. in a pattern is any character. For the name and all under it write suffix(\'{what}\').':
      '模式中的 . 匹配任意字符。要包含所有子域名，请用 suffix(\'{what}\')。',
  'Port 53 is DNS, which yamabiko answers itself. Use a rule about names.':
      '53 端口是 DNS，由 yamabiko 自行应答。请改用域名规则。',
  'There is no {name}=. There are {words}.': '没有 {name}=，可用的有 {words}。',
  'Its address decides. Add addr=.': '由地址决定，请加上 addr=。',
  'It should go by {want}, and goes by {goes}.': '应走 {want}，实际走 {goes}。',
  'It should go by {want}: {why}': '应走 {want}：{why}',
  '{what} is not valid.': '{what} 无效。',
  'It needs host= or addr=.': '需要 host= 或 addr=。',
  'A server has yet to answer.': '服务器尚未应答。',
  '{a} and {b} cannot be put together ({what}).': '{a} 和 {b} 不能一起运算（{what}）。',
  'What is called there is not a function.': '调用的不是函数。',
  'That is by the rule {rule}.': '依据规则 {rule}。',
  'run by {name}': '由 {name} 运行',
  'Goes before the rules. Drag it to give it another place.': '先于其他规则；拖动可调整次序。',
  'Today': '今天',
  'Mon': '周一',
  'Tue': '周二',
  'Wed': '周三',
  'Thu': '周四',
  'Fri': '周五',
  'Sat': '周六',
  'Sun': '周日',
  'Tried for {at}': '按 {at} 试算',
  'The rules as they are now cannot be used, and those before hold: {why}':
      '规则当前有错误，仍按之前的规则运行：{why}',
  'Blocked by your answer': '按答复拦截',
  'Too many connections wait': '等待的连接过多',
  'nearest of {n}': '{n} 台中最近的',
  'Add a lane': '添加分线',
  'Resolvers for the adapter': '网卡的解析器',
  'Asked through the tunnel.': '经隧道查询。',
  'Where names are asked': '域名查询使用的解析器',
  'With resolvers of its own, the adapter asks through the tunnel.':
      '为网卡设置解析器后，域名经隧道查询。',
  'The usual ones': '常用解析器',
  'These': '指定',
  'The system\'s, left as they are': '保持系统设置',
  'Sorting names': '域名分流',
  'Sort names': '按域名分流',
  'Off: by address alone.': '关闭后仅按地址分流。',
  'A probe through the tunnel asks what a client on a domestic network would be told, and the name goes direct where the answer is domestic.':
      '经隧道发送探测，查询境内客户端会得到的应答；应答为境内地址的域名直连。',
  'Keep what probes found': '保留探测结果',
  'Across restarts, encrypted for this user alone. Turned off, what was kept is deleted.':
      '重启后仍然保留，加密保存，仅当前用户可读。关闭后，已保留的结果将被删除。',
  'Do not wait for new names': '新域名不等待',
  'One not asked for in the last hour is answered at once, by an address that stands for it until its own is here. The first visit to a site is a round trip sooner. The server has to be as new as this.':
      '一小时内没问过的域名，先给一个临时地址，真地址到了就换。第一次打开网站少等一个来回。服务端也要是这个版本。',
  'Who is asked': '解析器',
  'Resolvers for names that go direct': '直连域名使用的解析器',
  'Asked outside the tunnel. An address, or an https:// address to ask over HTTPS.':
      '不经隧道查询。可填写 IP 地址，或 https:// 地址（通过 HTTPS 查询）。',
  'Resolvers for probes': '探测使用的解析器',
  'Asked through the tunnel. They must honour the client-subnet option. An https:// address is asked over HTTPS, and is written with an address for its host.':
      '经隧道查询，必须支持客户端子网（ECS）选项。https:// 地址通过 HTTPS 查询，其主机部分应为 IP 地址。',
  'The network a probe asks for': '探测所代表的网段',
  'A domestic network, /16 to /24: the probe asks what a client there would be told.':
      '境内网段，/16 至 /24。探测以该网段客户端的身份查询。',
  'Category': '分类',
  'Lists': '名单',
  'Lists at an address are fetched again after': '网址名单的更新间隔',
  'A rule may name a list by its https address. A copy is kept, and fetched again once it is this old. 0 fetches a list once and keeps it.':
      '规则可通过 https 网址引用名单。名单保存在本机，超过此时间后重新下载。填 0 则仅下载一次。',
  'Answers kept past their time': '应答过期后继续使用的时间',
  'An answer through the tunnel is given again this long after it ran out, while a new one is fetched. 0 keeps none.':
      '经隧道得到的应答过期后，在此时间内继续使用，同时获取新的应答。填 0 则不保留。',
  'How this machine uses the tunnel': '本机如何使用隧道',
  'Mode': '模式',
  'A SOCKS5 and HTTP proxy: what is pointed at it goes through the tunnel, the rest does not. No administrator rights.':
      'SOCKS5 和 HTTP 代理：仅使用该代理的流量经隧道。不需要管理员权限。',
  'A network adapter: everything on this machine goes through the tunnel but what the routing keeps direct. Needs administrator rights.':
      '虚拟网卡：除分流规则设为直连的流量外，本机流量全部经隧道。需要管理员权限。',
  'Adapter': '网卡',
  'The proxy': '代理设置',
  'Listens at': '监听地址',
  '127.0.0.1 serves this machine alone. 0.0.0.0 serves the devices on its private networks too: the Devices page gives each a key.':
      '127.0.0.1 仅供本机使用。0.0.0.0 同时供本机所在私有网络中的设备使用，可在“设备”页为每台设备生成密钥。',
  'Networks served beside the private ones': '私有网络以外允许使用的网段',
  'Beyond the private networks a key is always asked.': '私有网络以外的设备一律需要密钥。',
  'Devices that need no key': '不需要密钥的设备',
  'For what cannot give one: a television, a console.': '用于无法输入密钥的设备，例如电视、游戏机。',
  'The adapter': '网卡设置',
  'This machine\'s address inside the tunnel, with its network. Each client of an exit has its own. With IPv6 through the tunnel, its IPv6 address follows after a comma: 10.9.0.2/24,fd09::2/64.':
      '本机在隧道内的地址和网段，同一出口的各客户端不得相同。IPv6 经隧道时，在逗号后填写 IPv6 地址：10.9.0.2/24,fd09::2/64。',
  'Name': '名称',
  'Let connections in': '允许连入',
  'From the other clients of a server that lets its clients reach each other. Off, nothing at the server\'s side can open a connection to this machine.':
      '同一服务器的其他客户端可以连接本机（服务器须允许客户端互访）。关闭时，服务器一侧无法向本机发起连接。',
  'Largest packet': '最大包长',
  'The adapter\'s MTU: what an application\'s packet may measure before the tunnel wraps it.':
      '网卡的 MTU，即应用数据包在封装前的最大长度。',
  'Gateway for the devices at home': '作为家庭设备的网关',
  'On Linux. A device that takes this machine as its gateway is carried as this machine\'s own traffic is.':
      '仅限 Linux。以本机为网关的设备，其流量与本机流量同样处理。',
  'Carry the traffic of devices that route through this machine':
      '转发以本机为网关的设备的流量',
  'Set the device\'s gateway and DNS server to this machine\'s address, by hand or in the router.':
      '将设备的网关和 DNS 服务器设为本机地址，可在设备或路由器上设置。',
  'Their networks': '这些设备所在的网段',
  'Left empty: the private networks this machine is on.': '留空：本机所在的私有网络。',
  'Streams': '流',
  'For an exit that takes streams. Others are served as packets whatever is set here.':
      '仅对支持流的出口有效，其他出口一律按包传输。',
  'TCP as streams': 'TCP 按流传输',
  'A TCP connection ends here and the exit opens its own, the long way carried by the stream layer. Off, it goes as packets through the tunnel.':
      'TCP 连接在本机终结，由出口另行建立，中间的长途线路由流层传输。关闭后按包经隧道传输。',
  'UDP as datagrams on streams': 'UDP 以数据报经流传输',
  'For an exit that cannot forward UDP itself. As fast as without, but games and calls rarely connect straight to the other side. Needs an exit newer than 312.25.':
      '出口无法转发 UDP 时使用。速度与关闭时相当，但游戏和通话多半无法与对方直连。出口版本须高于 312.25。',
  'Let HTTP/3 through': '放行 HTTP/3',
  'Off, browsers use TCP, which is faster through the tunnel.':
      '关闭时浏览器改用 TCP，经隧道速度更快。',
  'Transport and disguise': '传输与伪装',
  'Each server has its own.': '每台服务器分别设置。',
  'UDP unless the path does not pass it.': '通常使用 UDP，线路不放行 UDP 时再更换。',
  'The server has to run with -transport auto.': '服务器也须以 -transport auto 运行。',
  'It needs WinDivert\'s two files beside yamabiko.exe, and a game\'s anti-cheat may refuse its driver.':
      '需将 WinDivert 的两个文件放入 yamabiko.exe 所在的文件夹；部分游戏的反作弊系统可能拒绝其驱动。',
  'Fake-TCP': 'fake-TCP',
  'UDP, or fake-TCP where it is faster': 'UDP 或 fake-TCP，取较快者',
  'A server from 312.25 on follows it.': '服务器自动适应（需 312.25 或更新版本）。',
  'Each datagram begins': '每个数据报的开头',
  'As suits the connection': '随连接而定',
  'With nothing fixed': '无固定内容',
  'As a TLS record': '伪装为 TLS 记录',
  'As a visit to a site': '伪装为访问网站',
  'None': '无',
  'Site': '网站',
  'Empty: chosen, and changed where the network cuts it off. Of several, with commas, one that gets through is used.':
      '留空则自动选择，被拦截时自动更换。可填多个，用逗号隔开，自动选用能通过的。',
  'The network cuts this one off: another is visited.': '该网站名被网络拦截，已改用其他网站。',
  'Paths and sessions': '路径与会话',
  'Each has its own source port, which routers may send another way. Traffic takes all that add speed.':
      '每条路径使用各自的源端口，路由可能不同。能提高速度的路径同时使用。',
  'A new session about every': '更换会话的间隔（大约）',
  'From fresh source ports, with a handshake of its own; connections go on across it. Empty: 15 minutes for one that looks like a visit to a site, never for another. 0: never.':
      '更换源端口并重新握手，已有连接不受影响。留空：伪装为访问网站时约 15 分钟，其他情况不更换。0：不更换。',
  'When a flow is cut, go on by another': '一条流被切断时，换一条继续',
  'Some networks end each after a few dozen packets. Off, the session is made anew.':
      '有的网络让每条流只通过几十个包就切断。关闭后，切断时重建会话。',
  'Keepalive every': '保活间隔',
  'What an idle session sends so that the path keeps it.':
      '空闲时发送，使途中的网络设备保留该会话。',
  'Sizes the path drops': '线路丢弃的长度',
  'Sizes to keep out of': '避开的长度',
  'Some paths drop datagrams of certain sizes.': '部分线路会丢弃特定长度的数据报。',
  'Measured': '自动测定',
  'A datagram of a dropped size': '对被丢弃长度的处理',
  'Whichever costs less': '自动选择开销较小者',
  'Pad it': '填充',
  'Split it': '拆分',
  'Keep measuring': '持续测量',
  'The sizes dropped are found at the start and followed as they change.':
      '启动时测定被丢弃的长度，之后持续跟踪变化。',
  'Find the largest size that passes whole': '测定无需分片即可通过的最大长度',
  'Wait for a missing packet': '等待缺失包的时间',
  'Long enough for its repair to come. Empty: 40 ms.': '应足以等到修复包送达。留空：40 ms。',
  'Packets held behind a missing one': '缺失包之后最多暂存的包数',
  'Past this the wait ends. Empty: 256.': '超出后不再等待。留空：256。',
  'Put packets back in order': '恢复包的顺序',
  'On a path that reorders, the TCP inside resends for nothing.':
      '乱序会使隧道内的 TCP 进行不必要的重传。',
  'Repair packets': '修复包',
  'Lost packets are rebuilt from repair packets sent beside them, with no wait for a resend. Set on both ends.':
      '以随同发送的修复包重建丢失的包，无需等待重传。两端均需设置。',
  'Send repair packets': '发送修复包',
  'As many as the loss measured calls for.': '数量由测得的丢包率决定。',
  'Packets to a group': '每组的包数',
  'Repairs to a group at least': '每组的最少修复包数',
  'Sent even while nothing is lost. 0 leaves a clean path without them.':
      '没有丢包时也会发送。填 0 则在无丢包的线路上不发送。',
  'Loss to be left after repair': '修复后允许剩余的丢包率',
  'Repairs are added until the loss comes under it. Empty: the program\'s own figure.':
      '增加修复包，直至剩余丢包率低于此值。留空：使用默认值。',
  'Ask again for what repair could not rebuild': '请求重发无法修复的包',
  'Pacing': '发送节奏',
  'Experimental. Set on both ends.': '实验性功能。两端均需设置。',
  'Pace at the path\'s rate': '按线路速率发送',
  'What the adapter carries as packets.': '仅适用于网卡按包传输的流量。',
  'This panel and other tools': '面板和其他工具',
  'This application': '本应用',
  'Control address': '控制地址',
  'unix:yamabiko.sock, a file beside this configuration that only who may change it can use, or 127.0.0.1:PORT. Now: {address}.':
      'unix:yamabiko.sock（与配置文件位于同一文件夹，仅限有权修改配置的用户使用），或 127.0.0.1:端口。当前为 {address}。',
  'Metrics address': '指标地址',
  'Figures for Prometheus at /metrics. Empty: none.':
      '在 /metrics 提供 Prometheus 指标。留空：不提供。',
  'Say more in the log': '详细日志',
  'On a timer': '定时执行',
  'Choose the obfuscation\'s prefix again every': '重新选择混淆前缀的间隔',
  'Both are tried and the better is kept. Needs obfuscation. Empty: never.':
      '分别测试两种前缀，保留效果较好的。需要开启混淆。留空：不执行。',
  'Write the path\'s figures to the log every': '线路数据写入日志的间隔',
  'Loss, delay and what repair did, as a summary. Empty: never.':
      '丢包、延迟和修复效果的汇总。留空：不写入。',
  'seconds': '秒',
  'minutes': '分钟',
  'hours': '小时',
  'Another server has that name.': '已有同名的服务器。',
  'Hide': '隐藏',
  'what to call it': '自定义名称',
  'Empty: the password the exits share.': '留空：使用出口共用的密码。',
  'Disguise': '伪装',
  'Done': '完成',

  // The settings page, section by section.
  'As a proxy yamabiko does not go by servers yet: it goes by the exits below. Servers are for the adapter.':
      '代理模式暂不支持服务器，使用下面的出口。服务器用于网卡模式。',
  'As a proxy yamabiko does not go by servers yet: it needs an exit that shares the password, and the servers have to be taken out before this is saved.':
      '代理模式暂不支持服务器：需要一个共用密码的出口，且保存前须移除服务器。',
  'Machines': '机器',
  'My machines': '我的机器',
  '{n} of {all} online': '{n} / {all} 在线',
  'Needs yamabiko to run as a network adapter (Settings).':
      '需要以网卡模式运行 yamabiko（在“设置”中更改）。',
  'Machine': '机器',
  'Networks behind it': '内网网段',
  'Exit': '出口',
  'This machine': '本机',
  'Offline': '离线',
  'via another machine': '经由其他机器',
  'via {name}': '经由 {name}',
  '{name} via {by}': '{name}（经由 {by}）',
  'Relay': '中转',
  'over its own connection': '使用自身线路',
  'Direct, over its own connection.': '直连，使用自身线路。',
  'Exit for {name}': '{name} 的出口',
  'Exit for this machine': '本机的出口',
  'Exit for the clients of {name}': '{name} 客户端的出口',
  'Non-stop': '直达',
  'Automatic': '自动',
  'Fastest': '最快',
  'Choose a route': '选择路线',
  'Exit for its clients': '客户端的出口',
  'Change': '更改',
  'unreachable': '无法连接',
  'Clients': '客户端',
  'Client': '客户端',
  'None yet.': '暂无。',
  'with the shared password': '使用共用密码',
  'Restart': '重启',
  'up {n} d': '已运行 {n} 天',
  'up {n} h': '已运行 {n} 小时',
  'up {n} min': '已运行 {n} 分钟',
  'Commands': '命令',
  'What the server accepts; each client chooses.': '服务器接受的传输方式，由客户端选用。',
  'UDP and fake-TCP': 'UDP 和 fake-TCP',
  'One port or a range, such as :15300-15310.': '单个端口或端口范围，例如 :15300-15310。',
  'Speed limit': '限速',
  'For everything it sends: the speed of its line, such as 200M.':
      '发送总速率的上限，按线路带宽填写，例如 200M。',
  'Site shown to probes': '对外呈现的网站',
  'A probe is answered with this site. Empty: the site each client names.':
      '收到探测时以该网站应答。留空：使用各客户端指定的网站。',
  'Off, downloads are slow on a path that loses packets.':
      '关闭后，丢包线路上的下载速度会明显下降。',
  'Internet exit': '互联网出口',
  'For traffic that goes as packets: DNS, games, ping.':
      '适用于按包传输的流量：DNS、游戏、ping。',
  'For traffic that goes as packets.': '仅适用于按包传输的流量。',
  'Other settings': '其他设置',
  'Find': '查找',
  'Applying restarts the server. If it cannot be reached afterwards, it returns to the old settings within a minute.':
      '应用后服务器将重启。若重启后无法连接，一分钟内自动恢复原设置。',
  'Restarting with the new settings … {n} s': '正在以新设置重启… {n} 秒',
  'The new settings are in effect.': '新设置已生效。',
  'The new settings are in effect, but it can now be reached only via another machine: check that the new port is open.':
      '新设置已生效，但目前仅能经由其他机器连接，请检查新端口是否已放行。',
  'Saved and in effect.': '已保存并生效。',
  'Undo': '撤销',
  'Apply 1 change': '应用 1 项更改',
  'Apply {n} changes': '应用 {n} 项更改',
  'Run': '运行',
  'Stop': '停止',
  'stopped': '已停止',
  'Client links': '客户端链接',
  'Version': '版本',
  'Options': '参数列表',
  'Copy': '复制',
  'Cannot be managed from this machine.': '本机无权管理。',
  'It could not be reached with the new settings and has returned to the old ones. Its log gives the reason.':
      '使用新设置后无法连接，已恢复原设置。原因见其日志。',
  'It cannot start with these settings: {why}': '无法以这些设置启动：{why}',
  'Another machine has this name.': '已有同名的机器。',
  'It joined before this machine: changing it takes the network key.':
      '该机器先于本机加入，更改需要网络密钥。',
  'Not the key of this network.': '不是本网络的密钥。',
  'The text is incomplete. Copy all of it.': '内容不完整，请完整复制后重试。',
  'a–z, digits and - only': '仅限小写字母、数字和 -',
  'Copied': '已复制',
  'Join': '加入',
  'New network': '新建网络',
  'This machine is the first in it; add others afterwards.':
      '以本机为第一台机器，随后添加其他机器。',
  'Create': '新建',
  'Save the network key': '请保存网络密钥',
  'It is shown only once. Whoever holds it controls the network. It recovers the network if all its machines are lost.':
      '仅显示一次。持有者可以控制整个网络；所有机器丢失时，可凭它恢复。',
  'Saved in a safe place other than this machine': '已保存到本机以外的安全位置',
  'Personal computer': '个人电脑',
  'Add a machine': '添加机器',
  'Reaches and manages the other machines, and can add more.':
      '可访问和管理其他机器，并可添加机器。',
  'Relays traffic for the other machines and serves as their exit. It cannot reach them itself.':
      '为其他机器中转流量，并作为其出口；自身无法访问其他机器。',
  'Run this on the server as root, then start the server with -mesh {dir}.':
      '在服务器上以 root 身份执行，然后以参数 -mesh {dir} 启动服务端。',
  'for one machine': '限一台使用',
  'valid until {when}': '有效期至 {when}',
  'Permissions': '权限',
  'Reach other machines': '访问其他机器',
  'Relay for other machines': '为其他机器中转',
  'Use other machines as exits': '使用其他机器作为出口',
  'Be an exit for other machines': '作为其他机器的出口',
  'Manage other machines': '管理其他机器',
  'Add and remove machines': '添加和移出机器',
  'Other machines reach them via this one.': '其他机器经由该机器访问这些网段。',
  'Public address': '公网地址',
  'Needed where a router forwards a port to it. A server with a public address of its own needs none.':
      '由路由器转发端口时填写。服务器自有公网地址时无需填写。',
  'Network key': '网络密钥',
  'Needed because it joined before this machine.': '该机器先于本机加入，更改时需要。',
  'Remove from network': '移出网络',
  'Remove {name} from the network?': '将 {name} 移出网络？',
  'It will no longer reach the other machines. To return, it has to be added again.':
      '移出后无法访问其他机器，需重新添加才能恢复。',
  'It will no longer reach the other machines. It added the machines below; those ticked stay.':
      '移出后无法访问其他机器。以下机器由它添加，勾选的将保留。',
  'Leave the network?': '退出网络？',
  'This machine will need a new invitation to return.': '退出后，本机需要新的邀请才能重新加入。',
  'Leave network': '退出网络',
  'Invitation': '邀请',
  'Withdraw': '撤销',
  'Joining …': '正在加入…',
  'An invitation is for one machine and valid for a day. If this one fails, request another.':
      '每份邀请限一台机器使用，一天内有效。若长时间未能加入，请重新获取邀请。',
  'No answer from the internet. The connection here may be down, or not let UDP through.':
      '互联网没有回应。本机网络可能已断开，或不放行 UDP。',
  'The other machine does not answer. Check that it is on and yamabiko runs there.':
      '对方没有回应。请确认那台机器已开机，且 yamabiko 正在运行。',
  'The routers in between do not allow a direct connection. Turn on IPv6 at both ends, or add a server to the network.':
      '两边的路由器不允许直连。请在两端打开 IPv6，或在网络中添加一台服务器。',
  'No direct way': '无法直连',
  'This machine was removed from the network': '本机已被移出网络',
  'A new invitation lets it join again.': '可凭新的邀请重新加入。',
  'Join again': '重新加入',
  'Edit or remove': '修改或移出',
  'No machine in this network can be reached from the internet yet, so a new one could not connect. Add a server first.':
      '本网络中尚无可从公网连接的机器，新机器无法加入。请先添加服务器。',
  'Next': '下一步',
  'IP address': 'IP 地址',
  'Needed only to change its permissions or the networks behind it.':
      '仅在更改权限或内网网段时需要。',
  'Choose an exit': '选择出口',
  'Shared folders': '共享文件夹',
  'Remote desktop': '远程桌面',
  'Other ports': '其他端口',
  'Copied: {what}': '已复制：{what}',
  'Share': '分享',
  'Share from {name}': '分享 {name} 上的服务',
  'Share what is on it': '分享其服务',
  'Only what is ticked can be reached.': '对方只能访问勾选的内容。',
  'internet access through it': '经由它访问互联网',
  'Other ports ({n})': '其他端口（{n}）',
  'Another port or address': '其他端口或地址',
  'Not a port or an address: {what}': '不是有效的端口或地址：{what}',
  'Shared with': '接收者',
  'Someone new': '新接收者',
  'Send it to them. They paste it on the Machines page of yamabiko, or scan the code with a phone.':
      '发送给对方。对方粘贴到 yamabiko 的“机器”页，或用手机扫描二维码。',
  'Paste it on the Machines page of the other machine, or scan the code with a phone.':
      '粘贴到目标机器上 yamabiko 的“机器”页，或用手机扫描二维码。',
  'Receive a share': '接收分享',
  'Receive': '接收',
  'Paste what you were sent': '粘贴收到的内容',
  'Stop sharing with {name}?': '停止向 {name} 分享？',
  'It loses access at once.': '对方将立即失去访问权限。',
  'Stop sharing': '停止分享',
  'Not used yet': '尚未使用',
  'Shared by others': '他人分享的机器',
  'Shared with others': '分享给他人',
  'No longer shared': '分享已停止',
  'Connecting …': '正在连接…',
  'Remove this share': '移除此分享',
  'Neither an invitation nor a share.': '不是有效的邀请或分享。',
  'Paste an invitation from another machine, or a share.':
      '粘贴其他机器生成的邀请，或他人的分享。',
  'This share was used, has expired or was withdrawn.': '该分享已被使用、已过期或已撤销。',
  'This invitation is no longer valid': '邀请已失效',
  'It was used, has expired or was withdrawn. Request another.':
      '已被使用、已过期或已撤销，请重新获取。',
  'Optional. This machine then connects to it there. Default port: 15300.':
      '可选。填写后由本机主动连接，默认端口 15300。',
  'Find each other without a server': '无服务器时互相查找',
  'Where no machine can be reached directly, their addresses are exchanged, encrypted, through the public table of BitTorrent (DHT).':
      '没有可直接连接的机器时，经 BitTorrent 公共网络（DHT）交换加密的地址信息。',
  'A server\'s link, the address of a subscription, or an invitation':
      '服务器链接、订阅地址，或邀请、分享',
  'No server: only my own machines': '没有服务器，仅连接自己的机器',
  'Version {release} is out.': '{release} 已发布。',
  'Version {release} is out, for {names}.': '{release} 已发布，可更新 {names}。',
  'this machine': '本机',
  'Updating this machine …': '正在更新本机…',
  'Updating {name} …': '正在更新 {name}…',
  'This machine could not be updated: {error}': '本机更新失败：{error}',
  '{name} could not be updated: {error}': '{name} 更新失败：{error}',
  'it did not run as it should and is {version} again. Its log says why.':
      '未能正常运行，已恢复为 {version}，原因见日志。',
  'Version {release} is installed. Reopen the panel to finish.':
      '{release} 已安装，重新打开面板后完成更新。',
  'Reopen': '重新打开',
  'Continue': '继续',
  'yamabiko is not running. Its configuration is read-only.':
      'yamabiko 未运行，配置只能查看。',
};
