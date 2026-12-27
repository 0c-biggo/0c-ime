Unicode true
!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "x64.nsh"
!include "bundle.nsh"
!if "${CHANNEL_LABEL}" == ""
  !define DESCRIPTION_SUFFIX ""
  !define VERSION_SUFFIX ""
!else
  !define DESCRIPTION_SUFFIX " — ${CHANNEL_LABEL}"
  !define VERSION_SUFFIX "（${CHANNEL_LABEL}）"
!endif

; 兩套輸入法用同一份精靈，由 package_windows_installer.py 依套件的 product 定義 ZIGEN。
; 識別碼與 internal/product 相同（internal/settingsapp/setup_nsi_test.go 核對）；兩套會裝在同一個帳號，不能有相同的。
!ifdef ZIGEN
  !define PRODUCT_NAME "靈犀字根"
  !define PRODUCT_ID "0c-zigen"
  !define DATA_DIR "0c-Zigen"
  !define ARP_ID "0c-Zigen"
  !define PREFIX_LENGTH 17
  !define WELCOME "此精靈會安裝或升級靈犀字根 ${VERSION}${VERSION_SUFFIX}，包含倉頡、速成、行列、大易、靈米（可匯入嘸蝦米碼表）與自訂碼表。設定會保留。"
  ; 有勾選框的完成頁，文字只放得下五行，再長會被截掉。
  !define FINISHED "安裝完成，不必登出。更新時，已經開著的應用程式要重新開啟才會換成新版。$\r$\n$\r$\n第一次安裝請在設定選輸入法（大易按「下載並加入」，靈米、自訂碼表要先匯入），再用 Win＋空白切換。"
  !define KEPT "設定"
  !define MUI_FINISHPAGE_TEXT_LARGE
  !define MUI_FINISHPAGE_RUN
  !define MUI_FINISHPAGE_RUN_TEXT "開啟${PRODUCT_NAME}設定"
  !define MUI_FINISHPAGE_RUN_FUNCTION OpenSettings
  ; 精靈有系統管理員權限，設定程式不能跟著有：交給桌面的檔案總管開，就是使用者平常的權限。開的是開始功能表捷徑指向的穩定副本；
  ; 它可能被防毒軟體拿走，檔案不在時檔案總管會改開「文件」資料夾，所以先看。
  Function OpenSettings
    ${If} ${FileExists} "$LOCALAPPDATA\${DATA_DIR}\bin\${PRODUCT_ID}-settings.exe"
      Exec '"$WINDIR\explorer.exe" "$LOCALAPPDATA\${DATA_DIR}\bin\${PRODUCT_ID}-settings.exe"'
    ${EndIf}
  FunctionEnd
!else
  !define PRODUCT_NAME "靈犀注音"
  !define PRODUCT_ID "0c"
  !define DATA_DIR "Zuin"
  !define ARP_ID "0c-Zhuyin"
  !define PREFIX_LENGTH 11
  !define WELCOME "專心把話打完，少為選字停下來。$\r$\n$\r$\n此精靈會安裝或升級靈犀注音 ${VERSION}${VERSION_SUFFIX}。個人詞庫會保留。"
  !define FINISHED "安裝完成，不必登出。$\r$\n$\r$\n「靈犀注音」已加入 Windows 語言設定「中文（台灣）」的鍵盤，使用 Win＋空白切換；清單裡沒有時，在「中文（台灣）」新增「靈犀注音」鍵盤。個人詞庫已保留。$\r$\n$\r$\n更新時，已經開著的應用程式要重新開啟才會換成新版。"
  !define KEPT "個人詞庫"
!endif
!define UPDATER "${PRODUCT_ID}-update.exe"
!define PREFIX "${PRODUCT_ID}-update: "

