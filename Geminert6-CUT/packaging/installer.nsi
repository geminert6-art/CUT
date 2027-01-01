; CUT development installer: per-user, first installation only.
Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
Name "Geminert6 CUT (UNSIGNED EXPERIMENTAL)"
!else
Name "Geminert6 CUT (Development)"
!endif
OutFile "${RESULT}"
RequestExecutionLevel user
SetCompressor /SOLID lzma
InstallDir "$LOCALAPPDATA\Programs\Geminert6\CUT-dev"
ShowInstDetails show
ShowUninstDetails show
BrandingText "Geminert6 | CUT · local-first video editing"
VIProductVersion "0.1.0.0"
VIAddVersionKey /LANG=1033 "ProductName" "Geminert6 CUT"
VIAddVersionKey /LANG=1033 "ProductVersion" "0.1.0 development"
VIAddVersionKey /LANG=1033 "FileVersion" "0.1.0.0"
VIAddVersionKey /LANG=1033 "LegalCopyright" "Geminert6 contributors; Apache License 2.0"
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
VIAddVersionKey /LANG=1033 "FileDescription" "CUT build-only per-user installer (UNSIGNED EXPERIMENTAL)"
!else
VIAddVersionKey /LANG=1033 "FileDescription" "CUT development per-user installer (unsigned)"
!endif
!define MUI_ABORTWARNING
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
!define MUI_WELCOMEPAGE_TITLE "Install CUT (UNSIGNED EXPERIMENTAL)"
!define MUI_WELCOMEPAGE_TEXT "Build-only qualification candidate, not a certified release.$\r$\n$\r$\nThe ordinary CUT entry remains unchanged; Trim, Effects and Linked Edit Room are separate experimental shortcuts. The experimental rooms require a clean standard non-administrator Windows x64 account and matching verified local media tools. No codecs included. Actual standard-user installation, UI and signing acceptance remain unverified."
!else
!define MUI_WELCOMEPAGE_TITLE "Install CUT (Development)"
!define MUI_WELCOMEPAGE_TEXT "A local-first editing workspace from Geminert6.$\r$\n$\r$\nThis development build installs only for your Windows account. It requires separately installed FFmpeg and ffprobe; no codec binaries are included. Projects remain separate from the app. This unsigned build has not been certified on physical Windows hardware."
!endif
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"
Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "This development installer requires 64-bit Windows."
    Abort
  ${EndIf}
  SetRegView 64
FunctionEnd
Section "CUT" SEC_MAIN
  SetShellVarContext current
  StrCpy $INSTDIR "$LOCALAPPDATA\Programs\Geminert6\CUT-dev"
  ; A fresh install only: no overwrite of a prior or unknown directory.
  IfFileExists "$INSTDIR\." refuse_install install_new
  refuse_install:
    MessageBox MB_ICONSTOP "CUT development is already installed, or its target folder exists. Uninstall the existing development copy first. Your separately stored projects are not removed by the uninstaller." /SD IDOK
    SetErrorLevel 5
    Abort
  install_new:
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
  ; Refuse existing owned shortcuts or uninstall registration as well as
  ; an existing target directory. Neither ordinary nor old Trim mode changes.
  IfFileExists "$SMPROGRAMS\Geminert6 CUT Dev.lnk" refuse_existing
  IfFileExists "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk" refuse_existing
  IfFileExists "$SMPROGRAMS\Geminert6 CUT Effects Room (experimental).lnk" refuse_existing
  IfFileExists "$SMPROGRAMS\Geminert6 CUT Linked Edit Room (experimental).lnk" refuse_existing
  ClearErrors
  EnumRegValue $0 HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" 0
  IfErrors fresh_registration refuse_existing
  refuse_existing:
    MessageBox MB_ICONSTOP "An existing CUT shortcut or uninstall registration was found. Use a clean standard-user account for experimental qualification. Nothing was replaced." /SD IDOK
    SetErrorLevel 5
    Abort
  fresh_registration:
!endif
  SetOutPath "$INSTDIR"
  !include "${INSTALL_LIST}"
  SetOutPath "$INSTDIR"
  FileOpen $0 "$INSTDIR\.cut-dev-install" w
  FileWrite $0 "Geminert6 CUT development installer v1"
  FileClose $0
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Dev.lnk" "$INSTDIR\CUT.exe"
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk" "$INSTDIR\CUT.exe" "--windows-trim-pilot"
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Effects Room (experimental).lnk" "$INSTDIR\CUT.exe" "--windows-effects-pilot"
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Linked Edit Room (experimental).lnk" "$INSTDIR\CUT.exe" "--windows-linked-pilot"
!else
!ifdef CUT_ENABLE_WINDOWS_TRIM_PILOT
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk" "$INSTDIR\CUT.exe" "--windows-trim-pilot"
!endif
!endif
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "DisplayName" "Geminert6 CUT (UNSIGNED EXPERIMENTAL)"
!else
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "DisplayName" "Geminert6 CUT (Development)"
!endif
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "Publisher" "Geminert6"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "DisplayVersion" "0.1.0 dev"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "DisplayIcon" "$INSTDIR\CUT.exe"
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "NoModify" 1
  WriteRegDWORD HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "NoRepair" 1
SectionEnd
Section "Uninstall"
  SetRegView 64
  SetShellVarContext current
  StrCmp $INSTDIR "$LOCALAPPDATA\Programs\Geminert6\CUT-dev" 0 refuse_uninstall
  ClearErrors
  FileOpen $0 "$INSTDIR\.cut-dev-install" r
  IfErrors refuse_uninstall
  FileRead $0 $1
  FileClose $0
  StrCmp $1 "Geminert6 CUT development installer v1" 0 refuse_uninstall
  ; close app first. Remove explicit installed files only, never project data.
  ClearErrors
  Delete "$INSTDIR\CUT.exe"
  IfErrors refuse_running
  Delete "$INSTDIR\cutdesk.exe"
  IfErrors refuse_running
  !include "${REMOVE_LIST}"
  Delete "$INSTDIR\.cut-dev-install"
  Delete "$INSTDIR\Uninstall.exe"
  Delete "$SMPROGRAMS\Geminert6 CUT Dev.lnk"
!ifdef CUT_ENABLE_WINDOWS_EXPERIMENTAL_ROOMS
  Delete "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk"
  Delete "$SMPROGRAMS\Geminert6 CUT Effects Room (experimental).lnk"
  Delete "$SMPROGRAMS\Geminert6 CUT Linked Edit Room (experimental).lnk"
!else
!ifdef CUT_ENABLE_WINDOWS_TRIM_PILOT
  Delete "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk"
!endif
!endif
  RMDir "$INSTDIR"
  DeleteRegKey HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev"
  Goto un_done
  refuse_running:
    MessageBox MB_ICONSTOP "Quit CUT before uninstalling. Your projects remain untouched." /SD IDOK
    SetErrorLevel 5
    Abort
  refuse_uninstall:
    MessageBox MB_ICONSTOP "The folder is not a recognized CUT development installation. No project files were removed." /SD IDOK
    SetErrorLevel 5
    Abort
  un_done:
SectionEnd
