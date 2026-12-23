create schema t;
grant usage on schema t to public;
create function t.id(name text) returns uuid language sql immutable as $$ select md5(name)::uuid $$;

-- Runs a statement as a person and takes it back. Answers how many rows it touched, or 'E' and the fault.
create function t.probe(who uuid, workspace uuid, statement text, counted boolean, as_role text) returns text language plpgsql as $$
declare n bigint;
begin
  begin
    perform set_config('app.user_id', coalesce(who::text, ''), true), set_config('app.workspace_id', coalesce(workspace::text, ''), true);
    execute 'set local role ' || as_role;
    if counted then execute 'select count(*) from (' || statement || ') z' into n;
    else execute statement; get diagnostics n = row_count; end if;
    set constraints all immediate;
    raise exception using errcode = 'ZZ999', message = n::text;
  exception
    when sqlstate 'ZZ999' then return sqlerrm;
    when others then return 'E' || sqlstate || ' ' || sqlerrm;
  end;
end $$;
