"""Generate the update trust anchor from an explicitly selected public key."""
import base64
import os
from pathlib import Path
import re

Import("env")  # supplied by PlatformIO/SCons

release = os.environ.get("POCKET32_UPDATE_RELEASE", "1")
if not re.fullmatch(r"[1-9][0-9]{0,9}", release) or int(release) > 0xFFFFFFFF:
    raise ValueError("POCKET32_UPDATE_RELEASE must be a positive 32-bit release number")

path = os.environ.get("POCKET32_UPDATE_PUBLIC_KEY_FILE")
key = b""
if path:
    with Path(path).open("rb") as file:
        key = file.read(4097)
    if len(key) > 4096 or not re.fullmatch(
        rb"-----BEGIN PUBLIC KEY-----\r?\n(?:[A-Za-z0-9+/=]+\r?\n)+-----END PUBLIC KEY-----\r?\n?", key
    ):
        raise ValueError("expected exactly one public key PEM block")
    der = base64.b64decode(b"".join(key.splitlines()[1:-1]), validate=True)
    prefix = bytes.fromhex("3059301306072a8648ce3d020106082a8648ce3d03010703420004")
    if not der.startswith(prefix) or len(der) != len(prefix) + 64:
        raise ValueError("expected an uncompressed ECDSA P-256 public key")
    key += b"\0"

folder = Path(env.subst("$BUILD_DIR")) / "generated"
folder.mkdir(parents=True, exist_ok=True)
header = folder / "update_build.hpp"
values = ", ".join(f"0x{value:02x}" for value in key)
text = f"""#pragma once
#include <array>
#include <cstdint>
inline constexpr uint32_t pocket32Release = {release}u;
inline constexpr std::array<uint8_t, {len(key)}> pocket32UpdateKey{{{values}}};
"""
if not header.exists() or header.read_text() != text:
    header.write_text(text)
env.Append(CPPPATH=[str(folder)], LINKFLAGS=["-Wl,--undefined=pocket32_update_descriptor"])
