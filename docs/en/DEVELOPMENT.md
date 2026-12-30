# Development

Start with the [local demo](../../README.en.md). Go Bridge serves the built Vite assets. Studio and Simulator exchange versioned Pocket Protocol messages with Bridge. Windows integration lives in Bridge adapters. The ESP32-S3 target uses the hardware abstraction layer in firmware. Keep action executables and arguments on the host.

## Test locally

Run from the root after npm ci. Shell examples assume a POSIX shell, CMake and a C++17 compiler.

```sh
npm run build --workspace studio
go test ./...
sh firmware/fetch-sdk.sh host
cmake -S firmware -B out/host
cmake --build out/host
ctest --test-dir out/host --output-on-failure
cd studio
npx playwright install chromium
POCKET32_FRAME_PROBE="$PWD/../out/host/firmware_profile_tests" npm test
```

For the English integration test, build the local demo first. Run from the repository root.

```sh
POCKET_ENGLISH_TEST=1 POCKET32_BRIDGE_EXE="$PWD/out/demo/bridge" npm test --workspace studio -- english-ui.spec.ts
POCKET_EXPORT=../out/en/profiles npm test --workspace studio -- language.spec.ts
POCKET32_LANGUAGE=languages/en/P32EN.TXT POCKET32_FIXTURE=sample out/host/firmware_profile_tests --snapshot out/en/profiles/all-portrait.json out/en/home.pbm 0
```

The snapshot is a one-bit PBM. Omit POCKET32_FIXTURE for disconnected data. Use the [firmware workflow](../../.github/workflows/firmware.yml) for extra crypto tests. For Windows packaging see the [desktop workflow](../../.github/workflows/foundation.yml).

## Build the trial image locally

With PlatformIO and the pinned dependencies available, use the explicit target. These commands build and inspect the application image only.

```sh
sh firmware/fetch-sdk.sh device
pio run -d firmware -e x4pro-wifi-trial
go run ./firmware/cmd/pocket-update inspect-image -image firmware/.pio/build/x4pro-wifi-trial/firmware.bin
```

## Language resources

The PC reads Pocket32.en.json once next to the executable. Bridge serves the catalog to the browser on the local /language.json route. UI modules initialize after loading it. Only translate product strings, never user input or protocol identifiers. The reader loads a separate UTF-8 tab-separated file into PSRAM. Keep LF endings, leading spaces in units and exact format specifiers. The reader table version and entry count must match the loader. Neither pack contains executable code. See [language sources](../../languages/en).

## Desktop releases

Keep the private signing seed offline. Never include it in Git, an issue, a release or a backup shared with testers. The desktop verifier uses its own pinned Ed25519 public key. It is independent of firmware keys. Forks can initialize a separate seed with the sign-client init command and replace publicHex in bridge/internal/clientupdate/key.go with the resulting public key before building.

Increment Build in bridge/internal/clientupdate/update.go before building each new portable version. From the repository root, with the signing seed path provided in the local environment, run the following for the final ZIP. Publish the exact ZIP first and its manifest last.

```sh
go run ./bridge/cmd/sign-client sign "$POCKET32_SIGNING_SEED" out/Pocket32-Windows-x64.zip > out/Pocket32-Windows.json
go run ./bridge/cmd/sign-client verify out/Pocket32-Windows.json out/Pocket32-Windows-x64.zip
```

Test on a disposable Windows copy first. Confirm rejection of a modified archive and an older build, then verify restart, retained profiles, startup, language pack, previous binaries and offline operation.
