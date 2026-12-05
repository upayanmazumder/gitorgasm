// Canned Gitorgasm API for browser tests. Serves just enough of /v1 to render the pages under test.
import { createServer } from 'node:http';

const PORT = Number(process.env.FIXTURE_API_PORT ?? 3199);
const DATA_AS_OF = '2026-12-04T00:00:00Z';
const LAST_ACTIVITY = '2026-03-15T00:00:00Z';
const ROWS = 9421;

const counts = {
  commits: 3,
  pullRequests: 1,
  reviews: 2,
  reviewComments: 0,
  issues: 1,
  comments: 4,
};
const breakdown = { ...counts, penalties: 0 };
const totals = index => ({
  rank: index + 1,
  score: (ROWS - index) * 1.5,
  counts,
  breakdown,
  additions: 120,
  deletions: 40,
});
const boards = {
  contributors: Array.from({ length: ROWS }, (_, i) => ({
    ...totals(i),
    userId: i + 1,
    userLogin: `user-${String(i + 1).padStart(5, '0')}`,
  })),
  repositories: Array.from({ length: 140 }, (_, i) => ({
    ...totals(i),
    repoName: `acme/repo-${i + 1}`,
  })),
  teams: Array.from({ length: 12 }, (_, i) => ({
    ...totals(i),
    teamSlug: `team-${i + 1}`,
    teamName: `Team ${i + 1}`,
    memberCount: 5,
  })),
};
const searchKey = { contributors: 'userLogin', repositories: 'repoName', teams: 'teamName' };

const scoringState = {
  generation: 1,
  scored_generation: 1,
  last_ingested_at: DATA_AS_OF,
  last_scored_at: DATA_AS_OF,
  ingestion_failed: false,
  input_version: 3,
  data_as_of: DATA_AS_OF,
  pending_work: false,
};
const people = {
  last_started_at: DATA_AS_OF,
  last_succeeded_at: DATA_AS_OF,
  last_finished_at: DATA_AS_OF,
  last_error_code: null,
};
const kinds = {
  commit: 0,
  pr_open: 0,
  pr_merge: 0,
  pr_close_no_merge: 0,
  review: 0,
  review_comment: 0,
  comment: 0,
  issue_open: 0,
  issue_close: 0,
};

function paged(list, url, extra = {}) {
  const perPage = Number(url.searchParams.get('per_page') ?? 25);
  const page = Number(url.searchParams.get('page') ?? 1);
  const q = (url.searchParams.get('q') ?? '').toLowerCase();
  const matched = q ? list.filter(row => (row.login ?? '').toLowerCase().includes(q)) : list;
  const totalPages = Math.ceil(matched.length / perPage);
  return {
    data: matched.slice((page - 1) * perPage, page * perPage),
    page: { page, per_page: perPage, total_items: matched.length, total_pages: totalPages },
    ...extra,
  };
}

function scores(url, period) {
  const view = url.searchParams.get('view') ?? 'contributors';
  const perPage = Number(url.searchParams.get('per_page') ?? 25);
  const page = Number(url.searchParams.get('page') ?? 1);
  const q = (url.searchParams.get('q') ?? '').toLowerCase();
  const key = searchKey[view];
  const board = boards[view];
  const matched = q ? board.filter(row => row[key].toLowerCase().includes(q)) : board;
  return {
    data: matched.slice((page - 1) * perPage, page * perPage),
    page: {
      page,
      per_page: perPage,
      total_items: matched.length,
      total_pages: Math.ceil(matched.length / perPage),
    },
    totals: {
      contributors: boards.contributors.length,
      repositories: boards.repositories.length,
      teams: boards.teams.length,
    },
    period,
    state: scoringState,
    fresh: true,
  };
}

