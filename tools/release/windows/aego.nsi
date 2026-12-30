; Build the per-user installer with makensis -DVERSION=<version> -DSRC=<staging dir> -DOUT=<setup.exe> aego.nsi.
Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel user

!include "MUI2.nsh"
!include "FileFunc.nsh"
!include "LogicLib.nsh"
!include "Sections.nsh"
Var Updating

Name "Aego ${VERSION}"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\Aego"
InstallDirRegKey HKCU "Software\Aego" "InstallDir"
BrandingText "Aego ${VERSION}"

!define UNINST "Software\Microsoft\Windows\CurrentVersion\Uninstall\Aego"
!define CLASSES "Software\Classes"
!define MUI_ABORTWARNING
!ifdef ICON
  !define MUI_ICON "${ICON}"
  !define MUI_UNICON "${ICON}"
!endif
!define MUI_FINISHPAGE_RUN "$INSTDIR\aego-editor.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Open Aego"

!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

!macro Assoc EXT PROGID DESC
  WriteRegStr HKCU "${CLASSES}\${EXT}" "" "${PROGID}"
  WriteRegStr HKCU "${CLASSES}\${PROGID}" "" "${DESC}"
  WriteRegStr HKCU "${CLASSES}\${PROGID}\DefaultIcon" "" '"$INSTDIR\aego-editor.exe",0'
  WriteRegStr HKCU "${CLASSES}\${PROGID}\shell\open\command" "" '"$INSTDIR\aego-editor.exe" "%1"'
!macroend

!macro Unassoc EXT PROGID
  ReadRegStr $0 HKCU "${CLASSES}\${EXT}" ""
  StrCmp $0 "${PROGID}" 0 +2
  DeleteRegKey HKCU "${CLASSES}\${EXT}"
  DeleteRegKey HKCU "${CLASSES}\${PROGID}"
!macroend

!macro LockSetup
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "Local\AegoSetup") p.r1 ?e'
  Pop $2
  ${If} $1 = 0
  ${OrIf} $2 = 183
    SetErrorLevel 2
    Abort "Another copy of Aego setup is running."
  ${EndIf}
!macroend

!macro WaitForEditor
  StrCpy $2 50
  wait_files:
    !insertmacro CheckFile "aego-editor.exe"
    !insertmacro CheckFile "aego.exe"
    Goto files_ready
  file_busy:
    Sleep 200
    IntOp $2 $2 - 1
    IntCmp $2 0 0 wait_files wait_files
    MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Close Aego to continue." /SD IDCANCEL IDRETRY wait_again
    SetErrorLevel 2
    Abort
  wait_again:
    StrCpy $2 50
    Goto wait_files
  files_ready:
!macroend

!macro CheckFile FILE
  ${If} ${FileExists} "$INSTDIR\${FILE}"
    System::Call 'kernel32::CreateFileW(w "$INSTDIR\${FILE}", i 0x40000000, i 0, p 0, i 3, i 0, p 0) p.r1'
    StrCmp $1 -1 file_busy
    System::Call 'kernel32::CloseHandle(p r1)'
  ${EndIf}
!macroend

; Only the named package files participate in the transaction. Never move user projects.
!macro PackageFiles ACTION
  !insertmacro ${ACTION} "aego.exe"
  !insertmacro ${ACTION} "aego-editor.exe"
  !insertmacro ${ACTION} "VERSION"
  !insertmacro ${ACTION} "README.txt"
  !insertmacro ${ACTION} "aego-path.ps1"
  !insertmacro ${ACTION} "uninstall.exe"
  !insertmacro ${ACTION} "setup.exe"
!macroend

!macro DiscardFile NAME
  Delete "$INSTDIR\.aego-next\${NAME}"
  Delete "$INSTDIR\.aego-previous\${NAME}"
  Delete "$INSTDIR\.aego-previous\${NAME}.absent"
!macroend

