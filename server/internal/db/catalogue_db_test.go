package db_test

import (
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/KevinPanchal2444/taskpro/server/internal/db"
	"github.com/KevinPanchal2444/taskpro/server/internal/db/dbtest"
)

// Tables and views that a role of the server may touch without an access rule.
var withoutRule = map[string]string{
	"people":           "a view, which runs with the rights of the owner; its own condition stands in for the rule, and TestRights asks about it",
	"goose_db_version": "holds no data of people; only the worker reads it, see TestBehaviour",
}

// reachableSQL lists what the three roles may touch, outside the two schemas without access rules: auth is protected by
// grants, river belongs to the job queue.
const reachableSQL = `
	select c.oid::regclass::text as name, r.rolname::text as role, c.relkind in ('r', 'p') and c.relrowsecurity as secured,
		exists (select from pg_policy p where p.polrelid = c.oid and r.oid = any (p.polroles)) as ruled
	from pg_class c join pg_namespace n on n.oid = c.relnamespace, pg_roles r
	where c.relkind in ('r', 'p', 'v', 'm', 'f') and n.nspname not in ('auth', 'river', 'information_schema') and n.nspname !~ '^pg_'
		and r.rolname in ('taskpro_app', 'taskpro_auth', 'taskpro_worker')
		and (has_table_privilege(r.oid, c.oid, 'select, insert, update, delete, truncate, references, trigger, maintain')
			or has_any_column_privilege(r.oid, c.oid, 'select, insert, update, references'))
	order by 1, 2`

const catalogueSQL = `
	select 'taskpro_app reaches ' || c.oid::regclass || '; take its grant away' from pg_class c
	where c.relnamespace = 'auth'::regnamespace and c.relkind in ('r', 'p', 'v', 'm', 'f')
		and (has_table_privilege('taskpro_app', c.oid, 'select, insert, update, delete, truncate, references, trigger, maintain')
			or has_any_column_privilege('taskpro_app', c.oid, 'select, insert, update, references'))
	union all
	select 'taskpro_app may use the schema auth; take its grant away' where has_schema_privilege('taskpro_app', 'auth', 'usage, create')
	union all
	select 'everybody may execute ' || p.oid::regprocedure || '; revoke execute on it from public' from pg_proc p join pg_namespace n on n.oid = p.pronamespace
	where (n.nspname = 'app' or p.prosecdef) and n.nspname <> 'information_schema' and n.nspname !~ '^pg_'
		and exists (select from aclexplode(coalesce(p.proacl, acldefault('f', p.proowner))) a where a.grantee = 0 and a.privilege_type = 'EXECUTE')
	union all
	select p.oid::regprocedure || ' is security definer; add: set search_path = ''''' from pg_proc p join pg_namespace n on n.oid = p.pronamespace
	where p.prosecdef and n.nspname <> 'information_schema' and n.nspname !~ '^pg_' and 'search_path=""' <> all (coalesce(p.proconfig, '{}'))
	order by 1`

// asked are the tables and views that TestRights reads as a person: once with success, and once without. An empty table
// would pass all questions that expect nothing.
func asked() map[string]bool {
	from := regexp.MustCompile(`\bfrom (\w+)`)
	answers := map[bool]map[string]bool{true: {}, false: {}}
	for _, q := range rightsQuestions() {
		if q.role == "taskpro_app" && q.counted {
			for _, match := range from.FindAllStringSubmatch(q.sql, -1) {
				answers[q.want != "no" && q.want != "0"][match[1]] = true
			}
		}
	}
	maps.DeleteFunc(answers[true], func(table string, _ bool) bool { return !answers[false][table] })
	return answers[true]
}

// openings lists everything in the database that has been forgotten.
func openings(t *testing.T, tx pgx.Tx, asked map[string]bool) (faults []string) {
	t.Helper()
	rows, err := tx.Query(t.Context(), reachableSQL)
	if err != nil {
		t.Fatal(err)
	}
	type table struct {
		Name, Role     string
		Secured, Ruled bool
	}
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
	if err != nil {
		t.Fatal(err)
	}
	gone := maps.Clone(withoutRule)
	for _, c := range tables {
		delete(gone, c.Name)
		if _, exception := withoutRule[c.Name]; !exception {
			if !c.Secured {
				faults = append(faults, c.Name+" can be reached by "+c.Role+" without access rules; enable row level security, or name it in withoutRule")
			}
			if !c.Ruled {
				faults = append(faults, c.Name+" has a grant for "+c.Role+" but no policy")
			}
		}
		if c.Name != "goose_db_version" && !asked[c.Name] {
			faults = append(faults, "rightsQuestions must read "+c.Name+", as somebody who sees rows and as somebody who does not")
		}
	}
	for name := range gone {
		faults = append(faults, name+" is not there any more; take it out of withoutRule")
	}
	rows, err = tx.Query(t.Context(), catalogueSQL)
	if err != nil {
		t.Fatal(err)
	}
	more, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	faults = append(faults, more...)
	slices.Sort(faults)
	return slices.Compact(faults)
}

