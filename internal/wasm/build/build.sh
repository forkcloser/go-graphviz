#!/usr/bin/env bash
# Build internal/wasm/graphviz.wasm: this module's C bridge compiled to
# wasm32-wasip1 with a pinned wasi-sdk and linked against Graphviz, then
# shrunk with a pinned binaryen.
#
# Graphviz is not built here. It is packcloser/graphviz's library for
# wasm32-wasip1 (lib/libgraphviz.a, Graphviz and expat, with its headers),
# which that repository builds from Graphviz's release tarball with the
# changes its UPSTREAM.md lists. A change to Graphviz's own source is made
# there, never here.
#
# Every input is a pins.yaml entry, read back with `limen pins get` and
# verified against its recorded sha256 before it is unpacked. No container
# and no system compiler: the result does not depend on the host that built
# it. The bridge's asserts embed __FILE__, so the path of this directory is
# mapped to a fixed name. Linux x86_64 and macOS arm64 produce the same blob,
# which the ci workflow proves on every change.
#
#   just build wasm                 # the recipe; limen on the hermetic PATH
#   WORK=/some/dir just build wasm  # keep downloads elsewhere
set -euo pipefail
export LC_ALL=C

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "${here}/../../.." && pwd)"
work="${WORK:-${root}/build/wasm}"
out="${root}/internal/wasm/graphviz.wasm"

# The pins name hosts the Go way; the archives name them their own way.
case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) host=macos-arm64; sdk_host=arm64-macos; binaryen_host=arm64-macos ;;
  Linux-aarch64) host=linux-arm64; sdk_host=arm64-linux; binaryen_host=aarch64-linux ;;
  Linux-x86_64) host=linux-amd64; sdk_host=x86_64-linux; binaryen_host=x86_64-linux ;;
  *) echo "unsupported host $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac

# pin <name> <field>: one value of a pins.yaml entry (version, url, sha256).
pin() {
  (cd "${root}" && limen pins get "$1" "$2")
}

graphviz_version="$(pin graphviz version)" # packcloser/graphviz's release: Graphviz's version and a build number
wasi_sdk_version="$(pin "wasi-sdk-${host}" version)"
binaryen_version="$(pin "binaryen-${host}" version)"

# fetch <pin> <file>: download the pin's url once into the work dir, verify
# against the pin's sha256 always.
fetch() {
  local name="$1" url sum
  local file="${work}/dl/$2"
  url="$(pin "${name}" url)"
  sum="$(pin "${name}" sha256)"
  mkdir -p "${work}/dl"
  if [ ! -f "${file}" ]; then
    echo "fetching ${name}"
    curl --proto '=https' --tlsv1.2 -fsSL --retry 5 --retry-delay 3 -o "${file}.part" "${url}"
    mv "${file}.part" "${file}"
  fi
  echo "${sum}  ${file}" | sha256sum -c - > /dev/null || {
    echo "${name}: sha256 mismatch against pins.yaml" >&2
    rm -f "${file}"
    exit 1
  }
}

# unpack <file> <dir> [anew]: extract the archive to its directory under the
# work dir. It is extracted beside its place and renamed there once tar is
# done, so a directory that is there is a whole one, and is kept; an
# extraction cut short leaves nothing a later build would compile.
#
# With "anew" the directory is removed and extracted again on every build.
# That is for the library: its directory's name carries no version, so one
# kept from a build before a bump would be linked in place of the pinned one.
unpack() {
  local file="${work}/dl/$1" dir="${work}/src/$2"
  if [ "${3:-}" = anew ]; then
    rm -rf "${dir:?}"
  fi
  [ -d "${dir}" ] && return
  rm -rf "${dir:?}.part"
  mkdir -p "${dir}.part"
  tar -xzf "${file}" -C "${dir}.part"
  [ -d "${dir}.part/$2" ] || { echo "$1 did not unpack to $2" >&2; exit 1; }
  mv "${dir}.part/$2" "${dir}"
  rmdir "${dir}.part"
}

sdk_dir="wasi-sdk-${wasi_sdk_version}.0-${sdk_host}"
binaryen_dir="binaryen-version_${binaryen_version}"
gv_dir="graphviz-wasm32-wasip1"

fetch "wasi-sdk-${host}" "${sdk_dir}.tar.gz"
fetch "binaryen-${host}" "${binaryen_dir}-${binaryen_host}.tar.gz"
fetch graphviz "${gv_dir}-${graphviz_version}.tar.gz"
unpack "${sdk_dir}.tar.gz" "${sdk_dir}"
unpack "${binaryen_dir}-${binaryen_host}.tar.gz" "${binaryen_dir}"
unpack "${gv_dir}-${graphviz_version}.tar.gz" "${gv_dir}" anew

sdk="${work}/src/${sdk_dir}"
wasm_opt="${work}/src/${binaryen_dir}/bin/wasm-opt"
wasm_dis="${work}/src/${binaryen_dir}/bin/wasm-dis"
gv="${work}/src/${gv_dir}"
inc="${gv}/include/graphviz"

