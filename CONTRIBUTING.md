# Contributing to Pocket32

Start with the [hardware-free demo](README.en.md) and [development guide](docs/en/DEVELOPMENT.md). For a bug report, include the build, selected language packs, OS, orientation and the smallest steps that reproduce it. Mention whether it happens in the simulator, on hardware or both. For hardware, include the board revision and omit serial numbers.

Use sample data in screenshots. Remove pairing codes, network addresses, Wi-Fi names, local paths and personal media. Never attach credentials, storage images, private keys or backups. Report security issues privately to the maintainer. See [security notes](SECURITY.md).

Keep changes focused. Test both languages and both orientations for UI work. Add regression tests and update the change log. When changing a wire or profile format, update its version, Go validation, TypeScript definitions, JSON Schema, fixtures and protocol notes together. Keep the reader limited to permitted action IDs.
