#!/bin/sh
# loft-node installer for Debian.
#
# POSIX /bin/sh (dash on a fresh netinst). bash is not required.
#
#   ./install.sh
#   ./install.sh --dry-run
#   ./install.sh --unattended
#   ./install.sh --advertise https://node.example --cert fullchain.pem --key privkey.pem
#   ./install.sh --role relay --controller https://controller.example --id ru1 \
#       --relay-key lt_… --controller-pub <64 hex>   (both from the controller's panel)
#   ./install.sh --role replica …   (a standby controller; the same flags as a relay)
#   ./install.sh --uninstall
#   ./install.sh --remove
#
# Upgrades reuse the node settings and keys. The installer repairs known
# legacy template errors and leaves edited client profiles alone.

set -eu

HERE=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
VERSION="1.0.0"
if [ -f "$HERE/VERSION" ]; then
	VERSION=$(tr -d ' \n' < "$HERE/VERSION")
elif [ -f "$HERE/../../VERSION" ]; then
	VERSION=$(tr -d ' \n' < "$HERE/../../VERSION")
fi
LOFT_USER="loft"
LOFT_HOME="/var/lib/loft"
LOFT_ETC="/etc/loft"
LOFT_TLS="/etc/loft/tls"
LOFT_BIN="/usr/local/bin/loft-node"
LOFT_ENV="/etc/loft/loft.env"
LOFT_YAML="/etc/loft/node.conf"
CLIENT="/root/loft-client.yaml"
LOFT_UNIT="/etc/systemd/system/loft-node.service"
SYSCTL_D="/etc/sysctl.d/99-loft.conf"
PING_D="/etc/sysctl.d/99-loft-ping.conf"
LOG="/var/log/loft-install.log"

DRY=0; UNATTENDED=0; UNINSTALL=0; PURGE=0
# loft-panel installs the node with LOFT_VIA_PANEL=1: its wizard then issues
# the certificate and creates the first member, so the installer does neither.
VIA_PANEL=${LOFT_VIA_PANEL:-0}
NO_FIREWALL=0; NO_SYSCTL=0; MASK=0
ROLE=""
LISTEN=":443"
GET_PATH="/static/v3/build"
ADVERTISE=""
CONTROLLER=""
RELAY_ID=""
RELAY_KEY=""
CTL_PUB=""
DECOY=""
CERT=""
KEY=""
PEERS="hub"
TOKEN=""

while [ $# -gt 0 ]; do
	a=$1; shift
	case "$a" in
		--dry-run) DRY=1 ;;
		--unattended|-y) UNATTENDED=1 ;;
		--uninstall) UNINSTALL=1 ;;
		--remove) UNINSTALL=1; PURGE=1 ;;
		--no-firewall) NO_FIREWALL=1 ;;
		--no-sysctl) NO_SYSCTL=1 ;;
		--mask) MASK=1 ;;
		--role|--listen|--advertise|--controller|--id|--relay-key|--controller-pub|--decoy|--cert|--key|--peers|--token)
			[ $# -gt 0 ] || { echo "$a needs a value" >&2; exit 2; }
			v=$1; shift
			case "$a" in
				--role) ROLE=$v ;;
				--listen) LISTEN=$v ;;
				--advertise) ADVERTISE=$v ;;
				--controller) CONTROLLER=$v ;;
				--id) RELAY_ID=$v ;;
				--relay-key) RELAY_KEY=$v ;;
				--controller-pub) CTL_PUB=$v ;;
				--decoy) DECOY=$v ;;
				--cert) CERT=$v ;;
				--key) KEY=$v ;;
				--peers) PEERS=$v ;;
				--token) TOKEN=$v ;;
			esac ;;
		--role=*) ROLE="${a#--role=}" ;;
		--listen=*) LISTEN="${a#--listen=}" ;;
		--advertise=*) ADVERTISE="${a#--advertise=}" ;;
		--controller=*) CONTROLLER="${a#--controller=}" ;;
		--id=*) RELAY_ID="${a#--id=}" ;;
		--relay-key=*) RELAY_KEY="${a#--relay-key=}" ;;
		--controller-pub=*) CTL_PUB="${a#--controller-pub=}" ;;
		--decoy=*) DECOY="${a#--decoy=}" ;;
		--cert=*) CERT="${a#--cert=}" ;;
		--key=*) KEY="${a#--key=}" ;;
		--peers=*) PEERS="${a#--peers=}" ;;
		--token=*) TOKEN="${a#--token=}" ;;
		--help|-h)
			awk 'NR==1{next} /^#/{sub(/^# ?/,""); print; next} {exit}' "$0"
			exit 0 ;;
		*) echo "unknown argument: $a (--help)" >&2; exit 2 ;;
	esac
done

