// #329 design §4.3 (329-app-uiux.md v12.1): the automatic-read scheduler of NodeLink, as pure Dart.
// No BLE and no timers: time comes in as `now` (ms, monotonic clock) and the driver (NodeLink, or the test simulator)
// reports what it sees. The driver asks `next(now)` for the one attempt to start, reports its outcome with `result`,
// and calls `tick(now)` at `wakeAt(now)` or after any event. Nothing here writes a record; the memos are memory only.

/// The constants of §4.3 (ms).
class Params {
  const Params({
    this.window = 30000,
    this.cap = 90000,
    this.gap = 6000,
    this.perAddr = 2,
    this.early = 10000,
    this.interval = 60000,
    this.fresh = 300000,
    this.unseen = 1200000,
    this.n9 = 30000,
    this.earlyMax = 3,
    this.afterLease = 6000,
    this.n9Login = 10000,
  });
  final int window, cap, gap, perAddr, early, interval, fresh, unseen, n9, earlyMax, afterLease;

  /// loginFor: an address answering 解不開 this soon after the record was written may be the node just claimed (it
  /// polls every 4 s, N9): it is retried first; later 解不開 are memoed as usual (code-2 B-M1, fix (a)).
  final int n9Login;
}

/// One record of this phone: a node it owns. `mtime` = the record file's last write (§4.3.3-6, A23).
class Rec {
  const Rec(this.id, this.mtime);
  final String id;
  final int mtime;
}

/// The end of one attempt (§4.3.3-4). `body` carries the status view (Rust's row; E_UNSUPPORTED is a body, row 1).
/// Driver contract (trust boundary): `broken` and `refusedOther` only AFTER the node's certificate was verified and
/// the login answered (the address is then known to be that node); anything that ends before that, including a
/// malformed msg2 (`End::Broken` before signing), is `noResponse`. Otherwise a nearby device could plant a wrong
/// 「是 Y」 by sending a broken msg2 (code-1 A-m7 / B-m9).
enum Res { body, errorCode, undecryptable, certRejected, refusedForbidden, refusedOther, noResponse, broken }

class Outcome {
  const Outcome(this.res, [this.view = '', this.extra])
      : team = null,
        keep = null;

  /// #329 PR 6 D5(b): a read's outcome with the team section worked out on its session.
  const Outcome.withTeam(this.res, this.view, this.extra, this.team) : keep = null;
  const Outcome._kept(this.res, this.view, this.extra, this.team, this.keep);

  /// #329 UX plan §4.1: this outcome with [keep] set.
  Outcome withKeep(Object keep) => Outcome._kept(res, view, extra, team, keep);
  final Res res;
  final String view;

  /// What the screens show of a read (the status page's fields); the scheduler never looks at it.
  final Object? extra;

  /// #329 PR 6 D5(b)/(c): the team section of this read (NodeLink's `TeamSeen`), or null when none was worked out.
  /// `Object?` so this file stays free of bridge types; only NodeLink reads it, and only after [NodeLinkCore.result]
  /// accepted the read.
  final Object? team;

  /// #329 UX plan §4.1: the open session of this read (NodeLink's `LoginHandoff`), left open for NodeLink to keep;
  /// null = the prober cleaned up as always. `Object?` as [team]; only NodeLink's `_run` reads it, and it parks or
  /// destroys it.
  final Object? keep;
}

class Attempt {
  const Attempt(this.addr, this.id);
  final String addr, id;
  @override
  String toString() => '$addr×$id';
}

enum Kind { unread, read, unreachable }

enum Why { notFound, identity, refused, bluetoothOff, noPermission, keys }

/// A round's conclusion for one target (§4.3.4).
enum Concl { read, unchanged, reason, notFound, notYet, queued }

/// #329 PR 6 D5(d): `team` (the whole-team page) reads like `home`: every record, every 60 s.
enum Page { home, team, node, other }

/// D5(d): home and the team page are one target set; switching between them changes nothing in the scheduler.
bool _homeLike(Page p) => p == Page.home || p == Page.team;

class NodeState {
  Kind kind = Kind.unread;
  Why? why;
  String view = '';
  int? readAt; // monotonic
  int? lastRead; // monotonic, for the order; null = not read in this run
  bool stale = false; // set on entering the background (§4.3.1 「新鮮」 (2))
  bool responded = false; // logged in this run but only error codes so far
  int miss = 0; // consecutive 沒找到
  int same = 0; // consecutive 不變 (full rounds only)
  int notYetRun = 0; // consecutive 還沒輪到 (§4.3.5 「連續兩輪以上」)

  /// The last round that reached this node ended 沒找到 while a device it scanned had answered a login made with
  /// this record without recognising it (a 「不是 Y」 memo on a scanned address). Seen on the bench (2026-12-05): a
  /// node whose card was re-flashed is up and next to the phone, it only no longer knows this phone — and the page
  /// said 「可能沒開機…或離手機太遠」. The phone cannot tell that node from another team's; the page adds the possibility.
  bool strangers = false;

