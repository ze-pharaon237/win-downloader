package toast

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"

	toast "git.sr.ht/~jackmordaunt/go-toast/v2"
	"git.sr.ht/~jackmordaunt/go-toast/v2/tmpl"
	"git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"golang.org/x/sys/windows/registry"
)

// Push envoie une notification Windows avec une icône (Wails n'en permet pas par
// notification). Même chemin que Wails (WinRT, sans le repli PowerShell) et même format
// d'arguments : le clic reste traité par runtime.OnNotificationResponse.
// Prérequis : runtime.InitializeNotifications (enregistrement de l'appli) déjà appelé.
func Push(title, body, icon, payload string) error {
	n := toast.Notification{Title: title, Body: body, ActivationType: toast.Foreground,
		ActivationArguments: payload, Duration: toast.Short, Audio: toast.Default}
	if icon != "" {
		n.Icon = "file:///" + strings.ReplaceAll(icon, `\`, "/")
	}
	var xml bytes.Buffer
	if err := tmpl.XMLTemplate.Execute(&xml, &n); err != nil {
		return err
	}
	return wintoast.Push(n.AppID, xml.String())
}

// Clés écrites par Wails / go-toast pour les notifications d'une appli non installée
// (toutes dans HKEY_CURRENT_USER) :
//
//	Software\Classes\AppUserModelId\<exe>             DisplayName, CustomActivator = {GUID}, IconUri
//	Software\Classes\CLSID\{GUID}\LocalServer32        chemin de l'exe
//	Software\Classes\CLSID\{0F82E845-…}\LocalServer32  GUID par défaut de go-toast, s'il pointe vers notre exe
//	SOFTWARE\<exe>\NotificationCategories              catégories (non utilisées par l'appli)
//
// plus une icône %TEMP%\<exe>{GUID}.png.
const goToastDefaultGUID = "{0F82E845-CB89-4039-BDBF-67CA33254C76}"

// RemoveRegistration retire l'enregistrement des notifications (registre HKCU, icônes) ; renvoie
// le nombre de clés supprimées. appDir : dossier de l'appli (voir IconDir).
func RemoveRegistration(appDir string) (int, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	app := filepath.Base(exe)
	removed := 0
	var errs []error
	del := func(path string) {
		switch err := registry.DeleteKey(registry.CURRENT_USER, path); {
		case err == nil:
			removed++
		case !errors.Is(err, registry.ErrNotExist):
			errs = append(errs, err)
		}
	}

	aumid := `Software\Classes\AppUserModelId\` + app
	guid := ""
	if k, err := registry.OpenKey(registry.CURRENT_USER, aumid, registry.QUERY_VALUE); err == nil {
		guid, _, _ = k.GetStringValue("CustomActivator")
		k.Close()
	}
	del(aumid)
	if guid != "" && guid != goToastDefaultGUID {
		del(`Software\Classes\CLSID\` + guid + `\LocalServer32`)
		del(`Software\Classes\CLSID\` + guid)
		os.Remove(filepath.Join(os.TempDir(), app+guid+".png"))
	}
	def := `Software\Classes\CLSID\` + goToastDefaultGUID
	if k, err := registry.OpenKey(registry.CURRENT_USER, def+`\LocalServer32`, registry.QUERY_VALUE); err == nil {
		v, _, _ := k.GetStringValue("")
		k.Close()
		if strings.Contains(strings.ToLower(v), strings.ToLower(exe)) { // seulement si c'est le nôtre
			del(def + `\LocalServer32`)
			del(def)
		}
	}
	if err := os.RemoveAll(IconDir(appDir)); err != nil {
		errs = append(errs, err)
	}
	del(`SOFTWARE\` + app + `\NotificationCategories`)
	del(`SOFTWARE\` + app)
	return removed, errors.Join(errs...)
}
