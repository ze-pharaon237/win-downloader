package downloader

// Liens torrent reçus par le downloader (formulaire, API, extension du navigateur) :
//   - lien magnet : toujours envoyé au module torrent (le downloader ne sait pas le télécharger) ;
//   - fichier .torrent (nom en .torrent ou type application/x-bittorrent, vus à l'interrogation du
//     serveur) : selon Config.TorrentLinks, envoyé au module torrent, téléchargé normalement, ou en
//     attente de décision (état torrent, puis /resolve avec torrent ou download).
//
// Une fois envoyé, le téléchargement reste dans la liste dans l'état sent, avec l'empreinte du torrent
// (TorrentID) : l'interface mène à l'onglet Torrents. Sans module torrent (SetTorrent non appelé),
// rien ne change : les .torrent sont téléchargés comme les autres fichiers, les liens magnet refusés.

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"ngblays-downloader/internal/core"
)

const (
	notifyTorrent   = "torrentLink" // événement de notification (Réglages → Notifications)
	maxTorrentBytes = 50 << 20      // au-delà, ce n'est pas un .torrent raisonnable : téléchargé normalement

	TorrentLinksAsk      = "ask"      // demander à chaque fois (défaut)
	TorrentLinksSend     = "torrent"  // envoyer au module torrent
	TorrentLinksDownload = "download" // télécharger le fichier comme les autres
)

// TorrentFunc ajoute un torrent au module torrent : lien magnet (src) ou contenu d'un .torrent (meta).
// Renvoie son empreinte ; exists : il y était déjà (pas une erreur ici).
type TorrentFunc func(src string, meta []byte) (id string, exists bool, err error)

// SetTorrent branche le module torrent (main.go), avant Start.
func (m *Module) SetTorrent(f TorrentFunc) { m.toTorrent = f }

func isMagnet(s string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "magnet:")
}

// isTorrentFile : d'après la réponse du serveur (nom du fichier, ou type annoncé).
func isTorrentFile(r *remoteInfo) bool {
	return strings.EqualFold(filepath.Ext(r.name), ".torrent") || r.ctype == "application/x-bittorrent"
}

// torrentAction : que faire de ce fichier .torrent : "send", "ask" ou "" (télécharger normalement).
func (d *Download) torrentAction() string {
	if d.mod == nil || d.mod.toTorrent == nil {
		return ""
	}
	d.mu.Lock()
	choice := d.torrent
	d.mu.Unlock()
	switch choice {
	case "send":
		return "send"
	case "download":
		return ""
	}
	switch d.mod.cfg().TorrentLinks {
	case TorrentLinksSend:
		return "send"
	case TorrentLinksDownload:
		return ""
	}
	return "ask"
}

// sendTorrent lit le .torrent en mémoire (rien n'est écrit sur le disque) et le passe au module
// torrent. Renvoie errSent si c'est fait.
func (d *Download) sendTorrent(ctx context.Context, u, name string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return fail(KindLink, "adresse invalide : %v", err)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail(KindNetwork, "serveur injoignable : %v", err)
	}
	defer resp.Body.Close()
	if err := statusErr(resp); err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fail(KindNetwork, "le serveur a répondu %s", resp.Status)
	}
	if ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); isHTML(ct) {
		return fail(KindLink, "le lien renvoie une page web (HTML) et non un fichier .torrent")
	}
	meta, err := io.ReadAll(io.LimitReader(resp.Body, maxTorrentBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fail(KindNetwork, "lecture du fichier .torrent : %v", err)
	}
	if len(meta) > maxTorrentBytes {
		return fail(KindLink, "fichier .torrent trop gros")
	}
	id, exists, err := d.mod.toTorrent("", meta)
	if err != nil {
		return fail(KindLink, "module torrent : %v", err)
	}
	d.mu.Lock()
	d.name, d.torrentID, d.size = name, id, int64(len(meta))
	if exists {
		d.notice = "Ce torrent était déjà dans la liste des torrents"
	}
	d.mu.Unlock()
	d.logf(lvInfo, 0, "Fichier torrent envoyé au module torrent (empreinte %s)", id)
	return errSent
}

// sentNote : notification « envoyé aux torrents » ; un clic mène au torrent, onglet Torrents.
func (d *Download) sentNote() {
	d.mu.Lock()
	name, id, notice := d.name, d.torrentID, d.notice
	d.mu.Unlock()
	d.logf(lvInfo, 0, "Envoyé au module torrent")
	if d.mod == nil {
		return
	}
	body := name
	if notice != "" {
		body += " — " + notice
	}
	d.mod.notifyNote(core.Note{Kind: notifyTorrent, ID: id, Tab: "torrents", Title: "Envoyé aux torrents", Body: body})
}

// magnetName : nom affiché d'un lien magnet (paramètre dn), sinon le début de son empreinte.
func magnetName(link string) string {
	if u, err := url.Parse(link); err == nil {
		q := u.Query()
		if dn := strings.TrimSpace(q.Get("dn")); dn != "" {
			return dn
		}
		if xt := q.Get("xt"); xt != "" {
			h := xt[strings.LastIndex(xt, ":")+1:]
			return "magnet " + h[:min(len(h), 12)]
		}
	}
	return "magnet"
}

// sendMagnet passe le lien magnet du téléchargement d au module torrent : état sent, ou error.
func (m *Module) sendMagnet(d *Download) {
	id, exists, err := m.toTorrent(d.url, nil)
	d.mu.Lock()
	if err != nil {
		d.state, d.err, d.kind = Failed, "module torrent : "+err.Error(), KindLink
	} else {
		d.state, d.torrentID, d.finished = Sent, id, time.Now()
		if exists {
			d.notice = "Ce torrent était déjà dans la liste des torrents"
		}
	}
	d.mu.Unlock()
	if err != nil {
		d.logf(lvError, 0, "Lien magnet refusé par le module torrent : %v", err)
		d.notify("error", "Échec : "+d.name, err.Error())
	} else {
		d.sentNote()
	}
	m.markDirty()
	m.requestSave()
}

// checkLink : lien http(s), ou magnet si le module torrent est branché.
func (m *Module) checkLink(raw string) (string, error) {
	if isMagnet(raw) {
		if m.toTorrent == nil {
			return "", fmt.Errorf("lien magnet : le module torrent n'est pas démarré")
		}
		return strings.TrimSpace(raw), nil
	}
	return checkURL(raw)
}
