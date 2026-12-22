; 仕様: docs/spec/windows-distribution.md#実現内容what
; SourceDir, AppVersion and NumericVersion are supplied by cmd/package.
[Setup]
AppId=io.github.yuki-untitled.omnishot
AppName=OmniShot
AppVersion={#AppVersion}
VersionInfoVersion={#NumericVersion}
AppPublisher=yuki-untitled
AppPublisherURL=https://github.com/yuki-untitled/omnishot
DefaultDirName={localappdata}\Programs\OmniShot
PrivilegesRequired=lowest
ArchitecturesAllowed=x64os
ArchitecturesInstallIn64BitMode=x64os
DisableProgramGroupPage=yes
SetupIconFile=OmniShot.ico
UninstallDisplayIcon={app}\OmniShot.exe
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
RestartApplications=no
InfoBeforeFile=README.txt

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "japanese"; MessagesFile: "compiler:Languages\Japanese.isl"

[Files]
Source: "{#SourceDir}\OmniShot.exe"; DestDir: "{app}"; Flags: ignoreversion
#ifdef BundleADB
Source: "{#SourceDir}\tool-dependencies.json"; DestDir: "{app}"; Flags: ignoreversion
#endif
Source: "{#SourceDir}\go-ios-LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion

#ifndef BundleADB
[InstallDelete]
Type: files; Name: "{app}\tool-dependencies.json"
#endif

[Icons]
Name: "{userprograms}\OmniShot"; Filename: "{app}\OmniShot.exe"; WorkingDir: "{app}"
