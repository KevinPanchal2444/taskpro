package deploy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The program itself in a container, with disks that are really full, missing or closed to it.
func TestDoctorLooksAtTheDisk(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	program := filepath.Join(t.TempDir(), "taskpro")
	build := exec.Command("go", "build", "-o", program, "../server/cmd/taskpro")
	build.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for name, c := range map[string]struct{ disk, before, want string }{
		"empty":         {"/data/files:size=20g,uid=10001,mode=700", "true", "ok    Files           21 GB free of 21 GB\n"},
		"full":          {"/data/files:size=5m,uid=10001,mode=700", "! dd if=/dev/zero of=/data/files/x bs=1M count=9 2> /dev/null", "FAIL  Files           0 MB free of 5 MB\n"},
		"missing right": {"/data/files:size=20g,uid=0,mode=755", "true", "FAIL  Files           The server cannot write into /data/files: permission denied\n"},
		"no folder":     {"/tmp", "true", "FAIL  Files           The server cannot write into /data/files: no such file or directory\n"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := exec.Command("docker", "run", "--rm", "--user", "10001:10001", "--read-only", "--network", "none", "--tmpfs", c.disk, "-v", program+":/taskpro:ro",
				"-e", "TASKPRO_URL=https://tasks.example.com", "-e", "TASKPRO_TLS=off", "-e", "TASKPRO_DB=postgres://127.0.0.1:1/taskpro",
				"-e", "TASKPRO_SECRET_KEY="+strings.Repeat("A", 43)+"=", alpine, "sh", "-c", c.before+" && /taskpro doctor --only files").CombinedOutput()
			if !strings.Contains(string(out), c.want) || (err != nil) != strings.HasPrefix(c.want, "FAIL") {
				t.Errorf("%v\n%s", err, out)
			}
		})
	}
}
