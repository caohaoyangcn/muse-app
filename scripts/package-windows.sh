#!/usr/bin/env bash
# Package Muse for Windows x64 as a portable folder + zip that a friend can
# simply extract and double-click.
#
#   Muse.exe            the app (built here, cross-compiled for windows/amd64)
#   ffmpeg.exe          bundled so thumbnails/metadata work without installing
#   ffprobe.exe         anything (see backend/platform/tools.go: exe dir first)
#   restic.exe          bundled restic 0.20.0 for 设置 → 备份 (Cloudflare R2)
#   README.txt          first-run notes for non-technical users
#   FFmpeg-LICENSE.txt  LGPL license text (required when redistributing)
#   restic-LICENSE.txt  BSD-2-Clause license text for restic
#   browser-extension/  optional Chrome/Edge extension for JavDB (load unpacked)
#   runtime/python/     bundled CPU Python + faster-whisper runtime for subtitles
#
# Usage:
#   scripts/package-windows.sh
#   MUSE_SKIP_BUILD=1 scripts/package-windows.sh   # reuse build/bin/Muse.exe
#   MUSE_NO_FFMPEG=1 scripts/package-windows.sh    # ship without FFmpeg
#   MUSE_NO_RESTIC=1 scripts/package-windows.sh    # ship without restic (backup disabled)
#   MUSE_FFMPEG_FLAVOR=static scripts/package-windows.sh  # 2 big exes, ~130 MB zip
#   MUSE_FFMPEG_ZIP=/path/to/ffmpeg-...-win64-lgpl.zip scripts/package-windows.sh
#
# Output: dist/Muse-<version>-win64/ and dist/Muse-<version>-win64.zip
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
step() { printf '\n==> %s\n' "$*"; }

# FFmpeg comes from BtbN's LGPL builds. "shared" ships ffmpeg.exe + ffprobe.exe
# plus their DLLs (~65 MB zip); "static" is two self-contained 130 MB exes
# (~130 MB zip). Shared is the default because friends have to download it.
FFMPEG_BASE="https://github.com/BtbN/FFmpeg-Builds/releases/latest/download"
FFMPEG_FLAVOR="${MUSE_FFMPEG_FLAVOR:-shared}"
case "$FFMPEG_FLAVOR" in
    shared) FFMPEG_ASSET="ffmpeg-master-latest-win64-lgpl-shared.zip" ;;
    static) FFMPEG_ASSET="ffmpeg-master-latest-win64-lgpl.zip" ;;
    *) die "MUSE_FFMPEG_FLAVOR must be 'shared' or 'static', got '$FFMPEG_FLAVOR'" ;;
esac
CACHE_DIR="$ROOT/.cache/ffmpeg-win64-$FFMPEG_FLAVOR"

# ---------- toolchain ----------

command -v go >/dev/null 2>&1 || die "go not found in PATH"
command -v node >/dev/null 2>&1 || die "node not found in PATH (needed for the frontend build)"
command -v npm >/dev/null 2>&1 || die "npm not found in PATH"

WAILS="$(command -v wails || true)"
if [ -z "$WAILS" ] && [ -x "${HOME}/go/bin/wails" ]; then
    WAILS="${HOME}/go/bin/wails"
fi
[ -n "$WAILS" ] || die "wails CLI not found. Install it with:
  go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0"

# Version comes from wails.json so the exe metadata, the folder name and the zip
# name always agree. Bump it there, not here.
VERSION="$(node -e 'const c=require("./wails.json");process.stdout.write((c.info&&c.info.productVersion)||"1.0.0")')"
[ -n "$VERSION" ] || die "cannot read info.productVersion from wails.json"

STAGE="$ROOT/dist/Muse-${VERSION}-win64"
ZIP="$ROOT/dist/Muse-${VERSION}-win64.zip"

printf 'Muse %s — portable Windows x64 package\n' "$VERSION"
printf '  wails: %s\n' "$WAILS"
printf '  go:    %s\n' "$(go version | awk '{print $3}')"

# ---------- build ----------

if [ "${MUSE_SKIP_BUILD:-0}" = "1" ] && [ -f build/bin/Muse.exe ]; then
    step "Reusing build/bin/Muse.exe"
else
    step "Building build/bin/Muse.exe (windows/amd64)"
    "$WAILS" build -platform windows/amd64 -clean -ldflags "-s -w"
fi

[ -f build/bin/Muse.exe ] || die "build/bin/Muse.exe was not produced"
file build/bin/Muse.exe | grep -q 'PE32+' || die "build/bin/Muse.exe is not a 64-bit Windows executable"

