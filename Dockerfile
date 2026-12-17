# Image de développement et de build : Go + CLI Wails.
# Aucune valeur par défaut : toutes les variables viennent de .env via docker compose.
ARG GO_IMAGE
FROM ${GO_IMAGE}

ARG WAILS_VERSION
ARG HOST_UID
ARG HOST_GID

RUN missing=""; \
    for v in WAILS_VERSION HOST_UID HOST_GID; do eval "[ -n \"\$$v\" ]" || missing="$missing $v"; done; \
    if [ -n "$missing" ]; then echo "Build args manquants :$missing (voir exemple.env)"; exit 1; fi

# Utilisateur aux mêmes UID/GID que l'hôte : les fichiers générés t'appartiennent dans WSL
RUN (getent group "${HOST_GID}" || groupadd -g "${HOST_GID}" dev) \
 && useradd -m -u "${HOST_UID}" -g "${HOST_GID}" -s /bin/bash dev

# makensis : installateur Windows (make installer)
RUN apt-get update \
 && apt-get install -y --no-install-recommends nsis \
 && rm -rf /var/lib/apt/lists/*

USER dev
ENV GOPATH=/home/dev/go \
    GOCACHE=/home/dev/.cache/go-build \
    PATH=/home/dev/go/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

RUN go install github.com/wailsapp/wails/v2/cmd/wails@${WAILS_VERSION} \
 && mkdir -p /home/dev/go/pkg/mod /home/dev/.cache/go-build

WORKDIR /workspace