  /// #329 PR 7 T8: rounds of this run that ended normally and reached this node (any conclusion but 排隊中; a
  /// cancelled round never ends, so it does not count). Only grows; [NodeLinkCore.startup] sets it to 0.
  int roundsEnded = 0;
  Concl? last;

  /// The last read's screen data (Outcome.extra), kept with `view`.
  Object? extra;

  /// The last error-code answer's screen data; becomes [extra] when the state turns 2'.
  Object? errExtra;
}

class _T {
  int n = 0; // attempts started this round
  bool body = false, err = false;
  Why? why;
}

class _Round {
  _Round(this.id, this.targets, this.early, this.start, this.noRespLast);
  final int id;
  final Set<String> targets;
  final bool early;
  final int start;
  final Set<String> noRespLast;
  final List<String> seen = [];
  final Map<String, int> count = {}, freeAt = {};
  final Set<String> exhausted = {}, noResp = {}, tried = {}, retry = {};
  final Map<String, _T> t = {};
  Attempt? running;
  bool lastWasKnown = false;

  /// #329 rotating identifier (329-rotating-id-plan.md §3.4-11 / -12), this round only. [like]: address -> the node
  /// the last scan result's identifier resolved to (「像 Y」). [likeTried]: per target, the addresses an attempt was
  /// started on as 「像 Y」 (at most 2; never removed in the round).
  final Map<String, String> like = {};
  final Set<String> likeLogged = {}; // one log line per address: a hint that flaps does not fill the log
  final Map<String, Set<String>> likeTried = {};
}

class NodeLinkCore {
  NodeLinkCore(List<Rec> recs, {this.p = const Params()}) {
    for (final r in recs) {
      _recs[r.id] = r;
      states[r.id] = NodeState();
    }
  }
  final Params p;
  final Map<String, Rec> _recs = {};
  final Map<String, NodeState> states = {};

  // memos (§4.3.3-5)
  final Map<String, String> isY = {};
  final Map<String, Set<String>> notY = {};
  final Map<String, int> lastSeen = {};
  final Map<String, int> writtenAt = {};

  // scheduling (§4.3.2)
  Page page = Page.other;
  String? pageNode;
  bool fg = true, lease = false, bt = true, perm = true, keys = true, started = false;

  /// #255 cold start (`255-coldstart-hint-design-v2.md`): true while the app's FIRST advertiser resolver is being
  /// built (bounded by NodeLink). Read only by [next]: unknown addresses wait; known and 「像 Y」 ones do not. `tick`'s
  /// pending and `_conclude` never read it (design §4, review r1 A-M2).
  bool hintsPending = false;
  final List<(int, Set<String>)> _fullEnds = [];
  int? fullDue, earlyDue, leaseDue;
  Set<String> _earlyTargets = {};
  int earlyCount = 0;
  int roundsRun = 0;
  /// #329 PR 7 T8 (code review A-m1): full rounds of this run that ended (any targets, any conclusions; a cancelled
  /// round never ends). Once [firstRoundsCap] of them ended no node is in its first rounds, so a node that is 排隊中 at
  /// every round end (its login always longer than the cap) cannot hold 「正在找」 for ever. [startup] sets it to 0.
  int fullRoundsEnded = 0;
  static const firstRoundsCap = 3;
  int scanStarts = 0;
  int _nextId = 0;
  _Round? _round;
  LoginFor? _login;
  bool get roundActive => _round != null;
  Set<String> _noRespLast = {};
  final List<String> log = [];
  static const logMax = 500; // §4.1: a ring of 500 lines in memory

  void _log(String l) {
    log.add(l);
    if (log.length > logMax) log.removeRange(0, log.length - logMax);
  }

  // ---- queries -------------------------------------------------------------------------------------------------

  /// 「不是 Y」 for this address (callers have already skipped addresses with any 「是」 memo, §4.3.3-5).
  bool isNot(String a, String id) => notY[a]?.contains(id) ?? false;

  /// 「新鮮」 (§4.3.1): the only predicate that may give a colour.
  bool fresh(String id, int now) {
    if (blocked != null) return false; // Bluetooth off etc.: no colour at all (code-2 A-m1)
    final s = states[id]!;
    return s.kind == Kind.read && !s.stale && s.readAt != null && now - s.readAt! < p.fresh;
  }

  /// #329 PR 7 T8 (review B-M4 / F m-8): 「頭兩輪」 per node — fewer than two rounds that tried [id] have ended in this
  /// run, and fewer than [firstRoundsCap] full rounds of this run have ended (code review A-m1). An id without a state
  /// (its record went) is not in its first rounds.
  bool firstRounds(String id) => fullRoundsEnded < firstRoundsCap && (states[id]?.roundsEnded ?? 2) < 2;

  bool get roundIsEarly => _round?.early ?? false;

  /// 329-link-per-node.md §3.4: the nodes NodeLink has a kept link to (written only by NodeLink, after every change
  /// of that set). A round books no attempt for them and does not wait for one: their read is [keptRead].
  Set<String> _keptIds = const {};
  void setKept(Set<String> ids) => _keptIds = ids;

