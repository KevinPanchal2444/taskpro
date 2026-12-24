package db

import "github.com/jackc/pgx/v5/pgxpool"

// Pools lets tests look at a connection after a transaction.
func (d *DB) Pools() [3]*pgxpool.Pool { return [3]*pgxpool.Pool{d.app, d.auth, d.worker} }
