# web

Gitorgasm shows organization activity and scores. The website connects to the app server.

## Theme

One theme, named **Sunbeam**, applies to every route: `/`, `/organizations`, all organization sections and contributor profiles, and the unmatched 404 page.
`design-system.md` owns colors, type, spacing, controls, motion, and copy. Read it before you change any screen.
Claude Opus 5.5 wrote the design direction. Claude Sonnet 5.5 wrote the frontend code.

`src/app/globals.css` contains imports only. The theme modules live in `src/styles`:

- `tokens.css` holds raw color tokens on `:root` and `.dark`, `color-scheme`, radii, the panel shadow, and the mascot colors.
- `theme.css` maps the tokens to Tailwind names with `@theme inline`. It defines no values.
- `typography.css` holds the typeface stacks and the base heading, body, and code roles.
- `motion.css` holds the motion tokens, the reduced-motion override, and the `transition-control` utility.
- `base.css` holds page colors, the shared focus ring, and native control rules.
- `fonts.ts` loads Bricolage Grotesque and Instrument Sans with `next/font/google`. `RootLayout` applies `fontVariables` to `<html>`.

`next-themes` sets `.dark` on `<html>`. `ThemeProvider` uses `disableTransitionOnChange`, so a theme change does not animate control colors. No route or component defines theme tokens.
Components use mapped Tailwind utilities such as `bg-card` and `text-muted-foreground`. CSS modules use the raw tokens.
Marigold appears only as a fill: primary buttons, the brand tile, the mascot, and the beam.
`src/app/not-found.tsx` renders `NotFoundView`. It replaces the Next.js default 404 page, which injects unlayered body styles that override the theme.

Shared building blocks:

- `src/components/ui` holds `Button`, `LinkButton`, `Field`, `Input`, `Textarea`, `NativeSelect`, `CheckboxField`, `RadioField`, `StatusMessage`, `panelVariants`, and `Toaster`.
  Every control is at least 44 pixels high. App code does not style raw `button`, `input`, `select`, or `textarea` elements.
  Use `LinkButton` for links that look like buttons. Pass `native` for `/api/v1/auth/*`, which needs a full page navigation.
- `src/components/layout` holds `PageShell` and `PageHeader` for application pages.
- `src/components/brand` holds `BrandMark` and `BrandLink`.

## Home page

The home page keeps the approved Sunbeam composition.

A marigold cat waves from the top of an illustrative scoreboard, in a soft beam of light.
Below the hero, a commit-line timeline explains three steps, and a filter picture explains scoping.
The page introduces organization connection, contributor and repository scores, activity filters, date periods, saved views, and daily refreshes.
Scores describe GitHub activity, not developer productivity.
Visible labels identify illustrative figures and settings.
App actions lead to `/organizations`. Navigation uses page anchors and the project repository.

Application screens share the theme but never show the cat or the beam.

Components live in `src/components/home`, with the public export in `index.ts`.
The `hero`, `mascot`, `scoreboard`, `features`, `scope`, `effects`, and `footer` folders separate the composition.
The navigation, hero, scope, and footer use `LinkButton` from `src/components/ui`. The navigation and footer use `BrandLink` from `src/components/brand`.
Home CSS modules read the raw tokens from `src/styles/tokens.css`. They define no tokens.

### Brand mark and icon

The mark is an original seated cat with a tail that rises as a git line and ends in a commit ring.
It is not an Octocat, not a trace of any GitHub artwork, and does not imply a GitHub affiliation.
The cat is never placed in a circle, and it has no tentacles.

- `src/components/brand` holds the shared geometry (`mark-paths.ts`), the `BrandMark` component, and `BrandLink`.
  `BrandMark` draws a marigold tile with an ink cat on a 32 by 32 grid.
  `BrandLink` shows the mark and the wordmark as a link to `/`. The mark is hidden from assistive technology next to the wordmark. Pass `title` to `BrandMark` when it stands alone.
- `src/app/icon.svg` is the favicon for browsers that support SVG. It repeats the same geometry with literal colors, because the file is standalone.
- `src/app/favicon.ico` is the fallback icon. It holds 16, 32, and 48 pixel frames that were rendered from `icon.svg` with `rsvg-convert` and packed with ImageMagick. Render it again when `icon.svg` changes.
- `src/app/apple-icon.tsx` renders the 180 pixel touch icon from the same geometry.
- The cat and tail span x 5 to 29.7, so every tile draws them inside a `translate(-1.4 0)` group (`MARK_GLYPH_TRANSFORM`). The tile rectangle does not move.

### Mascot animation

