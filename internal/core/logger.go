package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Journal technique de l'appli (Wails + backend) : logs\app-AAAA-MM-JJ.log à côté de l'exe, un
// fichier par jour (date de la ligne), gardé LogKeepDays jours, sans taille maximale. Le dossier
// n'est pas réglable : on sait toujours où chercher. Différent du journal de chaque téléchargement
// (module downloader, dans data.db).
//
// Log ne bloque jamais : la ligne est déposée dans une file lue par une goroutine d'écriture ;
// si la file est pleine, la ligne est perdue (et comptée). Le niveau est changeable à chaud.

type Level int32

const (
	LevelTrace Level = iota
	LevelDebug
	LevelInfo
	LevelWarn
	LevelError
)

var levelNames = []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR"}

// ParseLevel : trace, debug, info, warn, error.
func ParseLevel(s string) (Level, bool) {
	for i, n := range levelNames {
		if strings.EqualFold(n, s) || (s == "warning" && i == int(LevelWarn)) {
			return Level(i), true
		}
	}
	return LevelInfo, false
}

// LogKeepDays : un journal plus ancien est supprimé (au démarrage, puis à chaque changement de jour).
const LogKeepDays = 60

type Logger struct {
	level   atomic.Int32
	ch      chan string
	dropped atomic.Int64
	mu      sync.Mutex // protège dir
	dir     string
}

// Log est le journal technique de l'appli, utilisable depuis tous les modules.
var Log = newLogger()

func newLogger() *Logger {
	l := &Logger{ch: make(chan string, 2048)}
	l.level.Store(int32(LevelWarn))
	go l.writer()
	return l
}

// Configure : dossier des journaux (logs\ à côté de l'exe) et niveau. Appelé au démarrage, puis à
// chaque changement de niveau.
func (l *Logger) Configure(dir string, level Level) error {
	l.level.Store(int32(level))
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	l.mu.Lock()
	l.dir = dir
	l.mu.Unlock()
	return nil
}

// LogFileName : journal technique du jour day (AAAA-MM-JJ).
func LogFileName(day string) string { return "app-" + day + ".log" }

// PruneLogs supprime les journaux de plus de LogKeepDays jours dans dir : app-AAAA-MM-JJ.log d'après
// leur nom, les autres fichiers .log ou .jsonl (anciennes versions, journal du moteur) d'après leur
// date de modification. Les -etat.txt du journal du moteur suivent leur .jsonl.
func PruneLogs(dir string, now time.Time) {
	limit := now.AddDate(0, 0, -LogKeepDays)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			continue
		}
		var when time.Time
		if day, ok := strings.CutPrefix(name, "app-"); ok && strings.HasSuffix(day, ".log") {
			when, _ = time.ParseInLocation("2006-01-02", strings.TrimSuffix(day, ".log"), time.Local)
		}
		if when.IsZero() {
			if !strings.Contains(name, ".log") && !strings.HasSuffix(name, ".jsonl") && !strings.HasSuffix(name, "-etat.txt") {
				continue
			}
			info, err := e.Info()
			if err != nil {
				continue
			}
			when = info.ModTime()
		}
		if when.Before(limit) {
			os.Remove(filepath.Join(dir, name))
		}
	}
}

func (l *Logger) Enabled(lv Level) bool { return int32(lv) >= l.level.Load() }

func (l *Logger) Logf(lv Level, format string, a ...any) {
	if !l.Enabled(lv) {
		return
	}
	msg := format
	if len(a) > 0 {
		msg = fmt.Sprintf(format, a...)
	}
	line := time.Now().Format("2006-01-02 15:04:05.000") + " " + fmt.Sprintf("%-5s", levelNames[lv]) + " " + msg + "\r\n"
	select {
	case l.ch <- line:
	default:
		l.dropped.Add(1)
	}
}

func (l *Logger) Debugf(f string, a ...any) { l.Logf(LevelDebug, f, a...) }
func (l *Logger) Infof(f string, a ...any)  { l.Logf(LevelInfo, f, a...) }
func (l *Logger) Warnf(f string, a ...any)  { l.Logf(LevelWarn, f, a...) }
func (l *Logger) Errorf(f string, a ...any) { l.Logf(LevelError, f, a...) }

// Interface logger.Logger de Wails : ses messages internes arrivent ici, préfixés « wails ».
func (l *Logger) Print(m string)   { l.Logf(LevelInfo, "wails : %s", m) }
func (l *Logger) Trace(m string)   { l.Logf(LevelTrace, "wails : %s", m) }
func (l *Logger) Debug(m string)   { l.Logf(LevelDebug, "wails : %s", m) }
func (l *Logger) Info(m string)    { l.Logf(LevelInfo, "wails : %s", m) }
func (l *Logger) Warning(m string) { l.Logf(LevelWarn, "wails : %s", m) }
func (l *Logger) Error(m string)   { l.Logf(LevelError, "wails : %s", m) }
func (l *Logger) Fatal(m string)   { l.Logf(LevelError, "wails (fatal) : %s", m); l.Flush() }

// Flush laisse le temps d'écrire les dernières lignes (fermeture de l'appli).
func (l *Logger) Flush() {
	for i := 0; i < 50 && len(l.ch) > 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
}

func (l *Logger) writer() {
	var f *os.File
	var open string // chemin du fichier ouvert
	for line := range l.ch {
		l.mu.Lock()
		dir := l.dir
		l.mu.Unlock()
		if dir == "" {
			continue // pas encore configuré : rien n'est écrit (la file se vide)
		}
		day := line[:10] // date de la ligne : une ligne écrite juste après minuit reste dans son jour
		path := filepath.Join(dir, LogFileName(day))
		if path != open || f == nil {
			if f != nil {
				f.Close()
			}
			var err error
			f, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
			if err != nil {
				f, open = nil, ""
				continue
			}
			open = path
			PruneLogs(dir, time.Now())
		}
		if n := l.dropped.Swap(0); n > 0 {
			line = fmt.Sprintf("%s WARN  %d ligne(s) du journal perdue(s) (écriture trop lente)\r\n%s",
				time.Now().Format("2006-01-02 15:04:05.000"), n, line)
		}
		f.WriteString(line)
	}
}
