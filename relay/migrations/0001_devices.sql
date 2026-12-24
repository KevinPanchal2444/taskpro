-- +goose Up

-- Everything the relay knows. Nothing here says who a person is or which organisation a server belongs to.
create table devices (
    handle     bytea primary key,                   -- SHA-256; the handle itself is known only to the customer's server and the app
    system     text  not null check (system in ('android', 'ios')),
    device     text  not null,                      -- Google's id of the app on this device
    server_key bytea not null,                      -- SHA-256 of the public key whose signatures count for this handle
    last_used  date  not null default current_date  -- registered, or last message that Google accepted
);
