# À lancer depuis WSL : make <cible>. Les cibles Go et Wails s'exécutent dans le conteneur dev
# (docker-compose.yml) par docker compose exec :
#   - conteneur déjà allumé : il est utilisé tel quel et reste allumé ;
#   - conteneur arrêté : il est démarré, puis arrêté à la fin de la commande (même après Ctrl+C).
# make ui reste au premier plan jusqu'à Ctrl+C : le conteneur tourne pendant ce temps.
# Dans le conteneur (docker compose exec dev bash), les mêmes cibles s'exécutent directement.
APP      := ngblays-downloader
BIN_DIR  := build/bin
DIST_DIR := build/dist
# Version : une seule source, info.productVersion de wails.json (X.Y.Z.W, W = numéro de build).
# Lue aussi par main.go (go:embed) et par Wails (propriétés de l'exe) ; augmentée dans chaque PR vers main.
# W augmente de 1 à chaque make build (cible build-number), pas avec make release/installer/dist :
# la CI (release.yml) construit ainsi exactement la version de wails.json.
# Lue à chaque utilisation (=, pas :=) : les recettes qui suivent build-number voient le nouveau numéro.
VERSION   = $(shell sed -n 's/.*"productVersion": *"\([^"]*\)".*/\1/p' wails.json)
SETUP     = $(DIST_DIR)/$(APP)-setup-$(VERSION).exe
PORTABLE  = $(DIST_DIR)/$(APP)-portable-$(VERSION).exe
# Installateur WebView2 de Microsoft, fourni avec Wails (embarqué dans le setup pour les Windows qui ne l'ont pas)
WEBVIEW2  = $(shell go list -m -f '{{.Dir}}' github.com/wailsapp/wails/v2)/internal/webview2runtime/MicrosoftEdgeWebview2Setup.exe
SWAGGER  := github.com/swaggo/files/v2@v2.0.2

# Cibles exécutées dans le conteneur dev
DEV_TARGETS := version-check build-number build release installer portable dist icons test vet tidy fmt ui swagger-ui

.PHONY: help clean i18n-check viz-check overlay $(DEV_TARGETS)

help:
	@echo "À lancer depuis WSL : le conteneur dev est utilisé s'il tourne, sinon démarré puis arrêté à la fin."
	@echo
	@echo "make build      : numéro de build + 1 dans wails.json, puis compile build/bin/$(APP).exe (Windows amd64, avec devtools : clic droit → Inspecter), version $(VERSION)"
	@echo "make icons      : redessine l'icône de l'appli (build/appicon.png, build/windows/icon.ico) depuis le logo"
	@echo "make i18n-check : vérifie les fichiers de langue (Node dans un conteneur jetable)"
	@echo "make viz-check  : fait tourner les visualiseurs Canvas dans tous les états (idem)"
	@echo "make installer  : exe SANS devtools (build/bin/$(APP)-release.exe) + installateur $(SETUP) (NSIS, sans droits admin)"
	@echo "make portable   : exe SANS devtools copié en $(PORTABLE)"
	@echo "make dist       : installer + portable + $(DIST_DIR)/SHA256SUMS.txt (ce que publie la release GitHub)"
	@echo "make test       : tests Go (moteur, reprise, file d'attente, API)"
	@echo "                  build, release, test et vet appliquent les correctifs de _overlay/ (voir la cible overlay)"
	@echo "make vet        : go vet pour Linux et pour Windows"
	@echo "make ui         : sert frontend/ sur le port UI_DEV_PORT (interface + backend simulé, dans un navigateur) ; Ctrl+C pour arrêter"
	@echo "make fmt        : gofmt"
	@echo "make tidy       : go mod tidy"
	@echo "make swagger-ui : recopie Swagger UI ($(SWAGGER)) dans internal/api/swaggerui"
	@echo "make clean      : supprime build/bin (exe ET données d'essai qui s'y trouvent), build/dist et build/patched"

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR) build/patched

# Contrôle des fichiers de langue (frontend/src/i18n) : Node dans un conteneur jetable, depuis WSL
# (le conteneur dev n'a pas Node). Rien n'est installé.
i18n-check:
	docker run --rm -v "$(CURDIR)":/w:ro -w /w node:26-alpine node tools/i18n-check.mjs

viz-check:
	docker run --rm -v "$(CURDIR)":/w:ro -w /w node:26-alpine node tools/viz-check.mjs

ifeq ($(wildcard /.dockerenv),)
# ---------- depuis WSL : on passe par le conteneur dev ----------

