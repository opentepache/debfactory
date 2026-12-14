#!/bin/sh
# Crea el repositorio bare $2 con el contenido de $1 en un commit determinista
# (mismo autor, fecha y mensaje): el commit es siempre el que fija Cargo.lock.
set -eu
src=$1 dst=$2
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp -r "$src/." "$tmp/"
export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=OpenTepache GIT_AUTHOR_EMAIL=debfactory@opentepache.invalid
export GIT_COMMITTER_NAME=OpenTepache GIT_COMMITTER_EMAIL=debfactory@opentepache.invalid
export GIT_AUTHOR_DATE=2026-01-01T00:00:00Z GIT_COMMITTER_DATE=2026-01-01T00:00:00Z
git -C "$tmp" init -q -b main
git -C "$tmp" add -A
git -C "$tmp" commit -q -m "hello-git 0.1.0"
git clone -q --bare "$tmp" "$dst"
git -C "$dst" rev-parse HEAD