# Read top-level scalar settings without sourcing the operator's file.
node_setting() {
	awk -v key="$1" '
		/^[[:space:]]/ { next }
		{ sub(/#.*/, ""); sub(/[[:space:]]+$/, "") }
		tolower($1) == key || $1 == key ":" { value = $2 }
		END { gsub(/^["\047]|["\047]$/, "", value); print value }
	' "$LOFT_YAML"
}

# On upgrade the service uses its existing configuration, even when the
# operator runs install.sh without any of the original setup flags.
if [ ! -f "$LOFT_YAML" ] && [ -f "$LOFT_ETC/node.yaml" ]; then
	LOFT_YAML="$LOFT_ETC/node.yaml"
fi
if [ "$UNINSTALL" = 0 ] && [ -f "$LOFT_YAML" ]; then
	saved_role=$(node_setting role)
	saved_role=${saved_role:-controller}
	if [ -n "$ROLE" ] && [ "$ROLE" != "$saved_role" ]; then
		echo "$LOFT_YAML already defines role $saved_role. Change the configuration before switching roles." >&2
		exit 2
	fi
	ROLE=$saved_role
	saved_listen=$(node_setting listen)
	LISTEN=${saved_listen:-$LISTEN}
	saved_url=$(node_setting advertise)
	ADVERTISE=${saved_url:-$ADVERTISE}
fi
ROLE=${ROLE:-controller}
case "$ROLE" in controller|relay|replica) ;; *) echo "role must be controller, relay or replica" >&2; exit 2 ;; esac
# A replica is a standby controller: installed like a relay, it also keeps a
# copy of the controller's state and can take over (loft-node -promote).
EDGE=0
case "$ROLE" in relay|replica) EDGE=1 ;; esac
case "$PEERS" in hub|mesh|vlan) ;; *) echo "peers must be hub, mesh, or vlan" >&2; exit 2 ;; esac
if [ -n "$CERT" ] || [ -n "$KEY" ]; then
	[ -n "$CERT" ] && [ -n "$KEY" ] || { echo "--cert and --key must be supplied together" >&2; exit 2; }
fi

# ── output ───────────────────────────────────────────────────────────────
if [ -t 1 ] && [ "${TERM:-dumb}" != "dumb" ]; then
	C_R=$(printf '\033[31m'); C_G=$(printf '\033[32m'); C_Y=$(printf '\033[33m')
	C_B=$(printf '\033[1m');  C_0=$(printf '\033[0m')
else
	C_R=''; C_G=''; C_Y=''; C_B=''; C_0=''
fi

if [ "$DRY" = 1 ] || ! ( umask 077; : >>"$LOG" ) 2>/dev/null; then LOG=/dev/null; fi
# log appends a line to the install log.
log()  { printf '%s\n' "$*" >>"$LOG" 2>/dev/null || true; }
# say prints a line to stdout and the log.
say()  { printf '%s\n' "$*"; log "$*"; }
# step prints a bold section heading.
step() { printf '\n%s%s%s\n' "$C_B" "$*" "$C_0"; log "== $* =="; }
# ok prints a green success line.
ok()   { printf '  %s*%s %s\n' "$C_G" "$C_0" "$*"; log "ok: $*"; }
# warn prints a yellow warning line.
warn() { printf '  %s!%s %s\n' "$C_Y" "$C_0" "$*"; log "warn: $*"; }
# die prints a red error and exits 1.
die()  { printf '\n  %s* %s%s\n\n' "$C_R" "$*" "$C_0" >&2; log "die: $*"; exit 1; }
# run executes a command, or prints it in --dry-run. Failure is fatal.
run()  {
	log "+ $*"
	if [ "$DRY" = 1 ]; then printf '  %s. %s%s\n' "$C_Y" "$*" "$C_0"; return 0; fi
	"$@" >>"$LOG" 2>&1 || die "command failed: $* (see $LOG)"
}
# try runs a command and warns on failure instead of exiting.
try() {
	log "+ $*"
	if [ "$DRY" = 1 ]; then printf '  %s. %s%s\n' "$C_Y" "$*" "$C_0"; return 0; fi
	if ! "$@" >>"$LOG" 2>&1; then
		warn "failed: $* (see $LOG)"
		return 1
	fi
	return 0
}

# ask prompts Y/n on a tty unless --unattended. Default is yes.
ask() {
	[ "$UNATTENDED" = 1 ] && return 0
	if ! ( true </dev/tty ) 2>/dev/null; then return 0; fi
	printf '  %s [Y/n] ' "$1"
	read -r a </dev/tty || return 0
	case "$a" in [nN]*) return 1 ;; *) return 0 ;; esac
}

# have reports whether a command is on PATH.
have() { command -v "$1" >/dev/null 2>&1; }

# Check the archive, not just uname. An emulator registered with binfmt_misc
# can even make a binary for the wrong architecture appear to run normally.
check_binary() {
	BIN_SRC="$HERE/loft-node"
	if [ ! -x "$BIN_SRC" ]; then BIN_SRC="$HERE/../../loft-node"; fi
	[ -f "$BIN_SRC" ] && [ -x "$BIN_SRC" ] || die "loft-node is not next to install.sh. Build a dist tarball: make dist-debian"
	# ELF64, little endian. e_machine is a 16-bit field at byte 18.
	ident=$(od -An -tx1 -N6 "$BIN_SRC" | tr -d '[:space:]')
	[ "$ident" = 7f454c460201 ] || die "expected a 64-bit Linux loft-node binary"
	machine=$(od -An -tx1 -j18 -N2 "$BIN_SRC" | tr -d '[:space:]')
	case "$ARCH:$machine" in
		amd64:3e00|arm64:b700) ;;
		*) die "loft-node architecture mismatch. Use the linux-$ARCH archive." ;;
	esac
	if [ "$DRY" = 0 ]; then
		node_version=$("$BIN_SRC" --version) || die "cannot run $BIN_SRC --version"
		case "$node_version" in
			"loft-node "*) ok "$node_version" ;;
			*) die "unexpected version output from $BIN_SRC" ;;
		esac
	fi
}

