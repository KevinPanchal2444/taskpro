package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
)

// cabinet is a server with a storage, for files of at most 60 MB.
func cabinet(t *testing.T, name string) (s *Server, conn *pgx.Conn) {
	d, admin := dbtest.Open(t, name)
	dbtest.Fill(t, admin)
	return newServerWith(Parts{Log: slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelWarn})), DB: d,
		Files: storage.NewFolder(t.TempDir()), MaxFile: 60e6,
		Session: func(_ context.Context, token string) (Session, error) {
			return Session{UserID: uuid.MustParse(dbtest.ID(token))}, nil
		}}), dbtest.Connect(t, admin)
}

func uploading(who, project, name string, content io.Reader) *http.Request {
	r := httptest.NewRequest("POST", inside+dbtest.One+"/files?project_id="+dbtest.ID(project), content)
	r.Header.Set("Content-Type", "application/octet-stream")
	r.Header.Set("Content-Disposition", name)
	r.AddCookie(&http.Cookie{Name: cookieName, Value: who})
	return r
}

// put uploads and gives back what the server says about the file.
func put(t *testing.T, s *Server, who, name string, content []byte) (f fileItem) {
	t.Helper()
	a := send(s, uploading(who, "priv", `attachment; filename="`+name+`"`, bytes.NewReader(content)))
	if err := json.Unmarshal(a.Body.Bytes(), &f); a.Code != 200 || err != nil {
		t.Fatalf("%s: %d %s", name, a.Code, a.Body)
	}
	return f
}

