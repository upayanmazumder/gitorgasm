import { describe, expect, it } from 'vitest';

import { scoreResultSchema } from '../data/schemas';
import { daily } from './fixtures';

describe('score result validation', () => {
  it('treats provisional as an optional boolean', () => {
    expect(scoreResultSchema.parse(daily).provisional).toBeUndefined();
    expect(scoreResultSchema.parse({ ...daily, provisional: true }).provisional).toBe(true);
    expect(scoreResultSchema.safeParse({ ...daily, provisional: 'yes' }).success).toBe(false);
    expect(scoreResultSchema.safeParse({ ...daily, provisional: null }).success).toBe(false);
  });

  it('requires each board identity and complete contribution totals', () => {
    expect(scoreResultSchema.safeParse(daily).success).toBe(true);
    expect(
      scoreResultSchema.safeParse({
        ...daily,
        data: { ...daily.data, teams: [{ ...daily.data.teams[0], memberCount: undefined }] },
      }).success
    ).toBe(false);
    expect(
      scoreResultSchema.safeParse({
        ...daily,
        data: { ...daily.data, contributors: [{ ...daily.data.contributors[0], userId: 0 }] },
      }).success
    ).toBe(false);
    expect(
      scoreResultSchema.safeParse({
        ...daily,
        data: {
          ...daily.data,
          repositories: [{ ...daily.data.repositories[0], counts: undefined }],
        },
      }).success
    ).toBe(false);
  });
});
