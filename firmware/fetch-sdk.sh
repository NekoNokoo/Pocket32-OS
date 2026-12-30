#!/bin/sh
set -eu

firmware_dir=$(CDPATH= cd "$(dirname "$0")" && pwd)
scratch=$(mktemp -d "$firmware_dir/.dependency-fetch.XXXXXX")
trap 'rm -rf "$scratch"' EXIT

fetch() {
    target="$firmware_dir/$1"
    ref="$2"
    if [ -d "$target" ]; then
        if [ "$(cat "$target/.pocket32-revision" 2>/dev/null)" = "$ref" ]; then
            return
        fi
        printf 'Dependency has a different or unknown revision: %s\n' "$target" >&2
        exit 1
    fi

    curl --fail --silent --show-error --location --retry 2 "$3" --output "$scratch/source.tar.gz"
    printf '%s  %s\n' "$4" "$scratch/source.tar.gz" | shasum -a 256 -c -
    mkdir "$scratch/source"
    tar -xzf "$scratch/source.tar.gz" -C "$scratch/source" --strip-components=1
    printf '%s\n' "$ref" > "$scratch/source/.pocket32-revision"
    python3 - "$scratch/source" "$target" "$ref" <<'PYTHON'
from pathlib import Path
import shutil
import sys

source, target = map(Path, sys.argv[1:3])
try:
    source.rename(target)
except OSError:
    marker = target / ".pocket32-revision"
    if not marker.is_file() or marker.read_text().strip() != sys.argv[3]:
        raise
    shutil.rmtree(source)
PYTHON
}

case "${1:-device}" in
    device)
        fetch .freeink-sdk 57cd928e7e2e59c109b4389d708e24633be8c7e5 \
            https://codeload.github.com/Free-Ink/freeink-sdk/tar.gz/57cd928e7e2e59c109b4389d708e24633be8c7e5 \
            88d45eacee98987f93785e28e0c71c9a03c6ef1a9631fe8101b196470877dff0
        ;;
    host)
        ;;
    *)
        printf 'Usage: %s [device|host]\n' "$0" >&2
        exit 1
        ;;
esac

fetch .yyjson 0.13.0 \
    https://codeload.github.com/ibireme/yyjson/tar.gz/refs/tags/0.13.0 \
    34e0f62a2bc11ab20d601e8ca1cc2b2079503aa45119a19133d89d19b94a0fae

# This upstream C library has no PlatformIO manifest.
cat > "$scratch/library.json" <<'JSON'
{
  "name": "yyjson",
  "version": "0.13.0",
  "license": "MIT",
  "build": { "srcDir": "src", "includeDir": "src" }
}
JSON
mv "$scratch/library.json" "$firmware_dir/.yyjson/library.json"
