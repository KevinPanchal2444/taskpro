#!/usr/bin/env bash
# Installs the image taskpro:dev with the commands of the guide, and tries what must not be possible.
# Needs Linux, Docker, curl and openssl, and the ports 18080, 18443, 18081 and 18444. Removes everything it started.
set -euo pipefail
export COMPOSE_PROJECT_NAME=taskpro-try
sudo=$([ "$(id -u)" = 0 ] || echo sudo)
source=$(cd "$(dirname "$0")/.." && pwd)
folder=$(mktemp -d)
mkdir "$folder/one" "$folder/two"
cd "$folder/one"

fail() { echo "FAULT: $*" >&2; exit 1; }
finish() {
  state=$?
  [ $state = 0 ] || docker compose logs --no-color --tail 30 || true
  docker compose -p taskpro-try --project-directory "$folder/one" down --volumes --timeout 5 || state=1
  [ ! -f "$folder/two/compose.yaml" ] || docker compose -p taskpro-try-two --project-directory "$folder/two" down --volumes --timeout 5 || state=1
  docker image rm -f taskpro:broken > /dev/null 2>&1 || true
  cd / && $sudo rm -rf "$folder"
  exit $state
}
trap finish EXIT

docker run --rm --user "$(id -u)" -v "$PWD:/out" taskpro:dev init --url https://tasks.example.com > said.txt
cat said.txt
secrets=$(sed -nE 's/^(POSTGRES_PASSWORD|OWNER_PASSWORD|TASKPRO_SECRET_KEY)=//p' db.env taskpro.env)
[ "$(wc -l <<< "$secrets")" = 3 ] || fail "init made no three secrets"
! grep -qF "$secrets" said.txt || fail "init shows a secret"
[ "$(stat -c %a taskpro.env owner.env db.env | sort -u)" = 600 ] || fail "others may read the secrets"
! docker run --rm --user "$(id -u)" -v "$PWD:/out" taskpro:dev init --url https://tasks.example.com || fail "init writes over an installation"

# What an installation has and this trial cannot: free ports 80 and 443, a published image, a name that Let's Encrypt can reach.
mkdir tls
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 2 -subj /CN=trial \
  -addext subjectAltName=DNS:tasks.example.com -keyout tls/tasks.key -out tls/tasks.crt 2> /dev/null
cp tls/tasks.crt trust.crt
$sudo chown -R 10001 tls
cat >> taskpro.env <<'END'
TASKPRO_TLS=files
TASKPRO_TLS_CERT=/tls/tasks.crt
TASKPRO_TLS_KEY=/tls/tasks.key
TASKPRO_METRICS_ADDR=:9464
END
cat > compose.override.yaml <<'END'
services:
  migrate: { image: "${IMAGE:-taskpro:dev}" }
  backup: { image: "${IMAGE:-taskpro:dev}" }
  server:
    image: "${IMAGE:-taskpro:dev}"
    ports: !override ["127.0.0.1:${PORT:-18080}:8080", "127.0.0.1:${TLS_PORT:-18443}:8443"]
    volumes: ["./tls:/tls:ro"]
END

