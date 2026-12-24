package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	breakOff = "break off"
	silence  = "silence"
)

// fake is a mail server that behaves as the test wants.
type fake struct {
	net.Listener
	fromStart bool
	offers    []string          // what it can do
	answers   map[string]string // instead of the usual answer to a command, "greeting" or "content"

	mu          sync.Mutex
	certificate tls.Certificate
	commands    []string // with "TLS " in front if they came encrypted
	signIn      string
	content     []byte
}

func serve(t *testing.T, f *fake) *fake {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.Listener = listener
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go f.talk(conn)
		}
	}()
	return f
}

func (f *fake) talk(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	f.mu.Lock()
	config := &tls.Config{Certificates: []tls.Certificate{f.certificate}}
	f.mu.Unlock()
	encrypted := ""
	if f.fromStart {
		conn, encrypted = tls.Server(conn, config), "TLS "
	}
	in := bufio.NewReader(conn)
	line := func() (string, bool) {
		l, err := in.ReadString('\n')
		return strings.TrimRight(l, "\r\n"), err == nil
	}
	answer := func(command, usual string) bool {
		if other, ok := f.answers[command]; ok {
			usual = other
		}
		switch usual {
		case breakOff:
			return false
		case silence:
			_, _ = io.Copy(io.Discard, in)
			return false
		}
		_, err := io.WriteString(conn, usual+"\r\n")
		return err == nil
	}
	if !answer("greeting", "220 ready") {
		return
	}
	for {
		l, ok := line()
		if !ok {
			return
		}
		f.mu.Lock()
		f.commands = append(f.commands, encrypted+l)
		f.mu.Unlock()
		command, rest, _ := strings.Cut(l, " ")
		usual := "250 fine"
		switch command {
		case "EHLO":
			usual = "250-hello"
			for _, o := range f.offers {
				if o != "STARTTLS" || encrypted == "" {
					usual += "\r\n250-" + o
				}
			}
			usual += "\r\n250 SIZE"
		case "STARTTLS":
			if !answer(command, "220 go") {
				return
			}
			conn = tls.Server(conn, config)
			in.Reset(conn)
			encrypted = "TLS "
			continue
		case "AUTH":
			usual = "235 welcome"
			if rest == "LOGIN" {
				rest = ""
				for _, question := range []string{"334 VXNlcm5hbWU6", "334 UGFzc3dvcmQ6"} {
					if !answer("", question) {
						return
					}
					l, _ := line()
					reply, _ := base64.StdEncoding.DecodeString(l)
					rest += "/" + string(reply)
				}
			} else {
				reply, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(rest, "PLAIN "))
				rest = strings.ReplaceAll(string(reply), "\x00", "/")
			}
			f.mu.Lock()
			f.signIn = rest
			f.mu.Unlock()
		case "DATA":
			if !answer(command, "354 go on") {
				return
			}
			if f.answers[command] != "" {
				continue
			}
			content, err := io.ReadAll(textproto.NewReader(in).DotReader())
			if err != nil {
				return
			}
			f.mu.Lock()
			f.content = content
			f.mu.Unlock()
			command = "content"
		case "QUIT":
			answer(command, "221 bye")
			return
		}
		if !answer(command, usual) {
			return
		}
	}
}

func (f *fake) saw(command string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.commands {
		if strings.HasPrefix(c, command) {
			return true
		}
	}
	return false
}

func certificateFor(t *testing.T, name string, end time.Time) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{name}, NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: end}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, roots
}

// senderTo keeps the name mail.example.com, so that encryption is required and checked, but connects to the fake.
func senderTo(t *testing.T, address string, f *fake) *Sender {
	t.Helper()
	s, err := NewSender(address, "Taskpro <tasks@example.com>", installation)
	if err != nil {
		t.Fatal(err)
	}
	s.server = f.Addr().String()
	s.limit = 5 * time.Second
	var own tls.Certificate
	own, s.roots = certificateFor(t, "mail.example.com", time.Now().Add(time.Hour))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.certificate.Certificate == nil {
		f.certificate = own
	}
	return s
}