# An upgrade must never mint a new key over the remaining half of a pair.
check_tls_pair() {
	chain=${CERT:-"$LOFT_TLS/fullchain.pem"}
	private=${KEY:-"$LOFT_TLS/privkey.pem"}
	if [ -z "$CERT" ] && [ ! -e "$chain" ] && [ ! -L "$chain" ] &&
	   [ ! -e "$private" ] && [ ! -L "$private" ]; then
		return
	fi
	[ -f "$chain" ] && [ -s "$chain" ] || die "missing or empty TLS certificate: $chain"
	[ -f "$private" ] && [ -s "$private" ] || die "missing or empty TLS private key: $private"
	cert_pub=$(openssl x509 -in "$chain" -noout -pubkey 2>/dev/null) || die "cannot read TLS certificate: $chain"
	key_pub=$(openssl pkey -in "$private" -passin pass: -pubout 2>/dev/null) || die "cannot read TLS private key: $private"
	[ "$cert_pub" = "$key_pub" ] || die "TLS certificate and private key do not match"
}

# Type=simple becomes active before the node has even read its configuration.
# A different process listening on the same port does not count as ready.
wait_for_node() {
	attempt=0
	while [ "$attempt" -lt 15 ]; do
		sleep 1
		systemctl is-active --quiet loft-node || break
		node_pid=$(systemctl show --property=MainPID --value loft-node) || break
		if [ "${node_pid:-0}" -gt 0 ] &&
		   ss -H -lntp "( sport = :$PORT )" | grep -Fq "pid=$node_pid,"; then
			ok "loft-node is listening on TCP port $PORT"
			return 0
		fi
		attempt=$((attempt + 1))
	done
	die "loft-node did not start listening on TCP port $PORT. Check journalctl -u loft-node"
}

# confirm_code requires typing a random 6-digit code (used by --remove).
confirm_code() {
	code=$(od -An -N4 -tu4 /dev/urandom 2>/dev/null | tr -d ' \n')
	code=$(( ${code:-0} % 900000 + 100000 ))
	printf '\n  Type %s%s%s to confirm: ' "$C_B" "$code" "$C_0"
	read -r typed </dev/tty || return 1
	[ "$typed" = "$code" ]
}

# write_file path mode — body on stdin. Skipped in --dry-run.
# ping_range_with GID prints a net.ipv4.ping_group_range that also covers
# group GID, or nothing when the current range already does.
#
# Why: members' "ping 8.8.8.8" leaves the node as a real ICMP echo. The node
# runs as user loft without raw-socket rights, so it uses the kernel's
# "ping socket", which only groups inside ping_group_range may open. Many
# servers ship it switched off ("1 0": low above high = nobody). The range
# is one interval for the whole host, so we never narrow what is there:
#   - already covered: leave it;
#   - switched off: allow only our group ("GID GID");
#   - another interval: stretch it just enough to reach GID.
ping_range_with() {
	cur=$(cat /proc/sys/net/ipv4/ping_group_range 2>/dev/null) || return 0
	# shellcheck disable=SC2086 # split "low<TAB>high" into two words
	set -- "$1" $cur
	[ $# -eq 3 ] || return 0
	gid=$1 lo=$2 hi=$3
	if [ "$lo" -gt "$hi" ]; then
		echo "$gid $gid"
		return 0
	fi
	if [ "$gid" -ge "$lo" ] && [ "$gid" -le "$hi" ]; then
		return 0
	fi
	[ "$gid" -lt "$lo" ] && lo=$gid
	[ "$gid" -gt "$hi" ] && hi=$gid
	echo "$lo $hi"
}

write_file() {
	path=$1; mode=$2
	if [ "$DRY" = 1 ]; then
		printf '  %s. write %s (%s)%s\n' "$C_Y" "$path" "$mode" "$C_0"
		cat >/dev/null
		return 0
	fi
	tmp=$(mktemp)
	cat >"$tmp"
	chmod "$mode" "$tmp"
	mv "$tmp" "$path"
}

# ── 0. root ──────────────────────────────────────────────────────────────
[ "$(id -u)" = 0 ] || die "root required: sudo sh $0"

printf '\n%sloft-node %s%s\n' "$C_B" "$VERSION" "$C_0"
[ "$DRY" = 1 ] && say "dry run — nothing will be changed"
# Older installers logged the command line, including --relay-key and --token.
if [ "$DRY" = 0 ] && [ -f "$LOG" ]; then chmod 0600 "$LOG"; fi
log "--- $(date -u +%FT%TZ) install.sh $VERSION role=$ROLE ---"

# Validate both fresh installs and saved credentials before replacing the
# running binary, creating a node secret or touching the service account.
if [ "$UNINSTALL" = 0 ] && [ "$EDGE" = 1 ]; then
	if [ -f "$LOFT_YAML" ]; then
		CONTROLLER=$(node_setting controller)
		CTL_PUB=$(node_setting controller_pub)
		RELAY_ID=$(node_setting id)
	fi
	case "$CONTROLLER" in
		*[![:space:]]*) ;;
		*) die "$ROLE needs --controller=https://host" ;;
	esac
	[ -n "$RELAY_ID" ] || RELAY_ID=$(hostname -s 2>/dev/null || echo relay)
	if [ -n "$RELAY_KEY" ]; then
		case "$RELAY_KEY" in
			*[![:space:]]*) ;;
			*) die "--relay-key cannot be blank" ;;
		esac
	elif [ ! -f "$LOFT_HOME/relay.key" ] || ! grep -q '[^[:space:]]' "$LOFT_HOME/relay.key"; then
		die "$ROLE needs --relay-key=lt_… from the controller's panel"
	fi
	# transport.ParseControllerPub accepts hex, raw URL-safe base64 and
	# padded standard base64 for the 32-byte Ed25519 public key.
	case "$CTL_PUB" in
		*[[:space:]]*) die "invalid --controller-pub or saved controller_pub" ;;
	esac
	printf '%s\n' "$CTL_PUB" | LC_ALL=C grep -Eq '^([[:xdigit:]]{64}|[A-Za-z0-9_-]{43}|[A-Za-z0-9+/]{43}=)$' ||
		die "$ROLE needs a valid --controller-pub (32-byte public key from the controller's panel)"
