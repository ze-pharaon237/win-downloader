// Package tray : l'icône de l'appli dans la zone de notification (à côté de l'horloge), en Win32
// direct (tray_windows.go) : Wails v2 n'en propose pas. Hors Windows, Supported vaut false et
// toutes les méthodes sont sans effet.
package tray

// Texts : libellés du menu, fournis par l'interface dans sa langue (App.SetTrayTexts).
type Texts struct {
	Open      string `json:"open"`
	PauseAll  string `json:"pauseAll"`
	ResumeAll string `json:"resumeAll"`
	Quit      string `json:"quit"`
}

// Actions : ce que font le clic sur l'icône (Open) et les entrées du menu.
type Actions struct {
	Open, PauseAll, ResumeAll, Quit func()
}
