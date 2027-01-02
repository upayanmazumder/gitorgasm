# Changelog

All notable changes to Gitorgasm are listed here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

A release is a `vX.Y.Z` tag on `main`. The release workflow publishes the matching section below as
the GitHub release notes, and it refuses a tag whose section is missing or malformed. Gitorgasm
sends those notes to every user as a release-note notification. Write each entry for the people
who use the app.

Rules that `node scripts/changelog.mjs check` enforces:

- Keep `## [Unreleased]` first. A release is `## [X.Y.Z] - YYYY-MM-DD`, newest first.
- Group entries under `### Added`, `### Changed`, `### Deprecated`, `### Removed`, `### Fixed` and
  `### Security`, in that order, each at most once and never empty.
- Write each entry as a `- ` bullet. Indent a continuation line by two spaces.
- End the file with one link reference per heading.

## [Unreleased]

### Added

- Install Gitorgasm as an app from the browser. Pages you opened before still work offline, with a
  note that shows when the data was saved.
- A pop-up offers to install Gitorgasm when your browser supports it. On iPhone and iPad it shows
  how to add Gitorgasm to the home screen. "Not now" hides it for two weeks.
- A notification inbox in the top bar, with Web Push alerts on the devices you turn on. Alerts
  about an organization name no organization; the details wait in your inbox.
- Notifications for sync failures, new scores, access changes, added or removed repositories, a
  Monday digest of last week's activity, product updates and release notes.
- Notification settings per category and per organization, at Settings > Notifications.
- Score filters suggest repositories and contributors as you type, and you can pick several of
  each. Contributors are found by login. Event kinds are buttons you switch on and off.
- A scoring rules editor with Balanced, Code first and Review first presets, points and daily
  limits per event kind, weekly limits and zero-point switches. Rules can still be imported and
  copied as JSON.
- The analytics breakdown shows a donut chart by default, with bar and table views. The chosen
  view is kept in the link.

### Changed

- Team scores follow each GitHub team by its ID, so a renamed team keeps its own scores. Team
  boards fill in again after the next directory sync.
- Explore contributor, repository and team scores on the new homepage. Adjust the review weight
  to see how a score changes, or paste a repository link to request a public organization report.

- New score notifications now come at most once a day per organization, and only when the boards
  changed. Unread notifications from the same organization and category are grouped into one
  smaller row.
- While new scores are prepared, the scores page keeps your filters and the last results for them,
  with an "Updating…" note, instead of switching back to the default board.
- The analytics breakdown table lists kinds with no activity last and dimmed.
- A contributor's analytics page loads faster in large organizations, because its totals and last
  activity read only that contributor's events.
- The default 30-day score boards read recent activity instead of the organization's full history.
- Score queries and exports with a period read only activity within a day of that period, instead of
  the organization's full history. Their scores stay the same. A query for all time still reads
  everything.
- Score board pages in rank order load faster in large organizations, because each page reads
  only its own rows instead of sorting the whole board.

### Fixed

- Background score updates and public organization reports stop without retrying if their scoring
  input or result exceeds the worker's size limit.
- A score query or export whose period holds more activity than one calculation can read or return
  now says so and asks for a shorter period. Before, it failed with an internal error.
- The API contract now lists the headers of redirects and of `304`, `429` and `503` responses. It
  also explains score period and rules requirements, a contributor search of only whitespace, and
  webhook delivery limits.
- While new scores are being prepared, the default score query shows the last complete scores,
  marked as not current, instead of saying that no scores are ready.
- The period shown with an organization's score board now matches the activity it counts. Before,
  it could show the dates of newer activity that was not scored yet.
- Score periods with a leap-second bound show the next whole second, matching the activity counted.
- Team ranks count only the teams you can see, on the score board, its pages and the CSV export.
  Teams with equal scores still share a rank.
- Score boards pick up repository and team changes made while activity is still being collected.
  Before, those changes could wait until more activity arrived.
- A repository sync no longer marks a repository as removed when GitHub's repository list changes
  or comes back incomplete during the sync. Gitorgasm first asks GitHub about each missing
  repository and reads the list again, and it retries the sync when it cannot yet confirm a removal.
  An incomplete list can still hide a repository that it leaves out, once 24 hours have passed since
  GitHub last listed it and a sync succeeds. The repository comes back when GitHub lists it again.
  After a few retries, a repository that GitHub keeps failing to answer for no longer holds back the
  removal of the others.
- A repository that moved to another organization no longer moves back when an older sync of the
  first organization still lists it. Gitorgasm asks GitHub who owns the repository before it moves
  it between organizations.
