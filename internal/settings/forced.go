package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

// Valeurs forcées par config.ini, section [forcer] : « api.addr = 127.0.0.1:8788 ».
//
//   - Au démarrage, elles remplacent celles de settings.json dans les valeurs appliquées,
//     sans modifier le fichier.
//   - Tant qu'on ne touche pas à un réglage forcé, enregistrer les réglages réécrit dans le
//     fichier la valeur d'origine (pas la valeur forcée).
//   - Si on modifie un réglage forcé dans l'appli, la nouvelle valeur est enregistrée et
//     appliquée : le forçage tombe jusqu'au prochain démarrage.
//
// Les chemins sont ceux du JSON (insensibles à la casse) ; seules les valeurs simples
// (texte, nombre, oui/non) sont forçables.

func applyForced(s Settings, force map[string]string) (Settings, map[string]any, error) {
	forced := map[string]any{}
	if len(force) == 0 {
		return s.clone(), forced, nil
	}
	m := toMap(s)
	var errs []error
	for path, raw := range force {
		parent, key, canon, ok := lookup(m, path)
		if !ok {
			errs = append(errs, fmt.Errorf("%s : réglage inconnu", path))
			continue
		}
		v, err := convert(parent[key], raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s : %w", path, err))
			continue
		}
		parent[key], forced[canon] = v, v
	}
	if err := errors.Join(errs...); err != nil {
		return s, nil, err
	}
	out, err := fromMap(m)
	return out, forced, err
}

// keepForced : à partir des nouvelles valeurs n, calcule ce qu'il faut écrire dans le fichier
// (valeur d'origine pour les réglages forcés non modifiés) et les forçages encore actifs.
func keepForced(file, n Settings, forced map[string]any) (Settings, map[string]any) {
	if len(forced) == 0 {
		return n.clone(), forced
	}
	nm, fm := toMap(n), toMap(file)
	still := map[string]any{}
	for path, fv := range forced {
		p, k, _, ok := lookup(nm, path)
		fp, fk, _, fok := lookup(fm, path)
		if !ok || !fok {
			continue
		}
		if reflect.DeepEqual(p[k], fv) { // pas touché : le fichier garde sa valeur
			p[k] = fp[fk]
			still[path] = fv
		}
	}
	out, err := fromMap(nm)
	if err != nil {
		return n.clone(), map[string]any{}
	}
	return out, still
}

func toMap(s Settings) map[string]any {
	b, _ := json.Marshal(s)
	var m map[string]any
	json.Unmarshal(b, &m)
	return m
}

func fromMap(m map[string]any) (Settings, error) {
	b, _ := json.Marshal(m)
	var s Settings
	err := json.Unmarshal(b, &s)
	return s, err
}

// lookup suit un chemin « a.b.c » ; renvoie l'objet parent, la clé exacte et le chemin canonique.
func lookup(m map[string]any, path string) (map[string]any, string, string, bool) {
	parts := strings.Split(path, ".")
	cur, canon := m, make([]string, 0, len(parts))
	for i, p := range parts {
		key, found := "", false
		for k := range cur {
			if strings.EqualFold(k, strings.TrimSpace(p)) {
				key, found = k, true
				break
			}
		}
		if !found {
			return nil, "", "", false
		}
		canon = append(canon, key)
		if i == len(parts)-1 {
			return cur, key, strings.Join(canon, "."), true
		}
		next, ok := cur[key].(map[string]any)
		if !ok {
			return nil, "", "", false
		}
		cur = next
	}
	return nil, "", "", false
}

func convert(old any, raw string) (any, error) {
	switch old.(type) {
	case bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return nil, fmt.Errorf("true ou false attendu (%q)", raw)
		}
		return b, nil
	case float64:
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("nombre attendu (%q)", raw)
		}
		return f, nil
	case string:
		return raw, nil
	}
	return nil, errors.New("réglage non forçable (liste ou groupe de réglages)")
}
