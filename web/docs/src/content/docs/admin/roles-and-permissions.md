---
title: Roles and permissions
description: The built-in roles, how permissions and scopes work, field-level access, record sharing and API token scopes.
sidebar:
  order: 4
---

Access in Aphel is a set of **permissions** granted to **roles**. Each member has one main role and any number of additional roles, and holds the permissions of all of them. Roles are managed under Settings, Roles and need the `settings.manage` permission.

## Permissions

A permission is a dotted key such as `people.read` or `settings.manage`. Modules add their own permissions to the catalog when they are enabled. The Roles screen (and `GET /api/v1/permissions`) lists the permissions of the enabled modules, each with its owning `module` and a `level`: `view`, `edit` or `manage`. A role keeps grants of a disabled module and they apply again when the module is enabled. The full list is in the [permissions catalog](/_aphel/docs/reference/permissions-catalog/).

There are two kinds:

- **Record permissions** act on records of a type (read, create, update, delete, export and so on). They are granted with a scope.
- **Administrative permissions** have no scope. The kernel defines these:

| Permission | Allows |
| --- | --- |
| `settings.manage` | Organization settings, roles, teams, modules, field and permission configuration, configuration packages |
| `users.manage` | Members, invitations, organization-wide security events, listing every member's API tokens |
| `audit.read` | Reading the audit log |
| `system.manage` | The System screen: health, job queue, failed jobs, migrations, recent failures |
| `records.share` | Sharing any record, not only the ones you own |

Modules add more, for example `privacy.manage` for data subject requests.

## Scopes

A record permission is granted with one of three scopes. The scope decides which records the permission reaches:

| Scope | Reaches |
| --- | --- |
| `own` | Records the user owns |
| `team` | Records owned by members of the user's teams and of their sub-teams |
| `organization` | Every record of that type |

