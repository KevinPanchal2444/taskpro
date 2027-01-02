package feed

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Clients rely on the kinds and their fields. Whoever changes one sees here what becomes of it.
func TestKindsAreWrittenDown(t *testing.T) {
	id := uuid.MustParse("0198f3c1-0000-7000-8000-000000000001")
	source, err := os.ReadFile("events.go")
	if err != nil {
		t.Fatal(err)
	}
	missing := map[string]bool{}
	for _, name := range regexp.MustCompile(`(?m)^func \((?:e )?(\w+)\) row\(\) row`).FindAllStringSubmatch(string(source), -1) {
		missing[name[1]] = true
	}
	text := "# kind | sent to | in the audit log | columns | data. Made from events.go; TestKindsAreWrittenDown compares them.\n"
	for _, kind := range []Kind{
		WorkspaceUpdated{Name: &[2]string{"Old", "New"}, Slug: &[2]string{"old", "new"}, MembersCreateProjects: &[2]bool{true, false}, MembersCreateTokens: &[2]bool{false, true}},
		WorkspaceDeleted{},
		WorkspaceRestored{},
		MemberJoined{id, "member", "invitation"},
		MemberRoleChanged{id, Given{"member", &OwnRole{id, "Auditor"}}, Given{Role: "admin"}},
		MemberRemoved{id, true},
		AccessChanged{id},
		InvitationCreated{id, &id, "guest"},
		InvitationCancelled{id},
		TaskDeleted{id, id, 9, &id},
		TaskRestored{id, id, 10, &id},
		TaskPurged{id, id, "OPS-12"},
		TaskMovedOut{id, id, id, &id},
		TaskMovedIn{id, id, 11, "OPS-12", "NET-3", map[string][2]any{"status_id": {id, id}, "parent_id": {id, nil}}},
		ProjectCreated{id},
		ProjectUpdated{id, &[2]string{"Old", "New"}, &[2]string{"workspace", "private"}, &[2]string{"contributor", "viewer"}, true},
		ProjectAccessChanged{id},
		ProjectArchived{id},
		ProjectUnarchived{id},
		ProjectDeleted{id},
		ProjectRestored{id},
		ProjectJoined{id, id},
		ProjectMemberAdded{id, id, Given{"viewer", &OwnRole{id, "Requester"}}},
		ProjectMemberChanged{id, id, Given{Role: "viewer"}, Given{Role: "manager"}},
		ProjectMemberRemoved{id, id, true},
		StatusCreated{id, id, "Review", "in_progress", "amber", 4},
		StatusUpdated{id, id, &[2]string{"Review", "Checked"}, &[2]string{"in_progress", "done"}, &[2]string{"amber", "green"}, &[2]int32{4, 1}},
		StatusDeleted{id, id, &id},
		TaskCreated{id, id, 12, "V", TaskFields{"Replace the filter", id, id, nil, 3, &id, nil, new(Day("2027-03-01"))}, []uuid.UUID{id}, map[string]any{id.String(): "o3"}, []uuid.UUID{id}},
		TaskUpdated{id, id, 8, map[string][2]any{"due_date": {nil, "2027-03-01"}, "priority": {0, 3}}, true, []uuid.UUID{id}},
		ProjectReordered{id},
		LabelCreated{id},
		LabelUpdated{id},
		LabelDeleted{id},
		TypeChanged{id},
		TaskLinked{id, id, id, "blocked_by", id, "OPS-12"},
		TaskUnlinked{id, id, id, "relates", id, "OPS-12"},
		FieldChanged{id},
		CommentCreated{id, id, id, []uuid.UUID{id}},
		CommentUpdated{id, id, id, []uuid.UUID{id}},
		CommentDeleted{id, id, id},
		FileAdded{id, id, id},
		FileRemoved{id, id, id},
		ViewChanged{View: id, Owner: id},
		NotificationCreated{id, id},
		TokenCreated{id, []string{"write"}, time.Date(2027, 3, 1, 9, 30, 0, 0, time.UTC)},
		TokenRevoked{id},
		WebhookCreated{AboutWebhook{id, &id, "example.com", []string{"task.created"}}},
		WebhookUpdated{AboutWebhook{id, nil, "example.com", []string{"task.created"}}},
		WebhookDeleted{AboutWebhook{id, nil, "example.com", []string{"task.created"}}},
		WebhookTested{AboutWebhook{id, nil, "example.com", []string{"task.created"}}},
		NotificationRead{id, []uuid.UUID{id}},
		RoleCreated{id, "workspace", "Auditor", []string{"workspace.read", "audit.read"}},
		RoleUpdated{id, "workspace", "Auditor", "Checker", []string{"members.read"}, []string{}},
		RoleDeleted{id, "project", "Requester", &Given{Role: "viewer"}},
		ImportStarted{id, "csv"},
		ImportFinished{id, "finished", 40, 2, 1},
		TasksImported{id, 200},
		ExportCreated{id, &id, "project"},
	} {
		delete(missing, strings.TrimPrefix(fmt.Sprintf("%T", kind), "feed."))
		r := kind.row()
		audit, columns := "no", []string{}
		if r.Audit {
			audit = "yes"
		}
		for _, c := range []struct {
			name  string
			value *uuid.UUID
		}{{"project_id", r.ProjectID}, {"task_id", r.TaskID}, {"person_id", r.PersonID}, {"subject_id", r.SubjectID}} {
			if c.value != nil {
				columns = append(columns, c.name)
			}
		}
		data := []byte("{}")
		if r.Data != nil {
			if data, err = json.Marshal(r.Data); err != nil {
				t.Fatal(err)
			}
		}
		text += strings.Join([]string{r.Kind, r.Audience, audit, strings.Join(columns, " "), string(data)}, " | ") + "\n"
	}
	if len(missing) > 0 {
		t.Errorf("this test does not know the kinds %v", missing)
	}
	for _, kind := range ForWebhooks {
		if !strings.Contains("\n"+text, "\n"+kind+" | project |") && !strings.HasPrefix(kind, "member.") {
			t.Errorf("a webhook can be made for %s, which goes to no project", kind)
		}
	}
	if written, err := os.ReadFile("testdata/events.txt"); err != nil || string(written) != text {
		t.Errorf("testdata/events.txt is not what events.go makes (%v). If that is meant, compare it with the page of the API and write:\n%s", err, text)
	}
}