func TestFiles(t *testing.T) {
	s, conn := cabinet(t, "http_files")
	as := func(who string) *browser { return &browser{t, s, "192.0.2.7", who} }
	task, space := inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv"), inside+dbtest.One+"/files/"
	attach := func(f fileItem) string { return fmt.Sprintf(`{"file_ids":[%q]}`, f.ID) }
	pview, pcom, pcon, pman, member := as("pview"), as("pcom"), as("pcon"), as("pman"), as("member")
	if _, err := conn.Exec(t.Context(), "update files set deleted_at = now() where task_id = $1", dbtest.ID("tpriv")); err != nil {
		t.Fatal(err)
	}

	// Before it is attached, only the one who has uploaded it knows of it.
	note := put(t, s, "pcom", "note.txt", []byte("The pump is loud."))
	if note.ContentType != "text/plain" || note.SizeBytes != 17 || note.Name != "note.txt" || note.Width != nil || note.UploadedBy.String() != dbtest.ID("pcom") {
		t.Errorf("%+v", note)
	}
	content := space + note.ID.String() + "/content"
	pcom.want("GET", content, "", 200, "The pump is loud.")
	pman.want("GET", content, "", 404, `"not_found"`)
	pman.want("POST", task+"/files", attach(note), 404, `"not_found"`)
	pman.want("DELETE", space+note.ID.String(), "", 404, `"not_found"`)
	if n := value[int](t, conn, "select count(*) from events where kind like 'file.%'"); n != 0 {
		t.Errorf("%d events for an upload", n)
	}

	// Afterwards those who see the task have it, and nobody else, also with the right address.
	other := put(t, s, "pcom", "other.txt", []byte("other"))
	pcom.want("POST", task+"/files", fmt.Sprintf(`{"file_ids":[%q,%q]}`, other.ID, uuid.New()), 404, `"not_found"`) // all or none
	pcom.want("POST", task+"/files", attach(note), 204, "")
	wantEvents(t, conn, "pcom file.added project web")
	pcom.want("POST", task+"/files", attach(note), 404, `"not_found"`)
	pview.want("GET", task, "", 200, `"files":[{"id":"`+note.ID.String())
	pview.want("GET", task, "", 200, `"files":1`)
	a := pview.want("GET", content, "", 200, "The pump is loud.")
	for name, want := range map[string]string{"Content-Type": "application/octet-stream", "Content-Disposition": "attachment; filename=note.txt",
		"X-Content-Type-Options": "nosniff", "Cache-Control": "private, no-cache", "Content-Length": "17"} {
		if got := a.Header().Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if policy := a.Header().Get("Content-Security-Policy"); !strings.Contains(policy, "sandbox") || !strings.Contains(policy, "default-src 'none'") {
		t.Errorf("%q", policy)
	}
	for _, who := range []string{"member", "guest2", "owner", "other"} {
		as(who).want("GET", content, "", 404, `"not_found"`)
		as(who).want("GET", space+note.ID.String()+"/thumbnail", "", 404, `"not_found"`)
	}
	as("other").want("GET", inside+dbtest.Two+"/files/"+note.ID.String()+"/content", "", 404, `"not_found"`)

	// A part of it, and nothing at all if the client has it already.
	part := httptest.NewRequest("GET", content, nil)
	part.AddCookie(&http.Cookie{Name: cookieName, Value: "pview"})
	part.Header.Set("Range", "bytes=4-7")
	if got := send(s, part); got.Code != 206 || got.Body.String() != "pump" {
		t.Errorf("a part: %d %q", got.Code, got.Body)
	}
	part.Header.Del("Range")
	part.Header.Set("If-None-Match", a.Header().Get("ETag"))
	if got := send(s, part); got.Code != 304 || got.Body.Len() != 0 {
		t.Errorf("the same again: %d %q", got.Code, got.Body)
	}

	// Who may upload and remove.
	for who, code := range map[string]int{"pview": 403, "member": 404, "guest2": 404} {
		if a := send(s, uploading(who, "priv", `attachment; filename="x"`, strings.NewReader("x"))); a.Code != code {
			t.Errorf("%s uploads: %d %s, want %d", who, a.Code, a.Body, code)
		}
	}
	pview.want("DELETE", space+note.ID.String(), "", 403, `"forbidden"`)
	pcon.want("DELETE", space+note.ID.String(), "", 403, `"forbidden"`)
	member.want("DELETE", space+note.ID.String(), "", 404, `"not_found"`)
	pcom.want("DELETE", space+note.ID.String(), "", 204, "")
	wantEvents(t, conn, "pcom file.removed project web")
	pcom.want("GET", content, "", 404, `"not_found"`)
	pcom.want("GET", task, "", 200, `"files":[]`)
	pcom.want("POST", task+"/files", attach(other), 204, "")
	pman.want("DELETE", space+other.ID.String(), "", 204, "") // somebody else's

	// The files of a comment come and go with it.
	photo := put(t, s, "pcom", "photo.txt", []byte("photo"))
	var c said
	if err := json.Unmarshal(pcom.want("POST", task+"/comments", fmt.Sprintf(`{"body":"See","file_ids":[%q]}`, photo.ID), 200, "").Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	pview.want("GET", task, "", 200, `"comment_id":"`+c.ID)
	pman.want("DELETE", inside+dbtest.One+"/comments/"+c.ID, "", 204, "")
	wantEvents(t, conn, "pman file.removed project web", "pman comment.deleted project web")
	pcom.want("GET", space+photo.ID.String()+"/content", "", 404, `"not_found"`)

	// In the bin one can look, and change nothing.
	last, late := put(t, s, "pcom", "last.txt", []byte("last")), put(t, s, "pcom", "late.txt", []byte("late"))
	pcom.want("POST", task+"/files", attach(last), 204, "")
	if _, err := conn.Exec(t.Context(), "update tasks set deleted_at = now() where id = $1", dbtest.ID("tpriv")); err != nil {
		t.Fatal(err)
	}
	pcom.want("POST", task+"/files", attach(late), 404, `"not_found"`)
	pcom.want("DELETE", space+last.ID.String(), "", 404, `"not_found"`)
	pcom.want("GET", space+last.ID.String()+"/content", "", 200, "last")
}

func TestPreparedUploads(t *testing.T) {
	s, _ := cabinet(t, "http_uploads")
	for name, want := range map[string]struct {
		kind, sent string
		width      int32
	}{
		"script.svg": {"text/plain", "application/octet-stream", 0},
		"page.png":   {"text/html", "application/octet-stream", 0},
		"huge.png":   {"image/png", "image/png", 100_000}, // no preview comes of it, see TestPreviewsThatAreRefused
	} {
		content, err := os.ReadFile("../../../testdata/uploads/" + name)
		if err != nil {
			t.Fatal(err)
		}
		f := put(t, s, "pcom", name, content)
		if f.ContentType != want.kind && !(name == "script.svg" && f.ContentType == "text/xml") || (f.Width == nil) != (want.width == 0) || f.Width != nil && *f.Width != want.width {
			t.Errorf("%s: %+v", name, f)
		}
		a := (&browser{t, s, "192.0.2.7", "pcom"}).want("GET", inside+dbtest.One+"/files/"+f.ID.String()+"/content", "", 200, "")
		if a.Header().Get("Content-Type") != want.sent || strings.HasPrefix(a.Header().Get("Content-Disposition"), "attachment") != (want.width == 0) || !bytes.Equal(a.Body.Bytes(), content) {
			t.Errorf("%s: %v", name, a.Header())
		}
	}
	for sent, want := range map[string]string{
		strings.Repeat("ä", 1000) + ".tar.gz": strings.Repeat("ä", 252) + ".gz",
		`..\..\windows\system.ini`:            "system.ini",
		"/etc/passwd":                         "passwd",
		"bill\u202Efdp.exe":                   "billfdp.exe",
		"two\r\nlines":                        "twolines",
		"..":                                  "file",
		"  ":                                  "file",
		"Größe 第1.txt":                        "Größe 第1.txt",
	} {
		if got := files.Name(sent); got != want {
			t.Errorf("%q becomes %q, want %q", sent, got, want)
		}
	}
	encoded := send(s, uploading("pcom", "priv", `attachment; filename*=UTF-8''Gr%C3%B6%C3%9Fe.txt`, strings.NewReader("x")))
	if !strings.Contains(encoded.Body.String(), `"name":"Größe.txt"`) {
		t.Errorf("%s", encoded.Body)
	}
}

func TestUploadsThatAreRefused(t *testing.T) {
	s, conn := cabinet(t, "http_refused")
	s.MaxFile = 1000
	const named = `attachment; filename="x"`
	unsized := uploading("pcom", "priv", named, io.MultiReader(strings.NewReader(strings.Repeat("x", 1001))))
	unsized.ContentLength = -1
	form := uploading("pcom", "priv", named, strings.NewReader("x"))
	form.Header.Set("Content-Type", "text/plain")
	foreign := uploading("pcom", "priv", named, strings.NewReader("x"))
	foreign.Header.Set("Sec-Fetch-Site", "cross-site")
	nobody := uploading("pcom", "priv", named, strings.NewReader("x"))
	nobody.Header.Del("Cookie")
	lost := uploading("pcom", "priv", named, strings.NewReader("x"))
	lost.URL.RawQuery = ""
	for name, test := range map[string]struct {
		r    *http.Request
		code int
		part string
	}{
		"too large":            {uploading("pcom", "priv", named, strings.NewReader(strings.Repeat("x", 1001))), 413, "too_large"},
		"too large, unsized":   {unsized, 413, "too_large"},
		"a damaged picture":    {uploading("pcom", "priv", named, strings.NewReader("\xFF\xD8\xFF\xE0")), 422, `"field":"content"`},
		"without a name":       {uploading("pcom", "priv", "", strings.NewReader("x")), 422, `"field":"Content-Disposition"`},
		"without a project":    {lost, 422, `"field":"project_id"`},
		"from a form":          {form, 415, "unsupported_media_type"},
		"from another site":    {foreign, 403, "forbidden"},
		"from nobody":          {nobody, 401, "not_signed_in"},
		"into an archived one": {uploading("both", "arch", named, strings.NewReader("x")), 403, "forbidden"},
	} {
		if a := send(s, test.r); a.Code != test.code || !strings.Contains(a.Body.String(), test.part) {
			t.Errorf("%s: %d %s, want %d %s", name, a.Code, a.Body, test.code, test.part)
		}
	}
	var asked int64
	s.HasRoom = func(bytes int64) bool { asked = bytes; return false }
	if a := send(s, uploading("pcom", "priv", named, strings.NewReader("x"))); a.Code != 507 || !strings.Contains(a.Body.String(), "storage_full") || asked != 1 {
		t.Errorf("a full disk: %d %s, room for %d", a.Code, a.Body, asked)
	}
	unsized = uploading("pcom", "priv", named, strings.NewReader("x"))
	unsized.ContentLength = -1
	if a := send(s, unsized); a.Code != 507 || asked != 1000 {
		t.Errorf("without a size: %d, room for %d", a.Code, asked)
	}
	// What others are sending at this moment needs room too.
	s.HasRoom = func(bytes int64) bool { asked = bytes; return bytes <= 700 }
	body, more := io.Pipe()
	running := uploading("pcom", "priv", named, body)
	running.ContentLength = 700
	ended := make(chan int)
	go func() { ended <- send(s, running).Code }()
	if _, err := more.Write([]byte("\xFF\xD8\xFF\xE0")); err != nil {
		t.Fatal(err)
	}
	if a := send(s, uploading("pcom", "priv", named, strings.NewReader("x"))); a.Code != 507 || asked != 701 {
		t.Errorf("beside another one: %d, room for %d", a.Code, asked)
	}
	_ = more.Close()
	if code := <-ended; code != 422 {
		t.Errorf("the damaged picture: %d", code)
	}
	if send(s, uploading("pcom", "priv", named, strings.NewReader("\xFF\xD8\xFF\xE0"))); asked != 4 {
		t.Errorf("%d bytes are still promised", asked-4)
	}
	if n := value[int](t, conn, "select count(*) from files where uploaded_by = $1 and task_id is null", dbtest.ID("pcom")); n != 0 {
		t.Errorf("%d rows are left", n)
	}
	if err := s.Files.List(t.Context(), func(i storage.Info) error { t.Errorf("left: %+v", i); return nil }); err != nil {
		t.Error(err)
	}
}

// slowly gives zeros in small pieces, as a slow line does.
type slowly struct{ left int }

func (z *slowly) Read(b []byte) (int, error) {
	if z.left == 0 {
		return 0, io.EOF
	}
	n := min(len(b), 4096, z.left)
	clear(b[:n])
	z.left -= n
	return n, nil
}

func TestLargeUploadNeedsLittleMemory(t *testing.T) {
	s, _ := cabinet(t, "http_large")
	put(t, s, "pcom", "first.txt", []byte("warm")) // connections and caches
	var before, after runtime.MemStats
	r := uploading("pcom", "priv", `attachment; filename="film.bin"`, &slowly{50e6})
	r.ContentLength = 50e6
	runtime.ReadMemStats(&before)
	a := send(s, r)
	runtime.ReadMemStats(&after)
	if grown := after.TotalAlloc - before.TotalAlloc; a.Code != 200 || !strings.Contains(a.Body.String(), `"size_bytes":50000000`) || grown > 5e6 {
		t.Errorf("%d %s, %d bytes", a.Code, a.Body, grown)
	}
}

func TestThumbnail(t *testing.T) {
	s, conn := cabinet(t, "http_thumbnail")
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 30, 20))); err != nil {
		t.Fatal(err)
	}
	f := put(t, s, "pcom", "plan.png", picture.Bytes())
	if job := value[string](t, conn, "select kind || ' ' || queue || ' ' || (args->>'file') from river.river_job where kind = 'make_thumbnail'"); job != "make_thumbnail pictures "+f.ID.String() {
		t.Errorf("%q", job)
	}
	pcom, at := &browser{t, s, "192.0.2.7", "pcom"}, inside+dbtest.One+"/files/"+f.ID.String()+"/thumbnail"
	pcom.want("GET", at, "", 404, `"not_found"`)
	if err := files.Store(t.Context(), s.Files, files.ThumbnailKey(f.ID.String()), []byte("\x89PNG\r\n\x1a\nsmall")); err != nil {
		t.Fatal(err)
	}
	// A picture that lies on its side is described as it is shown.
	if _, err := conn.Exec(t.Context(), "update files set has_thumbnail = true, turning = 6 where id = $1", f.ID); err != nil {
		t.Fatal(err)
	}
	if a := pcom.want("GET", at, "", 200, "small"); a.Header().Get("Content-Type") != "image/png" {
		t.Errorf("%v", a.Header())
	}
	pcom.want("POST", inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv")+"/files", fmt.Sprintf(`{"file_ids":[%q]}`, f.ID), 204, "")
	pcom.want("GET", inside+dbtest.One+"/tasks/"+dbtest.ID("tpriv"), "", 200, `"width":20,"height":30,"has_thumbnail":true`)
}

