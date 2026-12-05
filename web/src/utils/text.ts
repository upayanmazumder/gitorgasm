export function pluralize(count: number, noun: string, plural = `${noun}s`): string {
  return count === 1 ? noun : plural;
}

export function displayLogin(login: string | null | undefined, id: number): string {
  return login || `User ${id}`;
}
