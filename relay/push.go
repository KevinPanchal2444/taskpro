package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"
)

const (
	maxMessages = 100
	atOnce      = 10
	maxAge      = 5 * time.Minute // of a signature, in both directions
)

// What happened to a message.
const (
	sent    = "sent"
	unknown = "unknown"
	later   = "later"
)

type outcome struct{ result, fault string }

func (r *relay) push(w http.ResponseWriter, req *http.Request) {
	body, ok := readBody(w, req)
	if !ok {
		return
	}
	now := r.now()
	at := req.Header.Get("Taskpro-Time")
	if seconds, err := strconv.ParseInt(at, 10, 64); err != nil || seconds < now.Add(-maxAge).Unix() || seconds > now.Add(maxAge).Unix() {
		refuse(w, http.StatusUnauthorized, "The time is missing or more than 5 minutes off.")
		return
	}
	key, err := decode(req.Header.Get("Taskpro-Key"), ed25519.PublicKeySize)
	signature, signatureErr := decode(req.Header.Get("Taskpro-Signature"), ed25519.SignatureSize)
	text := signedText(at, body)
	if err != nil || signatureErr != nil || !ed25519.Verify(key, text, signature) {
		refuse(w, http.StatusUnauthorized, "The signature is wrong.")
		return
	}
	var in struct {
		Messages []struct {
			Handle       string    `json:"handle"`
			Notification uuid.UUID `json:"notification"`
		} `json:"messages"`
	}
	err = json.Unmarshal(body, &in, json.RejectUnknownMembers(true))
	if err != nil || len(in.Messages) == 0 || len(in.Messages) > maxMessages {
		refuse(w, http.StatusBadRequest, "This is not a list of 1 to 100 messages.")
		return
	}
	handles := make([]digest, len(in.Messages))
	for i, m := range in.Messages {
		if m.Notification == uuid.Nil {
			refuse(w, http.StatusBadRequest, "A message has no notification.")
			return
		}
		handles[i] = sha256.Sum256([]byte(m.Handle))
	}
	devices, err := r.store.find(req.Context(), handles, key)
	if err != nil {
		log.Printf("push: find: %s", kind(err))
		refuse(w, http.StatusServiceUnavailable, "Try again later.")
		return
	}
	// After the search, so that a server may repeat a request that failed there, and before the first message.
	if !r.seen.first(sha256.Sum256(append(text, key...)), now) {
		refuse(w, http.StatusConflict, "This request was here already. Sign it again with a new time.")
		return
	}

	outcomes := make([]outcome, len(in.Messages))
	var token, tokenFault string
	if len(devices) > 0 {
		token, tokenFault = r.google.token(req.Context())
	}
	var group errgroup.Group
	group.SetLimit(atOnce)
	for i, m := range in.Messages {
		d, found := devices[handles[i]]
		switch {
		case !found:
			outcomes[i] = outcome{result: unknown}
		case tokenFault != "":
			outcomes[i] = outcome{later, tokenFault}
		default:
			group.Go(func() error {
				outcomes[i] = r.google.send(req.Context(), token, d, m.Notification, now)
				return nil
			})
		}
	}
	_ = group.Wait() // faults are in outcomes
	r.finish(req.Context(), handles, devices, outcomes)

	results := make([]string, len(outcomes))
	for i, o := range outcomes {
		results[i] = o.result
	}
	answer(w, http.StatusOK, map[string][]string{"results": results})
}

// finish notes what was learned from Google and logs the counts. A fault here changes no answer, because the
// messages are gone: "later" would send them twice. The next message to the same device repairs it.
func (r *relay) finish(ctx context.Context, handles []digest, devices map[digest]device, outcomes []outcome) {
	var used, gone []digest
	results, faults := map[string]int{}, map[string]int{}
	for i, o := range outcomes {
		results[o.result]++
		if o.fault != "" {
			faults[o.fault]++
		}
		if _, found := devices[handles[i]]; found && o.result == unknown {
			gone = append(gone, handles[i])
		} else if o.result == sent {
			used = append(used, handles[i])
		}
	}
	// Also when the server has hung up in the meantime.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := errors.Join(r.store.used(ctx, used), r.store.forget(ctx, gone)); err != nil {
		faults["finish: "+kind(err)]++
	}
	log.Printf("push: %v, forgotten %d, faults %v", results, len(gone), faults) // #nosec G706 -- texts from Google are quoted
}

// signedText is what a server signs: a fixed line with a version, the time in Unix seconds as in the header, and the
// SHA-256 of the body in base64url without padding. Samples are in testdata/push.
func signedText(at string, body []byte) []byte {
	sum := sha256.Sum256(body)
	return []byte("taskpro-push-v1\n" + at + "\n" + base64.RawURLEncoding.EncodeToString(sum[:]))
}

// seen remembers requests for as long as their time is accepted, so that a copied request does not ring twice.
// shortcut: the memory of one process, forgotten at a restart; needs the database when a second relay runs beside it.
// shortcut: its size has no limit, and anybody can sign with a key of their own; the limits for each network and key
// in phase 5 end that.
type seen struct {
	mu                sync.Mutex
	current, previous map[digest]struct{}
	since             time.Time
}

// first says whether this is the first time. Old entries go in whole maps: one that is dropped was not added to for
// the ten minutes between the earliest and the latest moment at which a time is accepted.
func (s *seen) first(request digest, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || now.Sub(s.since) > 2*maxAge+time.Second {
		s.current, s.previous, s.since = map[digest]struct{}{}, s.current, now
	}
	_, inCurrent := s.current[request]
	_, inPrevious := s.previous[request]
	s.current[request] = struct{}{}
	return !inCurrent && !inPrevious
}
