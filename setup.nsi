Unicode true
!include MUI2.nsh
!include LogicLib.nsh
!include x64.nsh
!define VERSION "2.1.0"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Tandem"

Name "Tandem"
OutFile "${OUT}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\Tandem"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"
SetCompressor /SOLID lzma
ManifestDPIAware true
BrandingText "Tandem ${VERSION}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "Tandem"
VIAddVersionKey "FileDescription" "Tandem Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" ""

!define MUI_ICON "setup.ico"
!define MUI_UNICON "setup.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "setup-side.bmp"
!define MUI_WELCOMEPAGE_TITLE "Install Tandem"
!define MUI_WELCOMEPAGE_TEXT "Your Steam and Epic games, and anything else you add, on one home screen.$\r$\n$\r$\nTandem installs just for you, so Windows won't ask for administrator permission. If you already use Tandem, your pins, settings and added games are kept.$\r$\n$\r$\nIf Tandem is open, Setup will close it."
!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "Tandem is installed"
!define MUI_FINISHPAGE_TEXT "Find it in the Start menu. To remove it later, open Windows Settings, then Apps, Installed apps."
!define MUI_FINISHPAGE_RUN "$INSTDIR\Tandem.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Tandem now"
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

!macro CLOSE un
Function ${un}CloseTandem
  StrCpy $1 0
  loop:
    FindWindow $0 "webview" "Tandem"
    ${If} $0 = 0
      Sleep 400
      Return
    ${EndIf}
    ${If} $1 = 0
      SendMessage $0 ${WM_CLOSE} 0 0 /TIMEOUT=2000
    ${EndIf}
    IntOp $1 $1 + 1
    Sleep 250
    ${If} $1 > 40
      MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Tandem is still open. Close it, then choose Retry." /SD IDCANCEL IDRETRY again
      Abort
      again:
      StrCpy $1 0
    ${EndIf}
    Goto loop
FunctionEnd
!macroend
!insertmacro CLOSE ""
!insertmacro CLOSE "un."

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "Tandem needs 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
FunctionEnd

Section "Tandem" Main
  SectionIn RO
  Call CloseTandem
  SetOutPath "$INSTDIR"
  ClearErrors
  File "Tandem.exe"
  ${If} ${Errors}
    MessageBox MB_OK|MB_ICONSTOP "Setup couldn't copy Tandem to that folder. Run Setup again and choose another one." /SD IDOK
    Abort
  ${EndIf}
  WriteUninstaller "$INSTDIR\Uninstall Tandem.exe"
  CreateShortcut "$SMPROGRAMS\Tandem.lnk" "$INSTDIR\Tandem.exe"
  WriteRegStr HKCU "${KEY}" "DisplayName" "Tandem"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\Tandem.exe"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall Tandem.exe"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall Tandem.exe" /S'
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  SectionGetSize ${Main} $0
  WriteRegDWORD HKCU "${KEY}" "EstimatedSize" $0
SectionEnd

Section "Desktop shortcut" Desk
  CreateShortcut "$DESKTOP\Tandem.lnk" "$INSTDIR\Tandem.exe"
SectionEnd

Section /o "Open when Windows starts" Boot
  CreateShortcut "$SMSTARTUP\Tandem.lnk" "$INSTDIR\Tandem.exe"
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${Main} "The launcher and its Start menu shortcut."
  !insertmacro MUI_DESCRIPTION_TEXT ${Desk} "Adds a Tandem shortcut to your desktop."
  !insertmacro MUI_DESCRIPTION_TEXT ${Boot} "Opens Tandem each time you sign in, like a console."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Section "Uninstall"
  Call un.CloseTandem
  Delete "$INSTDIR\Tandem.exe"
  Delete "$INSTDIR\Tandem.exe.old"
  Delete "$INSTDIR\Tandem.exe.new"
  Delete "$INSTDIR\Uninstall Tandem.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Tandem.lnk"
  Delete "$DESKTOP\Tandem.lnk"
  Delete "$SMSTARTUP\Tandem.lnk"
  DeleteRegKey HKCU "${KEY}"
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your Tandem pins, settings, added games and play times?$\r$\n$\r$\nYour games themselves are not affected." /SD IDNO IDNO keep
  RMDir /r "$LOCALAPPDATA\Tandem"
  keep:
SectionEnd
