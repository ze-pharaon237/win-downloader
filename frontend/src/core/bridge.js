// Passerelle vers le backend. Dans l'appli, Wails expose les méthodes Go sur window.go.<paquet>.<Struct>
// et les événements sur window.runtime. Ouverte dans un simple navigateur (make ui), l'interface
// bascule sur un backend simulé qui produit des instantanés au même format.
import { createMock } from './mock.js';

function wailsApi() {
  const go = window.go, rt = window.runtime, D = go.downloader.Service;
  return {
    mock: false,
    info: () => go.desktop.App.Info(),
    pickFolder: (title, current) => go.desktop.App.PickFolder(title, current || ''),
    pickFile: (title, current, ext) => go.desktop.App.PickFile(title, current || '', ext),
    cleanupNotifications: () => go.desktop.App.CleanupNotifications(),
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
    if (window.go && window.go.downloader && window.runtime) return wailsApi();
    await new Promise(r => setTimeout(r, 25));
  }
  return createMock();
}
