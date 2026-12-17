// uiserve sert le dossier frontend/ pour développer l'interface dans un navigateur.
// Sans Wails, l'interface bascule sur son backend simulé (frontend/src/core/mock.js).
package main

import (
	"flag"
	"log"
	"net/http"
)

func main() {
	dir := flag.String("dir", "", "dossier à servir")
	addr := flag.String("addr", "", "adresse d'écoute, ex. 0.0.0.0:5173")
	flag.Parse()
	if *dir == "" || *addr == "" {
		log.Fatal("usage : uiserve -dir frontend -addr 0.0.0.0:5173")
	}
	fs := http.FileServer(http.Dir(*dir))
	log.Printf("interface : http://localhost%s (backend simulé)", (*addr)[len("0.0.0.0"):])
	log.Fatal(http.ListenAndServe(*addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		fs.ServeHTTP(w, r)
	})))
}