!macro BackupFile NAME
  ${If} ${FileExists} "$INSTDIR\${NAME}"
    ClearErrors
    CopyFiles /SILENT /FILESONLY "$INSTDIR\${NAME}" "$INSTDIR\.aego-previous"
    IfErrors stage_failed
  ${Else}
    ClearErrors
    FileOpen $3 "$INSTDIR\.aego-previous\${NAME}.absent" w
    IfErrors stage_failed
    FileClose $3
  ${EndIf}
!macroend

!macro RestoreFile NAME
  ClearErrors
  ${If} ${FileExists} "$INSTDIR\.aego-previous\${NAME}.absent"
    ${If} ${FileExists} "$INSTDIR\${NAME}"
      Delete "$INSTDIR\${NAME}"
      IfErrors recovery_failed
    ${EndIf}
  ${Else}
    IfFileExists "$INSTDIR\.aego-previous\${NAME}" 0 recovery_failed
    CopyFiles /SILENT /FILESONLY "$INSTDIR\.aego-previous\${NAME}" "$INSTDIR"
    IfErrors recovery_failed
  ${EndIf}
!macroend

!macro PublishFile NAME
  ; MoveFileExW with REPLACE_EXISTING and WRITE_THROUGH.
  System::Call 'kernel32::MoveFileExW(w "$INSTDIR\.aego-next\${NAME}", w "$INSTDIR\${NAME}", i 9) i.r1'
  StrCmp $1 0 publish_failed
  !ifdef AEGO_INSTALLER_TEST_INTERRUPT
    !if "${NAME}" == "aego.exe"
      SetErrorLevel 16
      Quit
    !endif
  !endif
!macroend

Function DiscardStaging
  !insertmacro PackageFiles DiscardFile
  RMDir "$INSTDIR\.aego-next"
  RMDir "$INSTDIR\.aego-previous"
  Delete "$INSTDIR\.aego-staging"
FunctionEnd

Function RecoverStaging
  IfFileExists "$INSTDIR\.aego-staging" 0 check_empty
  ClearErrors
  FileOpen $3 "$INSTDIR\.aego-staging" r
  IfErrors staging_conflict
  FileRead $3 $4
  FileClose $3
  StrCmp $4 "AegoSetup1" 0 staging_conflict
  IfFileExists "$INSTDIR\.aego-pending" 0 discard
  !insertmacro PackageFiles RestoreFile
  ClearErrors
  Delete "$INSTDIR\.aego-pending"
  IfErrors recovery_failed
  discard:
  Call DiscardStaging
  check_empty:
  IfFileExists "$INSTDIR\.aego-pending" staging_conflict
  IfFileExists "$INSTDIR\.aego-staging" staging_conflict
  IfFileExists "$INSTDIR\.aego-next" staging_conflict
  IfFileExists "$INSTDIR\.aego-previous" staging_conflict
  Return
  staging_conflict:
  SetErrorLevel 5
  Abort "A setup work folder is already in use. Check the installation directory."
  recovery_failed:
  SetErrorLevel 4
  Abort "Close Aego and rerun setup to restore the previous version."
FunctionEnd