$sudo install -d -o 10001 -m 700 backups
docker compose up -d
ask() { curl -sS --max-time 5 --cacert trust.crt --resolve "tasks.example.com:${TLS_PORT:-18443}:127.0.0.1" "$@"; }
answers() {
  for _ in $(seq 60); do
    ! ask -f "https://tasks.example.com:${TLS_PORT:-18443}/readyz" > /dev/null 2>&1 || break
    sleep 2
  done
  [ "$(ask "https://tasks.example.com:${TLS_PORT:-18443}/readyz")" = ok ]
}
answers || fail "the server is not ready"
ask https://tasks.example.com:18443/ | grep -q '<div id="root">' || fail "the web app is not in the image"

# The last command of the guide shows the address for the set-up. It makes one account, and is worth nothing afterwards.
link=$(docker compose logs server | grep /setup | grep -o 'https://tasks\.example\.com/setup#[A-Za-z0-9._-]*' | tail -n 1) || fail "the log shows no address for the set-up"
[ "$(docker compose exec -T server taskpro admin setup-link)" = "$link" ] || fail "setup-link shows another address than the log"
api=https://tasks.example.com:18443/api/v1
send() { ask -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' -d "$2" "$api/$1"; }
person='"email":"ann@example.com","password":"seven quiet harbours"'
setup="{\"token\":\"${link#*#}\",\"name\":\"Ann\",$person,\"workspace\":{\"name\":\"Example\",\"slug\":\"example\"}}"
[ "$(ask "$api/setup")" = '{"open":true}' ] || fail "the set-up is not open"
[ "$(send setup "$setup")" = 204 ] || fail "the set-up does not work"
[ "$(send setup "$setup")" = 404 ] || fail "the set-up works twice"
[ "$(ask "$api/setup")" = '{"open":false}' ] || fail "the set-up is still open"
! docker compose exec -T server taskpro admin setup-link || fail "setup-link still shows an address"
[ "$(send auth/sign-in "{$person}")" = 200 ] || fail "the first person cannot sign in"

[ "$(curl -sS http://127.0.0.1:18080/healthz)" = ok ] || fail "/healthz without encryption"
[ "$(curl -sS -o /dev/null -w '%{http_code} %{redirect_url}' http://127.0.0.1:18080/a)" = "308 https://tasks.example.com/a" ] \
  || fail "without encryption one is not sent to https"
docker compose exec -T server taskpro health
docker compose exec -T server taskpro version
# The rest of the self-check needs a name that leads here and a mail server; the backup comes below.
for check in database rights certificate files disk; do
  docker compose exec -T server taskpro doctor --only $check || fail "doctor finds a fault in a new installation: $check"
done
docker compose exec -T server wget -q -O - http://127.0.0.1:9464/metrics > measured.txt
for name in taskpro_storage_free_bytes taskpro_certificate_expires_timestamp 'taskpro_jobs_waiting{queue="now"}'; do
  grep -qF "$name " measured.txt || fail "$name is not measured"
done
[ -z "$(docker port "$(docker compose ps -q server)" 9464 2> /dev/null)" ] || fail "the measurements can be reached from outside"
for major in 18 19; do
  docker compose exec -T server "/usr/libexec/postgresql$major/pg_dump" --version | grep -F " $major." || fail "no pg_dump $major"
  docker compose exec -T server "/usr/libexec/postgresql$major/pg_restore" --version | grep -F " $major." || fail "no pg_restore $major"
done

# The database: the owner of the tables is no superuser, and the superuser is not used.
owner() { docker compose exec -T db sh -c 'PGPASSWORD=$OWNER_PASSWORD psql -h db -U taskpro_owner -d taskpro -Atc "$1"' sh "$1" 2>&1; }
[ "$(owner 'select 1')" = 1 ] || fail "the owner cannot sign in"
said=$(owner "copy (select 1) to program 'true'") && fail "the owner may start programs"
grep -F "permission denied to COPY to or from an external program" <<< "$said" || fail "$said"
used=$(docker compose exec -T db psql -U postgres -Atc "select count(*) from pg_stat_activity join pg_roles r on r.oid = usesysid where rolsuper and pid <> pg_backend_pid() and backend_type = 'client backend'")
[ "$used" = 0 ] || fail "$used connections use the superuser"

# The server does not know the owner's password.
knows() { docker inspect "$(docker compose ps -aq "$1")" | grep -qF "$(sed -n 's/^OWNER_PASSWORD=//p' db.env)"; }
knows backup || fail "the backup does not know the owner's password"
knows migrate || fail "the search for the password finds nothing at all"
! knows server || fail "the server knows the owner's password"

# The server writes only into its folders, as an ordinary user without rights.
docker compose exec -T server sh -c '
  for folder in /* /data /out /usr/local/bin /var/tmp; do
    ! touch "$folder/x" 2> /dev/null || [ "$folder" = /tmp ] || { echo "can write into $folder"; exit 1; }
  done
  touch /data/files/x /data/tls/x /tmp/x && rm /data/files/x /data/tls/x /tmp/x
  [ "$(id -u)" = 10001 ] && grep -q "^CapEff:.*0000000000000000$" /proc/self/status && grep -q "^NoNewPrivs:.*1$" /proc/self/status
' || fail "the server may do more than it needs"

# The database has no port outside, and a container beside the server does not reach it either.
db=$(docker compose ps -q db)
[ -z "$(docker port "$db")" ] || fail "the database has a port outside"
addresses=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}} {{end}}' "$db")
reaches() {
  for address in $addresses; do
    ! docker run --rm --network "${COMPOSE_PROJECT_NAME}_$1" --entrypoint nc taskpro:dev -z -w 3 "$address" 5432 || return 0
  done
  return 1
}
reaches inside || fail "the question for the database does not work at all"
! reaches outside || fail "the database can be reached from outside"

# A backup, in which the first person is already.
manifests() { $sudo find backups -name manifest.json | wc -l; }
docker compose exec -T backup taskpro backup
made=$(manifests)
[ "$made" -ge 1 ] || fail "there is no backup"
docker compose exec -T server taskpro doctor --only backup | grep -F "tried out" || fail "doctor does not know of the backup"
! docker compose run --rm -T migrate restore latest || fail "restore writes over a filled database"

# An update whose last migration fails, with the commands of the guide: the old server never stops.
mkdir "$folder/broken"
tar -C "$source" --exclude=node_modules --exclude=dist -cf - go.mod go.sum server design web deploy | tar -C "$folder/broken" -xf -
printf -- '-- +goose Up\ncreate table half (id int);\nselect 1 / 0;\n' > "$folder/broken/server/internal/db/migrations/9999_broken.sql"
docker build -q -f "$folder/broken/deploy/Dockerfile" -t taskpro:broken "$folder/broken"
server=$(docker compose ps -q server)
if said=$(IMAGE=taskpro:broken docker compose run --rm -T migrate 2>&1); then fail "the broken update succeeds"; fi
grep -F "9999" <<< "$said" | grep -F "division by zero" || fail "the update does not name its fault: $said"
[ "$(docker compose ps -q --status running server)" = "$server" ] || fail "the old server stopped"
answers || fail "the old server does not answer after a failed update"
[ "$(manifests)" = $((made + 1)) ] || fail "the update made no backup first"
docker compose up -d # the old version still starts

# Another machine: a new installation, the backups and the old taskpro.env.
cd "$folder/two"
export COMPOSE_PROJECT_NAME=taskpro-try-two PORT=18081 TLS_PORT=18444
docker run --rm --user "$(id -u)" -v "$PWD:/out" taskpro:dev init --url https://tasks.example.com
cp ../one/taskpro.env ../one/compose.override.yaml ../one/trust.crt .
$sudo cp -a ../one/backups ../one/tls .
docker compose up -d --wait db
docker compose run --rm -T migrate restore latest
docker compose up -d
answers || fail "the restored server is not ready"
api=https://tasks.example.com:18444/api/v1
[ "$(send auth/sign-in "{$person}")" = 200 ] || fail "the first person cannot sign in after the restore"

# Another secret key, with the commands of the guide.
new=$(docker compose exec -T db sh -c 'head -c 32 /dev/urandom | base64')
rotate() { docker compose run --rm -T migrate admin rotate-key <<< "$new" 2>&1; }
if said=$(rotate); then fail "the key changes while the server runs"; fi
grep -F "docker compose stop server backup" <<< "$said" || fail "$said"
docker compose stop server backup
said=$(rotate) || fail "the secret key cannot be changed: $said"
! grep -qF "$new" <<< "$said" || fail "the command shows the key"
! docker compose up -d || fail "the server starts with the old key"
docker compose logs migrate | grep -F "was replaced on" || fail "nobody is told why it does not start"
sed -i "s|^TASKPRO_SECRET_KEY=.*|TASKPRO_SECRET_KEY=$new|" taskpro.env
docker compose up -d
answers || fail "the server is not ready with the new key"
[ "$(send auth/sign-in "{$person}")" = 200 ] || fail "the first person cannot sign in with the new key"

echo "Everything as it should be."
