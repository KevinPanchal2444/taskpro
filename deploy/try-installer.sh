#!/usr/bin/env bash
# Runs install.sh as somebody does who has only that file and taskpro.tar: a new installation, a second run, and what
# it must refuse. Then it follows the guide for pilots. Needs Linux, the image taskpro:dev and the ports 80 and 443.
# Removes everything it started.
set -euo pipefail
image=registry.example/taskpro:1
source=$(cd "$(dirname "$0")" && pwd)
folder=$(mktemp -d)
export COMPOSE_PROJECT_NAME=taskpro-installer
fail() {
  echo "FAULT: $*" >&2
  sudo ss -tanp 'sport = :80 or sport = :443' >&2 # once port 443 was taken here, and nobody knew by what
  exit 1
}
finish() {
  state=$?
  [ ! -f "$folder/taskpro/compose.yaml" ] || docker compose --project-directory "$folder/taskpro" down --volumes --timeout 5 || state=1
  docker rm -f taskpro-in-the-way > /dev/null 2>&1 || true
  docker run --rm --user 0 -v "$folder:/out" --entrypoint sh taskpro:dev -c 'rm -rf /out/*'
  cd / && rm -rf "$folder"
  exit $state
}
trap finish EXIT
cp "$source/install.sh" "$folder"
cd "$folder"
refuses() { # words of the reason, then the command
  words=$1; shift
  if said=$("$@" 2>&1 < /dev/null); then fail "no refusal: $words"; fi
  grep -qF -- "$words" <<< "$said" || fail "expected \"$words\", but: $said"
  [ ! -e taskpro/compose.yaml ] || fail "$words: it wrote settings"
}

docker image rm $image > /dev/null 2>&1 || true
refuses "taskpro.tar is missing" sh install.sh http://localhost
docker tag taskpro:dev $image
docker save $image -o taskpro.tar
docker image rm $image > /dev/null
refuses "No address" sh install.sh
refuses "--url: wrong value" sh install.sh http://tasks.example.com
mkdir old
for what in '26.1.0:2.40.0:Docker 26.1.0 is too old' '29.0.0:2.23.0:Docker Compose 2.23.0 is too old'; do
  IFS=: read -r docker compose words <<< "$what"
  # shellcheck disable=SC2016 # the written file reads $1
  printf '#!/bin/sh\n[ "$1" = compose ] && echo %s || echo %s\n' "$compose" "$docker" > old/docker
  chmod +x old/docker
  PATH="$folder/old:$PATH" refuses "$words" sh install.sh http://localhost
done
docker run -d --name taskpro-in-the-way -p 80:80 --entrypoint sleep taskpro:dev 300 > /dev/null
refuses "Port 80 is not free" sh install.sh http://localhost
docker rm -f taskpro-in-the-way > /dev/null

# Enter alone means: only on this machine.
said=$(echo | sh install.sh) || fail "$said"
link=$(grep -o 'http://localhost/setup#[A-Za-z0-9._-]*' <<< "$said") || fail "no address for the set-up: $said"
grep -qF "copy TASKPRO_SECRET_KEY" <<< "$said" || fail "nobody is told to keep the key: $said"
[ "$(curl -sS --max-time 5 http://localhost/readyz)" = ok ] || fail "the server is not ready"
[ "$(docker port "$(docker compose --project-directory taskpro ps -q server)")" = "8080/tcp -> 127.0.0.1:80" ] || fail "other computers can reach what is not encrypted"
# The first backup is made at the start. By hand it could fall into the same second, and would be refused.
for _ in $(seq 30); do
  ! docker compose --project-directory taskpro exec -T backup sh -c 'ls /backup/*/manifest.json' > /dev/null 2>&1 || break
  sleep 1
