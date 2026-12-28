# Authentication & roles

gosidian's web UI is multi-user. The **first account ever created**
becomes the **owner**; everyone else joins by invite or — when LDAP is
enabled — by logging in against your directory. This page covers the
role model, project visibility, two-factor (TOTP), and LDAP / Active
Directory login.

> At the first start, with no account at all, the server creates the
> owner `admin` with a random password, shown once in the log and kept in
> `<state-dir>/initial-admin-password` until you choose your own at the
> first sign-in. With `GOSIDIAN_AUTO_OWNER=false` it does not, and the
> owner comes from `gosidian user setup`: until then nobody can sign in.

## Roles

Three roles, in decreasing privilege: **owner → member → guest**. The
role is a **ceiling**: it says what an account may ever do. What it may
do on a *given project* comes from the project's visibility and from the
grants it holds (next section).

| Capability | owner | member | guest |
|---|:--:|:--:|:--:|
| Read notes of projects visible to the account | ✅ | ✅ | ✅ |
| Create / edit / delete notes (with a write grant) | ✅ | ✅ | — |
| Create projects (becoming their admin; capability can be withdrawn) | ✅ | ✅ | — |
| Change a project's settings, rename, delete (with an admin grant) | ✅ | ✅ | — |
| Make a project **public** | ✅ | — | — |
| Manage grants (Projects → Members; with an admin grant) | ✅ | ✅ | — |
| Mint own MCP tokens (Settings → My MCP tokens) | ✅ | ✅ | ✅ (read) |
| Connect MCP clients through OAuth | ✅ | ✅ | ✅ (read) |
| Manage users, invites, roles | ✅ | — | — |
| Edit server settings (`/settings`) | ✅ | — | — |

