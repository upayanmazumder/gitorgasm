'use client';

import { useEffect } from 'react';
import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react';

import { Button } from '@/components/ui';
import { formatCount } from '@/utils/number';

import type { PerPage } from './constants';
import { pageItems } from './page-numbers';
import { PageSizeSelect } from './page-size-select';

interface PageInfo {
  page: number;
  per_page: number;
  total_items: number;
  total_pages: number;
}

interface Props {
  info: PageInfo;
  onPageChange: (page: number) => void;
  onPerPageChange: (perPage: PerPage) => void;
}

export function Pagination({ info, onPageChange, onPerPageChange }: Props) {
  const { page, per_page: perPage, total_items: total, total_pages: totalPages } = info;
  const from = total === 0 ? 0 : (page - 1) * perPage + 1;
  const to = Math.min(total, page * perPage);

  useEffect(() => {
    if (totalPages > 0 && page > totalPages) onPageChange(totalPages);
  }, [page, totalPages, onPageChange]);

  return (
    <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
      <p className="text-sm text-muted-foreground tabular" aria-live="polite">
        Showing {formatCount(from)}–{formatCount(to)} of {formatCount(total)}
      </p>
      <div className="flex flex-wrap items-center gap-4">
        <PageSizeSelect value={perPage} onChange={onPerPageChange} />
        <nav aria-label="Pagination" className="flex items-center gap-1">
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="First page"
            disabled={page <= 1}
            onClick={() => onPageChange(1)}
          >
            <ChevronsLeft />
          </Button>
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="Previous page"
            disabled={page <= 1}
            onClick={() => onPageChange(page - 1)}
          >
            <ChevronLeft />
          </Button>
          {pageItems(page, totalPages).map(item =>
            typeof item === 'number' ? (
              <Button
                key={item}
                variant={item === page ? 'default' : 'ghost'}
                size="sm"
                aria-label={`Page ${item}`}
                aria-current={item === page ? 'page' : undefined}
                onClick={() => onPageChange(item)}
              >
                {item}
              </Button>
            ) : (
              <span key={item} aria-hidden className="px-1 text-muted-foreground">
                …
              </span>
            )
          )}
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="Next page"
            disabled={page >= totalPages}
            onClick={() => onPageChange(page + 1)}
          >
            <ChevronRight />
          </Button>
          <Button
            variant="outline"
            size="icon-sm"
            aria-label="Last page"
            disabled={page >= totalPages}
            onClick={() => onPageChange(totalPages)}
          >
            <ChevronsRight />
          </Button>
        </nav>
      </div>
    </div>
  );
}
