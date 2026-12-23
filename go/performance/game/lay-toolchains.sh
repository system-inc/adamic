#!/usr/bin/env bash
# The Benchmarks Game's toolchains and offline dependency sets (#xatfpdg), laid at one prefix, /opt/bench-game, so a
# sealed job with no network builds and runs the game's Go, Rust and C entries (`go run ./go/performance -game`; README.md here
# names where each lands and the flag that reads it). Run it as root on a fresh image builder, from an adamic checkout,
# as a step of its own before anything walls the box off: everything here is fetched, so it runs while the box can
# still resolve names, and an image that names this prefix by its manifest.json runs it before writing its own manifest.
#   bash go/performance/game/lay-toolchains.sh
# It reads its inputs where the checkout holds them, beside it: rust-deps' Cargo.toml, Cargo.lock, src/lib.rs and
# .cargo/config.toml, and this directory's go.mod and go.sum. Nothing laid here is ever on the PATH: a job names each
# tool by its full path, so no system Go or Rust can be picked up in its place.
set -euo pipefail
cd "$(dirname "$0")"

prefix=/opt/bench-game
goVersion=1.23.1
rustVersion=1.84.1
pcrePackages="libpcre3=2:8.39-15build1 libpcre3-dev=2:8.39-15build1 libpcre2-8-0=10.42-4ubuntu2.2 libpcre2-16-0=10.42-4ubuntu2.2 libpcre2-32-0=10.42-4ubuntu2.2 libpcre2-posix3=10.42-4ubuntu2.2 libpcre2-dev=10.42-4ubuntu2.2 pkgconf=1.8.1-2build1 pkgconf-bin=1.8.1-2build1 libpkgconf3=1.8.1-2build1"
# The crates cargo vendor lays for Cargo.lock: its 45 packages less the crate itself, Runtime Performance's count
crateCount=44
goRoot=$prefix/go$goVersion
rustRoot=$prefix/rust-$rustVersion

refuse() {
	echo "lay-toolchains.sh: $*" >&2
	exit 1
}

# The builder's architecture in Go's word, from its own `uname -m` (#nberqxx): x86_64 is amd64 and aarch64 is arm64, and
# any other refuses. go/performance/lay_toolchains_test.go runs it with a uname of its own
architectureOf() { # machine
	case $1 in
		x86_64) echo amd64 ;;
		aarch64) echo arm64 ;;
		*) refuse "this builder's uname -m reads '$1', neither x86_64 nor aarch64" ;;
	esac
}
architecture=$(architectureOf "$(uname -m)") || exit 1
# Go's and Rust's tarballs for that architecture, each held to the sha256 its publisher posts (go.dev/dl's and
# static.rust-lang.org's .sha256, read Nov 24), and the one target's standard library Rust installs. The pcre and
# pkgconf versions above are noble's on both, each published for amd64 and arm64 alike
case $architecture in
	amd64)
		goSha256=49bbb517cfa9eee677e1e7897f7cf9cfdbcf49e05f61984a2789136de359f9bd
		rustTarget=x86_64-unknown-linux-gnu
		rustSha256=e4f3331794f1a32c56f837030912d80b5a3d9669f4b497c91611d65bd6ada97b
		;;
	arm64)
		goSha256=faec7f7f8ae53fda0f3d408f52182d942cc89ef5b7d3d9f23ff117437d4b2d2f
		rustTarget=aarch64-unknown-linux-gnu
		rustSha256=5a4549888504a1a2336d6f6210af945a2c772b487555c432fa1fa08ea72e5b6a
		;;
esac
rustComponents=rustc,cargo,rust-std-$rustTarget

# The inputs, each read for its sha256 as the checkout holds it, before anything is fetched: the manifest records each,
# and the crates and the modules are laid under their lock file's
sha256Of() { # file
	[ -f "$1" ] || refuse "$1 isn't beside this script: run the one in an adamic checkout's go/performance/game"
	sha256sum "$1" | cut -c1-64
}
cargoTomlSha256=$(sha256Of rust-deps/Cargo.toml) || exit 1
cargoLockSha256=$(sha256Of rust-deps/Cargo.lock) || exit 1
libRsSha256=$(sha256Of rust-deps/src/lib.rs) || exit 1
cargoConfigSha256=$(sha256Of rust-deps/.cargo/config.toml) || exit 1
goModSha256=$(sha256Of go.mod) || exit 1
goSumSha256=$(sha256Of go.sum) || exit 1
vendor=$prefix/cargo-vendor/$cargoLockSha256
modules=$prefix/gomod/$goSumSha256
[ ! -e "$prefix" ] || refuse "$prefix is already there, and this recipe deletes no tree"