!define ARP_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${ARP_ID}"
Name "${PRODUCT_NAME}（0c）"
OutFile "0c-installer.exe"
RequestExecutionLevel admin
SetCompressor /SOLID lzma
SetCompressorDictSize 32
CRCCheck on
ManifestDPIAware true
VIProductVersion "${FILE_VERSION}"
VIAddVersionKey /LANG=1028 "ProductName" "${PRODUCT_NAME}（0c）"
VIAddVersionKey /LANG=1028 "FileDescription" "${PRODUCT_NAME}安裝程式${DESCRIPTION_SUFFIX}"
VIAddVersionKey /LANG=1028 "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=1028 "CompanyName" "${PUBLISHER}"
VIAddVersionKey /LANG=1028 "LegalCopyright" "© ${PUBLISHER}"
VIAddVersionKey /LANG=1028 "ProductVersion" "${VERSION}"
!ifdef SIGN_UNINSTALLER
!uninstfinalize 'sign.cmd "%1"' = 0
!endif
ShowInstDetails hide
ShowUninstDetails hide

!define MUI_ABORTWARNING
!define MUI_WELCOMEPAGE_TITLE "安裝${PRODUCT_NAME}（0c）"
!define MUI_WELCOMEPAGE_TEXT "${WELCOME}$\r$\n$\r$\n請先完成正在輸入的文字，並以目前桌面使用者的同一個帳號允許系統管理員權限。"
!insertmacro MUI_PAGE_WELCOME
!define MUI_LICENSEPAGE_TEXT_TOP "請閱讀${PRODUCT_NAME}使用條款。安裝後可在安裝目錄的 TERMS.md 再次查看。"
!insertmacro MUI_PAGE_LICENSE "terms.txt"
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "${PRODUCT_NAME}已安裝"
!define MUI_FINISHPAGE_TEXT "${FINISHED}"
!insertmacro MUI_PAGE_FINISH
!define MUI_UNCONFIRMPAGE_TEXT_TOP "解除安裝會停用${PRODUCT_NAME}，保留${KEPT}及版本備份。請先完成正在輸入的文字；已經開著的應用程式要重新開啟才會停用。"
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "${PRODUCT_NAME}已解除安裝"
!define MUI_FINISHPAGE_TEXT "之後開啟的應用程式不會再載入${PRODUCT_NAME}；已經開著的要重新開啟才會停用，要一次清乾淨可以登出再登入。$\r$\n$\r$\n${KEPT}與版本備份已保留。"
!insertmacro MUI_UNPAGE_FINISH
!insertmacro MUI_LANGUAGE "TradChinese"

!define RECEIPT "$LOCALAPPDATA\${DATA_DIR}\install-receipt.json"
Var PreviousEntry
Var PreviousHelp
Var PreviousUninstall

!macro WriteHelpLink
  CreateShortcut "$SMPROGRAMS\${PRODUCT_NAME}\使用說明.lnk" "$WINDIR\notepad.exe" '$\"$INSTDIR\README.txt$\"'
!macroend

!macro WriteUninstallLink
  CreateShortcut "$SMPROGRAMS\${PRODUCT_NAME}\解除安裝.lnk" "$INSTDIR\uninstall.exe"
!macroend

; 0c-update 預設輸出 UTF-8，nsExec 會當成系統碼頁（CP950）而在對話框顯示亂碼；要求它改送 UTF-16LE（#138）。
!macro RequestUnicodeOutput
  System::Call 'kernel32::SetEnvironmentVariable(t "ZC_OUTPUT_UTF16", t "1")'
!macroend

; 去掉 0c-update 輸出開頭的 BOM（nsExec 會照原樣留下 U+FEFF）與結尾的換行，對話框才不會多空行。
!macro TidyOutputFunction prefix
Function ${prefix}TidyOutput
  Push $R0
  Push $R1
  IntFmt $R0 "%c" 0xFEFF
  StrCpy $R1 $1 1
  StrCmp $R1 $R0 0 trim
  StrCpy $1 $1 "" 1
  trim:
    StrCpy $R1 $1 1 -1
    StrCmp $R1 "$\n" drop
    StrCmp $R1 "$\r" drop done
  drop:
    StrCpy $1 $1 -1
    Goto trim
  done:
  Pop $R1
  Pop $R0