done
docker compose --project-directory taskpro exec -T backup sh -c 'ls /backup/*/manifest.json' || fail "it cannot write a backup"
setup="{\"token\":\"${link#*#}\",\"name\":\"Ann\",\"email\":\"ann@example.com\",\"password\":\"seven quiet harbours\",\"workspace\":{\"name\":\"Example\",\"slug\":\"example\"}}"
[ "$(curl -sS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$setup" http://localhost/api/v1/setup)" = 204 ] || fail "the set-up does not work"

# Again, as for an update: nothing is asked, nothing is lost.
before=$(sha256sum taskpro/*.env taskpro/compose.yaml)
said=$(sh install.sh < /dev/null) || fail "$said"
grep -qF "Open it in the browser: http://localhost" <<< "$said" || fail "after an update: $said"
[ "$before" = "$(sha256sum taskpro/*.env taskpro/compose.yaml)" ] || fail "an update changed the settings"
[ "$(curl -sS http://localhost/api/v1/setup)" = '{"open":false}' ] || fail "an update lost the account"

# From another folder a new installation would take the data of the old one, with passwords that do not fit.
mkdir other && cp install.sh taskpro.tar other && cd other
refuses "installed on this machine already, in $folder/taskpro" sh install.sh http://localhost

# The guide for pilots: its commands, word for word. A command that no longer stands there is a fault.
guides="$source/../docs/pilot/en/README.md $source/../docs/admin/en/backup.md"
follow() {
  # shellcheck disable=SC2086 # two files
  grep -qF -- "$1" $guides || fail "the guide has no such command: $1"
  bash -euo pipefail -c "${1//2027-03-01T02-30-00Z/${name:-}}" < /dev/null || fail "$1"
}
newest() { docker compose exec -T backup sh -c 'ls -d /backup/2*' | tail -n 1 | xargs basename; }
answers() {
  for _ in $(seq 60); do
    [ "$(curl -sS --max-time 5 http://localhost/readyz 2> /dev/null)" != ok ] || return 0
    sleep 1
  done
  fail "the server is not ready"
}
person='{"email":"ann@example.com","password":"seven quiet harbours"}'
enters() { curl -sS -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$person" http://localhost/api/v1/auth/sign-in; }

cd "$folder/taskpro"
follow 'docker compose exec server taskpro doctor'
follow 'docker compose exec server taskpro version'
follow 'docker compose exec server taskpro admin password-link ann@example.com' | grep -q 'http://localhost/' || fail "no link for a new password"
follow 'docker compose exec backup taskpro backup'
name=$(newest)
follow 'docker compose logs --no-log-prefix --since 24h server > log.txt'
grep -q '"request"' log.txt || fail "the log is empty"
! grep -qiE 'ann@|"ann' log.txt || fail "the log names people"

# Back to a backup, on the same machine.
follow 'docker compose stop server backup'
follow 'docker compose run --rm migrate restore 2027-03-01T02-30-00Z --replace'
follow 'docker compose up -d'
answers
[ "$(enters)" = 200 ] || fail "nobody can sign in after going back"

# Another machine has only the backups and taskpro.env, and the new installation makes a newer, empty backup.
mkdir "$folder/safe"
sudo cp -a backups taskpro.env "$folder/safe"
follow 'docker compose down --volumes'
docker run --rm --user 0 -v "$folder:/out" --entrypoint rm taskpro:dev -rf /out/taskpro
cd "$folder"
sh install.sh http://localhost < /dev/null > /dev/null || fail "no second installation"
cd taskpro
[ "$(enters)" != 200 ] || fail "the new machine knows the person already, so this shows nothing"
for _ in $(seq 30); do
  [ -z "$(newest)" ] || break
  sleep 1
done
[ "$(newest)" != "$name" ] || fail "the new machine has the old backup already"
follow 'docker compose stop server backup'
sudo cp -a "$folder/safe/." .
follow 'sudo chown -R 10001 backups'
follow 'docker compose run --rm migrate restore 2027-03-01T02-30-00Z --replace'
follow 'docker compose up -d'
answers
[ "$(enters)" = 200 ] || fail "nobody can sign in on the other machine"
follow 'docker compose down --volumes'
[ -z "$(docker volume ls -q --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME")" ] || fail "something stays after the end"
echo "The installer and the guide are as they should be."
