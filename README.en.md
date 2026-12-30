<img src="studio/public/assets/pocket32.svg" width="72" alt="">

# Pocket32 OS

Turn an XTEINK X4 Pro into a wireless E-Ink dashboard for your Windows PC. Put CPU and GPU readings next to a clock, assign an app to a tile, or use the reader as a music remote. Build the layout in your browser and publish it over your local network.

[Windows and English packs](https://github.com/NekoNokoo/Pocket32-OS/releases) · [Русский](README.ru.md) · [Getting started](docs/en/START.md) · [Gallery](docs/en/GALLERY.md) · [Build and test](docs/en/DEVELOPMENT.md)

<img src="docs/en/images/portrait-1.png" width="240" alt="Home with CPU and GPU gauges, memory and app tiles"> <img src="docs/en/images/portrait-3.png" width="240" alt="Gaming dashboard"> <img src="docs/en/images/portrait-7.png" width="240" alt="Temperature dashboard">

*Frames from the firmware renderer with sample readings. The physical display is 480 × 800.*

## Try it without hardware

With Go 1.25+, Node.js 22.12+ and npm, run these commands from the repository root in a POSIX shell. On Windows, use the portable build described in [Getting started](docs/en/START.md).

```sh
npm ci
npm run build --workspace studio
mkdir -p out/demo
go build -tags embedded_ui -o out/demo/bridge ./bridge/cmd/pocket-bridge
cp languages/en/Pocket32.en.json out/demo/
out/demo/bridge --mock --profile out/demo/profile.json
```

Open [Studio](http://127.0.0.1:47322/studio) with the terminal's STUDIO_CODE and [Simulator](http://127.0.0.1:47322/simulator) with DEVICE_CODE. Each code works once for ten minutes. In Studio open **Dictello gallery**, choose **Full set → Create profile**, then **Publish**. Use the simulator's right button to turn pages. Mock Mode uses sample data.

## What runs where

- **Studio** edits pages, widgets, hardware button mappings, app assignments and sleep images. Eight Dictello layouts and a full set are available in portrait and landscape.
- **Bridge** runs on the PC. It stores profiles, reads telemetry, handles pairing and checks action permissions. Windows provides media sessions and volume control. Optional LibreHardwareMonitor readings depend on available sensors.
- **Reader** displays the active profile and sends action IDs to Bridge over Wi-Fi. E-Ink refresh settings balance responsiveness and ghosting.
- **Simulator** connects as a separate client. You can try layouts without a reader, a cloud account or an API key.

## Hardware status

Experimental Wi-Fi trial for **XTEINK X4 Pro**. Earlier hardware testing included Windows pairing and live CPU/GPU data on the CN Licorice 26120902 unit. The English pack build still needs a physical test. The standard X4 is outside this target. Check the [hardware notes](HARDWARE.md) before considering installation. The simulator is the safest starting point.

## Language downloads

Russian is built in. Download **Pocket32-English-PC.zip** and **Pocket32-English-Reader.zip** separately from the matching release. Either works independently. [Install or remove English](docs/en/START.md#language-packs).

## Project notes

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Pocket Protocol](PROTOCOL.md) · [Third-party notices](THIRD_PARTY_NOTICES.md)

Pocket32 is an independent project. The technical reference and earlier release notes are currently in Russian.

Original Pocket32 code is licensed under the [MIT License](LICENSE). Third-party components and fonts retain their own licenses.
