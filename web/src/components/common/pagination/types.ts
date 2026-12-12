import type { PER_PAGE_OPTIONS } from './constants';

export type PageItem = number | 'gap-start' | 'gap-end';
export type PerPage = (typeof PER_PAGE_OPTIONS)[number];
