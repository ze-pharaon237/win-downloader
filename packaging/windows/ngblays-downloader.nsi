; Installateur Windows de NgBlays - Downloader (NSIS 3), construit dans Docker : make installer.
;
; Installation pour l'utilisateur courant, SANS droits administrateur, dans %LOCALAPPDATA%\Programs\ngblays-downloader :
; l'appli écrit ses données à côté de son exe (settings.json, data.db, logs\, EBWebView\), le dossier doit
; donc être accessible en écriture, ce que C:\Program Files n'est pas.
;
; Mise à jour : relancer un setup plus récent. Seul l'exe est remplacé ; les données ne sont jamais touchées.
; Mise à jour lancée par l'appli (Réglages → À propos, internal/update) :
;   setup.exe /S /UPDATE [/HIDDEN] /D=<dossier de l'appli>
; /UPDATE attend que l'appli se ferme (elle le fait d'elle-même), ne recrée pas les raccourcis
; supprimés et relance l'appli à la fin (--updated) ; /HIDDEN la relance sans fenêtre (--hidden).
; Désinstallation : Paramètres Windows → Applications, ou uninstall.exe. Les données ne sont supprimées que
; si on le confirme ; les fichiers téléchargés, jamais.
;
; Paramètres (makensis -D…), tous obligatoires : VERSION, EXE, ICON, WEBVIEW2, OUTFILE.

Unicode true
ManifestDPIAware true
SetCompressor /SOLID lzma

!ifndef VERSION
  !error "Paramètre manquant : VERSION (makensis -DVERSION=…, voir make installer)"
!endif
!ifndef EXE
  !error "Paramètre manquant : EXE (makensis -DEXE=…, voir make installer)"
!endif
!ifndef ICON
  !error "Paramètre manquant : ICON (makensis -DICON=…, voir make installer)"
!endif
!ifndef WEBVIEW2
  !error "Paramètre manquant : WEBVIEW2 (makensis -DWEBVIEW2=…, voir make installer)"
!endif
!ifndef OUTFILE
  !error "Paramètre manquant : OUTFILE (makensis -DOUTFILE=…, voir make installer)"
!endif

