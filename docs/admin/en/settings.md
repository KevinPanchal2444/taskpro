# Settings

They stand in `taskpro.env`, one on each line as `NAME=value`. After a change: `docker compose up -d`. If a value is wrong, or a name is unknown, the server does not start, and `docker compose logs server` names the line and what is expected.

Most installations need only the address, the key and the mail server.

What can change while the server runs, such as the shortest password or who creates workspaces, does not stand here but under [Administration](administration.md) in the browser.

## The installer has written these

| Setting | Meaning |
|---|---|
| `TASKPRO_URL` | The address as people type it, such as `https://tasks.example.com`, without a path. `http://` is allowed only for `localhost` |
| `TASKPRO_SECRET_KEY` | 32 random bytes, on which the protection of links in mails, of stored tokens and secrets, of the second step and of the accounts of the database rests. Keep it in a second place. Never change it here alone: [Another secret key](security.md#another-secret-key) |
| `TASKPRO_DB` | The database, without a name and password |
| `TASKPRO_DB_OWNER` | Stands in `owner.env`, because the server must not know it. Only `migrate` and `backup` read it |

## Mail

| Setting | If nothing is set | Meaning |
|---|---|---|
| `TASKPRO_SMTP_URL` | No mail is sent | The mail server, such as `smtps://name:password@mail.example.com:465`, or `smtp://` with port 587. Special characters in the name and password are written as `%40` for `@`, and so on. `?tls=off` at the end switches the encryption off, only after `smtp://` |
| `TASKPRO_MAIL_FROM` | – | The sender, such as `taskpro@example.com`. Needed as soon as there is a mail server |

## Encryption

| Setting | If nothing is set | Meaning |
|---|---|---|
| `TASKPRO_TLS` | `auto` | `auto` fetches a certificate, `files` takes [one of your own](proxy.md#a-certificate-of-your-own), `off` leaves it to a [proxy](proxy.md) |
| `TASKPRO_TLS_CERT`, `TASKPRO_TLS_KEY` | – | The paths of the two files, for `files` |
| `TASKPRO_ACME_EMAIL` | – | Your address for the authority that makes the certificates |
| `TASKPRO_TRUSTED_PROXIES` | None | The addresses of your proxies, separated by commas. Only they may say for whom they ask |

## Files

| Setting | If nothing is set | Meaning |
|---|---|---|
| `TASKPRO_MAX_FILE_MB` | `50` | The largest upload in megabytes, from 1 to 5000. It also holds for the files that an import brings along, but not for the archive itself |
| `TASKPRO_FILES` | `folder` | `s3` keeps the files in an [S3 storage](files.md) |
| `TASKPRO_S3_ENDPOINT`, `TASKPRO_S3_BUCKET`, `TASKPRO_S3_ACCESS_KEY`, `TASKPRO_S3_SECRET_KEY` | – | Needed for `s3` |
| `TASKPRO_S3_REGION` | `us-east-1` | The region of the storage |

## Backup

| Setting | If nothing is set | Meaning |
|---|---|---|
| `TASKPRO_BACKUP_AT` | `02:30` | The time of the [backup](backup.md) |
| `TASKPRO_BACKUP_KEEP` | `14d,6m` | How many daily and monthly ones stay |
| `TASKPRO_BACKUP_KEY` | Not encrypted | The public key with which backups are [encrypted](backup.md#encryption) |

## Everything else

| Setting | If nothing is set | Meaning |
|---|---|---|
| `TZ` | UTC | The time zone of the machine, such as `Europe/Berlin`, for the backup and the nightly cleaning |
| `TASKPRO_ALLOW_PRIVATE_NETS` | None | Networks inside your organisation that the server may ask for people, such as for a [Jira](import.md#from-jira-data-center), a [provider for single sign-on](sign-in.md#a-provider-in-your-own-network) or the [receiver of a webhook](automation.md#receivers-in-your-own-network) |
| `TASKPRO_METRICS_ADDR` | Off | Where Prometheus finds the [measurements](watching.md#measurements-for-prometheus), such as `:9464` |
| `TASKPRO_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `TASKPRO_ROLE` | `all` | `web` for a second server beside the first, which then leaves mails, reminders, imports and webhooks to that one. Nobody needs it in an ordinary installation |

## Secrets in files

Instead of a value, each setting except `TASKPRO_TLS_CERT` and `TASKPRO_TLS_KEY` can name a file that holds it, with `_FILE` behind the name: `TASKPRO_SMTP_URL_FILE=/run/secrets/smtp`. The containers must be able to read the file, and only one of the two forms may be set.
