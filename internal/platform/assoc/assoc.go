// Package assoc : ouverture des fichiers .torrent et des liens magnet: par l'appli (Réglages →
// Torrents). Tout est rangé dans HKCU\Software\Classes, sans droits administrateur, comme le
// lancement avec Windows (autostart).
//
// Windows garde le dernier choix de l'utilisateur (clé UserChoice, protégée) : si une autre
// application a été choisie pour .torrent ou magnet:, notre enregistrement ne suffit pas, et il faut
// la changer dans Paramètres → Applications par défaut (OpenDefaultApps), où l'appli figure grâce
// à ses « Capabilities ». Status dit qui ouvre quoi.
package assoc

// AppName : nom de l'appli dans Paramètres → Applications par défaut (RegisteredApplications).
const AppName = "NgBlays Downloader"

// Status : qui ouvre les .torrent et les liens magnet: pour l'utilisateur.
type Status struct {
	Supported bool `json:"supported" doc:"Windows : les associations sont possibles"`
	Torrent   bool `json:"torrent" doc:"Les fichiers .torrent s'ouvrent avec cet exe"`
	Magnet    bool `json:"magnet" doc:"Les liens magnet: s'ouvrent avec cet exe"`
}
