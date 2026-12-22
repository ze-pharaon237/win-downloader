package torrent

// Ce qu'anacrolix ne donne que dans son rapport d'état texte (Client.WriteStatus) : l'état des
// annonces de chaque tracker et le chiffrement de chaque connexion. Le rapport couvre tous les
// torrents du client et prend son verrou : il n'est lu que pour les panneaux Pairs et Trackers, et
// gardé statusTTL. Format : anacrolix v1.66.2 (client.go WriteStatus, torrent.go writeStatus,
// tracker-scraper.go, peerconn.go statusFlags) ; parseStatus (status.go) lit déjà les connexions.
//
// go test -race signale une concurrence dans anacrolix v1.66.2 : WriteStatus lit le minuteur des
// annonces (client-tracker-announcer.go, writeStatus) sans son verrou. Au pire, une heure mal lue
// dans le texte (que nous n'utilisons pas) ; pas de notre côté.

import (
	"strconv"
	"strings"
	"time"
)

// trackerStatus : une ligne « Enabled trackers » du rapport :
//
//	"udp://t.example:1337/announce"  next ann: 29m50s, last ann: 200 peers
//
// « last ann » vaut « never », « N peers » ou le texte de la dernière erreur.
type trackerStatus struct {
	url   string
	peers int
	err   string
	never bool
	next  float64 // secondes ; 0 : « anytime »
}

// torrentStatus : la part d'un torrent dans le rapport.
type torrentStatus struct {
	trackers map[string]trackerStatus // par adresse
	conns    *statusSnap              // connexions, par adresse distante
}

// splitStatus découpe le rapport par torrent (ligne « Infohash: <hex> »). Chaque morceau va de
// cette ligne à la suivante : il finit par le nom et la progression du torrent suivant, que les
// lecteurs ignorent.
func splitStatus(raw string) map[string]*torrentStatus {
	out := map[string]*torrentStatus{}
	var cur string
	var b strings.Builder
	flush := func() {
		if cur != "" {
			out[cur] = parseTorrentStatus(b.String())
		}
		b.Reset()
	}
	for line := range strings.Lines(raw) {
		if h, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "Infohash: "); ok {
			flush()
			cur = strings.ToLower(strings.TrimSpace(h))
		}
		if cur != "" {
			b.WriteString(line)
		}
	}
	flush()
	return out
}

func parseTorrentStatus(raw string) *torrentStatus {
	ts := &torrentStatus{trackers: map[string]trackerStatus{}, conns: parseStatus(raw)}
	in := false
	for line := range strings.Lines(raw) {
		line = strings.TrimRight(line, "\r\n")
		if line == "Enabled trackers:" {
			in = true
			continue
		}
		if !in {
			continue
		}
		if !strings.HasPrefix(line, "    ") {
			break
		}
		if s, ok := parseTrackerLine(strings.TrimSpace(line)); ok {
			ts.trackers[s.url] = s
		}
	}
	return ts
}

func parseTrackerLine(l string) (trackerStatus, bool) {
	q, err := strconv.QuotedPrefix(l)
	if err != nil { // en-tête « URL  Extra »
		return trackerStatus{}, false
	}
	u, _ := strconv.Unquote(q)
	s := trackerStatus{url: u}
	rest := strings.TrimSpace(l[len(q):])
	next, last, ok := strings.Cut(strings.TrimPrefix(rest, "next ann: "), ", last ann: ")
	if !ok {
		return s, true
	}
	if d, err := time.ParseDuration(next); err == nil {
		s.next = d.Seconds()
	}
	switch {
	case last == "never":
		s.never = true
	case strings.HasSuffix(last, " peers"):
		if n, err := strconv.Atoi(strings.TrimSuffix(last, " peers")); err == nil {
			s.peers = n
			break
		}
		s.err = last
	default:
		s.err = last
	}
	return s, true
}

// encrypted : chiffrement d'après les drapeaux d'une connexion (« ic:Tr,U,E,v1:ic » ; E : RC4,
// e : en-tête seulement).
func encrypted(flags string) bool {
	parts := strings.Split(flags, ":")
	if len(parts) != 3 {
		return false
	}
	for f := range strings.SplitSeq(parts[1], ",") {
		if f == "E" || f == "e" {
			return true
		}
	}
	return false
}

// fileSpan : place d'un fichier dans le torrent (octets).
type fileSpan struct{ off, size int64 }

// pieceRun : pièces consécutives dans le même état (vérifiée ou non).
type pieceRun struct {
	n        int
	complete bool
}

// fileDone : octets vérifiés de chaque fichier, d'après les pièces vérifiées. Fichiers et plages
// sont dans l'ordre du torrent : un seul passage sur les deux.
func fileDone(files []fileSpan, runs []pieceRun, pieceLen, total int64) []int64 {
	out := make([]int64, len(files))
	if pieceLen <= 0 {
		return out
	}
	fi := 0
	var piece int64
	for _, r := range runs {
		begin := piece * pieceLen
		piece += int64(r.n)
		end := min(piece*pieceLen, total)
		if !r.complete || end <= begin {
			continue
		}
		for fi < len(files) && files[fi].off+files[fi].size <= begin {
			fi++
		}
		for j := fi; j < len(files) && files[j].off < end; j++ {
			lo, hi := max(begin, files[j].off), min(end, files[j].off+files[j].size)
			if hi > lo {
				out[j] += hi - lo
			}
		}
	}
	return out
}