# The library's BUILD is the record of how it was compiled. The bridge has
# to be compiled by the same compiler and with the flags that change what the
# library's types and calls mean, and linked with the emulations they name:
# each is held to BUILD here, so a library built another way stops the build
# where it would have made a module that misreads Graphviz's memory.
compiler="$("${sdk}/bin/clang" --version | sed -n 1p)"
abi_flags="--target=wasm32-wasip1 -funsigned-char -fno-strict-aliasing -D_WASI_EMULATED_SIGNAL -D_WASI_EMULATED_MMAN -D_WASI_EMULATED_PROCESS_CLOCKS"
emulations="-lwasi-emulated-mman -lwasi-emulated-getpid -lwasi-emulated-signal -lwasi-emulated-process-clocks"
grep -qxF "compiler: ${compiler}" "${gv}/BUILD" || {
  echo "the library was not built with the pinned wasi-sdk (${compiler}): move the wasi-sdk pins to its compiler, in BUILD" >&2
  exit 1
}
# BUILD writes what a program is to be given on indented lines, those two
# and no other: a line more is a flag the bridge is not compiled with.
named="$(grep '^[[:space:]]' "${gv}/BUILD" || true)"
[ "${named}" = "  ${abi_flags}
  ${emulations}" ] || {
  echo "the library's BUILD does not name the flags the bridge is compiled and linked with, and those alone: read it again" >&2
  exit 1
}

# The module is the library, redistributed: the notice of each licence the
# library's code is under is carried at the root of this repository, the one
# the archive ships, byte for byte. A file of the archive this list does not
# know stops the build: it may be a notice to carry.
for notice in COPYING:LICENSE-graphviz COPYING.expat:LICENSE-expat LICENSE.ellipse:LICENSE-ellipse LICENSE.randomkit:LICENSE-randomkit; do
  cmp -s "${gv}/${notice%%:*}" "${root}/${notice##*:}" || {
    echo "${notice##*:} is not the library's ${notice%%:*}: carry the notice the archive ships" >&2
    exit 1
  }
done
# Not carried: AUTHORS, which no licence asks to be reproduced, and
# cpl1.0.txt, the licence of the IPSEP solver (lib/vpsc, and neatogen's
# quad_prog_vpsc and constrained_majorization_ipsep), of which the library
# has no object.
for file in "${gv}"/* "${gv}"/.[!.]* "${gv}"/..?*; do
  # A pattern that matches nothing is left as it is written.
  [ -e "${file}" ] || continue
  case "${file##*/}" in
    AUTHORS | BUILD | COPYING | COPYING.expat | LICENSE.ellipse | LICENSE.randomkit | cpl1.0.txt | include | lib) ;;
    *)
      echo "${file##*/}: a file of the library's archive this build does not know: a notice to carry?" >&2
      exit 1
      ;;
  esac
done
case "$("${sdk}/bin/llvm-ar" t "${gv}/lib/libgraphviz.a")" in
  *vpsc* | *ipsep*)
    echo "the library holds the IPSEP solver: carry cpl1.0.txt, its licence" >&2
    exit 1
    ;;
esac

# The C library the wasi-sdk links the module with is in it too, and two of
# its parts ask for their notice: musl and cloudlibc. The wasi-sdk ships no
# notice. LICENSE-musl and LICENSE-cloudlibc are wasi-libc's
# libc-top-half/musl/COPYRIGHT and libc-bottom-half/cloudlibc/LICENSE at the
# commit the sdk says it was built from, held here by their digests: a
# wasi-sdk built from another commit stops the build until both are taken
# again from that one, and the three lines below moved together.
wasi_libc=1b72a152edb3
musl_notice=b870108ec5e7790e9f9919064f1b9421d62d5f9b0e6c230c6adf7ea2da62e97b
cloudlibc_notice=c8b789cf5a746611e6300a0cc7750dbf92b61912a709d04e639245f7290656d0
grep -qxF "wasi-libc: ${wasi_libc}" "${sdk}/VERSION" || {
  echo "the pinned wasi-sdk is not built from wasi-libc ${wasi_libc}: take LICENSE-musl and LICENSE-cloudlibc again from the commit its VERSION names" >&2
  exit 1
}
printf '%s  %s\n' "${musl_notice}" "${root}/LICENSE-musl" "${cloudlibc_notice}" "${root}/LICENSE-cloudlibc" | sha256sum -c - > /dev/null || {
  echo "LICENSE-musl or LICENSE-cloudlibc is not wasi-libc's notice at ${wasi_libc}" >&2
  exit 1
}

mkdir -p "${work}/out"
raw="${work}/out/graphviz.raw.wasm"

