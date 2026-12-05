export const PER_PAGE_OPTIONS = [10, 25, 50, 100] as const;
export const DEFAULT_PER_PAGE = 25;
export type PerPage = (typeof PER_PAGE_OPTIONS)[number];
