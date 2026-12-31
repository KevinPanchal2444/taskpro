# Behind a proxy

If nginx, Caddy or Traefik already does the encryption on this machine, Taskpro can stand behind it.

1. In `taskpro.env`:

   ```
   TASKPRO_TLS=off
   TASKPRO_TRUSTED_PROXIES=172.19.0.1
   ```

   The second line is the address from which the proxy reaches the server. For a proxy on this machine this shows it, after the first `docker compose up -d`:

   ```
   docker network inspect -f '{{(index .IPAM.Config 0).Gateway}}' taskpro_outside
   ```

   Name this one address, not a whole network: whoever is in the list can pretend to have any address, and so get around the limits on guessing passwords. Look again after `docker compose down`, because Docker may then choose another one.

2. In `compose.yaml`, at `server`: `ports: ["127.0.0.1:8080:8080"]`. Without `127.0.0.1` everybody could go around the proxy.

3. `docker compose up -d`

4. Set up the proxy. Replace `tasks.example.com` with your name:

   | Proxy | Tested with | Example |
   |---|---|---|
   | nginx | 1.30.9 | [nginx.conf](proxies/nginx.conf) |
   | Caddy | 2.11.9 | [Caddyfile](proxies/Caddyfile) |
   | Traefik | 3.8.3 | [traefik.yaml](proxies/traefik/traefik.yaml), [taskpro.yaml](proxies/traefik/taskpro.yaml) |

If you change `TASKPRO_MAX_FILE_MB` in `taskpro.env`, the size of the largest upload (50, if nothing is set), change `client_max_body_size` in nginx too, to a little more.

Another proxy must pass requests of 60 MB, must not collect the answers of the live stream before it passes them on, and must set `Host`, `X-Forwarded-For` and `X-Forwarded-Proto`. If `Host` is another name than the one in `TASKPRO_URL`, the server answers only with status 421.

# A certificate of your own

If the internet cannot reach the machine, Taskpro cannot fetch a certificate itself. Give it one from the authority of your organisation, which the devices of your people must trust. Without a proxy:

1. Make the folder `tls` beside `compose.yaml` and put two files into it: the certificate as `tasks.crt`, with those between it and the authority behind it, and its key as `tasks.key`. On Linux, then: `sudo chown -R 10001 tls`

2. In `taskpro.env`:

   ```
   TASKPRO_TLS=files
   TASKPRO_TLS_CERT=/tls/tasks.crt
   TASKPRO_TLS_KEY=/tls/tasks.key
   ```

3. In `compose.yaml`, at `server`: `volumes: ["files:/data/files", "tls:/data/tls", "./tls:/tls:ro"]`

4. `docker compose up -d`, then `docker compose exec server taskpro doctor --only certificate`

If you replace the two files later, the server notices it by itself.
