"""Embed the same default JSON used by Pocket Bridge."""
from pathlib import Path

Import("env")  # supplied by PlatformIO/SCons

root = Path(env.subst("$PROJECT_DIR")).parent
source = root / "protocol/default-profile.json"
folder = Path(env.subst("$BUILD_DIR")) / "generated"
folder.mkdir(parents=True, exist_ok=True)
data = source.read_bytes()
rows = []
for offset in range(0, len(data), 16):
    rows.append("    " + ", ".join(f"0x{value:02x}" for value in data[offset:offset + 16]) + ",")
header = folder / "default_profile.hpp"
text = "#pragma once\n#include <cstdint>\ninline constexpr uint8_t defaultProfile[] = {\n" + "\n".join(rows) + "\n};\n"
if not header.exists() or header.read_text() != text:
    header.write_text(text)
env.Append(CPPPATH=[str(folder)])