fi

# ── 1. operating system ──────────────────────────────────────────────────
step "Operating system"
[ -r /etc/os-release ] || die "no /etc/os-release — distribution unknown"
. /etc/os-release
OS_ID="${ID:-}"; OS_VER="${VERSION_ID:-}"; OS_NAME="${PRETTY_NAME:-$OS_ID $OS_VER}"
OS_MAJOR="${OS_VER%%.*}"
say "  $OS_NAME"

case "$OS_ID" in
	debian)
		case "$OS_MAJOR" in
			12|13) ok "supported" ;;
			10|11) die "Debian $OS_MAJOR is out of support. Need Debian 12 or 13." ;;
			*) warn "Debian $OS_MAJOR is untested — install will continue without a guarantee"
			   ask "Continue?" || exit 1 ;;
		esac ;;
	ubuntu)
		case "$OS_VER" in
			22.04|24.04|26.04) ok "supported" ;;
			16.04|18.04|20.04) die "Ubuntu $OS_VER is out of support. Need 22.04 or newer." ;;
			*) warn "Ubuntu $OS_VER is untested — install will continue without a guarantee"
			   ask "Continue?" || exit 1 ;;
		esac ;;
	*)
		case " ${ID_LIKE:-} " in
			*" debian "*|*" ubuntu "*)
				warn "«${OS_NAME}» is a Debian derivative; this combination was not tested"
				ask "Continue?" || exit 1 ;;
			*)
				die "Distribution «${OS_ID}» is not supported. Need Debian 12/13 or Ubuntu 22.04/24.04/26.04." ;;
		esac ;;
esac

# ── 2. architecture ──────────────────────────────────────────────────────
step "Architecture"
M="$(uname -m)"
case "$M" in
	x86_64|amd64) ARCH=amd64 ;;
	aarch64|arm64) ARCH=arm64 ;;
	*) die "architecture $M is not supported (need x86_64 or arm64)" ;;
esac

if have dpkg; then
	DPKG_ARCH="$(dpkg --print-architecture 2>/dev/null || true)"
	case "$DPKG_ARCH" in
		amd64|arm64)
			if [ "$DPKG_ARCH" != "$ARCH" ]; then
				warn "kernel $M, packages built for $DPKG_ARCH — using $DPKG_ARCH"
				ARCH="$DPKG_ARCH"
			fi ;;
		"") ;;
		*) die "system is $DPKG_ARCH — loft-node is built for amd64 and arm64" ;;
	esac
fi
ok "$M → $ARCH"

# ── 3. requirements ──────────────────────────────────────────────────────
if [ "$UNINSTALL" = 0 ]; then

step "Requirements"

check_binary
have systemctl || die "no systemd — loft-node is a system service"
systemctl is-system-running >/dev/null 2>&1 || warn "systemd is in a degraded state; continuing"
ok "systemd"

have apt-get || die "no apt-get"
ok "apt"

RAM_MB=$(awk '/MemTotal/{printf "%d", $2/1024}' /proc/meminfo 2>/dev/null || echo 0)
if [ "$RAM_MB" -lt 128 ]; then
	die "RAM ${RAM_MB} MB is too small. Need 256 MB or more."
elif [ "$RAM_MB" -lt 256 ]; then
	warn "RAM ${RAM_MB} MB — the node will start; leave headroom for TLS"
