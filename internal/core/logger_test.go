package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneLogs(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.Local)
	old := now.AddDate(0, 0, -LogKeepDays-1)
	files := map[string]bool{ // nom → doit rester
		LogFileName("2026-12-23"): true,
		LogFileName(now.AddDate(0, 0, -LogKeepDays+1).Format("2006-01-02")): true,
		LogFileName(old.Format("2006-01-02")):                               false,
		"ngblays-downloader.log":                                            false, // ancienne version, vieux
		"ngblays-downloader.log.1":                                          true,  // ancienne version, récent
		"torrents-20261001-100000.jsonl":                                    false,
		"torrents-20261001-100000-etat.txt":                                 false,
		"notes.txt":                                                         true, // pas un journal
	}
	for name := range files {
		p := filepath.Join(dir, name)
		os.WriteFile(p, []byte("x"), 0o644)
		os.Chtimes(p, now, now)
	}
	for _, name := range []string{"ngblays-downloader.log", "torrents-20261001-100000.jsonl", "torrents-20261001-100000-etat.txt", "notes.txt"} {
		os.Chtimes(filepath.Join(dir, name), old, old)
	}
	// un app-….log garde sa date de nom, même modifié récemment
	PruneLogs(dir, now)
	for name, keep := range files {
		_, err := os.Stat(filepath.Join(dir, name))
		if got := err == nil; got != keep {
			t.Errorf("%s : gardé %v, attendu %v", name, got, keep)
		}
	}
}

func TestLogDaily(t *testing.T) {
	dir := t.TempDir()
	l := &Logger{ch: make(chan string, 16)}
	go l.writer()
	l.Configure(dir, LevelInfo)
	l.Infof("bonjour")
	yesterday := time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	l.ch <- yesterday + " 23:59:59.999 INFO  veille\r\n"
	l.Flush()
	time.Sleep(50 * time.Millisecond)
	close(l.ch)
	today := filepath.Join(dir, LogFileName(time.Now().Format("2006-01-02")))
	if b, err := os.ReadFile(today); err != nil || len(b) == 0 {
		t.Errorf("journal du jour : %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, LogFileName(yesterday))); err != nil || string(b) != yesterday+" 23:59:59.999 INFO  veille\r\n" {
		t.Errorf("ligne de la veille : %q, %v", b, err)
	}
}
