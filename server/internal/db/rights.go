package db

import (
	"context"
	_ "embed"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KevinPanchal2444/taskpro/server/internal/db/gen"
)

// planned is what the migrations make. TestAccessFile compares it with a new database.
//
//go:embed testdata/access.txt
var planned string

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

// Access answers these facts, sorted. Everybody may read them, so no role of the server needs a right for it.
func Access(ctx context.Context, conn gen.DBTX) ([]string, error) {
	rows, err := conn.Query(ctx, accessSQL)
	if err != nil {
		return nil, err
	}
	facts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	for i, fact := range facts {
		facts[i] = strings.Join(strings.Fields(fact), " ") // PostgreSQL spreads long conditions over several lines
	}
	slices.Sort(facts)
	return facts, err
}

// ofServer finds the facts that concern the server's roles. An installation may have other roles, for its own tools.
var ofServer = regexp.MustCompile(`^policy|taskpro_(app|auth|worker)|EVERYBODY|: no row level security$`)

// RightsFaults compares the rights in the database with the planned ones. "+" stands before what is too much, "-" before
// what is missing.
func (d *DB) RightsFaults(ctx context.Context) (faults []string, err error) {
	err = with(ctx, d.check, func(conn *pgxpool.Conn) error {
		facts, err := Access(ctx, conn)
		if err != nil {
			return err
		}
		known := strings.Split(strings.TrimSpace(planned), "\n")
		for _, fact := range facts {
			if !slices.Contains(known, fact) && ofServer.MatchString(fact) {
				faults = append(faults, "+ "+fact)
			}
		}
		for _, fact := range known {
			if !slices.Contains(facts, fact) && ofServer.MatchString(fact) {
				faults = append(faults, "- "+fact)
			}
		}
		return nil
	})
	return faults, err
}