`src/components/home/mascot` draws the hero cat. The art is server HTML, so it shows in the rest pose before scripts run.
The SVG has parts named `tail`, `body`, `leg-static`, `head`, `eyes-open`, `eyes-happy`, and `arm-wave`.
The wave moves only `transform` and `opacity`. The SVG box never changes size.

- One wave takes 1600 ms. The arm lifts to 150 degrees with a small overshoot, swings between 132 and 165 degrees, then returns.
  The head tilts by -4 degrees, and the eyes become happy arcs for the middle of the wave.
- The wave runs once when 60 percent of the cat is visible. It does not loop and nothing else on the mascot moves.
- The cat is a button named "Make the Gitorgasm cat wave". Click, tap, Enter, and Space restart the wave. A press during a wave restarts it.
- With `prefers-reduced-motion: reduce`, the cat shows a static greeting pose with the arm raised and happy eyes.
  It is then an image named "The Gitorgasm cat waving hello", with no button and no animation.
  The CSS applies this pose before hydration, and the component swaps the button for the image after it.

### Effects and motion budget

Content and illustrations render in server HTML before effects load.
At most two things animate in a view: the mascot wave (once) and the LightRays beam.
Fine-pointer screens without a reduced-motion preference load React Bits effects only at widths of 768 pixels or more.
LightRays provides the sunbeam behind the hero. SpotlightCard lights only the scoreboard panel.
The scoreboard keeps its full content in the loading fallback, so nothing flashes blank.
Touch, mobile, and reduced-motion views keep static surfaces and a CSS light effect.
DotGrid and Dither are removed.

### React Bits provenance

Vendored source lives in `src/components/react-bits`, with exports through its barrel.
LightRays and SpotlightCard are official React Bits components from the TypeScript and Tailwind registry.
These sources need no external dependencies.

