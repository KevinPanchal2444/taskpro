// Package mail builds the mails of Taskpro and hands them to the customer's mail server.
package mail

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	netmail "net/mail"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	gomail "github.com/wneessen/go-mail"
)

// ErrNever marks faults that another try cannot repair. All others are worth trying again.
var ErrNever = errors.New("this mail cannot be sent")

// ErrRecipient is the part of ErrNever that says nothing about the mail server: only this address is wrong.
var ErrRecipient = fmt.Errorf("%w to this recipient", ErrNever)

// Kind names a mail. Its words are in texts/, under the same name.
type Kind string

const (
	ResetPassword     Kind = "reset_password"
	ConfirmAddress    Kind = "confirm_address"
	AddressChanging   Kind = "address_changing" // goes to the old address
	Invitation        Kind = "invitation"
	ProjectInvitation Kind = "project_invitation"
	PasswordStopped   Kind = "password_stopped"   // after too many wrong tries
	ProviderConnected Kind = "provider_connected" // an account of a provider signs in to this one from now on
	SecondStepOn      Kind = "second_step_on"
	SecondStepOff     Kind = "second_step_off"
	Test              Kind = "test"
	WebhookOff        Kind = "webhook_off" // nothing has arrived there for days
	OwnerNamed        Kind = "owner_named" // by an administrator of the installation
	BackupOld         Kind = "backup_old"
	CertificateEnds   Kind = "certificate_ends"
	SpaceLow          Kind = "space_low"
	Unread            Kind = "unread" // everything that somebody has not read in the inbox of a workspace
)

var pages = map[Kind]struct {
	path   string
	secret bool // the link carries a token
}{
	ResetPassword:     {"/reset", true},
	ConfirmAddress:    {"/confirm-email", true},
	AddressChanging:   {"/stop-email-change", true},
	Invitation:        {"/invite", true},
	ProjectInvitation: {"/invite", true},
	PasswordStopped:   {"/forgot-password", false},
	ProviderConnected: {"/account/security", false},
	SecondStepOn:      {"/account/security", false},
	SecondStepOff:     {"/account/security", false},
	Test:              {"/", false},
	BackupOld:         {"/admin/state", false},
	CertificateEnds:   {"/admin/state", false},
	SpaceLow:          {"/admin/state", false},
	OwnerNamed:        {"/w/", false}, // and the people of the workspace
	Unread:            {"/w/", false}, // and the workspace
	WebhookOff:        {"/w/", false}, // and where the webhook is
}

// Job asks for one mail. The worker finds the recipient, the names and the link with the id when it sends.
type Job struct {
	Mail Kind      `json:"mail"`
	ID   uuid.UUID `json:"id"` // of the row in auth.email_tokens or invitations, of the newest entry of an inbox for Unread, of a webhook, or of the person

	Workspace uuid.UUID `json:"workspace,omitzero"` // both only for OwnerNamed
	Owner     uuid.UUID `json:"owner,omitzero"`
}

func (Job) Kind() string  { return "send_mail" }
func (Job) Queue() string { return "now" }

// Priority lets a new password overtake thousands of invitations and news.
func (j Job) Priority() int {
	if j.Mail == Invitation || j.Mail == ProjectInvitation || j.Mail == Unread {
		return 2
	}
	return 1
}

type Mail struct {
	Kind     Kind
	ID       string // the same for every try, so that mail programs can recognise a second copy
	To       string
	Language string // of the person, such as "en" or "en-GB"
	Token    string // the secret part of the link

	// Typed by strangers. Needed only by the mails that mention them.
	Person, Workspace, Project string

	Receiver string // only for WebhookOff: the host of its address
	Slug     string // of the workspace, for Unread, OwnerNamed and WebhookOff, which adds /p/ and the key of its project

	// Only for Unread.
	News []News
	More bool // there is more than News says
}

// News is one entry of an inbox.
type News struct {
	What                                  string // the name of its sentence in texts/
	Key                                   string // of the task, such as OPS-12
	Count                                 int
	Person, Title, Project, Status, Quote string // typed by strangers
}

// Link is the address behind the button of a mail. It is built from the installation's address and nothing else.
func Link(installation *url.URL, kind Kind, token string) string {
	page := pages[kind]
	link := (&url.URL{Scheme: installation.Scheme, Host: installation.Host, Path: page.path}).String()
	if page.secret {
		link += "#" + token // what follows # never reaches a log or another website
	}
	return link
}

