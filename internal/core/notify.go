package core

// EventNotify : un module signale un événement à l'utilisateur. Le module notify décide,
// selon les réglages, de l'afficher dans l'appli (EventToast), en notification Windows, les deux, ou rien.
const (
	EventNotify = "notify"
	EventToast  = "notify:show"
)

type Note struct {
	Kind  string `json:"kind" doc:"done, error, linkDead, exists, torrentLink, missing, doubtful, queueDone, apiError"`
	ID    string `json:"id,omitempty" doc:"Téléchargement ou torrent concerné"`
	Tab   string `json:"tab,omitempty" doc:"Onglet où le trouver : vide = Téléchargements, torrents = Torrents"`
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
}

// Toast : ce que l'interface affiche (EventToast).
type Toast struct {
	Note
	Level    string `json:"level" enum:"ok,info,warn,error"`
	Duration int    `json:"duration" doc:"Secondes"`
}