// PostgreSQL itself says whether a table, view or function was forgotten. Each case is what a new migration could add.
func TestNothingIsForgotten(t *testing.T) {
	t.Parallel()
	conn := dbtest.Connect(t, dbtest.New(t, "catalogue", db.Migrations()))
	asked := asked()
	const secured = "create table more (i int); alter table more enable row level security; "
	for _, c := range []struct{ sql, want string }{
		{"select 1", ""},
		{"create table more (i int)", ""}, // nobody reaches it
		{"create table more (i int); grant select on more to taskpro_app", "more can be reached by taskpro_app without access rules"},
		{"create table more (i int); grant update (i) on more to taskpro_auth", "more can be reached by taskpro_auth without access rules"},
		{"create table more (i int); grant select on more to public", "more can be reached by taskpro_worker without access rules"},
		{"create table app.more (i int); grant select on app.more to taskpro_app", "app.more can be reached by taskpro_app without access rules"},
		{secured + "grant select on more to taskpro_app", "more has a grant for taskpro_app but no policy"},
		{secured + "grant select on more to taskpro_app, taskpro_worker; create policy p on more to taskpro_app using (true)", "more has a grant for taskpro_worker but no policy"},
		{secured + "grant select on more to taskpro_app; create policy p on more to taskpro_app using (true)", "rightsQuestions must read more"},
		{"alter table comments disable row level security", "comments can be reached by taskpro_app without access rules"},
		{"create view more as select * from tasks; grant select on more to taskpro_app", "more can be reached by taskpro_app without access rules"},
		{"drop view people", "people is not there any more"},
		{"grant select on auth.users to taskpro_app", "taskpro_app reaches auth.users"},
		{"grant select (id) on auth.sessions to taskpro_app", "taskpro_app reaches auth.sessions"},
		{"create table auth.more (i int); grant insert on auth.more to public", "taskpro_app reaches auth.more"},
		{"grant usage on schema auth to taskpro_app", "taskpro_app may use the schema auth"},
		{"create function app.more() returns int language sql as 'select 1'", "everybody may execute app.more()"},
		{"create function more() returns int language sql security definer set search_path = '' as 'select 1'", "everybody may execute more()"},
		{"create function auth.more() returns int language sql security definer as 'select 1'; revoke execute on function auth.more() from public", "auth.more() is security definer"},
		{"alter function app.my_permissions() reset search_path", "app.my_permissions() is security definer"},
	} {
		t.Run(c.sql, func(t *testing.T) {
			tx, err := conn.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(t.Context()) }()
			if _, err := tx.Exec(t.Context(), c.sql); err != nil {
				t.Fatal(err)
			}
			found := openings(t, tx, asked)
			if c.want == "" && len(found) > 0 || c.want != "" && !slices.ContainsFunc(found, func(f string) bool { return strings.HasPrefix(f, c.want) }) {
				t.Errorf("want %q, found:\n%s", c.want, strings.Join(found, "\n"))
			}
		})
	}
}

const accessFile = "testdata/access.txt"

