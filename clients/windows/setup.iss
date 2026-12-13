[Setup]
AppName=CloudVPN
AppVersion={#DesktopVersion}
SetupIconFile=..\desktop\release\CloudVPN.ico
DefaultDirName={autopf}\CloudVPN
DisableDirPage=yes
UsePreviousAppDir=no
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir=..\desktop\release
OutputBaseFilename=CloudVPN-Setup-x64
Compression=lzma2
SolidCompression=yes
UninstallDisplayIcon={app}\CloudVPN.exe

[Files]
Source: "..\desktop\release\CloudVPN-win32-x64\*"; DestDir: "{app}"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{commonprograms}\CloudVPN"; Filename: "{app}\CloudVPN.exe"

[Run]
Filename: "{app}\CloudVPN.exe"; Description: "Lancer CloudVPN"; Flags: postinstall nowait skipifsilent runasoriginaluser

[UninstallRun]
Filename: "{app}\resources\vpn\CloudVPNService.exe"; Parameters: "remove"; Flags: runhidden waituntilterminated; RunOnceId: "CloudVPNRemove"

[UninstallDelete]
Type: files; Name: "{app}\resources\vpn\log.bin"
Type: dirifempty; Name: "{app}\resources\vpn\Configurations"

[Code]
function ServicePath: String;
begin
  Result := ExpandConstant('{app}\resources\vpn\CloudVPNService.exe');
end;

function ServiceCommand(Mode: String): Boolean;
var
  Code: Integer;
begin
  Result := Exec(ServicePath, Mode, '', SW_HIDE, ewWaitUntilTerminated, Code) and (Code = 0);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  if CompareText(ExpandConstant('{app}'), ExpandConstant('{autopf}\CloudVPN')) <> 0 then
    Result := 'CloudVPN requires Program Files.'
  else if FileExists(ServicePath) and not ServiceCommand('remove') then
    Result := 'Cannot stop the previous CloudVPN services.';
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    if not ServiceCommand('install') then
      RaiseException('Cannot install the CloudVPN services.');
end;
