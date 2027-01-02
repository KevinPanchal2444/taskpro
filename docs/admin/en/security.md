# Security rules

What Taskpro checks, how it stops people who guess passwords, and how fast holes in libraries are closed. All of this works without any setting. Who may do what stands in [Permissions](permissions.md) and [Roles and the audit log](roles.md), and what the project has checked in [ASVS, level 1](../../security/asvs-level-1.md).

## What input must look like

The server checks everything itself, whatever the page in the browser has checked before. It refuses what does not fit and names the field.

| Input | Rule |
|---|---|
| Mail address | One address such as `ann@example.com`, at most 254 bytes. It is stored in small letters, and a domain with other letters in its ASCII form: `münchen.example` becomes `xn--mnchen-3ya.example` |
| Name of a person | 1 to 100 characters in one line. At least one can be seen, and none changes the direction of the text |
| Name of a workspace | 1 to 80 characters in one line, with the same two rules |
| Address part of a workspace | 2 to 40 characters: small letters, digits, and single hyphens between them. Words that are pages of their own, such as `new` or `settings`, are refused |
| Password | At least 15 characters of any kind, unless you have set [another length](administration.md#sign-in). Refused: common passwords, also with digits before or behind them, simple sequences, one piece again and again, and little more than one's name, one's address or the word "taskpro". Nothing is changed or cut off |
| Time zone, language | One that the server knows |
| Role | One of those that the action allows. Nobody gives more than they have |
| Invitations | 1 to 50 addresses at once |
| Texts | A title 500 characters, a description 100,000, a comment 50,000. They are Markdown; HTML in them is shown as text, and only links to websites, mail addresses and places inside Taskpro can be pressed |
| Uploaded files | 50 MB each, unless you have set [another size](settings.md#files); a picture of a person 20 MB. What kind it is, the server finds out from the content. Some kinds of pictures are shown, everything else can only be downloaded |
| Imports | What a table, an export or a Jira says about itself is checked before it is used. The [page about imports](import.md) has the limits |
| Filters | 20 conditions with up to 100 values each |
| Pages of a list | 1 to 200 entries |
| Links from mails | Made and signed by this server, for this purpose. A new password: once, within 1 hour. A new address: once, within 24 hours. An invitation: once, within 7 days. The address for the set-up: until the set-up is complete |
| Answers of a provider for single sign-on | At most 1 MB. Signed with a key that the provider publishes, for this server, for this one sign-in, and not ended. A sign-in takes 10 minutes at most |
| Every request | JSON, without unknown fields. At most 1 MB, and 16 KB from somebody who is not signed in |
| Your settings | All are checked at the start, and a wrong or unknown one stops it |

## Limits against guessing

They are fixed in the program, and there is no setting that switches them off. A network is one IPv4 address, or the first 56 bits of an IPv6 address.

| What | Limit |
|---|---|
| Wrong passwords for one address from one network | After the 5th a wait of 1 minute. Each further wrong one doubles it, up to 15 minutes. Forgotten 24 hours after the last wrong one or the last wait |
| Wrong passwords from one network, for all addresses together | 30 in 15 minutes |
| Wrong passwords for one address in a row, from anywhere | 100. Then the password stops working |
| Wrong codes of the second step after one password | 5. Then the password is asked for again. Each also counts as a wrong password |
| Wrong codes of the second step for one account, from anywhere | 20 in a day. Then only recovery codes work until the day is over. A new password does not change this |
| From the password to the code | 10 minutes |
| "Forgot password" | 3 for one address and 20 from one network in an hour |
| Links of invitations that do not work | 20 from one network in an hour |
| Mails for one invitation after the first: sent again, or to prove the address | 3 in an hour |
| Changes of one's mail address | 5 for one person in an hour |
| Requests of one person | 600 in a minute, and 32 at the same moment |
| Searches of one person | 60 in a minute |
| Uploads and downloads of one person | 3 at the same moment; more wait |
| Open live connections of one person, such as tabs | 10 |
| Requests from one network without signing in | 600 in a minute |
| Questions to providers for [single sign-on](sign-in.md), for all people together | 16 at the same moment, 10 seconds each |

Limits on passwords, links and mails are in the database and outlive a restart. An address without an account meets the same limits and gets the same answers, so nobody learns who has one.

**How this avoids locking people out:**

- The waits hold only for the network that guesses. From any other one the person signs in as usual.
- Whoever is signed in stays signed in, whatever happens to the password.
- After 100 wrong ones in a row the password is worth nothing, also for whoever guesses it next. The person gets a mail and sets a new one with "Forgot password". Without a mail server you make the link for them:

  ```
  docker compose exec server taskpro admin password-link ann@example.com
  ```

- Somebody who knows an address can force this on purpose. From one network it takes about a day, from many networks at once it can take minutes. They do not get in, and they can do it again. If it happens, the person sets a new password as above. The list "Security" in their account shows the network addresses that the wrong tries came from. Block those in your firewall or proxy, or let only your own network or VPN reach Taskpro.
- The right password sets the count of wrong ones in a row back to zero, and so does the nightly cleaning after a day without a wrong one.

**Your part:** behind a proxy, name it in `TASKPRO_TRUSTED_PROXIES`, as [Behind a proxy](proxy.md) says. Otherwise all people look like one network and share its limits.

People see wrong tries on their account under "Security" in their account.

## Second step

With it, a password alone lets nobody in: signing in also asks for a code from an authenticator app. Everybody can switch it on under **Account**, **Security**, and gets ten recovery codes. Each of those works once, for the day on which the phone is lost. All other sessions of the account end at that moment. A provider that is connected with the account goes on letting its person in without the code. So look at the providers on the same page too.

- A code works once, and for about a minute, because clocks differ a little. So the clock of the server must be right.
- A new password does not replace the code.
- It belongs to the password. Whoever signs in through a [provider](sign-in.md) is not asked here. Demand the second step there.
- The server keeps the secret of the app encrypted with its secret key, and of the recovery codes only a fingerprint. After a restore with another secret key, codes of the app no longer work. People then sign in with a recovery code, switch the second step off and set it up again.

You can [demand it from everybody](administration.md#sign-in) who signs in with a password.

Somebody who has lost the phone and the recovery codes asks you. Be sure that it is really them. Then press **Reset second step** among the [people](administration.md#people), or on the machine:

```
docker compose exec server taskpro admin reset-totp ann@example.com
```

After that the password alone is enough. They get a mail about it.

## Another secret key

`TASKPRO_SECRET_KEY` protects the secrets that the server stores: those of providers, webhooks, second steps, and the token of an import from Jira. Change it if somebody may have seen it, for example because `taskpro.env` was in a mail. Then also change what else stands there: the password of the mail server and the keys of the S3 storage. This takes a few minutes, in which nobody can work.

1. Make a [backup](backup.md): `docker compose exec backup taskpro backup`
2. Make a new key: `docker compose exec -T db sh -c 'head -c 32 /dev/urandom | base64'`. Put it into the second place at once, such as your password manager. Without it nothing of what comes next can be used.
3. Stop everything that uses the old one, and change it. The command asks for the new key. With `-T` Docker does not write it into a log:

   ```sh
   docker compose stop server backup
   docker compose run --rm -T migrate admin rotate-key
   ```

4. In `taskpro.env`, put the new key in the place of the old one behind `TASKPRO_SECRET_KEY=`
5. `docker compose up -d`

Everything changes or nothing. If the command was interrupted, or you do not know whether it came to its end, run it again with the same new key: it says if it is done. If you forget step 4, the server does not start, and `docker compose logs migrate` says why.

- **People stay signed in,** and passwords, second steps, providers, webhooks and API tokens go on working.
- **Links from before stop working,** in mails or handed over: for a new password, for another address, invitations, and the address of the first set-up. Make those again.
- **Keep the old key for as long as you have backups from before.** To restore one of them, put the old key back into `taskpro.env` first, restore, run `docker compose run --rm migrate`, and change the key again: step 3 to 5. You may take the same new key.
- **If somebody has the old key and also a backup or the database,** they can read the secrets that it protected. Then another key is not enough: give each provider, each webhook and each token for Jira a new secret too, and let people set up their second step again.

## Holes in libraries

Every change of Taskpro is compared with the public lists of known holes, and every night the newest state is compared again. That includes the packages of the system inside Taskpro's image and inside the image of PostgreSQL. A hole in a library counts like one of our own:

| Level | Example | Repaired |
|---|---|---|
| Critical | Somebody sees foreign data or gets past the sign-in | Within 7 days |
| High | A main path does not work, and there is no way around it | Within 2 weeks |
| Medium | Something is wrong, but there is another way | With the next small version |
| Low | It hardly matters here | When there is time |

Libraries without a hole are renewed with the small versions. A new version of a library waits 7 days before it is used, unless it closes a hole.

These are goals of the project and no promise by contract. **Your part:** install new versions of Taskpro, and keep the system, Docker and the proxy up to date. How to report a hole stands in [SECURITY.md](../../../SECURITY.md).

## Holes in PostgreSQL

`compose.yaml` names one exact image of PostgreSQL, so that nothing changes without you. If a newer image closes a hole, the next version of Taskpro names that one, within the times above. If you do not want to wait:

1. Make a backup, as [Backup](backup.md) says.
2. Look up the newest version with the same first number in the [list of PostgreSQL](https://www.postgresql.org/support/security/), for example 18.8 if you have 18.7. Never take another first number here: PostgreSQL 19 cannot read the data of PostgreSQL 18.
3. In `compose.yaml`, change the line `image: postgres:…` below `db:` to `image: postgres:18.8`. Leave out what stood after the `@`, because it names the old image.
4. Run `docker compose pull db` and then `docker compose up -d`. Taskpro is away for some seconds.
5. `docker compose exec server taskpro doctor` shows the new version of PostgreSQL in its first line.
