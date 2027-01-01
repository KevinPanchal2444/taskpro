# ASVS 5.0.0, level 1

How Taskpro meets the [Application Security Verification Standard 5.0.0](https://github.com/OWASP/ASVS/tree/v5.0.0_release) of OWASP at its first level. The subjects are our own short words; the full text of each requirement stands there. State: 1 January 2027, with everything up to the import and the accessibility of phase 3.

- **Met by** names the measure, its place in the code, and the tests that fail without it.
- **Not applicable because** means that the thing does not exist in the product. P and a number name the item of our plan with which it begins, and with which the row is judged again.
- **Open** is only what the owner has accepted.

A test stands here as `folder: name` or `file: title`. A Go test compares this page with the list of numbers, the files and the tests. This is our own work; nobody from outside has tested Taskpro yet.

## V1 Encoding

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V1.2.1 | Output fits HTML and headers | Met by React for the pages, escaping for the mails, and fixed header values | `web/src/routes/Invitation.tsx`, `server/internal/mail/mail.go`, `server/internal/http/requests.go` | `web/src/routes/invitation.browser.test.tsx: names that look like HTML are shown as text`, `server/internal/mail: TestNamesCannotAttack` |
| V1.2.2 | Addresses that are put together | Met by encoding each part, building links only from the server's own address, and following only pages of this server after signing in | `web/src/api/ask.ts`, `web/src/routes/target.ts`, `server/internal/mail/mail.go` | `web/src/routes/target.test.ts: after signing in, %j leads to %s`, `server/internal/mail: TestLinksComeFromTheInstallation` |
| V1.2.3 | JSON and script | Met by one JSON encoder for all answers. No script is ever put together | `server/internal/http/endpoint.go` | `server/internal/http: TestTextAsTyped` |
| V1.2.4 | SQL injection | Met by queries in files, whose values travel apart from the text. A check refuses SQL elsewhere | `server/internal/db/queries/accounts.sql`, `tools/dev/imports.go` | `server/internal/http: TestTextAsTyped`, `tools/dev: TestSQL` |
| V1.2.5 | Commands of the system | Met by starting only the programs of PostgreSQL for backups, without a shell. Nothing from a request gets there | `server/internal/backup/backup.go` | None of our own: gosec refuses every other start of a program with a changing name or argument (G204), in `tools/dev/check.go` |
| V1.3.1 | Cleaning HTML from editors | Met by storing Markdown and never HTML. The page reads it with HTML switched off and draws only the elements that it knows, with links only to websites and mail addresses | `web/src/editor/read.ts`, `web/src/editor/Reader.tsx`, `web/src/editor/extensions.ts` | `web/src/editor/text.test.tsx: read without harm: $name`, `web/src/editor/writer.browser.test.tsx: a link: set, changed, taken away, and never one that runs something` |
| V1.3.2 | Running text as code | Met by having none, and by a policy with which the browser refuses it | `server/internal/http/requests.go` | `server/internal/http: TestHeadersOnEveryAnswer` |
| V1.5.1 | XML | Met by reading XML only in the answers of the S3 storage that the operator names, with Go's reader, which loads nothing from outside and knows no entities of its own | `server/internal/storage/s3.go` | `server/internal/storage: TestBucket` |

## V2 Input and order of steps

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V2.1.1 | Written rules for input | Met by a page for operators | `docs/admin/en/security.md` | None: it is a written rule. The tests of V2.2.1 hold its numbers |
| V2.2.1 | Input is checked | Met by types and limits for each field, and rules for names, addresses, address parts and passwords | `server/internal/http/endpoint.go`, `server/internal/identity/password.go`, `server/internal/workspaces/workspaces.go` | `server/internal/http: TestChecks`, `server/internal/http: TestOwnProfile`, `server/internal/http: TestSettingsOfAWorkspace`, `server/internal/http: TestInviting`, `server/internal/identity: TestCheckPassword`, `server/internal/identity: TestChangeAddress` |
| V2.2.2 | Checked by the server | Met by the same rules: the tests ask the server without the page | `server/internal/http/endpoint.go` | `server/internal/http: TestChecks`, `server/internal/http: TestSetUp` |
| V2.3.1 | No step is skipped | Met by steps that look for the one before in the same transaction: set-up once, links once, an address only after its proof | `server/internal/identity/setup.go`, `server/internal/identity/links.go`, `server/internal/identity/invitations.go` | `server/internal/http: TestSetUp`, `server/internal/identity: TestLinks`, `server/internal/http: TestAccepting`, `server/internal/http: TestTwoAcceptAtOnce` |

## V3 Browser

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V3.2.1 | Answers opened on their own | Met by a policy that allows nothing by itself, and by forbidding the browser to guess the type | `server/internal/http/requests.go` | `server/internal/http: TestHeadersOnEveryAnswer` |
| V3.2.2 | Text is shown as text | Met by React. Nothing in the pages takes HTML, and texts in Markdown become elements one by one | `web/src/routes/Invitation.tsx`, `web/src/editor/Reader.tsx` | `web/src/routes/invitation.browser.test.tsx: names that look like HTML are shown as text`, `web/src/editor/text.test.tsx: read without harm: $name` |
| V3.3.1 | Cookies only encrypted | Met by `Secure` and the prefix `__Host-`, also on `localhost` | `server/internal/http/accounts.go` | `server/internal/http: TestSignInAndOut` |
| V3.4.1 | Browser stays with HTTPS | Met by a header for one year with every answer to a request that the server can read. An answer that a proxy gives by itself is up to the operator | `server/internal/http/requests.go` | `server/internal/http: TestHeadersOnEveryAnswer` |
| V3.4.2 | Reading by other websites | Met by never sending a header that allows it | `server/internal/http/requests.go` | `server/internal/http: TestNoOtherWebsiteMayRead` |
| V3.5.1 | Requests from other websites | Met by comparing where the browser says that a request comes from | `server/internal/http/requests.go` | `server/internal/http: TestChecks` |
| V3.5.2 | Requests without a question before | Met by the same comparison, which needs no such question, and by taking only JSON | `server/internal/http/admit.go` | `server/internal/http: TestChecks` |
| V3.5.3 | Reading changes nothing | Met by other methods for every change, and by transactions that cannot write for reading in a workspace | `server/internal/http/endpoint.go`, `server/internal/db/db.go` | `server/internal/http: TestEndpointsOfAWorkspace` |

## V4 API

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V4.1.1 | Type and characters of answers | Met by naming the type of every answer, with UTF-8 for text | `server/internal/http/webapp.go`, `server/internal/http/faults.go` | `server/internal/http: TestWebApp`, `server/internal/http: TestCodes` |
| V4.4.1 | WebSocket encrypted | Not applicable because there is none. The live changes of P2-09 use an ordinary answer that goes on | – | – |

## V5 Files

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V5.2.1 | Size of files | Met by a limit that the operator sets, looked at before and while a file is read, by three contents at once for each person, and by room that stays free on the disk | `server/internal/http/files.go`, `server/internal/http/transfers.go` | `server/internal/http: TestUploadsThatAreRefused`, `server/internal/http: TestTransfersWaitForAPlace` |
| V5.2.2 | Kind of files | Met by looking into the content instead of trusting its name or the browser. Four kinds of pictures are shown, everything else can only be downloaded | `server/internal/files/content.go` | `server/internal/files: TestTypeComesFromTheContent` |
| V5.3.1 | Uploads are not run | Met by keeping them outside the web app under names that the server makes, and by a policy with every answer that lets nothing run | `server/internal/http/files.go`, `server/internal/storage/storage.go` | `server/internal/http: TestPreparedUploads` |
| V5.3.2 | Paths from input | Met by looking for pages only among the files inside the program, for time zones only by names that lead nowhere else, and by never using the names in an imported archive as places on the disk | `server/internal/http/webapp.go`, `server/internal/identity/accounts.go`, `server/internal/imports/export.go` | `server/internal/identity: TestProfile`, `server/internal/http: TestPreparedArchives`. For pages none: the files inside a program have no way out |

## V6 Signing in

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V6.1.1 | Written limits on guessing | Met by a page for operators, which also says how nobody gets locked out | `docs/admin/en/security.md` | None: it is a written rule. The tests of V6.3.1 hold its numbers |
| V6.2.1 | Length of passwords | Met by 15 characters. The database allows no rule below 8 | `server/internal/identity/password.go`, `server/internal/db/queries/accounts.sql` | `server/internal/identity: TestCheckPassword`, `server/internal/identity: TestChangePassword` |
| V6.2.2 | Changing one's password | Met by a page of one's account | `server/internal/identity/accounts.go`, `web/src/features/account/Security.tsx` | `server/internal/http: TestChangePasswordNeedsThePresentOne` |
| V6.2.3 | Present password for a change | Met by asking for both | `server/internal/identity/accounts.go`, `web/src/features/account/Security.tsx` | `server/internal/http: TestChangePasswordNeedsThePresentOne` |
| V6.2.4 | Common passwords | Open, accepted by the owner on 24 December 2026. The requirement wants at least 3,000 that fit our rules. Our list has 1,751 with 8 or more characters, and only one of them has the 15 that we ask for. What softens it: that length, no names, sequences and repetitions, no common password with digits around it, and the limits against guessing | `server/internal/identity/common/common.go` | `server/internal/identity: TestCheckPassword`, `server/internal/identity/common: TestContains` |
| V6.2.5 | Any characters | Met by asking only for length | `server/internal/identity/password.go` | `server/internal/identity: TestCheckPassword` |
| V6.2.6 | Password is hidden while typing | Met by one field for all pages. It can be shown | `web/src/ui/fields.tsx` | `web/src/ui/keys.browser.test.tsx: a password can be shown, and the field allows pasting` |
| V6.2.7 | Pasting and password managers | Met by the same field, which names the kind of password for them | `web/src/ui/fields.tsx` | `web/src/ui/keys.browser.test.tsx: a password can be shown, and the field allows pasting` |
| V6.2.8 | Password as typed | Met by handing it on unchanged | `server/internal/identity/password.go` | `server/internal/http: TestPasswordAsTyped` |
| V6.3.1 | Limits on guessing | Met by counters for account, network and wrong ones in a row, counted before the password is looked at. Codes of the second step have their own on top | `server/internal/identity/limits.go`, `server/internal/identity/second_step.go` | `server/internal/identity: TestLimitForAccountAndNetwork`, `server/internal/identity: TestLimitForNetwork`, `server/internal/identity: TestLimitInARow`, `server/internal/identity: TestTimeToStopAPassword`, `server/internal/identity: TestLimitsAtTheSameMoment`, `server/internal/identity: TestForgotPassword`, `server/internal/identity: TestGuessingCodes`, `server/internal/http: TestInvitationsThatDoNotWork` |
| V6.3.2 | No accounts from the start | Met by a database without accounts. The first one is made with the address from the log | `server/internal/identity/setup.go` | `server/internal/http: TestSetUp` |
| V6.4.1 | First secrets are random and end | Met by signed links for one use, which never become a password. The one for the set-up ends with it, all others also by time | `server/internal/crypto/crypto.go`, `server/internal/identity/links.go` | `server/internal/identity: TestLinks`, `server/internal/http: TestSetUp`, `server/internal/http: TestInvitationsThatDoNotWork` |
| V6.4.2 | No hints and secret questions | Met by having none | `server/internal/db/migrations/0001_design.sql`, `api/openapi.json` | None: a test cannot look for something that nobody has built |

## V7 Sessions

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V7.2.1 | The server checks sessions | Met by looking for the token in the database with every request | `server/internal/http/admit.go`, `server/internal/identity/accounts.go` | `server/internal/identity: TestSession`, `server/internal/http: TestChecks` |
| V7.2.2 | Tokens are made for a session | Met by a new one for each session. A key for scripts is made the same way, belongs to one person, ends within a year and can be revoked | `server/internal/identity/accounts.go` | `server/internal/http: TestOwnSessions` |
| V7.2.3 | Random tokens | Met by 256 random bits from the system. The database stores only a hash | `server/internal/identity/apps.go` | `server/internal/http: TestSignInAndOut`, `server/internal/identity: TestSession` |
| V7.2.4 | New token for each sign-in | Met by a new token for each sign-in and each confirmation, with which the old one ends | `server/internal/identity/accounts.go` | `server/internal/http: TestSigningInEndsTheSessionBefore`, `server/internal/http: TestConfirmingReplacesTheToken` |
| V7.4.1 | An ended session is worth nothing | Met by ending it in the database, by signing out as by time | `server/internal/identity/accounts.go`, `server/internal/db/queries/accounts.sql` | `server/internal/identity: TestSession`, `server/internal/http: TestSignInAndOut` |
| V7.4.2 | Sessions of a closed account | Met by looking at the account with every request | `server/internal/db/queries/accounts.sql` | `server/internal/identity: TestSession`, `server/internal/http: TestSignInAndOut` |

## V8 Permissions

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V8.1.1 | Written rules | Met by a page that is made from the same file as the tests | `docs/admin/en/permissions.md`, `server/internal/access/permissions.json` | `server/internal/access: TestGuide` |
| V8.2.1 | Who may use a function | Met by one permission for each endpoint, without which it cannot be declared | `server/internal/http/endpoint.go`, `server/internal/http/server.go` | `server/internal/http: TestEveryEndpointHasItsEntry`, `server/internal/http: TestOnlyHandleRegistersEndpoints`, `server/internal/http: TestEveryEndpointAsEveryPerson`, `server/internal/http: TestChecks` |
| V8.2.2 | Who may see which data | Met by rules in the database, which hold for every query, and by the person in every query about accounts | `server/internal/db/schema.sql`, `server/internal/db/queries/accounts.sql` | `server/internal/db: TestRights`, `server/internal/http: TestEndpointsOfAWorkspace`, `server/internal/http: TestOwnSessions` |
| V8.3.1 | The server decides | Met by asking the database in the transaction of the change. The page only hides what would be refused | `server/internal/http/endpoint.go`, `server/internal/db/access.go` | `server/internal/http: TestEveryEndpointAsEveryPerson`, `server/internal/http: TestPermissionInTheSameTransaction` |

## V9 Tokens that carry their content

Mailed links, the address for the set-up, the cookie of a sign-in through a provider, and what such a provider says are of this kind. Sessions are not.

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V9.1.1 | Signature | Met by checking an HMAC before anything else happens with a link, and the signature of a provider before its words count | `server/internal/crypto/crypto.go`, `server/internal/identity/signon.go` | `server/internal/crypto: TestLinks`, `server/internal/identity: TestTamperedAnswers` |
| V9.1.2 | Allowed algorithms | Met by exactly one, HMAC with SHA-256. A link cannot name another. A provider may use only signatures with a public key | `server/internal/crypto/crypto.go`, `server/internal/identity/signon.go` | `server/internal/crypto: TestLinks`, `server/internal/identity: TestTamperedAnswers` |
| V9.1.3 | Keys from trusted places | Met by one key for each purpose, worked out from the secret key of the server. A link cannot name one. Those of a provider come only from the address that it describes itself, over HTTPS | `server/internal/crypto/crypto.go`, `server/internal/identity/signon.go` | `server/internal/crypto: TestLinks`, `server/internal/crypto: TestKeysStayTheSame`, `server/internal/identity: TestTamperedAnswers` |
| V9.2.1 | Time inside a token | Met by refusing what a provider has signed after its end. A link holds no time: its end stands in the database and is checked there | `server/internal/identity/signon.go`, `server/internal/identity/links.go` | `server/internal/identity: TestTamperedAnswers`, `server/internal/identity: TestLinks` |

## V10 Signing in of apps

The code for it exists, but no endpoint of the server leads to it.

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V10.4.1 | Way back to the app | Not applicable because no app can sign in. Begins with P5-01 (sign-in of the apps) | – | – |
| V10.4.2 | Codes work once | Not applicable because no app can sign in. Begins with P5-01 (sign-in of the apps) | – | – |
| V10.4.3 | Codes end soon | Not applicable because no app can sign in. Begins with P5-01 (sign-in of the apps) | – | – |
| V10.4.4 | Only the ways that are needed | Not applicable because no app can sign in. Begins with P5-01 (sign-in of the apps) | – | – |
| V10.4.5 | Repeated refresh tokens | Not applicable because no app can sign in. Begins with P5-01 (sign-in of the apps) | – | – |

## V11 Cryptography

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V11.3.1 | No weak modes and padding | Met by encrypting only with TLS, with age, and stored tokens with AES in GCM. None of them uses ECB or PKCS#1 v1.5 | `server/internal/crypto/backup.go`, `server/internal/crypto/seal.go` | `server/internal/crypto: TestBackupKey`, `server/internal/crypto: TestSeal`, `server/internal/app: TestVersionsOfTLS` |
| V11.3.2 | Approved ciphers | Met by age (ChaCha20-Poly1305) for backups, AES-256-GCM for stored tokens, and those that Go chooses for TLS | `server/internal/crypto/backup.go`, `server/internal/crypto/seal.go`, `server/internal/app/certificates.go` | `server/internal/crypto: TestBackupKey`, `server/internal/crypto: TestSeal`, `server/internal/app: TestVersionsOfTLS` |
| V11.4.1 | Approved hashes | Met by SHA-256 for signatures and keys and Argon2id for passwords. gosec refuses MD5 and SHA-1 | `server/internal/crypto/crypto.go`, `server/internal/identity/password.go` | `server/internal/crypto: TestKeysStayTheSame`, `server/internal/crypto: TestLinks`, `server/internal/identity: TestHash` |

## V12 Encrypted connections

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V12.1.1 | Versions of TLS | Met by 1.2 and 1.3, with 1.3 first. Behind a proxy it is up to the proxy; our examples leave its rules as they are | `server/internal/app/certificates.go`, `docs/admin/en/proxies/nginx.conf` | `server/internal/app: TestVersionsOfTLS` |
| V12.2.1 | Always encrypted | Met by sending everybody from HTTP to HTTPS, and by refusing an address with `http://` unless it is `localhost`. With `TASKPRO_TLS=off` the proxy does this, and the operator must let nobody go around it | `server/internal/http/encrypted.go`, `server/internal/app/settings.go`, `docs/admin/en/proxy.md` | `server/internal/http: TestDoor`, `server/internal/app: TestWrong`, `deploy: TestProxies` |
| V12.2.2 | Public certificates | Met by fetching one from Let's Encrypt, which is how it is installed. With `files` or a proxy the certificate is up to the operator | `server/internal/app/certificates.go` | `server/internal/app: TestFetchesACertificate` |

## V13 Configuration

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V13.4.1 | No history of the source | Met by an image that takes only the finished program | `deploy/Dockerfile`, `deploy/Dockerfile.dockerignore` | `deploy: TestImageHoldsOnlyTheProgram` |

## V14 Protecting data

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V14.2.1 | No secrets in addresses | Met by sending them in the body or the cookie. In links they stand after `#`, which no browser sends, and the page takes them out of the address at once | `server/internal/mail/mail.go`, `web/src/api/link.ts` | `server/internal/mail: TestLinksComeFromTheInstallation`, `web/e2e/people.test.ts: from the set-up to signing out elsewhere, with the keyboard alone and 320 px wide` |
| V14.3.1 | Nothing stays after signing out | Met by loading the page anew, and by deleting the texts that the person has begun, which are all that the browser stores of them. If a session only ends, these texts stay for 30 days | `web/src/features/account/Frame.tsx`, `web/src/main.tsx` | `web/e2e/people.test.ts: signing out leaves nothing behind, also without the server` |

## V15 Libraries and answers

| Number | Subject | Answer | Place | Test |
|---|---|---|---|---|
| V15.1.1 | Written times for repairs | Met by a page for operators | `docs/admin/en/security.md` | None: it is a written rule |
| V15.2.1 | No library is overdue | Met by asking the public lists of known holes about every library of Go, npm and Dart with each change and every night, and every night also about the packages of the system in Taskpro's image and in that of PostgreSQL | `tools/dev/holes.go`, `tools/dev/images.go`, `.github/workflows/check.yaml` | `tools/dev: TestDartPackages`, `tools/dev: TestSystemPackages`, `tools/dev: TestHolesThatAreClosed`. The answer itself changes from day to day, so no test can hold it. On 24 December 2026 there was no known hole |
| V15.3.1 | Only the fields that are needed | Met by naming every field of every answer. Whoever may not see addresses gets none | `server/internal/http/workspaces.go`, `api/openapi.json` | `server/internal/http: TestDescription`, `server/internal/http: TestLists` |
