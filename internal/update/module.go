package update

// Module « update » : vérification d'une nouvelle version dans les releases GitHub du dépôt, affichée
// dans Réglages → À propos (événement update:changed), au survol de l'icône de la zone de
// notification et dans son menu.
//
// Avec le réglage « la télécharger », le fichier est téléchargé dès qu'une version est trouvée, mais
// jamais installé sans qu'on le demande (bouton « Installer », ou menu de l'icône) :
//   - appli installée (uninstall.exe à côté de l'exe) : le setup de la release, sans fenêtre
//     (/S /UPDATE), qui attend la fermeture de l'appli puis la relance ;
//   - exe portable : l'exe de la release remplace celui-ci (l'ancien devient .old, supprimé au
//     démarrage suivant), puis il est relancé.
//
// La nouvelle version est relancée avec ArgUpdated (et ArgHidden si la fenêtre était cachée ou
// réduite) : main.go attend alors la fin de l'ancienne et reprend les téléchargements interrompus.
// Le fichier est téléchargé dans updates\ à côté de l'exe et vérifié avec SHA256SUMS.txt. Il y reste
// d'un démarrage à l'autre (pas de nouveau téléchargement) jusqu'à ce que sa version soit installée.
//
// Pas de route dans l'API REST : tout passe par l'interface (Service) et l'icône (State, Install).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"ngblays-downloader/internal/core"
	"ngblays-downloader/internal/platform/shell"
)

const (
	// Repo : dépôt GitHub dont les releases donnent les nouvelles versions.
	Repo = "ze-pharaon237/win-downloader"
	// EventChanged : état de la mise à jour (View), à chaque changement.
	EventChanged = "update:changed"
	// ArgUpdated : l'exe est relancé par une mise à jour. ArgHidden : sans ouvrir sa fenêtre.
	ArgUpdated = "--updated"
	ArgHidden  = "--hidden"

	dirName   = "updates"
	firstWait = 5 * time.Second // après le démarrage, avant la première vérification
	tick      = 5 * time.Minute // l'heure de la prochaine vérification est revue à ce rythme
	retry     = time.Hour       // après un échec (réseau…), pas de nouvel essai automatique avant
)

// Config : relue à chaque tour (changement de réglages à chaud).
type Config struct {
	Auto     bool          // vérifier sans qu'on le demande
	Interval time.Duration // 0 : seulement au démarrage
	Download bool          // télécharger la nouvelle version dès qu'elle est trouvée
}

// Interval : réglage « when » (startup, 1h, 6h, daily) en durée ; 0 pour « au démarrage ».
func Interval(when string) time.Duration {
	switch when {
	case "1h":
		return time.Hour
	case "6h":
		return 6 * time.Hour
	case "daily":
		return 24 * time.Hour
	}
	return 0
}

// Host : ce que la fenêtre fournit, une fois créée (SetHost).
type Host struct {
	Quit   func()      // fermer l'appli (comme « Quitter » de l'icône)
	Hidden func() bool // fenêtre cachée ou réduite : la nouvelle version repart cachée
}

// View : ce que l'interface affiche (Service.Status, événement update:changed).
type View struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"` // version plus récente disponible, vide sinon
	URL       string `json:"url"`    // page de la release (ou des releases)
	Checking  bool   `json:"checking"`
	Busy      string `json:"busy"` // "download" ou "install" en cours, vide sinon
	Error     string `json:"error"`
	CheckedAt int64  `json:"checkedAt"` // dernière vérification réussie (secondes Unix), 0 : pas encore
	Portable  bool   `json:"portable"`
	Ready     bool   `json:"ready"`     // téléchargée et vérifiée, prête à installer
	Updated   bool   `json:"updated"`   // cette instance vient d'être installée par une mise à jour
	Supported bool   `json:"supported"` // installation possible (Windows)
}