Section "Aego" SecMain
  SectionIn RO
  !insertmacro LockSetup
  ClearErrors
  SetOutPath "$INSTDIR"
  IfErrors install_failed
  !insertmacro WaitForEditor
  Call RecoverStaging
  ClearErrors
  FileOpen $3 "$INSTDIR\.aego-staging" w
  IfErrors install_failed
  FileWrite $3 "AegoSetup1"
  FileClose $3
  IfErrors stage_failed
  CreateDirectory "$INSTDIR\.aego-previous"
  SetOutPath "$INSTDIR\.aego-next"
  IfErrors stage_failed
  File "${SRC}\aego.exe"
  File "${SRC}\aego-editor.exe"
  File "${SRC}\VERSION"
  File "${SRC}\README.txt"
  File /oname=aego-path.ps1 "${__FILEDIR__}\path.ps1"
  WriteUninstaller "$INSTDIR\.aego-next\uninstall.exe"
  IfErrors stage_failed
  SetOutPath "$INSTDIR"
  CopyFiles /SILENT /FILESONLY "$EXEPATH" "$INSTDIR\.aego-next\setup.exe"
  IfErrors stage_failed
  !insertmacro PackageFiles BackupFile
  ClearErrors
  FileOpen $3 "$INSTDIR\.aego-pending" w
  IfErrors stage_failed
  FileClose $3
  !insertmacro PackageFiles PublishFile
  ClearErrors
  Delete "$INSTDIR\.aego-pending"
  IfErrors publish_failed
  Call DiscardStaging
  Goto published

  publish_failed:
  Call RecoverStaging
  Goto install_failed
  stage_failed:
  SetOutPath "$INSTDIR"
  Call DiscardStaging
  install_failed:
  SetErrorLevel 3
  Abort "Aego could not be installed. Check available disk space and write permissions."
  published:
  CreateDirectory "$SMPROGRAMS\Aego"
  CreateShortcut "$SMPROGRAMS\Aego\Aego.lnk" "$INSTDIR\aego-editor.exe"
  CreateShortcut "$SMPROGRAMS\Aego\Uninstall Aego.lnk" "$INSTDIR\uninstall.exe"
  CreateShortcut "$DESKTOP\Aego.lnk" "$INSTDIR\aego-editor.exe"

  !insertmacro Assoc ".aego" "Aego.Project" "Aego Project"
  !insertmacro Assoc ".aescene" "Aego.Scene" "Aego Scene"
  !insertmacro Assoc ".aeprefab" "Aego.Prefab" "Aego Prefab"

  WriteRegStr HKCU "Software\Aego" "InstallDir" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "DisplayName" "Aego"
  WriteRegStr HKCU "${UNINST}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST}" "Publisher" "Aego"
  WriteRegStr HKCU "${UNINST}" "DisplayIcon" "$INSTDIR\aego-editor.exe"
  WriteRegStr HKCU "${UNINST}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINST}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST}" "NoRepair" 1
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
SectionEnd

Section /o "Add aego to my PATH" SecPath
  StrCmp $Updating "1" path_installed
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$INSTDIR\aego-path.ps1" -Action Install -Directory "$INSTDIR"'
  Pop $0
  StrCmp $0 "0" path_installed
  DetailPrint "PATH unchanged. Run aego.exe directly from the installation folder."
  path_installed:
SectionEnd

; Opt in to URL handling, preserve existing handlers and require CLI validation and confirmation before use.
Section /o "Handle aego: example links" SecProtocol
  ReadRegStr $0 HKCU "${CLASSES}\aego\shell\open\command" ""
  StrCmp $0 '"$INSTDIR\aego-editor.exe" --example-link "%1"' protocol_write
  StrCmp $0 "" 0 protocol_occupied
  ; A key with unrelated values/children is not ours, even if it has no command.
  ClearErrors
  EnumRegValue $1 HKCU "${CLASSES}\aego" 0
  IfErrors protocol_no_values protocol_occupied
  protocol_no_values:
  ClearErrors
  EnumRegKey $1 HKCU "${CLASSES}\aego" 0
  IfErrors protocol_no_user_keys protocol_occupied
  protocol_no_user_keys:
  ; Do not shadow an existing machine-wide handler either.
  ReadRegStr $1 HKLM "${CLASSES}\aego\shell\open\command" ""
  StrCmp $1 "" protocol_write protocol_occupied
  protocol_write:
  WriteRegStr HKCU "${CLASSES}\aego" "" "URL:Aego Example"
  WriteRegStr HKCU "${CLASSES}\aego" "URL Protocol" ""
  WriteRegStr HKCU "${CLASSES}\aego\shell\open\command" "" '"$INSTDIR\aego-editor.exe" --example-link "%1"'
  Goto protocol_done
  protocol_occupied:
  DetailPrint "Existing aego: handler preserved; register Aego manually if desired."
  protocol_done:
SectionEnd