FunctionEnd
!macroend
!insertmacro TidyOutputFunction ""
!insertmacro TidyOutputFunction "un."

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_ICONSTOP "此安裝程式需要 Windows x64。" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
  SetRegView 64
  SetShellVarContext current
  StrCpy $INSTDIR "$LOCALAPPDATA\${DATA_DIR}\setup\${SETUP_ID}"
  !insertmacro RequestUnicodeOutput
  ; 提權換了帳號（#199）或既有註冊衝突（#413）時，更新器以 3 結束。
  ; 在寫入安裝資訊和捷徑前就擋下，靜默安裝（/S）同樣以 1 結束。
  InitPluginsDir
  File "/oname=$PLUGINSDIR\${UPDATER}" "${UPDATER}"
  nsExec::ExecToStack '"$PLUGINSDIR\${UPDATER}" check-account'
  Pop $0
  Pop $1
  ${If} $0 == "3"
    Call TidyOutput
    StrCpy $2 $1 ${PREFIX_LENGTH}
    ${If} $2 == "${PREFIX}"
      StrCpy $1 $1 "" ${PREFIX_LENGTH}
    ${EndIf}
    MessageBox MB_ICONSTOP "$1" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
FunctionEnd

; $1 是 0c-update 的輸出、$0 是結束碼；輸出裡沒有 0c-update 的錯誤行時，補上結束碼與可能原因（#138：
; 程序在建立排程後沒留下任何訊息就結束，推測是被防毒軟體之類的外部程式中止）。
Function DescribeFailure
  Push $2
  Push $3
  ${If} $0 == "error"
    StrCpy $1 "無法執行安裝元件 ${PRODUCT_ID}-update，可能被防毒軟體封鎖。$\r$\n$1"
    Goto described
  ${EndIf}
  StrCpy $2 0
  search:
    StrCpy $3 $1 ${PREFIX_LENGTH} $2
    StrCmp $3 "" unexplained
    StrCmp $3 "${PREFIX}" described
    IntOp $2 $2 + 1
    Goto search
  unexplained:
    StrCpy $3 $0
    IntCmpU $0 255 code code 0
    IntFmt $3 "0x%08X" $0 ; NTSTATUS 之類的大數字以十六進位顯示，方便查詢
  code:
    StrCpy $1 "$1$\r$\n安裝元件意外結束（代碼 $3），沒有留下錯誤訊息；可能是防毒軟體中止了它。"
  described:
  Pop $3
  Pop $2
FunctionEnd

; 每個版本的安裝檔各放一份解除安裝程式在 setup\<版本>（約 20 MB）。裝好新版之後，之前的都用不到了；只刪這裡放的檔案。
!macro TidySetups un
Function ${un}TidySetups
  FindFirst $3 $4 "$LOCALAPPDATA\${DATA_DIR}\setup\*"
  ${DoWhile} $4 != ""
    StrCpy $5 "$LOCALAPPDATA\${DATA_DIR}\setup\$4"
    ${If} $4 != "."
    ${AndIf} $4 != ".."
    ${AndIf} $5 != $INSTDIR
      Delete "$5\maintenance.exe"
      Delete "$5\README.txt"
      Delete "$5\app.ico"
      Delete "$5\uninstall.exe"
      RMDir "$5"
    ${EndIf}
    FindNext $3 $4
  ${Loop}
  FindClose $3
FunctionEnd
!macroend
!insertmacro TidySetups ""
!insertmacro TidySetups "un."

