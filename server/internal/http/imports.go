package http

import (
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/KevinPanchal2444/taskpro/server/internal/access"
	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
	"github.com/KevinPanchal2444/taskpro/server/internal/files"
	"github.com/KevinPanchal2444/taskpro/server/internal/imports"
)

func (s *Server) importEndpoints() {
	const alone = "only the page of the imports shows it, and it asks as long as one is running"
	read(s, "/imports", access.ImportsRun, importList)
	changeWithoutEvent(s, "POST", "/imports", access.ImportsRun, alone, func(ctx context.Context, tx *db.Tx, in *struct {
		Body struct {
			Source string `json:"source" enum:"csv,jira,taskpro" doc:"taskpro: an export of this product"`
		}
	}) (*importAnswer, error) {
		id, err := tx.AddImport(ctx, in.Body.Source)
		if err != nil {
			return nil, err
		}
		return showImport(ctx, tx, id)
	})
	s.transfer("PUT", inWorkspace+"/imports/{id}/content", access.ImportsRun, &huma.Operation{
		Parameters: []*huma.Param{{Name: "Content-Disposition", In: "header", Required: true, Description: "attachment; filename*=UTF-8''… with the name of the file", Schema: &huma.Schema{Type: "string"}}},
		RequestBody: &huma.RequestBody{Required: true, Description: "The table as it is, with 50 MB at most, or the ZIP file of an export, with 20 GB at most. A newer one may follow; tasks with the same id are changed then and not doubled",
			Content: binary()},
		Responses: map[string]*huma.Response{"204": {Description: "No Content"}},
	}, s.importContent)
	s.withoutEvent["PUT "+inWorkspace+"/imports/{id}/content"] = alone
	read(s, "/imports/{id}", access.ImportsRun, func(ctx context.Context, tx *db.Tx, in *byID) (*importAnswer, error) {
		return showImport(ctx, tx, in.ID)
	})
	changeWithoutEvent(s, "PATCH", "/imports/{id}", access.ImportsRun, alone, func(ctx context.Context, tx *db.Tx, in *struct {
		ID   uuid.UUID `path:"id"`
		Body struct {
			Options imports.Options `json:"options"`
			Mapping imports.Mapping `json:"mapping"`
			Token   string          `json:"token,omitempty" maxLength:"1000" doc:"A personal access token of Jira. It can be read in Jira what its person can. It is stored encrypted until the import has ended, and no answer contains it"`
		}
	}) (*importAnswer, error) {
		if err := s.Imports.Configure(ctx, tx, in.ID, in.Body.Options, in.Body.Mapping); err != nil {
			return nil, err
		}
		if in.Body.Token != "" {
			if err := s.Imports.SetToken(ctx, tx, in.ID, in.Body.Token); err != nil {
				return nil, err
			}
		}
		return showImport(ctx, tx, in.ID)
	})
	changeWithoutEvent(s, "POST", "/imports/{id}/check", access.ImportsRun, alone, func(ctx context.Context, tx *db.Tx, in *byID) (*struct{}, error) {
		return nil, imports.Begin(ctx, tx, s.actor(ctx), in.ID, true)
	})
	change(s, "POST", "/imports/{id}/start", access.ImportsRun, func(ctx context.Context, tx *db.Tx, in *byID) (*struct{}, error) {
		return nil, imports.Begin(ctx, tx, s.actor(ctx), in.ID, false)
	})
	change(s, "POST", "/imports/{id}/cancel", access.ImportsRun, func(ctx context.Context, tx *db.Tx, in *byID) (*struct{}, error) {
		return nil, imports.Cancel(ctx, tx, s.actor(ctx), in.ID)
	})
	read(s, "/imports/{id}/problems", access.ImportsRun, importProblems)
}

type byID struct {
	ID uuid.UUID `path:"id"`
}

// ImportState is an import in the list.
type ImportState struct {
	ID         uuid.UUID      `json:"id"`
	Source     string         `json:"source" enum:"csv,jira,taskpro"`
	State      string         `json:"state" enum:"draft,ready,running,finished,failed,cancelled" doc:"ready: a trial run has ended well, so it can start"`
	FileName   *string        `json:"file_name"`
	IsTrial    bool           `json:"is_trial" doc:"The last run, or the one of now, writes no task"`
	Total      *int32         `json:"total" doc:"Tasks in the source. null: not counted yet"`
	Done       int32          `json:"done"`
	Result     imports.Result `json:"result"`
	Problem    *string        `json:"problem" doc:"Why it failed, as a code"`
	CreatedBy  uuid.UUID      `json:"created_by"`
	CreatedAt  time.Time      `json:"created_at"`
	FinishedAt *time.Time     `json:"finished_at"`
}

type importsAnswer struct {
	Body struct {
		Items []ImportState `json:"items" doc:"The newest 50"`
		Seq   int64         `json:"seq" doc:"Number of the newest event"`
	}
}

