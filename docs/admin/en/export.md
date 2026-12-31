# Taking everything out

Your tasks belong to you. An export is a ZIP file with everything in open formats, which other programs can read and which can be imported again, here or on another server.

| What | Where | Who |
|---|---|---|
| One project | Settings of the project, **Export** | Managers of the project |
| Everything that you can see | Settings of the workspace, **Export** | Owners and administrators |
| The audit log | Settings of the workspace, **Export** | Owners and administrators |

An export is prepared in the background, and you can close the page. Only you can download it, for 7 days and only as long as you may export. A newer export of the same kind takes the place of the older one. That an export was made stands in the audit log.

**An export does not replace a backup.** It holds what its person can see, so private projects of others are missing, and also accounts, passwords, permissions, history and settings. [Backups](backup.md) hold everything.

## Bringing it in again

Under **Settings, Import**, choose the ZIP file. As with every import, you first see what would happen. You choose the projects, the statuses if a project goes into one that is there, and who is who. People with the same mail address are found by themselves.

- Tasks keep their numbers, order, dates, comments, files, labels, extra fields and links. A project keeps its key unless another one has it.
- A project that was private becomes private again, and at first only you see it. Tasks of people who are not members of it get no assignee. Add the people and import again: then these tasks get their assignees.
- **What does not come over:** the history before the import, permissions and members, who watches a task, saved views, which extra fields are required, and labels, types and fields that no task or project uses. An archived project comes back as an active one.
- At most 20 GB, 100,000 files and 200,000 tasks come in at once, and 200 projects are chosen by themselves. Export larger workspaces project by project.
- An import takes only an export of the same version of the format or an older one. Update the receiving server first.

## What is in the file

All texts are UTF-8. In a `.jsonl` file, each line is one JSON object. Ids are UUIDs, times are in UTC as in `2026-12-31T14:05:00Z`, and days are like `2026-12-31`.

| File | Content |
|---|---|
| `workspace.json` | What the rest refers to, see below |
| `tasks.jsonl` | One task in each line, with its description, labels, links and the list of its files |
| `comments.jsonl` | One comment in each line, those of a task together and in their order |
| `tasks.csv` | The tasks as a table for Excel and similar programs. A cell that begins like a formula gets a `'` in front, so that nothing is calculated |
| `files/<id>/<name>` | The attached files as they were uploaded |

`workspace.json` begins with `"format": "taskpro-export"` and `"version": 1`. The version rises when an older server could no longer read the file. It also holds `people`, `task_types`, `labels`, `fields` with their options, and `projects` with their statuses. `missing_files` names files whose content the server had lost already.

A task names its `type`, `status`, `assignee`, `labels` and extra fields (`custom`) by the ids in `workspace.json`. `priority` goes from 0 for none to 4 for urgent. `rank` gives the order within a project when it is sorted as text. `links` have a `kind`: `blocks`, `relates` or `duplicates`; the link stands at the task that it starts from. Descriptions and comments are Markdown. In them, `[@](user:<id>)` names a person and `(file:<id>)` a file.

The export of the audit log holds `audit.jsonl` and `audit.csv`: when, who, what, and which project or task. Mail addresses in it are shown only if you may see them. The addresses of the internet are not in it.
