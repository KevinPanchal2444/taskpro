# Scripts and webhooks

Other programs can use Taskpro in two ways. With an **API token** a script reads and changes tasks. Through a **webhook** Taskpro tells another program what happens.

For those who write such programs, every server describes its own version at `https://your-server/api/docs`, with examples.

## API tokens

Everybody makes their own, under **Account, Security**. A token stands for its person, and never allows more than the person may do. It works

- in one workspace
- for what was chosen: reading, or also changing tasks, comments, files, labels and views, or everything else in the workspace too. Only the last kind sees webhooks, because their addresses can hold secrets. No token can change owners or delete the workspace
- for at most a year

It is shown once. The server stores only a hash, so nobody can look it up later.

| What you may want | How |
|---|---|
| Members and guests should have none | Settings of the workspace, **General**. Their tokens stop at once. Owners and administrators may always have some |
| Know who has some | The audit log tells when one was made or revoked |
| Stop those of one person | Remove the person from the workspace. Their tokens stay without effect also if the person comes back later |

A person who sets a new password through "Forgot password" loses all their tokens. After a change of the password in the account they go on working.

A token can send 300 requests a minute. In the history of a task, a change by a script stands under the name of the person.

## Webhooks

| For | Where | Who |
|---|---|---|
| One project | Settings of the project, **Webhooks** | Managers of the project |
| All projects that are open to the workspace | Settings of the workspace, **Webhooks** | Owners and administrators |

A webhook sends the content of tasks to another server. So think first about who can read there. A webhook for the whole workspace hears nothing of private projects, and nothing more of a project from the moment in which it becomes private. Somebody who no longer manages a project can no longer see its webhooks, but they go on. Look at them when somebody leaves.

- **Secret.** It is shown once, when the webhook is made. With it the receiver checks that a message is from your server. After **New secret**, the old one is good for one more day.
- **What was sent** lists the newest 50 messages, why one did not arrive, and sends one again. What is older than that, a program can fetch from the list of changes, which the page for programs describes.
- **If the receiver does not answer**, Taskpro tries again up to 8 times within about a day. After 3 days in which nothing has arrived, the webhook is switched off, and what waits is not sent. The person who made it gets a mail, if they may still look after it.
- **Limits.** At most 10 messages of one workspace are on their way at once, and if 5,000 wait for one webhook already, what comes after that is not sent.
- The list of messages is kept for 30 days.

### Receivers in your own network

Taskpro sends only to addresses that begin with `https://` and lie in the public internet. Otherwise somebody who manages a project could use the server to reach machines that are not meant for them. If the receiver stands in your own network, name its address in `taskpro.env`:

```
TASKPRO_ALLOW_PRIVATE_NETS=10.1.2.3
```

Then start the server again with `docker compose up -d`. Name as little as possible: whoever manages a project can send to every address that stands there, also without encryption. From what Taskpro says about a message that did not arrive, they also learn which machines and ports answer there. So name single addresses, not a whole network. Redirects are never followed.

### After a restore

Messages that were waiting when the backup was made are dropped, because most of them were sent already. The webhooks themselves are there again, as they were at the time of the backup. Look whether one came back that you had deleted since.
