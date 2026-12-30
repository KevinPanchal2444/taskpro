package http

import (
	"context"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/storage"
	"github.com/KevinPanchal2444/taskpro/server/internal/tasks"
)

func (s *Server) fileEndpoints() {
	s.transfer("POST", inWorkspace+"/files", access.FilesWrite, &huma.Operation{
		Parameters: []*huma.Param{
			{Name: "project_id", In: "query", Required: true, Description: "Where the file is meant for", Schema: &huma.Schema{Type: "string", Format: "uuid"}},
			{Name: "Content-Disposition", In: "header", Required: true, Description: "attachment; filename*=UTF-8''… with the name of the file", Schema: &huma.Schema{Type: "string"}},
		},
		RequestBody: &huma.RequestBody{Required: true, Description: "The file as it is", Content: binary()},
		Responses:   map[string]*huma.Response{"200": {Description: "OK", Content: map[string]*huma.MediaType{"application/json": {Schema: s.api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[fileItem](), true, "")}}}},
	}, s.upload)
	s.withoutEvent["POST "+inWorkspace+"/files"] = "nobody else sees a file before it is attached to a task"
	content := func() map[string]*huma.Response {
		return map[string]*huma.Response{"200": {Description: "OK", Content: binary()}}
	}
	s.transfer("GET", inWorkspace+"/files/{id}/content", access.ProjectRead, &huma.Operation{Responses: content()}, s.download)
	s.transfer("GET", inWorkspace+"/files/{id}/thumbnail", access.ProjectRead, &huma.Operation{Responses: content()}, s.thumbnail)
	s.transfer("GET", inWorkspace+"/people/{user_id}/avatar", access.WorkspaceRead, &huma.Operation{Responses: content()}, s.avatar)
	s.transfer("PUT", "/api/v1/me/avatar", access.Self, &huma.Operation{
		RequestBody: &huma.RequestBody{Required: true, Description: "A picture of at most 20 MB. The middle of it is kept, 256 pixels wide", Content: binary()},
		Responses:   map[string]*huma.Response{"204": {Description: "No Content"}},
	}, s.setAvatar)
	changeIf(s, "DELETE", "/files/{id}", []access.Permission{access.FilesWrite, access.CommentsModerate}, func(ctx context.Context, tx *db.Tx, in *struct {
		ID uuid.UUID `path:"id"`
	}) (*struct{}, error) {
		return nil, tasks.RemoveFile(ctx, tx, s.sentFrom(ctx), answerOf(ctx).session.UserID, in.ID)
	})
	change(s, "POST", "/tasks/{id}/files", access.FilesWrite, func(ctx context.Context, tx *db.Tx, in *struct {
		ID   uuid.UUID `path:"id"`
		Body struct {
			FileIDs []uuid.UUID `json:"file_ids" minItems:"1" maxItems:"100" doc:"Files that this person has uploaded within the last 24 hours and not attached yet. All or none"`
		}
	}) (*struct{}, error) {
		return nil, tasks.AttachFiles(ctx, tx, s.sentFrom(ctx), in.ID, in.Body.FileIDs, nil)
	})
}

func binary() map[string]*huma.MediaType {
	return map[string]*huma.MediaType{"application/octet-stream": {Schema: &huma.Schema{Type: "string", Format: "binary"}}}
}