# The console client is a separate binary: Muse.exe is a GUI process and its
# stdout is not attached to the caller's terminal. Keep it in the same folder
# as Muse.exe so platform.ResolveDataDir finds muse.config.json / muse.portable.
step "Building build/bin/muse-cli.exe (windows/amd64)"
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath \
    -ldflags "-s -w -X muse-app/backend/cli.Version=$VERSION" \
    -o build/bin/muse-cli.exe ./cmd/muse-cli
[ -f build/bin/muse-cli.exe ] || die "build/bin/muse-cli.exe was not produced"

# ---------- bundled subtitle runtime ----------

# CPU-only Python + faster-whisper runtime. The app looks for runtime/python/
# next to Muse.exe; models are still lazily downloaded from ModelScope.
PYTHON_EMBED_VERSION="3.12.10"
PYTHON_EMBED_ASSET="python-${PYTHON_EMBED_VERSION}-embed-amd64.zip"
PYTHON_EMBED_URLS=(
    "https://www.python.org/ftp/python/${PYTHON_EMBED_VERSION}/${PYTHON_EMBED_ASSET}"
    "https://mirrors.huaweicloud.com/python/${PYTHON_EMBED_VERSION}/${PYTHON_EMBED_ASSET}"
)
PYTHON_EMBED_SHA256="4acbed6dd1c744b0376e3b1cf57ce906f9dc9e95e68824584c8099a63025a3c3"
RUNTIME_CACHE_DIR="$ROOT/.cache/subtitle-runtime-win64"
RUNTIME_BUILT="$RUNTIME_CACHE_DIR/python"

file_sha256() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then
        shasum -a 256 "$1" | awk '{print $1}'
    else
        printf 'error: sha256sum or shasum is required\n' >&2
        exit 1
    fi
}

find_build_python() {
    for candidate in python3 python; do
        if command -v "$candidate" >/dev/null 2>&1 && "$candidate" -m pip --version >/dev/null 2>&1; then
            printf '%s' "$candidate"
            return 0
        fi
    done
    return 1
}

if [ "${MUSE_NO_RUNTIME:-0}" = "1" ]; then
    step "Skipping subtitle runtime (MUSE_NO_RUNTIME=1)"
    RUNTIME_READY=0
else
    step "Preparing bundled subtitle runtime (Python ${PYTHON_EMBED_VERSION} + faster-whisper, CPU)"
    BUILD_PYTHON="$(find_build_python)" || die "python3 with pip not found (needed to download/assemble the Windows subtitle runtime)"
    mkdir -p "$RUNTIME_CACHE_DIR"
    RUNTIME_STAMP="py${PYTHON_EMBED_VERSION}-$(file_sha256 packaging/subtitle-runtime-requirements.txt)"
    RUNTIME_STAMP_FILE="$RUNTIME_BUILT/.muse-runtime-stamp"

    EMBED_ZIP="$RUNTIME_CACHE_DIR/$PYTHON_EMBED_ASSET"
    if [ ! -f "$EMBED_ZIP" ]; then
        command -v curl >/dev/null 2>&1 || die "curl not found and $EMBED_ZIP is missing"
        fetched=0
        for url in "${PYTHON_EMBED_URLS[@]}"; do
            printf '  downloading %s\n' "$url"
            if curl -fSL --retry 2 --connect-timeout 20 -o "$EMBED_ZIP.part" "$url"; then
                mv "$EMBED_ZIP.part" "$EMBED_ZIP"
                fetched=1
                break
            fi
            rm -f "$EMBED_ZIP.part"
        done
        [ "$fetched" = "1" ] || die "could not download Python embeddable zip"
    else
        printf '  using cached %s\n' "$EMBED_ZIP"
    fi
    got_sha="$(file_sha256 "$EMBED_ZIP")"
    [ "$got_sha" = "$PYTHON_EMBED_SHA256" ] || die "Python embeddable zip sha256 mismatch: got $got_sha"

    WHEELS_DIR="$RUNTIME_CACHE_DIR/wheels"
    if [ ! -f "$WHEELS_DIR/.complete" ] || [ "$(cat "$WHEELS_DIR/.complete")" != "$RUNTIME_STAMP" ]; then
        rm -rf "$WHEELS_DIR"
        mkdir -p "$WHEELS_DIR"
        printf '  downloading pinned win_amd64 wheels (cached in .cache/)\n'
        "$BUILD_PYTHON" -m pip download --quiet --only-binary=:all: \
            --platform win_amd64 --python-version 3.12 --implementation cp --abi cp312 \
            --dest "$WHEELS_DIR" -r packaging/subtitle-runtime-requirements.txt
        printf '%s\n' "$RUNTIME_STAMP" > "$WHEELS_DIR/.complete"
    else
        printf '  using cached wheels in %s\n' "$WHEELS_DIR"
    fi

    if [ -f "$RUNTIME_STAMP_FILE" ] && [ "$(cat "$RUNTIME_STAMP_FILE")" = "$RUNTIME_STAMP" ]; then
        printf '  using cached runtime in %s\n' "$RUNTIME_BUILT"
    else
        rm -rf "$RUNTIME_BUILT.tmp"
        mkdir -p "$RUNTIME_BUILT.tmp/Lib/site-packages"
        "$BUILD_PYTHON" - "$EMBED_ZIP" "$RUNTIME_BUILT.tmp" <<'PYRUNTIME'