Section "安裝"
  StrCpy $PreviousEntry "unknown"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "${UPDATER}"
  File "payload.zip"
  ; Write bootstrap files before changing registration, so extraction errors stop early.
  SetOutPath "$INSTDIR"
  StrCpy $1 "無法寫入安裝目錄的檔案。"
  File /oname=maintenance.exe "${UPDATER}"
  File "README.txt"
  File "app.ico"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  IfErrors install_failed
  ; 安裝前就登記「已安裝的應用程式」與開始功能表（#138）：安裝程序中途被中止時，已裝上的部分仍能
  ; 從那裡移除。原本沒有這個項目的話先寫入本版版本；已有的項目保留版本號，由 0c-update 安裝後改成
  ; 實際裝上的版本（syncUninstallEntry），安裝沒成功時才不會顯示沒裝上的版本。
  ReadRegStr $0 HKCU "${ARP_KEY}" "DisplayName"
  ${If} ${Errors}
    StrCpy $PreviousEntry "none"
  ${Else}
    StrCpy $PreviousEntry "present"
  ${EndIf}
  ClearErrors
  StrCpy $1 "無法登記「已安裝的應用程式」或建立開始功能表捷徑。"
  WriteRegStr HKCU "${ARP_KEY}" "DisplayName" "${PRODUCT_NAME}（0c）"
  ${If} $PreviousEntry == "none"
    WriteRegStr HKCU "${ARP_KEY}" "DisplayVersion" "${VERSION}"
  ${EndIf}
  WriteRegStr HKCU "${ARP_KEY}" "Publisher" "${PUBLISHER}"
  WriteRegStr HKCU "${ARP_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${ARP_KEY}" "DisplayIcon" "$INSTDIR\app.ico"
  WriteRegStr HKCU "${ARP_KEY}" "UninstallString" '$\"$INSTDIR\uninstall.exe$\"'
  WriteRegStr HKCU "${ARP_KEY}" "QuietUninstallString" '$\"$INSTDIR\uninstall.exe$\" /S'
  WriteRegDWORD HKCU "${ARP_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${ARP_KEY}" "NoRepair" 1
  CreateDirectory "$SMPROGRAMS\${PRODUCT_NAME}"
  ; 既有捷徑等 apply 成功才換。就算開啟精靈後才發生衝突，也不會覆寫或刪除原檔（#413）。
  ${If} ${FileExists} "$SMPROGRAMS\${PRODUCT_NAME}\使用說明.lnk"
    StrCpy $PreviousHelp "yes"
  ${Else}
    StrCpy $PreviousHelp "no"
    !insertmacro WriteHelpLink
  ${EndIf}
  ${If} ${FileExists} "$SMPROGRAMS\${PRODUCT_NAME}\解除安裝.lnk"
    StrCpy $PreviousUninstall "yes"
  ${Else}
    StrCpy $PreviousUninstall "no"
    !insertmacro WriteUninstallLink
  ${EndIf}
  IfErrors install_failed
  DetailPrint "正在驗證套件、安裝配對字典及註冊輸入法…"
  nsExec::ExecToStack '"$PLUGINSDIR\${UPDATER}" apply -archive "$PLUGINSDIR\payload.zip" -sha256 ${ARCHIVE_SHA256} -channel ${CHANNEL}'
  Pop $0
  Pop $1
  Call TidyOutput
  DetailPrint "$1"
  StrCmp $0 "0" install_success
  Call DescribeFailure
install_failed:
  SetErrorLevel 1
  StrCpy $2 ""
  ${If} $PreviousEntry == "none"
  ${AndIfNot} ${FileExists} "${RECEIPT}"
    ; 什麼都還沒裝上：收回剛登記的項目，回到安裝前的樣子。
    DeleteRegKey HKCU "${ARP_KEY}"
    ${If} $PreviousHelp == "no"
      Delete "$SMPROGRAMS\${PRODUCT_NAME}\使用說明.lnk"
    ${EndIf}
    ${If} $PreviousUninstall == "no"
      Delete "$SMPROGRAMS\${PRODUCT_NAME}\解除安裝.lnk"
    ${EndIf}
    RMDir "$SMPROGRAMS\${PRODUCT_NAME}"
  ${ElseIf} $PreviousEntry != "unknown"
    StrCpy $2 "$\r$\n$\r$\n已裝上的部分可在 Windows「已安裝的應用程式」解除安裝${PRODUCT_NAME}。"
  ${EndIf}
  ; 詳細資訊預設隱藏：把 0c-update 的訊息直接放進對話框，使用者截圖就看得到原因（#82）。
  MessageBox MB_ICONSTOP "安裝未完成：$\r$\n$\r$\n$1$2$\r$\n$\r$\n修正後可再次執行此安裝程式；回報問題時請附上這個畫面。" /SD IDOK
  Abort
install_success:
  ClearErrors
  ${If} $PreviousHelp == "yes"
    !insertmacro WriteHelpLink
  ${EndIf}
  ${If} $PreviousUninstall == "yes"
    !insertmacro WriteUninstallLink
  ${EndIf}
  ${If} ${Errors}
    StrCpy $1 "安裝已完成，但無法更新開始功能表捷徑。"
    Goto install_failed
  ${EndIf}
  WriteRegStr HKCU "${ARP_KEY}" "DisplayVersion" "${VERSION}"
  Call TidySetups
  SetErrorLevel 0