Records a user can reach through [sharing](#record-sharing) are added on top.

The scope also limits who a user can make the owner of a record. With `own` scope on the create or update permission, a user can only own the records they create or reassign; with `team`, they can give records to members of their teams; with `organization`, to anyone. A write that hands a record to someone outside that reach is refused with `403 permission_denied`. Automations, plugins and the system are not bound by this.

## Built-in roles

Three system roles are created at installation. Their keys are `admin`, `manager` and `member`.

| Role | Key | Grants |
| --- | --- | --- |
| Administrator | `admin` | Every permission, at the organization scope. This role cannot be edited or deleted. |
| Manager | `manager` | Record permissions at the `team` scope |
| Member | `member` | Record permissions at the `own` scope, except export permissions |

For a record permission that no module declares grants for, `manager` and `member` receive it at the scope shown above. When a module declares grants for a permission, only the roles it lists receive it, and its declaration can make the grant organization-wide. Administrative permissions such as `settings.manage` are never granted to `manager` or `member` unless a module declares it. The `records.share` permission is granted to administrators only. Module grants are applied when the module is enabled.

The display names of the three roles are seeded when the organization is created and are `Administrador`, `Gerente` and `Colaborador` in the current version. The keys never change. You can rename a role.

You can edit the permissions of `manager` and `member`, but not their keys, and you cannot delete any system role. Aphel refuses to delete a role that is assigned to members, as main or additional role (`role_in_use`).

## Additional roles

A member's main role says what everybody in that position can do; additional roles add what one person needs on top, such as the role of a department. Assign them under Settings, Users, in the member's roles. The member holds every permission of the main role and of each additional role. When two roles give the same permission at different scopes, the broadest scope wins (`organization` over `team` over `own`). Additional roles only add access, they never take any away.

The administrator role can only be a main role. Approval steps assigned to a role reach every member who holds it, as main or additional role. Plugin entities give `member` read access only; plugins grant the rest through their role presets, which are meant to be used as additional roles.

## Custom roles

Create a role with a name and, optionally, start from the permissions of an existing role. The editor asks two things:

- **Which records the role sees**: only their own, their team's or the whole company's. Changing it moves the permissions that used the previous reach; permissions set to another reach on purpose (for example reading products across the company) stay as they are.
- **What it can do in each area**, one area per module: no access, view, view and edit, or view, edit and manage. Manage includes deleting and exporting. An area shows Custom when its permissions do not match one level.

Administrative permissions with a sentence of their own, such as managing users, are checkboxes. Advanced settings show the key (lowercase letters, digits and underscores, up to 64 characters, generated from the name when empty) and the full matrix of permissions and scopes. Keys must be unique, and keys starting with `platform_` are reserved. Administrative permissions take no scope. Changes to a role's permissions are recorded as security events.

### Related records and incomplete screens

A role that can read or edit a record also sees the **names** of the records its reference fields point to, and can pick them when it edits the field, without read access to those modules: someone who edits tickets can choose the ticket's service without access to the **Serviços** screen. Everything else about those records, and their screens, stays behind their own permission. The API behind it is `GET /api/v1/entities/{entity}/fields/{field}/options`.

Some screens also use data that is not a reference field, such as the payroll control, which lists companies. A permission declares that with `needs` (modules with `PermissionDefinition::with_needs`, plugins with `needs` in the manifest). When a role has the permission without what it needs, the role editor shows **Algumas telas deste papel ficariam incompletas** with a button that adds the missing permissions.

When a plugin upgrade brings a new permission declared with `follows`, every role that holds the followed permission receives the new one, so roles created by hand keep working with new screens.

## Field-level permissions

Beyond which records a role can reach, you can restrict individual fields. Under Settings, Fields, open the permission matrix of a record type. For every field and role you choose one of:

| Access | Effect |
| --- | --- |
| `editable` | The default. Read and write. |
| `read_only` | The field is returned but cannot be changed (`422 field_read_only`). |
| `hidden` | The field is removed from responses, including custom fields, embedded objects and webhook bodies. It cannot be filtered, sorted, searched, exported, imported or written (`422 field_not_accessible`), and it shows as `[hidden]` in history and audit diffs. |

The `admin` role is always `editable` and not configurable. Locked fields, such as a record's name or title, owner and timestamps, the pipeline, stage and status of a deal, and required custom fields with no default value, are always `editable`. The matrix is saved as a whole: any cell you leave out becomes `editable`. Use `If-Match` with the matrix `updated_at` when saving through the API. The matrix API is `GET` and `PUT /api/v1/field-permissions/{record_type}`.

## Record sharing

Sharing gives a user or a team access to a single record on top of their role.

- **Who can share:** the owner of the record, or any member with `records.share`, who can read the record.
- **Access levels:** `read` adds the record to every read, search, report and export of the grantee. `edit` also lets the grantee update, move and archive it, provided their role has the update permission for that type.
- A share never allows deleting the record or sharing it again.
- The limit is 100 shares per record. Sharing is audited and recorded in the security log.

The API is `GET` and `POST /api/v1/records/{record_type}/{record_id}/shares`, with `PATCH` and `DELETE` on a share.

## API token scopes

A personal API token acts as its owner, narrowed by the token's scopes, and it can never do more than its owner can at the time of each request.

- The scopes a user can grant are derived from their permissions. A read permission such as `people.read` becomes `people:read`. Any other action on a resource becomes `<resource>:write`. `GET /api/v1/api-tokens/scopes` lists them.
- A token is created with a name (1 to 100 characters), scopes and an optional expiry. The secret has the form `aphel_<prefix>_<secret>`, is shown once, and is sent as `Authorization: Bearer <secret>`.
- A user can have at most 50 active tokens.
- Tokens cannot manage sessions, two-factor authentication, passwords or other tokens: those endpoints answer `403 api_token_not_allowed`.
- Members revoke their own tokens. Users with `users.manage` can list and revoke every token.

See [Security](/_aphel/docs/admin/security/) for token rate limits and [Authentication](/_aphel/docs/reference/authentication/) for how to call the API.