import pathlib, sys, zipfile
zip_path, target = sys.argv[1], pathlib.Path(sys.argv[2])
with zipfile.ZipFile(zip_path) as archive:
    archive.extractall(target)
pth_files = list(target.glob("python*._pth"))
assert pth_files, "python*._pth not found in embeddable zip"
pth = pth_files[0]
text = pth.read_text(encoding="utf-8").replace("#import site", "import site")
if "Lib\\site-packages" not in text:
    text = text.rstrip() + "\nLib\\site-packages\n"
pth.write_text(text, encoding="utf-8")
PYRUNTIME
        "$BUILD_PYTHON" -m pip install --quiet --no-index --find-links "$WHEELS_DIR" \
            --target "$RUNTIME_BUILT.tmp/Lib/site-packages" \
            --platform win_amd64 --python-version 3.12 --implementation cp --abi cp312 \
            --only-binary=:all: --no-compile --upgrade \
            -r packaging/subtitle-runtime-requirements.txt
        printf '%s\n' "$RUNTIME_STAMP" > "$RUNTIME_BUILT.tmp/.muse-runtime-stamp"
        rm -rf "$RUNTIME_BUILT"
        mv "$RUNTIME_BUILT.tmp" "$RUNTIME_BUILT"
    fi
    RUNTIME_READY=1
fi

# ---------- bundled FFmpeg ----------

FFMPEG_FILES=()

if [ "${MUSE_NO_FFMPEG:-0}" = "1" ]; then
    step "Skipping FFmpeg (MUSE_NO_FFMPEG=1)"
else
    step "Preparing bundled FFmpeg (LGPL build)"

    ZIP_SRC="${MUSE_FFMPEG_ZIP:-$CACHE_DIR/$FFMPEG_ASSET}"
    if [ ! -f "$ZIP_SRC" ]; then
        command -v curl >/dev/null 2>&1 || die "curl not found and $ZIP_SRC is missing"
        mkdir -p "$CACHE_DIR"
        printf '  downloading %s (~170 MB, cached in .cache/)\n' "$FFMPEG_ASSET"
        curl -fSL --retry 3 -o "$ZIP_SRC.part" "$FFMPEG_BASE/$FFMPEG_ASSET"
        mv "$ZIP_SRC.part" "$ZIP_SRC"
    else
        printf '  using cached %s\n' "$ZIP_SRC"
    fi

    EXTRACT_DIR="$CACHE_DIR/extracted"
    rm -rf "$EXTRACT_DIR"
    mkdir -p "$EXTRACT_DIR"
    if command -v unzip >/dev/null 2>&1; then
        if [ "$FFMPEG_FLAVOR" = "shared" ]; then
            # ffmpeg.exe/ffprobe.exe load avcodec/avformat/... DLLs from their own
            # folder, so every DLL next to them must ship. ffplay is unused.
            unzip -q -j "$ZIP_SRC" '*/bin/*' '*/LICENSE.txt' -d "$EXTRACT_DIR"
            rm -f "$EXTRACT_DIR/ffplay.exe"
        else
            unzip -q -j "$ZIP_SRC" '*/bin/ffmpeg.exe' '*/bin/ffprobe.exe' '*/LICENSE.txt' -d "$EXTRACT_DIR"
        fi
    else
        # Windows GitHub runners don't always ship unzip. Reuse Python (already
        # needed for the subtitle runtime) so extraction works there too.
        PYTHON_UNZIP="${BUILD_PYTHON:-}"
        if [ -z "$PYTHON_UNZIP" ]; then
            PYTHON_UNZIP="$(command -v python3 || command -v python || true)"
        fi
        [ -n "$PYTHON_UNZIP" ] || die "unzip or python not found (needed to extract $FFMPEG_ASSET)"
        "$PYTHON_UNZIP" - "$ZIP_SRC" "$EXTRACT_DIR" "$FFMPEG_FLAVOR" <<'PYFFMPEG'