func TestAvatar(t *testing.T) {
	s, conn := cabinet(t, "http_avatar")
	s.Accounts = identity.NewAccounts(s.DB, dbtest.Key)
	as := func(who string) *browser { return &browser{t, s, "192.0.2.7", who} }
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 900, 600))); err != nil {
		t.Fatal(err)
	}
	const mine = "/api/v1/me/avatar"
	of := func(who string) string { return inside + dbtest.One + "/people/" + dbtest.ID(who) + "/avatar" }
	pcom, stored := as("pcom"), "select coalesce(avatar_key, 'none') from auth.users where id = $1"
	pcom.want("GET", of("pcom"), "", 404, `"not_found"`)
	pcom.want("GET", "/api/v1/me", "", 200, `"avatar":null`)
	pcom.want("PUT", mine, picture.String(), 204, "")
	first := value[string](t, conn, stored, dbtest.ID("pcom"))
	pcom.want("GET", "/api/v1/me", "", 200, `"avatar":"`+first+`"`)
	pcom.want("GET", inside+dbtest.One+"/people", "", 200, `"avatar":"`+first+`"`)
	a := pcom.want("GET", of("pcom"), "", 200, "")
	if small, _, err := image.DecodeConfig(a.Body); err != nil || small.Width != files.AvatarSide || small.Height != files.AvatarSide || !strings.HasPrefix(a.Header().Get("Content-Type"), "image/") {
		t.Errorf("%+v %v %v", small, err, a.Header())
	}
	// Whoever may not know this person does not see the picture either.
	as("guest2").want("GET", of("pcom"), "", 404, `"not_found"`)
	as("other").want("GET", of("pcom"), "", 404, `"not_found"`)

	// A new one has a new address. What is no picture changes nothing.
	pcom.want("PUT", mine, picture.String(), 204, "")
	second := value[string](t, conn, stored, dbtest.ID("pcom"))
	if second == first {
		t.Error("the browser would go on showing the old picture")
	}
	huge, err := os.ReadFile("../../../testdata/uploads/huge.png")
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"no picture", string(huge), "\xFF\xD8\xFF\xE0"} {
		pcom.want("PUT", mine, content, 422, `"field":"content"`)
	}
	if now := value[string](t, conn, stored, dbtest.ID("pcom")); now != second {
		t.Errorf("%s instead of %s", now, second)
	}
	pcom.want("DELETE", mine, "", 204, "")
	pcom.want("GET", of("pcom"), "", 404, `"not_found"`)
}