  /// §3.4: the active round's targets (empty without a round). Read-only.
  Set<String> get roundTargets => _round?.targets ?? const {};
  Attempt? get running => _round?.running;

  Set<String> get _pageTargets => switch (page) {
        Page.home || Page.team => _recs.keys.toSet(),
        Page.node => _recs.containsKey(pageNode) ? {pageNode!} : <String>{},
        Page.other => <String>{},
      };

  bool get _eligible => started && fg && !lease && page != Page.other;

  int? _lastFullEnd(Set<String> targets) {
    for (final e in _fullEnds.reversed) {
      if (e.$2.containsAll(targets)) return e.$1;
    }
    return null;
  }

  // ---- events --------------------------------------------------------------------------------------------------

  void startup(int now, Page pg, {String? node}) {
    started = true;
    fullRoundsEnded = 0; // #329 PR 7 T8 (code review A-m1)
    for (final s in states.values) {
      s.roundsEnded = 0; // #329 PR 7 T8: the first rounds are this run's
    }
    page = pg;
    pageNode = node;
    _begin(now, early: false);
  }

  void setPage(int now, Page pg, {String? node}) {
    if (pg == page && node == pageNode) return;
    if (_homeLike(pg) && _homeLike(page)) {
      // D5(d): home <-> team is the same target set: the round in progress and the dues stay as they are
      page = pg;
      pageNode = node;
      return;
    }
    _cancel(now);
    page = pg;
    pageNode = node;
    earlyDue = null;
    fullDue = null;
    if (!_eligible) return;
    if (pg == Page.node) return _begin(now, early: false); // X33: entering a node page reads it
    final last = _lastFullEnd(_pageTargets);
    if (last == null || now - last >= p.interval) {
      _begin(now, early: false);
    } else {
      fullDue = last + p.interval;
    }
  }

  void background(int now) {
    _cancel(now);
    fg = false;
    for (final s in states.values) {
      if (s.kind == Kind.read) s.stale = true;
    }
    _fullEnds.clear();
    earlyCount = 0;
    earlyDue = null;
    fullDue = null;
  }

  void foreground(int now) {
    if (fg) return; // already in the foreground: not a return from the background (code-1 B-m3)
    fg = true;
    if (_eligible) _begin(now, early: false);
  }

  void acquireLease(int now) {
    _cancel(now);
    lease = true;
    earlyDue = null;
    fullDue = null;
  }

  /// The phone's node records changed (a claim added one, a removal deleted one): called with the new list and file
  /// times after every lease release (§4.3.3-6). Memos and states of the records that stay are kept (T19).
  void setRecords(List<Rec> recs) {
    final ids = {for (final r in recs) r.id};
    for (final id in _recs.keys.toList()) {
      if (ids.contains(id)) continue;
      _recs.remove(id);
      states.remove(id);
      isY.removeWhere((_, v) => v == id);
      for (final s in notY.values) {
        s.remove(id);
      }
      _earlyTargets.remove(id);
      // #329 PR 6 D5(c): a round still running drops it too (its late result is then not taken, `result`)
      _round?.targets.remove(id);
      // (review pr6 A-6: a defence only — `result` already drops the read by `states[id] == null` and `tick` walks
      // `targets` only, so no test can tell this line; it keeps the round's map free of a gone id)
      _round?.t.remove(id);
    }
    for (final r in recs) {
      _recs[r.id] = r;
      states.putIfAbsent(r.id, NodeState.new);
    }
  }

  /// Release; `written` = node records written or deleted under it (§4.4 RecordWriter); `recs` = the record list
  /// read again after it.
  void releaseLease(int now, {Set<String> written = const {}, List<Rec>? recs}) {
    lease = false;
    if (recs != null) setRecords(recs);
    for (final id in written) {
      writtenAt[id] = now;
      isY.removeWhere((_, v) => v == id);
      for (final s in notY.values) {
        s.remove(id);
      }
      final st = states[id];
      if (st != null && st.why == Why.identity) {
        st.kind = Kind.unread;
        st.why = null;
      }
    }
    if (fg) leaseDue = now + p.afterLease;
  }

  void refresh(int now) {
    notY.clear(); // identity is not ended here: the retry this allows ends it by a read, or sets it again
    final r = _round;
    if (r != null) {
      if (!r.early) return; // X2: no second round
      _cancel(now);
    }
    if (_eligible) _begin(now, early: false);
  }

  void setRadio(int now, {bool? bluetooth, bool? permission, bool? keyOk}) {
    final was = bt && perm && keys;
    bt = bluetooth ?? bt;
    perm = permission ?? perm;
    keys = keyOk ?? keys;
    final ok = bt && perm && keys;
    if (!ok) {
      _cancel(now);
      final l = _login;
      if (l != null && !l.done) {
        l.running = null;
        l.end = LoginEnd.precondition; // the flow shows 2.3 / 2.2 / 2.4 at once, not after 60 s (code-2 A-m4)
      }
    } else if (!was && _eligible) {
      _begin(now, early: false);
    }
  }