import pathlib, shutil, sys, zipfile

zip_path, target, flavor = sys.argv[1], pathlib.Path(sys.argv[2]), sys.argv[3]
wanted = {"ffmpeg.exe", "ffprobe.exe"}
with zipfile.ZipFile(zip_path) as archive:
    for member in archive.infolist():
        if member.is_dir():
            continue
        normalized = member.filename.replace("\\", "/")
        name = normalized.rsplit("/", 1)[-1]
        in_bin = "/bin/" in normalized
        if name == "LICENSE.txt":
            pass
        elif in_bin and (flavor == "shared" or name in wanted):
            if name == "ffplay.exe":
                continue
        else:
            continue
        with archive.open(member) as src, open(target / name, "wb") as dst:
            shutil.copyfileobj(src, dst)
PYFFMPEG
    fi

    [ -f "$EXTRACT_DIR/ffmpeg.exe" ] || die "ffmpeg.exe not found inside $ZIP_SRC"
    [ -f "$EXTRACT_DIR/ffprobe.exe" ] || die "ffprobe.exe not found inside $ZIP_SRC"
    FFMPEG_FILES=()
    while IFS= read -r f; do FFMPEG_FILES+=("$f"); done < <(find "$EXTRACT_DIR" -maxdepth 1 -type f ! -name LICENSE.txt)
fi

# ---------- bundled restic ----------

RESTIC_VERSION="0.20.0"
RESTIC_ASSET="restic_${RESTIC_VERSION}_windows_amd64.zip"
RESTIC_SHA256="bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe"
RESTIC_URL="https://github.com/restic/restic/releases/download/v${RESTIC_VERSION}/${RESTIC_ASSET}"
RESTIC_CACHE_DIR="$ROOT/.cache/restic-win64-${RESTIC_VERSION}"
RESTIC_EXE=""

if [ "${MUSE_NO_RESTIC:-0}" = "1" ]; then
    step "Skipping restic (MUSE_NO_RESTIC=1)"
else
    step "Preparing bundled restic ${RESTIC_VERSION} (BSD-2-Clause)"
    RESTIC_ZIP="$RESTIC_CACHE_DIR/$RESTIC_ASSET"
    if [ ! -f "$RESTIC_ZIP" ]; then
        command -v curl >/dev/null 2>&1 || die "curl not found and $RESTIC_ZIP is missing"
        mkdir -p "$RESTIC_CACHE_DIR"
        printf '  downloading %s (~14 MB, cached in .cache/)\n' "$RESTIC_ASSET"
        curl -fSL --retry 3 -o "$RESTIC_ZIP.part" "$RESTIC_URL"
        mv "$RESTIC_ZIP.part" "$RESTIC_ZIP"
    else
        printf '  using cached %s\n' "$RESTIC_ZIP"
    fi
    got_sha="$(file_sha256 "$RESTIC_ZIP")"
    [ "$got_sha" = "$RESTIC_SHA256" ] || die "restic zip sha256 mismatch: got $got_sha"
    RESTIC_EXTRACT_DIR="$RESTIC_CACHE_DIR/extracted"
    rm -rf "$RESTIC_EXTRACT_DIR"
    mkdir -p "$RESTIC_EXTRACT_DIR"
    if command -v unzip >/dev/null 2>&1; then
        unzip -q -j "$RESTIC_ZIP" '*.exe' -d "$RESTIC_EXTRACT_DIR"
    else
        PYTHON_UNZIP="${BUILD_PYTHON:-}"
        if [ -z "$PYTHON_UNZIP" ]; then
            PYTHON_UNZIP="$(command -v python3 || command -v python || true)"
        fi
        [ -n "$PYTHON_UNZIP" ] || die "unzip or python not found (needed to extract $RESTIC_ASSET)"
        "$PYTHON_UNZIP" - "$RESTIC_ZIP" "$RESTIC_EXTRACT_DIR" <<'PYRESTIC'
import pathlib, shutil, sys, zipfile
zip_path, target = sys.argv[1], pathlib.Path(sys.argv[2])
with zipfile.ZipFile(zip_path) as archive:
    for member in archive.infolist():
        if member.is_dir() or not member.filename.lower().endswith(".exe"):
            continue
        with archive.open(member) as src, open(target / "restic.exe", "wb") as dst:
            shutil.copyfileobj(src, dst)
