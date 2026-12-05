export const routes = {
  home: '/',
  organizations: '/organizations',
  org: (login: string) => {
    const base = `/organizations/${encodeURIComponent(login)}`;
    return {
      overview: base,
      scores: `${base}/scores`,
      analytics: `${base}/analytics`,
      repositories: `${base}/repositories`,
      people: `${base}/people`,
      access: `${base}/access`,
      contributor: (id: number | string) =>
        `${base}/contributors/${encodeURIComponent(String(id))}`,
    };
  },
  auth: {
    login: (returnTo?: string) =>
      returnTo
        ? `/api/v1/auth/login?return_to=${encodeURIComponent(returnTo)}`
        : '/api/v1/auth/login',
    install: '/api/v1/auth/install',
  },
} as const;

export const apiRoutes = {
  org: (login: string) => `/v1/organizations/${encodeURIComponent(login)}`,
  publicOrg: (login: string) => `/v1/public/organizations/${encodeURIComponent(login)}`,
} as const;