  /// One BLE address seen by this round's scan (the driver reports each visible address; repeats are fine). [hint]:
  /// the node this result's rotating identifier resolved to, null = none (#329 rotating identifier §3.4-9); it only
  /// orders the attempts, a login is what sets 「是 Y」. True = new to this round, or its hint changed (the driver
  /// re-plans only then; review pr1 A-m9 / B-m3).
  bool onScan(int now, String a, {String? hint}) {
    lastSeen[a] = now;
    final r = _round;
    if (r == null) return false;
    var news = false;
    if (!r.seen.contains(a)) {
      r.seen.add(a);
      news = true;
    }
    if (r.like[a] != hint) {
      hint == null ? r.like.remove(a) : r.like[a] = hint;
      if (r.likeLogged.add(a)) _log('${_s(now)}   $a like ${hint ?? '-'}');
      news = true;
    }
    return news;
  }

  // ---- rounds --------------------------------------------------------------------------------------------------

  /// §4.3.3-1: Bluetooth off, no permission or keys unusable make every target unreachable for that reason. It is an
  /// overlay: the node states underneath (身分不符 above all) are kept and shown again when it clears (code-1 A-M2).
  Why? get blocked => !bt ? Why.bluetoothOff : (!perm ? Why.noPermission : (!keys ? Why.keys : null));

  /// What the screen shows as the reason, if any: the overlay first, then the node's own state.
  Why? shownWhy(String id) => blocked ?? (states[id]!.kind == Kind.unreachable ? states[id]!.why : null);

  void _begin(int now, {required bool early, Set<String>? only}) {
    if (!_eligible) return;
    if (blocked != null) return;
    // memos of addresses not seen for 20 minutes go (§4.3.3-5)
    final old = lastSeen.entries.where((e) => now - e.value >= p.unseen).map((e) => e.key).toList();
    for (final a in old) {
      isY.remove(a);
      notY.remove(a);
      lastSeen.remove(a);
    }
    final targets = only ?? _pageTargets;
    if (targets.isEmpty) return; // e.g. the node page of a record just removed (code-2 B)
    final r = _Round(_nextId++, targets, early, now, _noRespLast);
    for (final id in targets) {
      r.t[id] = _T();
    }
    _round = r;
    roundsRun++;
    scanStarts++;
    if (early) {
      earlyDue = null;
    } else {
      fullDue = null;
      leaseDue = null;
      earlyDue = null;
    }
    _log('${_s(now)} round ${r.id} ${early ? 'early' : 'full'} ${targets.toList()..sort()}');
  }

  void _cancel(int now) {
    final r = _round;
    if (r == null) return;
    _log('${_s(now)} round ${r.id} cancelled');
    _round = null;
  }

  /// Order inside a queue: turns of two attempts (a target tries up to two addresses, then the next one has its turn,
  /// so none starves another); inside a turn, not read in this run first (newest record file first), then the longest
  /// since the last read.
  int _cmp(_Round r, String x, String y) {
    final c = (r.t[x]!.n ~/ 2).compareTo(r.t[y]!.n ~/ 2);
    if (c != 0) return c;
    final sx = states[x]!, sy = states[y]!;
    if ((sx.lastRead == null) != (sy.lastRead == null)) return sx.lastRead == null ? -1 : 1;
    if (sx.lastRead == null) {
      final m = _recs[y]!.mtime.compareTo(_recs[x]!.mtime);
      return m != 0 ? m : x.compareTo(y);
    }
    final d = sx.lastRead!.compareTo(sy.lastRead!);
    return d != 0 ? d : x.compareTo(y);
  }

  String? _knownAddr(_Round r, String id) {
    for (final a in r.seen) {
      if (isY[a] == id) return a;
    }
    return null;
  }

  bool _open(_Round r, String a, int now) => (r.count[a] ?? 0) < p.perAddr && (r.freeAt[a] ?? 0) <= now;

  bool _canTry(_Round r, String a, String id) {
    final key = '$a|$id';
    return !r.tried.contains(key) || r.retry.contains(key);
  }

  /// 「像 Y」 (#329 rotating identifier §3.4-12): [a]'s last scan result in this round resolved to [id], it has no 「是」
  /// memo and no 「不是 Y」 memo, and [id] still has one of its two 「像 Y」 addresses of the round for it.
  bool _likes(_Round r, String a, String id) {
    if (r.like[a] != id || isY[a] != null || isNot(a, id)) return false;
    final tried = r.likeTried[id];
    return tried == null || tried.contains(a) || tried.length < 2;
  }