func importList(ctx context.Context, tx *db.Tx, _ *struct{}) (*importsAnswer, error) {
	rows, err := tx.Imports(ctx)
	if err != nil {
		return nil, err
	}
	out := importsAnswer{}
	out.Body.Items = make([]ImportState, len(rows))
	for n, r := range rows {
		i := &out.Body.Items[n]
		*i = ImportState{ID: r.ID, Source: r.Source, State: r.State, FileName: r.FileName, IsTrial: r.IsTrial, Total: r.Total, Done: r.Done, Problem: r.Problem,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC(), FinishedAt: inUTC(r.FinishedAt)}
		if err := json.Unmarshal(r.Result, &i.Result); err != nil {
			return nil, err
		}
	}
	out.Body.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

type importAnswer struct {
	Body struct {
		ImportState
		Options  imports.Options `json:"options"`
		Mapping  imports.Mapping `json:"mapping"`
		Found    imports.Found   `json:"found"`
		HasToken bool            `json:"has_token" doc:"There is a token for Jira"`
		Seq      int64           `json:"seq" doc:"Number of the newest event"`
	}
}

func showImport(ctx context.Context, tx *db.Tx, id uuid.UUID) (*importAnswer, error) {
	r, err := tx.ShowImport(ctx, id)
	if err != nil {
		return nil, db.Found(err)
	}
	var out importAnswer
	b := &out.Body
	b.ImportState = ImportState{ID: r.ID, Source: r.Source, State: r.State, FileName: r.FileName, IsTrial: r.IsTrial, Total: r.Total, Done: r.Done, Problem: r.Problem,
		CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt.UTC(), FinishedAt: inUTC(r.FinishedAt)}
	b.HasToken = r.HasSecret
	for from, to := range map[*[]byte]any{&r.Result: &b.Result, &r.Options: &b.Options, &r.Mapping: &b.Mapping, &r.Found: &b.Found} {
		if err := json.Unmarshal(*from, to); err != nil {
			return nil, err
		}
	}
	b.Seq, err = tx.NewestNumber(ctx)
	return &out, err
}

const problemsAtOnce = 100

type problemList struct {
	Body struct {
		Items      []imports.ImportProblem `json:"items"`
		NextCursor *string                 `json:"next_cursor" doc:"For ?cursor=. null: this is the end"`
	}
}

func importProblems(ctx context.Context, tx *db.Tx, in *struct {
	ID     uuid.UUID `path:"id"`
	Cursor string    `query:"cursor" maxLength:"1000"`
}) (*problemList, error) {
	if _, err := tx.ShowImport(ctx, in.ID); err != nil {
		return nil, db.Found(err)
	}
	kind, id, _ := strings.Cut(in.Cursor, " ")
	rows, err := tx.ImportProblems(ctx, gen.ImportProblemsParams{Import: in.ID, AfterKind: kind, AfterID: id, Most: problemsAtOnce})
	if err != nil {
		return nil, err
	}
	out := problemList{}
	out.Body.Items = []imports.ImportProblem{}
	for _, r := range rows {
		var some []imports.ImportProblem
		if err := json.Unmarshal([]byte(r.Problem), &some); err != nil {
			return nil, err
		}
		out.Body.Items = append(out.Body.Items, some...)
	}
	if len(rows) == problemsAtOnce {
		last := rows[len(rows)-1]
		out.Body.NextCursor = new(last.Kind + " " + last.SourceID)
	}
	return &out, nil
}

// importContent takes the file of an import. It is kept until 30 days after the last run.
func (s *Server) importContent(w http.ResponseWriter, r *http.Request, who db.Who) error {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		return Fault{Code: NotFound}
	}
	if err := plain(r); err != nil {
		return err
	}
	_, named, err := mime.ParseMediaType(r.Header.Get("Content-Disposition"))
	if err != nil {
		return Fault{Code: ValidationFailed, Fields: []FieldFault{{"Content-Disposition", "invalid", "Give the name as filename*=UTF-8''…"}}}
	}
	ctx := r.Context()
	most := int64(imports.LargestTable)
	may := func(tx *db.Tx) error {
		if err := tx.May(ctx, access.ImportsRun, uuid.Nil); err != nil {
			return err
		}
		i, err := tx.ShowImport(ctx, id)
		if i.Source == "taskpro" {
			most = imports.LargestExport
		}
		return db.Found(err)
	}
	if err := s.DB.Read(ctx, who, may); err != nil {
		return err
	}
	done, err := s.promise(r, most)
	if err != nil {
		return err
	}
	defer done()
	_, key, err := s.keep(ctx, newSteady(w, r.Body), most)
	if err != nil {
		return err
	}
	if err := s.DB.Change(ctx, who, func(tx *db.Tx) error {
		if err := may(tx); err != nil {
			return err
		}
		return s.Imports.SetContent(ctx, tx, id, key.String(), files.Name(named["filename"]))
	}); err != nil {
		return err // the nightly cleaning finds the content
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
