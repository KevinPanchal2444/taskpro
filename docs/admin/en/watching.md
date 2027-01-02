# Watching the server

## Is everything all right?

In the browser: [Administration, State](administration.md#state). If there is a mail server, every administrator of the server also gets a mail when

- there has been no backup for two days,
- less than a tenth of the disk is free,
- the certificate runs out in less than 14 days.

The server looks once an hour, and the same mail comes again after three days if nothing has changed. If the server itself is down, no mail comes. For that, ask it from another machine, with [Prometheus](#measurements-for-prometheus) for example.

On the machine:

```
docker compose exec server taskpro doctor
```

It checks the installation from inside and changes nothing. If the server's container does not run, use `docker compose run --rm server doctor`.

Each line begins with `ok`, `warn` or `FAIL`. Below every line that is not `ok` stands what to do next:

```
FAIL  Mail            mail.example.com:465 refuses the password (535)
                      → Check TASKPRO_SMTP_URL, then run: taskpro doctor --only mail
```

| Line | Checks |
|---|---|
| Database | It answers and has the version that this program needs |
| Rights | The server's roles in the database have exactly the planned rights |
| Address | Taskpro answers under the address in `TASKPRO_URL`. The question comes from this machine, so also try it from a phone outside your network |
| Certificate | It is for this name and valid for at least 14 more days |
| Mail | The mail server accepts the password, and the last mail went out |
| Files | There is free space, and the server can write. With an S3 storage: the bucket works and keeps older versions |
| Disk | The database confirms a change only when it is on the disk, and does that fast enough |
| Backup | The last one is not older than 26 hours, and in the last 9 days one was restored for trial |

`taskpro doctor --only mail` makes one check. For scripts: the exit status is 0 if nothing has failed, and 1 otherwise. A warning alone gives 0.

## Measurements for Prometheus

They are off. To switch them on:

1. In `taskpro.env`: `TASKPRO_METRICS_ADDR=:9464`
2. `docker compose up -d`

They are now at `http://server:9464/metrics`, only for containers in the network `taskpro_outside`. There is no password, so do not open the port to the internet. Whoever reads them learns how much is going on, but no names, addresses or contents.

- **Prometheus in a container on this machine:** add it to the network `taskpro_outside`.
- **Prometheus on this machine without a container:** add `"127.0.0.1:9464:9464"` to `ports` of `server` in `compose.yaml`.

In the settings of Prometheus:

```yaml
rule_files: [taskpro.yaml]
scrape_configs:
  - job_name: taskpro          # the alarms look for this name
    static_configs:
      - targets: ["server:9464"]   # or 127.0.0.1:9464
```

The alarms are in [taskpro.yaml](../../../deploy/alerts/taskpro.yaml). Put the file beside the settings of Prometheus.

| Measurement | Says |
|---|---|
| `taskpro_http_requests_total` | Requests by route and status |
| `taskpro_http_request_seconds` | How long they take |
| `taskpro_requests_refused_total` | Requests refused because of somebody's limit (`too_many_requests`) or because the server has too much to do (`busy`) |
| `taskpro_db_pool_in_use`, `taskpro_db_pool_max` | Connections to the database in use, and the most there may be |
| `taskpro_db_query_seconds` | How long queries take, by name |
| `taskpro_jobs_waiting`, `taskpro_job_oldest_seconds` | Jobs that wait, and for how long the oldest one has been due |
| `taskpro_streams_open`, `taskpro_feed_delay_seconds` | Open live connections, and how late they can hear of a change |
| `taskpro_emails_failed_total` | Mails that were given up. A wrong address of a recipient counts too |
| `taskpro_webhook_failures_total` | Attempts to reach a [webhook](automation.md#webhooks) that did not succeed. The fault may be at the receiver |
| `taskpro_storage_free_bytes`, `taskpro_storage_size_bytes` | Space where the files lie |
| `taskpro_backup_last_success_timestamp` | Time of the last backup |
| `taskpro_backup_missing_files` | Files that the last backup is without, because the server has lost them or cannot read them. Should be 0 |
| `taskpro_backup_last_trial_timestamp` | When a backup was last restored for trial. Missing if that never succeeded |
| `taskpro_certificate_expires_timestamp` | End of the certificate. Missing with `TASKPRO_TLS=off` |

Those that begin with `go_`, `process_` and `promhttp_` are about the program itself.
