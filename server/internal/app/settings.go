package app

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	netmail "net/mail"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/mail"
)

// Settings holds what the server needs to start. Load has checked every value.
type Settings struct {
	URL            string // without a slash at the end
	SecretKey      Secret // 32 bytes
	DB             string
	DBOwner        Secret // only for LoadForOwner
	TLS            string // auto, files or off
	TLSCert        string
	TLSKey         string
	ACMEEmail      string
	TrustedProxies []netip.Prefix
	SMTPURL        Secret // empty: no mail
	MailFrom       string
	BackupAt       time.Duration // since midnight
	BackupDays     int
	BackupMonths   int
	BackupKey      string
	Files          string // folder or s3
	S3Endpoint     *url.URL
	S3Bucket       string
	S3Region       string
	S3AccessKey    Secret
	S3SecretKey    Secret
	MaxFile        int64  // bytes
	MetricsAddr    string // empty: no measurements
	PrivateNets    []netip.Prefix
	LogLevel       slog.Level
	Role           string // all, web or worker
}

// Secret is a value that shows itself only through Reveal, so that it cannot get into a log line by mistake.
type Secret struct{ value string }

func (s Secret) Reveal() string { return s.value }

func (Secret) Format(f fmt.State, _ rune) { _, _ = io.WriteString(f, "[secret]") }

type setting struct {
	name     string
	expected string
	standard string // used when nothing is set
	secret   bool
	path     bool                // the value names a file already, so there is no form with _FILE
	required func(Settings) bool // nil: never. It sees the settings above its own.
	set      func(*Settings, string) bool
}

func always(Settings) bool      { return true }
func withFiles(s Settings) bool { return s.TLS == "files" }
func withS3(s Settings) bool    { return s.Files == "s3" }