type Module struct {
	version string
	exeDir  string
	cfg     func() Config
	api     *http.Client // demandes à l'API GitHub
	files   *http.Client // téléchargement du setup ou de l'exe
	emit    core.Emitter
	host    atomic.Pointer[Host]
	svc     *Service
	done    chan struct{}

	mu        sync.Mutex
	checking  bool
	busy      string
	latest    *Release // version plus récente que celle-ci, nil si aucune connue
	err       string
	checkedAt int64
	ready     string // fichier téléchargé pour latest, prêt à installer
}

// New : version de l'appli (X.Y.Z.W), dossier de l'exe, réglages.
func New(version, exeDir string, cfg func() Config) *Module {
	m := &Module{version: version, exeDir: exeDir, cfg: cfg, done: make(chan struct{}),
		api:   &http.Client{Timeout: 20 * time.Second},
		files: &http.Client{Timeout: 15 * time.Minute}}
	m.svc = &Service{m: m}
	return m
}

func (m *Module) Name() string           { return "update" }
func (m *Module) Bindings() []any        { return []any{m.svc} }
func (m *Module) Events() map[string]any { return nil }
func (m *Module) Routes(core.HTTP)       {}

// SetHost : appelé par main.go une fois la fenêtre créée.
func (m *Module) SetHost(h Host) { m.host.Store(&h) }

func (m *Module) Stop(ctx context.Context) error {
	select {
	case <-m.done:
	case <-ctx.Done():
	}
	return nil
}

// Start : ménage après une mise à jour, puis vérifications automatiques : toujours au démarrage (ce
// qu'on sait d'une nouvelle version n'est gardé qu'en mémoire), puis selon l'intervalle tant que
// l'appli reste ouverte. Les réglages sont relus à chaque tour.
func (m *Module) Start(ctx context.Context, emit core.Emitter) error {
	m.emit = emit
	if Updated() {
		core.Log.Infof("mise à jour installée : version %s", m.version)
	}
	go func() {
		defer close(m.done)
		if !sleep(ctx, firstWait) {
			return
		}
		// L'instance précédente est fermée depuis longtemps : ses fichiers peuvent partir.
		if exe, err := os.Executable(); err == nil {
			if err := os.Remove(exe + ".old"); err == nil {
				core.Log.Infof("mise à jour : ancien exe %s.old supprimé", exe)
			}
		}
		m.clean("")

		var lastTry, lastOK time.Time // zéro : pas encore essayé / réussi depuis le démarrage
		for {
			c := m.cfg()
			due := false
			if c.Auto {
				switch {
				case lastTry.IsZero():
					due = true
				case c.Interval > 0:
					due = time.Since(lastOK) >= c.Interval && time.Since(lastTry) >= min(c.Interval, retry)
				}
			}
			if due {
				lastTry = time.Now()
				if m.check(false) {
					lastOK = lastTry
				}
			}
			if !sleep(ctx, tick) {
				return
			}
		}
	}()
	return nil
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Updated : l'exe a été relancé par une mise à jour.
func Updated() bool { return slices.Contains(os.Args[1:], ArgUpdated) }

func (m *Module) userAgent() string { return "ngblays-downloader/" + m.version }

// portable : exe lancé sans installateur (pas d'uninstall.exe à côté).
func (m *Module) portable() bool {
	_, err := os.Stat(filepath.Join(m.exeDir, "uninstall.exe"))
	return err != nil
}

func (m *Module) asset(r Release) Asset {
	if m.portable() {
		return r.Portable
	}
	return r.Setup
}

// View : l'état du moment.
func (m *Module) View() View {
	m.mu.Lock()
	defer m.mu.Unlock()
	v := View{Current: m.version, Checking: m.checking, Busy: m.busy, Error: m.err, CheckedAt: m.checkedAt,
		Portable: m.portable(), Ready: m.ready != "", Updated: Updated(), Supported: runtime.GOOS == "windows",
		URL: "https://github.com/" + Repo + "/releases/latest"}
	if m.latest != nil {
		v.Latest, v.URL = m.latest.Version, m.latest.URL
	}
	return v
}

// State : version plus récente connue (vide sinon) et si elle est prête à installer, pour l'icône.
func (m *Module) State() (version string, ready bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.latest == nil {
		return "", false
	}
	return m.latest.Version, m.ready != ""
}

func (m *Module) send() {
	if m.emit != nil {
		m.emit.Emit(EventChanged, m.View())
	}
}

// clean retire de updates\ ce qui ne sert plus : versions déjà installées (ou plus anciennes),
// téléchargements interrompus, et tout autre fichier que keep si keep est donné (une version
// téléchargée plus tôt, dépassée depuis). Un fichier d'une version plus récente reste, prêt à installer.
func (m *Module) clean(keep string) {
	dir := filepath.Join(m.exeDir, dirName)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		v, ok := FileVersion(e.Name())
		if keep != "" && p != keep || !ok || !Newer(v, m.version) {
			if os.RemoveAll(p) == nil {
				core.Log.Debugf("mise à jour : %s retiré", p)
			}
		}
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) == 0 {
		os.Remove(dir)
	}
}