else
	ok "memory: ${RAM_MB} MB"
fi

DISK_MB=$(df -Pm / | awk 'NR==2{print $4}')
if [ "${DISK_MB:-0}" -lt 80 ]; then
	die "free disk ${DISK_MB} MB — need about 100 MB"
else
	ok "disk: ${DISK_MB} MB free"
fi

PORT="${LISTEN##*:}"
[ -n "$PORT" ] || PORT=443
if have ss; then
	if ss -lnt "( sport = :$PORT )" 2>/dev/null | grep -q LISTEN; then
		if systemctl is-active --quiet loft-node 2>/dev/null; then
			ok "port $PORT is loft-node — upgrade"
		else
			warn "TCP port $PORT is already in use"
			ask "Continue anyway?" || exit 1
		fi
	else
		ok "TCP $PORT free"
	fi
fi

fi # UNINSTALL=0 requirements

# ── uninstall ────────────────────────────────────────────────────────────
if [ "$UNINSTALL" = 1 ]; then
	step "Remove loft-node"
	if [ "$PURGE" = 1 ]; then
		say "  this deletes token, seed, certificates, and YAML"
		if [ "$UNATTENDED" != 1 ]; then
			if ! ( true </dev/tty ) 2>/dev/null; then
				die "--remove needs a tty, or pass --unattended"
			fi
			confirm_code || die "confirmation mismatch"
		fi
	fi
	if have systemctl; then
		try systemctl stop loft-node
		try systemctl disable loft-node
	fi
	try rm -f "$LOFT_UNIT"
	try rm -f "$LOFT_BIN"
	try rm -f "$SYSCTL_D" "$PING_D"
	if have systemctl; then
		try systemctl daemon-reload
	fi
	if [ "$PURGE" = 1 ]; then
		try rm -rf "$LOFT_HOME" "$LOFT_ETC"
		if id "$LOFT_USER" >/dev/null 2>&1; then
			try deluser --system "$LOFT_USER"
		fi
		ok "data removed"
	else
		ok "service removed; data kept in $LOFT_HOME and $LOFT_ETC"
	fi
	exit 0
fi

# ── 4. packages ──────────────────────────────────────────────────────────
step "Packages"
PKGS="ca-certificates openssl curl iproute2 adduser"
NEED=""
for p in $PKGS; do
	if dpkg-query -W -f='${Status}' "$p" 2>/dev/null | grep -q 'ok installed'; then
		:
	else
		NEED="$NEED $p"
	fi
done
if [ -n "$NEED" ]; then
	export DEBIAN_FRONTEND=noninteractive
	run apt-get update -y
	# shellcheck disable=SC2086
	run apt-get install -y --no-install-recommends $NEED
	ok "installed$NEED"
else
	ok "already present"
fi

check_tls_pair

# ── 5. user and directories ──────────────────────────────────────────────
step "User and directories"
if id "$LOFT_USER" >/dev/null 2>&1; then
	ok "user $LOFT_USER"
else
	run adduser --system --group --home "$LOFT_HOME" --no-create-home --shell /usr/sbin/nologin "$LOFT_USER"
	ok "created $LOFT_USER"
fi
if [ "$DRY" = 0 ]; then
	mkdir -p "$LOFT_ETC" "$LOFT_TLS" "$LOFT_HOME"
	chown root:"$LOFT_USER" "$LOFT_ETC" "$LOFT_TLS"
	chmod 0750 "$LOFT_ETC" "$LOFT_TLS"
	chown "$LOFT_USER":"$LOFT_USER" "$LOFT_HOME"
	chmod 0750 "$LOFT_HOME"
fi
ok "$LOFT_ETC  $LOFT_HOME"

# ── 6. binary ────────────────────────────────────────────────────────────
step "Binary"
if [ "$DRY" = 0 ]; then
	install -m 0755 "$BIN_SRC" "$LOFT_BIN"
fi
ok "$LOFT_BIN"

# ── 7. token ─────────────────────────────────────────────────────────────
step "Token"
if [ -f "$LOFT_ENV" ]; then
	ok "$LOFT_ENV already present — leaving it"
	TOKEN=$(awk -F= '/^LOFT_TOKEN=/{print substr($0,12); exit}' "$LOFT_ENV" 2>/dev/null || true)
else
	if [ -z "$TOKEN" ]; then
		TOKEN="lt_$(openssl rand -hex 24)"
	fi
	write_file "$LOFT_ENV" 0640 <<EOF
# loft-node environment. systemd EnvironmentFile.
LOFT_TOKEN=$TOKEN
EOF
	if [ "$DRY" = 0 ]; then
		chown root:"$LOFT_USER" "$LOFT_ENV"
	fi
	ok "wrote $LOFT_ENV"
fi