// accessSQL lists all that decides who reaches what, one line for each fact. The owner's own rights are left out.
const accessSQL = `
	with own as (select oid, nspname, nspowner, nspacl from pg_namespace where nspname <> 'information_schema' and nspname !~ '^pg_'),
	who as (select oid, rolname::text as name from pg_roles union all select 0, 'EVERYBODY'),
	things as (
		select format('%s %I.%I', case c.relkind when 'S' then 'sequence' when 'v' then 'view' when 'm' then 'view' else 'table' end, n.nspname, c.relname) as name, c.oid, c.relowner, c.relacl
		from pg_class c join own n on n.oid = c.relnamespace where c.relkind in ('r', 'p', 'v', 'm', 'f', 'S'))
	select format('%s: %s %s', t.name, w.name, string_agg(lower(a.privilege_type), ', ' order by a.privilege_type)) || case when bool_or(a.is_grantable) then ' and may pass it on' else '' end
		from things t, aclexplode(t.relacl) a join who w on w.oid = a.grantee where a.grantee <> t.relowner group by t.name, w.name
	union all
	select format('%s: %s %s (%s)', t.name, w.name, lower(a.privilege_type), string_agg(c.attname, ', ' order by c.attname)) || case when bool_or(a.is_grantable) then ' and may pass it on' else '' end
		from things t join pg_attribute c on c.attrelid = t.oid and not c.attisdropped, aclexplode(c.attacl) a join who w on w.oid = a.grantee
		where a.grantee <> t.relowner group by t.name, w.name, a.privilege_type
	union all
	select format('schema %s: %s %s', n.nspname, w.name, string_agg(lower(a.privilege_type), ', ' order by a.privilege_type))
		from own n, aclexplode(n.nspacl) a join who w on w.oid = a.grantee where a.grantee <> n.nspowner group by n.nspname, w.name
	union all
	select format('later objects of kind %s in %s: %s %s', d.defaclobjtype, coalesce(n.nspname, 'any schema'), w.name, string_agg(lower(a.privilege_type), ', ' order by a.privilege_type))
		from pg_default_acl d left join pg_namespace n on n.oid = d.defaclnamespace, aclexplode(d.defaclacl) a join who w on w.oid = a.grantee group by d.defaclobjtype, n.nspname, w.name
	union all
	select format('policy %s.%s %s: %s%s to %s', schemaname, tablename, policyname, lower(cmd), case permissive when 'RESTRICTIVE' then ' restrictive' else '' end, array_to_string(roles, ', '))
			|| coalesce(' using ' || qual, '') || coalesce(' check ' || with_check, '') from pg_policies
	union all
	select format('table %s.%s: no row level security', n.nspname, c.relname) from pg_class c join own n on n.oid = c.relnamespace where c.relkind in ('r', 'p') and not c.relrowsecurity
	union all
	select format('function %s.%s(%s): %s%s', n.nspname, p.proname, pg_get_function_identity_arguments(p.oid), string_agg(r.rolname, ', ' order by r.rolname), case when p.prosecdef then ', as the owner' else '' end)
		from pg_proc p join own n on n.oid = p.pronamespace, pg_roles r
		where r.rolname in ('taskpro_app', 'taskpro_auth', 'taskpro_worker') and has_function_privilege(r.oid, p.oid, 'execute') group by n.nspname, p.oid, p.proname, p.prosecdef
	union all
	select format('role %s:%s%s%s%s%s%s', rolname, case when rolcanlogin then ' login' end, case when rolsuper then ' superuser' end, case when rolbypassrls then ' bypassrls' end,
		case when rolcreaterole then ' createrole' end, case when rolcreatedb then ' createdb' end, case when rolreplication then ' replication' end) from pg_roles where rolname !~ '^pg_'
	union all
	select format('member %s of %s%s', m.member::regrole, m.roleid::regrole, case when m.admin_option then ', may add others' end) from pg_auth_members m
		where m.member::regrole::text !~ '^pg_'`

// Everything that decides who reaches what stands in one file, so that a change shows there and somebody reads it.
func TestAccessFile(t *testing.T) {
	t.Parallel()
	conn := dbtest.Connect(t, dbtest.New(t, "access_file", db.Migrations()))
	rows, err := conn.Query(t.Context(), accessSQL)
	if err != nil {
		t.Fatal(err)
	}
	facts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for i, fact := range facts {
		facts[i] = strings.Join(strings.Fields(fact), " ") // PostgreSQL spreads long conditions over several lines
	}
	slices.Sort(facts)
	if *update {
		if err := os.WriteFile(accessFile, []byte(strings.Join(facts, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	committed, err := os.ReadFile(accessFile)
	if err != nil {
		t.Fatal(err)
	}
	known := strings.Split(strings.TrimSpace(string(committed)), "\n")
	var changed []string
	for _, fact := range facts {
		if !slices.Contains(known, fact) {
			changed = append(changed, "+ "+fact)
		}
	}
	for _, fact := range known {
		if !slices.Contains(facts, fact) {
			changed = append(changed, "- "+fact)
		}
	}
	if len(changed) > 0 {
		t.Errorf("who reaches what has changed. A person must read every one of these lines and find it right. Only then:\n"+
			"go test ./server/internal/db -run '^TestAccessFile$' -update\n%s", strings.Join(changed, "\n"))
	}
}