| Component     | Official source                                                              | Documentation                                                     |
| ------------- | ---------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| LightRays     | [LightRays-TS-TW.json](https://reactbits.dev/r/LightRays-TS-TW.json)         | [Light Rays](https://reactbits.dev/backgrounds/light-rays)        |
| SpotlightCard | [SpotlightCard-TS-TW.json](https://reactbits.dev/r/SpotlightCard-TS-TW.json) | [Spotlight Card](https://reactbits.dev/components/spotlight-card) |

No local vendor patches apply.
The upstream [MIT + Commons Clause license](https://github.com/DavidHDev/react-bits/blob/main/LICENSE.md) belongs to David Haz.
Its notice stays in `src/components/react-bits/LICENSE.txt`.
Retain source attribution and license notices when you update these components.
Mark necessary vendor changes with a one-line `Local patch` annotation.

### Review checklist

Check the skip link, section navigation, organization actions, keyboard focus, and project link.
Review widths of 390, 768, 1024, and 1440 pixels in both themes.
Check the wave with a keyboard, with touch, and with reduced motion on.
The scoreboard must remain readable while effects load or remain unavailable.

## Requirements

- Node.js 20 or later
- pnpm 11 (the pinned version is in `package.json`)

## Commands

Run these commands in `web`.

| Command          | Action                         |
| ---------------- | ------------------------------ |
| `pnpm install`   | Install dependencies           |
| `pnpm dev`       | Start the development server   |
| `pnpm build`     | Make a production build        |
| `pnpm start`     | Serve the production build     |
| `pnpm lint`      | Run ESLint                     |
| `pnpm typecheck` | Run `tsc --noEmit`             |
| `pnpm test`      | Run the Vitest unit tests once |
| `pnpm format`    | Format the files with Prettier |

## Environment variables

Create `web/.env.local` with `API_ORIGIN=http://localhost:8080` for local development. Start the API from the repository root with `make up`, then run `pnpm dev` in `web`. The frontend rewrites `/api/v1/*` and `/api/v2/*` to the matching backend version; `/api/v1/me` reaches `/v1/me` (401 until signed in), while operation requests use v2. The API's `APP_ORIGIN` must match the frontend origin for state-changing requests; local HTTP cookies require `COOKIE_SECURE=false`.

| Variable              | Required | Description                                                                                  |
| --------------------- | -------- | -------------------------------------------------------------------------------------------- |
| `API_ORIGIN`          | Yes      | API origin only (no path or trailing slash), for example `https://api-gitorgasm.upayan.dev`. |
| `SKIP_ENV_VALIDATION` | No       | Set to `true` to skip validation in CI or test builds.                                       |

Only `/api/v1/*` and `/api/v2/*` are proxied. Session cookies remain first-party and CORS is unnecessary. GitHub's OAuth callback remains `/api/v1/auth/callback` on the frontend origin. The schema is in `src/env.ts`, proxy/security headers in `next.config.ts`, formatter configuration in `web/.prettierrc`.

## Sign-in and organization access

Open `/organizations` to sign in with GitHub. The page checks `/api/v1/me` before loading accessible organizations, shows the signed-in identity, and links each organization to its activity scores. A failed session check is distinct from being signed out. The page shows an error and a **Try again** button.

- **Install GitHub App** opens `/api/v1/auth/install`. Choose an organization on GitHub; an organization owner may need to approve the installation.
- **Refresh GitHub access** opens `/api/v1/auth/login` to refresh installation grants through OAuth. Use it after an installation is approved or your GitHub access changes.
- **Check organizations** reloads the accessible organization list without starting OAuth. A new installation may still be waiting for its first sync.
- **Sign out** posts to `/api/v1/auth/logout`. On success, the website cancels in-flight queries and removes cached organization, score, and mutation data. A failed sign-out keeps the current screen available and shows an error.

Configure the GitHub App's **Setup URL** as `/api/v1/auth/login` on the frontend origin and its OAuth callback as `/api/v1/auth/callback`. Disable **Request user authorization (OAuth) during installation**: the setup return must begin the server's state- and PKCE-protected OAuth flow. OAuth returns to `/organizations`; installation query parameters are never treated as proof of access by the UI.

Session and organization data use TanStack Query. Returning to the browser tab rechecks both, and organization caches are keyed by signed-in user. Organization access is always enforced by the API, not the presence of a navigation link.

## Organization sections

Every organization screen has a sidebar with **Overview**, **Scores**, **Analytics**, **Repositories**, **People**, and **Access**. Contributor profiles keep Analytics selected. Read access comes from the signed-in user's organization grant; the API enforces it on every request.

| Route under `/organizations/[login]` | Scope                                                                                |
| ------------------------------------ | ------------------------------------------------------------------------------------ |
| `/`                                  | Overview: stat cards, activity chart, top contributors, and sync status              |
| `/scores`                            | Contributor, repository, and team score tables, query controls, presets, and exports |
| `/people`                            | Owner administration, member/invitation directory, receipts, and audit history       |
| `/repositories`                      | Searchable repository directory, repository links, sync controls, and progress       |
| `/analytics`                         | Recorded activity counts, directory totals, and top contributors                     |
| `/access`                            | Live installation permissions, subscriptions, capabilities, and access actions       |
| `/contributors/[userID]`             | Stable GitHub user-ID profile, totals, repository pages, and daily activity          |

### Scores and query transfers

Select Contributors, Repositories, or Teams in **Score table**. Typed rows include points, lines added/deleted, and expandable contribution counts and point breakdowns; teams also show member counts. Contributor names link to profiles by stable GitHub user ID. Previous results stay visible during calculation or pending refresh, with stale/failure status instead of invented zero scores.

During collection, completed repositories publish activity before the full organization is ready. Scores refresh at five-minute intervals when there is new activity. They show a **Provisional** label until the final score replaces them. Custom scores and CSV exports require final inputs.

Saved presets can be inspected and applied to the form by granted readers. Choose **Show scores** to calculate the applied view. Only a verified current owner sees save, activate, and remove controls. The protected `Default` preset cannot be overwritten or removed, and the active preset cannot be removed. Active presets supply global scoring rules only; their saved dates and filters remain view options.

**Import scoring options (JSON)** and **Export scoring options** transfer one complete `ScoreQuery`: period, filters, and optional custom rules, including options not directly exposed by the basic form. UTF-8 JSON is limited to 16 KiB. Import validates and loads the editor without saving or activating a preset; invalid files leave the existing options unchanged. Export contains no scores or credentials.

**Export CSV** posts the current form query to the authenticated same-origin score export endpoint for the selected table. The server calculates the CSV; the browser downloads its returned Blob and displays API errors. CSV is not generated from the visible table or necessarily from the last displayed query.

### Repositories, sync, access, and analytics

The repository directory uses case-insensitive literal name search (including literal `%` and `_`), cursor-based **Next page**/**First page**, and search/pagination reset. Changing the search resets its cursor. Empty search results, an empty directory, pending metadata sync, and no completed ingestion have distinct messages.

**Sync now** queues metadata sync. The status panel separates metadata, the People directory, contribution collection, and score calculation. A metadata success does not mean scores are ready.

Scores and Analytics show processing states alongside the last published results. During a repository pass, the status shows how many repositories the collector handled. This count does not estimate completion time. A scheduled retry time is the earliest the queue can try again.

Each active repository shows its collection phase, staged event count, and last checkpoint time. Staged events may not be published. The count does not estimate completion time.

The site refreshes pending status every three seconds while the page is visible. Terminal failures remain visible without continuous polling. The repository directory refreshes when the metadata success timestamp changes.

Access checks live GitHub installation permissions and webhook subscriptions, showing required/granted values, what the app can do, suspension, repository selection, and when it was checked. Installation People write permission is separate from the user's current owner role. Failed live checks show errors rather than presenting cached access as a successful check. Existing install and refresh-access actions remain available.

Analytics shows real recorded event counts, directory totals, and top contributors. Profiles show event/line totals and cursor-paged repositories. Their heatmap uses 365 server-provided UTC day buckets, including zero days. Each day has a date/count label; the **Pick a day** slider provides keyboard selection with a visible exact count. Heatmap and table overflow stay inside their own scroll regions. Loading, empty, pending/stale, denied, and retry states remain distinct.

### Service failures

The website does not diagnose the cause of a failed request. It shows "The service may be temporarily unavailable" on the session check, the organization list, and the daily scores in these cases:

- The browser gets no response, or the request times out.
- The response is 500, 502, 503, or 504 without the API error body.

API errors with an error body keep their own messages. Examples are `scores_busy`, `scores_pending`, and 401 (sign in again).

Retry rules:

- The session, organization, and daily score queries have `retry: false`. A failed initial request is not repeated.
- The existing refetch on window focus stays. Returning to the tab rechecks the session and the organizations.
- Preset queries keep the global `retry: 1`. Mutations keep `retry: 0`.
- Every new retry control is manual: **Try again** on the session check and on daily scores, and **Check organizations** on the organization list. Each control is disabled while its request runs.
- When the first load fails, the screen shows its loading state while a retry runs. The error returns if the retry fails.

If the API is not running, the Next.js proxy answers `/api/v1/*` and `/api/v2/*` with a plain-text 500. The `pnpm dev` terminal also logs `Failed to proxy … ECONNREFUSED`, and the browser network panel shows the failed request.
These are developer diagnostics. The website does not hide them. Start the API from the repository root with `make up`, then select **Try again**.

## People workspace

`/organizations/[login]/people` lets current organization owners plan and confirm nine kinds of GitHub administration changes. The page checks live administration capability on visit and window focus; the API rechecks access before changes.

Gitorgasm never calls GitHub from the browser. The API runs each change as a background request with the owner's GitHub user token.

### Actions

- **Invite to the organization.** Invite up to 50 people as members. Search public GitHub users, or paste or import usernames. Current members cannot be invited.
- **Add to a team.** Add up to 50 people as team members. Pick current members, search, or paste/import usernames. GitHub invites people who are not organization members. Team maintainers keep their role.
- **Change organization role.** Set current members to Member or Organization owner. Role changes require an explicit acknowledgment. You cannot change your own role.
- **Remove from the organization.** Remove selected current members; self-removal is blocked.
- **Remove from a team.** Remove selected memberships from the chosen team.
- **Cancel an invitation.** Select a pending invitation by stable invitation ID; no invitee username is required.
- **Create a team.** Supply a name and closed/secret privacy, with an optional description.
- **Update a team.** Select a team and explicitly choose which name, description, or privacy fields change. A checked empty description clears it; unchecked fields stay unchanged.
- **Delete a team.** Select the team to delete. Removals, invitation cancellation, and team deletion require an explicit destructive-action acknowledgment.

### Selecting people

- The current-member directory loads one page at a time. Use **Show more members** for the next page. The role filter shows all members, members, or owners.
- GitHub search runs only when you submit the form. GitHub search needs no sign-in and has a low quota. Results can be incomplete, and the page says so.
- Paste usernames separated by spaces, commas, semicolons, or new lines. A leading `@` is allowed.
- Import a CSV or JSON file of at most 64 KiB in UTF-8. CSV needs a `login`, `username`, `github_username`, or `github` header, or one username per row. CSV supports quoted fields and a byte order mark. JSON needs an array of usernames, or of objects with one of those fields. Spreadsheet files (`.xlsx`, `.xls`) are not read. Export CSV from the spreadsheet.
- Usernames compare without regard to case. The first spelling stays. A request holds at most 50 people. An import that would go over the limit adds no one.
- Every invalid entry is listed with its row or item number. Valid entries still join the list.

### Review and receipts

Review first freezes the exact organization, action, people or resource targets, team, role, and selected fields. Editing discards that review and its acknowledgments. **Create server plan** submits read-only prechecks, not GitHub mutations. The ready plan shows per-target predictions and an expiry. **Confirm execution** creates a separate execution receipt and rechecks current access; required acknowledgments appear again. An expired plan offers **Create a new plan** with a new idempotency key, never automatic execution.

Plan creation and confirmation use idempotency keys. If a response is uncertain, the UI preserves the same attempt/key for explicit resend and offers recent-request recovery; it does not automatically retry a write. Cancellation stops remaining work where possible, not changes already applied or an in-flight write.

The selected receipt ID is stored in `?receipt=` so a reload recovers the current receipt. An initial GET and validated same-origin v2 EventSource snapshots update the receipt; reconnect receives its current state, not a replay of mutations. If streaming is unavailable, fails, or is incompatible with the proxy, active receipts fall back to three-second polling in a visible tab. Ready/finished receipts stop live updates. **Recent requests** recovers the actor's latest receipts.

Results distinguish predictions, in-progress items, unknown outcomes, failures, not-attempted items, and successful/unchanged outcomes. Unknown means GitHub may have applied the change; check GitHub before another attempt. **Review again** starts a new draft only for eligible not-attempted work. **Audit history** is owner-only, newest first, with cursor-paged older events and explicit refresh.

### Access states

The page explains each blocked state: signed out, expired GitHub authorization (sign in again), no access to the organization, not an owner, missing Members permission for the GitHub App, a suspended installation, and an account that is not an organization. A failure of the API or of GitHub shows a retry button, never a signed-out page.

Mutation-permission denial does not prove ownership. Read-only owner features and preset management verify current ownership independently through the owner-gated member read (`limit=1`), on mount and window focus. A verified owner without People write capability can still see the read-only member/invitation directory and audit history; a nonowner gets no mutation controls or owner directory/audit. Directory rows show synced roles and IDs and may lag GitHub. Nullable invitation identities remain **Unresolved invitee**, never invented usernames.

Operation creation, receipts/history, confirm/cancel, and events use `/api/v2/organizations/[login]/administration/operations`; capability, directory, and audit reads remain v1. There are no legacy v1 operation routes or compatibility shims.

## Hydration and browser extensions

Some browser extensions add attributes to `<body>` before React hydrates the page. An example is `cz-shortcut-listen`.
`<body>` has `suppressHydrationWarning` for this reason. `<html>` has it for `next-themes`.
React applies the suppression to that one element only. Hydration still reports mismatches in all child content.
Do not add `suppressHydrationWarning` to other elements. Do not filter console errors or remove extension attributes.

## Component structure

Keep route files in `src/app/` thin. They import and compose components rather than implement full screens.
Place UI in feature folders under `src/components/`, with subfolders for each part of the screen.
Pass data and actions through typed props. Export public components through `index.ts` barrels for page imports.

Keep components small and focused. About 80 lines is a target, not a minimum.
Usually keep implementation files below 100 lines after formatting. Smaller files are welcome.
Do not compress code or add unnecessary abstractions to meet a line count.

The organization feature separates account actions, authorization, directory views, navigation, and shared models. `repositories`, `access`, `sync`, `analytics`, and `contributors` own their screen data and presentation.
Scores use nested `data`, `form/fields`, `presets`, `results`, and `state` folders. Form values stay in `form/types.ts`; full imported queries are preserved when basic fields are edited.
The People workspace uses `access`, `data`, `draft`, `editor`, `review`, `progress`, `history`, `audit`, and `workspace`. `draft` holds pure rules and parsers; `data` holds typed v2 operations, v1 reads, query hooks, and streaming.
Each folder exports its public API through `index.ts`. Internal siblings use direct imports to avoid cycles.

The HTTP layer exposes `api`, `createApiClient`, `request`, and normalized errors through `src/api/index.ts`.
Its `transport` folder owns Axios client configuration and typed, schema-validated requests.
Its `errors` folder owns the error shape, class, and response normalization.
HTTP models no longer live in a global types folder.
Hooks, schemas, and types specific to an organization screen remain inside that feature.
Cross-cutting hooks and utilities expose explicit barrels in `src/hooks` and `src/lib`.

## Deployment (Vercel)

1. Import the Gitorgasm repository in Vercel.
2. Set **Root Directory** to `web`.
3. Keep the detected framework preset (Next.js). Vercel uses `pnpm` from `pnpm-lock.yaml`.
4. Add `API_ORIGIN` in the project environment variables.

See `AGENTS.md` for code conventions.

## Times

The API speaks RFC3339 UTC. The website shows every time in your browser's time zone on a 12-hour clock, with the exact time and offset in a tooltip. Custom score ranges are picked in your time zone and sent as UTC instants. Named periods (Today, This week, This month) and heatmap days are UTC days, because the server defines them.
