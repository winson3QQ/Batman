#!/usr/bin/perl
# edits.pl VARIANT — apply one #254 -wbox mutant to the Batman tree in the current directory (254-h23 §4.2).
# Every edit must match exactly once; anything else dies (a patch generated from a half-applied mutant is worse
# than none).
use strict; use warnings;
my %DESC = (
	'helper-exit1' => 'the helper binary is replaced by a shell script that exits 1',
	'helper-notrial' => 'state-changing verbs accepted on a trial slot',
	'helper-clientchal' => "claim.verify takes the client's ClientChal (arg 6) instead of recomputing it",
	'radio1-off' => '99zz-wbox-radio1-off disables radio1 on the slot\'s first boot',
	'helper-flap' => 'the helper exits 5 s after serving (procd respawns it)',
	'misc-l38' => 'autocommit does not wait for the helper prov-state of this boot (L38; dry-run bind only)',
	'misc-l38r' => 'autocommit waits for the helper prov-state of this boot but never re-reads it (L38 a; dry-run bind only)',
	'misc-l42' => 'autocommit takes a member without ota-armed.mesh as radio-only (L42; dry-run bind only)',
	'misc-l43' => 'autocommit ignores the arm boot_id of ota-armed.mesh (L43; dry-run bind only)',
	'misc-l51' => 'autocommit takes an ota-armed.mesh saying joined as radio-only (L51; dry-run bind only)',
);
if (@ARGV == 2 && $ARGV[0] eq '--describe') { print $DESC{$ARGV[1]} // die "unknown variant $ARGV[1]\n"; print "\n"; exit 0 }
# diff context lines (default 3): helper-exit1 edits the package install, whose lines after the helper's init differ
# between main (pre-P2) and P2 (batman-provd's init + capabilities); 2 lines of context are common to both, and the
# harness patch must apply to both while the harness merges before P2 (#254 H3, 2026-11-01)
my %CTX = ('helper-exit1' => 2, 'helper-flap' => 1);
if (@ARGV == 2 && $ARGV[0] eq '--context') { print $CTX{$ARGV[1]} // 3; print "\n"; exit 0 }
my $v = shift or die "usage: edits.pl VARIANT | --describe VARIANT\n";
my %W = (
		'helper-exit1' => '9a04be37', 	'helper-notrial' => '06ad4c9b', 'helper-clientchal' => 'b8f2316d',
	'radio1-off' => '81d5f0c6', 'helper-flap' => 'f4703b1d',
	'misc-l38' => '6a1c9e30', 'misc-l38r' => 'c27e5a94', 'misc-l42' => 'b7e2d915', 'misc-l43' => '0f4a8c62', 'misc-l51' => '93d5e71b',
	);
my $w = "WBOX-$v-" . ($W{$v} // die "unknown variant $v\n");
print "$w\n";

sub slurp { my $f = shift; open my $h, '<', $f or die "$f: $!"; local $/; my $s = <$h>; close $h; $s }
sub spit { my ($f, $s, $mode) = @_; open my $h, '>', $f or die "$f: $!"; print $h $s; close $h; chmod $mode, $f if $mode }
# ed FILE, sub { s/.../.../ } — the sub returns the number of substitutions; must be exactly 1
sub ed { my ($f, @subs) = @_; local $_ = slurp($f);
	for my $s (@subs) { my $n = $s->(); die "$f: edit matched $n times (want 1)\n" unless $n == 1 } spit($f, $_) }

my $NODE = 'feed/batman-prov/src/node/node.go';
my $MAIN = 'feed/batman-prov/src/cmd/batman-provhelper/main.go';
my $PMK  = 'feed/batman-provision/Makefile';
my $AC   = 'feed/batman-provision/files/usr/bin/batman-autocommit';

# misc-*: one autocommit judgement removed each (design 254-h23 §17.2, §20.2 lower-case names, §21.4 witness placement:
# a header comment + a log line where the shell syntax is safe — l38 in place of the deleted wait loop, l38r right
# before the kept loop (only its `pr=$(prov_read);` goes: it waits but never re-reads; #254 g4 §2), l42 / l43 / l51
# right after `RADIO_REQ=1` on entering the member branch). Used only by binding /usr/bin/batman-autocommit during a
# dry-run arm, never OTA'd.
my $acwit = sub { my $w = shift; ed($AC, sub { s{^(# batman-autocommit[^\n]*\n)}{$1# $w — #254 -wbox misc mutant (bind-only, dry-run arms of prov-misc-254)\n}m }) };
my $acmember = sub { my ($w, $what) = @_; ed($AC, sub { s{(\t\tmember:\*\)\n\t\t\tRADIO_REQ=1\n)}{$1\t\t\tlog "$w: $what (mutant)"\n} }) };
my $HMK  = 'feed/batman-prov/Makefile';

my %do = (
	'helper-notrial' => sub {
		ed($NODE, sub { s{\tif stateChanging\[verb\] && n\.Sys\.IsTrial\(\) \{\n\t\treturn nil, fail\(EBusy, "trial slot \(updating\)"\)\n\t\}}
			{\tif stateChanging[verb] && n.Sys.IsTrial() {\n\t\tn.Log("$w: %s accepted on a trial slot (mutant)", verb)\n\t}} });
	},
	'helper-clientchal' => sub {
		ed($NODE,
			sub { s{(func \(n \*Node\) claimCheck\(rec \*provstore\.Record, a cbor\.Map\) \(ownerPub, encPub \[\]byte, e \*Error\) \{\n\tif e := onlyKeys\(a, 1, 2, 3, 4, 5)\)}{$1, 6)} },
			# since #255 chip backend slice 2 CheckMac returns (bool, error): the line is `ok, kerr := n.KS.CheckMac(...)`
			sub { s~\tok, kerr := n\.KS\.CheckMac\(proto\.ClientChal\(nn, h, n\.KS\.Cert\(\), ownerPub\), resp\)\n~\tchal := proto.ClientChal(nn, h, n.KS.Cert(), ownerPub)\n\tif c, ok := a.Get(6); ok {\n\t\tif b, ok := c.([]byte); ok {\n\t\t\tchal = b\n\t\t\tn.Log("$w: the client's ClientChal adopted (mutant)")\n\t\t}\n\t}\n\tok, kerr := n.KS.CheckMac(chal, resp)\n~ });
	},
	'helper-flap' => sub {
		# inserted BEFORE the "serving" log line: the line after it is srv.Serve on main and srv.ServeConns since P2, so
		# with 1 line of context (%CTX) the patch applies to both (2026-11-01: the old one no longer applied on P2)
		ed($MAIN, sub { s{(\tlogf\("serving"\)\n)}
			{\tgo func() {\n\t\ttime.Sleep(5 * time.Second)\n\t\tlogf("$w: exiting 5 s after serving (mutant)")\n\t\tos.Exit(1)\n\t}()\n$1} });
	},
	'helper-exit1' => sub {
		# installed OVER the Go binary after the package install: since P2 that install line also carries batman-provd,
		# which must stay in the image (04 wsl.20, 2026-11-01: the old "replace the install line" patch no longer applied)
		ed($HMK, sub { s{(\t\$\(call GoPackage/Package/Install/Bin,\$\(1\)\)\n)}
			{$1\t# $w: mutant, the helper is a shell script that exits 1 (installed over the Go\n\t# binary after the package install, so batman-provd stays in the image)\n\t\$(INSTALL_BIN) ./files/wbox-helper-exit1.sh \$(1)/usr/bin/batman-provhelper\n} });
		spit('feed/batman-prov/files/wbox-helper-exit1.sh', "#!/bin/sh\n# $w — #254 -wbox test variant ONLY (Batman docs/design/254-h23-harness.md §4.2): the provisioning\n# helper replaced by a script that fails, so the lock must hold without it (prov-lock-failsecure).\nlogger -t batman-provhelper \"$w: helper replaced by exit 1 (mutant)\"\nexit 1\n", 0755);
	},
	'radio1-off' => sub {
		ed($PMK, sub { s{(\t\$\(INSTALL_BIN\) \./files/etc/uci-defaults/99-batman-chanfix +\$\(1\)/etc/uci-defaults/99-batman-chanfix\n)}
			{$1\t\$(INSTALL_BIN) ./files/etc/uci-defaults/99zz-wbox-radio1-off \$(1)/etc/uci-defaults/99zz-wbox-radio1-off\n} });
		spit('feed/batman-provision/files/etc/uci-defaults/99zz-wbox-radio1-off', "#!/bin/sh\n# 99zz-wbox-radio1-off — $w — #254 -wbox test variant ONLY (Batman docs/design/254-h23-harness.md §4.2):\n# the HaLow radio disabled on this slot's first boot, so the trial cannot join the mesh (autocommit (1)).\n# Runs after 99zz-batman-prov-state (name order) so 96's overrides do not write it back.\nuci -q set wireless.radio1.disabled=1 && uci -q commit wireless\nlogger -t wbox-radio1-off \"$w: radio1 disabled (mutant)\"\nexit 0\n", 0755);
	},
	'misc-l38' => sub {
		$acwit->($w);
		ed($AC, sub { s{^while \{ \[ -z "\$pr" \] \|\| \[ "\$\{pr%% \*\}" = 99zz \]; \} && \[ "\$i" -lt 60 \]; do sleep 1; i=\$\(\(i \+ 1\)\); pr=\$\(prov_read\); done\n}{log "$w: not waiting for the helper's prov-state (mutant)"\n}m });
	},
	'misc-l38r' => sub {
		$acwit->($w);
		ed($AC, sub { s{^(while \{ \[ -z "\$pr" \] \|\| \[ "\$\{pr%% \*\}" = 99zz \]; \} && \[ "\$i" -lt 60 \]; do sleep 1; i=\$\(\(i \+ 1\)\);) pr=\$\(prov_read\);( done\n)}{log "$w: waiting for the helper's prov-state without re-reading it (mutant)"\n$1$2}m });
	},
	'misc-l42' => sub {
		$acwit->($w); $acmember->($w, 'a missing ota-armed.mesh counts as radio-only');
		ed($AC, sub { s{\t\t\telse NEED_MESH=1; \[ -n "\$a" \] \|\| log "member: no usable ota-armed.mesh — neighbours required \(fail-closed\)"; fi ;;}{\t\t\telif [ -z "\$a" ]; then NEED_MESH=0\n\t\t\telse NEED_MESH=1; fi ;;} });
	},
	'misc-l43' => sub {
		$acwit->($w); $acmember->($w, 'the arm boot_id of ota-armed.mesh is not checked');
		ed($AC, sub { s{ && \[ "\$\(echo "\$a" \| cut -d' ' -f1\)" = "\$ab" \]}{} });
	},
	'misc-l51' => sub {
		$acwit->($w); $acmember->($w, 'an ota-armed.mesh saying joined counts as radio-only');
		ed($AC, sub { s{\[ "\$\(echo "\$a" \| cut -d' ' -f3\)" = radio \]}{case "\$(echo "\$a" | cut -d' ' -f3)" in radio|joined) true ;; *) false ;; esac} });
	},
);
($do{$v} // die "no edits for $v\n")->();