var known = []setting{
	{name: "TASKPRO_URL", required: always, set: setURL,
		expected: "the address as people type it, such as https://tasks.example.com, without a path. http:// only for localhost"},
	{name: "TASKPRO_SECRET_KEY", required: always, secret: true, set: setSecretKey,
		expected: "32 random bytes in base64, for example made with: openssl rand -base64 32"},
	{name: "TASKPRO_DB", required: always, set: setDB,
		expected: "an address such as postgres://db:5432/taskpro, without a name and password"},
	{name: "TASKPRO_DB_OWNER", secret: true, set: func(*Settings, string) bool { return false }, // LoadForOwner has another entry
		expected: "nothing, because only migrate and backup may know the owner's password"},
	{name: "TASKPRO_TLS", standard: "auto", expected: "auto, files or off",
		set: func(s *Settings, v string) bool {
			if v == "auto" && strings.HasPrefix(s.URL, "http://") { // only localhost, for which no authority gives a certificate
				v = "off"
			}
			return oneOf(&s.TLS, v, "auto", "files", "off")
		}},
	{name: "TASKPRO_TLS_CERT", path: true, required: withFiles, expected: "the path of a certificate file that the server can read, for TASKPRO_TLS=files",
		set: func(s *Settings, v string) bool { s.TLSCert = v; return readable(v) }},
	{name: "TASKPRO_TLS_KEY", path: true, required: withFiles, expected: "the path of the certificate's key file that the server can read, for TASKPRO_TLS=files",
		set: func(s *Settings, v string) bool { s.TLSKey = v; return readable(v) }},
	{name: "TASKPRO_ACME_EMAIL", expected: "a mail address such as admin@example.com",
		set: func(s *Settings, v string) bool {
			s.ACMEEmail = v
			address, err := netmail.ParseAddress(v)
			return err == nil && address.Address == v
		}},
	{name: "TASKPRO_TRUSTED_PROXIES", set: setTrustedProxies,
		expected: "addresses or networks separated by commas, such as 172.19.0.1,10.0.0.0/8"},
	{name: "TASKPRO_SMTP_URL", secret: true,
		expected: "an address such as smtps://name:password@mail.example.com:465, or smtp:// with port 587 and STARTTLS, with special characters " +
			"in the name and password written as %40. ?tls=off only after smtp://, and with a password only for a mail server on this computer",
		set: func(s *Settings, v string) bool {
			s.SMTPURL = Secret{v}
			_, err := mail.NewSender(v, "any@example.com", nil)
			return err == nil
		}},
	{name: "TASKPRO_MAIL_FROM", required: func(s Settings) bool { return s.SMTPURL.value != "" },
		expected: "the sender of mails, such as taskpro@example.com, whenever TASKPRO_SMTP_URL is set",
		set: func(s *Settings, v string) bool {
			s.MailFrom = v
			_, err := mail.NewSender("smtp://localhost", v, nil)
			return err == nil
		}},
	{name: "TASKPRO_BACKUP_AT", standard: "02:30", set: setBackupAt, expected: "a time from 00:00 to 23:59, such as 02:30"},
	{name: "TASKPRO_BACKUP_KEEP", standard: "14d,6m", set: setBackupKeep,
		expected: "how many daily and monthly backups to keep, such as 14d,6m, with at least one daily"},
	{name: "TASKPRO_BACKUP_KEY", expected: "a public key of age that begins with age1pq1, without typing mistakes. age-keygen 1.4 or newer makes it",
		set: func(s *Settings, v string) bool { s.BackupKey = v; return crypto.IsPublicBackupKey(v) }},
	{name: "TASKPRO_FILES", standard: "folder", expected: "folder or s3",
		set: func(s *Settings, v string) bool { return oneOf(&s.Files, v, "folder", "s3") }},
	{name: "TASKPRO_S3_ENDPOINT", required: withS3, expected: "the address of the storage, such as https://s3.example.com, without a bucket, a name or a password, for TASKPRO_FILES=s3",
		set: func(s *Settings, v string) bool {
			u, err := url.Parse(strings.TrimSuffix(v, "/"))
			if err != nil || u.Hostname() == "" || u.Port() != "" && !isPort(u.Port()) || u.String() != u.Scheme+"://"+u.Host {
				return false
			}
			s.S3Endpoint = u
			return u.Scheme == "https" || u.Scheme == "http"
		}},
	{name: "TASKPRO_S3_BUCKET", required: withS3, expected: "the name of a bucket, from 3 to 63 small letters, digits, dots and hyphens, for TASKPRO_FILES=s3",
		set: func(s *Settings, v string) bool { s.S3Bucket = v; return bucketName.MatchString(v) }},
	{name: "TASKPRO_S3_REGION", standard: "us-east-1", expected: "the region of the storage, such as eu-central-1",
		set: func(s *Settings, v string) bool { s.S3Region = v; return regionName.MatchString(v) }},
	{name: "TASKPRO_S3_ACCESS_KEY", secret: true, required: withS3, expected: "the name of a key that may read, write, list and delete in the bucket, without spaces, for TASKPRO_FILES=s3",
		set: func(s *Settings, v string) bool { s.S3AccessKey = Secret{v}; return keyOfS3.MatchString(v) }},
	{name: "TASKPRO_S3_SECRET_KEY", secret: true, required: withS3, expected: "the secret part of the key, without spaces, for TASKPRO_FILES=s3",
		set: func(s *Settings, v string) bool { s.S3SecretKey = Secret{v}; return keyOfS3.MatchString(v) }},
	{name: "TASKPRO_MAX_FILE_MB", standard: "50", expected: "the size of the largest upload in megabytes, from 1 to 5000",
		set: func(s *Settings, v string) bool {
			megabytes, err := strconv.ParseInt(v, 10, 64)
			s.MaxFile = megabytes * 1e6
			return err == nil && megabytes >= 1 && megabytes <= 5000
		}},
	{name: "TASKPRO_ALLOW_PRIVATE_NETS", expected: "internal networks in which the server may ask others for people, such as a Jira to import from, separated by commas: 10.1.2.3,192.168.0.0/16",
		set: func(s *Settings, v string) bool { return networks(&s.PrivateNets, v) }},
	{name: "TASKPRO_METRICS_ADDR", expected: "an address and port such as :9464",
		set: func(s *Settings, v string) bool {
			s.MetricsAddr = v
			_, port, err := net.SplitHostPort(v)
			return err == nil && isPort(port)
		}},
	{name: "TASKPRO_LOG_LEVEL", standard: "info", expected: "debug, info, warn or error", set: setLogLevel},
	{name: "TASKPRO_ROLE", standard: "all", expected: "all, web or worker",
		set: func(s *Settings, v string) bool { return oneOf(&s.Role, v, "all", "web", "worker") }},
}

// Load reads the settings of the server from lines like NAME=value. The error names all problems at once.
// No message contains a value, because a wrong value can be a secret in the wrong place.
func Load(env []string) (settings Settings, warnings []string, err error) {
	return load(env, known)
}

// LoadForOwner reads what the commands need that work as the owner of the tables. They run in containers of their own,
// which get the same file of settings but not everything that it points to, such as the certificate. So the other
// settings are not looked at, only their names.
func LoadForOwner(env []string) (settings Settings, warnings []string, err error) {
	return load(env, []setting{
		*find("TASKPRO_SECRET_KEY"),
		{name: "TASKPRO_DB_OWNER", required: always, secret: true, set: setDBOwner,
			expected: "an address such as postgres://taskpro_owner:password@db:5432/taskpro, with special characters in the password written as %40"},
		*find("TASKPRO_BACKUP_AT"),
		*find("TASKPRO_BACKUP_KEEP"),
		*find("TASKPRO_BACKUP_KEY"),
		*find("TASKPRO_FILES"),
		*find("TASKPRO_LOG_LEVEL"),
	})
}