const (
	withStartTLS = "smtp://name%40example.com:secret%2Fword@mail.example.com"
	withTLS      = "smtps://name%40example.com:secret%2Fword@mail.example.com"
)

func TestSend(t *testing.T) {
	for _, c := range []struct {
		name, address string
		server        *fake
		encrypted     bool
		signIn        string
	}{
		{"STARTTLS", withStartTLS, &fake{offers: []string{"STARTTLS", "SMTPUTF8", "AUTH LOGIN PLAIN"}}, true, "/name@example.com/secret/word"},
		{"TLS from the start", withTLS, &fake{fromStart: true, offers: []string{"AUTH PLAIN"}}, true, "/name@example.com/secret/word"},
		{"only LOGIN", withTLS, &fake{fromStart: true, offers: []string{"AUTH XOAUTH2 LOGIN"}}, true, "/name@example.com/secret/word"},
		{"without a password", "smtp://mail.example.com", &fake{offers: []string{"STARTTLS"}}, true, ""},
		{"switched off", "smtp://mail.example.com?tls=off", &fake{}, false, ""},
		{"same computer", "smtp://name:word@127.0.0.1", &fake{offers: []string{"AUTH PLAIN"}}, false, "/name/word"},
		{"a fault after delivery", withStartTLS, &fake{offers: []string{"STARTTLS", "AUTH PLAIN"}, answers: map[string]string{"QUIT": breakOff}}, true, "/name@example.com/secret/word"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := serve(t, c.server)
			s := senderTo(t, c.address, f)
			if err := s.Send(t.Context(), sample(Invitation)); err != nil {
				t.Fatal(err)
			}
			prefix := ""
			if c.encrypted {
				prefix = "TLS "
			}
			for _, command := range []string{"EHLO tasks.example.com", "MAIL FROM:<tasks@example.com>", "RCPT TO:<ann@example.com>"} {
				if !f.saw(prefix + command) {
					t.Errorf("%q is missing in %q", prefix+command, f.commands)
				}
			}
			if f.saw("TLS MAIL FROM:<tasks@example.com> SMTPUTF8") {
				t.Error("SMTPUTF8 without need")
			}
			if f.signIn != c.signIn {
				t.Errorf("signed in as %q", f.signIn)
			}
			r := open(t, f.content)
			checkHeaderNames(t, r.header)
			if r.subject != `Tom Weber invites you to "Blue Door Studio"` {
				t.Errorf("subject %q", r.subject)
			}
		})
	}
}

func TestFaults(t *testing.T) {
	for _, c := range []struct {
		command, answer string
		never           bool
		want            string
	}{
		{"greeting", "421 too busy", false, "refuses the connection (421)"},
		{"greeting", "554 go away", false, "refuses the connection (554)"},
		{"greeting", breakOff, false, "broke off"},
		{"STARTTLS", "454 4.7.0 not now", false, "refuses encryption (454 4.7.0)"},
		{"AUTH", "535 5.7.8 secret/word is wrong", false, "refuses the password (535 5.7.8)"},
		{"AUTH", "334 c2VjcmV0L3dvcmQ=", false, "broke off the connection or gave an answer that is not SMTP"},
		{"MAIL", "550 5.7.1 not your address", false, "refuses the sender (550 5.7.1)"},
		{"RCPT", "450 4.2.1 marked@example.com later", false, "refuses the recipient (450 4.2.1)"},
		{"RCPT", "550 5.1.1 <marked@example.com> unknown", true, "refuses the recipient (550 5.1.1)"},
		{"RCPT", "550-marked@example.com\r\n550 unknown", true, "refuses the recipient (550)"},
		{"RCPT", "554 5.7.1 <marked@example.com>: relay access denied", true, "refuses the recipient (554 5.7.1)"},
		{"RCPT", "marked@example.com secret/word", false, "not SMTP"},
		{"RCPT", breakOff, false, "broke off"},
		{"DATA", "451 later", false, "refuses the mail (451)"},
		{"DATA", "554 no", true, "refuses the mail (554)"},
		{"content", "452 4.3.1 full", false, "refuses the mail (452 4.3.1)"},
		{"content", "552 5.3.4 too large for marked@example.com", true, "refuses the mail (552 5.3.4)"},
		{"content", breakOff, false, "broke off"},
	} {
		t.Run(c.command+" "+c.answer, func(t *testing.T) {
			f := serve(t, &fake{offers: []string{"STARTTLS", "AUTH PLAIN"}, answers: map[string]string{c.command: c.answer}})
			m := sample(Test)
			m.To = "marked@example.com"
			err := senderTo(t, withStartTLS, f).Send(t.Context(), m)
			checkFault(t, err, c.never, c.want)
			if only := c.never && c.command == "RCPT" && !strings.Contains(c.answer, "relay"); errors.Is(err, ErrRecipient) != only {
				t.Errorf("only the recipient is wrong: %t, %v", !only, err)
			}
		})
	}
}

