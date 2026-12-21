// Français : langue de référence. Toute clé doit exister ici ; les autres langues retombent dessus.
// Valeur : texte avec {paramètres}, ou fonction (p) => texte pour les pluriels et les accords.
// Les textes des visualiseurs et des thèmes sont dans leurs propres fichiers (champ strings / label).
const s = n => (n > 1 ? 's' : '');

export default {
  id: 'fr',
  label: 'Français',
  locale: 'fr-FR',
  strings: {
    // unités et nombres
    'u.KB': 'Ko', 'u.MB': 'Mo', 'u.GB': 'Go', 'u.MBps': 'Mo/s',
    'u.KiB': 'Kio', 'u.MiB': 'Mio', 'u.GiB': 'Gio',
    'u.pct': '{v} %', 'u.pctSuffix': ' %',

    // commun
    'common.close': 'Fermer', 'common.cancel': 'Annuler', 'common.copy': 'Copier', 'common.copied': 'Copié',
    'tab.downloads': 'Téléchargements', 'tab.settings': 'Réglages',
    'win.min': 'Réduire', 'win.max': 'Agrandir',
    'mock.badge': 'backend simulé',
    'apiErr.title': 'L\'API ne démarre pas',
    'apiErr.body': '{e} — Réglages → API, ou [forcer] dans config.ini.',
    'toast.notSaved': 'Réglage non enregistré', 'toast.actionFailed': 'Action impossible',

    // états d'un téléchargement
    'state.queued': 'En attente', 'state.probing': 'Connexion…', 'state.checking': 'Vérification du raccord…',
    'state.downloading': 'Téléchargement', 'state.verifying': 'Empreinte SHA-256…', 'state.moving': 'Déplacement…',
    'state.done': 'Terminé', 'state.error': 'Erreur', 'state.paused': 'En pause', 'state.exists': 'Déjà présent',

    // niveaux de journal
    'level.error': 'erreurs', 'level.warn': 'avertissements', 'level.info': 'informations', 'level.debug': 'détails', 'level.trace': 'trace',
    'level.error.long': 'Erreurs', 'level.warn.long': 'Avertissements', 'level.info.long': 'Informations',
    'level.debug.long': 'Détails (chaque connexion, chaque partie)', 'level.trace.long': 'Trace',

    // actions
    'act.open': 'Ouvrir', 'act.reveal': 'Afficher dans le dossier', 'act.resume': 'Continuer', 'act.pause': 'Pause',
    'act.delete': 'Supprimer…', 'act.leaveQueue': 'Sortir de la file',

    // formulaire
    'dl.placeholder': 'Colle un ou plusieurs liens http(s)… (un par ligne)',
    'dl.conn.tip': 'Connexions simultanées pour chaque téléchargement (1 à 32)', 'dl.conn.unit': 'conn.',
    'dl.parts.tip': 'Nombre de parties de chaque fichier au départ (1 à 256)', 'dl.parts.unit': 'parties',
    'dl.submit': 'Télécharger', 'dl.submitN': p => `Télécharger (${p.n})`,
    'dl.count': p => `${p.n} lien${s(p.n)}`,
    'dl.added': p => `${p.n} téléchargement${s(p.n)} ajouté${s(p.n)}`,
    'dl.testfile': 'Fichier de test',
    'dl.testfile.tip': 'Fichier virtuel de 2,4 Go servi par l\'appli elle-même : lent, instable, idéal pour voir les reprises et les partages de partie',
    'dl.testfile.noApi': 'Le fichier de test est servi par l\'API : active-la dans Réglages → API',

    // scène
    'fig.speed': 'Débit', 'fig.received': 'Reçu', 'fig.remaining': 'Restant',
    'empty.title': 'Colle un ou plusieurs liens pour commencer',
    'empty.sub': 'Ctrl+V n\'importe où dans la fenêtre : tous les liens copiés sont repris.',
    'empty.subTest': 'Ctrl+V n\'importe où dans la fenêtre, ou « Fichier de test » pour essayer sans internet.',
    'side.connections': 'Connexions', 'side.journal': 'Journal',
    'side.splitter': 'Glisser pour partager la hauteur', 'side.copyLog': 'Copier le journal',
    'side.toggle.off': 'Colonne de droite : active le panneau des connexions ou le journal dans Réglages → Affichage',
    'side.toggle.hide': 'Masquer la colonne de droite', 'side.toggle.show': 'Afficher les connexions et le journal',

    // cartes d'état
    'card.doneIn': 'Terminé en {time}',
    'card.doneStats': p => `moyenne ${p.rate} · ${p.conn} connexions · ${p.parts} parties · ${p.splits} partage${s(p.splits)} · ${p.drops} reprise${s(p.drops)}`,
    'card.paused': 'En pause · {pct} reçu',
    'card.pausedText': 'Le fichier partiel est conservé. À la reprise, le lien et le raccord sont vérifiés avant de continuer.',
    'card.exists': 'Ce fichier existe déjà',
    'card.exists.rename': 'Télécharger quand même', 'card.exists.replace': 'Remplacer le fichier', 'card.exists.show': 'Afficher',
    'card.exists.hint': '« Télécharger quand même » enregistre une copie numérotée, « nom (2) ». « Remplacer » écrase le fichier existant à la fin du téléchargement.',
    'card.queued': p => `En attente · ${p.pos}${p.pos === 1 ? 're' : 'e'} dans la file`,
    'card.queuedText': p => `${p.n} téléchargement${s(p.n)} simultané${s(p.n)} au plus (Réglages).`,
    'card.err.link': 'Le lien ne mène plus au fichier', 'card.err.disk': 'Problème d\'écriture sur le disque', 'card.err.other': 'Échec du téléchargement',
    'card.err.kept': '{pct} déjà reçus sont conservés.',
    'card.err.keptLink': '{pct} déjà reçus sont conservés : colle un nouveau lien vers le même fichier pour continuer.',
    'card.relink.ph': 'Nouveau lien vers le même fichier…', 'card.relink.submit': 'Reprendre avec ce lien',
    'card.retry': 'Réessayer', 'card.otherLink': 'Autre lien…', 'card.retryOld': 'Réessayer l\'ancien lien',

    // panneau des connexions
    'cp.none': 'Aucun téléchargement sélectionné', 'cp.done': 'Téléchargement terminé',
    'cp.sum': p => `${p.conn} conn. · ${p.parts} parties · ${p.splits} partage${s(p.splits)} · ${p.drops} reprise${s(p.drops)}`,
    'cp.retry': 'reprise {s} s', 'cp.connecting': 'connexion…', 'cp.idle': 'libre',
    'cp.tip': 'Connexion {n} · {bytes} reçus depuis le démarrage',

    // journal
    'log.sum': p => `${p.n} ligne${s(p.n)} · niveau ${p.level}`,
    'log.off': 'Journal désactivé', 'log.empty': 'Rien pour l\'instant', 'log.copied': 'Journal copié',

    // liste
    'row.missing': 'Fichier introuvable sur le disque (déplacé ou supprimé)',
    'row.open': 'Ouvrir le fichier', 'row.details': 'Détails',
    'row.removeOnly': 'Retirer de la liste', 'row.removeFile': 'Retirer et supprimer le fichier',
    'row.removePart': 'Retirer et supprimer le fichier partiel',
    'row.askDelete': 'Supprimer {name} ?',
    'row.askGoneFile': 'Retirer {name} de la liste ? <small>(le fichier n\'existe plus)</small>',
    'row.askGonePart': 'Retirer {name} de la liste ? <small>(aucun fichier partiel n\'existe plus)</small>',

    // panneau « Détails »
    'drawer.title': 'Détails', 'drawer.close': 'Fermer (Échap)',
    'f.state': 'État', 'f.warn': 'Attention', 'f.url': 'Lien', 'f.file': 'Fichier', 'f.part': 'Fichier partiel',
    'f.size': 'Taille', 'f.sizeVal': '{size} ({bytes} octets)', 'f.received': 'Reçu', 'f.speed': 'Débit', 'f.avg': 'Débit moyen',
    'f.duration': 'Durée', 'f.connections': 'Connexions', 'f.connVal': '{conn} · {parts} parties au départ',
    'f.splits': 'Partages · reprises', 'f.added': 'Ajouté le', 'f.finished': 'Terminé le', 'f.sha': 'SHA-256',
    'f.notice': 'Information', 'f.error': 'Erreur',
    'dr.copyUrl': 'Copier le lien', 'dr.copySha': 'Copier l\'empreinte',

    // ---------- Réglages ----------
    's.tab.theme': 'Thème', 's.tab.viz': 'Visualiseur', 's.tab.display': 'Affichage', 's.tab.downloads': 'Téléchargements',
    's.tab.journal': 'Journal', 's.tab.notify': 'Notifications', 's.tab.api': 'API', 's.tab.about': 'À propos',
    's.defaultsErr': 'Valeurs par défaut indisponibles : {e}',
    's.forced': 'forcé',
    's.forced.tip': 'Valeur imposée au démarrage par config.ini (section [forcer]). La modifier ici reprend la main jusqu\'au prochain démarrage.',
    's.reset': 'Par défaut', 's.reset.same': 'Déjà la valeur par défaut : ', 's.reset.to': 'Remettre : ', 's.empty': '(vide)',
    's.browse': 'Parcourir…', 's.range': '{min} à {max}', 's.pickDir': 'Choisir un dossier', 's.pickFile': 'Choisir un fichier',

    // thème
    's.custom': 'Personnalisé', 's.custom.sub': 'tes couleurs, choisies ci-dessous',
    's.color.bg': 'Fond', 's.color.accent': 'Accent', 's.color.ok': 'Succès', 's.color.err': 'Erreur',
    's.custom.conn': 'Couleur de chaque connexion', 's.custom.connN': 'Connexion {n}', 's.custom.from': 'Repartir de :',
    's.glass': 'Transparence de la fenêtre',
    's.glass.hint': 'Indépendante du thème : elle s\'applique au thème choisi ci-dessus.',
    's.glass.noBackdrop': 'Ce Windows ne propose pas les matériaux (flou, Mica) : il faut Windows 11 22H2 ou plus récent. Seul le verre net est disponible.',
    's.glass.enabled': 'Fenêtre transparente', 's.glass.enabled.sub': 'Laisse voir ce qui est derrière la fenêtre, avec l\'effet choisi.',
    's.fx.acrylic': 'Acrylique', 's.fx.acrylic.sub': 'Flou de ce qui est derrière la fenêtre (fenêtres, bureau).',
    's.fx.mica': 'Mica', 's.fx.mica.sub': 'Teinte douce du fond d\'écran, sans voir les fenêtres derrière. Le plus discret.',
    's.fx.tabbed': 'Mica alternatif', 's.fx.tabbed.sub': 'Comme Mica, avec une teinte plus marquée.',
    's.fx.clear': 'Verre net', 's.fx.clear.sub': 'Transparence sans flou : on voit nettement ce qui est derrière.',
    's.glass.opacity': 'Opacité du fond',
    's.glass.opacity.sub': 'Couleur du thème par-dessus l\'effet : plus bas, plus transparent. Le texte reste lisible jusqu\'à environ 40 %.',
    's.glass.panels': 'Panneaux translucides', 's.glass.panels.sub': 'La liste, la colonne de droite et les détails laissent aussi passer l\'effet.',
    's.glass.grain': 'Grain', 's.glass.grain.sub': 'Léger grain, comme du verre dépoli : adoucit les dégradés.',
    's.glass.rim': 'Reflet sur le bord', 's.glass.rim.sub': 'Fin liseré lumineux sur le contour de la fenêtre.',

    // affichage
    's.lang': 'Langue', 's.lang.sub': 'Langue de l\'interface. Les messages venant du moteur (erreurs, journal, notifications) restent en français.',
    's.lang.auto': 'Automatique (Windows : {name})',
    's.connPanel': 'Panneau des connexions', 's.connPanel.sub': 'Débit de chaque connexion, dans la colonne de droite.',
    's.journalPanel': 'Journal des téléchargements', 's.journalPanel.sub': 'Événements de chaque téléchargement, sous les connexions (niveau : onglet Journal).',
    's.reduceMotion': 'Animations réduites', 's.reduceMotion.sub': 'Moins de particules et pas d\'éclat final : utile sur batterie ou sur un PC sans carte graphique.',
    's.display.hint': 'Le bouton à droite des chiffres (Débit, Reçu, Restant) ouvre ou ferme la colonne de droite. Il est grisé si les deux panneaux sont désactivés.',

    // téléchargements
    's.dl.dir': 'Dossier de destination', 's.dl.dir.sub': 'Où arrivent les fichiers terminés.',
    's.dl.temp': 'Dossier temporaire', 's.dl.temp.sub': 'Fichiers partiels (.part) pendant le téléchargement. Vide : à côté du fichier final. Sur un autre disque, le fichier est copié à la fin.',
    's.dl.temp.ph': 'À côté du fichier final',
    's.dl.maxActive': 'Téléchargements simultanés', 's.dl.maxActive.sub': 'Les suivants attendent dans la file.',
    's.dl.connections': 'Connexions par téléchargement', 's.dl.connections.sub': 'Valeur proposée dans le formulaire ; modifiable pour chaque téléchargement.',
    's.dl.parts': 'Parties du fichier', 's.dl.parts.sub': 'Découpage initial. Les connexions prennent les parties dans l\'ordre, puis s\'entraident à la fin.',
    's.dl.state': 'Fichier d\'état', 's.dl.state.sub': 'Liste des téléchargements (JSON), relue au démarrage pour reprendre les fichiers inachevés.',
    's.dl.check': 'Vérification des fichiers', 's.dl.check.sub': 'Au démarrage puis à cet intervalle, vérifie que les fichiers téléchargés (et les fichiers partiels en pause) existent encore. Un fichier disparu est seulement signalé.',
    's.every.never': 'Jamais', 's.every.30s': 'Toutes les 30 s', 's.every.1m': 'Toutes les minutes', 's.every.5m': 'Toutes les 5 min', 's.every.10m': 'Toutes les 10 min',
    's.disk': 'Écriture sur le disque',
    's.dl.buffer': 'Tampon par connexion', 's.dl.buffer.sub': 'Les données reçues sont regroupées puis écrites d\'un coup : moins d\'écritures, disque plus efficace. Au-delà de 1 à 2 Mio, le gain devient négligeable.',
    's.dl.buffer.mem': 'mémoire max : {v}',
    's.dl.sync': 'Écriture forcée après', 's.dl.sync.sub': 'Volume écrit au plus avant de forcer Windows à le poser sur le disque. En cas de coupure de courant, ce volume est au pire re-téléchargé : le fichier n\'est jamais corrompu. Plus haut : moins d\'interruptions d\'écriture.',
    's.dl.syncDelay': 'Délai maximum', 's.dl.syncDelay.sub': 'Écriture forcée au plus tard après ce délai, même si le volume n\'est pas atteint. Toujours aussi à la pause et à la fin.',

    // journal
    's.journal.enabled': 'Journal activé', 's.journal.enabled.sub': 'Connexions, coupures, reprises, parties, partages, raccords, écritures forcées… Affiché sous le panneau des connexions.',
    's.journal.level': 'Niveau de détail', 's.journal.level.sub': 'Filtré à la source : un niveau bas ne coûte rien au téléchargement.',
    's.journal.dir': 'Dossier des journaux', 's.journal.dir.sub': 'Un fichier par téléchargement (&lt;id&gt;.jsonl), supprimé avec sa ligne. Plafonné à 2 Mo.',

    // notifications
    's.n.event': 'Événement', 's.n.app': 'Dans l\'appli', 's.n.system': 'Windows',
    's.n.done': 'Téléchargement terminé', 's.n.error': 'Échec (réseau, disque)', 's.n.linkDead': 'Lien mort : nouveau lien nécessaire',
    's.n.exists': 'Fichier déjà présent : décision nécessaire', 's.n.missing': 'Fichier disparu du disque',
    's.n.doubtful': 'Reprise : octets douteux re-téléchargés', 's.n.queueDone': 'Tous les téléchargements terminés',
    's.n.apiError': 'L\'API ne démarre pas (port occupé…)',
    's.n.duration': 'Durée d\'affichage dans l\'appli', 's.n.duration.sub': 'Le survol garde la notification ouverte.',
    's.n.windows': 'Notifications Windows',
    's.n.windows.hint': 'Pour afficher des notifications Windows, une appli non installée doit s\'enregistrer auprès de Windows : quelques clés dans le registre de ton compte (HKEY_CURRENT_USER, sans droits administrateur), créées au premier envoi seulement. C\'est la seule trace hors du dossier de l\'exe.',
    's.n.cleanup': 'Retirer l\'enregistrement Windows',
    's.n.cleaned': p => `${p.n} clé${s(p.n)} retirée${s(p.n)} du registre.`,
    's.n.nothing': 'Rien à retirer : aucune notification Windows n\'a encore été envoyée.',

    // API
    's.api.enabled': 'API HTTP', 's.api.enabled.sub': '{status}',
    's.api.listening': 'En écoute sur {url}', 's.api.listeningAll': p => `En écoute sur ${p.addr}, toutes les interfaces. Depuis Windows : ${p.url}. Depuis WSL ou Docker (WSL en mode NAT) : l'adresse de Windows vue par WSL, donnée par <span class="mono">ip route show default</span>.`, 's.api.off': 'Désactivée.',
    's.api.addr': 'Adresse d\'écoute', 's.api.addr.sub': '127.0.0.1 : cette machine seulement. 0.0.0.0 : aussi depuis Docker, WSL et le réseau local (pare-feu Windows au premier lancement).',
    's.api.token': 'Jeton', 's.api.token.sub': 'Exigé sur /api/* : en-tête <span class="mono">Authorization: Bearer …</span>',
    's.api.show': 'Afficher', 's.api.hide': 'Masquer', 's.api.regen': 'Régénérer',
    's.api.docs': 'Documentation Swagger', 's.api.docs.sub': '<span class="mono">/docs</span> et <span class="mono">/openapi.json</span>, générés à partir du code.{link}',
    's.api.openDocs': 'Ouvrir la documentation',

    // Dev
    's.dev.hint': 'Onglet affiché parce que config.ini contient <span class="mono">onglet_dev = true</span>. Avec <span class="mono">false</span>, ces réglages sont conservés mais plus appliqués : pas de fichier de test, journal technique limité aux avertissements et erreurs (dans le fichier par défaut).',
    's.dev.testFile': 'Fichier de test', 's.dev.testFile.sub': '<span class="mono">/dev/testfile</span> : fichier virtuel lent et instable pour essayer sans internet (bouton « Fichier de test »).',
    's.dev.log': 'Journal technique',
    's.dev.logFile': 'Fichier', 's.dev.logFile.sub': 'Messages de Wails (fenêtre, WebView2, liaisons) et du backend (démarrage, API, réglages). Archivé en .1 au-delà de 10 Mo.',
    's.dev.logLevel': 'Niveau', 's.dev.logLevel.sub': 'Trace : tout, y compris les messages internes de Wails.',

    // à propos
    's.about.app': 'Application', 's.about.version': 'Version', 's.about.mock': '(backend simulé, navigateur)',
    's.about.dir': 'Dossier de l\'appli', 's.about.open': 'Ouvrir', 's.about.settings': 'Réglages', 's.about.deploy': 'Déploiement', 's.about.forced': 'Forcés', 's.about.none': 'aucun',
    // plafond de débit
    'lim.on': 'Plafond global : {v} Mo/s — cliquer pour le retirer', 'lim.off': 'Activer le plafond global ({v} Mo/s, réglable dans Réglages → Téléchargements)',
    'lim.fig': 'max {v}',
    'dr.limit': 'Plafond pour ce téléchargement', 'dr.limit.sub': '0 : aucun (le plafond global s\'applique toujours s\'il est actif)', 'dr.limit.unit': 'Mo/s',
    's.limit': 'Plafond de débit', 's.limit.hint': 'Partagé par toutes les connexions de tous les téléchargements. Le bouton à côté des chiffres l\'active ou le retire sans perdre la valeur. Un plafond propre à un téléchargement se règle dans son panneau Détails.',
    's.dl.limitOn': 'Plafond global activé', 's.dl.limitOn.sub': 'Limite le débit total de l\'appli.',
    's.net': 'Requêtes HTTP', 's.dl.ua': 'User-Agent', 's.dl.ua.sub': 'Identité envoyée aux serveurs. Celle d\'un navigateur évite les refus (403) de certains hébergeurs.', 's.dl.limit': 'Débit maximum', 's.dl.limit.sub': 'Tous téléchargements confondus.',
    // système
    's.tab.system': 'Système',
    's.sys.tray': 'Zone de notification', 's.sys.noTray': 'Disponible seulement dans l\'appli Windows.',
    's.sys.trayOn': 'Icône à côté de l\'horloge', 's.sys.trayOn.sub': 'Clic : ouvrir la fenêtre. Clic droit : tout mettre en pause, tout reprendre, quitter. Survol : progression.',
    's.sys.closeToTray': 'Le bouton × garde l\'appli ouverte', 's.sys.closeToTray.sub': 'La fenêtre se cache dans la zone de notification et les téléchargements continuent. Pour quitter : clic droit sur l\'icône → Quitter.',
    's.sys.minToTray': 'Le bouton — cache la fenêtre', 's.sys.minToTray.sub': 'Dans la zone de notification plutôt que dans la barre des tâches.',
    's.sys.start': 'Démarrage',
    's.sys.autostart': 'Lancer avec Windows', 's.sys.autostart.sub': 'À l\'ouverture de ta session (une valeur dans le registre utilisateur, sans droits administrateur).',
    's.sys.startHidden': 'Démarrer caché', 's.sys.startHidden.sub': 'Lancée avec Windows, l\'appli reste dans la zone de notification, sans ouvrir de fenêtre.',
    's.sys.resume': 'Reprendre les téléchargements interrompus', 's.sys.resume.sub': 'À l\'ouverture, ceux qui tournaient ou attendaient à la fermeture repartent. Ceux mis en pause restent en pause.',
    's.sys.power': 'Mise en veille',
    's.sys.sleep': 'Empêcher la mise en veille pendant un téléchargement', 's.sys.sleep.sub': 'Windows peut se mettre en veille dès que tout est fini ou en pause. Les réglages d\'alimentation ne sont pas modifiés.',
    's.sys.screen': 'Garder aussi l\'écran allumé', 's.sys.screen.sub': 'Pendant un téléchargement seulement.',
    // icône de la zone de notification
    'tray.open': 'Ouvrir', 'tray.pauseAll': 'Tout mettre en pause', 'tray.resumeAll': 'Tout reprendre', 'tray.quit': 'Quitter',
    'tray.idle': 'Aucun téléchargement en cours', 'tray.one': '1 téléchargement', 'tray.many': '{n} téléchargements',
  },
};
