; Inno Setup script for the FullControl agent. Build (on Windows):
;   iscc /DAppVersion=1.0 agent\installer\fullcontrol.iss
; Expects the program at dist\fullcontrol-agent.exe (see .github/workflows/release.yml). Output: dist\FullControl-agent-Setup-<version>.exe
#ifndef AppVersion
  #define AppVersion "0.0"
#endif

[Setup]
AppId={{B7E3C1A0-5D2F-4E8A-9C61-3F0A2D7B94E5}
AppName=FullControl agent
AppVersion={#AppVersion}
AppVerName=FullControl agent {#AppVersion}
AppPublisher=quietloop
AppPublisherURL=https://github.com/BallbeIan/FullControl
AppSupportURL=https://github.com/BallbeIan/FullControl/issues
AppUpdatesURL=https://github.com/BallbeIan/FullControl/releases
AppCopyright=Copyright (c) 2026 quietloop
VersionInfoVersion={#AppVersion}
DefaultDirName={autopf}\FullControl
DefaultGroupName=FullControl
DisableProgramGroupPage=yes
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
SetupIconFile=..\winres\icon.ico
UninstallDisplayIcon={app}\fullcontrol-agent.exe
LicenseFile=..\..\LICENSE
OutputDir=..\..\dist
OutputBaseFilename=FullControl-agent-Setup-{#AppVersion}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
; the agent restarts itself, so there is nothing to close or restart
CloseApplications=no
RestartApplications=no

[Files]
Source: "..\..\dist\fullcontrol-agent.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\FullControl"; Filename: "{app}\fullcontrol-agent.exe"; Comment: "Pair a phone, check for updates and manage this PC's FullControl agent"
Name: "{autoprograms}\Uninstall FullControl agent"; Filename: "{uninstallexe}"

[Run]
; Registers and starts the Windows service, the firewall rule and the token/certificate. -quiet: the installer talks to the user, not the agent.
Filename: "{app}\fullcontrol-agent.exe"; Parameters: "install -quiet"; StatusMsg: "Installing the FullControl service..."; Flags: runhidden waituntilterminated
Filename: "{app}\fullcontrol-agent.exe"; Description: "Open FullControl to pair a phone"; Flags: postinstall nowait skipifsilent
; After an update started from the app itself (it passes /launchapp=1), open the app again.
Filename: "{app}\fullcontrol-agent.exe"; Flags: nowait; Check: ReopenApp

[UninstallRun]
; Removes the service, the firewall rule, and the token and certificate.
Filename: "{app}\fullcontrol-agent.exe"; Parameters: "uninstall -purge -quiet"; Flags: runhidden waituntilterminated; RunOnceId: "RemoveFullControlService"

[Code]
function ReopenApp: Boolean;
begin
  Result := ExpandConstant('{param:launchapp|0}') = '1';
end;

// Updating over an installed copy: the running service holds the program file, so stop it (and its helper) first.
// `install -quiet` starts it again afterwards and keeps the existing pairing.
procedure CurStepChanged(CurStep: TSetupStep);
var
  ResultCode: Integer;
begin
  if CurStep = ssInstall then
  begin
    Exec(ExpandConstant('{sys}\sc.exe'), 'stop FullControlAgent', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
    Sleep(2000);
    Exec(ExpandConstant('{sys}\taskkill.exe'), '/f /im fullcontrol-agent.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  end;
end;