func checkFault(t *testing.T, err error, never bool, want string) {
	t.Helper()
	if err == nil {
		t.Fatal("no fault")
	}
	if errors.Is(err, ErrNever) != never {
		t.Errorf("never is %t: %v", !never, err)
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("%q is missing in: %v", want, err)
	}
	for _, private := range []string{"marked", "secret", "word is", "c2Vj", "other.example.com"} {
		if strings.Contains(err.Error(), private) {
			t.Errorf("the fault tells %q: %v", private, err)
		}
	}
}

func TestTimeLimit(t *testing.T) {
	for _, command := range []string{"greeting", "RCPT", "content"} {
		f := serve(t, &fake{offers: []string{"STARTTLS", "AUTH PLAIN"}, answers: map[string]string{command: silence}})
		s := senderTo(t, withStartTLS, f)
		s.limit = 300 * time.Millisecond
		start := time.Now()
		checkFault(t, s.Send(t.Context(), sample(Test)), false, "did not answer in time")
		if took := time.Since(start); took > 3*time.Second {
			t.Errorf("%s: took %s", command, took)
		}
	}
}

func TestStop(t *testing.T) {
	f := serve(t, &fake{answers: map[string]string{"greeting": silence}})
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(100*time.Millisecond, cancel)
	err := senderTo(t, withStartTLS, f).Send(ctx, sample(Test))
	checkFault(t, err, false, "was stopped")
	if !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestNoConnection(t *testing.T) {
	f := serve(t, &fake{})
	s := senderTo(t, withStartTLS, f)
	_ = f.Close()
	checkFault(t, s.Send(t.Context(), sample(Test)), false, "no connection to 127.0.0.1:")
}

func TestPasswordIsOnlySentToTheRightServer(t *testing.T) {
	soon := time.Now().Add(time.Hour)
	other, _ := certificateFor(t, "other.example.com", soon)
	unknown, _ := certificateFor(t, "mail.example.com", soon)
	for _, c := range []struct {
		name, address string
		server        *fake
		want          string
	}{
		{"no STARTTLS", withStartTLS, &fake{offers: []string{"AUTH PLAIN LOGIN"}}, "offers no encryption"},
		{"certificate of an unknown maker", withStartTLS, &fake{certificate: unknown, offers: []string{"STARTTLS", "AUTH PLAIN"}}, "does not know its maker"},
		{"certificate of another server", withStartTLS, &fake{certificate: other, offers: []string{"STARTTLS", "AUTH PLAIN"}}, "another name"},
		{"the same from the start", withTLS, &fake{certificate: other, fromStart: true, offers: []string{"AUTH PLAIN"}}, "another name"},
		{"plain server behind smtps", withTLS, &fake{offers: []string{"AUTH PLAIN"}}, "write smtp:// instead"},
		{"no known way", withTLS, &fake{fromStart: true, offers: []string{"AUTH XOAUTH2"}}, "does not offer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := serve(t, c.server)
			checkFault(t, senderTo(t, c.address, f).Send(t.Context(), sample(Test)), false, c.want)
			if f.signIn != "" || f.saw("AUTH") || f.saw("TLS AUTH") || f.saw("MAIL") || f.saw("TLS MAIL") {
				t.Errorf("sent too much: %q", f.commands)
			}
		})
	}

	t.Run("certificate that has ended", func(t *testing.T) {
		ended, roots := certificateFor(t, "mail.example.com", time.Now().Add(-time.Hour))
		s := senderTo(t, withStartTLS, serve(t, &fake{certificate: ended, offers: []string{"STARTTLS", "AUTH PLAIN"}}))
		s.roots = roots
		checkFault(t, s.Send(t.Context(), sample(Test)), false, "expired")
	})
}

