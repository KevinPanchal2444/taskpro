package mail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	netmail "net/mail"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/wneessen/go-mail/smtp"
)

// Sender hands mails to one mail server. It keeps no connection open and can be used by several jobs at once.
type Sender struct {
	installation *url.URL
	from         *netmail.Address

	host, server   string // server is host:port
	encryption     encryption
	name, password string

	limit time.Duration  // for one mail, from connecting to the last answer
	roots *x509.CertPool // nil: those of the system
}

type encryption int

const (
	fromStart  encryption = iota // smtps://
	afterHello                   // smtp://, with STARTTLS
	none
)

// NewSender takes TASKPRO_SMTP_URL, TASKPRO_MAIL_FROM and TASKPRO_URL. Its faults never repeat the address, which
// contains a password.
func NewSender(smtpURL, from string, installation *url.URL) (*Sender, error) {
	s := &Sender{installation: installation, limit: time.Minute}
	var faults []error
	if err := s.readServer(smtpURL); err != nil {
		faults = append(faults, fmt.Errorf("TASKPRO_SMTP_URL %w", err))
	}
	var err error
	if s.from, err = netmail.ParseAddress(from); err != nil {
		faults = append(faults, errors.New(`TASKPRO_MAIL_FROM must be an address such as tasks@example.com or "Tasks <tasks@example.com>"`))
	}
	if len(faults) > 0 {
		return nil, errors.Join(faults...)
	}
	return s, nil
}

func (s *Sender) readServer(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.Fragment != "" || u.RawQuery != "" && u.RawQuery != "tls=off" {
		return errors.New("must look like smtps://name:password@mail.example.com:465. In the name and the password, write / as %2F, # as %23, ? as %3F, @ as %40 and % as %25")
	}
	s.host = u.Hostname()
	port := u.Port()
	switch u.Scheme {
	case "smtps":
		s.encryption = fromStart
		if port == "" {
			port = "465"
		}
	case "smtp":
		s.encryption = afterHello
		if port == "" {
			port = "587"
		}
	default:
		return errors.New("must begin with smtps:// or smtp://")
	}
	s.server = net.JoinHostPort(s.host, port)
	s.name = u.User.Username()
	s.password, _ = u.User.Password()
	if (s.name == "") != (s.password == "") {
		return errors.New("needs both a name and a password, or neither")
	}

	ip := net.ParseIP(s.host)
	thisComputer := s.host == "localhost" || ip != nil && ip.IsLoopback()
	switch {
	case u.RawQuery != "" && s.encryption == fromStart:
		return errors.New("asks for encryption with smtps:// and switches it off with tls=off. Remove one of them")
	case u.RawQuery != "" && s.name != "" && !thisComputer:
		return errors.New("would send the password unencrypted to another computer. Remove tls=off, or the name and the password")
	case u.RawQuery != "" || thisComputer && s.encryption == afterHello:
		s.encryption = none
	}
	return nil
}

// Send delivers one mail. If the fault is ErrNever, another try is useless.
func (s *Sender) Send(ctx context.Context, m Mail) error {
	to, message, err := s.build(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.limit)
	defer cancel()
	c, err := s.connect(ctx)
	if err != nil {
		return err
	}
	// Asking for SMTPUTF8 without need makes the mail undeliverable for older servers further on.
	c.SkipSMTPUTF8(isASCII(s.from.Address + to.Address))
	if err := c.Mail((&netmail.Address{Address: s.from.Address}).String()); err != nil {
		return s.fault(ctx, "the sender", err)
	}
	if err := c.Rcpt(to.String()); err != nil {
		never := ErrRecipient
		var answer *textproto.Error
		if errors.As(err, &answer) && strings.HasPrefix(enhancedCode.FindString(answer.Msg), "5.7.") {
			never = ErrNever // "not allowed", such as passing mails on for this sender: it would refuse everybody
		}
		return final(never, err, s.fault(ctx, "the recipient", err))
	}
	w, err := c.Data()
	if err != nil {
		return final(ErrNever, err, s.fault(ctx, "the mail", err))
	}
	if _, err := w.Write(message); err != nil {
		return s.fault(ctx, "the mail", err)
	}
	if err := w.Close(); err != nil {
		return final(ErrNever, err, s.fault(ctx, "the mail", err))
	}
	_ = c.Quit() // the mail is delivered; a fault now must not send it again
	return nil
}

// Check connects and signs in without sending anything.
func (s *Sender) Check(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, s.limit)
	defer cancel()
	c, err := s.connect(ctx)
	if err == nil {
		_ = c.Quit()
	}
	return err
}