# ── 8. advertise / public name ───────────────────────────────────────────
step "Public name"
if [ -z "$ADVERTISE" ]; then
	HOST=""
	if have curl; then
		for u in https://ifconfig.me https://icanhazip.com https://api.ipify.org; do
			ip=$(curl -4 -fsS --max-time 3 "$u" 2>/dev/null | tr -d '\r\n ' || true)
			case "$ip" in
				[0-9]*.[0-9]*.[0-9]*.[0-9]*) HOST=$ip; break ;;
			esac
		done
	fi
	[ -n "$HOST" ] || HOST=$(hostname -f 2>/dev/null || hostname)
	ADVERTISE="https://$HOST"
	if [ "$PORT" != 443 ]; then ADVERTISE="$ADVERTISE:$PORT"; fi
fi
ok "advertise $ADVERTISE"

if [ "$EDGE" = 1 ]; then
	ok "relay id=$RELAY_ID controller=$CONTROLLER"
fi

# ── 9. TLS ───────────────────────────────────────────────────────────────
step "TLS"
# Only a certificate minted by this run needs the temporary client exception.
CLIENT_SKIP_VERIFY=false
if [ -n "$CERT" ] && [ -n "$KEY" ]; then
	if [ "$DRY" = 0 ]; then
		[ "$CERT" -ef "$LOFT_TLS/fullchain.pem" ] || cp "$CERT" "$LOFT_TLS/fullchain.pem"
		[ "$KEY" -ef "$LOFT_TLS/privkey.pem" ] || cp "$KEY" "$LOFT_TLS/privkey.pem"
		chown root:"$LOFT_USER" "$LOFT_TLS/fullchain.pem" "$LOFT_TLS/privkey.pem"
		chmod 0640 "$LOFT_TLS/fullchain.pem" "$LOFT_TLS/privkey.pem"
	fi
	ok "installed operator certificate"
elif [ -f "$LOFT_TLS/fullchain.pem" ] && [ -f "$LOFT_TLS/privkey.pem" ]; then
	ok "certificate already present"
