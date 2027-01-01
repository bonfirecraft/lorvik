#!/bin/sh
# Install the lorvik CLI (and optionally lorvikd) from a GitHub release.
#
#   sh install.sh [--all|--server] [version]
#
# Flags:
#   --all      install both lorvik and lorvikd
#   --server   install lorvikd only
#
# version is a release tag such as v0.3.0; default is the latest release.
# Environment:
#   LORVIK_INSTALL_DIR     target directory (default $HOME/.local/bin)
#   LORVIK_INSTALL_SERVER  set to 1 to install lorvikd alongside lorvik
#   LORVIK_DOWNLOAD_BASE   directory or URL prefix holding the archive and
#                          checksums.txt, replacing the GitHub release URL.
#                          A network source must be https; plain http is
#                          accepted for localhost only, never through a
#                          proxy. Redirects may not leave https, and a
#                          localhost http source may not redirect at all.
#                          Without curl, wget downloads from https sources
#                          that do not redirect (GitHub does: install curl).
set -eu

REPO="bonfirecraft/lorvik"

fail() {
	printf 'install.sh: %s\n' "$*" >&2
	exit 1
}

install_cli=1
install_server=${LORVIK_INSTALL_SERVER:-0}
case "$install_server" in
0 | 1) ;;
*) fail "invalid LORVIK_INSTALL_SERVER: $install_server (expected 0 or 1)" ;;
esac
version=""

for arg in "$@"; do
	case "$arg" in
	--all)
		install_cli=1
		install_server=1
		;;
	--server)
		install_cli=0
		install_server=1
		;;
	--help | -h)
		printf 'Usage: sh install.sh [--all|--server] [version]\n'
		exit 0
		;;
	-*)
		fail "unknown option: $arg (use --all or --server)"
		;;
	*)
		[ -z "$version" ] || fail "unexpected argument: $arg (usage: sh install.sh [--all|--server] [version])"
		version=$arg
		;;
	esac
done

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$os" in
linux | darwin) ;;
*) fail "unsupported OS: $os (linux and darwin only)" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "unsupported architecture: $(uname -m) (amd64 and arm64 only)" ;;
esac

if [ -n "${LORVIK_DOWNLOAD_BASE:-}" ]; then
	base=${LORVIK_DOWNLOAD_BASE%/}
elif [ -n "$version" ]; then
	base="https://github.com/$REPO/releases/download/$version"
else
	base="https://github.com/$REPO/releases/latest/download"
fi

case "$base" in
http://*)
	authority=${base#http://}
	authority=${authority%%/*}
	case "$authority" in
	*@*) fail "refusing the download source: a user name or password in the URL" ;;
	esac
	case "$authority" in
	localhost | localhost:* | 127.0.0.1 | 127.0.0.1:* | '[::1]' | '[::1]:'*) ;;
	*) fail "refusing $base: plain http is allowed for localhost only; use https" ;;
	esac
	;;
esac

install_dir=${LORVIK_INSTALL_DIR:-${HOME:?HOME is not set}/.local/bin}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

fetch() {
	case "$base" in
	file://*) cp "${base#file://}/$1" "$2" ;;
	https://*)
		if command -v curl >/dev/null 2>&1; then
			curl -fsSL --proto '=https' --proto-redir '=https' -o "$2" "$base/$1"
		elif command -v wget >/dev/null 2>&1; then
			# wget cannot refuse a redirect from https to http, so it follows none.
			wget -q --max-redirect=0 -O "$2" "$base/$1" ||
				fail "could not download $1 from the download source. Without curl this works only when the source does not redirect (GitHub does): install curl"
		else
			fail "curl is required for an https download"
		fi
		;;
	http://*)
		if command -v curl >/dev/null 2>&1; then
			curl -fsSL --noproxy '*' --proto '=http' --max-redirs 0 -o "$2" "$base/$1"
		elif command -v wget >/dev/null 2>&1; then
			wget -q --no-proxy --max-redirect=0 -O "$2" "$base/$1"
		else
			fail "curl or wget is required"
		fi
		;;
	*) cp "$base/$1" "$2" ;;
	esac
}

sha256_of() {
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$1" | cut -d ' ' -f 1
	elif command -v shasum >/dev/null 2>&1; then
		shasum -a 256 "$1" | cut -d ' ' -f 1
	else
		fail "sha256sum or shasum is required to verify the download"
	fi
}

install_binary() {
	bin=$1
	asset=$2
	want=$(awk -v f="$asset" 'length($0) > 66 && substr($0, 1, 64) ~ /^[0-9a-fA-F]+$/ &&
		(substr($0, 65, 2) == "  " || substr($0, 65, 2) == " *") && substr($0, 67) == f { print tolower(substr($0, 1, 64)) }' "$tmp/checksums.txt")
	[ -n "$want" ] || fail "$asset is not listed in checksums.txt"
	[ "$(printf '%s\n' "$want" | wc -l)" -eq 1 ] || fail "$asset is listed more than once in checksums.txt"

	printf 'Downloading %s\n' "$asset" >&2
	fetch "$asset" "$tmp/$asset" || fail "could not download $asset from the download source"
	got=$(sha256_of "$tmp/$asset")
	[ "$want" = "$got" ] || fail "checksum mismatch for $asset: expected $want, got $got"

	tar -xzf "$tmp/$asset" -C "$tmp" "$bin" || fail "could not extract $bin from $asset"
	mkdir -p "$install_dir"
	mv "$tmp/$bin" "$install_dir/$bin.new"
	chmod 755 "$install_dir/$bin.new"
	mv "$install_dir/$bin.new" "$install_dir/$bin"

	printf 'Installed %s\n' "$install_dir/$bin"
	"$install_dir/$bin" version
}

fetch checksums.txt "$tmp/checksums.txt" || fail "could not download checksums.txt from the download source"

server_asset=""
if [ "$install_server" = "1" ]; then
	suffix="_${os}_${arch}.tar.gz"
	server_matches=$(awk -v suf="$suffix" 'length($0) > 66 && substr($0, 1, 64) ~ /^[0-9a-fA-F]+$/ &&
		(substr($0, 65, 2) == "  " || substr($0, 65, 2) == " *") {
			name = substr($0, 67)
			if (substr(name, 1, 8) == "lorvikd_" && substr(name, length(name) - length(suf) + 1) == suf && index(name, "/") == 0) {
				print name
			}
		}' "$tmp/checksums.txt")
	[ -n "$server_matches" ] || fail "no lorvikd_*${suffix} archive is listed in checksums.txt"
	[ "$(printf '%s\n' "$server_matches" | wc -l)" -eq 1 ] || fail "multiple lorvikd_*${suffix} archives are listed in checksums.txt"
	server_asset=$server_matches
fi

if [ "$install_cli" -eq 1 ]; then
	install_binary lorvik "lorvik_${os}_${arch}.tar.gz"
fi

if [ -n "$server_asset" ]; then
	install_binary lorvikd "$server_asset"
fi

case ":${PATH}:" in
*":$install_dir:"*) ;;
*) printf '\n%s is not on your PATH. Add it, for example:\n  export PATH="%s:$PATH"\n' "$install_dir" "$install_dir" >&2 ;;
esac