  /// The addresses this target may still try this round, in order (§4.3.3-6). A target with a 「是 Y」 memo waits for
  /// that address during the first 30 s window and only then looks at unknown addresses (its address may have changed);
  /// its 「像 Y」 addresses are not waited for, and come first.
  List<String> _candidates(_Round r, String id, {required bool lookOk, bool holdUnknown = false}) {
    final t = r.t[id]!;
    if (t.body || t.why != null) return const [];
    if (_keptIds.contains(id)) return const [];
    final k = _knownAddr(r, id);
    if (k != null) return _canTry(r, k, id) ? [k] : const [];
    final order = [...r.seen.where((a) => !r.noRespLast.contains(a)), ...r.seen.where(r.noRespLast.contains)];
    final like = [
      for (final a in order)
        if (_likes(r, a, id) && !r.exhausted.contains(a) && _canTry(r, a, id)) a
    ];
    if ((!lookOk && isY.containsValue(id)) || holdUnknown) return like;
    return [
      ...like,
      for (final a in order)
        if (!like.contains(a) && isY[a] == null && !isNot(a, id) && !r.exhausted.contains(a) && _canTry(r, a, id)) a
    ];
  }

  /// The next attempt to start, or null. Two queues take turns: targets on their known address (「是 Y」 scanned, or
  /// a pick that is 「像 Y」) and targets still looking (unknown addresses), so neither kind can starve the other
  /// (round-12 A-M1 / B-M1).
  Attempt? next(int now) {
    final r = _round;
    if (r == null || r.running != null) return null;
    final known = <String>[], look = <String>[];
    final pick = <String, String>{};
    for (final id in r.targets) {
      final cands = _candidates(r, id, lookOk: now - r.start >= p.window, holdUnknown: hintsPending)
          .where((a) => _open(r, a, now))
          .toList();
      if (cands.isEmpty) continue;
      pick[id] = cands.first;
      (_knownAddr(r, id) != null || _likes(r, pick[id]!, id) ? known : look).add(id);
    }
    if (known.isEmpty && look.isEmpty) return null;
    known.sort((x, y) => _cmp(r, x, y));
    look.sort((x, y) => _cmp(r, x, y));
    final useKnown = known.isNotEmpty && (look.isEmpty || !r.lastWasKnown);
    final id = useKnown ? known.first : look.first;
    r.lastWasKnown = useKnown;
    final a = Attempt(pick[id]!, id);
    r.running = a;
    r.t[id]!.n++;
    r.count[a.addr] = (r.count[a.addr] ?? 0) + 1;
    r.retry.remove('${a.addr}|$id');
    r.tried.add('${a.addr}|$id');
    if (_likes(r, a.addr, id)) (r.likeTried[id] ??= {}).add(a.addr);
    return a;
  }

  /// The outcome of the attempt [a]; true = taken into this round (#329 PR 6 D5(c): only then may the driver keep
  /// anything else of this read, e.g. its team section), false = dropped.
  bool result(int now, Attempt a, Outcome o) {
    final r = _round;
    if (r == null || !identical(r.running, a)) return false; // a late result of a cancelled attempt is dropped (code-2 A-m3)
    r.running = null;
    r.freeAt[a.addr] = now + p.gap;
    // #329 PR 6 D5(c): the record went meanwhile (setRecords took it out of the round, its state with it): nothing
    // of this read is kept
    final t = r.t[a.id];
    final s = states[a.id];
    if (t == null || s == null) return false;
    final key = '${a.addr}|${a.id}';
    _log('${_s(now)}   $a -> ${o.res.name}${o.view.isEmpty ? '' : ' ${o.view}'}');
    switch (o.res) {
      case Res.body:
        isY[a.addr] = a.id;
        notY[a.addr]?.remove(a.id);
        t.body = true;
        s.extra = o.extra;
        _read(s, now, o.view);
      case Res.errorCode:
        isY[a.addr] = a.id;
        t.err = true;
        s.errExtra = o.extra; // the error answer's own screen data (Rust row 2'), shown once it becomes 2'
        r.retry.add(key);
      case Res.undecryptable:
        final w = writtenAt[a.id];
        if (w != null && now - w < p.n9) {
          r.retry.add(key); // N9: the node may not know its new owner yet
        } else if (isY[a.addr] == a.id) {
          isY.remove(a.addr); // a first undecryptable on a 「是 Y」 address only drops it (§4.3.3-4 exception 2)
        } else {
          (notY[a.addr] ??= {}).add(a.id);
        }
      case Res.certRejected:
        (notY[a.addr] ??= {}).add(a.id);
        if (isY[a.addr] == a.id) isY.remove(a.addr);
        t.why = Why.identity;
        s.kind = Kind.unreachable;
        s.why = Why.identity;
      case Res.refusedForbidden:
        isY[a.addr] = a.id;
        t.why = Why.refused;
        if (s.why != Why.identity) {
          s.kind = Kind.unreachable;
          s.why = Why.refused;
        }
      case Res.refusedOther:
      case Res.broken:
        isY[a.addr] = a.id;
        r.retry.add(key);
      case Res.noResponse:
        if (isY[a.addr] == a.id && (r.count[a.addr] ?? 0) >= p.perAddr) {
          // its known address did not answer twice in a round: drop 「是 Y」 so the next round looks for it (a device
          // replaying an old address must not hide the node for good; code-1 B-m1)
          isY.remove(a.addr);
        } else if (isY[a.addr] == a.id) {
          r.retry.add(key);
        } else if ((r.likeTried[a.id]?.contains(a.addr) ?? false) && (r.count[a.addr] ?? 0) < p.perAddr) {
          // an address tried as 「像 Y」 is tried once more, like a 「是 Y」 address, while the round has an attempt left
          // for it (rotating identifier §3.4-15)
          r.retry.add(key);
        } else {
          r.exhausted.add(a.addr);
        }
        r.noResp.add(a.addr);
    }
    return true;
  }