# The module exports what Go calls and nothing else: malloc and free, and the
# wasm_bridge_ functions, which bind.c and patch.c mark with WASM_EXPORT.
# Whatever Graphviz code none of them reaches is left in the library.
#
# It imports what bind.c marks with WASM_IMPORT, the callbacks the Go host
# provides, and the WASI calls listed after the link. The link takes no
# --import-undefined, so a symbol nothing defines stops the build here, where
# with the flag it became an import the host does not have and the module
# failed to load.

# The module's C stack is what native dot runs on, the main thread's 8 MiB
# (`ulimit -s`; Linux's _STK_LIM in include/uapi/linux/resource.h). wasm-ld
# gives 64 KiB when it is not told, and Graphviz recurses with the graph:
# clusters nested a thousand deep, which dot draws, overflowed it.
stack_size=$((8 * 1024 * 1024))

# The module's memory stops a page short of 2^32 bytes. wasm-ld gives it no
# maximum when it is not told, and the host grows it to 65,536 pages, where
# the address past its last byte is 0: malloc then went outside the memory,
# and the module trapped where it had an allocation to refuse.
max_memory=$((65535 * 65536))

echo "compiling the bridge against packcloser/graphviz ${graphviz_version} with wasi-sdk ${wasi_sdk_version}"
# shellcheck disable=SC2086 # the two flag lists are lists
"${sdk}/bin/clang" \
  -g0 -Os \
  -ffile-prefix-map="${work}=/work" \
  -ffile-prefix-map="${here}=/build" \
  --sysroot="${sdk}/share/wasi-sysroot" \
  ${abi_flags} \
  -Wextra \
  -Wno-format-security \
  -Wno-incompatible-pointer-types \
  -Wno-sign-compare \
  -Wno-unused-parameter \
  -Wl,--export=malloc \
  -Wl,--export=free \
  -Wl,--no-entry \
  -Wl,-z,stack-size="${stack_size}" \
  -Wl,--max-memory="${max_memory}" \
  -Wl,--error-limit=0 \
  -I"${inc}" \
  -I"${inc}/lib" \
  -I"${inc}/lib/cdt" \
  -I"${inc}/lib/cgraph" \
  -I"${inc}/lib/common" \
  -I"${inc}/lib/gvc" \
  -I"${inc}/lib/pathplan" \
  "${here}/patch.c" \
  "${here}/bind.c" \
  "${gv}/lib/libgraphviz.a" \
  ${emulations} \
  -o "${raw}"

# What the link does not see: an import some source declares for itself, and a
# WASI call a new wasi-libc starts to make. Every import of the module is a
# callback bind.c declares or one of the WASI calls below, which are the ones
# the module makes today and the host provides; anything else stops the build
# with its name, where it would have failed the load. A new WASI call is added
# here once the host is known to provide it.
wasi=(
  clock_time_get environ_get environ_sizes_get fd_close fd_fdstat_get
  fd_fdstat_set_flags fd_filestat_get fd_pread fd_prestat_dir_name
  fd_prestat_get fd_read fd_seek fd_write path_filestat_get path_open
  poll_oneoff proc_exit random_get
)
callbacks="$(sed -n 's/^WASM_IMPORT(\(.*\))$/env \1/p' "${here}/bind.c")"
[ -n "${callbacks}" ] || { echo "bind.c declares no import: WASM_IMPORT is not where this check reads it" >&2; exit 1; }
allowed="$({ echo "${callbacks}"; printf 'wasi_snapshot_preview1 %s\n' "${wasi[@]}"; } | sort)"
imported="$("${wasm_dis}" "${raw}" | sed -n 's/^ *(import "\([^"]*\)" "\([^"]*\)".*/\1 \2/p' | sort)"
[ -n "${imported}" ] || { echo "the module has no import: wasm-dis does not print them as this check reads them" >&2; exit 1; }
unknown="$(comm -13 <(echo "${allowed}") <(echo "${imported}"))"
if [ -n "${unknown}" ]; then
  echo "the module imports what is neither a callback bind.c declares nor a WASI call build.sh lists:" >&2
  echo "${unknown}" >&2
  exit 1
fi

# wasi-libc has two more parts under terms that ask for their notice,
# emmalloc and musl-fts, and the module holds neither: no notice of theirs
# is carried. A function of either stops the build with its name.
functions="$("${wasm_dis}" "${raw}" | sed -n 's/^ *(func \$\([^ )]*\).*/\1/p' | sort)"
case "${functions}" in
  *dlmalloc*) ;;
  *)
    echo "the module has no dlmalloc: wasm-dis does not name its functions as this check reads them" >&2
    exit 1
    ;;
esac
unnoticed="$(grep '^emmalloc\|^fts_' <<< "${functions}" || true)"
if [ -n "${unnoticed}" ]; then
  echo "the module holds wasi-libc's emmalloc or musl-fts: carry its notice" >&2
  echo "${unnoticed}" >&2
  exit 1
fi

echo "optimizing with binaryen ${binaryen_version}"
"${wasm_opt}" -g --strip --strip-producers -c -Os "${raw}" -o "${out}"
sha256sum "${out}"
