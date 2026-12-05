import type { paths } from '../generated/schema';

export type QueryParams<P extends keyof paths, M extends 'get' | 'post' = 'get'> = NonNullable<
  paths[P][M] extends { parameters: { query?: infer Q } } ? Q : never
>;