else
	CLIENT_SKIP_VERIFY=true
	host=${ADVERTISE#*://}
	host=${host%%/*}
	case "$host" in
		\[*\]*) CN=${host#\[}; CN=${CN%%\]*} ;;
		*) CN=${host%%:*} ;;
	esac
	if [ -z "$CN" ] || [ "$CN" = "controller.example" ]; then
		CN=$(hostname -f 2>/dev/null || hostname)
	fi
	case "$CN" in
		*:*) SAN="IP:$CN" ;;
		*[a-zA-Z]*) SAN="DNS:$CN" ;;
		*) SAN="IP:$CN" ;;
	esac
	if [ "$DRY" = 0 ]; then
		# Do not leave a partial key pair behind if OpenSSL fails.
		tls_tmp=$(mktemp -d "$LOFT_TLS/.new.XXXXXX")
		trap 'rm -rf "$tls_tmp"' EXIT
		openssl req -x509 -newkey rsa:2048 -sha256 -days 3650 -nodes \
			-keyout "$tls_tmp/privkey.pem" \
			-out "$tls_tmp/fullchain.pem" \
			-subj "/CN=$CN" \
			-addext "subjectAltName=$SAN" >>"$LOG" 2>&1 \
			|| die "openssl failed to mint a certificate"
		mv "$tls_tmp/fullchain.pem" "$tls_tmp/privkey.pem" "$LOFT_TLS/"
		rmdir "$tls_tmp"
		trap - EXIT
		chown root:"$LOFT_USER" "$LOFT_TLS/fullchain.pem" "$LOFT_TLS/privkey.pem"
		chmod 0640 "$LOFT_TLS/fullchain.pem" "$LOFT_TLS/privkey.pem"
	fi
	if [ "$VIA_PANEL" = 1 ]; then
		ok "self-signed certificate for $CN for now — the panel wizard issues a public one"
	else
		warn "self-signed certificate for $CN — replace with a public one for production"
	fi
fi

# ── 10. Config ───────────────────────────────────────────────────────────
step "Configuration"
NET="$LOFT_HOME/network.conf"
KEYS="$LOFT_HOME/members.keys"
OP_KEY=""
if [ -f "$KEYS" ]; then
	OP_KEY=$(awk -F': *' '/^operator:/{print $2; exit}' "$KEYS" 2>/dev/null || true)
fi
if [ -f "$NET" ] || [ -f "$LOFT_HOME/network.yaml" ]; then
	ok "$NET already present — leaving it"
elif [ "$VIA_PANEL" = 1 ]; then
	# No members yet: the panel wizard creates the first one.
	write_file "$KEYS" 0600 </dev/null
	[ "$DRY" = 1 ] || chown "$LOFT_USER":"$LOFT_USER" "$KEYS"
	write_file "$NET" 0640 <<EOF
network loft
name loft
enable
ipif overlay 10.8.0.0/24
  gateway 10.8.0.1
  mtu 1280
  peers $PEERS
  p2p disable
  listen 0.0.0.0 ${PORT} front ws
EOF
	[ "$DRY" = 1 ] || chown "$LOFT_USER":"$LOFT_USER" "$NET"
	ok "wrote $NET (no members: the panel adds them)"
else
	# Per-member default: operator lt_ in members.keys. LOFT_TOKEN stays the node secret.
	OP_KEY="lt_$(openssl rand -hex 24)"
	OP_SHA=$(printf '%s' "$OP_KEY" | openssl dgst -sha256 | awk '{print $NF}')
	write_file "$KEYS" 0600 <<EOF
operator: $OP_KEY
EOF
	if [ "$DRY" = 0 ]; then
		chown "$LOFT_USER":"$LOFT_USER" "$KEYS"
	fi
	write_file "$NET" 0640 <<EOF
network loft
name loft
enable
ipif overlay 10.8.0.0/24
  gateway 10.8.0.1
  mtu 1280
  peers $PEERS
  p2p disable
  listen 0.0.0.0 ${PORT} front ws
create member operator
config member operator key_sha256 $OP_SHA
config member operator multi enable 8
enable member operator
EOF
	if [ "$DRY" = 0 ]; then
		chown "$LOFT_USER":"$LOFT_USER" "$NET"
	fi
	ok "wrote $NET and $KEYS"
fi

if [ "$EDGE" = 1 ] && [ -n "$RELAY_KEY" ]; then
	printf '%s\n' "$RELAY_KEY" | write_file "$LOFT_HOME/relay.key" 0600
	[ "$DRY" = 1 ] || chown "$LOFT_USER":"$LOFT_USER" "$LOFT_HOME/relay.key"
	ok "wrote $LOFT_HOME/relay.key"
fi

if [ -f "$LOFT_YAML" ]; then
	# Pre-fix installers lost the newline after a numeric port. Only split
	# this exact malformed command, never a valid decoy or a YAML value.
	if grep -Eq '^decoy [^[:space:]]+:[0-9]+mask (enable|disable)$' "$LOFT_YAML"; then
		run sed -Ei '/^decoy [^[:space:]]+:[0-9]+mask (enable|disable)$/s/mask /\nmask /' "$LOFT_YAML"
		ok "separated legacy decoy and mask directives in $LOFT_YAML"
	else
		ok "$LOFT_YAML already present — leaving it"
	fi
else
	DECOY_CONFIG="mask disable"
	if [ -n "$DECOY" ]; then
		mask_state=disable
		if [ "$MASK" = 1 ]; then mask_state=enable; fi
		DECOY_CONFIG=$(printf 'decoy %s\nmask %s' "$DECOY" "$mask_state")
	fi
	if [ "$EDGE" = 1 ]; then
		write_file "$LOFT_YAML" 0640 <<EOF
role $ROLE
id $RELAY_ID
listen $LISTEN
advertise $ADVERTISE
controller $CONTROLLER
controller_pub $CTL_PUB
cert $LOFT_TLS/fullchain.pem
key $LOFT_TLS/privkey.pem
$DECOY_CONFIG
fronts get
EOF
	else
		write_file "$LOFT_YAML" 0640 <<EOF
role controller
listen $LISTEN
cert $LOFT_TLS/fullchain.pem
key $LOFT_TLS/privkey.pem
fronts get
get_path $GET_PATH
ws_path /api/v1/sync
h2_path /api/v1/tunnel
h3_path /api/v1/tunnel
advertise $ADVERTISE
roster_path /static/v3/manifest.json
lists_path /static/v3/lists.json
auth shared disable
$DECOY_CONFIG
canary fat_hello enable
canary split_hello disable
canary pad 0
EOF
	fi
	if [ "$DRY" = 0 ]; then
		chown root:"$LOFT_USER" "$LOFT_YAML"
	fi
	ok "wrote $LOFT_YAML"
fi

# ── 11. sysctl ───────────────────────────────────────────────────────────
if [ "$NO_SYSCTL" = 0 ]; then
	step "Sysctl"
	write_file "$SYSCTL_D" 0644 <<EOF
# UDP buffers for QUIC / HTTP/3 on :443.
net.core.rmem_max = 7500000
net.core.wmem_max = 7500000
EOF
	if [ "$DRY" = 0 ]; then
		try sysctl -p "$SYSCTL_D" || try sysctl --system
	fi
	ok "$SYSCTL_D"
	# Internet ping for members (see ping_range_with). A separate file, so
	# that removing loft takes exactly this line away and nothing else.
	gid=$(getent group "$LOFT_USER" 2>/dev/null | cut -d: -f3)
	range=""
	[ -n "$gid" ] && range=$(ping_range_with "$gid")
	if [ -n "$range" ]; then
		write_file "$PING_D" 0644 <<EOF
# loft-node runs as group $LOFT_USER (gid $gid) and sends members' ICMP echo
# through the kernel ping socket; this range lets that group open it.
net.ipv4.ping_group_range = $range
EOF
		if [ "$DRY" = 0 ]; then
			try sysctl -p "$PING_D"
		fi
		ok "$PING_D ($range)"
	else
		ok "ping_group_range already covers group $LOFT_USER"
	fi
fi

# ── 12. systemd ──────────────────────────────────────────────────────────
step "systemd"
UNIT_BIN="$LOFT_BIN"
write_file "$LOFT_UNIT" 0644 <<EOF
[Unit]
Description=loft overlay node
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=simple
User=$LOFT_USER
Group=$LOFT_USER
EnvironmentFile=-$LOFT_ENV
ExecStart=$UNIT_BIN -c $LOFT_YAML -dir $LOFT_HOME
ExecReload=/bin/kill -HUP \$MAINPID
Restart=on-failure
RestartSec=3
TimeoutStopSec=20
LogRateLimitIntervalSec=30s
LogRateLimitBurst=200
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
LimitNOFILE=65536
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$LOFT_HOME
ProtectKernelTunables=true
ProtectControlGroups=true
ProtectClock=true
RestrictSUIDSGID=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=true
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
EOF
run systemctl daemon-reload
run systemctl enable loft-node
run systemctl restart loft-node
if [ "$DRY" = 0 ]; then
	wait_for_node
fi

# ── 13. firewall ─────────────────────────────────────────────────────────
if [ "$NO_FIREWALL" = 0 ]; then
	step "Firewall"
	if have ufw && ufw status 2>/dev/null | grep -q 'Status: active'; then
		try ufw allow "$PORT"/tcp
		try ufw allow "$PORT"/udp
		ok "ufw allowed $PORT/tcp and $PORT/udp"
	else
		ok "no active ufw — open $PORT/tcp and $PORT/udp on the path in front of this host"
	fi
fi

# ── 14. client snippet ───────────────────────────────────────────────────
render_client_profile() {
	cat <<EOF
listen:
  socks5: 127.0.0.1:1080
$CLIENT_MEMBER
token: "$CLIENT_TOKEN"
select: auto
bootstrap: $ADVERTISE/static/v3/manifest.json
controller_pub: $PUB
outbounds:
  - name: node-get
    type: get
    url: $ADVERTISE
    path: $1
    fingerprint: chrome
    insecure_skip_verify: $2
EOF
}

write_client_profile() {
	saved_path=$(node_setting get_path)
	GET_PATH=${saved_path:-$GET_PATH}
	CLIENT_TOKEN="$TOKEN"
	CLIENT_MEMBER=""
	if [ -n "$OP_KEY" ]; then
		CLIENT_TOKEN=$OP_KEY
		CLIENT_MEMBER="member_id: operator"
	fi
	if [ -e "$CLIENT" ] || [ -L "$CLIENT" ]; then
		# Compare the entire generated file, including the member, address
		# and public key. Do not edit profiles that the operator customized.
		if [ -f "$CLIENT" ] && [ ! -L "$CLIENT" ] && [ -n "$OP_KEY" ] && [ -n "$PUB" ] &&
			[ "$GET_PATH" != /static/js ] && render_client_profile /static/js true | cmp -s - "$CLIENT"; then
			# Keep the old exception only for a self-signed leaf. Pass just
			# the leaf as the trust anchor, even for a bundled chain.
			leaf="$LOFT_TLS/fullchain.pem"
			if [ -z "$CERT" ] && openssl x509 -in "$leaf" | openssl verify -check_ss_sig -trusted /dev/stdin "$leaf" >/dev/null 2>&1; then
				CLIENT_SKIP_VERIFY=true
			fi
			ok "correcting the legacy GET path in $CLIENT"
		else
			ok "$CLIENT already present — leaving it. Check the GET path and TLS settings before connecting."
			return
		fi
	fi
	umask 077
	tmp=$(mktemp "$CLIENT.XXXXXX")
	render_client_profile "$GET_PATH" "$CLIENT_SKIP_VERIFY" >"$tmp"
	mv "$tmp" "$CLIENT"
	ok "wrote $CLIENT"
	if [ "$CLIENT_SKIP_VERIFY" = true ]; then
		warn "Set insecure_skip_verify to false in $CLIENT once the client trusts the certificate and the hostname matches."
	fi
}

step "Done"
PUB=""
if [ "$DRY" = 0 ] && [ "$ROLE" = "controller" ]; then
	TOKEN_VAL=$(awk -F= '/^LOFT_TOKEN=/{print substr($0,12); exit}' "$LOFT_ENV" 2>/dev/null || true)
	if [ -z "$TOKEN_VAL" ]; then TOKEN_VAL=$TOKEN; fi
	if have runuser; then
		PUB=$(runuser -u "$LOFT_USER" -- "$LOFT_BIN" -dir "$LOFT_HOME" -print-pub 2>/dev/null || true)
	else
		PUB=$(su -s /bin/sh "$LOFT_USER" -c "'$LOFT_BIN' -dir '$LOFT_HOME' -print-pub" 2>/dev/null || true)
	fi
	TOKEN=$TOKEN_VAL
	if [ "$VIA_PANEL" = 0 ]; then
		write_client_profile
	fi
fi

say ""
say "  role        $ROLE"
say "  listen      $LISTEN"
say "  advertise   $ADVERTISE"
if [ -n "$PUB" ]; then
	say "  controller_pub  $PUB"
fi
say "  config      $LOFT_YAML"
say "  data        $LOFT_HOME"
say "  logs        journalctl -u loft-node -f"
if [ "$ROLE" = "controller" ] && [ "$VIA_PANEL" = 0 ]; then
	say "  client      $CLIENT"
fi
say ""
