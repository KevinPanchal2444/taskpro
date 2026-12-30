-- +goose Up
-- +goose StatementBegin

-- How a camera was held. The preview of a picture needs it, and may be made long after the upload.
alter table files add turning smallint not null default 1 check (turning between 1 and 8);
grant insert (turning) on files to taskpro_app;

-- The picture of a person belongs into every backup, as the files do, and a backup checks each content by its sum.
alter table auth.users add avatar_sha256 bytea check (octet_length(avatar_sha256) = 32),
  add check ((avatar_key is null) = (avatar_sha256 is null));
-- How many files of the server the last backup is without, because the server cannot read them.
alter table auth.instance_settings add last_backup_missing int not null default 0;

-- Contents that no file and no person has any more, and since when. The nightly cleaning deletes them after 7 days.
create table auth.lost_contents (
  storage_key text primary key,
  since       timestamptz not null
);
grant select, insert, delete on auth.lost_contents to taskpro_worker;
grant select (avatar_key) on auth.users to taskpro_worker;                   -- to know which contents are still in use

-- The content of a removed file goes after 7 days, so from then on nobody can bring the file back either.
create or replace function app.deletion_time() returns trigger
  language plpgsql set search_path = ''
  as $$
  declare
    days constant int := case tg_table_name when 'files' then 7 else 30 end;
  begin
    if new.deleted_at is not null then
      new.deleted_at := coalesce(old.deleted_at, now());
    elsif old.deleted_at < clock_timestamp() - make_interval(days => days) then
      raise exception 'this was deleted more than % days ago and cannot be restored', days using errcode = '42501';
    end if;
    if tg_table_name = 'tasks' then
      new.deleted_by := case when new.deleted_at is null then null when old.deleted_at is null then app.user_id() else old.deleted_by end;
    end if;
    return new;
  end $$;

-- +goose StatementEnd