# One work directory for every download, the crate, the module and the cargo home, removed however the recipe ends.
# HOME points into it too, so no curl, cargo or go reads or writes root's own dotfiles, caches or Go environment.
work=$(mktemp -d /var/tmp/bench-game.XXXXXX)
trap 'rm -rf -- "$work"' EXIT
export HOME=$work/home
mkdir "$HOME"

fetch() { # url file
	curl -fsSL --proto =https --proto-redir =https --tlsv1.2 --max-time 1800 -o "$2" "$1" || refuse "fetching $1 failed"
}

install -d -o root -g root -m 0755 "$prefix"

# Go, from go.dev's tarball held to its published sha256, at its own versioned root
fetch "https://go.dev/dl/go$goVersion.linux-$architecture.tar.gz" "$work/go.tar.gz"
echo "$goSha256  $work/go.tar.gz" | sha256sum -c --quiet || refuse "go$goVersion's tarball isn't the $goSha256 this recipe names"
install -d -o root -g root -m 0755 "$goRoot"
tar -C "$goRoot" --strip-components=1 --no-same-owner -xzf "$work/go.tar.gz"
goRead=$(GOTOOLCHAIN=local "$goRoot/bin/go" version)
[ "$goRead" = "go version go$goVersion linux/$architecture" ] || refuse "$goRoot/bin/go reads '$goRead', not go$goVersion linux/$architecture"

# Rust, from static.rust-lang.org's standalone tarball held to its sha256, with the compiler, cargo and the one
# target's standard library alone
fetch "https://static.rust-lang.org/dist/rust-$rustVersion-$rustTarget.tar.xz" "$work/rust.tar.xz"
echo "$rustSha256  $work/rust.tar.xz" | sha256sum -c --quiet || refuse "rust $rustVersion's tarball isn't the $rustSha256 this recipe names"
mkdir "$work/rust"
tar -C "$work/rust" --strip-components=1 --no-same-owner -xJf "$work/rust.tar.xz"
"$work/rust/install.sh" --prefix="$rustRoot" --components="$rustComponents" || refuse "rust's install.sh didn't install $rustComponents"
rustRead=$("$rustRoot/bin/rustc" --version)
case $rustRead in "rustc $rustVersion "*) ;; *) refuse "$rustRoot/bin/rustc reads '$rustRead', not $rustVersion" ;; esac

