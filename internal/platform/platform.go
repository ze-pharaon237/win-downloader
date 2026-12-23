// Package platform regroupe, dans ses sous-paquets, tout ce qui parle au système d'exploitation :
// appels Win32, COM, registre, programmes externes (explorer.exe…). Le reste de l'appli
// (desktop, modules, API) n'appelle jamais le système directement.
//
// Chaque sous-paquet expose une petite API commune à tous les systèmes ; l'implémentation Windows
// est dans les fichiers *_windows.go, et les fichiers *_other.go fournissent une version neutre
// (sans effet, ou l'équivalent Linux quand il existe) pour les tests, go vet et make ui.
//
//	autostart  lancement avec Windows (registre Run)
//	backdrop   matériau de la fenêtre (Mica, acrylique) par DWM
//	dialog     boîte de dialogue d'erreur fatale
//	instance   attendre la fin de l'instance précédente (relance après une mise à jour)
//	keepawake  demande d'alimentation (empêcher la mise en veille)
//	proc       mesures du processus (temps CPU)
//	netpath    chemin sur un partage réseau (UNC, lecteur réseau)
//	mainwin    fenêtre principale : handle, réduite ou cachée (veille de l'interface)
//	shell      ouvrir un fichier, un dossier, afficher un fichier dans l'Explorateur, lancer un programme
//	shellicon  icônes et miniatures de fichiers fournies par le shell
//	toast      notifications Windows (envoi, icônes, nettoyage du registre)
//	tray       icône de la zone de notification
//	webview    page WebView2 cachée puis suspendue quand la fenêtre est réduite ou cachée
package platform
