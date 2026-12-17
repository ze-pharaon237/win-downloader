// English. Modèle pour ajouter une langue : copier ce fichier, traduire les valeurs (pas les clés),
// l'ajouter dans i18n/index.js. Une clé oubliée s'affiche en français (langue de référence).
const s = n => (n === 1 ? '' : 's');

export default {
  id: 'en',
  label: 'English',
  locale: 'en-GB',
  strings: {
    // units and numbers
    'u.KB': 'KB', 'u.MB': 'MB', 'u.GB': 'GB', 'u.MBps': 'MB/s',
    'u.KiB': 'KiB', 'u.MiB': 'MiB', 'u.GiB': 'GiB',
    'u.pct': '{v}%', 'u.pctSuffix': '%',

    // common
    'common.close': 'Close', 'common.cancel': 'Cancel', 'common.copy': 'Copy', 'common.copied': 'Copied',
    'tab.downloads': 'Downloads', 'tab.settings': 'Settings',
    'win.min': 'Minimise', 'win.max': 'Maximise',
    'mock.badge': 'simulated backend',
    'apiErr.title': 'The API does not start',
    'apiErr.body': '{e} — Settings → API, or [forcer] in config.ini.',
    'toast.notSaved': 'Setting not saved', 'toast.actionFailed': 'Action not possible',

    // download states
    'state.queued': 'Queued', 'state.probing': 'Connecting…', 'state.checking': 'Checking the seam…',
    'state.downloading': 'Downloading', 'state.verifying': 'SHA-256 hash…', 'state.moving': 'Moving…',
    'state.done': 'Done', 'state.error': 'Error', 'state.paused': 'Paused', 'state.exists': 'Already there',

    // log levels
    'level.error': 'errors', 'level.warn': 'warnings', 'level.info': 'info', 'level.debug': 'details', 'level.trace': 'trace',
    'level.error.long': 'Errors', 'level.warn.long': 'Warnings', 'level.info.long': 'Information',
    'level.debug.long': 'Details (every connection, every part)', 'level.trace.long': 'Trace',

    // actions
    'act.open': 'Open', 'act.reveal': 'Show in folder', 'act.resume': 'Resume', 'act.pause': 'Pause',
    'act.delete': 'Delete…', 'act.leaveQueue': 'Remove from queue',

    // form
    'dl.placeholder': 'Paste one or more http(s) links… (one per line)',
    'dl.conn.tip': 'Simultaneous connections for each download (1 to 32)', 'dl.conn.unit': 'conn.',
    'dl.parts.tip': 'Number of parts per file at the start (1 to 256)', 'dl.parts.unit': 'parts',
    'dl.submit': 'Download', 'dl.submitN': p => `Download (${p.n})`,
    'dl.count': p => `${p.n} link${s(p.n)}`,
    'dl.added': p => `${p.n} download${s(p.n)} added`,
    'dl.testfile': 'Test file',
    'dl.testfile.tip': 'A virtual 2.4 GB file served by the app itself: slow and unstable, ideal to watch resumes and part splits',
    'dl.testfile.noApi': 'The test file is served by the API: enable it in Settings → API',

    // stage
    'fig.speed': 'Speed', 'fig.received': 'Received', 'fig.remaining': 'Remaining',
    'empty.title': 'Paste one or more links to start',
    'empty.sub': 'Ctrl+V anywhere in the window: every copied link is picked up.',
    'empty.subTest': 'Ctrl+V anywhere in the window, or “Test file” to try without internet.',
    'side.connections': 'Connections', 'side.journal': 'Log',
    'side.splitter': 'Drag to share the height', 'side.copyLog': 'Copy the log',
    'side.toggle.off': 'Right column: enable the connections panel or the log in Settings → Display',
    'side.toggle.hide': 'Hide the right column', 'side.toggle.show': 'Show connections and log',

    // state cards
    'card.doneIn': 'Done in {time}',
    'card.doneStats': p => `average ${p.rate} · ${p.conn} connections · ${p.parts} parts · ${p.splits} split${s(p.splits)} · ${p.drops} resume${s(p.drops)}`,
    'card.paused': 'Paused · {pct} received',
    'card.pausedText': 'The partial file is kept. On resume, the link and the seam are checked before continuing.',
    'card.exists': 'This file already exists',
    'card.exists.rename': 'Download anyway', 'card.exists.replace': 'Replace the file', 'card.exists.show': 'Show',
    'card.exists.hint': '“Download anyway” saves a numbered copy, “name (2)”. “Replace” overwrites the existing file when the download ends.',
    'card.queued': p => `Queued · ${p.pos}${p.pos % 10 === 1 && p.pos % 100 !== 11 ? 'st' : p.pos % 10 === 2 && p.pos % 100 !== 12 ? 'nd' : p.pos % 10 === 3 && p.pos % 100 !== 13 ? 'rd' : 'th'} in line`,
    'card.queuedText': p => `At most ${p.n} simultaneous download${s(p.n)} (Settings).`,
    'card.err.link': 'The link no longer leads to the file', 'card.err.disk': 'Disk write problem', 'card.err.other': 'Download failed',
    'card.err.kept': '{pct} already received is kept.',
    'card.err.keptLink': '{pct} already received is kept: paste a new link to the same file to continue.',
    'card.relink.ph': 'New link to the same file…', 'card.relink.submit': 'Resume with this link',
    'card.retry': 'Retry', 'card.otherLink': 'Other link…', 'card.retryOld': 'Retry the old link',

    // connections panel
    'cp.none': 'No download selected', 'cp.done': 'Download complete',
    'cp.sum': p => `${p.conn} conn. · ${p.parts} parts · ${p.splits} split${s(p.splits)} · ${p.drops} resume${s(p.drops)}`,
    'cp.retry': 'retry {s} s', 'cp.connecting': 'connecting…', 'cp.idle': 'idle',
    'cp.tip': 'Connection {n} · {bytes} received since start',

    // log
    'log.sum': p => `${p.n} line${s(p.n)} · level ${p.level}`,
    'log.off': 'Log disabled', 'log.empty': 'Nothing yet', 'log.copied': 'Log copied',

    // list
    'row.missing': 'File not found on disk (moved or deleted)',
    'row.open': 'Open the file', 'row.details': 'Details',
    'row.removeOnly': 'Remove from list', 'row.removeFile': 'Remove and delete the file',
    'row.removePart': 'Remove and delete the partial file',
    'row.askDelete': 'Delete {name}?',
    'row.askGoneFile': 'Remove {name} from the list? <small>(the file no longer exists)</small>',
    'row.askGonePart': 'Remove {name} from the list? <small>(no partial file exists any more)</small>',

    // details drawer
    'drawer.title': 'Details', 'drawer.close': 'Close (Esc)',
    'f.state': 'State', 'f.warn': 'Warning', 'f.url': 'Link', 'f.file': 'File', 'f.part': 'Partial file',
    'f.size': 'Size', 'f.sizeVal': '{size} ({bytes} bytes)', 'f.received': 'Received', 'f.speed': 'Speed', 'f.avg': 'Average speed',
    'f.duration': 'Duration', 'f.connections': 'Connections', 'f.connVal': '{conn} · {parts} parts at start',
    'f.splits': 'Splits · resumes', 'f.added': 'Added', 'f.finished': 'Finished', 'f.sha': 'SHA-256',
    'f.notice': 'Information', 'f.error': 'Error',
    'dr.copyUrl': 'Copy link', 'dr.copySha': 'Copy hash',

    // ---------- Settings ----------
    's.tab.theme': 'Theme', 's.tab.viz': 'Visualizer', 's.tab.display': 'Display', 's.tab.downloads': 'Downloads',
    's.tab.journal': 'Log', 's.tab.notify': 'Notifications', 's.tab.api': 'API', 's.tab.about': 'About',
    's.defaultsErr': 'Default values unavailable: {e}',
    's.forced': 'forced',
    's.forced.tip': 'Value imposed at startup by config.ini ([forcer] section). Changing it here takes over until the next startup.',
    's.reset': 'Default', 's.reset.same': 'Already the default value: ', 's.reset.to': 'Restore: ', 's.empty': '(empty)',
    's.browse': 'Browse…', 's.range': '{min} to {max}', 's.pickDir': 'Choose a folder', 's.pickFile': 'Choose a file',

    // theme
    's.custom': 'Custom', 's.custom.sub': 'your colours, picked below',
    's.color.bg': 'Background', 's.color.accent': 'Accent', 's.color.ok': 'Success', 's.color.err': 'Error',
    's.custom.conn': 'Colour of each connection', 's.custom.connN': 'Connection {n}', 's.custom.from': 'Start from:',
    's.glass': 'Window transparency',
    's.glass.hint': 'Independent of the theme: it applies to the theme chosen above.',
    's.glass.noBackdrop': 'This Windows does not offer materials (blur, Mica): Windows 11 22H2 or later is needed. Only clear glass is available.',
    's.glass.enabled': 'Transparent window', 's.glass.enabled.sub': 'Lets what is behind the window show through, with the chosen effect.',
    's.fx.acrylic': 'Acrylic', 's.fx.acrylic.sub': 'Blurs what is behind the window (windows, desktop).',
    's.fx.mica': 'Mica', 's.fx.mica.sub': 'Soft tint of the wallpaper, without seeing the windows behind. The most discreet.',
    's.fx.tabbed': 'Alternate Mica', 's.fx.tabbed.sub': 'Like Mica, with a stronger tint.',
    's.fx.clear': 'Clear glass', 's.fx.clear.sub': 'Transparency without blur: what is behind stays sharp.',
    's.glass.opacity': 'Background opacity',
    's.glass.opacity.sub': 'Theme colour over the effect: lower is more transparent. Text stays readable down to about 40%.',
    's.glass.panels': 'Translucent panels', 's.glass.panels.sub': 'The list, the right column and the details also let the effect through.',
    's.glass.grain': 'Grain', 's.glass.grain.sub': 'Light grain, like frosted glass: softens gradients.',
    's.glass.rim': 'Edge highlight', 's.glass.rim.sub': 'Thin bright line around the window.',

    // display
    's.lang': 'Language', 's.lang.sub': 'Language of the interface. Messages from the engine (errors, log, notifications) stay in French.',
    's.lang.auto': 'Automatic (Windows: {name})',
    's.connPanel': 'Connections panel', 's.connPanel.sub': 'Speed of each connection, in the right column.',
    's.journalPanel': 'Download log', 's.journalPanel.sub': 'Events of each download, below the connections (level: Log tab).',
    's.reduceMotion': 'Reduced motion', 's.reduceMotion.sub': 'Fewer particles and no final burst: useful on battery or on a PC without a graphics card.',
    's.display.hint': 'The button to the right of the figures (Speed, Received, Remaining) opens or closes the right column. It is greyed out when both panels are disabled.',

    // downloads
    's.dl.dir': 'Destination folder', 's.dl.dir.sub': 'Where finished files go.',
    's.dl.temp': 'Temporary folder', 's.dl.temp.sub': 'Partial files (.part) while downloading. Empty: next to the final file. On another disk, the file is copied at the end.',
    's.dl.temp.ph': 'Next to the final file',
    's.dl.maxActive': 'Simultaneous downloads', 's.dl.maxActive.sub': 'The next ones wait in the queue.',
    's.dl.connections': 'Connections per download', 's.dl.connections.sub': 'Value offered in the form; can be changed for each download.',
    's.dl.parts': 'File parts', 's.dl.parts.sub': 'Initial split. Connections take parts in order, then help each other at the end.',
    's.dl.state': 'State file', 's.dl.state.sub': 'List of downloads (JSON), read at startup to resume unfinished files.',
    's.dl.check': 'File check', 's.dl.check.sub': 'At startup and then at this interval, checks that downloaded files (and paused partial files) still exist. A missing file is only flagged.',
    's.every.never': 'Never', 's.every.30s': 'Every 30 s', 's.every.1m': 'Every minute', 's.every.5m': 'Every 5 min', 's.every.10m': 'Every 10 min',
    's.disk': 'Writing to disk',
    's.dl.buffer': 'Buffer per connection', 's.dl.buffer.sub': 'Received data is grouped and written at once: fewer writes, a more efficient disk. Beyond 1 to 2 MiB the gain is negligible.',
    's.dl.buffer.mem': 'max memory: {v}',
    's.dl.sync': 'Forced write after', 's.dl.sync.sub': 'Most data written before Windows is forced to put it on disk. After a power cut, at worst this amount is downloaded again: the file is never corrupted. Higher: fewer write pauses.',
    's.dl.syncDelay': 'Maximum delay', 's.dl.syncDelay.sub': 'Forced write after this delay at the latest, even if the amount is not reached. Always also on pause and at the end.',

    // log
    's.journal.enabled': 'Log enabled', 's.journal.enabled.sub': 'Connections, drops, resumes, parts, splits, seams, forced writes… Shown below the connections panel.',
    's.journal.level': 'Detail level', 's.journal.level.sub': 'Filtered at the source: a low level costs the download nothing.',
    's.journal.dir': 'Log folder', 's.journal.dir.sub': 'One file per download (&lt;id&gt;.jsonl), deleted with its row. Capped at 2 MB.',

    // notifications
    's.n.event': 'Event', 's.n.app': 'In the app', 's.n.system': 'Windows',
    's.n.done': 'Download complete', 's.n.error': 'Failure (network, disk)', 's.n.linkDead': 'Dead link: a new link is needed',
    's.n.exists': 'File already there: decision needed', 's.n.missing': 'File gone from disk',
    's.n.doubtful': 'Resume: doubtful bytes downloaded again', 's.n.queueDone': 'All downloads complete',
    's.n.apiError': 'The API does not start (port in use…)',
    's.n.duration': 'Display time in the app', 's.n.duration.sub': 'Hovering keeps the notification open.',
    's.n.windows': 'Windows notifications',
    's.n.windows.hint': 'To show Windows notifications, an app that is not installed must register with Windows: a few keys in your account\'s registry (HKEY_CURRENT_USER, no administrator rights), created on the first notification only. It is the only trace outside the exe folder.',
    's.n.cleanup': 'Remove the Windows registration',
    's.n.cleaned': p => `${p.n} key${s(p.n)} removed from the registry.`,
    's.n.nothing': 'Nothing to remove: no Windows notification has been sent yet.',

    // API
    's.api.enabled': 'HTTP API', 's.api.enabled.sub': '{status}',
    's.api.listening': 'Listening on {url}', 's.api.listeningAll': p => `Listening on ${p.addr}, all interfaces. From Windows: ${p.url}. From WSL or Docker (WSL in NAT mode): the Windows address as seen from WSL, given by <span class="mono">ip route show default</span>.`, 's.api.off': 'Disabled.',
    's.api.addr': 'Listen address', 's.api.addr.sub': '127.0.0.1: this machine only. 0.0.0.0: also from Docker, WSL and the local network (Windows firewall on first launch).',
    's.api.token': 'Token', 's.api.token.sub': 'Required on /api/*: header <span class="mono">Authorization: Bearer …</span>',
    's.api.show': 'Show', 's.api.hide': 'Hide', 's.api.regen': 'Regenerate',
    's.api.docs': 'Swagger documentation', 's.api.docs.sub': '<span class="mono">/docs</span> and <span class="mono">/openapi.json</span>, generated from the code.{link}',
    's.api.openDocs': 'Open the documentation',

    // Dev
    's.dev.hint': 'Tab shown because config.ini contains <span class="mono">onglet_dev = true</span>. With <span class="mono">false</span>, these settings are kept but no longer applied: no test file, technical log limited to warnings and errors (in the default file).',
    's.dev.testFile': 'Test file', 's.dev.testFile.sub': '<span class="mono">/dev/testfile</span>: a slow, unstable virtual file to try without internet (“Test file” button).',
    's.dev.log': 'Technical log',
    's.dev.logFile': 'File', 's.dev.logFile.sub': 'Messages from Wails (window, WebView2, bindings) and the backend (startup, API, settings). Archived as .1 beyond 10 MB.',
    's.dev.logLevel': 'Level', 's.dev.logLevel.sub': 'Trace: everything, including Wails internal messages.',

    // about
    's.about.app': 'Application', 's.about.version': 'Version', 's.about.mock': '(simulated backend, browser)',
    's.about.dir': 'App folder', 's.about.open': 'Open', 's.about.settings': 'Settings', 's.about.deploy': 'Deployment', 's.about.forced': 'Forced', 's.about.none': 'none',
    // speed limit
    'lim.on': 'Global limit: {v} MB/s — click to remove', 'lim.off': 'Turn on the global limit ({v} MB/s, set in Settings → Downloads)',
    'lim.fig': 'max {v}',
    'dr.limit': 'Limit for this download', 'dr.limit.sub': '0: none (the global limit still applies when on)', 'dr.limit.unit': 'MB/s',
    's.limit': 'Speed limit', 's.limit.hint': 'Shared by every connection of every download. The button next to the figures turns it on or off without losing the value. A limit for a single download is set in its Details panel.',
    's.dl.limitOn': 'Global limit on', 's.dl.limitOn.sub': 'Caps the app\'s total speed.',
    's.net': 'HTTP requests', 's.dl.ua': 'User-Agent', 's.dl.ua.sub': 'Identity sent to servers. A browser one avoids refusals (403) from some hosts.', 's.dl.limit': 'Maximum speed', 's.dl.limit.sub': 'All downloads combined.',
    // system
    's.tab.system': 'System',
    's.sys.tray': 'Notification area', 's.sys.noTray': 'Only available in the Windows app.',
    's.sys.trayOn': 'Icon next to the clock', 's.sys.trayOn.sub': 'Click: open the window. Right-click: pause all, resume all, quit. Hover: progress.',
    's.sys.closeToTray': 'The × button keeps the app running', 's.sys.closeToTray.sub': 'The window hides in the notification area and downloads go on. To quit: right-click the icon → Quit.',
    's.sys.minToTray': 'The — button hides the window', 's.sys.minToTray.sub': 'In the notification area rather than the taskbar.',
    's.sys.start': 'Startup',
    's.sys.autostart': 'Start with Windows', 's.sys.autostart.sub': 'When you sign in (a value in the user registry, no administrator rights).',
    's.sys.startHidden': 'Start hidden', 's.sys.startHidden.sub': 'When started with Windows, the app stays in the notification area without opening a window.',
    's.sys.resume': 'Resume interrupted downloads', 's.sys.resume.sub': 'On launch, downloads that were running or queued at closing start again. Paused ones stay paused.',
    's.sys.power': 'Sleep',
    's.sys.sleep': 'Prevent sleep while downloading', 's.sys.sleep.sub': 'Windows can sleep again as soon as everything is finished or paused. Power settings are not changed.',
    's.sys.screen': 'Also keep the screen on', 's.sys.screen.sub': 'Only while downloading.',
    // notification area icon
    'tray.open': 'Open', 'tray.pauseAll': 'Pause all', 'tray.resumeAll': 'Resume all', 'tray.quit': 'Quit',
    'tray.idle': 'No download in progress', 'tray.active': p => p.n > 1 ? `${p.n} downloads` : '1 download',
  },
};