  /// #329 UX plan §4.4: [id] is a target of the active round and has no body and no error answer yet (a status read
  /// on the kept link is due).
  bool keptNeeds(String id) {
    final t = _round?.t[id];
    return t != null && !t.body && !t.err;
  }

  /// #329 UX plan §4.4: a status read on the kept link, without an attempt: a body is recorded as [result] records
  /// one; an error code too, but without a retry (B6: the kept session stays, the round ends at its window). True =
  /// taken into this round. False (nothing recorded): no round, [id] not a target or its record gone, any other
  /// outcome.
  bool keptRead(int now, String id, String addr, Outcome o) {
    final t = _round?.t[id];
    final s = states[id];
    if (t == null || s == null) return false;
    switch (o.res) {
      case Res.body:
        isY[addr] = id;
        lastSeen[addr] = now; // §3.4: the memo of a held node ages from its last read, as one seen in a scan
        notY[addr]?.remove(id);
        t.body = true;
        s.extra = o.extra;
        _read(s, now, o.view);
      case Res.errorCode:
        isY[addr] = id;
        lastSeen[addr] = now;
        t.err = true;
        s.errExtra = o.extra;
      default:
        return false;
    }
    _log('${_s(now)}   kept $id -> ${o.res.name}${o.view.isEmpty ? '' : ' ${o.view}'}');
    return true;
  }

  void _read(NodeState s, int now, String view) {
    s.view = view;
    s.readAt = now;
    s.lastRead = now;
    s.stale = false;
    s.responded = false;
    s.miss = 0;
    s.same = 0;
    s.kind = Kind.read;
    s.why = null;
  }

  /// End the round when due, start due rounds.
  void tick(int now) {
    final r = _round;
    if (r != null) {
      if (r.early && fullDue != null && now >= fullDue!) {
        _cancel(now); // the full-round timer wins over an early re-read (§4.3.2, X28)
        _begin(now, early: false);
        return;
      }
      final allDone = r.targets.every((id) => r.t[id]!.body || r.t[id]!.why != null);
      final pending = r.targets.any((id) => _candidates(r, id, lookOk: true).any((a) => (r.count[a] ?? 0) < p.perAddr));
      final atCap = now - r.start >= p.cap;
      if (atCap || allDone || (now - r.start >= p.window && r.running == null && !pending)) {
        final cut = r.running;
        if (cut != null) {
          // the attempt cut at the cap counts as not tried (§4.3.4; code-1 A-M1)
          _log('${_s(now)}   $cut cut at the cap');
          r.tried.remove('${cut.addr}|${cut.id}');
          r.count[cut.addr] = (r.count[cut.addr] ?? 1) - 1;
          final ct = r.t[cut.id]; // null: its record went meanwhile (setRecords)
          if (ct != null) ct.n--;
          r.running = null;
        }
        _end(now, r);
      }
      return;
    }
    if (!_eligible) return;
    if ((fullDue != null && now >= fullDue!) || (leaseDue != null && now >= leaseDue!)) {
      _begin(now, early: false);
    } else if (earlyDue != null && now >= earlyDue!) {
      _begin(now, early: true, only: _earlyTargets);
    }
  }

