#!/bin/sh
# Install hycli and its bundled plugins from source.
#
#   curl -fsSL https://raw.githubusercontent.com/Salvadego/HyCLI/master/install.sh | sh
#   ./install.sh                       # from a checkout: builds that checkout
#
# Needs git and Go 1.25 or newer. Settings (environment variables):
#   HYCLI_REF       branch or tag to install (default: master; ignored in a checkout)
#   HYCLI_BIN_DIR   where hycli goes (default: $(go env GOBIN), else $(go env GOPATH)/bin)
#   HYCLI_PLUGINS   plugins to install (default: "flex impex log script")
#
# Plugins go to ~/.local/share/hycli/plugins. Re-run the script, or run
# `hycli install --all hycli`, to update everything.
set -eu

ref="${HYCLI_REF:-master}"
plugins="${HYCLI_PLUGINS:-flex impex log script}"
repository="https://github.com/Salvadego/HyCLI.git"
go_minor_min=25

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

command -v go >/dev/null 2>&1 || fail "Go is not installed: https://go.dev/dl/"
command -v git >/dev/null 2>&1 || fail "git is not installed"

# "go1.26.2" -> 26. Go 2 does not exist yet; refuse anything that is not 1.x.
go_version="$(go env GOVERSION)"
go_minor="$(echo "$go_version" | sed -n 's/^go1\.\([0-9]*\).*/\1/p')"
[ -n "$go_minor" ] || fail "cannot read the Go version from '$go_version'"
[ "$go_minor" -ge "$go_minor_min" ] ||
	fail "Go 1.$go_minor_min or newer is needed, found $go_version"

bin_dir="${HYCLI_BIN_DIR:-$(go env GOBIN)}"
[ -n "$bin_dir" ] || bin_dir="$(go env GOPATH)/bin"
mkdir -p "$bin_dir"

# Build the checkout this script is in, if it is in one; otherwise a fresh clone.
# Piped into sh, $0 is "sh", not this file: then always clone.
script_dir=""
if [ "$(basename "$0")" = "install.sh" ] && [ -f "$0" ]; then
	script_dir="$(cd "$(dirname "$0")" && pwd)"
fi
if [ -n "$script_dir" ] && [ -f "$script_dir/go.mod" ] && [ -d "$script_dir/plugins" ]; then
	source_dir="$script_dir"
	echo "building the checkout in $source_dir"
else
	source_dir="$(mktemp -d)"
	trap 'rm -rf "$source_dir"' EXIT INT TERM
	echo "cloning $repository ($ref)"
	git clone --quiet --depth 1 --branch "$ref" "$repository" "$source_dir"
	# A clone must build against its go.mod, never a go.work found elsewhere.
	export GOWORK=off
fi

version="$(git -C "$source_dir" describe --tags --always --dirty 2>/dev/null || echo unknown)"
echo "building hycli $version -> $bin_dir/hycli"
(cd "$source_dir" && go build -trimpath -ldflags "-X HyCLI/cmd.Version=$version" \
	-o "$bin_dir/hycli.new" .)
mv "$bin_dir/hycli.new" "$bin_dir/hycli"

# hycli builds and installs its own plugins; one code path for install and update.
# shellcheck disable=SC2086 # $plugins is a word list on purpose
"$bin_dir/hycli" plugin install --source "$source_dir" $plugins

case ":$PATH:" in
*":$bin_dir:"*) ;;
*) echo "note: $bin_dir is not on your PATH; add it to use hycli" >&2 ;;
esac

echo
"$bin_dir/hycli" doctor --no-connect || true
echo
echo "Next: hycli config add   (then: hycli doctor)"
