# Moving from another tool

Owners and administrators of a workspace bring tasks in under **Settings, Import**. Every import begins with a check: it reads everything, says what would happen and what cannot come over, and writes nothing.

An import can be stopped, or the server restarted. It goes on where it was, without doubles. If the result is not what you wanted, delete the project that the import has made, and begin a new import: the old one remembers the deleted tasks and leaves them out. Only the person who began an import can stop it. If they cannot be reached, take the role of administrator from them, and it ends by itself.

## From a table

A CSV file with at most 50,000 lines and 50 MB, for example an export of Trello, Asana or Excel. Letters, separators, dates and columns are recognised and can be corrected.

A newer file can follow later. Tasks with the same id are changed and not doubled, so choose the column that holds it. What somebody has changed in Taskpro since then stays as it is there, and is listed.

## From an export

Choose the ZIP file as it was downloaded. [Taking everything out](export.md) says what comes over and what does not.

## From Jira Data Center

1. If your Jira stands in an internal network, name its address in `taskpro.env` and restart the server. Without this line the server refuses every internal address, because otherwise an administrator of a workspace could look around in your network.
   ```
   TASKPRO_ALLOW_PRIVATE_NETS=10.1.2.3
   ```
   An address that begins with `http://` works only for the networks named here.
2. In Jira, make a personal access token under **Profile, Personal Access Tokens**. The import reads what the person of the token can read. The token is stored encrypted, sent only to the address you have typed, and deleted when the import has ended or was cancelled. If you check and never start, it is deleted after 30 days. Nobody else can see your import or use its token, not even another administrator.
3. In Taskpro, choose **From Jira**, then the projects.

Projects keep their keys and tasks their numbers, so `OPS-12` stays `OPS-12`, unless another project has the key already. Everybody in the workspace except guests sees a project that the import makes. If only some may see it, make a private project first and choose that one as the target.

You can import, try for some days, and import again: a second run brings what is new or has changed in Jira since. A task that is in another project here by now stays as it is. To bring the same issues into another project, begin a new import.

One import takes 50,000 issues at most, and 5,000 comments of each. With more, import some projects at a time.

**What does not come over:** the history of the issues before the import, sprints, logged time, permissions, workflows and boards. Issues with a security level, and comments that only a role or a group can see, are left out and listed, because everybody in the project would see them here. Comments in projects of Jira Service Management are left out too, because notes among the team cannot be told from answers to the customer. An issue that gets a security level only after it came over stays here as it is, so delete it here yourself. Pictures within a text become their file names; the files themselves come over.

**If your Jira has a certificate of your own authority,** the server does not trust it by itself. Give the container a file with all certificates that it should trust, and name it in `taskpro.env` as `SSL_CERT_FILE`.

This import was built after the documentation of Jira 9.17 and tested against a copy of what stands there, not yet against a real Jira. Please try it with one small project first, and tell us what is wrong.
