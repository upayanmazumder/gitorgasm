export type PageItem = number | 'gap-start' | 'gap-end';

// First, last and the current page's neighbours; gaps collapse the rest.
export function pageItems(page: number, totalPages: number): PageItem[] {
  const keep = new Set([1, totalPages, page - 1, page, page + 1]);
  const pages = [...keep].filter(n => n >= 1 && n <= totalPages).sort((a, b) => a - b);
  const items: PageItem[] = [];
  pages.forEach((n, i) => {
    const prev = pages[i - 1];
    if (prev !== undefined && n - prev === 2) items.push(prev + 1);
    else if (prev !== undefined && n - prev > 2) items.push(i < 2 ? 'gap-start' : 'gap-end');
    items.push(n);
  });
  return items;
}
