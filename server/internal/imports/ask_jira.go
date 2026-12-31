package imports

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/outbound"
)

const (
	mostAtOnce    = 4 // requests to one Jira
	mostTries     = 5
	mostPauses    = 50 // that Jira asks for before one answer
	longestPause  = 10 * time.Minute
	longestQuiet  = 2 * time.Minute // without a byte
	longestWait   = time.Hour       // of all pauses before one answer
	longestAnswer = 10 * time.Minute
	longestFile   = 2 * time.Hour
	largestAnswer = 32e6 // bytes
)

// asker sends the requests to one Jira: politely, and with the token only to the address that somebody has typed.
type asker struct {
	client         *http.Client
	address, token string
	busy           chan struct{}
	wait           time.Duration // before the second try, doubled each time
	tries          int
}

// ask sends a request and reads the answer into out.
func (a *asker) ask(ctx context.Context, method, path string, body, out any) error {
	in, err := a.open(ctx, method, path, body, longestAnswer)
	if err != nil {
		return err
	}
	defer in.Close()
	content, err := io.ReadAll(io.LimitReader(in, largestAnswer+1))
	if err != nil {
		return err
	}
	if len(content) > largestAnswer {
		return Failure("jira_too_much")
	}
	err = json.Unmarshal(withoutNUL(content), out)
	if _, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return nil // everything else in the answer was read
	}
	if err != nil { // the page of a proxy, or of another program
		return Failure("jira_address")
	}
	return nil
}

// withoutNUL takes out the sign that PostgreSQL cannot store, before it is anywhere.
func withoutNUL(content []byte) []byte {
	if !bytes.Contains(content, []byte(`\u0000`)) {
		return content
	}
	out := content[:0]
	for i := 0; i < len(content); {
		if bytes.HasPrefix(content[i:], []byte(`\u0000`)) {
			i += 6
			continue
		}
		n := 1
		if content[i] == '\\' && i+1 < len(content) { // the next sign belongs to this one
			n = 2
		}
		out = append(out, content[i:i+n]...)
		i += n
	}
	return out
}

// open sends a request until it is answered. The answer counts as a request in progress until it is closed.
func (a *asker) open(ctx context.Context, method, path string, body any, most time.Duration) (io.ReadCloser, error) {
	sent, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	pauses, waited := 0, time.Duration(0)
	for try := 1; ; {
		answer, stop, err := a.once(ctx, method, path, sent, body != nil, most)
		if err == nil && answer.StatusCode == http.StatusOK {
			return &steady{answer.Body, stop, time.AfterFunc(longestQuiet, stop), func() { <-a.busy }}, nil
		}
		pause := a.wait << (try - 1)
		if err != nil {
			if failure := final(ctx, err); failure != nil {
				return nil, failure
			}
			try++
		} else {
			_ = answer.Body.Close()
			stop()
			<-a.busy
			switch code := answer.StatusCode; {
			case code == http.StatusUnauthorized || code == http.StatusForbidden:
				return nil, Failure("jira_token")
			case code == http.StatusNotFound || code == http.StatusGone:
				return nil, errGone
			case code == http.StatusTooManyRequests || code == http.StatusServiceUnavailable && answer.Header.Get("Retry-After") != "":
				if pauses++; pauses > mostPauses {
					return nil, Failure("jira_unreachable")
				}
				if seconds, err := strconv.Atoi(answer.Header.Get("Retry-After")); err == nil && seconds > 0 {
					pause = min(time.Duration(min(seconds, 3600))*time.Second, longestPause)
				} else {
					pause = a.wait << min(pauses, 6)
				}
			case code >= 500:
				try++
			default: // a redirect to somewhere else, or something that is no Jira
				return nil, Failure("jira_address")
			}
		}
		waited += pause
		if try > a.tries || waited > longestWait {
			return nil, Failure("jira_unreachable")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pause):
		}
	}
}

func (a *asker) once(ctx context.Context, method, path string, sent []byte, hasBody bool, most time.Duration) (*http.Response, func(), error) {
	select {
	case a.busy <- struct{}{}:
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	own, stop := context.WithTimeout(ctx, most)
	var body io.Reader
	if hasBody {
		body = bytes.NewReader(sent)
	}
	r, err := http.NewRequestWithContext(own, method, a.address+path, body)
	if err == nil {
		r.Header.Set("Authorization", "Bearer "+a.token)
		r.Header.Set("Accept", "*/*")
		if hasBody {
			r.Header.Set("Content-Type", "application/json")
		}
		var answer *http.Response
		if answer, err = a.client.Do(r); err == nil {
			return answer, stop, nil
		}
	}
	stop()
	<-a.busy
	return nil, nil, err
}

// final tells whether trying again is of no use.
func final(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, outbound.ErrBlocked) {
		return Failure("jira_blocked")
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return Failure("jira_certificate")
	}
	return nil
}

// steady is an answer that is given up when nothing comes for a while.
type steady struct {
	io.ReadCloser
	stop  func()
	timer *time.Timer
	free  func()
}

func (s *steady) Read(p []byte) (int, error) {
	s.timer.Reset(longestQuiet)
	return s.ReadCloser.Read(p)
}

func (s *steady) Close() error {
	s.timer.Stop()
	err := s.ReadCloser.Close()
	s.stop()
	if s.free != nil {
		s.free()
		s.free = nil
	}
	return err
}

func newAsker(client *http.Client, address, token string, wait time.Duration) *asker {
	return &asker{client: client, address: address, token: token, busy: make(chan struct{}, mostAtOnce), wait: cmp.Or(wait, 2*time.Second), tries: mostTries}
}