- Requests with a JSON body for notification settings, push subscriptions or announcements now
  reject stray closing brackets and braces.
- A repository, member or team change that GitHub reports while a sync is running is no longer
  missed. Gitorgasm syncs again after the running sync.
- An unreadable teams or members list from GitHub no longer removes teams from member views and
  scores. The people sync retries instead.
- Score boards show a renamed repository's new name even when the sync that saw the rename failed
  on a later page.
- Your organization access stays in place when GitHub returns an incomplete list of your
  installations. You see a "retry later" message instead of losing organizations.
- One GitHub item that cannot be read no longer stops score updates for the rest of your
  organization. It is retried later, and everything else keeps updating. Its activity stays in your
  scores until GitHub confirms that it was deleted.
- The daily collection of your organization's activity no longer waits for days behind a paused
  update, and a repository that GitHub keeps refusing for an hour no longer keeps it from
  finishing. The same holds for a repository whose activity list GitHub returns in pages that
  cannot be read to the end. The update continues afterwards, and that repository is tried again
  on the next day. A short GitHub error or a failed sign-in of the app does not skip a repository.
- Scores and analytics no longer stay "updating" for ever when a GitHub item keeps failing. An
  item that cannot be read marks the update as failed, and an item that waits for a retry shows
  that collecting hit a problem and when it tries again.
- An update of your organization's activity that failed for a moment and then succeeded no longer
  shows as failed. A failed full collection still shows until the next one completes.
- Many GitHub changes in a row now queue one score update run for your organization instead of
  one per change, so a busy organization no longer builds up a backlog of repeated runs.
- An organization's sync status shows a waiting activity collection as queued. Before, an old,
  abandoned collection could make it show failed or finished, with that collection's progress.
- Asking for a sync of an organization you lost access to a moment ago says the organization was
  not found. Before, it showed an internal error.
- An administration result for a team or an invitation that GitHub cannot find names the team or
  the invitation, not a user. A team change that GitHub rejects as invalid no longer says the name
  conflicts with another team.
- Adding a person to a team or removing them from it, when GitHub cannot find the team or the
  person, now says that GitHub could not find the team or the user. Before, it said the user could
  not be found.
- A score query with a date you chose, and the same query that uses the latest data, each keep
  showing their last result while new scores are prepared. Before, one of them could say scores
  were not ready.
- The public overview of an installed organization now matches its public scoreboard. Before, the
  overview could count activity that the scoreboard did not include yet.
- Scoring rules with points so large that totals cannot be calculated are refused when you save
  or activate them. Before, they could be activated and then stop every new score.
- Scores keep updating when a pull request gets an issue-style change, such as a new milestone or
  label. Before, that change could stop new activity from reaching your scores.
- A comment that still exists on GitHub no longer loses its points when the daily update misses it.
  Before, a comment deleted by someone else during the update could hide the next one. A comment
  that the daily update misses stops counting only after GitHub no longer shows it on its own and a
  later daily update misses it again, also when its issue was deleted. If it shows up again, it
  counts again.
- Gitorgasm now looks for deleted issues once a week, even when GitHub never reported the deletion.
  An issue stops counting after GitHub confirms that it is deleted. A repository with more than
  5,000 counted issues is checked in parts over several weeks.
- An issue that GitHub repeatedly answers as not found, as it does for an issue moved to a
  repository that Gitorgasm cannot read, now stops counting once a later weekly check does not list
  it either. Before, it kept counting forever. An issue that the weekly check lists keeps counting.
- An issue that Gitorgasm could not read because of invalid data from GitHub is read again when the
  weekly check does not list it, at most once for each check. Before, it was never read again.
- A full rebuild keeps an issue that it did not see in GitHub's list, which can happen when issues
  change while the list is read. The issue keeps counting and is checked again on its own.
- Changing a repository's default branch now recounts its commits from the new branch's full
  history. Before, older commits from the old branch kept counting and older commits of the new
  branch were missed.
- Commits of private forks count again when they came in through a pull request of the fork that
  was merged into its default branch. This covers forks whose parent repository Gitorgasm cannot
  read. Direct pushes there do not count, because GitHub does not show which of them came from the
  parent. A fork's commits are counted again once whenever Gitorgasm can start or stop reading
  its parent.
- A fork's commits no longer stop counting when GitHub cannot compare the fork with its parent.
  Gitorgasm keeps the commits it already counted and tries them again later, and still collects
  the fork's pull requests, issues and comments. A pull request merged in such a fork is now
  counted even while the comparison fails.
- An issue or comment created moments before an update started is no longer skipped when the
  server clock runs a little behind GitHub.