PYRESTIC
    fi
    RESTIC_SRC="$(find "$RESTIC_EXTRACT_DIR" -maxdepth 1 -type f -iname '*.exe' | head -n 1)"
    [ -n "$RESTIC_SRC" ] || die "restic.exe not found inside $RESTIC_ZIP"
    RESTIC_EXE="$RESTIC_CACHE_DIR/restic.exe"
    cp "$RESTIC_SRC" "$RESTIC_EXE"
fi

# ---------- stage ----------

step "Staging $STAGE"
rm -rf "$STAGE"
mkdir -p "$STAGE"

cp build/bin/Muse.exe "$STAGE/Muse.exe"
cp build/bin/muse-cli.exe "$STAGE/muse-cli.exe"
if [ "${#FFMPEG_FILES[@]}" -gt 0 ]; then
    cp "${FFMPEG_FILES[@]}" "$STAGE/"
    cp "$EXTRACT_DIR/LICENSE.txt" "$STAGE/FFmpeg-LICENSE.txt"
fi
if [ -n "$RESTIC_EXE" ]; then
    cp "$RESTIC_EXE" "$STAGE/restic.exe"
    cp packaging/restic-LICENSE.txt "$STAGE/restic-LICENSE.txt"
fi
if [ "${RUNTIME_READY:-0}" = "1" ]; then
    mkdir -p "$STAGE/runtime"
    cp -r "$RUNTIME_BUILT" "$STAGE/runtime/python"
    rm -f "$STAGE/runtime/python/.muse-runtime-stamp"
    [ -f "$STAGE/runtime/python/LICENSE.txt" ] && cp "$STAGE/runtime/python/LICENSE.txt" "$STAGE/Python-LICENSE.txt"
fi
cp packaging/README-Windows.txt "$STAGE/README.txt"
cp packaging/THIRD-PARTY-NOTICES.txt "$STAGE/THIRD-PARTY-NOTICES.txt"

# The JavDB extension ships as an unpacked folder: the user points Chrome's
# "Load unpacked" at it. It has no build step, but it is worth checking that its
# scripts parse and that its origin list still matches the server's allowlist.
step "Checking the browser extension"
node scripts/check-extension.mjs
rm -rf "$STAGE/browser-extension"
cp -r browser-extension "$STAGE/browser-extension"
# Ship the user-facing extension guide instead of the source-repo README, which
# documents developer scripts that are not part of the package.
cp packaging/README-browser-extension.md "$STAGE/browser-extension/README.md"

# Windows users should be able to read these in Notepad; LF-only text files are
# fine on Windows 10 1903+ but CRLF removes any doubt.
if command -v perl >/dev/null 2>&1; then
    perl -pi -e 's/\r?\n/\r\n/' "$STAGE/README.txt" "$STAGE/THIRD-PARTY-NOTICES.txt" "$STAGE/browser-extension/README.md"
fi

# ---------- zip ----------

step "Creating $(basename "$ZIP")"
rm -f "$ZIP"
if command -v zip >/dev/null 2>&1; then
    ( cd "$ROOT/dist" && zip -q -r -9 "$(basename "$ZIP")" "$(basename "$STAGE")" )
elif command -v 7z >/dev/null 2>&1; then
    ( cd "$ROOT/dist" && 7z a -tzip -mx=9 "$(basename "$ZIP")" "$(basename "$STAGE")" >/dev/null )
elif command -v tar >/dev/null 2>&1; then
    ( cd "$ROOT/dist" && tar -a -c -f "$(basename "$ZIP")" "$(basename "$STAGE")" )
else
    die "no zip, 7z or zip-capable tar found"
fi

# ---------- report ----------

if command -v sha256sum >/dev/null 2>&1; then
    SHA="$(sha256sum "$ZIP" | awk '{print $1}')"
else
    SHA="$(shasum -a 256 "$ZIP" | awk '{print $1}')"
fi

printf '\nDone.\n'
printf '  folder: %s\n' "$STAGE"
printf '  zip:    %s (%.0f MB)\n' "$ZIP" "$(( $(wc -c < "$ZIP") / 1048576 ))"
printf '  sha256: %s\n' "$SHA"
printf '\nRe-send the zip after bumping info.productVersion in wails.json; friends\nreplace the folder contents and keep %%LOCALAPPDATA%%\\Muse\\ untouched.\n'
