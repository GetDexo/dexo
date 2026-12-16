!include "MUI2.nsh"

!ifndef DEXO_VERSION
  !error "Pass /DDEXO_VERSION=vX.Y.Z"
!endif
!ifndef DEXO_PAYLOAD
  !error "Pass /DDEXO_PAYLOAD=absolute extracted release directory"
!endif
!ifndef DEXO_OUTPUT
  !error "Pass /DDEXO_OUTPUT=absolute installer output path"
!endif

Unicode true
Name "Dexo"
OutFile "${DEXO_OUTPUT}"
InstallDir "$LOCALAPPDATA\Dexo"
RequestExecutionLevel user
SetCompressor /SOLID lzma
ShowInstDetails show
ShowUninstDetails show
Icon "..\..\assets\Dexo.ico"
UninstallIcon "..\..\assets\Dexo.ico"

!define ARP_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Dexo"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_LICENSE "..\..\LICENSE"
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

Section "Install"
  SetShellVarContext current
  ; Never replace an unrelated uninstaller in the per-user Dexo folder.
  IfFileExists "$INSTDIR\Uninstall.exe" 0 package
  ReadRegStr $0 HKCU "${ARP_KEY}" "UninstallString"
  StrCmp $0 '"$INSTDIR\Uninstall.exe"' package
  MessageBox MB_ICONSTOP "Dexo found an uninstaller it does not own at $INSTDIR\Uninstall.exe."
  SetErrorLevel 1
  Abort

package:
  InitPluginsDir
  SetOutPath "$PLUGINSDIR\payload"
  File /r "${DEXO_PAYLOAD}\*"
  DetailPrint "Installing Dexo for the current user"
  ExecWait '"$PLUGINSDIR\payload\dexo-install.exe" install -from "$PLUGINSDIR\payload" -to "$INSTDIR\app" -desktop -firefox' $0
  IfErrors install_failed
  IntCmp $0 0 installed
install_failed:
  MessageBox MB_ICONSTOP "Dexo could not install. Close any running Dexo service and inspect the install log."
  SetErrorLevel 1
  Abort

installed:
  SetOutPath "$INSTDIR"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  WriteRegStr HKCU "${ARP_KEY}" "DisplayName" "Dexo"
  WriteRegStr HKCU "${ARP_KEY}" "DisplayVersion" "${DEXO_VERSION}"
  WriteRegStr HKCU "${ARP_KEY}" "Publisher" "GetDexo"
  WriteRegStr HKCU "${ARP_KEY}" "InstallLocation" "$INSTDIR\app"
  WriteRegStr HKCU "${ARP_KEY}" "DisplayIcon" "$INSTDIR\app\assets\Dexo.ico"
  WriteRegStr HKCU "${ARP_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${ARP_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${ARP_KEY}" "NoRepair" 1
SectionEnd

Section "Uninstall"
  SetShellVarContext current
  ReadRegStr $0 HKCU "${ARP_KEY}" "UninstallString"
  StrCmp $0 '"$INSTDIR\Uninstall.exe"' owned
  MessageBox MB_ICONSTOP "Dexo cannot verify ownership of this per-user installation."
  SetErrorLevel 1
  Abort

owned:
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  CopyFiles /SILENT "$INSTDIR\app\dexo-install.exe" "$PLUGINSDIR\dexo-install.exe"
  IfErrors 0 helper
  MessageBox MB_ICONSTOP "Dexo's installation helper is missing. The application was left intact."
  SetErrorLevel 1
  Abort

helper:
  DetailPrint "Removing Dexo from the current user"
  ExecWait '"$PLUGINSDIR\dexo-install.exe" uninstall -to "$INSTDIR\app" -chrome -edge -firefox' $0
  IfErrors remove_failed
  IntCmp $0 0 removed
remove_failed:
  MessageBox MB_ICONSTOP "Dexo could not uninstall. Close any running Dexo service and inspect the uninstall log."
  SetErrorLevel 1
  Abort

removed:
  DeleteRegKey HKCU "${ARP_KEY}"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
SectionEnd