SectionEnd

Function un.onInit
  SetRegView 64
  SetShellVarContext current
  !insertmacro RequestUnicodeOutput
  ReadRegStr $0 HKCU "${ARP_KEY}" "InstallLocation"
  ${If} $0 != $INSTDIR
    MessageBox MB_ICONSTOP "請由 Windows「已安裝的應用程式」開啟目前版本的解除安裝，並使用原安裝帳號。" /SD IDOK
    SetErrorLevel 1
    Abort
  ${EndIf}
FunctionEnd

Section "Uninstall"
  InitPluginsDir
  SetOutPath "$PLUGINSDIR"
  File "${UPDATER}"
  ; 穩定副本隨自動更新換新，解除安裝的修正不必重新執行安裝程式才拿得到（#82）；本程式內附的是安裝當時的版本。
  ; 用安裝檔升級時連不上更新索引的話，穩定副本會暫時留在舊版（#293），所以比版本，新的那份先跑，失敗才換另一份。
  ; 穩定副本與本程式同在使用者可寫的目錄，沒有新增提權面。
  StrCpy $2 "$LOCALAPPDATA\${DATA_DIR}\bin\${UPDATER}"
  StrCpy $4 "$PLUGINSDIR\${UPDATER}"
  GetDLLVersion "$4" $5 $6
  ClearErrors
  GetDLLVersion "$2" $7 $8
  ${If} ${Errors} ; 沒有穩定副本，或讀不出版本
    StrCpy $7 0
    StrCpy $8 0
  ${EndIf}
  ${If} $7 = $5
    StrCpy $7 $8
    StrCpy $5 $6
  ${EndIf}
  ${If} $7 U< $5
    StrCpy $3 $2
    StrCpy $2 $4
    StrCpy $4 $3
  ${EndIf}
  ; $2 先跑，$4 是備用。
  nsExec::ExecToStack '"$2" uninstall'
  Pop $0
  Pop $1
  ${If} $0 != "0"
  ${AndIf} ${FileExists} "$4"
    StrCpy $3 $1
    nsExec::ExecToStack '"$4" uninstall'
    Pop $0
    Pop $1
    ${If} $0 != "0"
      StrCpy $1 $3 ; 兩份都失敗時顯示較新那份的訊息
    ${EndIf}
  ${EndIf}
  Call un.TidyOutput
  DetailPrint "$1"
  ${If} $0 != "0"
    SetErrorLevel 1
    MessageBox MB_ICONSTOP "解除安裝未完成：$\r$\n$\r$\n$1$\r$\n$\r$\n${KEPT}會保留；回報問題時請附上這個畫面。" /SD IDOK
    Abort
  ${EndIf}
  DeleteRegKey HKCU "${ARP_KEY}"
  Delete "$SMPROGRAMS\${PRODUCT_NAME}\使用說明.lnk"
  Delete "$SMPROGRAMS\${PRODUCT_NAME}\解除安裝.lnk"
  ; 「靈犀注音設定（0c）」由 0c-update 建立，解除安裝時它依標記檔移除；這裡是保險：安裝程序在建立捷徑
  ; 之後、寫入標記檔之前被中止時（#138）只剩捷徑。舊名稱「靈犀注音設定」一併刪除；不存在不是錯誤。
  Delete "$SMPROGRAMS\${PRODUCT_NAME}\${PRODUCT_NAME}設定（0c）.lnk"
  Delete "$SMPROGRAMS\${PRODUCT_NAME}\${PRODUCT_NAME}設定.lnk"
  RMDir "$SMPROGRAMS\${PRODUCT_NAME}"
  Delete "$INSTDIR\maintenance.exe"
  Delete "$INSTDIR\README.txt"
  Delete "$INSTDIR\app.ico"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  Call un.TidySetups
  RMDir "$LOCALAPPDATA\${DATA_DIR}\setup"
  SetErrorLevel 0
SectionEnd