func find(name string) *setting {
	return &known[slices.IndexFunc(known, func(k setting) bool { return k.name == name })]
}

func load(env []string, wanted []setting) (settings Settings, warnings []string, err error) {
	values := map[string]string{}
	var problems, names []string
	for _, line := range env {
		name, value, _ := strings.Cut(line, "=")
		if strings.HasPrefix(name, "TASKPRO_") {
			values[name] = value
		}
		if name == "TZ" && !isZone(value) { // Go would take UTC and say nothing
			problems = append(problems, "TZ: wrong value. Expected: a time zone such as Europe/Berlin")
		}
	}
	for _, k := range wanted {
		value, file := values[k.name], ""
		if !k.path {
			file = values[k.name+"_FILE"]
		}
		if value != "" && file != "" {
			problems = append(problems, fmt.Sprintf("%s and %s_FILE: both are set. Expected: only one of them", k.name, k.name))
			k.set(&settings, "?") // so that settings which are needed together with this one are asked for as well
			continue
		}
		if file != "" {
			var public bool
			if value, public, err = readValue(file); err != nil {
				problems = append(problems, fmt.Sprintf("%s_FILE: %v. Expected: the path of a file that contains %s", k.name, err, k.expected))
				k.set(&settings, "?")
				continue
			}
			if public && k.secret {
				warnings = append(warnings, k.name+"_FILE: every user of this machine can read the file. Change its rights, for example with chmod o-r")
			}
		}
		if value == "" {
			value = k.standard
		}
		switch {
		case value != "":
			if !k.set(&settings, value) {
				problems = append(problems, fmt.Sprintf("%s: wrong value. Expected: %s", k.name, k.expected))
			}
		case k.required != nil && k.required(settings):
			problems = append(problems, fmt.Sprintf("%s: missing. Expected: %s", k.name, k.expected))
		}
	}
	for _, k := range known {
		names = append(names, k.name)
		delete(values, k.name)
		if !k.path {
			names = append(names, k.name+"_FILE")
			delete(values, k.name+"_FILE")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(values)) {
		if usable := settingName.FindString(name); usable != name {
			// Written with a colon, NAME:value= looks like a name to the system, and the value can be a secret.
			problems = append(problems, usable+"…: this line is not a setting. Expected: NAME=value")
			continue
		}
		problem := name + ": unknown setting. Expected: only names from the guide"
		nearest := slices.MinFunc(names, func(a, b string) int { return distance(name, a) - distance(name, b) })
		if distance(name, nearest) <= 2 {
			problem += ". Is it meant to be " + nearest + "?"
		}
		problems = append(problems, problem)
	}
	if problems != nil {
		return Settings{}, nil, errors.New("Nothing was started, because of the settings:\n  " + strings.Join(problems, "\n  "))
	}
	return settings, warnings, nil
}

// readValue reads a secret file. Editors and echo put a line break at the end, which is not part of the value.
func readValue(path string) (value string, public bool, err error) {
	content, err := os.ReadFile(path) // #nosec G304 -- whoever starts the server names the file
	if err != nil {
		// The full message contains the path, and that can be a secret written into the wrong variable.
		if inner, ok := errors.AsType[*fs.PathError](err); ok {
			err = inner.Err
		}
		return "", false, fmt.Errorf("the file cannot be read (%w)", err)
	}
	value = strings.TrimRight(string(content), "\r\n")
	if value == "" {
		return "", false, errors.New("the file is empty")
	}
	info, err := os.Stat(path)
	// Windows has other rights, which Go does not show here.
	return value, err == nil && runtime.GOOS != "windows" && info.Mode().Perm()&0o004 != 0, nil
}

func setURL(s *Settings, v string) bool {
	u, err := url.Parse(v)
	if err != nil || u.Hostname() == "" || strings.HasSuffix(u.Host, ":") || u.Port() != "" && !isPort(u.Port()) {
		return false
	}
	address, err := netip.ParseAddr(u.Hostname())
	isHost := err == nil || hostName.MatchString(u.Hostname())
	s.URL = u.Scheme + "://" + strings.ToLower(u.Host)
	// Comparing refuses a path, a query, a name and everything else that does not belong here.
	same := strings.EqualFold(s.URL, strings.TrimSuffix(v, "/"))
	if err == nil && address.Is6() { // browsers send the short form
		s.URL = strings.Replace(s.URL, "["+strings.ToLower(u.Hostname())+"]", "["+address.String()+"]", 1)
	}
	// Browsers leave out the usual port when they say where a request comes from.
	s.URL = strings.TrimSuffix(s.URL, map[string]string{"https": ":443", "http": ":80"}[u.Scheme])
	return isHost && same && (u.Scheme == "https" || u.Scheme == "http" && strings.EqualFold(u.Hostname(), "localhost"))
}

func setSecretKey(s *Settings, v string) bool {
	key, err := base64.StdEncoding.Strict().DecodeString(v)
	s.SecretKey = Secret{string(key)}
	return err == nil && len(key) == 32
}

func setDB(s *Settings, v string) bool {
	s.DB = v
	u, ok := databaseAddress(v)
	return ok && u.User == nil
}

func setDBOwner(s *Settings, v string) bool {
	s.DBOwner = Secret{v}
	u, ok := databaseAddress(v)
	if !ok {
		return false
	}
	password, _ := u.User.Password()
	return u.User.Username() != "" && password != ""
}

func databaseAddress(v string) (*url.URL, bool) {
	u, err := url.Parse(v)
	if err != nil || u.Scheme != "postgres" || u.Hostname() == "" || u.Port() != "" && !isPort(u.Port()) || len(u.Path) < 2 {
		return nil, false
	}
	query, err := url.ParseQuery(u.RawQuery)
	return u, err == nil && !query.Has("user") && !query.Has("password")
}

func setTrustedProxies(s *Settings, v string) bool { return networks(&s.TrustedProxies, v) }

func networks(into *[]netip.Prefix, v string) bool {
	for network := range strings.SplitSeq(v, ",") {
		network = strings.TrimSpace(network)
		prefix, err := netip.ParsePrefix(network)
		if address, fault := netip.ParseAddr(network); fault == nil && address.Zone() == "" {
			prefix, err = address.Prefix(address.BitLen())
		}
		if err != nil || prefix.Addr().Is4In6() { // such a network would never fit an address
			return false
		}
		*into = append(*into, prefix.Masked())
	}
	return true
}

// isZone reads the value as Go does at the start: a name, or the path of a file with a time zone.
func isZone(v string) bool {
	v = strings.TrimPrefix(v, ":")
	if !strings.HasPrefix(v, "/") {
		_, err := time.LoadLocation(v)
		return err == nil
	}
	content, err := os.ReadFile(v) // #nosec G304 -- whoever starts the server names the file
	if err == nil {
		_, err = time.LoadLocationFromTZData(v, content)
	}
	return err == nil
}

func setBackupAt(s *Settings, v string) bool {
	at, err := time.Parse("15:04", v)
	s.BackupAt = time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute
	return err == nil && len(v) == 5
}

var (
	settingName = regexp.MustCompile(`^TASKPRO_[A-Z0-9_]*`)
	// Names with other letters have a second form (xn--…), which is the one that browsers send.
	hostName   = regexp.MustCompile(`^[A-Za-z0-9_-]+(\.[A-Za-z0-9_-]+)*$`)
	bucketName = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$`)
	regionName = regexp.MustCompile(`^[a-z0-9-]+$`)
	keyOfS3    = regexp.MustCompile(`^[!-~]+$`)
	backupKeep = regexp.MustCompile(`^([1-9]\d{0,3})d,(\d{1,3})m$`)
)

func setBackupKeep(s *Settings, v string) bool {
	parts := backupKeep.FindStringSubmatch(v)
	if parts == nil {
		return false
	}
	s.BackupDays, _ = strconv.Atoi(parts[1])
	s.BackupMonths, _ = strconv.Atoi(parts[2])
	return true
}

func setLogLevel(s *Settings, v string) bool {
	levels := map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}
	level, ok := levels[v]
	s.LogLevel = level
	return ok
}

func oneOf(target *string, v string, allowed ...string) bool {
	*target = v
	return slices.Contains(allowed, v)
}

func readable(path string) bool {
	content, err := os.ReadFile(path) // #nosec G304 -- whoever starts the server names the file
	return err == nil && len(content) > 0
}

func isPort(v string) bool {
	port, err := strconv.ParseUint(v, 10, 16)
	return err == nil && port > 0
}

// distance counts the letters to add, remove or replace to get from a to b.
func distance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		diagonal := row[0]
		row[0] = i + 1
		for j := range len(b) {
			replace := diagonal
			if a[i] != b[j] {
				replace++
			}
			diagonal = row[j+1]
			row[j+1] = min(replace, diagonal+1, row[j]+1)
		}
	}
	return row[len(b)]
}