func TestCheck(t *testing.T) {
	f := serve(t, &fake{offers: []string{"STARTTLS", "AUTH PLAIN"}})
	if err := senderTo(t, withStartTLS, f).Check(t.Context()); err != nil {
		t.Error(err)
	}
	if !f.saw("TLS QUIT") || f.saw("TLS MAIL") {
		t.Errorf("commands %q", f.commands)
	}
	f = serve(t, &fake{offers: []string{"STARTTLS", "AUTH PLAIN"}, answers: map[string]string{"AUTH": "535 no"}})
	checkFault(t, senderTo(t, withStartTLS, f).Check(t.Context()), false, "refuses the password (535)")
}

func TestSettings(t *testing.T) {
	for address, want := range map[string]struct {
		server     string
		encryption encryption
	}{
		"smtps://name:word@mail.example.com":          {"mail.example.com:465", fromStart},
		"smtps://localhost:1465":                      {"localhost:1465", fromStart},
		"smtp://name:word@mail.example.com":           {"mail.example.com:587", afterHello},
		"smtp://mail.example.com:25/":                 {"mail.example.com:25", afterHello},
		"smtp://relay:25?tls=off":                     {"relay:25", none},
		"smtp://localhost:1025":                       {"localhost:1025", none},
		"smtp://name:word@[::1]:1025":                 {"[::1]:1025", none},
		"smtp://127.0.0.1.example.com":                {"127.0.0.1.example.com:587", afterHello},
		"smtp://localhost.example.com":                {"localhost.example.com:587", afterHello},
		"smtp://name:word@localhost@mail.example.com": {"mail.example.com:587", afterHello},
		"smtp://name:word@localhost?tls=off":          {"localhost:587", none},
	} {
		s, err := NewSender(address, "tasks@example.com", installation)
		if err != nil {
			t.Errorf("%s: %v", address, err)
		} else if s.server != want.server || s.encryption != want.encryption {
			t.Errorf("%s: %s, %d", address, s.server, s.encryption)
		}
	}
	for _, address := range []string{
		"", "mail.example.com", "http://mail.example.com", "smtp://", "smtps://name:hidden#x@mail.example.com",
		"smtps://name:hid/den@mail.example.com", "smtps://name:hid?den@mail.example.com", "smtps://name:hid%zz@mail.example.com",
		"smtps://name@mail.example.com", "smtps://:hidden@mail.example.com", "smtps://mail.example.com?tls=off", "smtp://mail.example.com?tls=no",
		"smtp://name:hidden@relay?tls=off", "smtp://name:hidden@mail.example.com:port", "smtp://mail.example.com/hidden",
	} {
		if _, err := NewSender(address, "tasks@example.com", installation); err == nil {
			t.Errorf("%s was accepted", address)
		} else if !strings.Contains(err.Error(), "TASKPRO_SMTP_URL") || strings.Contains(err.Error(), "hid") {
			t.Errorf("%s: %v", address, err)
		}
	}
	if _, err := NewSender("x", "no address", installation); err == nil || !strings.Contains(err.Error(), "TASKPRO_SMTP_URL") || !strings.Contains(err.Error(), "TASKPRO_MAIL_FROM") {
		t.Errorf("not both faults: %v", err)
	}
	for host, want := range map[string]string{"tasks.example.com": "tasks.example.com", "192.0.2.1": "localhost", "::1": "localhost", "aufgäben.example.com": "localhost"} {
		if got := helloName(host); got != want {
			t.Errorf("%s introduces itself as %s", host, got)
		}
	}
}
