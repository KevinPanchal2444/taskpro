-- A second request with the same key waits here until the first one has ended.
-- name: UseKey :execrows
insert into idempotency_keys (user_id, key, request_hash) values (app.user_id(), @key, @hash) on conflict do nothing;

-- name: StoredAnswer :one
select request_hash, response_body from idempotency_keys where user_id = app.user_id() and key = @key;

-- name: StoreAnswer :exec
update idempotency_keys set response_status = 200, response_body = @body where user_id = app.user_id() and key = @key;