// connect opens a connection that closes when ctx ends.
func (s *Sender) connect(ctx context.Context) (*smtp.Client, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", s.server)
	if err != nil {
		return nil, s.fault(ctx, "the connection", err)
	}
	context.AfterFunc(ctx, func() { _ = conn.Close() })
	config := &tls.Config{ServerName: s.host, RootCAs: s.roots, MinVersion: tls.VersionTLS12}
	if s.encryption == fromStart {
		conn = tls.Client(conn, config)
	}
	c, err := smtp.NewClient(conn, s.host)
	if err != nil {
		return nil, s.fault(ctx, "the connection", err)
	}
	if err := c.Hello(helloName(s.installation.Hostname())); err != nil {
		return nil, s.fault(ctx, "the connection", err)
	}
	if s.encryption == afterHello {
		if offered, _ := c.Extension("STARTTLS"); !offered {
			return nil, fmt.Errorf("%s offers no encryption (STARTTLS). If only your own network lies between, add ?tls=off to TASKPRO_SMTP_URL", s.server)
		}
		if err := c.StartTLS(config); err != nil {
			return nil, s.fault(ctx, "encryption", err)
		}
	}
	if s.name == "" {
		return c, nil
	}
	_, ways := c.Extension("AUTH")
	var auth smtp.Auth
	switch ways := " " + ways + " "; {
	case strings.Contains(ways, " PLAIN "):
		auth = smtp.PlainAuth("", s.name, s.password, s.host, s.encryption == none)
	case strings.Contains(ways, " LOGIN "):
		auth = smtp.LoginAuth(s.name, s.password, s.host, s.encryption == none)
	default:
		return nil, fmt.Errorf("%s does not offer to sign in with a password (PLAIN or LOGIN)", s.server)
	}
	if err := c.Auth(auth); err != nil {
		return nil, s.fault(ctx, "the password", err)
	}
	return c, nil
}

var (
	hostName     = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*$`)
	enhancedCode = regexp.MustCompile(`^[245]\.\d{1,3}\.\d{1,3}\b`)
)

// helloName introduces the installation. The name of a container says nothing and some servers refuse it.
func helloName(host string) string {
	if !hostName.MatchString(host) || net.ParseIP(host) != nil {
		return "localhost"
	}
	return host
}

// fault says in words what happened. The server's own words are left out, because they often contain the recipient's
// address and could contain the password.
func (s *Sender) fault(ctx context.Context, what string, err error) error {
	var answer *textproto.Error
	var certificate *tls.CertificateVerificationError
	var noTLS tls.RecordHeaderError
	var network *net.OpError
	switch {
	case errors.As(err, &answer):
		code := strings.TrimSpace(fmt.Sprint(answer.Code, " ", enhancedCode.FindString(answer.Msg)))
		return fmt.Errorf("%s refuses %s (%s)", s.server, what, code)
	case errors.As(err, &certificate):
		return fmt.Errorf("the certificate of %s is not valid: %s", s.server, wrong(certificate.Err))
	case errors.As(err, &noTLS):
		return fmt.Errorf("%s does not begin with encryption. If it uses STARTTLS, write smtp:// instead of smtps://", s.server)
	case errors.Is(ctx.Err(), context.Canceled):
		return fmt.Errorf("sending through %s was stopped: %w", s.server, context.Canceled)
	case ctx.Err() != nil:
		return fmt.Errorf("%s did not answer in time", s.server)
	case errors.As(err, &network):
		return fmt.Errorf("no connection to %s: %w", s.server, network)
	}
	return fmt.Errorf("%s broke off the connection or gave an answer that is not SMTP", s.server)
}

// wrong names the fault of a certificate. Go's own text repeats names from it, and those are the words of a stranger.
func wrong(err error) string {
	var maker x509.UnknownAuthorityError
	var name x509.HostnameError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.As(err, &maker):
		return "this computer does not know its maker"
	case errors.As(err, &name):
		return "it is for another name"
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return "it has expired or does not count yet"
	}
	return "it does not follow the rules for certificates"
}

// final adds never, which is ErrNever or ErrRecipient, if the server refused this recipient or this mail for good. A
// refused password or sender is different: the administrator can correct the settings, and the waiting mails then go out.
func final(never, err, fault error) error {
	var answer *textproto.Error
	if errors.As(err, &answer) && answer.Code >= 500 {
		return fmt.Errorf("%w: %w", never, fault)
	}
	return fault
}

func isASCII(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r > 127 }) < 0
}
