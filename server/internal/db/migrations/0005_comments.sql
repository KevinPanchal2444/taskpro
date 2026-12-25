-- +goose Up
-- +goose StatementBegin

-- A comment that was sent with an Idempotency-Key stands in the stored answer too, for a day. Its text goes from there when
-- the comment is changed or deleted. Somebody else may delete it, who cannot see that answer, so it needs the owner's rights.
create function app.forget_comment() returns trigger
  language plpgsql security definer set search_path = ''
  as $$
  begin
    update public.idempotency_keys set response_body = jsonb_set(response_body, '{Body,body}', '""')
      where user_id = old.author_id and response_body #>> '{Body,id}' = old.id::text;
    return null;
  end $$;
create trigger forget_comment after update of body or delete on comments for each row execute function app.forget_comment();

revoke execute on function app.forget_comment() from public;
grant execute on function app.forget_comment() to taskpro_app, taskpro_worker;

-- +goose StatementEnd
