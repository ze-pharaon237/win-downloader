package torrent

import (
	"encoding/hex"
	"net/netip"
	"testing"

	utHolepunch "github.com/anacrolix/torrent/peer_protocol/ut-holepunch"
)

// Décodeur ut_holepunch corrigé par _overlay/anacrolix-torrent (appliqué par make test, make build…) :
// messages réels de l'essai CarX du 2026-12-21. Sans le correctif, les connect de 8 octets sont refusés.
func TestHolepunchDecoder(t *testing.T) {
	for _, c := range []struct {
		name, hex string
		typ       utHolepunch.MsgType
		addr      string
		code      utHolepunch.ErrCode
	}{
		{"connect de qBittorrent 5.1.4, sans err_code", "01006216416f7b4b", utHolepunch.Connect, "98.22.65.111:31563", 0},
		{"error de qBittorrent 5.3.1", "0200dfb2d2c21ae100000002", utHolepunch.Error, "223.178.210.194:6881", 2},
		{"connect de Gopeed (anacrolix), avec err_code", "0100a5a579de36ab00000000", utHolepunch.Connect, "165.165.121.222:13995", 0},
		{"connect IPv6 sans err_code", "0101200100000000000000000000000000011ae1", utHolepunch.Connect, "[2001::1]:6881", 0},
	} {
		b, _ := hex.DecodeString(c.hex)
		var m utHolepunch.Msg
		if err := m.UnmarshalBinary(b); err != nil {
			t.Errorf("%s : %v (correctif _overlay absent ? lancer par make test)", c.name, err)
			continue
		}
		if m.MsgType != c.typ || m.AddrPort != netip.MustParseAddrPort(c.addr) || m.ErrCode != c.code {
			t.Errorf("%s : %+v", c.name, m)
		}
	}
	for name, h := range map[string]string{
		"vide": "", "adresse tronquée": "0100050607", "IPv6 tronquée": "01012001000000000000",
		"type d'adresse inconnu": "0102050607081ae1", "octets en trop": "0100050607081ae1000000000000",
	} {
		b, _ := hex.DecodeString(h)
		var m utHolepunch.Msg
		if m.UnmarshalBinary(b) == nil {
			t.Errorf("%s : accepté", name)
		}
	}
}
