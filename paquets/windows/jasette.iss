; Jasette — the Windows installer (Inno Setup 6), compiled by
; paquets/empaqueter-windows.sh with ISCC.exe under wine:
;   ISCC /DVersion=1.0.1 /DNumero=286 /DArbre=<archive folder> /DSortie=<folder> jasette.iss
;
; Installs into the user's account, without administrator rights
; (%LOCALAPPDATA%\Programs\Jasette): Jasette can then update
; itself (src/maj_windows.rs replaces its files in this folder).
; The data (%LOCALAPPDATA%\jasette) stays on uninstall.

#ifndef Version
  #define Version "0.0.0"
#endif
#ifndef Numero
  #define Numero "0"
#endif

[Setup]
AppId={{6E3B1C52-8F0A-4D4B-9C61-2A7F5E0D9B13}
AppName=Jasette
AppVersion={#Version}
AppVerName=Jasette {#Version} alpha
VersionInfoVersion={#Version}.{#Numero}
AppPublisher=Jonathan Guernon
AppPublisherURL=https://jonathanguernon.net/jasette/
AppSupportURL=https://jonathanguernon.net/jasette/
AppUpdatesURL=https://jonathanguernon.net/jasette/
AppCopyright=Jonathan Guernon — AGPL-3.0-or-later
DefaultDirName={localappdata}\Programs\Jasette
DisableDirPage=auto
DefaultGroupName=Jasette
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
OutputDir={#Sortie}
OutputBaseFilename=jasette-{#Version}-windows-x86_64-setup
SetupIconFile=..\..\assets\windows\jasette.ico
UninstallDisplayIcon={app}\jasette.exe
UninstallDisplayName=Jasette
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
; Jasette and its bridges may be running: the Restart Manager closes them.
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "fr"; MessagesFile: "compiler:Languages\French.isl"
Name: "en"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "bureau"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#Arbre}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
; The AppUserModelID is jasette.exe's (src/windows.rs: AUMID).
Name: "{autoprograms}\Jasette"; Filename: "{app}\jasette.exe"; AppUserModelID: "JonathanGuernon.Jasette"
Name: "{autodesktop}\Jasette"; Filename: "{app}\jasette.exe"; AppUserModelID: "JonathanGuernon.Jasette"; Tasks: bureau

[Run]
Filename: "{app}\jasette.exe"; Description: "{cm:LaunchProgram,Jasette}"; Flags: nowait postinstall skipifsilent

[Registry]
; Removed on uninstall: start with Windows (Settings) and
; the notification registration (both set by Jasette itself).
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueName: "Jasette"; ValueType: none; Flags: uninsdeletevalue dontcreatekey
Root: HKCU; Subkey: "Software\Classes\AppUserModelId\JonathanGuernon.Jasette"; ValueType: none; Flags: uninsdeletekey dontcreatekey

[UninstallDelete]
; The old files set aside by an in-app update.
Type: files; Name: "{app}\*.ancien*"
