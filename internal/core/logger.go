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

// Journal technique de l'appli (Wails + backend) : logs/ngblays-downloader.log par défaut.
// Différent du journal de chaque téléchargement (module downloader).
//
// Log ne bloque jamais : la ligne est déposée dans une file lue par une goroutine d'écriture ;
// si la file est pleine, la ligne est perdue (et comptée). Fichier, niveau : changeables à chaud.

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

const maxLogSize = 10 << 20 // au-delà : ngblays-downloader.log devient ngblays-downloader.log.1 (une seule archive)

type Logger struct {
	level   atomic.Int32
	ch      chan string
	dropped atomic.Int64
	mu      sync.Mutex // protège path
	path    string
}

// Log est le journal technique de l'appli, utilisable depuis tous les modules.
var Log = newLogger()

func newLogger() *Logger {
	l := &Logger{ch: make(chan string, 2048)}
	l.level.Store(int32(LevelWarn))
	go l.writer()
	return l
}

// Configure change le fichier et le niveau (appelé au démarrage et à chaque changement de réglages).
func (l *Logger) Configure(path string, level Level) error {
	l.level.Store(int32(level))
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	l.mu.Lock()
	l.path = path
	l.mu.Unlock()
	return nil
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
	var open string
	var size int64
	for line := range l.ch {
		l.mu.Lock()
		path := l.path
		l.mu.Unlock()
		if path == "" {
			continue // pas encore configuré : rien n'est écrit (la file se vide)
		}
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
			if st, err := f.Stat(); err == nil {
				size = st.Size()
			}
		}
		if n := l.dropped.Swap(0); n > 0 {
			line = fmt.Sprintf("%s WARN  %d ligne(s) du journal perdue(s) (écriture trop lente)\r\n%s",
				time.Now().Format("2006-01-02 15:04:05.000"), n, line)
		}
		n, _ := f.WriteString(line)
		size += int64(n)
		if size > maxLogSize {
			f.Close()
			os.Rename(path, path+".1")
			f, open, size = nil, "", 0
		}
	}
}