// transfer declares an endpoint for the content of a file. huma would hold it in memory, so here it only gets the description.
func (s *Server) transfer(method, pattern string, p access.Permission, op *huma.Operation, fn func(http.ResponseWriter, *http.Request, db.Who) error) {
	op.Method, op.Path, op.OperationID = method, pattern, huma.GenerateOperationID(method, pattern, (*struct{})(nil))
	op.Security = []map[string][]string{{"cookie": {}}}
	for _, name := range []string{"user_id", "id", "workspace_id"} {
		if strings.Contains(pattern, "{"+name+"}") {
			op.Parameters = append([]*huma.Param{{Name: name, In: "path", Required: true, Schema: &huma.Schema{Type: "string", Format: "uuid"}}}, op.Parameters...)
		}
	}
	op.Responses["default"] = &huma.Response{Description: "Error", Content: map[string]*huma.MediaType{"application/problem+json": {Schema: s.api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[problem](), true, "")}}}
	s.api.OpenAPI().AddOperation(op)
	s.handle(method+" "+pattern, func(w http.ResponseWriter, r *http.Request) {
		workspace, err := uuid.Parse(r.PathValue("workspace_id"))
		if err != nil && p.Scope() != "self" {
			Fail(w, r, Fault{Code: NotFound})
			return
		}
		if err := s.admitTransfer(r, func() error {
			return fn(w, r, db.Who{User: answerOf(r.Context()).session.UserID, Workspace: workspace})
		}); err != nil {
			Fail(w, r, err)
		}
	}, p)
}

type fileItem struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	ContentType  string     `json:"content_type" doc:"What the server has found in the content. Only image/png, image/jpeg, image/gif and image/webp are shown"`
	SizeBytes    int64      `json:"size_bytes" doc:"Smaller than what was sent if a picture held data of a camera"`
	Width        *int32     `json:"width" doc:"Of a picture as it is shown"`
	Height       *int32     `json:"height"`
	HasThumbnail bool       `json:"has_thumbnail" doc:"It comes a moment after the upload, and for some pictures never"`
	UploadedBy   uuid.UUID  `json:"uploaded_by"`
	CommentID    *uuid.UUID `json:"comment_id" nullable:"true"`
	CreatedAt    time.Time  `json:"created_at"`
}

func fileOf(f gen.ShowFileRow) fileItem {
	if f.Turning >= 5 { // it lies on its side
		f.Width, f.Height = f.Height, f.Width
	}
	return fileItem{f.ID, f.Name, f.ContentType, f.SizeBytes, f.Width, f.Height, f.HasThumbnail, f.UploadedBy, f.CommentID, f.CreatedAt.UTC()}
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request, who db.Who) error {
	project, err := uuid.Parse(r.URL.Query().Get("project_id"))
	if err != nil {
		return Fault{Code: ValidationFailed, Fields: []FieldFault{{"project_id", "required", "Say for which project the file is"}}}
	}
	if err := plain(r); err != nil {
		return err
	}
	_, named, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	if err != nil {
		return Fault{Code: ValidationFailed, Fields: []FieldFault{{"Content-Disposition", "invalid", "Give the name as filename*=UTF-8''…"}}}
	}
	ctx := r.Context()
	may := func(tx *db.Tx) error { return tx.May(ctx, access.FilesWrite, project) }
	if err := s.DB.Read(ctx, who, may); err != nil {
		return err
	}
	done, err := s.promise(r, s.MaxFile)
	if err != nil {
		return err
	}
	defer done()
	to := newSteady(w, r.Body)
	content, id, err := s.keep(ctx, to)
	if err != nil {
		return err
	}
	var item fileItem
	err = s.DB.Change(ctx, who, func(tx *db.Tx) error {
		if err := may(tx); err != nil { // the upload may have taken an hour
			return err
		}
		add := gen.AddFileParams{ID: id, Name: fileName(named["filename"]), ContentType: content.Type, SizeBytes: content.Bytes, Sha256: content.SHA256[:], Turning: int16(content.Turning)} // #nosec G115 -- 1 to 8
		if content.Width > 0 {
			width, height := int32(content.Width), int32(content.Height) // #nosec G115 -- all formats have at most 31 bits
			add.Width, add.Height = &width, &height
		}
		if err := tx.AddFile(ctx, add); err != nil {
			return err
		}
		if content.Width > 0 {
			if err := tx.Queue(ctx, files.MakeThumbnail{File: id}); err != nil {
				return err
			}
		}
		row, err := tx.ShowFile(ctx, id)
		item = fileOf(row)
		return err
	})
	if err != nil {
		return err // the nightly cleaning finds the content
	}
	w.Header().Set("Content-Type", "application/json")
	return jsonv2.MarshalWrite(to, item)
}

