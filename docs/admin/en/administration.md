# Administration in the browser

Whoever set Taskpro up is an administrator of the server, called instance administrator. In the menu of your name you find **Administration**. Nobody else sees these pages, and an API token cannot open them.

An administrator of the server looks after accounts and the machine, not after the work: the pages show names, owners and sizes of workspaces, and nothing of what is inside.

Most changes ask for your password if you entered it more than ten minutes ago. Every change of an account or a setting stands in the **Security log**, with who made it. What you do to a workspace stands in the audit log of that workspace, where its owners and admins see it.

## State

Open this page when something is wrong. At the top stands what needs you: what is the case, what it means, and what to do. Below stands in short lines what is in order. The page looks again by itself every half minute.

**Mails do not arrive?** The line **Mail** says what the mail server answered, such as "refuses the password". **Send a test mail** sends one to your own address.

**Jobs**, beside **State**, lists what the server does in the background, as far as it has failed or still waits. Failed ones stay for seven days. **Run again** tries one once more, after you have repaired the cause.

Some things only the machine itself can tell. [Watching the server](watching.md) shows how to ask it.

## People

Everybody with an account on this server. Search for a part of the name or of the address. In the menu beside a person:

| Entry | What happens |
|---|---|
| Sign-ins and changes | The security log of this person |
| Sign out everywhere | Every browser and app asks for the sign-in again. API tokens go on working |
| Reset second step | For somebody who has lost the phone and the recovery codes. Be sure that it is really them |
| Make administrator | The person can do everything on these pages |
| Take away administration | The server keeps at least one administrator |
| Deactivate | The person is signed out at once and cannot sign in any more. API tokens and links in mails end for good, and an administrator loses that right. Tasks and comments stay |
| Activate | The person can sign in again, as an ordinary one |
| Delete account | The person is forgotten, and nobody can take it back. [What goes and what stays](privacy.md#deleting-an-account) |

**When somebody leaves your organisation, deactivate the account.** Closing it at your provider is not enough.

If the person is the only owner of a workspace, the page names that workspace first. You can deactivate the account all the same, and name another owner afterwards.

## Workspaces

Names, owners, and the number of people, tasks and bytes.

- **Restore** brings back a deleted workspace, for 30 days after it was deleted. It does not work if everybody who was in it has [deleted their account](privacy.md#deleting-an-account).
- **Name an owner** appears when a workspace has no active owner any more. You can choose only somebody who is a member already. All owners and admins of the workspace get a mail about it, also an owner whose account is deactivated.

## Sign-in

[Providers for single sign-on](sign-in.md), and three rules:

- **Shortest password:** from 8 to 64 characters, at first 15. It holds for new passwords. Those that people have stay.
- **Everybody who signs in with a password needs a second step:** whoever has none sets one up at the next sign-in. The page says how many that are.
- **People can sign in with a password:** without the tick, only administrators of the server can. Everybody else uses a provider. The page says how many have not connected one yet. They must do that themselves, under **Account**, **Security**, before you take the tick away. After that they could not sign in any more. While passwords are off, the last provider cannot be switched off or removed.

## Settings

The name that people see when they sign in, who may create workspaces, and for how many days the security log is kept. When an entry is deleted, the address of the device in the audit logs of that time goes too. One kind of entry stays longer: that a password was stopped after too many wrong tries, until the person has set a new one. The network address that the last try came from stays with it.

## Without a browser

If no administrator gets in any more, two commands on the machine help:

```
docker compose exec server taskpro admin password-link ann@example.com
docker compose exec server taskpro admin reset-totp ann@example.com
```
