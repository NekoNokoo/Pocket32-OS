#define AppVersion "0.2.0"

[Setup]
SetupIconFile=..\..\design-system\brand\pocket32.ico
AppId={{D3E09ED2-1D5F-4E4B-BD2E-E8A18134549B}
AppName=Pocket32
AppVersion={#AppVersion}
AppPublisher=Pocket32
DefaultDirName={localappdata}\Programs\Pocket32
DefaultGroupName=Pocket32
DisableProgramGroupPage=yes
UninstallDisplayIcon={app}\Pocket32-Bridge.exe
AppMutex=Local\Pocket32.Bridge.Installed.37cfca20
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\..\out
OutputBaseFilename=Pocket32-Setup-win64
Compression=lzma2
SolidCompression=yes
WizardStyle=modern

[Tasks]
Name: "autostart"; Description: "Start Pocket Bridge when I sign in"; Flags: unchecked

[Files]
Source: "..\..\out\Pocket32.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\protocol\launcher.md"; DestDir: "{app}\docs\protocol"; Flags: ignoreversion
Source: "..\..\out\Pocket32-Bridge-win64.exe"; DestDir: "{app}"; DestName: "Pocket32-Bridge.exe"; Flags: ignoreversion
Source: "..\..\out\Pocket32-Update-win64.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\out\studio\Pocket32-Studio.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\out\studio\licenses\*.txt"; DestDir: "{app}\docs\licenses"; Flags: ignoreversion
Source: "..\..\README.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\..\HARDWARE.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\..\PROTOCOL.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\..\SECURITY.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\..\THIRD_PARTY_NOTICES.md"; DestDir: "{app}\docs"; Flags: ignoreversion
Source: "..\..\design-system\fonts\OFL-*.txt"; DestDir: "{app}\docs\design-system\fonts"; Flags: ignoreversion
Source: "..\..\firmware\README.md"; DestDir: "{app}\docs\firmware"; Flags: ignoreversion
Source: "..\..\firmware\FIRST_RUN.md"; DestDir: "{app}\docs\firmware"; Flags: ignoreversion
Source: "..\..\firmware\UPDATE.md"; DestDir: "{app}\docs\firmware"; Flags: ignoreversion
Source: "..\..\firmware\provision-wifi.py"; DestDir: "{app}\docs\firmware"; Flags: ignoreversion
Source: "..\..\protocol\device-sd-setup.schema.json"; DestDir: "{app}\docs\protocol"; Flags: ignoreversion
Source: "..\..\relay\README.md"; DestDir: "{app}\docs\relay"; Flags: ignoreversion

[InstallDelete]
Type: files; Name: "{group}\Start Pocket32.lnk"
Type: files; Name: "{group}\Pocket Studio.lnk"
Type: files; Name: "{group}\Pocket Studio.url"
Type: files; Name: "{userstartup}\Pocket32 Bridge.lnk"

[Icons]
Name: "{group}\Pocket32"; Filename: "{app}\Pocket32.exe"; WorkingDir: "{app}"; IconFilename: "{app}\Pocket32-Studio.exe"
Name: "{group}\Pocket Simulator"; Filename: "http://127.0.0.1:47322/simulator"
Name: "{userstartup}\Pocket32 Bridge"; Filename: "{app}\Pocket32.exe"; Parameters: "--tray"; WorkingDir: "{app}"; Tasks: autostart; Flags: runminimized

[Run]
Filename: "{app}\Pocket32.exe"; Description: "Open Pocket32 in the browser"; Flags: postinstall nowait skipifsilent unchecked