Enforcement is centralized and **fail-closed**: an unrecognized role is
treated as guest (public-read only). A *read* that the account may not
perform returns **404** (the resource's existence is hidden); a *write*
it may not perform returns **403**. The same predicate gates the REST
API, the live event stream and every MCP token (see
[MCP authentication](../mcp/authentication.md)).

## Project access: visibility and grants

Who can do what on a project is the combination of two things:

- **Visibility** says who may **read** it. Every project has one:
  - **private** — only accounts holding a grant (and the owner).
  - **internal** — every member account.
  - **public** — every signed-in account, guests included. This is *not*
    anonymous access: visitors still hit the login wall (unless the
    server runs in open mode).
- **Grants** give a specific account a level on the project, whatever
  its visibility:
  - **read** — may open it even when the visibility would not allow it;
  - **write** — may also create, edit and delete notes and attachments;
  - **admin** — may also change its settings (visibility, flags), rename
    and delete it.

A grant can go to an account or to a **team**: every account in the team
gets the team's level on the project. The effective level is the highest
of the visibility, the direct grant and the teams' grants, capped by the
role: a guest never exceeds read, the owner is admin everywhere.
**Writing always takes a grant** — visibility alone never lets anyone
edit.

Where to manage it in the web UI:

- **Projects** shows each project with its visibility (lock = private,
  globe = public), your own level, and how many accounts and teams hold
  a grant. Project admins change the visibility from the row (public is
  the owner's alone) and open **Access** to add, change or remove the
  grants of accounts and teams — the owner can too, everywhere. Anyone
  who can read the project sees who has access; only admins see the
  candidates and the controls.
- **Admin → Teams** (owner) creates teams, adds accounts to them and
  gives each team a level on the projects it should cover. Renaming a
  team follows through everywhere; deleting one drops its grants and
  leaves the accounts untouched; disabling an account removes it from
  every team.
- The sidebar draws the same lock/globe cue next to project roots, and
  shows the "new note" button only where you may write.
- **Admin → Users** shows each account's access at a glance (how many
  projects it can read and write) and a **View** button listing exactly
  which projects it sees, at which level and why. **Disable** signs the
  account out, revokes its MCP tokens and drops its grants and team
  memberships. It cannot be undone: its password and second factor
  never sign in again. Its username can be reused, though: creating an
  account with it renames the disabled one to
  `<name>~disabled-<date>`, kept for the audit trail. The new account
  starts from nothing and does not inherit the old personal project
  (the owner can grant it).
- **Settings → Project access** sets the **default visibility** for
  projects created from now on (and for folders that appear on disk
  without settings). Fresh installations default to private; upgraded
  ones to internal.

### New accounts: restricted, with a personal project

An account created from v2.32 on starts **restricted**: it ignores
visibility and sees only the projects it is granted, directly or through
a team — nothing, until the owner gives it something. Unless switched off
in **Settings → Project access**, a new User account also gets a
**personal project**, a private project named after the account where it
is admin, so it has a place to work (and to point an MCP client at) from
the first login. The owner lifts the restriction from **Admin → Users**
(the *restricted* / *open* flag) when the account should also see
internal and public projects, and can withdraw or grant the capability of
**creating projects** there (*creates* / *no create*), or provision the
personal project by hand (*+ personal*). Accounts that existed before the
upgrade are not restricted.

Roles are shown as **Admin** (owner), **User** (member) and
**Read-only** (guest) in the web UI; the API keeps the stored values.

### Your own MCP tokens

Every account mints its own MCP tokens from **Settings → My MCP tokens**
(the owner uses **Admin → Tokens**). A token never exceeds the account:
on every request the server narrows it to the projects the account may
read and write at that moment. **Inherit** records no project list and
follows the account's access as it changes, later grants included;
**custom** pins a subset of the projects visible when the token is made.
Read-only accounts mint read tokens only. OAuth logins (claude.ai, Claude
Code) are listed there too and can be revoked; a consent given without
picking projects is an inherit grant as well. API: `GET`/`POST
/api/v1/me/tokens`, `DELETE /api/v1/me/tokens/{id}`.

### Upgrading from 2.29 and earlier

Earlier releases had a `public` flag plus a global *member scope*
switch: by default every member saw and edited every project, and the
per-project memberships only applied after flipping the switch. On the
first start after the upgrade the store is converted once:

- `public` projects stay **public**; the others become **internal** when
  the switch was off (its default) or **private** when it was on;
- existing memberships become grants with the same level;
- when the switch was off, every member account receives a **write
  grant on every existing project**, so nobody loses access they had.
  Writing a project created *after* the upgrade takes a grant.

The API keeps `public` as an alias (`true` → public, `false` →
internal, a private project staying private) and adds `visibility`, `access` (the caller's level) and
`members_count` / `teams_count` to the project payloads;
`GET /api/v1/me/access` lists the caller's effective access (with the
reasons: `owner`, `public`, `internal`, `grant:<level>`,
`team:<name>:<level>`), and says with `trash` whether a delete goes to
the trash, and `GET /api/v1/admin/users/{id}/access` the
same for any account. `GET /api/v1/projects/{name}/access` shows who
holds a grant on a project; `PUT`/`DELETE` on `/members` and `/teams`
under it change the grants (owner or project admin); `/api/v1/admin/teams`
manages the teams themselves (owner).

## Invites

Owners create single-use, time-limited invite links from **Admin →
Users** (default TTL **24h**). The invitee opens the link
(`/login?invite=<token>`), which shows a sign-up form: a username and a
password typed twice. The account is created as a **member** (the owner
can change the role afterwards), and the sign-in form comes back with
the username filled in. Invites are consumed on signup and stored
alongside accounts in `auth.json`. A link expired or used already
answers `POST /api/v1/signup` with 400 `auth.invite_invalid`, and the
page asks for a new one.

## Passwords

- **Changing your own**: **Settings → Password**, with the current one
  (`POST /api/v1/me/password`). Your other web sessions are signed out,
  the current one stays; MCP tokens are separate credentials and keep
  working. An LDAP account's password is the directory's, changed there.
- **Set by the owner**: an account created from **Admin → Users** gets
  the password the owner typed, and **Reset password** next to an
  account sets a new temporary one, confirmed with the owner's own
  password (`POST /api/v1/admin/users/{id}/password`, audited as
  `password_reset`). Either way the account must choose its own before
  anything else: the web UI shows only the change, and the API answers
  every other route with 403 `auth.password_change_required`. A reset
  also signs the account's web sessions out. Accounts that sign up from
  an invite chose their password themselves and are not asked.
- **The owner, locked out**: `gosidian user setup --username <owner>`
  at the console sets the owner's password in place.

### Confirming sensitive actions

A stolen session token must not be enough to lock the account's owner
out or to keep a way in after a logout. These actions ask for the
current password in their body (an LDAP account's is checked with a
bind):

- changing the password, and resetting another account's;
- removing two-factor (`DELETE /api/v1/totp`);
- creating an MCP token, personal or from **Admin → Tokens**: a token
  outlives the session that mints it.

Regenerating the recovery codes asks for a current TOTP code instead. A
wrong password answers 403, never 401, and counts against the account's
limiter like a failed login.

## Two-factor authentication (TOTP)

TOTP (RFC 6238, any authenticator app) is governed by a **global mode**
plus an optional **per-user override**.

### Global mode — `webauth.totp_mode`

Set from `/settings` (owner) or `GOSIDIAN_TOTP_MODE`:

| Mode | Behaviour |
|---|---|
| `off` | **Master switch.** No 2FA at login, even for users who enrolled. The TOTP field is hidden on the login form. |
| `optional` | Users *may* enroll; once enrolled (or if their per-user policy is `enabled`) a code is required at login. |
| `required` | Every user must enroll. Users without a secret hit a **forced-enrollment** step right after their password before they can proceed. |

`off` is a deliberate escape hatch: flipping the global switch to `off`
disables enforcement immediately, so a misconfiguration can never lock
the team out.

### Per-user policy

In **Admin → Users**, each account has a TOTP policy:

- **inherit** (default) — follow the global mode.
- **enabled** — force 2FA for this user even when the global mode is
  `optional`.
- **disabled** — exempt this user (e.g. a shared service login), unless
  the global mode is `required`.

### Enrolling

A user enrolls from **Settings → Two-factor**: scan the QR code (or copy
the secret), then **confirm a current code** — the secret only activates
after a successful confirmation, so a mistyped setup can't lock the
account. Enrollment is self-service; owners don't handle secrets.

### Recovery codes

Confirming the enrollment also issues **8 single-use recovery codes**
(`xxxxx-xxxxx`), shown once. Each one signs the user in **once** in place
of a TOTP: type it in the same field of the login form. A session opened
with a recovery code shows a banner with the remaining count. The set
can be regenerated at any time from **Settings → Two-factor** by
entering a current TOTP code; every previous code stops working.

The server stores only an HMAC-SHA256 of each code, keyed with the
account's TOTP secret. The accounts file holds that secret already, so
a slower hash would protect nothing more, and a code is checked in
microseconds, as a TOTP is. Codes
issued by an older version keep their bcrypt hash, and its slower
check, until the set is regenerated. While unused ones remain,
**Settings → Two-factor** asks for a new set, `/api/v1/me` says
`"recovery_codes_older": true`, and `gosidian user list` shows
`yes, renew the recovery codes` in the TOTP column.

### A code is good once

The server accepts the code of the current 30-second step and of the
step before and after it, so a phone clock a little off still works. It
remembers the last step each account used and refuses a code of that
step or an earlier one: a code seen over a shoulder, or in a log, cannot
sign in a second time. The sign-in, the recovery codes' renewal and the
enrollment's confirmation share the steps, so two of them within 30
seconds need two codes: wait for the next one.

### Lost authenticator: resetting two-factor

When a user has neither the authenticator nor a recovery code left:

- **Owner, from the UI**: **Admin → Users → Reset** next to the TOTP
  marker clears that user's secret and recovery codes
  (`DELETE /api/v1/admin/users/{id}/totp`, audited as `totp_reset`).
  The per-user policy and the user's sessions are untouched — under a
  `required` policy the user simply enrolls again at the next login.
- **Any account, the owner included, from the CLI**:

  ```bash
  gosidian user totp-reset --vault ./vault --username alice
  # in Docker (the binary is /gosidian, not on PATH; the state dir comes from the env):
  docker exec gosidian /gosidian user totp-reset --vault /vault --username alice
  ```

  Safe with the server running: the accounts file is re-read at the
  next request. `gosidian user setup --totp` prints the owner's recovery
  codes right after the QR.

### Brute-force protection

Two limiters guard the login, sharing the `login_max_failures` /
`login_window` knobs: one per client IP on any failure, one per
**account** on wrong second factors only. The account limiter is fed
exclusively by "right password, wrong code" attempts, so a stranger
spraying wrong passwords cannot lock anyone out, while a distributed
guess at the 6-digit code is capped per account. A wrong TOTP on the
recovery-code regeneration counts too, and so does a wrong password
confirming a sensitive action (see [Confirming sensitive
actions](#confirming-sensitive-actions)).

Every refused sign-in answers "invalid credentials" and takes the time of
a bcrypt comparison, even for a name with no account, so neither the
answer nor its time tells which names exist. A disabled account is said
(in the audit) only after the right password. With LDAP on, every
sign-in also takes one round in the directory, whatever the name: two
connections, two binds and a search. A local account's sign-in pays a
decoy round, the search for its name and then the service account's bind
(an anonymous one without `bind_dn`), never a bind to the entry; a name
for the directory pays a decoy bcrypt comparison; a name the directory
does not have pays the service account's bind after the search. The
decoy's binds succeed, so the directory counts no failure for them. A
local account, a directory's account and a name nobody has then answer
in the same time: against an OpenLDAP on the same host, 47.2 to 47.9 ms,
50 to 51 with StartTLS or `ldaps://`, where a local account took 47 ms
and the others 1 to 2. A directory whose wrong password costs more than
a right bind (an expensive hash, Active Directory's forwarding of a bad
password) still shows it for its own accounts. A wrong second factor, TOTP or recovery code,
adds microseconds to a wrong password's time, so the time does not tell
that the password was right either (except for recovery codes issued by
an older version, until they are regenerated); the account limiter
above, which only the right password feeds, still closes the account
after its failures.

## LDAP / Active Directory login

With LDAP enabled, users authenticate against your directory and a local
**guest** account is **auto-provisioned on first login** — no manual user
creation, no password stored in gosidian.

### How it works

1. **Search-then-bind.** gosidian binds as the service account
   (`bind_dn` / `bind_password`, or anonymously if unset), searches
   `user_base_dn` for `user_filter` with the typed username, then
   **re-binds as the found DN** with the supplied password to verify it.
2. **Auto-provision.** On the first successful LDAP login, gosidian
   creates a local account with role **guest** and `auth_source: ldap`
   (no password hash). An owner can promote it to **member** from
   **Admin → Users**.
3. **Local accounts win.** A local username always **shadows** LDAP — an
   existing local account is verified against its bcrypt hash, never
   against the directory. This keeps the bootstrap owner working even if
   the directory is down: its sign-in pays the decoy round above, which
   gives up at once on a refused connection, and at 10 s on a directory
   that does not answer: one deadline holds for the whole round, set on
   the socket, so it covers the TLS handshakes of `ldaps://` and StartTLS
   too, and a directory's sign-in ends at the same one.
4. **One account per person.** An account stands for an entry of the
   directory, not for the name typed: see below. In another case, the name
   of a local account signs in to nothing: the directory creates no account
   beside it.

### The account and the directory's entry

At a sign-in gosidian writes on the account which entry of the directory it
stands for: the identifier the directory gives the entry for good
(`entryUUID`, Active Directory's `objectGUID`, or `nsUniqueId`), or its DN
when the service account can read none of the three. From then on:

- **a new name for the same entry** (someone renamed, or a filter that takes
  the e-mail address as well as the name) signs in to the same account, with
  its second factor, and not at all when that account is disabled. The
  account keeps the name it had in gosidian;
- **a name given again to someone else** does not open the account of the
  person who had it. The newcomer is refused with "invalid credentials", and
  the audit log says why: "the name belongs to the account of another
  entry of the directory". Once the owner disables the old account, the newcomer's
  next sign-in makes them one of their own, a guest with no grants, and the
  old one is kept as `<name>~disabled-<day>`. If the first person still uses
  that account under a new name, give the newcomer another name in the
  directory, or a local account;
- **an entry deleted and created anew** has another identifier, and to
  gosidian is another person, and so is everyone after the directory is made
  again from an export without the identifiers. `gosidian user ldap-reset
  --username <name>` (or `--all`) unties the account from its entry, and the
  next sign-in with its name ties it again. Until then whoever has that name
  in the directory gets the account, so check that it is the same person;
- **with the DN alone** a name given again is recognised only if the new
  entry has another DN, and an entry moved in the tree needs the
  `ldap-reset` above. Let the service account read `entryUUID`.

An account of v2.197.0 or earlier is found by its name, whatever the case and
the spaces, until its next sign-in ties it to its entry. Two enabled accounts
whose names differ by case alone, which older versions made, stay as they
are, each with its spelling, until the owner disables one of them: the log
names the two at every sign-in.

### Configuration

See [Configuration](../configuration.md) for the full env-var / TOML
table. A typical OpenLDAP setup:

```toml
[ldap]
enabled       = true
url           = "ldap://ldap.example.com:389"
bind_dn       = "cn=svc-gosidian,ou=services,dc=example,dc=com"
bind_password = "…"            # prefer GOSIDIAN_LDAP_BIND_PASSWORD
user_base_dn  = "ou=people,dc=example,dc=com"
user_filter   = "(uid=%s)"     # %s = escaped username
```

For **Active Directory**, only the attributes differ — the flow is
identical:

```toml
[ldap]
enabled       = true
url           = "ldaps://dc1.corp.example.com:636"   # AD usually requires TLS
bind_dn       = "CN=svc-gosidian,OU=Services,DC=corp,DC=example,DC=com"
bind_password = "…"
user_base_dn  = "OU=Users,DC=corp,DC=example,DC=com"
user_filter   = "(sAMAccountName=%s)"
```

### TLS

Two encrypted transports are supported:

- **LDAPS** — `url = "ldaps://host:636"`.
- **StartTLS** — `url = "ldap://host:389"` + `start_tls = true`.

Modern AD typically rejects unencrypted binds, so use one of these in
production. `insecure_skip_verify = true` accepts a self-signed
certificate and is **for development only** — in production trust the
directory's CA instead.