// plain refuses what a form of a foreign page can send.
func plain(r *http.Request) error {
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/octet-stream" {
		return Fault{Code: UnsupportedMediaType}
	}
	return nil
}

// promise keeps room for an upload until done is called. A client that does not say how much it sends may send the most.
// What has arrived counts twice until then, so the disk is called full a little early and never too late.
func (s *Server) promise(r *http.Request, most int64) (done func(), err error) {
	bytes := r.ContentLength
	if bytes > most {
		return nil, Fault{Code: TooLarge}
	}
	if bytes < 0 {
		bytes = most
	}
	all := s.promised.Add(bytes)
	if s.HasRoom != nil && !s.HasRoom(all) {
		s.promised.Add(-bytes)
		return nil, Fault{Code: StorageFull}
	}
	return func() { s.promised.Add(-bytes) }, nil
}

// keep reads an upload into the storage and gives it a name there.
func (s *Server) keep(ctx context.Context, from io.Reader) (files.Content, uuid.UUID, error) {
	temporary, err := s.Files.Begin()
	if err != nil {
		return files.Content{}, uuid.Nil, err
	}
	defer temporary.Close()
	content, err := receive(from, temporary, s.MaxFile)
	if err != nil {
		return content, uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return content, id, err
	}
	return content, id, s.Files.Put(ctx, temporary, id.String())
}

func receive(from io.Reader, to files.Target, most int64) (files.Content, error) {
	content, err := files.Receive(from, to, most)
	switch {
	case errors.Is(err, files.ErrTooLarge):
		return content, Fault{Code: TooLarge}
	case errors.Is(err, files.ErrBroken):
		return content, noPicture
	case errors.Is(err, os.ErrDeadlineExceeded), errors.Is(err, io.ErrUnexpectedEOF):
		panic(http.ErrAbortHandler) // too slow, or gone
	}
	return content, err
}

var noPicture = Fault{Code: ValidationFailed, Fields: []FieldFault{{"content", "invalid", "This is no picture that can be used, or it is damaged"}}}

const largestAvatar = 20e6 // bytes, of what is sent

func (s *Server) setAvatar(w http.ResponseWriter, r *http.Request, who db.Who) error {
	if err := plain(r); err != nil {
		return err
	}
	done, err := s.promise(r, largestAvatar)
	if err != nil {
		return err
	}
	defer done()
	ctx := r.Context()
	temporary, err := s.Files.Begin()
	if err != nil {
		return err
	}
	defer temporary.Close()
	content, err := receive(newSteady(w, r.Body), temporary, largestAvatar)
	if err != nil {
		return err
	}
	small, err := files.Preview(ctx, io.NewSectionReader(temporary, 0, content.Bytes), content.Turning, files.AvatarSide, true)
	if errors.Is(err, files.ErrNoPreview) {
		return noPicture
	}
	if err != nil {
		return err
	}
	key := uuid.NewString()
	if err := files.Store(ctx, s.Files, key, small); err != nil {
		return err
	}
	if err := s.Accounts.SetAvatar(ctx, who.User, key, small); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) removeAvatar(ctx context.Context, _ *struct{}) (*struct{}, error) {
	return nil, s.Accounts.SetAvatar(ctx, answerOf(ctx).session.UserID, "", nil)
}

