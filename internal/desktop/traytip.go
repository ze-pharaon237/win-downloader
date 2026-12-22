package desktop

import (
	"strconv"
	"strings"
)

// TrayTipTexts : textes de l'info-bulle de l'icône, dans la langue de l'interface, envoyés par
// celle-ci (App.SetTrayTipTexts). L'info-bulle est calculée en Go : la page peut être suspendue.
type TrayTipTexts struct {
	Idle    string `json:"idle"`    // « Aucun téléchargement en cours »
	One     string `json:"one"`     // « 1 téléchargement »
	Many    string `json:"many"`    // « {n} téléchargements »
	Pct     string `json:"pct"`     // « {v} % »
	Rate    string `json:"rate"`    // unité de débit : « Mo/s »
	Decimal string `json:"decimal"` // séparateur décimal : « , » ou « . »
	Update  string `json:"update"`  // « Nouvelle version {v} disponible »
}

// Activity : téléchargements en cours (fournie par l'assemblage, main.go).
type Activity struct {
	Count    int
	Received int64
	Size     int64   // 0 : tailles inconnues
	Speed    float64 // octets/s, téléchargements en phase de téléchargement
}

// trayTip : « NgBlays - Downloader\n2 téléchargements · 45 % · 31,2 Mo/s », suivi de
// « Nouvelle version 2.1.0.3 disponible » si upd (nouvelle version connue) n'est pas vide.
func trayTip(name string, t TrayTipTexts, a Activity, upd string) string {
	s := name + "\n" + activityTip(t, a)
	if upd != "" && t.Update != "" {
		s += "\n" + strings.ReplaceAll(t.Update, "{v}", upd)
	}
	return s
}

func activityTip(t TrayTipTexts, a Activity) string {
	if a.Count == 0 {
		return t.Idle
	}
	s := t.One
	if a.Count > 1 {
		s = strings.ReplaceAll(t.Many, "{n}", strconv.Itoa(a.Count))
	}
	if a.Size > 0 {
		s += " · " + strings.ReplaceAll(t.Pct, "{v}", strconv.FormatInt(a.Received*100/a.Size, 10))
	}
	rate := strconv.FormatFloat(a.Speed/1e6, 'f', 1, 64)
	if t.Decimal != "" {
		rate = strings.Replace(rate, ".", t.Decimal, 1)
	}
	return s + " · " + rate + " " + t.Rate
}
