// Package backup makes backups of an installation, tries them out, and restores them.
package backup

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/KevinPanchal2444/taskpro/server/internal/crypto"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// Place is an installation and the folder with its backups:
//
//	files/01/98/0198f3c1-…        each content once, with .<begin of the public key>.age if it is encrypted
//	2027-03-01T02-30-00Z/
//	  database.dump               or database.dump.age
//	  manifest.json               written last: without it a backup is not complete
type Place struct {
	Owner     *db.Owner
	Folder    string
	Files     string // the folder of the server's files
	PublicKey string // of age; empty: the backups are not encrypted
	Version   string // of this program
	Log       *slog.Logger
}

const (
	form         = "2006-01-02T15-04-05Z" // of the names of backups
	manifestName = "manifest.json"
	tolerance    = 5 * time.Minute // clocks are corrected by a little all the time
)

// manifest describes a backup.
type manifest struct {
	Version string            `json:"version"` // of the program that made it
	Schema  int64             `json:"schema"`
	At      time.Time         `json:"at"`
	Key     string            `json:"key,omitempty"` // the public key for which it is encrypted
	Rows    map[string]int64  `json:"rows"`
	Dump    stored            `json:"database"`
	Files   map[string]stored `json:"files"`             // by files.storage_key
	Missing []string          `json:"missing,omitempty"` // files that the server itself could not read any more
}

