package app

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

//go:embed compose.yaml
var compose string

// Init writes the four files of an installation into folder. Their secrets never go to out.
func Init(folder, url string, out io.Writer) (err error) {
	var settings Settings
	if !setURL(&settings, url) {
		return fmt.Errorf("--url: wrong value. Expected: %s", find("TASKPRO_URL").expected)
	}
	compose := compose
	if strings.HasPrefix(settings.URL, "http:") { // only localhost. Nothing is encrypted, so no other computer may come in
		compose = strings.Replace(compose, `ports: ["80:8080", "443:8443"]`,
			`ports: ["127.0.0.1:80:8080"]   # only this computer. With a name of its own: ["80:8080", "443:8443"]`, 1)
	}
	key := make([]byte, 32)
	_, _ = rand.Read(key) // never fails, it stops the program instead
	owner := rand.Text()  // only letters and digits, so it fits into an address and into these files as it is
	files := []struct {
		name, content string
		rights        fs.FileMode
	}{
		{"compose.yaml", compose, 0o644},
		{"taskpro.env", "TASKPRO_URL=" + settings.URL + `
# Keep this key in a second place too. It is not in the backups.
TASKPRO_SECRET_KEY=` + base64.StdEncoding.EncodeToString(key) + `
TASKPRO_DB=postgres://db:5432/taskpro
`, 0o600},
		{"owner.env", `# Only for the containers that change or back up the database. The server must not know it.
TASKPRO_DB_OWNER=postgres://taskpro_owner:` + owner + `@db:5432/taskpro
`, 0o600},
		{"db.env", `# Read only once, when the database is created. Nobody uses the first password.
POSTGRES_PASSWORD=` + rand.Text() + `
OWNER_PASSWORD=` + owner + `
`, 0o600},
	}
	for _, f := range files {
		if _, err := os.Lstat(filepath.Join(folder, f.name)); err == nil {
			return fmt.Errorf("%s exists already, so nothing was written: a new key would lock out the server that uses the old one. Use an empty folder", f.name)
		}
	}
	for _, f := range files {
		path := filepath.Join(folder, f.name)
		var file *os.File
		file, err = os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, f.rights) // #nosec G304 -- fixed names in the folder of the person at the keyboard
		if err != nil {
			return err
		}
		defer func() {
			if err != nil { // half an installation would be in the way of the next try
				_ = os.Remove(path)
			}
		}()
		_, err = file.WriteString(f.content)
		if err = errors.Join(err, file.Close()); err != nil {
			return err
		}
	}
	_, err = fmt.Fprint(out, `Written: compose.yaml, taskpro.env, owner.env and db.env.
Now put TASKPRO_SECRET_KEY from taskpro.env into a second place, such as a password manager. It is not in the backups.
`)
	return err
}