func (s *Server) avatar(w http.ResponseWriter, r *http.Request, who db.Who) error {
	id, err := uuid.Parse(r.PathValue("user_id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	var key string
	if err := s.DB.Read(r.Context(), who, func(tx *db.Tx) (err error) {
		if err := tx.May(r.Context(), access.WorkspaceRead, uuid.Nil); err != nil {
			return err
		}
		key, err = tx.AvatarOf(r.Context(), id)
		return db.Found(err)
	}); err != nil {
		return err
	}
	return s.serve(w, r, key, "", "avatar", key)
}

const longestName = 255

// fileName makes a name out of what a client sends: without folders, and without signs that hide what the file is.
func fileName(sent string) string {
	sent = path.Base(strings.ReplaceAll(strings.ToValidUTF8(sent, ""), `\`, "/"))
	name := []rune(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, sent)))
	if len(name) == 0 || strings.Trim(string(name), "./") == "" {
		return "file"
	}
	if ending := []rune(path.Ext(string(name))); len(name) > longestName && len(ending) <= 20 {
		return string(name[:longestName-len(ending)]) + string(ending)
	}
	return string(name[:min(len(name), longestName)])
}

func (s *Server) download(w http.ResponseWriter, r *http.Request, who db.Who) error {
	return s.send(w, r, who, func(f gen.ShowFileRow) (string, string) {
		if slices.Contains(files.Shown, f.ContentType) {
			return f.StorageKey, f.ContentType
		}
		return f.StorageKey, "application/octet-stream"
	})
}

func (s *Server) thumbnail(w http.ResponseWriter, r *http.Request, who db.Who) error {
	return s.send(w, r, who, func(f gen.ShowFileRow) (string, string) {
		if !f.HasThumbnail {
			return "", ""
		}
		return files.ThumbnailKey(f.StorageKey), "" // JPEG or PNG; ServeContent looks
	})
}

// send answers with a content. The rules of the database decide who finds the file, each time anew.
func (s *Server) send(w http.ResponseWriter, r *http.Request, who db.Who, which func(gen.ShowFileRow) (key, kind string)) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	var f gen.ShowFileRow
	if err := s.DB.Read(r.Context(), who, func(tx *db.Tx) (err error) {
		f, err = tx.ShowFile(r.Context(), id)
		return db.Found(err)
	}); err != nil {
		return err
	}
	key, kind := which(f)
	if key == "" {
		return Fault{Code: NotFound}
	}
	return s.serve(w, r, key, kind, f.Name, hex.EncodeToString(f.Sha256))
}

// serve sends a content from the storage, or the part that the client asks for. kind may be empty for what we have made.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, key, kind, name, sum string) error {
	about, err := s.Files.Head(r.Context(), key)
	if errors.Is(err, storage.ErrMissing) {
		s.Log.Error("the storage has lost a file", "file", key)
		return Fault{Code: NotFound}
	}
	if err != nil {
		return err
	}
	content := &contentReader{ctx: r.Context(), store: s.Files, key: key, size: about.Bytes}
	defer content.Close()
	h := w.Header()
	if kind != "" {
		h.Set("Content-Type", kind)
	}
	how := "attachment"
	if kind != "application/octet-stream" {
		how = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(how, map[string]string{"filename": name}))
	// Somebody can open the address itself. Then nothing in the file may run, whatever it is.
	h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox; frame-ancestors 'none'")
	h.Set("Cache-Control", "private, no-cache") // kept, but whether the person may see it is asked each time
	h.Set("ETag", `"`+sum+`"`)
	http.ServeContent(newSteady(w, nil), r, "", time.Time{}, content)
	if content.fault != nil {
		panic(http.ErrAbortHandler) // half of it is out
	}
	return nil
}

// contentReader lets ServeContent jump in a content, and asks the storage only when somebody reads.
type contentReader struct {
	ctx      context.Context
	store    storage.Store
	key      string
	at, size int64
	open     io.ReadCloser
	fault    error
}

func (c *contentReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += c.at
	case io.SeekEnd:
		offset += c.size
	}
	if offset != c.at {
		_ = c.Close()
		c.at = offset
	}
	return offset, nil
}

func (c *contentReader) Read(b []byte) (n int, err error) {
	if c.at >= c.size {
		return 0, io.EOF
	}
	if c.open == nil {
		if c.open, err = c.store.GetRange(c.ctx, c.key, c.at, c.size-c.at); err != nil {
			c.fault = err
			return 0, err
		}
	}
	n, err = c.open.Read(b)
	c.at += int64(n)
	if err != nil && !errors.Is(err, io.EOF) {
		c.fault = err
	}
	return n, err
}

func (c *contentReader) Close() error {
	if c.open == nil {
		return nil
	}
	defer func() { c.open = nil }()
	return c.open.Close()
}