!define APP        "NgBlays - Downloader" ; nom affiché (= titre de la fenêtre)
!define ID         "ngblays-downloader"       ; nom interne : dossier, clés de registre
!define EXENAME    "ngblays-downloader.exe"
!define REG_KEY    "Software\${ID}"
!define UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\${ID}"
; anciennes versions, publiées sous les noms « Rafale » puis « win-downloader » (signalées à l'installation)
!define OLD_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\Rafale"
!define OLD2_UNINST_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\win-downloader"
; WebView2 Runtime (Evergreen) : déjà présent sous Windows 11, parfois absent sous Windows 10
!define WV2_GUID   "{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}"

Name "${APP}"
OutFile "${OUTFILE}"
RequestExecutionLevel user
InstallDir "$LOCALAPPDATA\Programs\${ID}"
InstallDirRegKey HKCU "${REG_KEY}" "InstallDir"
BrandingText "${APP} ${VERSION}"


!include "MUI2.nsh"
!include "LogicLib.nsh"
!include "WinMessages.nsh"
!include "FileFunc.nsh"

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_COMPONENTSPAGE_NODESC
!define MUI_FINISHPAGE_RUN "$INSTDIR\${EXENAME}"
!define MUI_FINISHPAGE_RUN_TEXT "Lancer ${APP}"

!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "French"

Var Update ; 1 : mise à jour lancée par l'appli (/UPDATE)
Var Hidden ; 1 : la relancer sans fenêtre (/HIDDEN)

VIProductVersion "${VERSION}" ; X.Y.Z.W (wails.json)
VIAddVersionKey /LANG=${LANG_FRENCH} "ProductName" "${APP}"
VIAddVersionKey /LANG=${LANG_FRENCH} "ProductVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_FRENCH} "FileVersion" "${VERSION}"
VIAddVersionKey /LANG=${LANG_FRENCH} "FileDescription" "Installation de ${APP}"
VIAddVersionKey /LANG=${LANG_FRENCH} "LegalCopyright" "${APP}"

; Ferme l'appli si elle est ouverte (fenêtre Wails nommée comme APP), proprement : l'appli met ses
; téléchargements en pause et enregistre sa liste avant de quitter. Un exe ouvert ne peut pas être remplacé.
; Depuis la 0.7, WM_CLOSE sur la fenêtre principale peut seulement la cacher (Réglages → Système) :
; on le demande à la fenêtre invisible de l'icône de la zone de notification, qui quitte vraiment.
!macro CLOSE_APP UN
Function ${UN}CloseApp
  FindWindow $0 "wailsWindow" "${APP}"
  ${If} $0 = 0
    Return
  ${EndIf}
  ${IfNot} ${Silent}
    MessageBox MB_OKCANCEL|MB_ICONEXCLAMATION "${APP} est ouvert et va être fermé.$\n$\nLes téléchargements en cours sont mis en pause ; ils reprendront au prochain lancement." IDOK close
    Abort
  ${EndIf}
  close:
  FindWindow $2 "${ID}-tray"
  ${If} $2 <> 0
    SendMessage $2 ${WM_CLOSE} 0 0
  ${Else}
    SendMessage $0 ${WM_CLOSE} 0 0
  ${EndIf}
  StrCpy $1 0
  wait:
    Sleep 250
    IntOp $1 $1 + 1
    FindWindow $0 "wailsWindow" "${APP}"
    ${If} $0 <> 0
    ${AndIf} $1 < 80
      Goto wait
    ${EndIf}
  Sleep 1500 ; le temps que le processus enregistre sa liste et se termine
FunctionEnd
!macroend
!insertmacro CLOSE_APP ""
!insertmacro CLOSE_APP "un."

; Ancienne version installée sous le nom « Rafale » : elle n'est pas remplacée (autre dossier, autre exe).
; On le signale une fois ; ses données restent dans son dossier.
Function .onInit
  ${GetParameters} $R0
  ClearErrors
  ${GetOptions} $R0 "/UPDATE" $R1
  ${IfNot} ${Errors}
    StrCpy $Update 1
  ${EndIf}
  ClearErrors
  ${GetOptions} $R0 "/HIDDEN" $R1
  ${IfNot} ${Errors}
    StrCpy $Hidden 1
  ${EndIf}
  ReadRegStr $0 HKCU "${OLD_UNINST_KEY}" "InstallLocation"
  ${If} $0 != ""
  ${AndIfNot} ${Silent}
    MessageBox MB_OK|MB_ICONINFORMATION "Une ancienne version nommée « Rafale » est installée dans :$\n$0$\n$\n${APP} s'installe à côté, sans la remplacer. Pour la retirer : Paramètres → Applications installées → Rafale.$\nLes réglages de Rafale ne sont pas repris (ils désignent les fichiers de son dossier)."
  ${EndIf}
  ; version 0.6, installée sous le nom interne « win-downloader » (même nom affiché, autre dossier)
  ReadRegStr $0 HKCU "${OLD2_UNINST_KEY}" "InstallLocation"
  ${If} $0 != ""
  ${AndIfNot} ${Silent}
    MessageBox MB_OK|MB_ICONINFORMATION "Une version précédente de ${APP} est installée dans :$\n$0$\n$\nCette version s'installe dans un autre dossier, sans la remplacer. Pour retirer l'ancienne : Paramètres → Applications installées → ${APP} (version 0.6).$\nPour garder ta liste : copie downloads.json de l'ancien dossier vers le nouveau, appli fermée."
  ${EndIf}
FunctionEnd

Function EnsureWebView2
  ReadRegStr $0 HKLM "SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\${WV2_GUID}" "pv"
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    ReadRegStr $0 HKCU "Software\Microsoft\EdgeUpdate\Clients\${WV2_GUID}" "pv"
  ${EndIf}
  ${If} $0 == ""
  ${OrIf} $0 == "0.0.0.0"
    DetailPrint "Installation de WebView2 Runtime (Microsoft)…"
    InitPluginsDir
    File "/oname=$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" "${WEBVIEW2}"
    ExecWait '"$PLUGINSDIR\MicrosoftEdgeWebview2Setup.exe" /silent /install' $1
    ${If} $1 <> 0
      MessageBox MB_OK|MB_ICONEXCLAMATION "WebView2 Runtime n'a pas pu être installé (code $1).$\n${APP} en a besoin pour afficher son interface : installe-le depuis le site de Microsoft."
    ${EndIf}
  ${EndIf}
FunctionEnd

; Mise à jour lancée par l'appli : sa fenêtre est déjà fermée, mais le processus peut encore enregistrer
; ses listes ; on attend que l'exe puisse être remplacé (30 s au plus).
Function WaitExeFree
  ${If} $Update != 1
  ${OrIfNot} ${FileExists} "$INSTDIR\${EXENAME}"
    Return
  ${EndIf}
  StrCpy $R9 0
  retry:
    ClearErrors
    FileOpen $0 "$INSTDIR\${EXENAME}" a
    ${IfNot} ${Errors}
      FileClose $0
      Return
    ${EndIf}
    ${If} $R9 < 60
      IntOp $R9 $R9 + 1
      Sleep 500
      Goto retry
    ${EndIf}
FunctionEnd

Section "${APP} (obligatoire)" SecApp
  SectionIn RO
  Call CloseApp
  Call WaitExeFree
  Call EnsureWebView2
  SetOutPath "$INSTDIR"
  File "/oname=${EXENAME}" "${EXE}"
  WriteUninstaller "$INSTDIR\uninstall.exe"
  ; mise à jour lancée par l'appli : un raccourci supprimé par l'utilisateur n'est pas recréé
  ${If} $Update != 1
  ${OrIf} ${FileExists} "$SMPROGRAMS\${APP}.lnk"
    CreateShortcut "$SMPROGRAMS\${APP}.lnk" "$INSTDIR\${EXENAME}"
  ${EndIf}

  WriteRegStr HKCU "${REG_KEY}" "InstallDir" "$INSTDIR"
  ; « Applications installées » de Windows
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINST_KEY}" "Publisher" "${APP}"
  WriteRegStr HKCU "${UNINST_KEY}" "DisplayIcon" "$INSTDIR\${EXENAME}"
  WriteRegStr HKCU "${UNINST_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINST_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINST_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINST_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/M=${EXENAME} /S=0K /G=0" $0 $1 $2
  WriteRegDWORD HKCU "${UNINST_KEY}" "EstimatedSize" $0
