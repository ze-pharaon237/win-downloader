package shell

import (
	"os/exec"
	"syscall"
)

// Reveal ouvre l'Explorateur sur le dossier du fichier, le fichier sélectionné.
// La ligne de commande est écrite à la main : exec.Command mettrait tout l'argument entre guillemets
// dès que le chemin contient un espace ("/select,C:\a b.rar"), et Explorer, qui ne reconnaît plus
// alors l'option /select, ouvre son dossier par défaut (Documents). Seul le chemin est entre
// guillemets ; un nom de fichier Windows ne peut pas contenir de guillemet.
func Reveal(path string) error {
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + path + `"`}
	return cmd.Start()
}

// Open ouvre un fichier ou un dossier avec l'application associée.
func Open(path string) error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", path).Start()
}

// OpenDir ouvre un dossier dans l'Explorateur.
func OpenDir(dir string) error { return exec.Command("explorer.exe", dir).Start() }

// Run lance le programme exe avec la ligne d'arguments args telle quelle (sans guillemets ajoutés :
// l'installateur NSIS veut « /D=chemin » en dernier, sans guillemets même avec des espaces), dans le
// dossier dir. Le programme continue après la fermeture de l'appli.
func Run(exe, args, dir string) error {
	cmd := exec.Command(exe)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + exe + `" ` + args}
	return cmd.Start()
}
