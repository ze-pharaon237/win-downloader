// Package mainwin : la fenêtre principale de l'appli (celle de Wails), vue du système.
// Retrouver son handle (Windows), savoir si elle est à l'écran, et être prévenu quand elle est
// réduite, restaurée, cachée ou affichée : l'interface se met en veille quand on ne la voit pas.
//
// Wails v2 ne prévient pas WebView2 qu'une fenêtre sans cadre est réduite ou cachée : la page
// reste « visible » pour le navigateur, qui continue d'animer à pleine cadence.
package mainwin