SectionEnd

Section "Raccourci sur le bureau" SecDesktop
  ${If} $Update != 1
  ${OrIf} ${FileExists} "$DESKTOP\${APP}.lnk"
    CreateShortcut "$DESKTOP\${APP}.lnk" "$INSTDIR\${EXENAME}"
  ${EndIf}
SectionEnd

; Mise à jour lancée par l'appli : elle revient toute seule, dans l'état où elle était.
Function .onInstSuccess
  ${If} $Update == 1
    ${If} $Hidden == 1
      Exec '"$INSTDIR\${EXENAME}" --updated --hidden'
    ${Else}
      Exec '"$INSTDIR\${EXENAME}" --updated'
    ${EndIf}
  ${EndIf}
FunctionEnd

Section "Uninstall"
  Call un.CloseApp
  Delete "$INSTDIR\${EXENAME}"
  Delete "$INSTDIR\uninstall.exe"
  Delete "$INSTDIR\${EXENAME}.old" ; exe portable remplacé par une mise à jour
  RMDir /r "$INSTDIR\updates" ; nouvelle version téléchargée par l'appli, pas encore installée
  Delete "$SMPROGRAMS\${APP}.lnk"
  Delete "$DESKTOP\${APP}.lnk"

  ; Enregistrement des notifications Windows (créé par l'appli au premier envoi, dans HKCU)
  ReadRegStr $0 HKCU "Software\Classes\AppUserModelId\${EXENAME}" "CustomActivator"
  ${If} $0 != ""
    DeleteRegKey HKCU "Software\Classes\CLSID\$0"
    Delete "$TEMP\${EXENAME}$0.png"
  ${EndIf}
  DeleteRegKey HKCU "Software\Classes\AppUserModelId\${EXENAME}"
  DeleteRegKey HKCU "SOFTWARE\${EXENAME}"
  RMDir /r "$TEMP\${ID}-notifications"

  ; Données de l'appli : seulement si on le confirme (jamais en désinstallation silencieuse)
  ${IfNot} ${Silent}
    MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Supprimer aussi les données de ${APP} ?$\n$\nRéglages, listes des téléchargements et des torrents, journaux, profil de l'interface.$\nLes fichiers téléchargés ne sont jamais supprimés." IDNO keep
    Delete "$INSTDIR\settings.json"
    Delete "$INSTDIR\settings.json.tmp"
    Delete "$INSTDIR\data.db" ; listes, journaux des téléchargements, torrents, pièces vérifiées
    Delete "$INSTDIR\data.db-wal"
    Delete "$INSTDIR\data.db-shm"
    Delete "$INSTDIR\data.db-journal"
    RMDir /r "$INSTDIR\logs"
    RMDir /r "$INSTDIR\EBWebView"
    ; données d'une version 2.1 ou antérieure jamais lancée en 2.2 (pas encore importées dans data.db)
    Delete "$INSTDIR\config.ini"
    Delete "$INSTDIR\downloads.json"
    Delete "$INSTDIR\downloads.json.bak"
    RMDir /r "$INSTDIR\cache"
    RMDir /r "$INSTDIR\torrents" ; liste des torrents et pièces vérifiées (pas les fichiers téléchargés)
    keep:
  ${EndIf}
  RMDir "$INSTDIR" ; seulement s'il est vide

  DeleteRegValue HKCU "Software\Microsoft\Windows\CurrentVersion\Run" "${ID}" ; lancement avec Windows
  ; Ouverture des .torrent et des liens magnet: (Réglages → Torrents) : nos clés, et les clés partagées
  ; seulement si elles portent notre marque
  DeleteRegKey HKCU "Software\Classes\NgBlaysDownloader.torrent"
  DeleteRegKey HKCU "Software\Classes\NgBlaysDownloader.magnet"
  DeleteRegValue HKCU "Software\Classes\.torrent\OpenWithProgids" "NgBlaysDownloader.torrent"
  ReadRegStr $0 HKCU "Software\Classes\.torrent" ""
  ${If} $0 == "NgBlaysDownloader.torrent"
    DeleteRegValue HKCU "Software\Classes\.torrent" ""
  ${EndIf}
  DeleteRegValue HKCU "Software\Classes\.torrent" "NgBlaysOwner"
  ReadRegStr $0 HKCU "Software\Classes\magnet" "NgBlaysOwner"
  ${If} $0 == "${ID}"
    DeleteRegKey HKCU "Software\Classes\magnet"
  ${EndIf}
  DeleteRegValue HKCU "Software\RegisteredApplications" "NgBlays Downloader"
  DeleteRegKey HKCU "Software\NgBlays\Downloader"
  DeleteRegKey /ifempty HKCU "Software\NgBlays"
  System::Call 'shell32::SHChangeNotify(i 0x08000000, i 0, p 0, p 0)'
  DeleteRegKey HKCU "${UNINST_KEY}"
  DeleteRegKey HKCU "${REG_KEY}"
SectionEnd