const members = Array.from({ length: 30 }, (_, i) => ({
  id: i + 1,
  login: `member-${String(i + 1).padStart(2, '0')}`,
  role: i === 0 ? 'admin' : 'member',
}));
const repositories = Array.from({ length: 60 }, (_, i) => ({
  github_id: i + 1,
  name: `repo-${i + 1}`,
  full_name: `acme/repo-${i + 1}`,
  description: 'A repository',
  private: false,
  fork: false,
  archived: false,
  visibility: 'public',
  default_branch: 'main',
  language: 'Go',
  stargazers: i,
  pushed_at: DATA_AS_OF,
  synced_at: DATA_AS_OF,
}));

const requests = [];
const org = '/v1/organizations/acme';

function route(req, url, body) {
  const { pathname } = url;
  if (pathname === '/v1/me') {
    return {
      github_id: 1,
      login: 'octocat',
      name: 'Octo Cat',
      avatar_url: null,
    };
  }
  if (pathname === '/v1/organizations') {
    return {
      data: [
        {
          login: 'acme',
          github_id: 10,
          avatar_url: null,
          repository_count: repositories.length,
          suspended: false,
          last_synced_at: DATA_AS_OF,
        },
      ],
    };
  }
  if (!pathname.startsWith(`${org}/`)) return undefined;
  const rest = pathname.slice(org.length);
  if (rest === '/sync') {
    return {
      state: 'succeeded',
      requested_at: DATA_AS_OF,
      started_at: DATA_AS_OF,
      finished_at: DATA_AS_OF,
      succeeded_at: DATA_AS_OF,
      repositories_seen: repositories.length,
      error: null,
      people,
      scoring: scoringState,
    };
  }
  if (rest === '/scores' && req.method === 'GET') {
    const end = DATA_AS_OF;
    return scores(url, { start: '2026-11-04T00:00:00Z', end });
  }
  if (rest === '/scores/query' && req.method === 'POST') {
    const period = body?.period ?? {};
    return scores(url, { start: period.start ?? null, end: period.end ?? null });
  }
  if (rest === '/scores/presets') return { data: [] };
  if (rest === '/analytics/overview') {
    return {
      // Without a range the real API answers with its default 30-day window.
      from: url.searchParams.get('from') ?? '2026-11-04T00:00:00Z',
      to: url.searchParams.get('to') ?? DATA_AS_OF,
      state: { ...scoringState, fresh: true, pending: false },
      repository_count: repositories.length,
      member_count: members.length,
      team_count: 3,
      active_contributors: 0,
      counts: kinds,
      top_contributors: [],
      last_activity_at: LAST_ACTIVITY,
    };
  }
  if (rest === '/repositories')
    return paged(
      repositories.map(r => ({ ...r, login: r.name })),
      url
    );
  if (rest === '/administration') {
    return {
      data: {
        organization: 'acme',
        actor: { github_id: 1, login: 'octocat' },
        can_manage: true,
        reason: null,
        max_batch_size: 100,
      },
    };
  }
  if (rest === '/administration/members') return paged(members, url, { state: people });
  if (rest === '/administration/invitations') {
    return paged([], url, { state: people });
  }
  if (rest === '/administration/operations' || rest === '/administration/audit') {
    return paged([], url);
  }
  return undefined;
}

createServer((req, res) => {
  const url = new URL(req.url ?? '/', `http://${req.headers.host}`);
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    const send = (status, payload) => {
      res.writeHead(status, { 'content-type': 'application/json', 'cache-control': 'no-store' });
      res.end(JSON.stringify(payload));
    };
    // Test hooks: read and clear the request log.
    if (url.pathname === '/__requests') {
      if (req.method === 'DELETE') requests.length = 0;
      return send(200, requests);
    }
    let body;
    try {
      body = chunks.length ? JSON.parse(Buffer.concat(chunks).toString()) : undefined;
    } catch {
      return send(400, { code: 'invalid_json' });
    }
    requests.push({
      method: req.method,
      path: url.pathname,
      query: Object.fromEntries(url.searchParams),
    });
    const payload = route(req, url, body);
    if (payload === undefined) return send(404, { code: 'not_found', message: 'not found' });
    send(200, payload);
  });
}).listen(PORT, '127.0.0.1', () => console.log(`fixture API on ${PORT}`));
