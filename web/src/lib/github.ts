export function githubRepositoryUrl(fullName: string): string {
  return `https://github.com/${fullName.split('/').map(encodeURIComponent).join('/')}`;
}

export function githubUserUrl(login: string): string {
  return `https://github.com/${encodeURIComponent(login)}`;
}

export function githubOrganizationUrl(login: string): string {
  return `https://github.com/${encodeURIComponent(login)}`;
}