// downloaded : le fichier de la release r est déjà dans updates\ (téléchargé à un démarrage
// précédent). Son empreinte est vérifiée par Download.
func (m *Module) downloaded(r Release) bool {
	a := m.asset(r)
	if a.Name == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(m.exeDir, dirName, a.Name))
	return err == nil
}

// check demande la dernière version à GitHub. Renvoie true si GitHub a répondu.
func (m *Module) check(manual bool) bool {
	m.mu.Lock()
	if m.checking || m.busy != "" {
		m.mu.Unlock()
		return false
	}
	m.checking, m.err = true, ""
	m.mu.Unlock()
	m.send()

	r, err := Latest(m.api, Repo, m.userAgent())
	m.mu.Lock()
	m.checking = false
	newer := false
	if err != nil {
		m.err = err.Error()
	} else {
		m.checkedAt = time.Now().Unix()
		newer = Newer(r.Version, m.version)
		if !newer {
			m.latest, m.ready = nil, ""
		} else if m.latest == nil || m.latest.Version != r.Version {
			m.latest, m.ready = &r, ""
		}
	}
	m.mu.Unlock()

	how := "automatique"
	if manual {
		how = "demandée"
	}
	switch {
	case err != nil:
		core.Log.Warnf("mise à jour : vérification %s impossible : %v", how, err)
	case newer:
		core.Log.Infof("mise à jour : vérification %s, nouvelle version %s disponible (actuelle : %s) : %s", how, r.Version, m.version, r.URL)
	default:
		core.Log.Infof("mise à jour : vérification %s, version %s à jour (dernière publiée : %s)", how, m.version, r.Version)
	}
	m.send()

	// Téléchargée seulement : l'installation reste à demander. Déjà téléchargée à un démarrage
	// précédent : seulement vérifiée, et signalée comme prête.
	if newer && runtime.GOOS == "windows" && (m.cfg().Download || m.downloaded(r)) {
		m.prepare(false)
	}
	return err == nil
}

// Install : télécharge si besoin, puis installe tout de suite : l'appli se ferme et revient dans la
// nouvelle version. Rend la main tout de suite ; la suite arrive par update:changed.
func (m *Module) Install() error {
	if runtime.GOOS != "windows" {
		return errors.New("installation possible seulement sous Windows")
	}
	m.mu.Lock()
	ok := m.latest != nil
	m.mu.Unlock()
	if !ok {
		return errors.New("aucune nouvelle version connue : vérifie d'abord")
	}
	go m.prepare(true)
	return nil
}

