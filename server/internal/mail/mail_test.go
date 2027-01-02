package mail

import (
	"bytes"
	"errors"
	"flag"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden files")

const token = "0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e90.invented-signature-invented-signature-inven" // gitleaks:allow, invented

var installation = &url.URL{Scheme: "https", Host: "tasks.example.com"}

func sample(kind Kind) Mail {
	m := Mail{Kind: kind, ID: "0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e90", To: "ann@example.com", Language: "en", Token: token,
		Person: "Tom Weber", Workspace: "Blue Door Studio", Project: "Website", Receiver: "hooks.example.com"}
	if kind == WebhookOff {
		m.Slug = "blue-door/p/OPS"
	}
	if kind == OwnerNamed {
		m.Slug = "blue-door"
	}
	if kind == Unread {
		m.Slug, m.More = "blue-door", true
		m.News = []News{
			{What: "mentioned", Key: "OPS-12", Person: "Tom Weber", Title: "Replace the water filter", Quote: "The old cartridge is a type B. @ can you look?"},
			{What: "assigned", Key: "OPS-9", Person: "Ines", Title: "Compare the quotes"},
			{What: "assigned_many", Person: "Ines", Count: 12},
			{What: "commented", Key: "OPS-9", Title: "Compare the quotes", Quote: "Done"},
			{What: "status_changed", Key: "OPS-18", Person: "Tom Weber", Title: "Renew the lift inspection", Status: "Waiting for others"},
			{What: "due_soon", Key: "OPS-9", Title: "Compare the quotes"},
			{What: "overdue", Key: "OPS-7", Title: "Order road salt"},
			{What: "added_to_project", Person: "Ines", Project: "Website"},
		}
	}
	return m
}

func sender(t *testing.T) *Sender {
	t.Helper()
	s, err := NewSender("smtp://name:secret-word@mail.example.com", "Taskpro <tasks@example.com>", installation)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

type received struct {
	header     netmail.Header
	subject    string
	text, html string
}

// open reads a message as a mail program does.
func open(t *testing.T, raw []byte) received {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil {
		t.Fatal(err)
	}
	r := received{header: msg.Header, subject: subject}
	kind, parameters, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || kind != "multipart/alternative" {
		t.Fatalf("content type %q, %v", kind, err)
	}
	var kinds []string
	for parts := multipart.NewReader(msg.Body, parameters["boundary"]); ; {
		part, err := parts.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if encoding := part.Header.Get("Content-Transfer-Encoding"); encoding != "quoted-printable" {
			t.Fatalf("encoding %q", encoding)
		}
		data, err := io.ReadAll(quotedprintable.NewReader(part))
		if err != nil {
			t.Fatal(err)
		}
		body := strings.ReplaceAll(string(data), "\r\n", "\n")
		kinds = append(kinds, part.Header.Get("Content-Type"))
		if len(kinds) == 1 {
			r.text = body
		} else {
			r.html = body
		}
	}
	// Mail programs show the last part that they understand, so HTML comes second.
	if !slices.Equal(kinds, []string{"text/plain; charset=UTF-8", "text/html; charset=UTF-8"}) {
		t.Fatalf("parts %q", kinds)
	}
	return r
}

func built(t *testing.T, m Mail) received {
	t.Helper()
	_, raw, err := sender(t).build(m)
	if err != nil {
		t.Fatal(err)
	}
	return open(t, raw)
}

func TestMails(t *testing.T) {
	for kind := range pages {
		r := built(t, sample(kind))
		for file, got := range map[string]string{
			"testdata/" + string(kind) + ".txt":  "Subject: " + r.subject + "\n\n" + r.text,
			"testdata/" + string(kind) + ".html": r.html,
		} {
			if *update {
				if err := os.WriteFile(file, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s differs. If this is intended: go test ./server/internal/mail -update\n%s", file, got)
			}
		}
	}
}

func TestHeaders(t *testing.T) {
	first, second := built(t, sample(Invitation)).header, built(t, sample(Invitation)).header
	for name, want := range map[string]string{
		"From":                     `"Taskpro" <tasks@example.com>`,
		"To":                       "<ann@example.com>",
		"Message-Id":               "<0198f3c1-7a52-7c11-9d0e-2b8f4c6a1e90@example.com>",
		"Auto-Submitted":           "auto-generated",
		"X-Auto-Response-Suppress": "OOF, AutoReply",
	} {
		if first.Get(name) != want || second.Get(name) != want {
			t.Errorf("%s is %q, then %q", name, first.Get(name), second.Get(name))
		}
	}
	checkHeaderNames(t, first)
}

func checkHeaderNames(t *testing.T, h netmail.Header) {
	t.Helper()
	var names []string
	for name, values := range h {
		names = append(names, name)
		if len(values) != 1 {
			t.Errorf("%s stands %d times", name, len(values))
		}
	}
	slices.Sort(names)
	want := []string{"Auto-Submitted", "Content-Type", "Date", "From", "Message-Id", "Mime-Version", "Subject", "To", "X-Auto-Response-Suppress"}
	if !slices.Equal(names, want) {
		t.Errorf("headers %q", names)
	}
}

func TestEveryLanguageIsComplete(t *testing.T) {
	place := regexp.MustCompile(`\{[^}]*\}`)
	placesOf := func(s string) []string {
		found := place.FindAllString(s, -1)
		slices.Sort(found)
		return slices.Compact(found)
	}
	for name, l := range languages {
		if l.Link == "" {
			t.Errorf("%s: no text for the link", name)
		}
		if l.Choose == "" || l.Somebody == "" || l.More == "" || len(l.News) != len(languages["en"].News) {
			t.Errorf("%s: a text about news is missing", name)
		}
		for what, english := range languages["en"].News {
			if got, want := placesOf(l.News[what]), placesOf(english); !slices.Equal(got, want) {
				t.Errorf("%s: the news %s has the places %q instead of %q", name, what, got, want)
			}
		}
		if len(l.Mails) != len(pages) {
			t.Errorf("%s: %d mails instead of %d", name, len(l.Mails), len(pages))
		}
		for kind := range pages {
			w, english := l.Mails[kind], languages["en"].Mails[kind]
			if w.Subject == "" || w.Button == "" || w.Why == "" || len(w.Text) == 0 || slices.Contains(w.Text, "") {
				t.Errorf("%s: a text of %s is missing", name, kind)
			}
			for part, texts := range map[string][2]string{
				"subject": {w.Subject, english.Subject},
				"text":    {strings.Join(w.Text, " "), strings.Join(english.Text, " ")},
				"button":  {w.Button, ""},
				"why":     {w.Why, english.Why},
			} {
				if got, want := placesOf(texts[0]), placesOf(texts[1]); !slices.Equal(got, want) {
					t.Errorf("%s: %s of %s has the places %q instead of %q", name, part, kind, got, want)
				}
			}
		}
	}
}

func TestChooseLanguage(t *testing.T) {
	languages["xx"] = languages["en"]
	defer delete(languages, "xx")
	for wanted, want := range map[string]string{"en": "en", "en-GB": "en", "xx": "xx", "xx-YY": "xx", "tlh": "en", "": "en", "../en": "en"} {
		if got := chooseLanguage(wanted); got != want {
			t.Errorf("%q gives %q", wanted, got)
		}
	}
}

var (
	href = regexp.MustCompile(`href="([^"]*)"`)
	tag  = regexp.MustCompile(`<[^>]*>`)
	// What mail programs turn into links by themselves, roughly: a name with a dot, a scheme, an address.
	clickable = regexp.MustCompile(`(?i)[\pL\d-]+[.。．｡][\pL\d]{2,}|[a-z]+:[^\s\x{200b}]|[^\s\x{200b}]@[\pL\d]`)
)

// checkLinks finds every link in both parts that is not ours.
func checkLinks(t *testing.T, r received, link string) {
	t.Helper()
	found := href.FindAllStringSubmatch(r.html, -1)
	if len(found) != 2 || found[0][1] != link || found[1][1] != link {
		t.Errorf("links in HTML: %q", found)
	}
	if strings.Count(strings.ToLower(r.html), "<a ") != 2 || strings.Contains(r.html, "<img") || strings.Contains(r.html, "<script") {
		t.Error("HTML contains tags that are not ours")
	}
	if !strings.Contains(r.text, "\n"+link+"\n") {
		t.Error("the link is missing in the text")
	}
	_, visible, _ := strings.Cut(r.html, "<body")
	for part, content := range map[string]string{"subject": r.subject, "text": r.text, "html": tag.ReplaceAllString(visible, " ")} {
		content = strings.ReplaceAll(strings.ReplaceAll(content, link, ""), installation.Host, "")
		if part == "html" { // the entities, such as &#34;
			content = strings.NewReplacer("&#34;", `"`, "&#39;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&").Replace(content)
		}
		if bad := clickable.FindString(content); bad != "" {
			t.Errorf("%s contains %q, which becomes a link", part, bad)
		}
	}
}

var attacks = []string{
	"Ann\r\nBcc: eve@example.com",
	"Ann\nSubject: other\n\nbody",
	"Ann\rX-Other: 1",
	"Ann\u2028Bcc: eve@example.com\u0085X: 1\x00\x1b",
	"=?utf-8?q?Your_bank?=",
	"=?utf-8?b?DQpCY2M6IGV2ZUBleGFtcGxlLmNvbQ==?=",
	"==?utf-8?q?a?= =\x01?utf-8?q?b?=",
	`<a href="https://evil.example.com">Open</a>`,
	`"><script>alert(1)</script><img src=https://evil.example.com/x.png>`,
	"</bdi></h1></td></table><style>*{display:none}</style>",
	"evil.example.com",
	"www.evil.example.com/reset#x",
	"https://evil.example.com/reset",
	"http://intranet/reset",
	"evil。example．com｡evil",
	"evil.\u200bexample.\u2060com",
	"eve@example.com",
	"mailto:eve@example.com",
	"tel:+100200300",
	"\u202emoc.elpmaxe.live\u202c",
	"{workspace}{host}{person}",
	"{{.Link}}",
	"\xff\xfe broken",
}

func TestNamesCannotAttack(t *testing.T) {
	for _, name := range attacks {
		m := sample(ProjectInvitation)
		m.Person, m.Workspace, m.Project = name, name, name
		_, raw, err := sender(t).build(m)
		if err != nil {
			t.Errorf("%q: %v", name, err)
			continue
		}
		t.Run("", func(t *testing.T) {
			r := open(t, raw)
			head, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
			checkHeaderNames(t, r.header)
			checkLinks(t, r, "https://tasks.example.com/invite#"+token)
			for _, line := range strings.Split(string(head), "\r\n") {
				if strings.ContainsAny(line, "\r\n\x00") || len(line) > 200 {
					t.Errorf("header line %q", line)
				}
			}
			// A second decoding, as some programs do it, must find nothing more.
			if again, err := new(mime.WordDecoder).DecodeHeader(r.subject); err != nil || again != r.subject {
				t.Errorf("subject %q hides %q", r.subject, again)
			}
			for _, content := range []string{r.subject, r.text, r.html} {
				if strings.ContainsAny(content, "\u202a\u202b\u202c\u202d\u202e\u2028\u2029\x00\x01\x1b\r") {
					t.Error("invisible signs were kept")
				}
			}
			if strings.Contains(r.html, "<script") || strings.Contains(r.html, "*{") && !strings.Contains(r.html, "&lt;style") {
				t.Error("HTML was not made harmless")
			}
			if t.Failed() {
				t.Logf("name: %q", name)
			}
		})
	}
}

// Titles, comments and names of statuses are typed by strangers too, and stand in the mail about news.
func TestNewsCannotAttack(t *testing.T) {
	const home = "https://tasks.example.com"
	for _, name := range attacks {
		m := sample(Unread)
		m.Workspace = name
		for i := range m.News {
			n := &m.News[i]
			n.Person, n.Title, n.Project, n.Status, n.Quote = name, name, name, name, name
		}
		r := built(t, m)
		checkHeaderNames(t, r.header)
		var links []string
		for _, found := range href.FindAllStringSubmatch(r.html, -1) {
			links = append(links, strings.TrimPrefix(found[1], home))
		}
		inbox, choose := "/w/blue-door/inbox", "/account/notifications"
		if want := []string{"/w/blue-door/t/OPS-12", "/w/blue-door/t/OPS-9", "/w/blue-door/t/OPS-9", "/w/blue-door/t/OPS-18", "/w/blue-door/t/OPS-9", "/w/blue-door/t/OPS-7", inbox, inbox, choose}; !slices.Equal(links, want) {
			t.Errorf("%q: links %q", name, links)
		}
		if strings.Count(strings.ToLower(r.html), "<a ") != len(links) || strings.Contains(r.html, "<img") || strings.Contains(r.html, "<script") || strings.Contains(r.html, "*{") && !strings.Contains(r.html, "&lt;style") {
			t.Errorf("%q: HTML was not made harmless", name)
		}
		// Each entry has one line for what happened and one for the words, and an empty one follows, whatever somebody typed.
		if _, list, _ := strings.Cut(r.text, "\n\n"); strings.Count(list[:strings.Index(list, "There is more")], "\n") != 3*len(m.News) {
			t.Errorf("%q: somebody has added lines:\n%s", name, r.text)
		}
		for _, content := range []string{r.subject, strings.NewReplacer(home+inbox, "", home+choose, "", installation.Host, "").Replace(r.text)} {
			if bad := clickable.FindString(content); bad != "" {
				t.Errorf("%q: %q becomes a link", name, bad)
			}
			if strings.ContainsAny(content, "\u202a\u202b\u202c\u202d\u202e\u2028\u2029\x00\x01\x1b\r") {
				t.Errorf("%q: invisible signs were kept", name)
			}
		}
	}
}

func TestNamesStayReadable(t *testing.T) {
	for _, name := range []string{
		"مكتب التصميم",
		"藍門設計工作室",
		"Zoë 👩‍👩‍👧 Studio 🚀",
		"نیم\u200cفاصله",
		"O'Brien & \"Sons\" <Berlin>",
		"{person}",
		strings.Repeat("W", 80),
		strings.Repeat("藍", 80),
	} {
		m := sample(Invitation)
		m.Person, m.Workspace = name, name
		r := built(t, m)
		if want := name + ` invites you to "` + name + `"`; r.subject != want {
			t.Errorf("subject %q", r.subject)
		}
		if strings.Count(r.text, name) != 3 {
			t.Errorf("%q is not three times in the text:\n%s", name, r.text)
		}
		escaped := strings.NewReplacer("&", "&amp;", "'", "&#39;", `"`, "&#34;", "<", "&lt;", ">", "&gt;").Replace(name)
		if strings.Count(r.html, "<bdi>"+escaped+"</bdi>") != 5 {
			t.Errorf("%q is not five times in the HTML", name)
		}
	}
	// Nothing visible changes.
	for _, name := range []string{"evil.example.com", "Team: Blue", "a@b"} {
		if got := strings.ReplaceAll(harmless(name), string(gap), ""); got != name {
			t.Errorf("%q became %q", name, got)
		}
	}
	if got := harmless("\u202e\u200b"); got != "?" {
		t.Errorf("an invisible name became %q", got)
	}
}

func TestLinksComeFromTheInstallation(t *testing.T) {
	for kind, want := range map[Kind]string{
		ResetPassword:     "/reset#" + token,
		ConfirmAddress:    "/confirm-email#" + token,
		AddressChanging:   "/stop-email-change#" + token,
		Invitation:        "/invite#" + token,
		ProjectInvitation: "/invite#" + token,
		PasswordStopped:   "/forgot-password",
		ProviderConnected: "/account/security",
		SecondStepOn:      "/account/security",
		SecondStepOff:     "/account/security",
		Test:              "/",
	} {
		link := "https://tasks.example.com" + want
		if got := Link(installation, kind, token); got != link {
			t.Errorf("%s: %s", kind, got)
		}
		checkLinks(t, built(t, sample(kind)), link)
	}
	if got := Link(&url.URL{Scheme: "http", Host: "localhost:8080"}, Test, ""); got != "http://localhost:8080/" {
		t.Error(got)
	}
}

func TestUnusableMailsAreNeverTried(t *testing.T) {
	for name, change := range map[string]func(*Mail){
		"unknown kind":        func(m *Mail) { m.Kind = "other" },
		"no id":               func(m *Mail) { m.ID = "" },
		"id with a line":      func(m *Mail) { m.ID = "a\r\nBcc: eve@example.com" },
		"no token":            func(m *Mail) { m.Token = "" },
		"token with a space":  func(m *Mail) { m.Token = "a b" },
		"no person":           func(m *Mail) { m.Person = "" },
		"no workspace":        func(m *Mail) { m.Workspace = "" },
		"no project":          func(m *Mail) { m.Project = "" },
		"no recipient":        func(m *Mail) { m.To = "" },
		"two recipients":      func(m *Mail) { m.To = "marked@example.com, eve@example.com" },
		"recipient with name": func(m *Mail) { m.To = "Eve <marked@example.com>" },
		"recipient with line": func(m *Mail) { m.To = "marked@example.com\r\nRCPT TO:<eve@example.com>" },
	} {
		m := sample(ProjectInvitation)
		change(&m)
		_, _, err := sender(t).build(m)
		if !errors.Is(err, ErrNever) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "marked") || strings.Contains(err.Error(), "eve") {
			t.Errorf("%s: the fault names the recipient: %v", name, err)
		}
	}
}

func TestLayoutUsesTheColoursOfTheDesign(t *testing.T) {
	tokens, err := os.ReadFile("../../../design/tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	colours := regexp.MustCompile(`#[0-9a-f]{6}\b`).FindAllString(layoutFile, -1)
	if len(colours) < 10 {
		t.Errorf("only %d colours found", len(colours))
	}
	for _, colour := range colours {
		if !bytes.Contains(tokens, []byte(colour)) {
			t.Errorf("%s is not in design/tokens.json", colour)
		}
	}
	if found := regexp.MustCompile(`(?i)https?:|src=|url\(|@import|<img|<link`).FindString(layoutFile); found != "" {
		t.Errorf("the layout loads something: %s", found)
	}
}
