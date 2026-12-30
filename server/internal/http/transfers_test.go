package http

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestTransfersWaitForAPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var places transfers
		for range maxTransfersOf {
			if err := places.enter(t.Context(), "ann"); err != nil {
				t.Fatal(err)
			}
		}
		if err := places.enter(t.Context(), "bob"); err != nil {
			t.Fatal("somebody else waits for ann:", err)
		}
		entered := make(chan error)
		go func() { entered <- places.enter(t.Context(), "ann") }()
		synctest.Wait()
		select {
		case err := <-entered:
			t.Fatal("a fourth one is in at once:", err)
		default:
		}
		places.leave("ann")
		if err := <-entered; err != nil {
			t.Error(err)
		}
		// Nobody waits for ever, and not everybody may wait.
		begun := time.Now()
		if err := places.enter(t.Context(), "ann"); err == nil || err.Error() != string(Busy) || time.Since(begun) != transferPatience {
			t.Errorf("%v after %v", err, time.Since(begun))
		}
		ctx, leave := context.WithCancel(t.Context())
		for range maxPerPerson {
			go func() { _ = places.enter(ctx, "ann") }()
		}
		synctest.Wait()
		begun = time.Now()
		if err := places.enter(t.Context(), "ann"); err == nil || time.Since(begun) != 0 {
			t.Errorf("one more waits: %v after %v", err, time.Since(begun))
		}
		leave()
		synctest.Wait()
		for range maxTransfersOf {
			places.leave("ann")
		}
		places.leave("bob")
		if places.inside != 0 || len(places.of) != 0 || len(places.waiting) != 0 {
			t.Errorf("something is left: %+v", places.of)
		}
	})
}