// stored is a file in the folder of the backups. The checksum is that of the file as it lies there.
type stored struct {
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Backup is one that lies in the folder.
type Backup struct {
	manifest
	name  string
	at    time.Time
	fault error             // why it cannot be used, or nil
	key   *crypto.BackupKey // only for one that this process made encrypted: opens the dump, and is forgotten afterwards
}

var errNoManifest = errors.New("it has no manifest.json, so it was never finished")

const folderFault = "the folder for the backups cannot be used (%w). Create it, or give it to the right user, with: sudo install -d -o 10001 -m 700 backups"

func (p Place) open() (*os.Root, error) {
	root, err := os.OpenRoot(p.Folder)
	if err != nil {
		return nil, fmt.Errorf(folderFault, err)
	}
	return root, nil
}

// list returns what lies in the folder, the newest first. Everything that does not look like a backup is left out.
func list(root *os.Root) ([]Backup, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var all []Backup
	for _, entry := range slices.Backward(entries) {
		at, err := time.Parse(form, entry.Name())
		if err != nil || !entry.IsDir() {
			continue
		}
		b := Backup{name: entry.Name(), at: at}
		content, err := root.ReadFile(path.Join(b.name, manifestName))
		if errors.Is(err, fs.ErrNotExist) {
			err = errNoManifest
		} else if err == nil {
			err = json.Unmarshal(content, &b.manifest)
		}
		b.fault = err
		all = append(all, b)
	}
	return all, nil
}

// ahead says that the backup lies in the future, because a clock was or is wrong.
func (b Backup) ahead(now time.Time) bool { return b.at.After(now.Add(tolerance)) }

// Newest says when the last complete backup was made. The time is zero if there is none. Those that lie in the future do
// not count; it names them.
func Newest(folder string, now time.Time) (made time.Time, ahead []string, err error) {
	root, err := Place{Folder: folder}.open()
	if err != nil {
		return made, nil, err
	}
	defer root.Close()
	all, err := list(root)
	for _, b := range all {
		switch {
		case b.fault != nil:
		case b.ahead(now):
			ahead = append(ahead, b.name)
		default:
			return b.at, ahead, nil
		}
	}
	return made, ahead, err
}

// Make makes a complete backup or none.
func (p Place) Make(ctx context.Context, now time.Time) (b Backup, err error) {
	root, err := p.open()
	if err != nil {
		return b, err
	}
	defer root.Close()
	before, err := list(root)
	if err != nil {
		return b, err
	}
	at := now.UTC().Truncate(time.Second)
	b = Backup{name: at.Format(form), at: at, manifest: manifest{Version: p.Version, At: at, Key: p.PublicKey, Files: map[string]stored{}}}
	if err := root.Mkdir(b.name, 0o700); errors.Is(err, fs.ErrPermission) { // Docker makes a missing folder for root
		return b, fmt.Errorf(folderFault, err)
	} else if err != nil {
		return b, err
	}
	defer func() {
		if err != nil { // after a kill the next backup does it
			_ = root.RemoveAll(b.name)
		}
	}()

	dump, keys := path.Join(b.name, "database.dump"), []string(nil)
	if p.PublicKey != "" {
		if b.key, err = crypto.NewBackupKey(); err != nil {
			return b, err
		}
		dump, keys = dump+".age", []string{p.PublicKey, b.key.Public()}
	}
	var files []gen.StoredFilesRow
	err = p.Owner.Look(ctx, p.Owner.Name(), func(m db.Moment) error {
		b.Schema, b.Rows, files = m.Version, m.Rows, m.Files
		b.Dump, err = store(root, dump, keys, func(out io.Writer) error {
			return p.tool(ctx, "pg_dump", p.Owner.Name(), nil, out, "--format=custom", "--snapshot="+m.ID)
		})
		return err
	})
	if err != nil {
		return b, err
	}
	in, err := b.read(root, b.Dump, b.key)
	if err != nil {
		return b, err
	}
	err = p.tool(ctx, "pg_restore", "", in, io.Discard, "--file=/dev/null") // reads everything
	_ = in.Close()
	if err != nil {
		return b, fmt.Errorf("the dump cannot be read: %w", err)
	}
	if err := p.copyFiles(ctx, root, &b, files, before); err != nil {
		return b, err
	}
	content, err := json.MarshalIndent(b.manifest, "", " ")
	if err != nil {
		return b, err
	}
	_, err = store(root, path.Join(b.name, manifestName), nil, func(out io.Writer) error { _, err := out.Write(content); return err })
	return b, err
}

// copyFiles copies what no complete backup has yet. Contents never change.
func (p Place) copyFiles(ctx context.Context, root *os.Root, b *Backup, files []gen.StoredFilesRow, before []Backup) error {
	if len(files) == 0 {
		return nil
	}
	server, err := os.OpenRoot(p.Files)
	if err != nil {
		return fmt.Errorf("the files of the server cannot be read: %w", err)
	}
	defer server.Close()
	known := map[string]stored{}
	for _, old := range slices.Backward(before) { // the newest last, because it says what lies there now
		for _, file := range old.Files {
			known[file.Path] = file
		}
	}
	ending, keys := "", []string(nil)
	if p.PublicKey != "" { // with another key a file is stored again, because the old one may be lost
		ending, keys = "."+p.PublicKey[len("age1pq1"):][:8]+".age", []string{p.PublicKey}
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		from, err := place(file.StorageKey)
		if err != nil {
			return err
		}
		to := path.Join("files", from+ending)
		if old, ok := known[to]; ok {
			if info, err := root.Stat(to); err == nil && info.Size() == old.Bytes {
				b.Files[file.StorageKey] = old
				continue
			}
		}
		in, lost := server.Open(from)
		if errors.Is(lost, fs.ErrNotExist) && file.Deleted { // its time was over, and the row goes next
			continue
		}
		if lost == nil {
			if err := root.MkdirAll(path.Dir(to), 0o700); err != nil {
				_ = in.Close()
				return err
			}
			reading := &witness{in: in}
			copied, err := store(root, to, keys, func(out io.Writer) error { return copySame(out, reading, file.Sha256) })
			_ = in.Close()
			if lost = reading.fault(); lost == nil && errors.Is(err, errOther) {
				lost = err
			}
			if lost == nil && err != nil { // the backup cannot be written
				return err
			}
			b.Files[file.StorageKey] = copied
		}
		if lost != nil {
			// One lost file must not end all backups.
			p.Log.Error("the server has lost a file or cannot read it, so the backup is without it", "file", from, "error", lost.Error())
			delete(b.Files, file.StorageKey)
			b.Missing = append(b.Missing, file.StorageKey)
		}
	}
	return nil
}

// bytes is the size of everything that a restore needs.
func (b Backup) bytes() int64 {
	n := b.Dump.Bytes
	for _, file := range b.Files {
		n += file.Bytes
	}
	return n
}

// read opens a stored file, and decrypts it if the backup is encrypted.
func (b Backup) read(root *os.Root, file stored, key *crypto.BackupKey) (io.ReadCloser, error) {
	in, err := root.Open(file.Path)
	if err != nil || b.Key == "" {
		return in, err
	}
	out, err := key.Decrypt(in)
	if err != nil { // its text can repeat the beginning of the content
		_ = in.Close()
		return nil, fmt.Errorf("%s cannot be decrypted with this key", file.Path)
	}
	return struct {
		io.Reader
		io.Closer
	}{out, in}, nil
}

// place is where the content of a file lies, below the folder of the files.
func place(key string) (string, error) {
	if len(key) < 5 || strings.ContainsAny(key, `/\.`) {
		return "", fmt.Errorf("%q cannot be the name of a stored file", key)
	}
	return path.Join(key[:2], key[2:4], key), nil
}

var errOther = errors.New("its content is not the one that was uploaded")

// copySame fails if the content does not have this checksum.
func copySame(out io.Writer, in io.Reader, sum []byte) error {
	got := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, got), in); err != nil {
		return err
	}
	if !bytes.Equal(got.Sum(nil), sum) {
		return errOther
	}
	return nil
}