# Pseudo-terminal seulement dans un vrai terminal (sinon docker refuse : « the input device is not
# a TTY »). Avec lui, Ctrl+C arrive au programme dans le conteneur (make ui s'arrête proprement).
# stop -t 1 : le conteneur ne fait que « sleep infinity », qui ignore SIGTERM.
# Le code de sortie est celui de la commande lancée dans le conteneur.
$(DEV_TARGETS):
	@tty=-T; if [ -t 0 ] && [ -t 1 ]; then tty=; fi; \
	started=; \
	if [ -z "$$(docker compose ps -q --status running dev)" ]; then \
	  echo "→ conteneur dev arrêté : démarrage (il sera arrêté à la fin)"; \
	  docker compose up -d dev || exit 1; \
	  started=1; \
	fi; \
	trap 'if [ -n "$$started" ]; then echo "→ arrêt du conteneur dev"; docker compose stop -t 1 dev >/dev/null 2>&1; fi' EXIT; \
	trap 'exit 130' INT TERM; \
	docker compose exec $$tty dev make $@

else
# ---------- dans le conteneur ----------

# Windows exige 4 nombres (manifeste, propriétés de l'exe et du setup), chacun ≤ 65535.
version-check:
	@echo "$(VERSION)" | grep -Eq '^[0-9]{1,5}(\.[0-9]{1,5}){3}$$' \
	  || { echo "wails.json : info.productVersion « $(VERSION) » doit être de la forme X.Y.Z.W"; exit 1; }

# Numéro de build (W de info.productVersion) + 1 dans wails.json, avant chaque make build.
build-number: version-check
	@old="$(VERSION)"; \
	new=$$(echo "$$old" | awk -F. '$$4 < 65535 { printf "%s.%s.%s.%d", $$1, $$2, $$3, $$4 + 1 }'); \
	test -n "$$new" || { echo "wails.json : numéro de build déjà au maximum (65535) dans $$old"; exit 1; }; \
	sed -i 's/\("productVersion": *"\)[^"]*"/\1'"$$new"'"/' wails.json; \
	echo "→ version $$old → $$new"

# Correctifs de dépendances : seul le fichier corrigé est dans le dépôt, sous _overlay/ (« _ » :
# dossier ignoré par go build ./... et go vet ./...). make overlay copie le module d'origine dans
# $(PATCHED), y pose le fichier corrigé, et écrit un go.work qui remplace le module par cette copie ;
# build, release, test et vet passent ce go.work à Go (GOWORK). go.mod ne change pas, et un go build
# lancé à la main compile la version d'origine. (go build -overlay ne convient pas : Go refuse de
# remplacer un fichier du cache des modules.) Chaque correctif vaut pour une version précise : si
# go.mod en change, la compilation s'arrête jusqu'à ce qu'il soit revu.
# _overlay/anacrolix-torrent/ reprend l'arborescence du module : un fichier y remplace celui de même
# chemin, qui doit exister ; un fichier en *_ngblays.go est un ajout (retiré de l'overlay, il reste
# dans build/patched jusqu'à ce qu'on vide ce dossier). Correctifs d'anacrolix/torrent :
#   peer_protocol/ut-holepunch/ut-holepunch.go : décodeur ut_holepunch, qui coupait les pairs
#     libtorrent et µTorrent
#   pexconn.go : un message PEX trop rapproché (< 45 s) est ignoré au lieu de couper le pair
#   selfaddr_ngblays.go : Client.MarkSelfAddr, notre adresse publique jamais composée
#   client.go : une IP bannie (IPv4 sur 4 octets) était cherchée sous sa forme IPv6 (16 octets)
#     dans badPeerIPPort, et se reconnectait ; test : ban_ngblays_test.go (lancé par make test)
PATCHED     := build/patched
ANACROLIX_V := v1.66.2
OVERLAY_SRC := _overlay/anacrolix-torrent
GO_OVERLAY   = GOWORK=$(CURDIR)/$(PATCHED)/go.work

