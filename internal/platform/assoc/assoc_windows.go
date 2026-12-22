package assoc

import (
	"errors"
	"net/url"
	"os"
	"os/exec"
	"strings"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	classes     = `Software\Classes\`
	progTorrent = "NgBlaysDownloader.torrent" // type de fichier .torrent
	progMagnet  = "NgBlaysDownloader.magnet"  // protocole magnet: (Capabilities)
	capKey      = `Software\NgBlays\Downloader\Capabilities`
	regApps     = `Software\RegisteredApplications`
	// owner : marque posée sur les clés partagées (.torrent, magnet) : on ne retire que ce qui est à nous
	owner      = "NgBlaysOwner"
	ownerValue = "ngblays-downloader"

	userChoiceTorrent = `Software\Microsoft\Windows\CurrentVersion\Explorer\FileExts\.torrent\UserChoice`
	userChoiceMagnet  = `Software\Microsoft\Windows\Shell\Associations\UrlAssociations\magnet\UserChoice`
)

func command(exe string) string { return `"` + exe + `" "%1"` }

// Set écrit ou retire l'enregistrement. Écrit à chaque démarrage tant que le réglage est actif
// (l'exe a pu être déplacé). Retiré : seulement ce qui désigne CET exe, comme autostart.
func Set(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if on {
		err = register(exe)
	} else {
		err = unregister(exe)
	}
	notifyChanged()
	return err
}

func register(exe string) error {
	icon := `"` + exe + `",0`
	var errs []error
	set := func(path, name, val string) {
		k, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
		if err != nil {
			errs = append(errs, err)
			return
		}
		defer k.Close()
		if err := k.SetStringValue(name, val); err != nil {
			errs = append(errs, err)
		}
	}
	// type de fichier
	set(classes+progTorrent, "", "Fichier torrent")
	set(classes+progTorrent+`\DefaultIcon`, "", icon)
	set(classes+progTorrent+`\shell\open\command`, "", command(exe))
	set(classes+`.torrent`, "", progTorrent)
	set(classes+`.torrent`, "Content Type", "application/x-bittorrent")
	set(classes+`.torrent`, owner, ownerValue)
	set(classes+`.torrent\OpenWithProgids`, progTorrent, "")
	// protocole magnet: (la clé magnet est ce que Windows utilise sans choix de l'utilisateur ;
	// NgBlaysDownloader.magnet, ce que Paramètres propose)
	for _, p := range []string{"magnet", progMagnet} {
		set(classes+p, "", "URL:Lien magnet")
		set(classes+p, "URL Protocol", "")
		set(classes+p+`\DefaultIcon`, "", icon)
		set(classes+p+`\shell\open\command`, "", command(exe))
	}
	set(classes+"magnet", owner, ownerValue)
	// Paramètres → Applications par défaut
	set(capKey, "ApplicationName", AppName)
	set(capKey, "ApplicationDescription", "Téléchargements HTTP et torrents")
	set(capKey+`\FileAssociations`, ".torrent", progTorrent)
	set(capKey+`\URLAssociations`, "magnet", progMagnet)
	set(regApps, AppName, capKey)
	return errors.Join(errs...)
}

// ours : la commande d'ouverture de la clé désigne cet exe.
func ours(path, exe string) bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, path+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue("")
	return err == nil && strings.Contains(strings.ToLower(v), strings.ToLower(exe))
}

func deleteTree(path string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	subs, err := k.ReadSubKeyNames(-1)
	k.Close()
	if err != nil {
		return err
	}
	for _, s := range subs {
		if err := deleteTree(path + `\` + s); err != nil {
			return err
		}
	}
	err = registry.DeleteKey(registry.CURRENT_USER, path)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	return err
}

func deleteValue(path, name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

func unregister(exe string) error {
	if !ours(classes+progTorrent, exe) && !ours(classes+progMagnet, exe) {
		return nil // pas enregistré, ou par une autre copie de l'appli
	}
	var errs []error
	add := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	add(deleteTree(classes + progTorrent))
	add(deleteTree(classes + progMagnet))
	if ours(classes+"magnet", exe) {
		add(deleteTree(classes + "magnet"))
	}
	add(deleteValue(classes+`.torrent\OpenWithProgids`, progTorrent))
	if k, err := registry.OpenKey(registry.CURRENT_USER, classes+".torrent", registry.QUERY_VALUE|registry.SET_VALUE); err == nil {
		if v, _, _ := k.GetStringValue(""); v == progTorrent {
			add(k.DeleteValue(""))
		}
		k.DeleteValue(owner)
		k.Close()
	}
	add(deleteValue(regApps, AppName))
	add(deleteTree(`Software\NgBlays\Downloader`))
	registry.DeleteKey(registry.CURRENT_USER, `Software\NgBlays`) // seulement si vide
	return errors.Join(errs...)
}

func strValue(path, name string) string {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

// Get : qui ouvre les .torrent et les liens magnet:. Le choix de l'utilisateur (UserChoice) passe
// avant tout ; sans lui, c'est la clé de HKCU\Software\Classes (la nôtre si elle désigne cet exe).
func Get() Status {
	s := Status{Supported: true}
	exe, err := os.Executable()
	if err != nil {
		return s
	}
	switch choice := strValue(userChoiceTorrent, "ProgId"); choice {
	case "":
		s.Torrent = strValue(classes+".torrent", "") == progTorrent && ours(classes+progTorrent, exe)
	default:
		s.Torrent = choice == progTorrent && ours(classes+progTorrent, exe)
	}
	switch choice := strValue(userChoiceMagnet, "ProgId"); choice {
	case "", "magnet":
		s.Magnet = ours(classes+"magnet", exe)
	default:
		s.Magnet = choice == progMagnet && ours(classes+progMagnet, exe)
	}
	return s
}

// OpenDefaultApps ouvre Paramètres → Applications par défaut sur la page de l'appli (Windows 11 ;
// Windows 10 ouvre la page générale).
func OpenDefaultApps() error {
	return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler",
		"ms-settings:defaultapps?registeredAppUser="+url.PathEscape(AppName)).Start()
}

// notifyChanged prévient l'Explorateur (icônes et menus « Ouvrir avec »).
func notifyChanged() {
	const shcneAssocChanged, shcnfIDList = 0x08000000, 0
	windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(shcneAssocChanged, shcnfIDList, 0, 0)
}