# PCRE 1 and 2, the libraries and headers go-pcre and pcre2-sys link, by the exact versions named. apt verifies each
# .deb against the archive's signed index, and dpkg -x unpacks it under the prefix alone, so the system's own packages
# never change. pkgconf rides with them into the same prefix (#xatfpdg, Runtime Performance): go-pcre links through
# cgo's pkg-config, and pcre2-sys uses the laid libpcre2 only when pkg-config finds it. Noble's pkgconf 1.8.1-2build1
# is three packages, pkgconf's pkg-config names, pkgconf-bin's binary and libpkgconf3's library it loads. The work
# directory is root's 0700, so apt downloads as root rather than as _apt, and says so.
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
mkdir "$work/debs"
(cd "$work/debs" && apt-get download -q $pcrePackages) || refuse "apt didn't download pcre's and pkgconf's pinned versions: $pcrePackages"
for pinned in $pcrePackages; do
	name=${pinned%%=*}
	version=${pinned#*=}
	debs=("$work/debs/${name}_"*.deb)
	[ ${#debs[@]} = 1 ] && [ -f "${debs[0]}" ] || refuse "apt left no one .deb of $name"
	[ "$(dpkg-deb -f "${debs[0]}" Package)" = "$name" ] || refuse "${debs[0]##*/} isn't the package $name"
	debVersion=$(dpkg-deb -f "${debs[0]}" Version)
	[ "$debVersion" = "$version" ] || refuse "$name downloaded at $debVersion, not the $version named"
done
[ "$(ls "$work/debs" | grep -c '\.deb$')" = "$(echo $pcrePackages | wc -w)" ] || refuse "apt left more .debs than the pcre and pkgconf packages named"
install -d -o root -g root -m 0755 "$prefix/pcre"
for deb in "$work/debs"/*.deb; do dpkg -x "$deb" "$prefix/pcre"; done
(cd "$work/debs" && sha256sum -- *.deb) > "$prefix/pcre.sums"

# The crates, vendored offline from Cargo.lock in a copy of the crate, by the game's own cargo with a cargo home of its
# own. src/lib.rs stands since cargo reads the manifest's targets, and .cargo/config.toml since its resolver setting is
# the one Cargo.lock was made under. RUSTC names the game's compiler, since that resolver asks rustc its version and no
# rustc is on the PATH. --locked refuses any change to Cargo.lock, and it's compared byte for byte all the same.
# --versioned-dirs lays each crate at <package>-<version>, which is how -game tells a crate's rlib from another
# version's: it reads that directory in the .d file beside it. Under cargo's bare names it finds none of them.
crate=$work/crate
install -d -m 0755 "$crate" "$crate/src" "$crate/.cargo" "$prefix/cargo-vendor"
cp rust-deps/Cargo.toml rust-deps/Cargo.lock "$crate/"
cp rust-deps/src/lib.rs "$crate/src/lib.rs"
cp rust-deps/.cargo/config.toml "$crate/.cargo/config.toml"
(cd "$crate" && CARGO_HOME="$work/cargo-home" RUSTC="$rustRoot/bin/rustc" "$rustRoot/bin/cargo" vendor --locked --versioned-dirs "$vendor" > "$work/vendor.config.toml") ||
	refuse "cargo vendor didn't vendor Cargo.lock's crates"
crates=$(find "$vendor" -mindepth 1 -maxdepth 1 -type d | wc -l)
[ "$crates" = $crateCount ] || refuse "cargo vendor laid $crates crates, not the $crateCount Cargo.lock names"
cmp -s "$crate/Cargo.lock" rust-deps/Cargo.lock || refuse "Cargo.lock changed under cargo vendor"
# The [source] replacement cargo printed, which a job's .cargo/config.toml takes to build from the vendored crates
grep -qxF "directory = \"$vendor\"" "$work/vendor.config.toml" || refuse "cargo vendor's config doesn't name $vendor"
install -o root -g root -m 0644 "$work/vendor.config.toml" "$vendor.config.toml"

# The Go modules, downloaded into a module cache a job reads with GOPROXY=off, each checked against go.sum and the
# checksum database as it comes
module=$work/module
install -d -m 0755 "$module" "$prefix/gomod"
cp go.mod go.sum "$module/"
(cd "$module" && GOMODCACHE="$modules" GOFLAGS=-mod=mod GOTOOLCHAIN=local GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org "$goRoot/bin/go" mod download all) ||
	refuse "go mod download didn't download go.sum's modules"
cmp -s "$module/go.sum" go.sum || refuse "go.sum changed under go mod download"

# Root's whole and written by no one else, and the work directory gone by name before the recipe says it held
chown -R root:root "$prefix"
chmod -R go-w "$prefix"
[ -z "$(find "$prefix" ! -user root -print -quit)" ] || refuse "$prefix holds a file root doesn't own"
[ -z "$(find "$prefix" ! -type l -perm /022 -print -quit)" ] || refuse "$prefix holds a file another account may write"
rm -rf -- "$work"
trap - EXIT
[ ! -e "$work" ] || refuse "$work is still there"
for tool in go gofmt rustc cargo; do
	! command -v "$tool" > /dev/null || refuse "a $tool is on the PATH"
done

# The prefix's manifest, written last, which an image that holds the prefix names by its sha256, so every byte here
# decides the image's tag. It records the sha256 of each input as this run read it. Its tree is the sha256 of every
# file's sha256sum line under the prefix and a `link <target>  <path>` line for every symlink, each list sorted,
# manifest.json itself aside.
tree=$(cd "$prefix" && { find . -type f -print0 | LC_ALL=C sort -z | xargs -0r sha256sum; find . -type l -printf 'link %l  %p\n' | LC_ALL=C sort; } | sha256sum | cut -c1-64)
pcreJson=$(for pinned in $pcrePackages; do printf '"%s", ' "$pinned"; done)
cat > "$prefix/manifest.json" << JSON
{
  "issue": "#xatfpdg",
  "prefix": "$prefix",
  "go": { "version": "go$goVersion", "root": "$goRoot", "tarballSha256": "$goSha256" },
  "rust": { "version": "$rustVersion", "root": "$rustRoot", "tarballSha256": "$rustSha256", "components": "$rustComponents" },
  "pcre": { "root": "$prefix/pcre", "packages": [${pcreJson%, }], "sumsSha256": "$(sha256sum "$prefix/pcre.sums" | cut -c1-64)" },
  "cargoVendor": { "directory": "$vendor", "config": "$vendor.config.toml", "cargoTomlSha256": "$cargoTomlSha256", "cargoLockSha256": "$cargoLockSha256", "libRsSha256": "$libRsSha256", "cargoConfigSha256": "$cargoConfigSha256", "crates": $crateCount },
  "goModules": { "modCache": "$modules", "goModSha256": "$goModSha256", "goSumSha256": "$goSumSha256" },
  "treeSha256": "$tree"
}
JSON
chown root:root "$prefix/manifest.json"
chmod 0644 "$prefix/manifest.json"
echo "manifest $(sha256sum "$prefix/manifest.json" | cut -c1-64) tree $tree"

echo "benchRecipe ok: go$goVersion rust $rustVersion crates $crates tree ${tree:0:16}"