  void _end(int now, _Round r) {
    _round = null;
    if (!r.early) fullRoundsEnded++; // #329 PR 7 T8 (code review A-m1)
    _noRespLast = r.noResp;
    final trigger = <String>{};
    for (final id in r.targets) {
      final c = _conclude(r, id);
      final s = states[id]!;
      s.last = c;
      // #329 PR 7 T8 (review E m-11): a target still 排隊中 at the end was not reached by this round; 還沒輪到 counts
      // (the round looked for it among the devices it saw; its sentence is the one shown after the first rounds)
      if (c != Concl.queued) s.roundsEnded++;
      s.notYetRun = c == Concl.notYet ? s.notYetRun + 1 : (c == Concl.queued ? s.notYetRun : 0);
      if (c != Concl.queued) s.strangers = c == Concl.notFound && r.seen.any((a) => isNot(a, id));
      switch (c) {
        case Concl.read:
          break;
        case Concl.reason:
          s.miss = 0; // 沒找到 / 登入被拒 / 沒找到 is not two consecutive 沒找到 (code-2 B F-b2)
          s.same = 0; // any conclusion but 不變 / 還沒輪到 / 排隊中 resets it (§4.3.4; code-1 A-m3)
        case Concl.unchanged:
          s.miss = 0;
          if (s.kind == Kind.unreachable && (s.why == Why.notFound || s.why == Why.refused)) {
            s.kind = Kind.unread;
            s.why = null;
          }
          if (s.kind == Kind.unread) s.responded = true;
          if (!r.early) s.same++;
          if (s.same >= 2 && s.why != Why.identity) {
            s.kind = Kind.read;
            s.view = "2'";
            s.extra = s.errExtra; // PR 2 review A-M2: never the last body's data under a 2'
            s.readAt = now;
            s.stale = false;
          }
        case Concl.notFound:
          s.same = 0;
          s.miss++;
          if (s.miss >= 2 && s.why != Why.identity) {
            s.kind = Kind.unreachable;
            s.why = Why.notFound;
          } else if (s.kind != Kind.unreachable) {
            trigger.add(id);
          }
        case Concl.notYet:
          if (s.kind != Kind.unreachable) trigger.add(id);
        case Concl.queued:
          break;
      }
    }
    _log('${_s(now)} round ${r.id} end ${{for (final id in r.targets) id: states[id]!.last!.name}}');
    if (!r.early) {
      _fullEnds.add((now, r.targets));
      if (_fullEnds.length > 8) _fullEnds.removeAt(0);
      fullDue = now + p.interval;
    } else {
      fullDue ??= (_lastFullEnd(_pageTargets) ?? now) + p.interval;
    }
    if (trigger.isNotEmpty && earlyCount < p.earlyMax) {
      earlyCount++;
      _earlyTargets = trigger;
      earlyDue = now + p.early;
    } else if (trigger.isEmpty) {
      earlyCount = 0;
    }
  }

  Concl _conclude(_Round r, String id) {
    final t = r.t[id]!;
    if (t.body) return Concl.read;
    if (t.why != null) return Concl.reason;
    if (t.err) return Concl.unchanged;
    final k = _knownAddr(r, id);
    if (k != null) {
      // its known address was scanned: two failed tries on it = 沒找到; fewer (the cap came first) = 排隊中
      final failed = (r.count[k] ?? 0) >= p.perAddr || !_canTry(r, k, id);
      return failed ? Concl.notFound : Concl.queued;
    }
    return _candidates(r, id, lookOk: true).isNotEmpty ? Concl.notYet : Concl.notFound;
  }

  /// When the driver must call tick next (null = only on events).
  int? wakeAt(int now) {
    final r = _round;
    final c = <int>[
      if (r != null) r.start + p.cap,
      if (r != null) r.start + p.window,
      if (r != null) ...r.freeAt.values,
      if (r != null && r.early && fullDue != null) fullDue!,
      if (r == null && fullDue != null) fullDue!,
      if (r == null && earlyDue != null) earlyDue!,
      if (r == null && leaseDue != null) leaseDue!,
    ]..removeWhere((v) => v <= now);
    if (c.isEmpty) return null;
    return c.reduce((a, b) => a < b ? a : b);
  }

  static String _s(int ms) => (ms / 1000).toStringAsFixed(1);

  /// #329 PR 6 D4: a line from outside the scheduler (a lease taken back, a record write refused or failed) into the
  /// same ring, with its time.
  void note(int now, String l) => _log('${_s(now)} $l');

  /// §4.3.9: a flow's login under its lease. Same attempt rules as a round, for one record, up to 60 s.
  LoginFor loginFor(int now, String id, {bool clearNotY = false}) {
    if (clearNotY) {
      for (final s in notY.values) {
        s.remove(id);
      }
    }
    final l = LoginFor._(this, id, now);
    _login = l;
    if (blocked != null) l.end = LoginEnd.precondition;
    _log('${_s(now)} loginFor $id${l.end == null ? '' : ' -> ${l.end!.name}'}');
    return l;
  }
}

enum LoginEnd { ok, identity, refused, notFound, precondition }

class LoginFor {
  LoginFor._(this.c, this.id, this.start);
  final NodeLinkCore c;
  final String id;
  final int start;
  static const budget = 60000;
  final List<String> seen = [];
  final Map<String, int> freeAt = {};
  final Set<String> tried = {}, retry = {};
  final Map<String, int> silent = {};

  /// #329 rotating identifier §3.4-11 / -12, this login only: as `like` / `likeTried` of a round.
  final Map<String, String> like = {};
  final Set<String> likeLogged = {};
  final Set<String> likeTried = {};
  Attempt? running;
  LoginEnd? end;
  int handshakes = 0;

  /// #329 honest-errors C2: the addresses that looked like this node in this login and gave no session: one that
  /// answered after its certificate checked (refusedOther / broken), or a 「是 Y」 / 「像 Y」 address that stayed
  /// silent. An address that turns out not to be it (undecryptable, certRejected) is taken out again.
  final Set<String> near = {};

