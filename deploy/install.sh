#!/bin/sh
# Installs Taskpro on this Linux machine, or updates the installation that is there. Lies beside taskpro.tar:
#
#   sh install.sh                              asks for the address
#   sh install.sh https://tasks.example.com
#
# Everything goes into the folder "taskpro" beside this file. Running it again never loses anything.
set -eu

image=registry.example/taskpro:1
project=${COMPOSE_PROJECT_NAME:-taskpro} # compose.yaml has this name too

say() { printf '%s\n' "$@"; }
stop() { printf '\nSTOPPED: %s\n' "$*" >&2; exit 1; }
older() { [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n 1)" != "$2" ]; } # is version $1 older than $2?

here=$(cd "$(dirname "$0")" && pwd)
folder=$here/taskpro
[ ! -f "$here/taskpro.env" ] || folder=$here # it was put into the installation itself

# 1. What must be there
command -v docker > /dev/null || stop "Docker is not installed. How to get it: https://docs.docker.com/engine/install/ Then run this again."
if ! said=$(docker version --format '{{.Server.Version}}' 2>&1); then
  case $said in
    *"permission denied"*) stop "You may not use Docker. Run this again with sudo: sudo sh $0 $*" ;;
    *) stop "Docker does not run. Start it, usually with: sudo systemctl start docker
Docker says: $said" ;;
  esac
fi
! older "$said" 27 || stop "Docker $said is too old, Taskpro needs 27 or newer: https://docs.docker.com/engine/install/"
compose=$(docker compose version --short 2> /dev/null) || stop "Docker has no Compose plugin: https://docs.docker.com/compose/install/linux/"
! older "${compose#v}" 2.23.1 || stop "Docker Compose $compose is too old, Taskpro needs 2.23.1 or newer: https://docs.docker.com/compose/install/linux/"

if [ -f "$here/taskpro.tar" ]; then
  say "Loading the program ..."
  docker load -q -i "$here/taskpro.tar" > /dev/null || stop "taskpro.tar cannot be loaded. Is the file complete?"
elif ! docker image inspect $image > /dev/null 2>&1; then
  stop "taskpro.tar is missing. It must lie beside this file, in $here"
fi
version=$(docker run --rm $image version 2> /dev/null) || stop "The program does not run here. This file is for $(docker image inspect -f '{{.Architecture}}' $image), this machine is $(uname -m)."

# 2. A new installation: its settings
if [ ! -f "$folder/compose.yaml" ]; then
  if docker volume inspect "${project}_db" > /dev/null 2>&1; then
    old=$(docker ps -a --filter "label=com.docker.compose.project=$project" --format '{{.Label "com.docker.compose.project.working_dir"}}' | head -n 1)
    stop "Taskpro is installed on this machine already${old:+, in $old}. New settings would lock it out of its own data.
To update it, put install.sh and taskpro.tar into its folder and run this there."
  fi
  address=${1:-}
  if [ $# = 0 ]; then
    say "" "Under which address will people open Taskpro? For example tasks.example.com"
    say "The name must lead to this machine already. Only to try it on this machine, press Enter."
    printf 'Address: '
    read -r address || stop "No address. Give it at the end of the command: sh $0 https://tasks.example.com"
  fi
  case $address in
    '' | localhost) address=http://localhost ;;
    *://*) ;;
    *) address=https://$address ;;
  esac
  ports=80
  [ "$address" = http://localhost ] || ports="80 443"
  for port in $ports; do
    said=$(docker run --rm -p "$port:9" --entrypoint true $image 2>&1) || stop "Port $port is not free. Another program uses it, such as nginx or Apache.
This shows which one: sudo ss -tlnp | grep ':$port '
Docker says: $said"
  done
  mkdir -p "$folder"
  docker run --rm --user "$(id -u)" -v "$folder:/out" $image init --url "$address" > /dev/null || stop "The settings were not written, and nothing was started."
fi
# The program runs as user 10001. Docker makes the folder, so nobody needs sudo for it.
docker run --rm --user 0 -v "$folder:/out" --entrypoint install $image -d -o 10001 -m 700 /out/backups

# 3. Start. If the database must change, migrate makes a backup first, and an old server goes on until it has ended.
cd "$folder"
say "Starting Taskpro $version. The first time this loads the database and takes a minute or two ..."
docker compose run --rm -T migrate || stop "The database could not be brought up to date. What was running goes on. The reason stands above."
docker compose up -d || stop "It does not start. The reason stands above."
tries=0
until docker compose exec -T server taskpro health > /dev/null 2>&1; do
  tries=$((tries + 1))
  [ $tries -lt 60 ] || stop "The server does not answer. In $folder this shows why: docker compose logs server"
  sleep 2
done

# 4. What to do now
address=$(sed -n 's/^TASKPRO_URL=//p' taskpro.env)
say "" "Taskpro $version runs. Its folder is $folder"
if [ "$address" != http://localhost ]; then
  docker compose exec -T server taskpro doctor --only address || true
fi
if link=$(docker compose exec -T server taskpro admin setup-link 2> /dev/null); then
  say "" "Open this address in the browser and make your account. Give it to nobody:" "" "  $link" ""
  say "Then copy TASKPRO_SECRET_KEY from $folder/taskpro.env" "into a second place, such as a password manager. It is not in the backups."
else
  say "" "Open it in the browser: $address"
fi
