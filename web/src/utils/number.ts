const countFormat = new Intl.NumberFormat('en-US');
const scoreFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 1 });

export function formatCount(n: number): string {
  return countFormat.format(n);
}

export function formatScore(n: number): string {
  return scoreFormat.format(n);
}
