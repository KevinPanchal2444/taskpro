# Uploaded files

Taskpro keeps uploaded files in the volume `files` on the machine, and every backup contains them. For most teams this is right.

With very many files an S3-compatible storage can take them, such as that of a hosting company, or [SeaweedFS](https://github.com/seaweedfs/seaweedfs) on a machine of your own, with which Taskpro is tested. The browser never talks to the storage: files go through Taskpro, because only it knows who may see them.

## Files in an S3 storage

1. Make a bucket only for Taskpro, which nobody can read without a key.
2. Switch on **versioning** for it, and let old versions go after 7 months at the earliest. The backups of Taskpro then contain only the database, so an older backup needs what was deleted since.
3. Make a key that may read, write, list and delete in this bucket and nothing else.
4. In `taskpro.env`:

   ```
   TASKPRO_FILES=s3
   TASKPRO_S3_ENDPOINT=https://s3.example.com
   TASKPRO_S3_BUCKET=taskpro-files
   TASKPRO_S3_REGION=eu-central-1
   TASKPRO_S3_ACCESS_KEY=…
   TASKPRO_S3_SECRET_KEY=…
   ```

   Without a region it is `us-east-1`, which most storages of one's own accept. With `http://` instead of `https://` everybody in the network between can read the files.
5. `docker compose up -d`, then `docker compose exec server taskpro doctor --only files`. It writes, reads and deletes something small, and looks at the versioning.

Every upload still lies in the volume `files` for a moment, so the machine needs room for that.

**Files that are there already** do not move by themselves. The storage has the same folders as the volume, so any tool that knows S3 can copy them. Stop the server before, with `docker compose stop server`, and leave out the folder `incoming`. In the other direction it is the same.

## After a restore

- A backup from a server with S3 has no files. They are still in the bucket. What was deleted since the backup must be brought back there from its older version.
- A backup with files cannot go straight into S3. Take `TASKPRO_FILES=s3` out, restore, and copy the files as above.
