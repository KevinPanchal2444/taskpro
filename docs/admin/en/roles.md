# Roles and the audit log

Who may do what follows from roles. Eight of them are always there, four in the workspace and four in a project. [Permissions](permissions.md) lists what each allows. If none of them fits, make your own. The audit log tells who changed what.

## Roles of your own

**Settings** of the workspace, **Roles**. Owners and administrators can do this, and everybody whose own role allows it.

| Kind | What it does | Example |
|---|---|---|
| For the workspace | Takes the place of *Member*. Whoever has it may do what it says, and nothing else outside of projects | *Personnel*: invites people and changes their roles, but does not see the audit log |
| For projects | Given to somebody in one project, like *Contributor* | *Requester*: creates tasks and comments, but does not change tasks |

- Nobody gives more than they have. What you may not do yourself cannot be ticked.
- A role for projects counts in all projects. So only somebody who manages all open projects, and can join the private ones, may make or change one.
- A role for projects that you have yourself in a project cannot get more than you have there. Join the project instead, which it then hears of.
- Opening a project to the workspace, or closing it, takes everything that a manager has, because administrators are managers in every open project. Somebody whose role only allows deciding who takes part adds and removes people, but does not do this.
- A change counts at once for everybody who has the role. Before you save, the page says how many that are.
- No own role can make owners or delete the workspace. That stays with the owners.
- In a project that is open to the workspace, somebody with a role of their own there also has what the project lets every member do. To allow less, give every member less there: **Settings** of the project, **People**, **Change who can see it**.
- To delete a role that somebody has, you choose the role that they get instead.
- An invitation cannot give a role of your own. Invite the person as a member or a guest, and give the role afterwards.
- A workspace can have 100 roles of its own.

**What somebody may do, and why:** **People**, the menu beside the name, **What they may do**. For each thing it says from which role it comes, in the workspace and in each project that you can see too.

## The audit log

**Settings** of the workspace, **Audit log**. Owners and administrators can read it, and everybody whose own role allows it. It tells

- who joined, left, was invited or removed, and every change of a role
- what changed in the settings of the workspace and of its projects, and who joined a private project
- access tokens and webhooks, imports and exports
- tasks that were deleted for good

Press an entry for the exact time and everything that is stored about it. Ordinary changes of tasks are not here. They stand in the history of each task.

Nobody can change or delete an entry, not even the owner of the workspace. Somebody who runs the database could. If that matters to you, keep a copy in another system, as below.

The address of the internet from which a change came is deleted after a year. Everything else stays as long as the workspace. An entry names a private project only to those who can see it or may join it.

### A copy in another system

**Export** in the settings gives you the whole log as a file, without the addresses of the internet. To take along what is new every day, let a script fetch it. It needs an [API token](automation.md#api-tokens) for reading, of somebody who may read the audit log.

```python
import json, os, urllib.request

address = os.environ["TASKPRO_URL"] + "/api/v1/workspaces/" + os.environ["TASKPRO_WORKSPACE"] + "/audit?limit=200"
headers = {"Authorization": "Bearer " + os.environ["TASKPRO_TOKEN"]}
copy = "audit.jsonl"

newest = 0
if os.path.exists(copy):
    with open(copy, encoding="utf-8") as file:
        for line in file:
            newest = json.loads(line)["seq"]

found, cursor = [], ""
while cursor is not None:
    with urllib.request.urlopen(urllib.request.Request(address + "&cursor=" + cursor, headers=headers)) as answer:
        page = json.load(answer)
    new = [entry for entry in page["items"] if entry["seq"] > newest]
    found += new
    cursor = page["next_cursor"] if len(new) == len(page["items"]) else None

with open(copy, "a", encoding="utf-8") as file:
    for entry in reversed(found):
        file.write(json.dumps(entry) + "\n")
```

The list begins with the newest entry. Each entry has a number, `seq`, and every later one a higher number. So the script goes back until it meets one that it has already, and then adds the new ones in their order. It writes only when it has all of them, so after a failure you simply start it again.

`TASKPRO_URL` is the address of your server, such as `https://tasks.example.com`. The page that shows the new token also shows the id of the workspace for `TASKPRO_WORKSPACE`. `https://your-server/api/docs` lists the filters for a person, a kind and a time.
