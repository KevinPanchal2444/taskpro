# Trying Taskpro with a team

For the person who sets Taskpro up for a trial and looks after it for some weeks. It covers the server and the web app. You got two files from us: `taskpro.tar`, which is the program, and the installer.

**Before you begin.** Taskpro is early, and nobody from outside has tested its security yet. Keep your old tool until the trial is over, and do not put anything in that must never be lost or seen.

1. [Install](#1-install)
2. [Switch on mail](#2-switch-on-mail)
3. [Invite people](#3-invite-people)
4. [Bring your tasks in](#4-bring-your-tasks-in)
5. [Keep backups, and try one](#5-keep-backups-and-try-one)
6. [Report a problem](#6-report-a-problem)
7. [Update](#7-update)
8. [Go back](#8-go-back)
9. [End the trial](#9-end-the-trial)

All commands from step 2 on run in the folder `taskpro` that the installer makes. If `docker` says "permission denied", put `sudo` in front.

## 1. Install

| | Linux | Windows |
|---|---|---|
| Fits when | A team works with it | You only try it, or two or three people use it |
| Needs | Docker 27 or newer with Compose 2.23.1 or newer, 2 processors, 2 GB of memory | Docker Desktop, and it must be running |
| Installer | `install.sh` | `install.ps1` |

The processor must be an ordinary one (x86-64).

**Which address?** The installer asks for it.

- **For a team,** a name of your own such as `tasks.example.com`. It must lead to this machine already, and the ports 80 and 443 must be open to the internet. Taskpro then fetches its certificate itself. If a proxy does the encryption already, or the internet cannot reach the machine, first read [Behind a proxy](../../admin/en/proxy.md) or [A certificate of your own](../../admin/en/proxy.md#a-certificate-of-your-own).
- **Only to look at it on this computer,** press Enter. Other computers cannot reach it then, and nothing is encrypted. Before you install it for the team on the same machine, [remove it](#9-end-the-trial).

Put both files into a folder that may stay, open a terminal there and start the installer. On Linux:

```sh
sh install.sh
```

On Windows:

```powershell
powershell -ExecutionPolicy Bypass -File install.ps1
```

If it cannot go on, it says `STOPPED` and what to do. Start it again afterwards. It loses nothing.

At the end it shows an address. Open it, and make your account and your workspace. Whoever has this address before you can do that in your place, so give it to nobody.

**Now copy `taskpro.env` into a second place,** such as a password manager. It holds a key that is not in the backups.

Is everything all right? This asks the server, and says below each fault what to do:

```sh
docker compose exec server taskpro doctor
```

## 2. Switch on mail

Without mail, nobody gets invitations, reminders or a link for a forgotten password. You can hand over the links yourself, but for a team that is tiresome.

Add two lines to `taskpro.env`, with an account at your mail server. Special characters in the name or password are written as `%40` for `@`, and so on.

```
TASKPRO_SMTP_URL=smtps://name:password@mail.example.com:465
TASKPRO_MAIL_FROM=taskpro@example.com
```

For port 587, write `smtp://` and `:587`. Then:

```sh
docker compose up -d
docker compose exec server taskpro doctor --only mail
```

That the mail server answers does not mean yet that mails arrive. Invite an address of your own in the next step.

## 3. Invite people

**People, Invite people.** Write the addresses and choose a role. *Member* is right for most: members work in every project that is open to the workspace. A link is good for 7 days and for one person.

If the server sends no mail, it shows you each link instead. Hand it over yourself, only to that person.

- **Somebody from outside,** who may see one project only: open the project, then **Settings, People, Invite a guest**.
- **A project that only some may see:** in the settings of the project, **Who can see the project, Private**. Owners and admins of the workspace still know its name and can join, and everybody in it sees when they do.
- **Somebody leaves:** **People**, then **Remove from workspace**. They lose access at once, and what they have done stays.
- **Somebody forgot the password, and there is no mail:**

  ```sh
  docker compose exec server taskpro admin password-link ann@example.com
  ```

Who may do what stands in [Permissions](../../admin/en/permissions.md). If no role fits, [make your own](../../admin/en/roles.md).

**On the desktop and the phone.** The web app can be installed from the browser, and then has a symbol and a window of its own. It needs the encrypted address and a connection to the server.

| | How |
|---|---|
| Chrome or Edge on a computer | The symbol at the end of the address bar, or the menu: "Install" |
| Safari on a Mac | File, "Add to Dock" |
| Chrome on Android | Menu, "Add to Home screen" |
| iPhone, iPad | Share, "Add to Home Screen" |

## 4. Bring your tasks in

**Settings, Import** takes a CSV file, for example from Trello, Asana or Excel, or reads from Jira Data Center. Owners and admins can do it.

1. Invite the people first. Tasks find their assignees by mail address.
2. Begin with one small project.
3. Look at the columns and statuses that Taskpro has recognised, and correct them.
4. **Check first** says what would happen and what does not come over. It writes nothing.
5. **Import** brings the tasks in. You can close the page meanwhile.

If you do not like the result, delete the new project and begin a **new** import. The old one remembers the deleted tasks and leaves them out.

[Moving from another tool](../../admin/en/import.md) says what is different with Jira, and what never comes over.

## 5. Keep backups, and try one

Taskpro makes a backup every night, in the folder `backups`, and keeps 14 days and 6 months. After a broken machine, up to a day of work is lost. For one right now:

```sh
docker compose exec backup taskpro backup
```

**The folder lies on the same machine as everything else.** Copy it to another machine every day. [Backup, restore, update](../../admin/en/backup.md#a-second-place) shows how, and how backups are encrypted.

**Try it once in the first two weeks,** on another machine. A backup that nobody has ever restored is only a hope. [On another machine](../../admin/en/backup.md#on-another-machine) has the steps. Sign in there and look for a task that you know.

## 6. Report a problem

Write to the address that came with the files, and say:

- what you did, what you expected, and what happened instead,
- the day and the time, and your time zone,
- the number that begins with "Request", if the page shows one,
- the version, and what the self-check says:

```sh
docker compose exec server taskpro version
docker compose exec server taskpro doctor
```

If we ask for the log, this writes the last day of it into a file:

```sh
docker compose logs --no-log-prefix --since 24h server > log.txt
```

It says which kind of request came when, and how it ended. It is not meant to hold names, addresses, titles or texts, but read it before you send it. **The log begins anew with each update,** so write the file first.

**Never send** `taskpro.env`, `owner.env`, `db.env`, a backup, an export, or a link from a mail. Somebody could get in with them, or read everything. Think of what a picture of the screen shows, too.

**Do not write about a security hole in public.** [SECURITY.md](../../../SECURITY.md) says where to.

Report at once if a text was lost or somebody saw something that they should not see.

## 7. Update

You get a new `taskpro.tar` from us. Keep the old one under another name, because you need it to go back.

Put the new file and the installer where the first ones were, beside the folder `taskpro`, and start the installer again. It asks nothing, makes a backup if the database has to change, and starts the new version. For a moment nobody can work. If the update fails, the old version goes on.

The people load the page again. The other pages speak of `docker compose pull` for this. That works only when versions are published, not with a file.

## 8. Go back

**To the state of a backup.** Everything entered since then is gone from Taskpro, so tell the people first. The names of the backups are the names of the folders in `backups`, with the time in UTC.

```sh
docker compose stop server backup
docker compose run --rm migrate restore 2027-03-01T02-30-00Z --replace
docker compose up -d
```

The database of before stays under another name, and the command shows how to remove it later.

**To the version before an update.** The same, with one line more after the first, and the backup that the update has made:

```sh
docker load -i ../taskpro-old.tar
```

## 9. End the trial

Whether you stay or not, your data belongs to you.

1. **Take everything out:** **Settings, Export, Export everything**. You get a ZIP file with the tasks, comments and files that *you* can see, as a table and as JSON. Private projects of others are not in it, so their managers export them in the settings of the project. [Taking everything out](../../admin/en/export.md) describes the file.
2. **If you stay,** there is nothing to do. Go on with it, and with your backups.
3. **If you do not stay,** this removes the program and the database. **It deletes everything that was entered, for good:**

   ```sh
   docker compose down --volumes
   ```

   Then delete the folder `taskpro`, which still holds the backups and the keys. On Linux that needs `sudo`. Think of the copies on the other machine, too.
