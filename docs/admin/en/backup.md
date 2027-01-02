# Backup, restore, update

All commands run in the folder with `compose.yaml`.

## Backup

The container `backup` makes one every night at 02:30 and once at its first start. It lies in the folder `backups`:

```
backups/
  files/01/98/0198f3c1-…        each uploaded file once
  2027-03-01T02-30-00Z/         the time in UTC
    database.dump
    manifest.json               without it the backup is not complete
```

Each installation needs a folder of its own for its backups. If the server cannot read an uploaded file, the last backup that has it stays, however old it is, and `doctor` warns.

Once a week the container loads the newest backup into an empty database beside the real one, compares it and removes it again. It compares the uploaded files with their checksums, too. Encrypted ones it cannot open, because only you have the private key. This needs as much free space as the database has. If that fails, old backups are still removed when their time is over, but the last one that could be restored stays. It fails, for example, if a superuser has added an extension such as `pg_stat_statements` to the database, because the owner of the tables may not create that again: remove it with `drop extension`. What went wrong stands in `docker compose logs backup`.

| I want | In `taskpro.env`, then `docker compose up -d` |
|---|---|
| Another time | `TASKPRO_BACKUP_AT=23:15` and the time zone, such as `TZ=Europe/Berlin`. Without `TZ` it is UTC |
| To keep more or fewer | `TASKPRO_BACKUP_KEEP=14d,6m`: the last one of each of 14 days and 6 months. All of the last 24 hours stay too, and the one before an update |
| Several a day | In `compose.yaml`, at `backup`: `command: ["backup", "--every", "6h"]` |

One right now: `docker compose exec backup taskpro backup`

**Not in the backup:** `taskpro.env`, `owner.env`, `db.env` and certificates. Keep `taskpro.env` in another place: without its secret key, links in mails stop working, and so do the stored token of an import from Jira that has not ended, the secrets of [providers for single sign-on](sign-in.md), and the codes of the [second step](security.md#second-step).

If the [uploaded files are in an S3 storage](files.md), they are not in the backup either.

If minutes matter to you and not hours, run your own PostgreSQL with continuous archiving, for example with pgBackRest or WAL-G.

### A second place

`backups` is on the same machine. If that is lost, so are they. Copy the folder to another machine every day, from there if possible, so that this machine cannot delete the copies:

```sh
rsync -a root@tasks.example.com:/root/taskpro/backups/ /srv/taskpro-backups/
```

or with [restic](https://restic.net), which encrypts and keeps older states. `restic -r sftp:backup@other.example.com:/srv/taskpro init` makes the place once, then every day:

```sh
restic -r sftp:backup@other.example.com:/srv/taskpro backup backups
```

### Encryption

1. On your own computer, not on the server, with [age](https://age-encryption.org) 1.4 or newer: `age-keygen -o key.txt`. It shows the public key, which begins with `age1pq1` and is about 2,000 letters long.
2. In `taskpro.env`: `TASKPRO_BACKUP_KEY=age1pq1…`, then `docker compose up -d`
3. Keep `key.txt` in two safe places. **Without it nobody can read the backups, not even you.**

Backups from before stay readable until their time is over. After a change of the key, keep the old one for as long as there are backups for it.

## Restore

```sh
docker compose stop server backup
docker compose run --rm migrate restore latest
docker compose up -d
```

- Instead of `latest`, the name of a folder such as `2027-03-01T02-30-00Z`.
- If the newest backup lies in the future, because a clock was wrong, `latest` refuses. Then give a name.
- If the database is not empty, add `--replace` at the end. The database of now stays under another name, and the command shows how to remove it later.
- A backup from before the [secret key was changed](security.md#another-secret-key) needs the key of that time in `taskpro.env`.
- For an encrypted backup, give the private key only for this command: `docker compose run --rm -T migrate restore latest < key.txt`

Everything is checked before anything changes. If the command refuses, the database is as it was.

Afterwards everybody signs in again. Mails, jobs and messages of [webhooks](automation.md#after-a-restore) that were waiting are dropped, because they were sent already. The command lists the API tokens that work. Revoke those again that you had revoked after the backup.

### On another machine

1. Install Taskpro there with the installer, and do not open the address that it shows at the end.
2. In the new folder `taskpro`: `docker compose stop server backup`
3. Copy the old `taskpro.env` and everything in the old `backups` into it. On Linux, then: `sudo chown -R 10001 backups`
4. Restore, with the **name** of the newest of the old backups. `latest` would be wrong: the new installation has made a backup too, and that one is newer and empty.

   ```sh
   docker compose run --rm migrate restore 2027-03-01T02-30-00Z --replace
   docker compose up -d
   ```

**Only to try the backup,** while the real server goes on: before step 4, take the line `TASKPRO_SMTP_URL` out of the copied `taskpro.env`, or both servers send reminders to everybody. If the installer was given another address than the real one, write that one behind `TASKPRO_URL=`. Afterwards, `docker compose down --volumes` in this folder removes the trial again.

## Update

```sh
docker compose pull
docker compose run --rm migrate && docker compose up -d
```

The first line loads the new version while everything runs. `migrate` makes a backup if the database must change, and changes it. If it fails, the database is as it was, `docker compose up -d` does not run, the old version keeps working, and the message names the reason.

Do not leave out the middle: `docker compose up -d` alone removes the old server before it changes the database.

**Going back** means restoring the backup from just before the update, with the older version in `compose.yaml`: `restore latest --replace`, or its name if there is a newer one. Everything entered since then is lost, so update in the evening.
