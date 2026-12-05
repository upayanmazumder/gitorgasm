import * as z from 'zod';

export const pageInfoSchema = z.object({
  page: z.number().int().nonnegative(),
  per_page: z.number().int().nonnegative(),
  total_items: z.number().int().nonnegative(),
  total_pages: z.number().int().nonnegative(),
});
