# Manage organization people

Organization owners can open **People** from any organization page. Changes require
the GitHub App installation's approved Organization Members **write** permission.
Owners with read access can still inspect the synced member directory, invitations,
and audit history; mutation controls are unavailable.

## Choose an action

- Invite people to the organization as Members.
- Add people to an existing team as Members.
- Change existing organization members' Member/Owner roles.
- Remove people from the organization.
- Remove people from a selected team.
- Cancel invitations by invitation ID, including invitations with an unresolved invitee.
- Create a team with a name, optional description, and Closed or Secret privacy.
- Update a team's name, description, or privacy; omitted fields remain unchanged.
- Delete a team and its memberships.

For login-based actions, select current members or public search results, paste
usernames, or import CSV/JSON files up to 64 KiB. Each request accepts up to 50
unique usernames. Team management selects one team; invitation cancellation uses
the actual invitation IDs rather than an invented username.

## Review, plan, then confirm

1. Review the exact organization, action, targets, and requested fields.
   Removals, cancellations, deletions, and Owner-role changes require acknowledgment.
2. Choose **Create server plan**. Planning makes no GitHub changes. Inspect every
   predicted outcome; predictions are not execution results.
3. Explicitly confirm the plan before its displayed expiry. Execution creates a
   separate receipt and rechecks current membership, permissions, and ownership.
   An expired plan offers **Create a new plan**, requiring fresh review and confirmation.

Adding an existing team member does not overwrite a maintainer's role. Role
changes reject known nonmembers; self-demotion and self-removal are blocked.
A role change can invite someone back by mistake. Gitorgasm checks that each
person is an active member, then asks GitHub to change the role. If the person
leaves the organization between those two steps, GitHub sends them an invitation
instead. GitHub has no way to make the change only for current members, so this
cannot be prevented. The review screen warns about it.

When it happens, that person shows **Not confirmed**: check their membership on
GitHub and cancel the invitation if it was not wanted. The request stops, and
the people after them show **Not tried**. Use **Review again** to retry only them.

## Follow and recover results

The receipt shows each target's result, including returned team IDs/slugs. Its URL
and recent-request history recover the current durable receipt after a reload.
Updates use EventSource when available, with three-second visible-page polling
when streaming fails or does not deliver valid frames.

Closing the tab or losing a stream does not cancel queued work. Use the explicit
cancellation control to stop unattempted targets; already applied GitHub changes
are not rolled back. Sign-out, expired access, or lost ownership stops remaining
changes when execution rechecks authorization.

An uncertain submission offers an explicit same-key retry to recover its receipt,
not a fresh request. An unknown write outcome is never automatically replayed.
Check GitHub before deliberately submitting another change.

The Owner-only audit panel has separate cursor-paged organization history.
The synced directory can lag live GitHub state; unresolved invitations stay
unresolved rather than exposing invitee email or inventing an identity.

See the [administration implementation and security model](architecture/organization-administration.md)
for the API, permission requirements, and failure behavior.
