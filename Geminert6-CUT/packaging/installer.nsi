; CUT development installer: per-user, first installation only.
Unicode true
!include "MUI2.nsh"
!include "x64.nsh"
Name "Geminert6 CUT (Development)"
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
VIAddVersionKey /LANG=1033 "FileDescription" "CUT development per-user installer (unsigned)"
!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "Install CUT (Development)"
!define MUI_WELCOMEPAGE_TEXT "A local-first editing workspace from Geminert6.$\r$\n$\r$\nThis development build installs only for your Windows account. It requires separately installed FFmpeg and ffprobe; no codec binaries are included. Projects remain separate from the app. This unsigned build has not been certified on physical Windows hardware."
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
  SetOutPath "$INSTDIR"
  !include "${INSTALL_LIST}"
  SetOutPath "$INSTDIR"
  FileOpen $0 "$INSTDIR\.cut-dev-install" w
  FileWrite $0 "Geminert6 CUT development installer v1"
  FileClose $0
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Dev.lnk" "$INSTDIR\CUT.exe"
!ifdef CUT_ENABLE_WINDOWS_TRIM_PILOT
  CreateShortCut "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk" "$INSTDIR\CUT.exe" "--windows-trim-pilot"
!endif
  WriteRegStr HKCU "Software\Microsoft\Windows\CurrentVersion\Uninstall\Geminert6CUTDev" "DisplayName" "Geminert6 CUT (Development)"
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
!ifdef CUT_ENABLE_WINDOWS_TRIM_PILOT
  Delete "$SMPROGRAMS\Geminert6 CUT Trim Pilot (experimental).lnk"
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