overlay:
	@v=$$(go list -m -f '{{.Version}}' github.com/anacrolix/torrent) || exit 1; \
	test "$$v" = "$(ANACROLIX_V)" || { echo "_overlay/anacrolix-torrent prévu pour anacrolix/torrent $(ANACROLIX_V), go.mod demande $$v : revoir le correctif, puis ANACROLIX_V dans le Makefile"; exit 1; }; \
	go mod download github.com/anacrolix/torrent || exit 1; \
	src=$$(go list -m -f '{{.Dir}}' github.com/anacrolix/torrent); \
	for f in $$(cd $(OVERLAY_SRC) && find . -type f); do \
	  case "$$f" in *_ngblays.go|*_ngblays_test.go) continue ;; esac; \
	  test -f "$$src/$$f" || { echo "fichier d'origine introuvable : $$src/$$f ($(OVERLAY_SRC)/$$f)"; exit 1; }; \
	done; \
	mkdir -p $(PATCHED)/anacrolix-torrent; \
	chmod -R u+w $(PATCHED)/anacrolix-torrent; \
	cp -rf "$$src/." $(PATCHED)/anacrolix-torrent/ && chmod -R u+w $(PATCHED)/anacrolix-torrent || exit 1; \
	cp -rf $(OVERLAY_SRC)/. $(PATCHED)/anacrolix-torrent/ || exit 1; \
	printf 'go %s\n\nuse ../..\n\nreplace github.com/anacrolix/torrent $(ANACROLIX_V) => ./anacrolix-torrent\n' \
	  "$$(go list -m -f '{{.GoVersion}}')" > $(PATCHED)/go.work

# Exe de développement : devtools de WebView2 actives (clic droit → Inspecter : console, erreurs JS).
build: build-number overlay
	$(GO_OVERLAY) wails build -platform windows/amd64 -skipbindings -trimpath -devtools -o $(APP).exe
	@echo "→ $(BIN_DIR)/$(APP).exe (avec devtools)"

# Exe distribué : sans devtools, sous un autre nom pour ne pas écraser celui de make build.
# Le setup l'installe sous le nom $(APP).exe (voir EXENAME dans le .nsi).
release: version-check overlay
	$(GO_OVERLAY) wails build -platform windows/amd64 -skipbindings -trimpath -o $(APP)-release.exe
	@echo "→ $(BIN_DIR)/$(APP)-release.exe (sans devtools)"

# Installateur Windows : packaging/windows/ngblays-downloader.nsi (installation par utilisateur, mise à jour par-dessus).
installer: release
	@command -v makensis >/dev/null || { echo "makensis absent : reconstruire l'image (depuis WSL : docker compose up -d --build dev)"; exit 1; }
	@test -f "$(WEBVIEW2)" || { echo "installateur WebView2 introuvable : $(WEBVIEW2)"; exit 1; }
	mkdir -p $(DIST_DIR)
	makensis -V2 -INPUTCHARSET UTF8 \
	  -DVERSION=$(VERSION) \
	  -DEXE=$(abspath $(BIN_DIR)/$(APP)-release.exe) \
	  -DICON=$(abspath build/windows/icon.ico) \
	  -DWEBVIEW2=$(WEBVIEW2) \
	  -DOUTFILE=$(abspath $(SETUP)) \
	  packaging/windows/ngblays-downloader.nsi
	@echo "→ $(SETUP)"

# Version portable : le même exe sans devtools, à lancer depuis n'importe quel dossier accessible en écriture.
portable: release
	mkdir -p $(DIST_DIR)
	cp $(BIN_DIR)/$(APP)-release.exe $(PORTABLE)
	@echo "→ $(PORTABLE)"

# Fichiers de la release GitHub (.github/workflows/release.yml) : setup, portable et leurs empreintes.
dist: installer portable
	cd $(DIST_DIR) && sha256sum $(notdir $(SETUP)) $(notdir $(PORTABLE)) > SHA256SUMS.txt
	@cat $(DIST_DIR)/SHA256SUMS.txt

# Icône de l'appli (exe, barre des tâches, zone de notification, installateur) : dessinée en Go
# d'après le logo de la barre de titre (tools/appicon). À relancer seulement si le logo change.
icons:
	go run ./tools/appicon

test: overlay
	$(GO_OVERLAY) go test ./internal/...
	$(GO_OVERLAY) go test -run NgBlays github.com/anacrolix/torrent

vet: overlay
	$(GO_OVERLAY) go vet ./internal/...
	$(GO_OVERLAY) GOOS=windows go vet -tags desktop,production ./...

tidy:
	go mod tidy

fmt:
	gofmt -w main.go internal tools

ui:
	@test -n "$(UI_DEV_PORT)" || { echo "UI_DEV_PORT manquant (voir .env)"; exit 1; }
	go run ./tools/uiserve -dir frontend -addr 0.0.0.0:$(UI_DEV_PORT)

# Swagger UI est embarqué dans l'exe (doc de l'API hors ligne) : seuls 2 fichiers sont copiés.
swagger-ui:
	go mod download $(SWAGGER)
	cp "$(shell go env GOMODCACHE)/$(SWAGGER)/dist/swagger-ui-bundle.js" "$(shell go env GOMODCACHE)/$(SWAGGER)/dist/swagger-ui.css" internal/api/swaggerui/
	chmod 644 internal/api/swaggerui/*

endif