// witness remembers the first fault of a reader or a writer, because whoever uses it reports only that something failed.
type witness struct {
	in    io.Reader
	out   io.Writer
	first atomic.Pointer[error] // a program that was stopped may still be reading
}

func (w *witness) Read(p []byte) (int, error) {
	n, err := w.in.Read(p)
	if err != nil && err != io.EOF {
		w.first.CompareAndSwap(nil, &err)
	}
	return n, err
}

func (w *witness) Write(p []byte) (int, error) {
	n, err := w.out.Write(p)
	if err != nil {
		w.first.CompareAndSwap(nil, &err)
	}
	return n, err
}

func (w *witness) fault() error {
	if err := w.first.Load(); err != nil {
		return *err
	}
	return nil
}

// store writes a file under another name first, so that a kill never leaves half of one under its real name.
func store(root *os.Root, name string, publicKeys []string, write func(io.Writer) error) (s stored, err error) {
	half := name + ".part"
	file, err := root.OpenFile(half, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return s, err
	}
	defer func() {
		if err != nil {
			_ = file.Close()
			_ = root.Remove(half)
		}
	}()
	sum := sha256.New()
	out := io.MultiWriter(file, sum)
	if publicKeys == nil {
		err = write(out)
	} else {
		var encrypted io.WriteCloser
		if encrypted, err = crypto.EncryptBackup(out, publicKeys...); err != nil {
			return s, err
		}
		if err = write(encrypted); err == nil {
			err = encrypted.Close()
		}
	}
	if err != nil {
		return s, err
	}
	info, err := file.Stat()
	if err != nil {
		return s, err
	}
	if err = errors.Join(file.Sync(), file.Close()); err != nil {
		return s, err
	}
	if err = root.Rename(half, name); err != nil {
		return s, err
	}
	// Otherwise the new name can be gone after a power cut. Windows cannot do this with a folder.
	if folder, err := root.Open(path.Dir(name)); err == nil {
		_ = folder.Sync()
		_ = folder.Close()
	}
	return stored{name, info.Size(), hex.EncodeToString(sum.Sum(nil))}, nil
}

// tool runs a program of PostgreSQL. The image has them for several versions; elsewhere the one in the PATH is taken.
// The password goes through the environment, because everybody on the machine can see arguments.
func (p Place) tool(ctx context.Context, name, database string, in io.Reader, out io.Writer, args ...string) error {
	file := fmt.Sprintf("/usr/libexec/postgresql%d/%s", p.Owner.Major, name)
	if _, err := os.Stat(file); err != nil {
		file = name
	}
	var password string
	if database != "" {
		u, err := url.Parse(p.Owner.Address(database))
		if err != nil {
			return errors.New("the address of the database cannot be read")
		}
		password, _ = u.User.Password()
		u.User = url.User(u.User.Username())
		args = append(args, "--no-password", "--dbname="+u.String())
	}
	cmd := exec.CommandContext(ctx, file, args...) // #nosec G204 -- fixed names; the address is from the settings
	cmd.Env = append(os.Environ(), "PGPASSWORD="+password)
	cmd.WaitDelay = 10 * time.Second
	var said strings.Builder
	given, taken := &witness{in: in}, &witness{out: out}
	cmd.Stdout, cmd.Stderr = taken, &said
	if in != nil {
		cmd.Stdin = given
	}
	err := cmd.Run()
	if err == nil || ctx.Err() != nil {
		return errors.Join(ctx.Err(), err)
	}
	// The other lines can contain rows of tables.
	lines := []string{name + ": " + err.Error()}
	for line := range strings.Lines(said.String()) {
		if strings.HasPrefix(line, name+": ") {
			lines = append(lines, strings.TrimSpace(line))
		}
	}
	fault := errors.New(strings.Join(lines, "; "))
	// If the disk is full, the program only says that it was stopped.
	if ours := cmp.Or(given.fault(), taken.fault()); ours != nil {
		return fmt.Errorf("%w; %w", ours, fault)
	}
	return fault
}