// prepare télécharge la nouvelle version si ce n'est pas déjà fait, puis l'installe si install est
// vrai (demandé par l'utilisateur).
func (m *Module) prepare(install bool) {
	m.mu.Lock()
	if m.latest == nil || m.busy != "" {
		m.mu.Unlock()
		return
	}
	r, path := *m.latest, m.ready
	if path == "" {
		m.busy, m.err = "download", ""
	}
	m.mu.Unlock()

	if path == "" {
		m.send()
		a := m.asset(r)
		core.Log.Infof("mise à jour : version %s, téléchargement de %s (sauf s'il est déjà là)", r.Version, a.URL)
		p, err := Download(m.files, a, r.Sums, filepath.Join(m.exeDir, dirName), m.userAgent())
		m.mu.Lock()
		m.busy = ""
		if err != nil {
			m.err = "téléchargement impossible : " + err.Error()
		} else if m.latest != nil && m.latest.Version == r.Version {
			m.ready = p
		}
		path = m.ready
		m.mu.Unlock()
		if err != nil {
			core.Log.Warnf("mise à jour : téléchargement de la version %s impossible : %v", r.Version, err)
			m.send()
			return
		}
		m.clean(p) // une version téléchargée plus tôt, dépassée depuis
		core.Log.Infof("mise à jour : version %s téléchargée et vérifiée (SHA-256), prête à installer : %s", r.Version, p)
		m.send()
	}
	if install && path != "" {
		m.apply()
	}
}

// apply lance l'installation du fichier téléchargé, puis ferme l'appli.
func (m *Module) apply() {
	m.mu.Lock()
	path := m.ready
	if path == "" || m.busy != "" {
		m.mu.Unlock()
		return
	}
	m.busy = "install"
	m.mu.Unlock()
	m.send()

	h := m.host.Load()
	hidden := h != nil && h.Hidden != nil && h.Hidden()
	var err error
	if m.portable() {
		err = m.replaceExe(path, hidden)
	} else {
		args := "/S /UPDATE"
		if hidden {
			args += " /HIDDEN"
		}
		// /D : dernier paramètre, sans guillemets même avec des espaces (règle de NSIS).
		args += " /D=" + m.exeDir
		core.Log.Infof("mise à jour : installation par %s %s", path, args)
		err = shell.Run(path, args, filepath.Dir(path))
	}
	if err != nil {
		core.Log.Errorf("mise à jour : installation impossible : %v", err)
		m.mu.Lock()
		m.busy, m.err = "", "installation impossible : "+err.Error()
		m.mu.Unlock()
		m.send()
		return
	}
	core.Log.Infof("mise à jour : fermeture pour laisser la place à la nouvelle version")
	if h != nil && h.Quit != nil {
		h.Quit()
	}
}

// replaceExe : exe portable. Windows laisse renommer un exe en cours d'exécution : l'actuel devient
// <exe>.old, le nouveau prend sa place et est lancé ; il attend la fin de celui-ci (ArgUpdated, main.go).
func (m *Module) replaceExe(newExe string, hidden bool) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	old := exe + ".old"
	os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return fmt.Errorf("impossible de renommer %s : %w", filepath.Base(exe), err)
	}
	if err := os.Rename(newExe, exe); err != nil {
		os.Rename(old, exe)
		return fmt.Errorf("impossible de mettre le nouvel exe en place : %w", err)
	}
	args := ArgUpdated
	if hidden {
		args += " " + ArgHidden
	}
	core.Log.Infof("mise à jour : exe remplacé, relance de %s %s", exe, args)
	if err := shell.Run(exe, args, m.exeDir); err != nil {
		// Rien ne s'est lancé : l'ancien exe reprend sa place, le nouveau reste à côté.
		os.Rename(exe, newExe)
		os.Rename(old, exe)
		return err
	}
	return nil
}

// Service est la struct exposée au JS : window.go.update.Service.*
type Service struct{ m *Module }

// Status : l'état du moment (ensuite : événement update:changed).
func (s *Service) Status() View { return s.m.View() }

// Check : bouton « Vérifier maintenant ». Le résultat arrive par update:changed.
func (s *Service) Check() { go s.m.check(true) }

// Install : bouton « Installer » : télécharge si besoin, installe, ferme et relance l'appli.
func (s *Service) Install() error { return s.m.Install() }
