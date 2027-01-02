# Personal data

Your organisation runs the server and decides about the data. The project behind Taskpro gets nothing. You can use this page as a base for your record of processing activities.

## What is stored, and for how long

| Data | Why | Until |
|---|---|---|
| Name, mail address, language, time zone, picture | To work together | The account is deleted |
| A hash of the password, the secret of the second step, the id at a provider | To sign in | The account is deleted, or this way to sign in is removed |
| Sessions with network address and device | So that people recognise a stranger | 30 days after the session has ended |
| Security log: sign-ins and changes of accounts, with network address and browser | To find misuse | 365 days, or as [you have set it](administration.md#settings). That a password was stopped stays until the person has a new one |
| Who changed what | History of the tasks, audit log | The task, or the workspace, is deleted for good. The network address in the audit log goes as early as the security log |
| Tasks, comments, files | The work itself | Somebody deletes them |
| Addresses of people who were invited and never came | To invite them | 90 days after the invitation has ended |

Outside your server, your mail server sees the mails, and a provider for single sign-on sees who signs in. If you have set up [webhooks](automation.md), their receivers hear what you have chosen.

## A copy of one's data

Under **Account, Profile**, everybody can press **Prepare a copy**. They get one JSON file, which only they can download, for 7 days. It holds

- the profile, the ways to sign in, and every workspace with the role and the dates
- sessions, API tokens without their secret, and the security log of the account
- the text of the person's comments
- a list of the tasks that they have made or that are assigned to them, and of the files that they have added. The files themselves are not in it. An import of theirs counts as adding, if nobody here was the author of a file.

Of comments, tasks and files it holds what the person can see at that moment. What lies in a workspace that they have left, in a private project that they cannot open any more, or in the bin is missing. The workspaces that somebody has left stand there without their name. Notifications, watched tasks and saved filters are not in it either.

If somebody asks you for more than that, look it up in the workspace, or give them an [export](export.md).

## Deleting an account

People do it themselves, under **Account, Profile, Delete account**. An administrator of the server does it for others, under **Administration, People**. Both must have entered the password a short time ago, and type the address to go on.

It happens at once, and nobody can take it back. To shut somebody out and keep the account, [deactivate it](administration.md#people) instead.

| Gone | Stays |
|---|---|
| Name and mail address. Everywhere stands “Deleted person” | Tasks, comments and files, because others work with them |
| Password, second step, connections with providers, sessions, API tokens | What others have typed, also a name in a text |
| Notifications and their settings, watched tasks, filters that were not shared | Shared filters, for everybody |
| Places in workspaces and projects, and invitations for and by the person | The history and the audit log, which now name “Deleted person” |
| Secrets for an import from another tool, and the name in the lists of imports | [Webhooks](automation.md) that the person has made, for the others |
| | Entries in the security log until their time is over, with network address and browser |

Some files go a little later. Exports and copies that the person had prepared go in the next night. The picture goes from the disk about a week later.

Two things can stand in the way:

- **A workspace needs another owner first** if the person is its only active owner and others are there. People can name one themselves. An administrator deactivates the account, and then names an owner under **Workspaces**.
- **The last administrator of the server** makes somebody else administrator first.

If nobody else is in a workspace, it is deleted together with the account. The page names it before. Nobody can restore it in the browser, and after 30 days its content is deleted for good.

## Backups and exports

- **Backups still hold a deleted account** until the last one from that time is gone. At first that takes 6 months, see [Backup](backup.md).
- **After restoring a backup** the accounts that were deleted since then are there again. Delete them again. So write down whom you delete, in a place outside Taskpro.
- **Files that others have exported** before can hold the name and the address. The server deletes its own after 7 days; nobody can reach those that were downloaded.