Section "Open with Aego in folder menus" SecFolder
  WriteRegStr HKCU "${CLASSES}\Directory\shell\Aego" "" "Open with Aego"
  WriteRegStr HKCU "${CLASSES}\Directory\shell\Aego" "Icon" '"$INSTDIR\aego-editor.exe",0'
  WriteRegStr HKCU "${CLASSES}\Directory\shell\Aego\command" "" '"$INSTDIR\aego-editor.exe" "%1"'
  WriteRegStr HKCU "${CLASSES}\Directory\Background\shell\Aego" "" "Open with Aego"
  WriteRegStr HKCU "${CLASSES}\Directory\Background\shell\Aego" "Icon" '"$INSTDIR\aego-editor.exe",0'
  WriteRegStr HKCU "${CLASSES}\Directory\Background\shell\Aego\command" "" '"$INSTDIR\aego-editor.exe" "%V"'
SectionEnd

Section "Uninstall"
  !insertmacro LockSetup
  IfFileExists "$INSTDIR\.aego-pending" incomplete
  IfFileExists "$INSTDIR\.aego-staging" 0 ready
  incomplete:
  SetErrorLevel 4
  Abort "Rerun Aego setup to finish recovery before uninstalling."
  ready:
  !insertmacro WaitForEditor
  nsExec::ExecToLog '"$SYSDIR\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$INSTDIR\aego-path.ps1" -Action Uninstall -Directory "$INSTDIR"'
  Pop $0
  StrCmp $0 "0" path_removed
  DetailPrint "PATH could not be restored automatically. Check the user PATH for the Aego directory."
  path_removed:
  !insertmacro Unassoc ".aego" "Aego.Project"
  !insertmacro Unassoc ".aescene" "Aego.Scene"
  !insertmacro Unassoc ".aeprefab" "Aego.Prefab"
  ReadRegStr $0 HKCU "${CLASSES}\aego\shell\open\command" ""
  StrCmp $0 '"$INSTDIR\aego-editor.exe" --example-link "%1"' 0 protocol_uninstall_done
  DeleteRegValue HKCU "${CLASSES}\aego\shell\open\command" ""
  DeleteRegKey /ifempty HKCU "${CLASSES}\aego\shell\open\command"
  DeleteRegKey /ifempty HKCU "${CLASSES}\aego\shell\open"
  DeleteRegKey /ifempty HKCU "${CLASSES}\aego\shell"
  ReadRegStr $0 HKCU "${CLASSES}\aego" ""
  StrCmp $0 "URL:Aego Example" 0 +2
  DeleteRegValue HKCU "${CLASSES}\aego" ""
  ReadRegStr $0 HKCU "${CLASSES}\aego" "URL Protocol"
  StrCmp $0 "" 0 +2
  DeleteRegValue HKCU "${CLASSES}\aego" "URL Protocol"
  DeleteRegKey /ifempty HKCU "${CLASSES}\aego"
  protocol_uninstall_done:
  DeleteRegKey HKCU "${CLASSES}\Directory\shell\Aego"
  DeleteRegKey HKCU "${CLASSES}\Directory\Background\shell\Aego"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
  Delete "$INSTDIR\aego.exe"
  Delete "$INSTDIR\aego-editor.exe"
  Delete "$INSTDIR\VERSION"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\aego-path.ps1"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$INSTDIR\setup.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Aego\Aego.lnk"
  Delete "$SMPROGRAMS\Aego\Uninstall Aego.lnk"
  RMDir "$SMPROGRAMS\Aego"
  Delete "$DESKTOP\Aego.lnk"
  DeleteRegKey HKCU "${UNINST}"
  DeleteRegKey HKCU "Software\Aego"
SectionEnd

Function .onInit
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/UPDATE" $1
  IfErrors first
  StrCpy $Updating "1"
  Goto keep_path
  first:
  ReadRegStr $2 HKCU "Software\Aego" "InstallDir"
  StrCmp $2 "" 0 keep_path
  ClearErrors
  ${GetOptions} $0 "/ADDPATH" $1
  IfErrors done
  SectionSetFlags ${SecPath} ${SF_SELECTED}
  Goto done
  keep_path:
  SectionSetFlags ${SecPath} ${SF_RO}
  done:
FunctionEnd

Function .onInstSuccess
  StrCmp $Updating "1" 0 done
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "/NORESTART" $1
  IfErrors 0 done
  Exec '"$INSTDIR\aego-editor.exe"'
  done:
FunctionEnd