  /// With [LoginEnd.notFound] only: a device that looked like this node was there (the line says so).
  bool get found => near.isNotEmpty;

  bool get done => end != null;

  /// As [NodeLinkCore.onScan]: true = the address is new to this login, or its hint changed.
  bool onScan(int now, String a, {String? hint}) {
    c.lastSeen[a] = now;
    var news = false;
    if (!seen.contains(a)) {
      seen.add(a);
      news = true;
    }
    if (like[a] != hint) {
      hint == null ? like.remove(a) : like[a] = hint;
      if (likeLogged.add(a)) c._log('${NodeLinkCore._s(now)}   loginFor $a like ${hint ?? '-'}');
      news = true;
    }
    return news;
  }

  bool _ok(String a) => !tried.contains(a) || retry.contains(a);

  bool _likes(String a) =>
      like[a] == id && c.isY[a] == null && !c.isNot(a, id) && (likeTried.contains(a) || likeTried.length < 2);

  /// Its known address first; else its 「像 Y」 addresses (at most two, each until it stayed silent twice), at once;
  /// with a 「是 Y」 memo it waits for one of those during the first 30 s; then unknown addresses in scan order (never
  /// one with any 「是」 memo or a 「不是 Y」 memo).
  Attempt? next(int now) {
    if (done || running != null) return null;
    String? pick;
    final known = seen.where((a) => c.isY[a] == id).toList();
    final liked = known.isNotEmpty
        ? null
        : seen
            .where((a) => _likes(a) && (silent[a] ?? 0) < c.p.perAddr && _ok(a) && (freeAt[a] ?? 0) <= now)
            .firstOrNull;
    if (known.isNotEmpty) {
      if (_ok(known.first) && (freeAt[known.first] ?? 0) <= now) pick = known.first;
    } else if (liked != null) {
      pick = liked;
      likeTried.add(liked);
    } else if (!c.isY.containsValue(id) || now - start >= c.p.window) {
      final open = [
        for (final a in seen)
          if (c.isY[a] == null && !c.isNot(a, id) && _ok(a) && (freeAt[a] ?? 0) <= now) a
      ];
      // scan order. Right after a claim the 10 s N9 window (Params.n9Login) is what lets a crowded room work: inside
      // it every 解不開 is retried, after it they are memoed and only the new node is left (code-2 B-M1)
      pick = open.firstOrNull;
    }
    if (pick == null) return null;
    retry.remove(pick);
    tried.add(pick);
    handshakes++;
    return running = Attempt(pick, id);
  }

  void result(int now, Attempt a, Outcome o) {
    if (!identical(running, a) || !c.lease) return; // a lease taken back, or a late result: drop it (code-1 A-m5)
    running = null;
    freeAt[a.addr] = now + c.p.gap;
    c._log('${NodeLinkCore._s(now)}   loginFor $a -> ${o.res.name}');
    final s = c.states[id] ?? NodeState(); // a record removed meanwhile: memos only
    switch (o.res) {
      case Res.body:
      case Res.errorCode:
        c.isY[a.addr] = id;
        end = LoginEnd.ok;
      case Res.undecryptable:
        near.remove(a.addr);
        final w = c.writtenAt[id];
        if (w != null && now - w < c.p.n9Login) {
          retry.add(a.addr);
        } else if (c.isY[a.addr] == id) {
          c.isY.remove(a.addr);
        } else {
          (c.notY[a.addr] ??= {}).add(id);
        }
      case Res.certRejected:
        near.remove(a.addr);
        (c.notY[a.addr] ??= {}).add(id);
        if (c.isY[a.addr] == id) c.isY.remove(a.addr);
        s.kind = Kind.unreachable;
        s.why = Why.identity;
        end = LoginEnd.identity;
      case Res.refusedForbidden:
        c.isY[a.addr] = id;
        if (s.why != Why.identity) {
          s.kind = Kind.unreachable;
          s.why = Why.refused;
        }
        end = LoginEnd.refused;
      case Res.refusedOther:
      case Res.broken:
        near.add(a.addr);
        c.isY[a.addr] = id;
        retry.add(a.addr);
      case Res.noResponse:
        if (c.isY[a.addr] == id || like[a.addr] == id) near.add(a.addr); // before the memo below is dropped
        silent[a.addr] = (silent[a.addr] ?? 0) + 1;
        if (c.isY[a.addr] == id && silent[a.addr]! >= c.p.perAddr) {
          c.isY.remove(a.addr); // as in a round: two silences on the known address drop it, then it looks
        }
        retry.add(a.addr);
    }
  }

  void tick(int now) {
    if (!done && now - start >= budget) {
      running = null; // §4.3.9: 60 s, the running attempt is cut (code-1 A-m6)
      end = LoginEnd.notFound;
    }
  }

  int? wakeAt(int now) {
    if (done) return null;
    final c0 = <int>[start + budget, start + c.p.window, ...freeAt.values]..removeWhere((v) => v <= now);
    return c0.isEmpty ? null : c0.reduce((a, b) => a < b ? a : b);
  }
}
