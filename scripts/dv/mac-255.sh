# shellcheck shell=bash
# scripts/dv/mac-255.sh — #255 H0: the HOST answers the claim challenge (docs/design/255-608b-impl.md §4.1).
# provclient on the node prints "MAC <ClientChal hex>" and waits for "MACR <hex>"; the WSL signer answers it from a
# macfile (the claim secret and the serial the response is made over). The node side never reads the secret: a chip
# node has no such file, and a file node's is fetched here.
#
# mac_arg <op> <WSL dir> <ssh target> <ssh options...>: for an op that makes a claim response, prints the WSL path of
# the macfile for this call (nothing for any other op). The caller passes it to `provclient sign` and removes it after
# the call (mac_done). A chip node's macfile is made from its burn record and given as DV_MAC_FILE.
# The secret goes from the node into a 0600 file in WSL through a pipe — never through this script's stdout, which is
# the run log. A fetch that fails leaves an empty macfile: the signer refuses to start and the unit FAILs.
# (The WSL command line carries the path itself, not "$1": wsl.exe drops a `$` variable on its way into sh -c.)
mac_arg(){
	local op=$1 dir=$2 tgt=$3 mf; shift 3
	case "$op" in claim|claim-attacker|claim-attacker-chal|replay) ;; *) return 0 ;; esac
	if [ -n "${DV_MAC_FILE:-}" ]; then printf '%s' "$DV_MAC_FILE"; return 0; fi
	# the name comes from mktemp in WSL, never from a predictable one (#280), and mktemp creates the
	# file 0600 before the secret is written into it
	mf=$(MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- sh -c "umask 077; mkdir -p '$dir' && mktemp '$dir/mac.XXXXXX'" | tr -d '\r')
	case "$mf" in
		"$dir"/mac.??????) ;;
		*) echo "    mac_arg: no macfile in $dir [$mf] - the signer will refuse the claim challenge" >&2; return 0 ;;
	esac
	# shellcheck disable=SC2016  # the node expands these
	ssh "$@" root@"$tgt" 'f=/etc/batman-prov/identity; [ -s $f/claim.secret ] && [ -s $f/sn ] && printf "secret=%s\nsn=%s\n" "$(hexdump -v -e "/1 \"%02x\"" $f/claim.secret)" "$(tr -d "\n" < $f/sn)"' < /dev/null 2>/dev/null \
		| MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- sh -c "cat > '$mf'"
	printf '%s' "$mf"
}
# mac_done <macfile or empty>: removes the per-call macfile (never the one given as DV_MAC_FILE)
mac_done(){
	[ -n "${1:-}" ] && [ "$1" != "${DV_MAC_FILE:-}" ] && MSYS_NO_PATHCONV=1 wsl.exe -d Ubuntu-24.04 -u yello -- rm -f "$1"
	return 0
}
