# Getting started

## Language packs

Update to a build with language pack support first. Older builds ignore the files. Compare each download with the release SHA256SUMS.txt before extracting it. Use only a trusted release because translations include security prompts.

| Download | Extract | Destination | Activate |
| --- | --- | --- | --- |
| Pocket32-English-PC.zip | Pocket32.en.json | Same directory as Pocket32.exe and Pocket32-Bridge-win64.exe | Quit Bridge from the tray, relaunch Pocket32.exe and reopen Studio |
| Pocket32-English-Reader.zip | P32EN.TXT | Top level of the reader's microSD card | Safely eject, insert while powered off and restart the reader |

Keep the exact filenames. Do not copy the ZIP itself. The reader reads the file at boot and skips the card in safe mode. To restore Russian, remove the corresponding language file and restart that side. No firmware change is needed for subsequent language switches.

Menus, date labels and new presets use the installed language. Existing profile labels, custom titles, application names and track metadata stay as saved. To get English tiles without losing a layout, create a **new profile** from the English gallery. Messages originating on the PC follow the PC language.

## Windows x64

1. Extract Pocket32-Windows-x64.zip to a writable folder. Keep all files together. Quit any old Bridge from the notification area. Add the PC language file if desired.
2. On a paired PC, run **Pocket32.exe**. It starts Bridge and opens Studio in the default browser. Closing the tab leaves Bridge running. Publish edits before launching a new editor session.
3. To try the simulator in isolation, quit Bridge first. Run the following in PowerShell from the extracted directory. Use the printed codes for Studio and Simulator on the local URLs shown in the [README](../../README.en.md).

```powershell
.\Pocket32-Bridge-win64.exe --mock --profile .\demo-profile.json
```

## Pair an already provisioned X4 Pro

These steps assume a working Pocket32 Wi-Fi trial. **Do not flash the trial BIN as a full device image.** Keep factory software, partition data and backups intact. No public recovery procedure has been verified for every hardware revision. See the [trial notes in Russian](../../firmware/FIRST_RUN.md).

For a new Windows PC open **Devices → Set up connection**. Insert the microSD into a removable card reader. Verify the home network address and drive letter before confirming. The wizard creates pocket32-setup.json without replacing an existing file. It keeps existing app permissions. Save your work, quit Bridge from the tray, reopen Pocket32.exe and continue with the reader instructions below.

### Optional manual setup

Skip these commands if you used the wizard. On a new PC only, stop Bridge. The first command writes setup data to the selected card. Confirm the drive first. Replace the sample address and drive with your PC's private IPv4 address and the microSD root. Enabling LAN again replaces its saved action allowlist.

```powershell
.\Pocket32-Bridge-win64.exe device-setup --host 192.168.1.20 --card 'E:\'
.\Pocket32-Bridge-win64.exe device-lan enable --listen 192.168.1.20:47323
.\Pocket32.exe
```

Keep the PC and reader on a trusted LAN. Allow the device port only on the private network. Keep the editor on loopback. Never forward its port to the internet.

1. Eject the card safely. On the reader choose **Connections → Set up from microSD** in a free slot and verify the host.
2. Enter UTC time, Wi-Fi name and password. In Studio open **Devices → New code**. Enter the 12-character LAN code on the reader. Studio and Simulator codes serve different roles.
3. Check **Dashboards** for readings. Use **Encrypt settings** to retain connection settings and keep the vault password private.

## Build a page

Open **Get started → Choose template** and search for a layout. Create a new profile. Use the thumbnails on the left to change pages. Under **Unassigned tiles**, choose a tile such as Steam, and pick a Windows application or a local EXE or LNK. Review its path, arguments and publisher before granting permission. Select **Send to reader** to send the layout. Preset icons do not grant launch permission.

Reader media controls are on by default for saved Windows LAN connections. Turn them off under **Settings → Media → Control media from the reader**. Older versions omitted disabled settings, so check this switch after upgrading if you had turned it off. The permission applies immediately. Publish any new buttons. Desktop preview has separate permissions. As a command-line alternative, quit Bridge, run the following, then start Pocket32.exe. Use media-off to revoke access. Enabling media can share track information and artwork with the paired reader.

```powershell
.\Pocket32-Bridge-win64.exe device-lan media-on
```

## Sensors and updates

In **Startup and monitoring**, enable sensor readings and enter the port configured in LibreHardwareMonitor Remote Web Server. **Check sensors** checks for a supported reading without saving. Click Save to apply the settings.

For the portable Windows release, open **Startup and monitoring → Pocket32 updates**. Choose a local release directory or its HTTPS address and select **Check and enable**. It must contain Pocket32-Windows.json and Pocket32-Windows-x64.zip. There is no public feed yet. The feature is off by default. When enabled, Pocket32.exe checks at launch and stages a newer signed release for the next start. Close desktop windows and quit via the tray before relaunching. Previous executables are retained in a .p32-previous-* folder. Keep your original ZIP for recovery. Language packs and reader firmware are independent.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Russian menus | Confirm the loaded build, filename, folder and restart. Windows may hide a second extension. Older profiles retain their original labels. |
| Incorrect time | Open **Devices → Set the reader clock** for the current digits. You can also set **About → UTC clock** using the output of `[DateTime]::UtcNow.ToString("yyyyMMddHHmm")`. Check the Windows time zone. The dashboard applies the PC offset to UTC. |
| Action missing | Assign a local app to the tile, review permissions and publish the active profile. Check LAN permissions and the action catalog on that PC. |
| Missing temperatures | Check sensor availability and LibreHardwareMonitor's Remote Web Server and port. Keep the sensor endpoint private. |
| Nothing playing | Check LAN media access and whether the player publishes a Windows session. Metadata and seeking depend on the source. |
| Reader offline | Check the PC address, private firewall rule, Wi-Fi and pairing. A cached page can remain visible offline. |

## Sleep picture

In **Settings → Sleep picture**, choose a JPEG or PNG. Drag the photo to frame it and scroll over the preview to zoom. Rotate and flip under **Crop**. Use **Light & detail** to recover shadows or reduce noise. In **Curve**, lift a point on the left to brighten dark areas, or lower a point on the right to darken highlights. The PC processes the original locally. Only the resulting 480 × 800 monochrome frame is sent when you choose **Send sleep image**.
