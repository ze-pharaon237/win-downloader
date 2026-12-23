// Passerelle vers le backend. Dans l'appli, Wails expose les méthodes Go sur window.go.<paquet>.<Struct>
// et les événements sur window.runtime. Ouverte dans un simple navigateur (make ui), l'interface
// bascule sur un backend simulé qui produit des instantanés au même format.
import { createMock } from './mock.js';

function wailsApi() {
  const go = window.go, rt = window.runtime, D = go.downloader?.Service;
  return {
    mock: false,
    info: () => go.desktop.App.Info(),
    pickFolder: (title, current) => go.desktop.App.PickFolder(title, current || ''),
    pickFile: (title, current, ext) => go.desktop.App.PickFile(title, current || '', ext),
    pickOpenFile: (title, ext) => go.desktop.App.PickOpenFile(title, ext),
    cleanupNotifications: () => go.desktop.App.CleanupNotifications(),
    // ouverture des .torrent et liens magnet: (Réglages → Torrents) : qui les ouvre, et la page Windows
    assocStatus: () => go.desktop.App.AssocStatus(),
    openDefaultApps: () => go.desktop.App.OpenDefaultApps(),
    copy: text => rt.ClipboardSetText(text),
    openURL: url => rt.BrowserOpenURL(url),
    settings: {
      get: () => go.settings.Service.Get(),
      update: s => go.settings.Service.Update(s),
      newToken: () => go.settings.Service.NewToken(),
      defaults: () => go.settings.Service.Defaults(),
    },
    downloads: {
      list: () => D.List(),
      warning: () => D.Warning(),
      start: (url, connections = 0, parts = 0) => D.Start({ url, connections, parts }),
      // plusieurs liens d'un coup, tout ou rien : renvoie les identifiants dans l'ordre des liens
      startMany: (urls, connections = 0, parts = 0) => D.StartMany({ urls, connections, parts }),
      pause: id => D.Pause(id),
      setLimit: (id, mbps) => D.SetLimit(id, mbps),
      resume: (id, url = '') => D.Resume(id, url),
      remove: (id, deleteFile = false) => D.Remove(id, deleteFile),
      reveal: id => D.Reveal(id),
      log: id => D.Log(id),
      open: id => D.Open(id),
      resolve: (id, action) => D.Resolve(id, action),
      fileExists: id => D.FileExists(id),
    },
    // Module torrent (onglet Torrents) ; ensuite, événement torrent:list.
    torrents: {
      list: () => go.torrent.Service.List(),
      // source : magnet, empreinte ou chemin d'un .torrent ; renvoie l'empreinte
      add: (source, paused = false) => go.torrent.Service.Add({ source, paused }),
      pause: id => go.torrent.Service.Pause(id),
      resume: id => go.torrent.Service.Resume(id),
      remove: (id, deleteFiles = false) => go.torrent.Service.Remove(id, deleteFiles),
      files: id => go.torrent.Service.Files(id),
      // relus par l'interface pour le torrent sélectionné, seulement quand leur panneau est visible
      peers: id => go.torrent.Service.Peers(id),
      trackers: id => go.torrent.Service.Trackers(id),
      lost: id => go.torrent.Service.Lost(id), // { total, peers } : dernières connexions fermées
      setFiles: (id, wanted) => go.torrent.Service.SetFiles(id, wanted),
      recheck: id => go.torrent.Service.Recheck(id), // revérifie les fichiers (état checking)
      reveal: id => go.torrent.Service.Reveal(id),   // explorateur sur le fichier ou le dossier du torrent
      // « Enregistrer le .torrent » : nom proposé ('' avant les métadonnées), puis écriture dans path
      torrentFileName: id => go.torrent.Service.TorrentFileName(id),
      saveTorrentFile: (id, path) => go.torrent.Service.SaveTorrentFile(id, path),
      // listes de trackers lues sur les pages des réglages (ensuite : événement torrent:trackerlists)
      trackerLists: () => go.torrent.Service.TrackerLists(),
      refreshTrackerLists: () => go.torrent.Service.RefreshTrackerLists(),
      // torrents ouverts par Windows pas encore montrés (au démarrage, puis à chaque torrent:opened)
      takeOpened: () => go.torrent.Service.TakeOpened(),
    },
    // Nouvelle version (releases GitHub) ; ensuite, événement update:changed. Réglages → À propos.
    update: go.update?.Service && {
      status: () => go.update.Service.Status(),
      check: () => go.update.Service.Check(),
      install: () => go.update.Service.Install(), // télécharge si besoin, installe, ferme et relance
    },
    // Icônes Windows (data URL PNG, ou '' : l'interface garde ses icônes par catégorie).
    icons: {
      ext: name => go.icons.Service.Ext(name),
      file: path => go.icons.Service.File(path),
      thumb: path => go.icons.Service.Thumb(path),
    },
    on: (ev, cb) => rt.EventsOn(ev, cb),
    win: {
      minimise: () => rt.WindowMinimise(),
      toggleMaximise: () => rt.WindowToggleMaximise(),
      quit: () => rt.Quit(),
      hide: () => go.desktop.App.HideWindow(),
      // fenêtre à l'écran (ni réduite ni cachée) ; les changements arrivent par l'événement win:visible
      visible: () => go.desktop.App.WindowVisible(),
      openAppDir: () => go.desktop.App.OpenAppDir(),
      // icône de la zone de notification : libellés du menu, et textes de l'info-bulle (calculée en Go)
      trayTexts: texts => go.desktop.App.SetTrayTexts(texts),
      trayTipTexts: texts => go.desktop.App.SetTrayTipTexts(texts),
      // teinte des matériaux Windows (Mica, acrylique) et des barres de défilement natives
      theme: light => (light ? rt.WindowSetLightTheme() : rt.WindowSetDarkTheme()),
    },
  };
}

// Les scripts Wails sont injectés avant le nôtre, mais on laisse une courte marge.
export async function connect() {
  for (let i = 0; i < 20; i++) {
    if (window.go?.desktop && window.runtime) return wailsApi();
    await new Promise(r => setTimeout(r, 25));
  }
  return createMock();
}
