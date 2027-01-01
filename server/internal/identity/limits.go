package identity

import (
	"context"
	"encoding/hex"
	"fmt"
	"net/netip"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// TooMany means that a limit on guessing is reached.
type TooMany struct{ RetryAfter time.Duration }

func (t TooMany) Error() string { return fmt.Sprintf("too many wrong tries, wait %s", t.RetryAfter) }

const (
	wrongHere       = 5              // for an account and a network
	forgotten       = 24 * time.Hour // after the last of these; not longer than the nightly cleaning keeps them
	wrongPerNetwork = 30             // for all accounts
	window          = 15 * time.Minute
	wrongInARow     = 100 // for an account, from anywhere
)

// tries are the counters of one try to sign in. They count what was typed, not the account, so that an address without
// an account meets the same limits.
type tries struct{ here, network, account string }

func triesOf(email string, ip netip.Addr) tries {
	account, from := hex.EncodeToString(hash(email)), Network(ip)
	return tries{"password:" + account + ":" + from, "password-network:" + from, "password-row:" + account}
}

// Network is an IPv4 address, or the first 56 bits of an IPv6 address. Many providers give one customer that much.
func Network(ip netip.Addr) string {
	ip = ip.Unmap()
	if ip.Is6() {
		return netip.PrefixFrom(ip, 56).Masked().String()
	}
	return ip.String()
}

// count counts a try as wrong before the password is checked, and forgive takes that back. Otherwise many tries at the
// same moment would all pass before the first of them is counted. Both lock the counters in the same order.
func (t tries) count(ctx context.Context, tx *db.Tx, now time.Time) (inARow int32, err error) {
	_, err = add(ctx, tx, t.here, now, func(c *gen.LockThrottleRow) {
		end := c.WindowStart
		if c.BlockedUntil != nil {
			end = *c.BlockedUntil
		}
		if !now.Before(end.Add(forgotten)) {
			c.Hits, c.BlockedUntil = 0, nil
		}
		c.Hits++
		c.WindowStart = now
		if c.Hits >= wrongHere {
			until := now.Add(min(time.Minute<<min(c.Hits-wrongHere, 4), 15*time.Minute))
			c.BlockedUntil = &until
		}
	})
	if err != nil {
		return 0, err
	}
	_, err = add(ctx, tx, t.network, now, upTo(wrongPerNetwork, window, now))
	if err != nil {
		return 0, err
	}
	return add(ctx, tx, t.account, now, func(c *gen.LockThrottleRow) {
		c.Hits++
		c.WindowStart = now // the nightly cleaning takes counters that nobody has used for a day
	})
}

// upTo allows so many in the time that begins with the first of them.
// shortcut: fixed ends, so around the end of one 59 wrong passwords fit into 15 minutes instead of 30; if that is too many, count each minute.
func upTo(most int32, length time.Duration, now time.Time) func(*gen.LockThrottleRow) {
	return func(c *gen.LockThrottleRow) {
		if !now.Before(c.WindowStart.Add(length)) {
			c.Hits, c.WindowStart = 0, now
		}
		c.Hits++
		if c.Hits >= most {
			until := c.WindowStart.Add(length)
			c.BlockedUntil = &until
		}
	}
}

func add(ctx context.Context, tx *db.Tx, key string, now time.Time, change func(*gen.LockThrottleRow)) (int32, error) {
	c, err := tx.LockThrottle(ctx, gen.LockThrottleParams{Key: key, Now: now})
	if err != nil {
		return 0, err
	}
	if c.BlockedUntil != nil && now.Before(*c.BlockedUntil) {
		return 0, TooMany{c.BlockedUntil.Sub(now)}
	}
	change(&c)
	return c.Hits, tx.SaveThrottle(ctx, gen.SaveThrottleParams{Key: key, Hits: c.Hits, WindowStart: c.WindowStart, BlockedUntil: c.BlockedUntil})
}

// takeBack makes one try uncounted, and leaves those before it.
func (t tries) takeBack(ctx context.Context, tx *db.Tx) error {
	for _, key := range []string{t.here, t.network, t.account} {
		if err := tx.TakeBackThrottle(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// forgive runs after the right password. The network keeps its other wrong tries: somebody with an account could
// otherwise guess those of others without end.
func (t tries) forgive(ctx context.Context, tx *db.Tx) error {
	if err := tx.ClearThrottle(ctx, t.here); err != nil {
		return err
	}
	if err := tx.TakeBackThrottle(ctx, t.network); err != nil {
		return err
	}
	return tx.ClearThrottle(ctx, t.account)
}