- Organizations with more than one page of repositories keep all of them when GitHub splits its
  page links in an unusual but valid way.
- An issue or comment whose update time is wrongly set far in the future is now counted within
  minutes. Before, it could wait until that date.
- A repository whose GitHub page links cannot be read now shows as failed and is retried by the
  next update, instead of being retried every minute without a visible error.
- An issue moved to another repository that GitHub shows, and its comments, no longer count for the
  old repository, also when the new repository is not shared with Gitorgasm. When GitHub does not show
  the new place, they keep counting.
- An issue moved to another repository of your organization no longer counts in both repositories.
  Its credit moves to the new repository.
- An issue turned into a pull request counts once, as the pull request.
- A moved issue whose new place GitHub does not show also keeps counting during a full rebuild, and it
  is checked again later.
- When a repository is renamed and a new repository takes its old name, an update that arrives before
  Gitorgasm sees the rename no longer replaces the renamed repository's issues or pull requests with
  the new repository's. They are read again once the rename is recorded. The daily update of such a
  repository also collects nothing by the old name and keeps the earlier counts until then.
- Scores no longer stay marked as updating because of an issue or comment that GitHub does not show
  right now, whose new place GitHub does not show, or whose deletion GitHub has not yet confirmed. It
  keeps counting and is checked again later.
- A score request must be one JSON object. An oversized score request now says it is too large
  instead of calling the filters invalid.
- After a public report fails, asking for it again within 5 minutes now returns a "try again later"
  answer instead of starting a new build.
- Rate-limit and token-expiry errors in organization administration now tell you when to retry.
- If GitHub's answer breaks off while Gitorgasm renews your sign-in, you are asked to sign in again
  instead of seeing repeated errors.
- An administration plan can be confirmed only once. A second confirmation of the same plan is
  refused instead of running the changes twice.
- Saving, deleting or activating a scoring preset while your organization's scores are being updated
  now asks you to try again in a few seconds instead of showing an internal error.
- Cancelling an administration change that already stopped now shows the same interrupted result
  as the change's page, instead of saying it is still running.
- Public reports spend their GitHub requests on the last 30 days. Before, a merged pull request in
  an old repository could use up the repository's share on old commits and leave out recent issues.
- A public report now tells repositories it read in full apart from repositories it stopped
  reading at its limit. Activity from partly read repositories still counts.
- Asking for a new public report no longer shows data older than 30 days again while the new
  report is built, or after it fails.
- Several visitors asking for the same public report at once now count as one build against the
  hourly report limit, and a report that has just finished is no longer queued again. Asking
  while an earlier build is still finishing asks you to retry shortly and does not count.
- When a new GitHub organization takes the name of one that was renamed, public pages and your
  organization pages show the same, most recently updated organization.
- Saving notification settings with a missing choice is refused instead of turning that
  notification off or clearing your organization settings.
- Saving notification settings from two tabs at once keeps one of the two, never a mix of both.
- The inbox list, its total and the unread count always agree, even while notifications arrive or
  are marked read.
- Sending the same announcement twice at once returns the same announcement for both requests.
- Turning on notifications on a browser that another account used no longer loses the
  registration when saving it fails.
- Turning on notifications with a browser key that cannot be used now fails with a clear error and
  keeps the device's working registration.
- A late answer from a push service no longer removes or counts against a device that has just
  turned notifications on again.
- Push alerts go only to the browser push service the device registered with. A push service
  that answers with a redirect counts as a failed delivery.
- A device that has just turned notifications on again is no longer removed by the daily cleanup,
  and a stopped or restarted server no longer counts against your devices.
- The weekly digest still arrives when the server was busy or restarted on Monday, counts only
  repositories where commits, merged pull requests or reviews happened, and leaves out repositories
  removed from Gitorgasm.
- Every new release gets its release note, also when several come out between two checks.

### Security

- Public data policies in the database now allow reading only, never writing.
- Signing in again now ends the previous session in that browser, the scoring process no longer
  receives the server's environment, and the page after sign-in is checked in its final form.
- Job errors, logs and traces now record fixed reasons and the host of a URL only.
- Installation removals, suspensions and app authorization revocations are now recorded and reported consistently.
- Gitorgasm now deletes the contents of processed GitHub events 3 days after they arrive, instead
  of keeping them for 14 days.
- Each server process now receives only the configuration values it reads.
- Updated semver, minimatch and Vite in the build and test tools to versions without known
  vulnerabilities.

[Unreleased]: https://github.com/upayanmazumder/gitorgasm/commits/main
