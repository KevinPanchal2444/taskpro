// Made by makeTypes.ts from api/openapi.json. Do not edit.
export type AboutBody = {
  /** The largest upload */
  max_file_bytes: number
  /** How many characters a new password needs at least */
  min_password_length: number
  /** What the administrator calls this server */
  name: string
  /** The oldest version of the apps that this server supports */
  oldest_app: string
  /** For single sign-on. Each gets a button */
  providers: Array<Provider>
  /** The ways to sign in without a provider. Empty: a password works only for instance administrators */
  sign_in: Array<'password'>
  /** Of the server */
  version: string
}
export type AcceptRequestBody = {
  /** new: makes one with name and password. password: the one that has the address of the invitation. signed_in: the one that is signed in here */
  account: 'new' | 'password' | 'signed_in'
  name?: string
  password?: string
  /** Only with account signed_in: the address that the person was shown. If somebody else is signed in by now, nobody joins */
  signed_in_as?: string
  /** What stands after # in the link */
  token: string
}
export type AcceptedBody = {
  /** False, and needs is code: after the code, accept again as the one who is signed in. False otherwise: the address must be confirmed first. A mail is on its way there, and its link goes on */
  joined: boolean
  /** As after POST /auth/sign-in */
  needs: 'nothing' | 'code' | 'set_up'
  /** Of the workspace */
  slug: string
}
export type AccessAnswerBody = {
  /** For more projects; null: these are the last ones */
  next_cursor: string | null
  /** Only projects that the person who asks can see too */
  projects: Array<ProjectAccess>
  seq: number
  /** What this person may do apart from projects, and why */
  workspace: Array<AccessReason>
}
export type AccessReason = {
  /** workspace_role: the role in the workspace. setting: what the workspace allows its members. project_role: given to them in this project. open_project: the project is open to the workspace */
  because: 'workspace_role' | 'setting' | 'project_role' | 'open_project'
  /** Its permissions count instead of those of role */
  custom_role: CustomRole | null
  permissions: Array<string>
  role: string
}
export type AccountItem = {
  created_at: string
  /** null: active */
  deactivated_at: string | null
  email: string
  has_password: boolean
  has_second_step: boolean
  id: string
  is_instance_admin: boolean
  /** null: not in the last 30 days */
  last_used_at: string | null
  name: string
  /** Workspaces that would have no active owner without this person */
  only_owner_of: Array<OwnedItem>
}
export type AddressRequestBody = {
  email: string
}
export type AuditEntry = {
  /** Who did it; null: the server itself */
  actor: AuditPerson | null
  /** From which address of the internet it came. Empty: from the server itself, or it is so old that the address was deleted */
  address: string
  at: string
  /** As in the event of this kind */
  data: unknown
  kind: string
  /** Whom it concerns */
  person: AuditPerson | null
  project: AuditProject | null
  /** Every later entry has a higher number. A copy in another system goes on after the highest one that it has */
  seq: number
  /** The invitation, role, webhook, token, import or export */
  subject_id: string | null
  task_id: string | null
  via: 'web' | 'app' | 'token' | 'import' | 'system'
}
export type AuditPerson = {
  id: string
  /** null: this person never belonged to the workspace */
  name: string | null
}
export type AuditProject = {
  id: string
  /** null: the person who asks cannot see this project, or it is gone */
  key: string | null
  name: string | null
}
export type BeforeDeletingAnswerBody = {
  /** Nobody else is instance administrator, so the account cannot be deleted */
  is_last_admin: boolean
  /** Workspaces without another active owner. Those with alone are deleted with the account; the others need another owner first */
  only_owner_of: Array<OwnedItem>
}
export type BinItem = {
  assignee_id: string | null
  /** At least one of them is still open. It prevents nothing */
  blocked: boolean
  /** The tasks that block this one, finished ones too, as far as the person can see them */
  blocked_by: Array<string>
  completed_at: string | null
  counts: BinItemCountsStruct
  created_at: string
  created_by: string
  /** Values of the extra fields that the project uses, by the id of the field: a text, a number, a day like 2027-03-01, the id of an option or a list of them, true, an address, or the id of a person. Those without a value are missing */
  custom: Record<string, unknown>
  /** It is in the bin */
  deleted_at: string | null
  deleted_by: string | null
  due_date: string | null
  /** Name from the old system, for an imported task whose author has no account */
  external_author: string | null
  id: string
  key: string
  label_ids: Array<string>
  number: number
  parent_id: string | null
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority: number
  project_id: string
  /** Place in the manual order: sorts by its bytes, then by id. It cannot be sent */
  rank: string
  start_date: string | null
  status_id: string
  title: string
  type_id: string
  updated_at: string
  version: number
}
export type BinItemCountsStruct = {
  comments: number
  files: number
  subtasks: number
  subtasks_done: number
}
export type BoardAnswerBody = {
  /** One for each status, in their order */
  columns: Array<BoardColumn>
  /** Number of the newest event */
  seq: number
}
export type BoardColumn = {
  /** The first 50 in the manual order */
  items: Array<TaskItem>
  /** For /tasks/query with the same filter, this project and this status. null: these are all */
  next_cursor: string | null
  status_id: string
  /** Of all tasks that match, not only of those here */
  total: number
}
export type ChangesAnswerBody = {
  /** Another one means that the server was restored from a backup, and that its numbers begin again from an older state */
  epoch: string
  events: Array<Event>
  /** There are more events than fit into one answer */
  more: boolean
  /** Ask for what comes after this number next. It can be higher than that of the last event */
  seq: number
}
export type ChangesStruct = {
  /** Somebody who can see the project. /people has the ids, names and addresses */
  assignee_id?: string | null
  /** Extra fields by their id. Those that are not here stay as they are, and null empties one */
  custom?: Record<string, unknown>
  due_date?: string | null
  /** Ids of labels that are added. The answer has all of them as label_ids */
  labels_add?: Array<string>
  /** Ids of labels that are taken away */
  labels_remove?: Array<string>
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority?: number
  start_date?: string | null
  status_id?: string
  type_id?: string
}
export type ChangesStruct1 = {
  /** Somebody who can see the project. /people has the ids, names and addresses */
  assignee_id?: string | null
  /** Extra fields by their id. Those that are not here stay as they are, and null empties one */
  custom?: Record<string, unknown>
  /** Markdown */
  description?: string
  due_date?: string | null
  /** Ids of labels that are added. The answer has all of them as label_ids */
  labels_add?: Array<string>
  /** Ids of labels that are taken away */
  labels_remove?: Array<string>
  /** Another task of the project. Four levels at most */
  parent_id?: string | null
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority?: number
  start_date?: string | null
  status_id?: string
  /** A new task needs one */
  title?: string
  type_id?: string
}
export type CodeEnteredBody = {
  /** Only if this code has finished the set-up. They are never shown again */
  recovery_codes: Array<string>
}
export type CodeListBody = {
  /** Each works once. They are never shown again */
  recovery_codes: Array<string>
}
export type CodeRequestBody = {
  /** Spaces and hyphens do not count */
  code: string
}
export type CommentItem = {
  author_id: string
  /** Markdown */
  body: string
  created_at: string
  /** null: never changed */
  edited_at: string | null
  /** Name from the old system, for an imported comment whose author has no account */
  external_author: string | null
  id: string
  task_id: string
}
export type Condition = {
  /** project, status, status_category, type, priority, assignee, created_by, label, parent, start_date, due_date, created_at, updated_at, completed_at or text. With exactly one project also custom: and the id of an extra field that it uses */
  field: string
  /** in, not_in, empty, not_empty, any_of, all_of, none_of, before, not_before, after, on, between or contains; not every field knows all. not_in and not_before also find what is empty. For a number, before and after mean less and more. A tick box knows empty and not_empty */
  op: string
  /** Ids, numbers, days like 2027-03-01, today, today+7, today-30, week_start or month_start; me for a person */
  values?: Array<unknown>
}
export type CopiesAnswerBody = {
  /** The newest first */
  items: Array<CopyState>
}
export type CopyState = {
  created_at: string
  /** Then it is deleted */
  expires_at: string
  id: string
  /** Why it failed, as a code */
  problem: string | null
  size_bytes: number | null
  state: 'waiting' | 'running' | 'finished' | 'failed'
}
export type CustomRole = {
  id: string
  name: string
}
export type DeleteApiV1WorkspacesByWorkspaceIdRequest = {
  /** The name of the workspace, typed by the person */
  name: string
}
export type DeletedTasksBody = {
  /** The task and everything below it. 0: it was in the bin already */
  count: number
}
export type DeliveriesAnswerBody = {
  /** The newest 50 */
  items: Array<Delivery>
}
export type Delivery = {
  attempts: number
  created_at: string
  event_kind: string
  finished_at: string | null
  /** The header webhook-id of the message */
  id: string
  /** When a waiting message is sent, or sent again */
  next_at: string | null
  /** refused, redirect, no_answer, slow, blocked, certificate, sealed, internal, too_many (5,000 were waiting already), off (the webhook is switched off) or hidden (it may no longer hear of this event) */
  problem: string | null
  /** What the receiver answered last */
  response_status: number | null
  state: 'waiting' | 'sent' | 'failed'
}
export type Event = {
  actor_id: string | null
  at: string
  data: unknown
  kind: string
  person_id: string | null
  project_id: string | null
  seq: number
  subject_id: string | null
  task_id: string | null
  version: number | null
  via: string
}
export type EventItem = {
  created_at: string
  device: string
  id: string
  ip: string
  /** Such as sign_in, sign_in_failed, password_changed. New kinds can be added */
  kind: string
}
export type ExportState = {
  created_at: string
  /** Then it is deleted */
  expires_at: string
  id: string
  kind: 'project' | 'workspace' | 'audit'
  /** Why it failed, as a code */
  problem: string | null
  project_id: string | null
  size_bytes: number | null
  state: 'waiting' | 'running' | 'finished' | 'failed'
}
export type ExportsAnswerBody = {
  /** One's own, the newest 50 */
  items: Array<ExportState>
  /** Number of the newest event */
  seq: number
}
export type FieldFault = {
  code: string
  field: string
  message: string
}
export type FieldItem = {
  /** No task shows it any more. Its values stay stored */
  archived_at: string | null
  id: string
  kind: 'text' | 'number' | 'date' | 'select' | 'multi_select' | 'checkbox' | 'url' | 'person'
  name: string
  /** Of select and multi_select, in their order */
  options: Array<FieldOption>
}
export type FieldListBody = {
  /** All of them, by name. Guests get those of their projects */
  items: Array<FieldItem>
  /** Number of the newest event */
  seq: number
}
export type FieldOption = {
  /** Old tasks keep it, and nobody can choose it any more */
  archived: boolean
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  /** Tasks hold it. Only the server gives ids */
  id: string
  name: string
}
export type FileItem = {
  comment_id: string | null
  /** What the server has found in the content. Only image/png, image/jpeg, image/gif and image/webp are shown */
  content_type: string
  created_at: string
  /** It comes a moment after the upload, and for some pictures never */
  has_thumbnail: boolean
  height: number | null
  id: string
  name: string
  /** Smaller than what was sent if a picture held data of a camera */
  size_bytes: number
  uploaded_by: string
  /** Of a picture as it is shown */
  width: number | null
}
export type Found = {
  /** Names in the first line of a table */
  columns?: Array<string>
  /** Every date can be read as day and month or the other way round */
  dates_unsure?: boolean
  /** What of the source has no place here */
  not_taken?: Array<NotTaken>
  /** All that the token can read in Jira, or that an export holds */
  projects?: Array<FoundProject>
  /** The first ten, each cell with 200 characters at most */
  rows?: Array<Array<string>>
  tasks: number
}
export type FoundProject = {
  key: string
  name: string
  /** In an export: only its members could see it. A new project becomes private too */
  private?: boolean
  tasks: number
}
export type IdentityItem = {
  /** null: this account is not connected */
  connected_at: string | null
  /** False: nobody can sign in with it at the moment */
  enabled: boolean
  /** Of the provider */
  id: string
  last_used_at: string | null
  name: string
}
export type ImportAnswerBody = {
  created_at: string
  created_by: string
  done: number
  file_name: string | null
  finished_at: string | null
  found: Found
  /** There is a token for Jira */
  has_token: boolean
  id: string
  /** The last run, or the one of now, writes no task */
  is_trial: boolean
  mapping: Mapping
  options: Options
  /** Why it failed, as a code */
  problem: string | null
  result: Result
  /** Number of the newest event */
  seq: number
  source: 'csv' | 'jira' | 'taskpro'
  /** ready: a trial run has ended well, so it can start */
  state: 'draft' | 'ready' | 'running' | 'finished' | 'failed' | 'cancelled'
  /** Tasks in the source. null: not counted yet */
  total: number | null
}
export type ImportProblem = {
  code: string
  field?: string
  /** The whole task does not come over. Otherwise only this value */
  left_out?: boolean
  /** In the file, if it is a table */
  line?: number
  /** What the source calls the task */
  name?: string
  /** What stands in the source, at most 200 characters */
  value?: string
}
export type ImportState = {
  created_at: string
  created_by: string
  done: number
  file_name: string | null
  finished_at: string | null
  id: string
  /** The last run, or the one of now, writes no task */
  is_trial: boolean
  /** Why it failed, as a code */
  problem: string | null
  result: Result
  source: 'csv' | 'jira' | 'taskpro'
  /** ready: a trial run has ended well, so it can start */
  state: 'draft' | 'ready' | 'running' | 'finished' | 'failed' | 'cancelled'
  /** Tasks in the source. null: not counted yet */
  total: number | null
}
export type ImportsAnswerBody = {
  /** The newest 50 */
  items: Array<ImportState>
  /** Number of the newest event */
  seq: number
}
export type InstanceSettingsBody = {
  /** Holds for new passwords */
  min_password_length: number
  /** What people see at the sign-in */
  name: string
  /** False: a password lets in only instance administrators */
  password_sign_in: boolean
  /** How many people could not sign in any more without passwords */
  people_without_provider: number
  /** How many people with a password have none yet */
  people_without_second_step: number
  /** How long sign-ins and the addresses in audit logs are kept */
  security_log_days: number
  /** Whoever signs in with a password needs a second step too, and sets one up the next time */
  totp_required: boolean
  who_creates_workspaces: 'admins' | 'everyone'
}
export type IntoPerson = {
  /** How the source calls them */
  from: string
  name?: string
  /** null: somebody without an account */
  user_id: string | null
}
export type IntoPriority = {
  from: string
  to: number
}
export type IntoProject = {
  from: string
  id?: string | null
  key?: string
  /** This import has made the project */
  made?: boolean
  name?: string
}
export type IntoStatus = {
  /** In a new project, which gets a status with the name in from */
  category?: 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
  from: string
  /** The from of its project */
  project: string
  /** In a project that is there already */
  to?: string | null
}
export type InvitationItem = {
  email: string
  /** Can be over; then only sending it again helps */
  expires_at: string
  id: string
  invited_by: string
  /** null: never sent by mail */
  last_sent_at: string | null
  /** null: only into the workspace. The person who asks may not be able to see this project */
  project_id: string | null
  project_role: 'manager' | 'contributor' | 'commenter' | 'viewer' | null
  role: 'admin' | 'member' | 'guest'
}
export type InvitedItem = {
  /** As it was typed */
  email: string
  /** null if nothing was sent */
  invitation: SentInvitation | null
  /** invalid: not an address. member: belongs to the workspace already. invited: has an open invitation already */
  result: 'sent' | 'invalid' | 'member' | 'invited'
}
export type InvitedListBody = {
  /** One for each address, in the same order */
  items: Array<InvitedItem>
}
export type Item = {
  id: string
  /** With it the task is left out if it is gone or has another version by now. Without it nothing is changed if one is gone */
  version?: number
}
export type Item1 = {
  /** Assigned to one of the tasks, watching it, or named in it */
  concerned: boolean
  user_id: string
}
export type JobItem = {
  attempts: number
  created_at: string
  /** Why the last attempt did not succeed. Empty: there was none */
  fault: string
  /** null: it has not ended */
  finished_at: string | null
  id: number
  /** Such as send_mail, run_import. New kinds can be added */
  kind: string
  /** Only for send_mail: which one, such as reset_password */
  mail: string
  /** When it runs next, if it waits */
  next_at: string
  /** cancelled and discarded: it has failed for good */
  state: 'available' | 'pending' | 'retryable' | 'running' | 'scheduled' | 'cancelled' | 'discarded'
}
export type LabelItem = {
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  id: string
  name: string
}
export type LabelListBody = {
  /** All of them, by name. Guests get those that are used in their projects */
  items: Array<LabelItem>
  /** Number of the newest event */
  seq: number
}
export type LinkItem = {
  id: string
  /** As this task sees it */
  kind: 'blocks' | 'blocked_by' | 'relates' | 'duplicates' | 'duplicated_by'
  /** The other one */
  task: TaskItem
}
export type LinkRequestBody = {
  /** What stands after # in the mailed link */
  token: string
}
export type ListAccountItem = {
  items: Array<AccountItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListAuditEntry = {
  items: Array<AuditEntry>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListBinItem = {
  items: Array<BinItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListCommentItem = {
  items: Array<CommentItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListEvent = {
  items: Array<Event>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListEventItem = {
  items: Array<EventItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListIdentityItem = {
  items: Array<IdentityItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListInvitationItem = {
  items: Array<InvitationItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListJobItem = {
  items: Array<JobItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListMemberItem = {
  items: Array<MemberItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListNotification = {
  items: Array<Notification>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListPersonItem = {
  items: Array<PersonItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListPrivateItem = {
  items: Array<PrivateItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListProjectItem = {
  items: Array<ProjectItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListProjectPersonItem = {
  items: Array<ProjectPersonItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListRoleItem = {
  items: Array<RoleItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListSecurityEntry = {
  items: Array<SecurityEntry>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListSessionItem = {
  items: Array<SessionItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type ListWorkspaceSummary = {
  items: Array<WorkspaceSummary>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type MadeBody = {
  id: string
}
export type MadeRoleBody = {
  id: string
}
export type MailSettings = {
  added_to_project: boolean
  assigned: boolean
  commented: boolean
  mentioned: boolean
  /** What is due tomorrow or overdue */
  reminders: boolean
  status_changed: boolean
}
export type Mapping = {
  people?: Array<IntoPerson>
  priorities?: Array<IntoPriority>
  projects?: Array<IntoProject>
  statuses?: Array<IntoStatus>
}
export type Mark = {
  /** Where it has ended, counted in the same way */
  end: number
  /** Where the word begins, counted from 0 in UTF-16 code units, as JavaScript counts */
  start: number
}
export type MemberItem = {
  /** null: no picture. Another value whenever it changes, for ?v= in its address */
  avatar: string | null
  /** A role of the workspace's own, which counts instead of role */
  custom_role: CustomRole | null
  email: string
  id: string
  joined_at: string
  name: string
  role: 'owner' | 'admin' | 'member' | 'guest'
}
export type NewProviderBody = {
  client_id: string
  client_secret: string
  creates_accounts?: boolean
  default_workspace_id?: string | null
  email_domains?: Array<string>
  enabled?: boolean
  /** Address of the provider, exactly as it calls itself */
  issuer: string
  /** Stands on the button at the sign-in */
  name: string
  vouches_for_addresses?: boolean
}
export type NewSecretBody = {
  /** It is never shown again. For one day each message has a signature of the old one too */
  secret: string
}
export type NewStatus = {
  from: string
  to: string
}
export type NewTaskBody = {
  /** Somebody who can see the project. /people has the ids, names and addresses */
  assignee_id?: string | null
  /** Extra fields by their id. Those that are not here stay as they are, and null empties one */
  custom?: Record<string, unknown>
  /** Markdown */
  description?: string
  due_date?: string | null
  /** Ids of labels that are added. The answer has all of them as label_ids */
  labels_add?: Array<string>
  /** Another task of the project. Four levels at most */
  parent_id?: string | null
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority?: number
  project_id: string
  start_date?: string | null
  status_id?: string
  /** A new task needs one */
  title?: string
  type_id?: string
}
export type NewTokenBody = {
  /** What a script sends as Authorization: Bearer … It is never shown again */
  token: string
}
export type NewWebhookBody = {
  id: string
  /** With it the receiver checks that a message is from here. It is never shown again */
  secret: string
}
export type NotTaken = {
  count?: number
  name?: string
  /** sprints, worklogs, permissions, workflows, boards, history, or field */
  what: string
}
export type Notification = {
  /** Who did it. null: nobody, such as for a reminder */
  actor_id: string | null
  comment_id: string | null
  created_at: string
  id: string
  kind: 'assigned' | 'mentioned' | 'commented' | 'status_changed' | 'due_soon' | 'overdue' | 'added_to_project'
  project_id: string | null
  /** The beginning of the comment, in Markdown, with @ for each person */
  quote: string
  read_at: string | null
  /** The task as it is now. Absent: it is about a project, or about several tasks */
  task?: TaskItem
  /** How many tasks somebody was given at once */
  tasks: number
}
export type NotificationSettingsBody = {
  /** What comes by mail when it has been unread for ten minutes. The inbox shows everything */
  mail: MailSettings
}
export type OptionToSave = {
  archived?: boolean
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  /** Of an option that is there already. Without it, a new one is made */
  id?: string
  name: string
}
export type Options = {
  /** Of Jira, without anything behind it */
  address?: string
  charset?: 'utf-8' | 'utf-16le' | 'utf-16be' | 'windows-1250' | 'windows-1251' | 'windows-1252' | 'windows-1254'
  /** What each column of a table is: id, title, description, status, type, priority, assignee, author, labels, parent, start, due, created, completed, new (an extra field that is made for it), field: with the id of an extra field, or empty for nothing */
  columns?: Array<string>
  /** The order of day, month and year */
  dates?: 'ymd' | 'dmy' | 'mdy'
  /** Extra fields of Jira */
  fields?: Array<SourceField>
  /** Keys of the projects of Jira or of an export that come over */
  projects?: Array<string>
  separator?: 'comma' | 'semicolon' | 'tab' | 'pipe'
}
export type OwnedItem = {
  /** Nobody else is there, so the workspace is deleted with the account */
  alone: boolean
  id: string
  name: string
}
export type OwnerCandidate = {
  email: string
  id: string
  name: string
  role: string
}
export type PartState = {
  /** The last mail or its fault, the last backup, the end of the certificate */
  at: string | null
  /** Free space, or the size of the backup */
  bytes: number
  /** Mails or jobs that wait, jobs that have failed, or files that the backup is without */
  count: number
  /** For unreadable and failing the technical reason; for the database its version */
  detail: string
  /** Size of the disk */
  of: number
  /** Empty: in order */
  problem: '' | 'unreadable' | 'none' | 'failing' | 'full' | 'low' | 'late' | 'failed' | 'not_yet' | 'future' | 'old' | 'untried' | 'missing' | 'ended' | 'other_name' | 'soon'
  state: 'ok' | 'warn' | 'wrong'
  what: 'database' | 'mail' | 'storage' | 'jobs' | 'backup' | 'certificate'
}
export type PasswordRequestBody = {
  password: string
}
export type PatchApiV1AdminPeopleByIdRequest = {
  /** False ends all sessions, API tokens and mailed links, and takes the right of an instance administrator */
  active?: boolean
  is_instance_admin?: boolean
  /** Workspaces that may have no active owner from now on, as in only_owner_of */
  without_owner?: Array<string>
}
export type PatchApiV1AdminSettingsRequest = {
  min_password_length?: number
  name?: string
  password_sign_in?: boolean
  security_log_days?: number
  totp_required?: boolean
  who_creates_workspaces?: string
}
export type PatchApiV1WorkspacesByWorkspaceIdCommentsByIdRequest = {
  body: string
}
export type PatchApiV1WorkspacesByWorkspaceIdFieldsByIdRequest = {
  archived?: boolean
  name?: string
  /** All of them, in their new order. Those that are missing become archived */
  options?: Array<OptionToSave>
}
export type PatchApiV1WorkspacesByWorkspaceIdImportsByIdRequest = {
  mapping: Mapping
  options: Options
  /** A personal access token of Jira. It can be read in Jira what its person can. It is stored encrypted until the import has ended, and no answer contains it */
  token?: string
}
export type PatchApiV1WorkspacesByWorkspaceIdLabelsByIdRequest = {
  color?: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  name?: string
}
export type PatchApiV1WorkspacesByWorkspaceIdProjectsByIdRequest = {
  /** False, alone, is the only change that an archived project takes */
  archived?: boolean
  default_role?: 'contributor' | 'commenter' | 'viewer'
  description?: string
  name?: string
  /** Whoever makes a project private stays its manager */
  visibility?: 'workspace' | 'private'
}
export type PatchApiV1WorkspacesByWorkspaceIdRolesByIdRequest = {
  name?: string
  /** All of them, also those that stay */
  permissions?: Array<string>
}
export type PatchApiV1WorkspacesByWorkspaceIdStatusesByIdRequest = {
  /** Its tasks count as done with done and cancelled */
  category?: 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
  color?: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  name?: string
}
export type PatchApiV1WorkspacesByWorkspaceIdTaskTypesByIdRequest = {
  /** Not for the default */
  archived?: boolean
  color?: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  icon?: 'bug' | 'lightbulb' | 'flag' | 'wrench' | 'rocket' | 'target' | 'file-text' | 'book-open' | 'question' | 'shield-check' | 'phone' | 'truck' | 'shopping-cart' | 'paint-brush' | 'flask' | 'check' | 'star' | 'chat-circle' | 'warning' | 'lock-simple' | 'gear' | 'users-three' | 'envelope-simple' | 'calendar-blank'
  /** Only true: the default is replaced by another one */
  is_default?: boolean
  name?: string
  /** Its place among those that are not archived. The others make room */
  position?: number
}
export type PatchApiV1WorkspacesByWorkspaceIdTasksByIdRequest = {
  /** The version that the person had before them */
  base_version: number
  changes: ChangesStruct1
}
export type PatchApiV1WorkspacesByWorkspaceIdViewsByIdRequest = {
  layout?: 'list' | 'board' | 'calendar'
  name?: string
  query?: ViewQuery
  shared?: boolean
}
export type PatchApiV1WorkspacesByWorkspaceIdWebhooksByIdRequest = {
  enabled?: boolean
  event_kinds?: Array<string>
  url?: string
}
export type PatchApiV1WorkspacesByWorkspaceIdRequest = {
  members_create_projects?: boolean
  members_create_tokens?: boolean
  name?: string
  slug?: string
}
export type PersonItem = {
  /** False: this person has left, but old tasks still name them */
  active: boolean
  /** null: no picture. Another value whenever it changes, for ?v= in its address */
  avatar: string | null
  /** null if this person has left, or if the person who asks may not see addresses */
  email: string | null
  id: string
  name: string
}
export type PostApiV1AuthPasswordResetRequest = {
  password: string
  /** What stands after # in the mailed link */
  token: string
}
export type PostApiV1MeDeleteRequest = {
  /** The workspaces that go with the account, because nobody else is there: those of GET /me/delete with alone */
  workspaces: Array<string>
}
export type PostApiV1MePasswordRequest = {
  /** The new one */
  password: string
  /** Always needed, also right after a confirmation */
  present_password: string
}
export type PostApiV1MeTokensRequest = {
  /** How long it works */
  days: number
  /** 1 to 80 characters that say what it is for */
  name: string
  /** write also changes tasks, comments, files, labels and views. manage also does everything else that the person may do in the workspace, except changing owners and deleting it */
  scope: 'read' | 'write' | 'manage'
  workspace_id: string
}
export type PostApiV1WorkspacesByWorkspaceIdExportsRequest = {
  /** audit: the audit log. The others hold tasks, comments and files, as far as the person can see them */
  kind: 'project' | 'workspace' | 'audit'
  /** Only for the kind project */
  project_id?: string | null
}
export type PostApiV1WorkspacesByWorkspaceIdFieldsRequest = {
  /** It can never be changed */
  kind: 'text' | 'number' | 'date' | 'select' | 'multi_select' | 'checkbox' | 'url' | 'person'
  name: string
  options?: Array<OptionToSave>
}
export type PostApiV1WorkspacesByWorkspaceIdImportsRequest = {
  /** taskpro: an export of this product */
  source: 'csv' | 'jira' | 'taskpro'
}
export type PostApiV1WorkspacesByWorkspaceIdInvitationsRequest = {
  emails: Array<string>
  /** Adds them to this project too. Needs project.members there */
  project_id?: string
  /** Together with project_id */
  project_role?: 'manager' | 'contributor' | 'commenter' | 'viewer'
  /** A guest needs a project */
  role: 'admin' | 'member' | 'guest'
}
export type PostApiV1WorkspacesByWorkspaceIdLabelsRequest = {
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  /** 1 to 40 characters. Red and red are the same name */
  name: string
}
export type PostApiV1WorkspacesByWorkspaceIdNotificationsReadRequest = {
  all?: boolean
  ids?: Array<string>
  /** All about this task */
  task_id?: string
  /** The time in the answer of the request that is taken back */
  undo?: string
}
export type PostApiV1WorkspacesByWorkspaceIdProjectsByIdStatusesRequest = {
  category: 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  name: string
}
export type PostApiV1WorkspacesByWorkspaceIdProjectsRequest = {
  default_role?: 'contributor' | 'commenter' | 'viewer'
  /** 2 to 10 capital letters and digits, beginning with a letter. It can never be changed */
  key: string
  name: string
  visibility?: 'workspace' | 'private'
}
export type PostApiV1WorkspacesByWorkspaceIdRolesRequest = {
  name: string
  /** With workspace.read or project.read. Nothing that the person may not do themselves */
  permissions: Array<string>
  scope: 'workspace' | 'project'
}
export type PostApiV1WorkspacesByWorkspaceIdTaskTypesRequest = {
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  icon: 'bug' | 'lightbulb' | 'flag' | 'wrench' | 'rocket' | 'target' | 'file-text' | 'book-open' | 'question' | 'shield-check' | 'phone' | 'truck' | 'shopping-cart' | 'paint-brush' | 'flask' | 'check' | 'star' | 'chat-circle' | 'warning' | 'lock-simple' | 'gear' | 'users-three' | 'envelope-simple' | 'calendar-blank'
  name: string
}
export type PostApiV1WorkspacesByWorkspaceIdTasksBoardRequest = {
  /** Without one for projects, because a board shows one */
  filter?: Array<Condition>
  project_id: string
}
export type PostApiV1WorkspacesByWorkspaceIdTasksBulkRequest = {
  /** The same for all of them. Send one of changes, transfer and in_bin */
  changes?: ChangesStruct
  /** true puts them into the bin with everything below them, false takes them out again */
  in_bin?: boolean
  tasks: Array<Item>
  /** Moves them to another project */
  transfer?: TransferTo
}
export type PostApiV1WorkspacesByWorkspaceIdTasksByIdCommentsRequest = {
  /** Markdown, 50,000 characters at most */
  body: string
  /** Uploads that belong to this comment */
  file_ids?: Array<string>
}
export type PostApiV1WorkspacesByWorkspaceIdTasksByIdFilesRequest = {
  /** Files that this person has uploaded within the last 24 hours and not attached yet. All or none */
  file_ids: Array<string>
}
export type PostApiV1WorkspacesByWorkspaceIdTasksByIdLinksRequest = {
  /** As the task of the path sees it */
  kind: 'blocks' | 'blocked_by' | 'relates' | 'duplicates' | 'duplicated_by'
  /** The other one, in any project that the person can see */
  task_id: string
}
export type PostApiV1WorkspacesByWorkspaceIdTasksByIdMoveRequest = {
  /** The task above. It decides if both are sent and are no longer next to each other */
  after_id?: string
  /** The task below. Without both, or if both are gone: to the end */
  before_id?: string
  /** The column. Without it the status stays, and neighbours can have any status */
  status_id?: string
}
export type PostApiV1WorkspacesByWorkspaceIdTasksQueryRequest = {
  count?: boolean
  /** next_cursor of the page before, with the same filter and sort */
  cursor?: string
  /** All conditions must hold. Without one for projects, archived projects are left out */
  filter?: Array<Condition>
  limit?: number
  /** Without it: the manual order if the filter names one project, otherwise the latest change first */
  sort?: Array<Sort>
}
export type PostApiV1WorkspacesByWorkspaceIdTasksReadRequest = {
  ids: Array<string>
}
export type PostApiV1WorkspacesByWorkspaceIdTasksTransferPreviewRequest = {
  project_id: string
  task_ids: Array<string>
}
export type PostApiV1WorkspacesByWorkspaceIdViewsRequest = {
  layout: 'list' | 'board' | 'calendar'
  name: string
  project_id?: string
  query: ViewQuery
  shared?: boolean
}
export type PostApiV1WorkspacesByWorkspaceIdWebhooksRequest = {
  event_kinds: Array<string>
  /** Without it: all projects that are open to the workspace */
  project_id?: string | null
  /** Where the messages go. https, unless the administrator has allowed an internal network */
  url: string
}
export type PostApiV1WorkspacesRequest = {
  name: string
  slug: string
}
export type PrivateItem = {
  id: string
  key: string
  managers: Array<string>
  name: string
}
export type Problem = {
  code: 'already_exists' | 'app_too_old' | 'busy' | 'confirmation_required' | 'conflict' | 'feed_expired' | 'filter_invalid' | 'forbidden' | 'idempotency_mismatch' | 'internal' | 'last_owner' | 'not_found' | 'not_signed_in' | 'still_in_use' | 'storage_full' | 'too_large' | 'too_many_requests' | 'unsupported_media_type' | 'validation_failed'
  current?: unknown
  detail?: string
  errors?: Array<FieldFault>
  request_id: string
  status: number
  title: string
  type: string
}
export type ProblemListBody = {
  items: Array<ImportProblem>
  /** For ?cursor=. null: this is the end */
  next_cursor: string | null
}
export type ProfileBody = {
  /** null: no picture. Another value whenever it changes, for ?v= in its address */
  avatar: string | null
  can_create_workspaces: boolean
  email: string
  /** False: this account signs in only through a provider, and confirms with it too */
  has_password: boolean
  id: string
  is_instance_admin: boolean
  locale: string
  name: string
  timezone: string
  workspaces: Array<ProfileWorkspace>
}
export type ProfileChangeBody = {
  locale?: string
  name?: string
  timezone?: string
}
export type ProfileWorkspace = {
  /** A role of the workspace's own, which counts instead of role */
  custom_role: CustomRole | null
  id: string
  name: string
  role: 'owner' | 'admin' | 'member' | 'guest'
  slug: string
}
export type ProjectAccess = {
  /** True: whatever the reasons say, it can only be read, exported and deleted */
  archived: boolean
  id: string
  key: string
  name: string
  /** All of them count together */
  reasons: Array<AccessReason>
}
export type ProjectBody = {
  archived_at: string | null
  /** Whether the person who asks may create tasks here. A role of the workspace's own can allow this without more */
  creates_tasks: boolean
  /** What an open project lets members do */
  default_role: 'contributor' | 'commenter' | 'viewer'
  /** It can be restored for 30 days */
  deleted_at: string | null
  description: string
  /** The extra fields that it uses, in their order. Tasks show no values of archived ones */
  fields: Array<UsedField>
  id: string
  /** Stands before the number of each task and never changes */
  key: string
  name: string
  /** Of the person who asks. In an archived project only reading, exporting, deleting and bringing it back work */
  permissions: Array<string>
  /** Of the person who asks: the highest one whose permissions they all have */
  role: 'manager' | 'contributor' | 'commenter' | 'viewer'
  /** Number of the newest event */
  seq: number
  /** In their order */
  statuses: Array<StatusItem>
  /** workspace: open to everybody in it except guests */
  visibility: 'workspace' | 'private'
}
export type ProjectItem = {
  archived_at: string | null
  /** Whether the person who asks may create tasks here. A role of the workspace's own can allow this without more */
  creates_tasks: boolean
  /** What an open project lets members do */
  default_role: 'contributor' | 'commenter' | 'viewer'
  /** It can be restored for 30 days */
  deleted_at: string | null
  id: string
  /** Stands before the number of each task and never changes */
  key: string
  name: string
  /** Of the person who asks: the highest one whose permissions they all have */
  role: 'manager' | 'contributor' | 'commenter' | 'viewer'
  /** workspace: open to everybody in it except guests */
  visibility: 'workspace' | 'private'
}
export type ProjectPersonItem = {
  /** null: no picture. Another value whenever it changes, for ?v= in its address */
  avatar: string | null
  /** A role of the workspace's own that was given to them in this project. It counts instead of own_role */
  custom_role: CustomRole | null
  id: string
  name: string
  /** Given to them in this project; null: they are here only because it is open */
  own_role: 'manager' | 'contributor' | 'commenter' | 'viewer' | null
  /** What this person may do here */
  role: 'manager' | 'contributor' | 'commenter' | 'viewer'
}
export type ProjectRoleBody = {
  role?: 'manager' | 'contributor' | 'commenter' | 'viewer'
  /** Instead of role: one of the workspace's own roles for projects */
  role_id?: string
}
export type Provider = {
  id: string
  name: string
}
export type ProviderChangeBody = {
  client_secret?: string
  creates_accounts?: boolean
  default_workspace_id?: string | null
  email_domains?: Array<string>
  enabled?: boolean
  name?: string
  vouches_for_addresses?: boolean
}
export type ProviderItem = {
  client_id: string
  creates_accounts: boolean
  /** New accounts become members there; null: of none */
  default_workspace_id: string
  email_domains: Array<string>
  enabled: boolean
  id: string
  issuer: string
  name: string
  /** How many accounts are connected with it */
  people: number
  /** The administrator says: only we give out addresses in this directory */
  vouches_for_addresses: boolean
}
export type ProviderListBody = {
  items: Array<ProviderItem>
  /** To enter at the provider, as the address to which it sends people back */
  return_address: string
}
export type PutApiV1WorkspacesByWorkspaceIdProjectsByIdFieldsByFieldIdRequest = {
  /** The lowest comes first */
  position: number
  /** New tasks need a value, and nobody can empty it. Old tasks stay as they are */
  required: boolean
}
export type PutApiV1WorkspacesByWorkspaceIdProjectsByIdStatusesOrderRequest = {
  /** All statuses of the project, in their new order */
  ids: Array<string>
}
export type ReadAnswerBody = {
  /** Send it as undo to take this back. null: there was nothing to mark */
  at: string | null
}
export type Result = {
  changed: number
  comments: number
  created: number
  files: number
  left_out: number
  links: number
  unchanged: number
}
export type RoleChangeBody = {
  role?: 'admin' | 'member' | 'guest'
  /** Instead of role: one of the workspace's own roles */
  role_id?: string
}
export type RoleItem = {
  id: string
  /** False: this role allows more than the person who asks may do, or they may not change roles at all */
  may_change: boolean
  name: string
  /** How many have it. 0 for who may not change roles of this kind */
  people: number
  permissions: Array<string>
  /** In how many projects, those that the person cannot see included */
  projects: number
  /** workspace: it replaces what a member may do. project: it is given to somebody in a project */
  scope: 'workspace' | 'project'
}
export type SearchAnswerBody = {
  /** At most 50. First the task that has this key or number, then hits in the title, in the description and in a comment; of equal ones the newest first */
  items: Array<SearchHit>
  /** The present key of the one task that has the key, an old key or the number that was searched for. It is the first of the items */
  meant: string | null
  /** The words are so common that only the newest hits were ranked */
  only_newest: boolean
}
export type SearchHit = {
  assignee_id: string | null
  /** At least one of them is still open. It prevents nothing */
  blocked: boolean
  /** The tasks that block this one, finished ones too, as far as the person can see them */
  blocked_by: Array<string>
  /** The comment from which the passage comes. null: it comes from the description */
  comment_id: string | null
  completed_at: string | null
  counts: SearchHitCountsStruct
  created_at: string
  created_by: string
  /** Values of the extra fields that the project uses, by the id of the field: a text, a number, a day like 2027-03-01, the id of an option or a list of them, true, an address, or the id of a person. Those without a value are missing */
  custom: Record<string, unknown>
  /** It is in the bin */
  deleted_at: string | null
  due_date: string | null
  /** Name from the old system, for an imported task whose author has no account */
  external_author: string | null
  id: string
  key: string
  label_ids: Array<string>
  number: number
  parent_id: string | null
  /** A piece of the text, as it was written and without marks. Never HTML. Empty if the task has no description */
  passage: string
  /** The found words in the passage */
  passage_marks: Array<Mark>
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority: number
  project_id: string
  /** Place in the manual order: sorts by its bytes, then by id. It cannot be sent */
  rank: string
  start_date: string | null
  status_id: string
  title: string
  /** The found words in the title */
  title_marks: Array<Mark>
  type_id: string
  updated_at: string
  version: number
}
export type SearchHitCountsStruct = {
  comments: number
  files: number
  subtasks: number
  subtasks_done: number
}
export type SecondStepBody = {
  /** null: the second step is off */
  on_since: string | null
  recovery_codes_left: number
  /** True: the installation demands it from everybody who signs in with a password */
  required: boolean
}
export type SecurityEntry = {
  /** Only if it was somebody else, such as an administrator */
  actor: SecurityPerson | null
  at: string
  /** Only for settings_changed: each setting with its old and new value */
  changes: unknown
  device: string
  id: string
  ip: string
  /** Such as sign_in, sign_in_failed, settings_changed. New kinds can be added */
  kind: string
  /** Whose account it is; null: nobody has the address that was entered, or the account is gone */
  person: SecurityPerson | null
}
export type SecurityPerson = {
  id: string
  name: string
}
export type SentInvitation = {
  expires_at: string
  id: string
  /** To hand over, because this server sends no mail; null: it was mailed */
  link: string | null
}
export type SessionItem = {
  created_at: string
  /** The session that asks */
  current: boolean
  /** Such as Firefox on Windows. Empty if it is not known */
  device: string
  id: string
  ip: string
  kind: 'web' | 'app'
  /** Exact to five minutes */
  last_seen_at: string
}
export type SetupRequestBody = {
  email: string
  name: string
  password: string
  /** What stands after # in the address from the log of the server */
  token: string
  workspace: WorkspaceStruct
}
export type SetupStateBody = {
  /** True: nobody has set up this server yet */
  open: boolean
}
export type ShownInvitationBody = {
  /** True: the address has an account */
  account_exists: boolean
  /** True: the link was copied and not mailed, and this server can send mail. Without an account that has the address, accepting only sends a mail there, and its link goes on */
  confirm: boolean
  /** The address that the invitation is for */
  email: string
  invited_by: string
  /** Name of the project that the invitation leads to; null: only into the workspace */
  project: string | null
  role: 'admin' | 'member' | 'guest'
  /** The address of the account that is signed in here; null: none. If it is not the one of the invitation, ask which one is meant */
  signed_in_as: string | null
  workspace: string
}
export type SignInRequestBody = {
  email: string
  password: string
}
export type SignOnBegunBody = {
  /** At the provider. The browser goes there next */
  address: string
}
export type SignOnRequestBody = {
  /** connect: the account there with the one that is signed in here. confirm: that it is really this person, in place of the password */
  purpose: 'sign_in' | 'connect' | 'confirm'
  /** The page of the web app on which it ends, such as /w/example */
  to: string
}
export type SignedInBody = {
  /** nothing: the person is signed in. code: of the authenticator app, or a recovery code, for POST /auth/totp. set_up: the installation demands a second step and the person has none yet, so POST /auth/totp/set-up comes first */
  needs: 'nothing' | 'code' | 'set_up'
}
export type Sort = {
  direction: 'asc' | 'desc'
  /** rank, key, priority, start_date, due_date, created_at, updated_at or completed_at. With exactly one project also custom: and the id of an extra field that is a number, a date or a select. Tasks without a value come last */
  field: string
}
export type SourceField = {
  /** new, field: with the id of an extra field, or empty for nothing */
  as: string
  id: string
  /** The kind that is made for it */
  kind: 'text' | 'number' | 'date' | 'select' | 'multi_select' | 'checkbox' | 'person' | 'url'
  name: string
}
export type StatusAnswerBody = {
  items: Array<PartState>
  /** Of the server */
  version: string
}
export type StatusItem = {
  category: 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  id: string
  name: string
  position: number
}
export type TaskBody = {
  assignee_id: string | null
  /** At least one of them is still open. It prevents nothing */
  blocked: boolean
  /** The tasks that block this one, finished ones too, as far as the person can see them */
  blocked_by: Array<string>
  completed_at: string | null
  counts: TaskBodyCountsStruct
  created_at: string
  created_by: string
  /** Values of the extra fields that the project uses, by the id of the field: a text, a number, a day like 2027-03-01, the id of an option or a list of them, true, an address, or the id of a person. Those without a value are missing */
  custom: Record<string, unknown>
  /** It is in the bin */
  deleted_at: string | null
  /** Markdown */
  description: string
  due_date: string | null
  /** Name from the old system, for an imported task whose author has no account */
  external_author: string | null
  /** The first 500, those of its comments too, in the order of uploading */
  files: Array<FileItem>
  id: string
  key: string
  label_ids: Array<string>
  /** Those of which the person can see both tasks */
  links: Array<LinkItem>
  number: number
  parent_id: string | null
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority: number
  project_id: string
  /** Place in the manual order: sorts by its bytes, then by id. It cannot be sent */
  rank: string
  /** Number of the newest event */
  seq: number
  start_date: string | null
  status_id: string
  /** The first 200 of those directly below, in the manual order */
  subtasks: Array<TaskItem>
  title: string
  type_id: string
  updated_at: string
  version: number
  /** Who hears about the task */
  watcher_ids: Array<string>
}
export type TaskBodyCountsStruct = {
  comments: number
  files: number
  subtasks: number
  subtasks_done: number
}
export type TaskItem = {
  assignee_id: string | null
  /** At least one of them is still open. It prevents nothing */
  blocked: boolean
  /** The tasks that block this one, finished ones too, as far as the person can see them */
  blocked_by: Array<string>
  completed_at: string | null
  counts: TaskItemCountsStruct
  created_at: string
  created_by: string
  /** Values of the extra fields that the project uses, by the id of the field: a text, a number, a day like 2027-03-01, the id of an option or a list of them, true, an address, or the id of a person. Those without a value are missing */
  custom: Record<string, unknown>
  /** It is in the bin */
  deleted_at: string | null
  due_date: string | null
  /** Name from the old system, for an imported task whose author has no account */
  external_author: string | null
  id: string
  key: string
  label_ids: Array<string>
  number: number
  parent_id: string | null
  /** 0: none, 1: low, 2: medium, 3: high, 4: urgent */
  priority: number
  project_id: string
  /** Place in the manual order: sorts by its bytes, then by id. It cannot be sent */
  rank: string
  start_date: string | null
  status_id: string
  title: string
  type_id: string
  updated_at: string
  version: number
}
export type TaskItemCountsStruct = {
  comments: number
  files: number
  subtasks: number
  subtasks_done: number
}
export type TaskListBody = {
  /** In the order in which they were asked for. Those that do not exist, or that one may not see, are missing */
  items: Array<TaskItem>
  /** Number of the newest event */
  seq: number
}
export type TaskPageBody = {
  /** Only if asked for. 1001 means: more than 1000 */
  count?: number
  items: Array<TaskItem>
  /** For the next page; null: this is the last one */
  next_cursor: string | null
  /** Only in a workspace: number of the newest event that this answer contains */
  seq?: number
}
export type TaskTypeItem = {
  /** Old tasks keep it, new ones cannot get it */
  archived_at: string | null
  color: 'gray' | 'blue' | 'cyan' | 'green' | 'amber' | 'red' | 'pink' | 'violet'
  icon: string
  id: string
  /** Of a new task, if nothing else is chosen */
  is_default: boolean
  name: string
  position: number
}
export type TaskTypeListBody = {
  /** In their order */
  items: Array<TaskTypeItem>
  /** Number of the newest event */
  seq: number
}
export type TokenItem = {
  created_at: string
  expires_at: string
  id: string
  /** The day, in UTC. null: never */
  last_used_on: string | null
  name: string
  scope: 'read' | 'write' | 'manage'
  /** False: its time is over, the person has left the workspace, or the workspace allows members no tokens */
  works: boolean
  /** The name of the only workspace in which it works */
  workspace: string
}
export type TokenListBody = {
  items: Array<TokenItem>
}
export type TotpSecretBody = {
  /** Begins with otpauth:// and opens an app on the same device */
  address: string
  /** The address as a path of SVG: dark squares of 1 × 1 */
  qr: string
  /** Width and height of the picture, without the free space around it */
  qr_size: number
  /** To type into the app, if it cannot read the picture */
  secret: string
}
export type TransferPreviewBody = {
  /** Extra fields with a value that the project does not use. The values stay, and are seen again when the task comes back */
  hidden_fields: Array<string>
  /** Who sees the tasks now and cannot see the project */
  lose_access: Array<Item1>
  /** The status that a task with each of these gets, if the request does not say another one */
  statuses: Array<NewStatus>
  /** How many tasks move, with all below them. Those that are in the project already do not count */
  tasks: number
}
export type TransferTo = {
  project_id: string
  /** What is missing here gets the status with the same name, or else the first one of the same category */
  statuses?: Array<NewStatus>
}
export type TriedItem = {
  /** For other_name what the provider calls itself, for apart how far the clocks are apart */
  detail: string
  /** Empty: in order */
  problem: '' | 'blocked' | 'other_name' | 'certificate' | 'slow' | 'sealed' | 'no_answer' | 'no_description' | 'no_keys' | 'apart' | 'wrong_secret' | 'strange' | 'unknown' | 'expired'
  what: 'address' | 'keys' | 'times' | 'secret'
}
export type TriedProviderBody = {
  /** In the order in which they were made. If the address does not work, it is the only one */
  checks: Array<TriedItem>
}
export type UnreadCountBody = {
  /** Number of the newest event */
  seq: number
  /** 1000 means that many or more */
  unread: number
}
export type UsedField = {
  /** No task shows it any more. Its values stay stored */
  archived_at: string | null
  id: string
  kind: 'text' | 'number' | 'date' | 'select' | 'multi_select' | 'checkbox' | 'url' | 'person'
  name: string
  /** Of select and multi_select, in their order */
  options: Array<FieldOption>
  position: number
  /** New tasks need a value, and nobody can empty it */
  required: boolean
}
export type ViewItem = {
  id: string
  layout: 'list' | 'board' | 'calendar'
  name: string
  /** Only this person changes it */
  owner_id: string
  /** null: it goes across projects */
  project_id: string | null
  query: ViewQuery
  /** With everybody who can see the project, or without one with all members except guests */
  shared: boolean
}
export type ViewListBody = {
  /** One's own and those that others share, by name */
  items: Array<ViewItem>
  /** Number of the newest event */
  seq: number
}
export type ViewQuery = {
  /** Of the list: key, title, status, priority, assignee, labels, type, start_date, due_date, created_at, updated_at, or custom: and the id of an extra field. Empty: the usual ones */
  columns: Array<string>
  /** As for /tasks/query. It is stored as it is: me and today mean the person who looks and the day on which they look. It can name things that others cannot see or that were deleted since; these match nothing */
  filter: Array<Condition>
  /** On a board: also what was finished long ago */
  finished?: boolean
  sort: Array<Sort>
}
export type WebhookItem = {
  created_at: string
  created_by: string
  enabled: boolean
  event_kinds: Array<string>
  /** Nothing has arrived since then. After three days the webhook is switched off */
  failing_since: string | null
  id: string
  /** null: all projects that are open to the workspace */
  project_id: string | null
  url: string
}
export type WebhooksAnswerBody = {
  items: Array<WebhookItem>
}
export type WorkspaceBody = {
  id: string
  members_create_projects: boolean
  members_create_tokens: boolean
  name: string
  /** Of the person who asks, apart from projects */
  permissions: Array<string>
  /** Of the person who asks */
  role: 'owner' | 'admin' | 'member' | 'guest'
  /** Number of the newest event */
  seq: number
  /** The part of the address that stands for this workspace */
  slug: string
}
export type WorkspaceOwner = {
  active: boolean
  email: string
  id: string
  name: string
}
export type WorkspaceStruct = {
  name: string
  slug: string
}
export type WorkspaceSummary = {
  /** Whom you can make the owner. Empty as long as there is an active owner; at most 100, admins first */
  candidates: Array<OwnerCandidate>
  created_at: string
  /** null: in use */
  deleted_at: string | null
  file_bytes: number
  id: string
  name: string
  owners: Array<WorkspaceOwner>
  people: number
  /** Only if it is deleted and somebody is still in it */
  restorable_until: string | null
  slug: string
  tasks: number
}

export type Endpoints = {
  'GET /.well-known/taskpro': { answer: AboutBody }
  'GET /admin/jobs': { query?: { limit?: number; cursor?: string; state?: 'waiting' | 'failed'; kind?: string }; answer: ListJobItem }
  'POST /admin/jobs/{id}/retry': { path: { id: number }; answer: undefined }
  'GET /admin/people': { query?: { limit?: number; cursor?: string; q?: string }; answer: ListAccountItem }
  'DELETE /admin/people/{id}': { path: { id: string }; query?: { workspaces?: Array<string> }; answer: undefined }
  'PATCH /admin/people/{id}': { path: { id: string }; body: PatchApiV1AdminPeopleByIdRequest; answer: undefined }
  'POST /admin/people/{id}/end-sessions': { path: { id: string }; answer: undefined }
  'POST /admin/people/{id}/reset-totp': { path: { id: string }; answer: undefined }
  'GET /admin/providers': { answer: ProviderListBody }
  'POST /admin/providers': { body: NewProviderBody; answer: MadeBody }
  'DELETE /admin/providers/{id}': { path: { id: string }; answer: undefined }
  'PATCH /admin/providers/{id}': { path: { id: string }; body: ProviderChangeBody; answer: undefined }
  'POST /admin/providers/{id}/test': { path: { id: string }; answer: TriedProviderBody }
  'GET /admin/security-events': { query?: { limit?: number; cursor?: string; person?: string; since?: string; until?: string }; answer: ListSecurityEntry }
  'GET /admin/settings': { answer: InstanceSettingsBody }
  'PATCH /admin/settings': { body: PatchApiV1AdminSettingsRequest; answer: undefined }
  'GET /admin/status': { answer: StatusAnswerBody }
  'POST /admin/test-mail': { answer: undefined }
  'GET /admin/workspaces': { query?: { limit?: number; cursor?: string; q?: string }; answer: ListWorkspaceSummary }
  'PUT /admin/workspaces/{id}/owners/{user_id}': { path: { id: string; user_id: string }; answer: undefined }
  'POST /admin/workspaces/{id}/restore': { path: { id: string }; answer: undefined }
  'POST /auth/email/confirm': { body: LinkRequestBody; answer: undefined }
  'POST /auth/email/stop': { body: LinkRequestBody; answer: undefined }
  'POST /auth/oidc/{provider_id}/start': { path: { provider_id: string }; body: SignOnRequestBody; answer: SignOnBegunBody }
  'POST /auth/password/forgot': { body: AddressRequestBody; answer: undefined }
  'POST /auth/password/reset': { body: PostApiV1AuthPasswordResetRequest; answer: undefined }
  'POST /auth/sign-in': { body: SignInRequestBody; answer: SignedInBody }
  'POST /auth/sign-out': { answer: undefined }
  'DELETE /auth/totp': { answer: undefined }
  'POST /auth/totp': { body: CodeRequestBody; answer: CodeEnteredBody }
  'POST /auth/totp/set-up': { answer: TotpSecretBody }
  'POST /invitations/accept': { body: AcceptRequestBody; answer: AcceptedBody }
  'POST /invitations/show': { body: LinkRequestBody; answer: ShownInvitationBody }
  'GET /me': { answer: ProfileBody }
  'PATCH /me': { body: ProfileChangeBody; answer: ProfileBody }
  'DELETE /me/avatar': { answer: undefined }
  'PUT /me/avatar': { body: Blob; answer: undefined }
  'POST /me/confirm': { body: PasswordRequestBody; answer: undefined }
  'GET /me/delete': { answer: BeforeDeletingAnswerBody }
  'POST /me/delete': { body: PostApiV1MeDeleteRequest; answer: undefined }
  'POST /me/email': { body: AddressRequestBody; answer: undefined }
  'GET /me/exports': { answer: CopiesAnswerBody }
  'POST /me/exports': { answer: undefined }
  'GET /me/exports/{id}/content': { path: { id: string }; answer: string }
  'GET /me/identities': { answer: ListIdentityItem }
  'DELETE /me/identities/{provider_id}': { path: { provider_id: string }; answer: undefined }
  'POST /me/password': { body: PostApiV1MePasswordRequest; answer: undefined }
  'POST /me/recovery-codes': { answer: CodeListBody }
  'GET /me/security-events': { query?: { limit?: number; cursor?: string }; answer: ListEventItem }
  'DELETE /me/sessions': { answer: undefined }
  'GET /me/sessions': { answer: ListSessionItem }
  'DELETE /me/sessions/{id}': { path: { id: string }; answer: undefined }
  'GET /me/tokens': { answer: TokenListBody }
  'POST /me/tokens': { body: PostApiV1MeTokensRequest; answer: NewTokenBody }
  'DELETE /me/tokens/{id}': { path: { id: string }; answer: undefined }
  'DELETE /me/totp': { answer: undefined }
  'GET /me/totp': { answer: SecondStepBody }
  'POST /me/totp': { answer: TotpSecretBody }
  'POST /me/totp/activate': { body: CodeRequestBody; answer: CodeListBody }
  'GET /setup': { answer: SetupStateBody }
  'POST /setup': { body: SetupRequestBody; answer: undefined }
  'POST /workspaces': { body: PostApiV1WorkspacesRequest; answer: WorkspaceBody }
  'DELETE /workspaces/{workspace_id}': { path: { workspace_id: string }; body: DeleteApiV1WorkspacesByWorkspaceIdRequest; answer: undefined }
  'GET /workspaces/{workspace_id}': { path: { workspace_id: string }; answer: WorkspaceBody }
  'PATCH /workspaces/{workspace_id}': { path: { workspace_id: string }; body: PatchApiV1WorkspacesByWorkspaceIdRequest; answer: WorkspaceBody }
  'GET /workspaces/{workspace_id}/audit': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string; person?: string; kind?: string; since?: string; until?: string }; answer: ListAuditEntry }
  'GET /workspaces/{workspace_id}/changes': { path: { workspace_id: string }; query?: { since?: number; epoch?: string }; answer: ChangesAnswerBody }
  'DELETE /workspaces/{workspace_id}/comments/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/comments/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdCommentsByIdRequest; answer: CommentItem }
  'GET /workspaces/{workspace_id}/exports': { path: { workspace_id: string }; answer: ExportsAnswerBody }
  'POST /workspaces/{workspace_id}/exports': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdExportsRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/exports/{id}/content': { path: { workspace_id: string; id: string }; answer: string }
  'GET /workspaces/{workspace_id}/fields': { path: { workspace_id: string }; answer: FieldListBody }
  'POST /workspaces/{workspace_id}/fields': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdFieldsRequest; answer: FieldItem }
  'PATCH /workspaces/{workspace_id}/fields/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdFieldsByIdRequest; answer: undefined }
  'POST /workspaces/{workspace_id}/files': { path: { workspace_id: string }; query?: { project_id?: string }; body: Blob; answer: FileItem }
  'DELETE /workspaces/{workspace_id}/files/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/files/{id}/content': { path: { workspace_id: string; id: string }; answer: string }
  'GET /workspaces/{workspace_id}/files/{id}/thumbnail': { path: { workspace_id: string; id: string }; answer: string }
  'GET /workspaces/{workspace_id}/imports': { path: { workspace_id: string }; answer: ImportsAnswerBody }
  'POST /workspaces/{workspace_id}/imports': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdImportsRequest; answer: ImportAnswerBody }
  'GET /workspaces/{workspace_id}/imports/{id}': { path: { workspace_id: string; id: string }; answer: ImportAnswerBody }
  'PATCH /workspaces/{workspace_id}/imports/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdImportsByIdRequest; answer: ImportAnswerBody }
  'POST /workspaces/{workspace_id}/imports/{id}/cancel': { path: { workspace_id: string; id: string }; answer: undefined }
  'POST /workspaces/{workspace_id}/imports/{id}/check': { path: { workspace_id: string; id: string }; answer: undefined }
  'PUT /workspaces/{workspace_id}/imports/{id}/content': { path: { workspace_id: string; id: string }; body: Blob; answer: undefined }
  'GET /workspaces/{workspace_id}/imports/{id}/problems': { path: { workspace_id: string; id: string }; query?: { cursor?: string }; answer: ProblemListBody }
  'POST /workspaces/{workspace_id}/imports/{id}/start': { path: { workspace_id: string; id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/invitations': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string }; answer: ListInvitationItem }
  'POST /workspaces/{workspace_id}/invitations': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdInvitationsRequest; answer: InvitedListBody }
  'DELETE /workspaces/{workspace_id}/invitations/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'POST /workspaces/{workspace_id}/invitations/{id}/resend': { path: { workspace_id: string; id: string }; answer: SentInvitation }
  'GET /workspaces/{workspace_id}/labels': { path: { workspace_id: string }; answer: LabelListBody }
  'POST /workspaces/{workspace_id}/labels': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdLabelsRequest; answer: LabelItem }
  'DELETE /workspaces/{workspace_id}/labels/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/labels/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdLabelsByIdRequest; answer: undefined }
  'POST /workspaces/{workspace_id}/leave': { path: { workspace_id: string }; answer: undefined }
  'DELETE /workspaces/{workspace_id}/links/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/members': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string }; answer: ListMemberItem }
  'DELETE /workspaces/{workspace_id}/members/{user_id}': { path: { workspace_id: string; user_id: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/members/{user_id}': { path: { workspace_id: string; user_id: string }; body: RoleChangeBody; answer: undefined }
  'GET /workspaces/{workspace_id}/members/{user_id}/access': { path: { workspace_id: string; user_id: string }; query?: { limit?: number; cursor?: string }; answer: AccessAnswerBody }
  'GET /workspaces/{workspace_id}/notification-settings': { path: { workspace_id: string }; answer: NotificationSettingsBody }
  'PUT /workspaces/{workspace_id}/notification-settings': { path: { workspace_id: string }; body: NotificationSettingsBody; answer: undefined }
  'GET /workspaces/{workspace_id}/notifications': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string; unread?: boolean }; answer: ListNotification }
  'GET /workspaces/{workspace_id}/notifications/count': { path: { workspace_id: string }; answer: UnreadCountBody }
  'POST /workspaces/{workspace_id}/notifications/read': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdNotificationsReadRequest; answer: ReadAnswerBody }
  'DELETE /workspaces/{workspace_id}/owners/{user_id}': { path: { workspace_id: string; user_id: string }; answer: undefined }
  'PUT /workspaces/{workspace_id}/owners/{user_id}': { path: { workspace_id: string; user_id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/people': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string }; answer: ListPersonItem }
  'GET /workspaces/{workspace_id}/people/{user_id}/avatar': { path: { workspace_id: string; user_id: string }; answer: string }
  'GET /workspaces/{workspace_id}/projects': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string; state?: 'active' | 'archived' | 'deleted' }; answer: ListProjectItem }
  'POST /workspaces/{workspace_id}/projects': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdProjectsRequest; answer: ProjectBody }
  'GET /workspaces/{workspace_id}/projects/private': { path: { workspace_id: string }; query?: { limit?: number; cursor?: string }; answer: ListPrivateItem }
  'DELETE /workspaces/{workspace_id}/projects/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/projects/{id}': { path: { workspace_id: string; id: string }; answer: ProjectBody }
  'PATCH /workspaces/{workspace_id}/projects/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdProjectsByIdRequest; answer: ProjectBody }
  'GET /workspaces/{workspace_id}/projects/{id}/bin': { path: { workspace_id: string; id: string }; query?: { limit?: number; cursor?: string }; answer: ListBinItem }
  'DELETE /workspaces/{workspace_id}/projects/{id}/fields/{field_id}': { path: { workspace_id: string; id: string; field_id: string }; answer: undefined }
  'PUT /workspaces/{workspace_id}/projects/{id}/fields/{field_id}': { path: { workspace_id: string; id: string; field_id: string }; body: PutApiV1WorkspacesByWorkspaceIdProjectsByIdFieldsByFieldIdRequest; answer: undefined }
  'POST /workspaces/{workspace_id}/projects/{id}/join': { path: { workspace_id: string; id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/projects/{id}/members': { path: { workspace_id: string; id: string }; query?: { limit?: number; cursor?: string }; answer: ListProjectPersonItem }
  'DELETE /workspaces/{workspace_id}/projects/{id}/members/{user_id}': { path: { workspace_id: string; id: string; user_id: string }; answer: undefined }
  'PUT /workspaces/{workspace_id}/projects/{id}/members/{user_id}': { path: { workspace_id: string; id: string; user_id: string }; body: ProjectRoleBody; answer: undefined }
  'POST /workspaces/{workspace_id}/projects/{id}/restore': { path: { workspace_id: string; id: string }; answer: undefined }
  'POST /workspaces/{workspace_id}/projects/{id}/statuses': { path: { workspace_id: string; id: string }; body: PostApiV1WorkspacesByWorkspaceIdProjectsByIdStatusesRequest; answer: StatusItem }
  'PUT /workspaces/{workspace_id}/projects/{id}/statuses/order': { path: { workspace_id: string; id: string }; body: PutApiV1WorkspacesByWorkspaceIdProjectsByIdStatusesOrderRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/roles': { path: { workspace_id: string }; answer: ListRoleItem }
  'POST /workspaces/{workspace_id}/roles': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdRolesRequest; answer: MadeRoleBody }
  'DELETE /workspaces/{workspace_id}/roles/{id}': { path: { workspace_id: string; id: string }; query?: { move_to?: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/roles/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdRolesByIdRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/search': { path: { workspace_id: string }; query?: { q?: string; project_id?: string; status_category?: 'backlog' | 'todo' | 'in_progress' | 'done' | 'cancelled'; assignee_id?: string }; answer: SearchAnswerBody }
  'DELETE /workspaces/{workspace_id}/statuses/{id}': { path: { workspace_id: string; id: string }; query?: { move_to?: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/statuses/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdStatusesByIdRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/stream': { path: { workspace_id: string }; answer: string }
  'GET /workspaces/{workspace_id}/task-keys/{key}': { path: { workspace_id: string; key: string }; answer: TaskBody }
  'GET /workspaces/{workspace_id}/task-types': { path: { workspace_id: string }; answer: TaskTypeListBody }
  'POST /workspaces/{workspace_id}/task-types': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTaskTypesRequest; answer: TaskTypeItem }
  'PATCH /workspaces/{workspace_id}/task-types/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdTaskTypesByIdRequest; answer: undefined }
  'POST /workspaces/{workspace_id}/tasks': { path: { workspace_id: string }; body: NewTaskBody; answer: TaskBody }
  'POST /workspaces/{workspace_id}/tasks/board': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksBoardRequest; answer: BoardAnswerBody }
  'POST /workspaces/{workspace_id}/tasks/bulk': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksBulkRequest; answer: TaskListBody }
  'POST /workspaces/{workspace_id}/tasks/query': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksQueryRequest; answer: TaskPageBody }
  'POST /workspaces/{workspace_id}/tasks/read': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksReadRequest; answer: TaskListBody }
  'POST /workspaces/{workspace_id}/tasks/transfer/preview': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksTransferPreviewRequest; answer: TransferPreviewBody }
  'DELETE /workspaces/{workspace_id}/tasks/{id}': { path: { workspace_id: string; id: string }; answer: DeletedTasksBody }
  'GET /workspaces/{workspace_id}/tasks/{id}': { path: { workspace_id: string; id: string }; answer: TaskBody }
  'PATCH /workspaces/{workspace_id}/tasks/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdTasksByIdRequest; answer: TaskBody }
  'GET /workspaces/{workspace_id}/tasks/{id}/comments': { path: { workspace_id: string; id: string }; query?: { limit?: number; cursor?: string }; answer: ListCommentItem }
  'POST /workspaces/{workspace_id}/tasks/{id}/comments': { path: { workspace_id: string; id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksByIdCommentsRequest; answer: CommentItem }
  'POST /workspaces/{workspace_id}/tasks/{id}/files': { path: { workspace_id: string; id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksByIdFilesRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/tasks/{id}/history': { path: { workspace_id: string; id: string }; query?: { limit?: number; cursor?: string }; answer: ListEvent }
  'POST /workspaces/{workspace_id}/tasks/{id}/links': { path: { workspace_id: string; id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksByIdLinksRequest; answer: TaskBody }
  'POST /workspaces/{workspace_id}/tasks/{id}/move': { path: { workspace_id: string; id: string }; body: PostApiV1WorkspacesByWorkspaceIdTasksByIdMoveRequest; answer: TaskBody }
  'POST /workspaces/{workspace_id}/tasks/{id}/purge': { path: { workspace_id: string; id: string }; answer: undefined }
  'POST /workspaces/{workspace_id}/tasks/{id}/restore': { path: { workspace_id: string; id: string }; answer: TaskBody }
  'POST /workspaces/{workspace_id}/tasks/{id}/transfer': { path: { workspace_id: string; id: string }; body: TransferTo; answer: TaskBody }
  'DELETE /workspaces/{workspace_id}/tasks/{id}/watchers/me': { path: { workspace_id: string; id: string }; answer: undefined }
  'PUT /workspaces/{workspace_id}/tasks/{id}/watchers/{user_id}': { path: { workspace_id: string; id: string; user_id: string }; answer: undefined }
  'GET /workspaces/{workspace_id}/views': { path: { workspace_id: string }; answer: ViewListBody }
  'POST /workspaces/{workspace_id}/views': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdViewsRequest; answer: MadeBody }
  'DELETE /workspaces/{workspace_id}/views/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/views/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdViewsByIdRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/webhooks': { path: { workspace_id: string }; query?: { project_id?: string }; answer: WebhooksAnswerBody }
  'POST /workspaces/{workspace_id}/webhooks': { path: { workspace_id: string }; body: PostApiV1WorkspacesByWorkspaceIdWebhooksRequest; answer: NewWebhookBody }
  'DELETE /workspaces/{workspace_id}/webhooks/{id}': { path: { workspace_id: string; id: string }; answer: undefined }
  'PATCH /workspaces/{workspace_id}/webhooks/{id}': { path: { workspace_id: string; id: string }; body: PatchApiV1WorkspacesByWorkspaceIdWebhooksByIdRequest; answer: undefined }
  'GET /workspaces/{workspace_id}/webhooks/{id}/deliveries': { path: { workspace_id: string; id: string }; answer: DeliveriesAnswerBody }
  'POST /workspaces/{workspace_id}/webhooks/{id}/deliveries/{delivery_id}/retry': { path: { workspace_id: string; id: string; delivery_id: string }; answer: undefined }
  'POST /workspaces/{workspace_id}/webhooks/{id}/secret': { path: { workspace_id: string; id: string }; answer: NewSecretBody }
  'POST /workspaces/{workspace_id}/webhooks/{id}/test': { path: { workspace_id: string; id: string }; answer: undefined }
}