type words struct {
	Note    string // for translators
	Subject string
	Text    []string
	Button  string
	Why     string // why the person gets this mail, and what to do if it is unexpected
}

type language struct {
	About    string // for translators
	Link     string // stands above the link that is written out
	Choose   string // stands above the link to the page on which one chooses which news come by mail
	Somebody string // in the place of a name that is not known
	More     string
	News     map[string]string
	Mails    map[Kind]words
}

var (
	//go:embed texts/*.json
	textFiles embed.FS
	languages = readLanguages()

	//go:embed layout.html
	layoutFile string
	layout     = template.Must(template.New("").Parse(layoutFile))
)

func readLanguages() map[string]language {
	files, err := textFiles.ReadDir("texts")
	if err != nil {
		panic(err)
	}
	all := map[string]language{}
	for _, file := range files {
		data, err := textFiles.ReadFile("texts/" + file.Name())
		if err != nil {
			panic(err)
		}
		var l language
		if err := json.Unmarshal(data, &l); err != nil {
			panic(fmt.Errorf("%s: %w", file.Name(), err))
		}
		all[strings.TrimSuffix(file.Name(), path.Ext(file.Name()))] = l
	}
	return all
}

// chooseLanguage takes "de-AT", else "de", else English.
func chooseLanguage(wanted string) string {
	short, _, _ := strings.Cut(wanted, "-")
	for _, name := range []string{wanted, short} {
		if _, ok := languages[name]; ok {
			return name
		}
	}
	return "en"
}

type rendered struct{ subject, text, html string }

func render(m Mail, installation *url.URL) (rendered, error) {
	name := chooseLanguage(m.Language)
	lang := languages[name]
	w := lang.Mails[m.Kind]
	link := Link(installation, m.Kind, m.Token)
	if m.Kind == Unread {
		link += m.Slug + "/inbox"
	}
	if m.Kind == WebhookOff {
		link += m.Slug + "/settings/webhooks"
	}
	if m.Kind == OwnerNamed {
		link += m.Slug + "/settings/people"
	}

	places := []string{"{host}", installation.Host}
	safe := []string{"{host}", html.EscapeString(installation.Host)}
	mentioned := w.Subject + strings.Join(w.Text, "") + w.Why
	for _, p := range [][2]string{{"{person}", m.Person}, {"{workspace}", m.Workspace}, {"{project}", m.Project}, {"{receiver}", m.Receiver}} {
		if p[1] == "" && strings.Contains(mentioned, p[0]) {
			return rendered{}, fmt.Errorf("%w: %s needs %s", ErrNever, m.Kind, p[0])
		}
		value := harmless(p[1])
		places = append(places, p[0], value)
		safe = append(safe, p[0], "<bdi>"+html.EscapeString(value)+"</bdi>")
	}
	// A Replacer goes through the text once, so a workspace called "{person}" stays what it is.
	plain, rich := strings.NewReplacer(places...), strings.NewReplacer(safe...)
	toHTML := func(s string) template.HTML {
		return template.HTML(rich.Replace(html.EscapeString(s))) // #nosec G203 -- the text and every name in safe are escaped
	}

	page := struct {
		Language, Title    string
		Heading, Why       template.HTML
		Text               []template.HTML
		Button, Hint, Link string
		News               []shownNews
		More, Choose       string
		Settings           string
	}{Language: name, Title: plain.Replace(w.Subject), Heading: toHTML(w.Subject), Why: toHTML(w.Why), Button: w.Button, Hint: lang.Link, Link: link}
	var text strings.Builder
	for _, paragraph := range w.Text {
		page.Text = append(page.Text, toHTML(paragraph))
		text.WriteString(plain.Replace(paragraph) + "\n\n")
	}
	for _, n := range m.News {
		shown, plain, err := lang.tell(n, Link(installation, Unread, "")+m.Slug+"/t/")
		if err != nil {
			return rendered{}, err
		}
		page.News = append(page.News, shown)
		text.WriteString(plain + "\n")
	}
	if m.More {
		page.More = lang.More
		text.WriteString(lang.More + "\n\n")
	}
	text.WriteString(w.Button + ":\n" + link + "\n\n" + plain.Replace(w.Why) + "\n")
	if m.Kind == Unread {
		page.Choose, page.Settings = lang.Choose, (&url.URL{Scheme: installation.Scheme, Host: installation.Host, Path: "/account/notifications"}).String()
		text.WriteString("\n" + page.Choose + "\n" + page.Settings + "\n")
	}

	var out bytes.Buffer
	if err := layout.Execute(&out, page); err != nil {
		return rendered{}, err
	}
	return rendered{page.Title, text.String(), out.String()}, nil
}

