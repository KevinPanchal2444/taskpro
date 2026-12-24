-- name: UserOfAccessToken :one
select u.id from auth.sessions s join auth.users u on u.id = s.user_id
where s.token_hash = $1 and s.kind = 'app' and s.ended_at is null and s.token_expires_at > now() and s.expires_at > now()
  and u.deactivated_at is null and u.deleted_at is null;