type shownNews struct {
	Sentence template.HTML
	Quote    string
}

// tell writes one entry of the inbox for both parts of a mail. In the HTML the task is a link; its key follows tasks.
func (l language) tell(n News, tasks string) (shownNews, string, error) {
	sentence, known := l.News[n.What]
	if !known {
		return shownNews{}, "", fmt.Errorf("%w: unknown news %q", ErrNever, n.What)
	}
	if n.Person == "" {
		n.Person = l.Somebody
	}
	title := harmless(n.Title)
	places := []string{"{task}", n.Key + " " + title, "{count}", strconv.Itoa(n.Count)}
	safe := []string{"{task}", `<a class="link" href="` + html.EscapeString(tasks+url.PathEscape(n.Key)) + `" style="color: #0b5c69; text-decoration: underline;">` +
		html.EscapeString(n.Key) + " <bdi>" + html.EscapeString(title) + "</bdi></a>", "{count}", strconv.Itoa(n.Count)}
	for _, p := range [][2]string{{"{person}", n.Person}, {"{project}", n.Project}, {"{status}", n.Status}} {
		value := harmless(p[1])
		places = append(places, p[0], value)
		safe = append(safe, p[0], "<bdi>"+html.EscapeString(value)+"</bdi>")
	}
	shown := shownNews{Sentence: template.HTML(strings.NewReplacer(safe...).Replace(html.EscapeString(sentence)))} // #nosec G203 -- the sentence and everything in safe are escaped
	text := "- " + strings.NewReplacer(places...).Replace(sentence) + "\n"
	if n.Quote != "" {
		shown.Quote = "“" + harmless(n.Quote) + "”"
		text += "  " + shown.Quote + "\n"
	}
	return shown, text, nil
}

const gap = '\u200b' // a space without width

// harmless makes a name that a stranger typed safe to show. Mail programs turn "evil.example.com" into a link by
// themselves, and decode "=?utf-8?q?…?=" in a subject. An invisible gap in the right place stops both, and the name
// still looks as it was typed.
func harmless(name string) string {
	var out strings.Builder
	var before rune
	for _, r := range strings.Join(strings.Fields(strings.ToValidUTF8(name, "")), " ") {
		// Invisible signs can turn the direction of the text around them. Only two are kept: Persian and emoji need them.
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d' {
			continue
		}
		if strings.ContainsRune(".。．｡@:", before) && r != ' ' || before == '=' && r == '?' {
			out.WriteRune(gap)
		}
		out.WriteRune(r)
		before = r
	}
	if out.Len() == 0 {
		return "?"
	}
	return out.String()
}

var tokenForm = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)

// build returns the recipient and the finished message. Its faults do not name the recipient.
func (s *Sender) build(m Mail) (to *netmail.Address, message []byte, err error) {
	page, known := pages[m.Kind]
	if !known {
		return nil, nil, fmt.Errorf("%w: unknown kind %q", ErrNever, m.Kind)
	}
	if !tokenForm.MatchString(m.ID) || page.secret && !tokenForm.MatchString(m.Token) {
		return nil, nil, fmt.Errorf("%w: %s without a usable id or token", ErrNever, m.Kind)
	}
	to, err = netmail.ParseAddress(m.To)
	if err != nil || to.Address != m.To {
		return nil, nil, fmt.Errorf("%w: the address is not valid", ErrRecipient)
	}
	r, err := render(m, s.installation)
	if err != nil {
		return nil, nil, err
	}

	msg := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	msg.FromMailAddress(s.from)
	msg.ToMailAddress(to)
	msg.Subject(r.subject)
	_, domain, _ := strings.Cut(s.from.Address, "@")
	msg.SetMessageIDWithValue(m.ID + "@" + domain)
	msg.SetGenHeader("Auto-Submitted", "auto-generated")
	msg.SetGenHeader("X-Auto-Response-Suppress", "OOF, AutoReply") // the same for Exchange
	msg.SetBodyString(gomail.TypeTextPlain, r.text)
	msg.AddAlternativeString(gomail.TypeTextHTML, r.html)
	var out bytes.Buffer
	if _, err := msg.WriteTo(&out); err != nil {
		return nil, nil, err
	}
	return to, out.Bytes(), nil
}
