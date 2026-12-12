import { describe, expect, it } from 'vitest';

import { daily, repositoryBoard, teamBoard } from '@/test/fixtures/scores';

import { scoreResultSchemaFor } from '../data/schemas';

const contributors = scoreResultSchemaFor('contributors');

describe('score result validation', () => {
  it('treats provisional as an optional boolean', () => {
    expect(contributors.parse(daily).provisional).toBeUndefined();
    expect(contributors.parse({ ...daily, provisional: true }).provisional).toBe(true);
    expect(contributors.safeParse({ ...daily, provisional: 'yes' }).success).toBe(false);
    expect(contributors.safeParse({ ...daily, provisional: null }).success).toBe(false);
  });

  it('validates rows against the requested board only', () => {
    expect(contributors.safeParse(daily).success).toBe(true);
    expect(scoreResultSchemaFor('repositories').safeParse(repositoryBoard).success).toBe(true);
    expect(scoreResultSchemaFor('teams').safeParse(teamBoard).success).toBe(true);
    expect(scoreResultSchemaFor('teams').safeParse(daily).success).toBe(false);
  });

  it('requires each board identity and complete contribution totals', () => {
    const [row] = daily.data;
    expect(contributors.safeParse({ ...daily, data: [{ ...row, userId: 0 }] }).success).toBe(false);
    expect(
      contributors.safeParse({ ...daily, data: [{ ...row, counts: undefined }] }).success
    ).toBe(false);
    const [team] = teamBoard.data;
    expect(
      scoreResultSchemaFor('teams').safeParse({
        ...teamBoard,
        data: [{ ...team, memberCount: undefined }],
      }).success
    ).toBe(false);
  });

  it('requires page, totals, period and state', () => {
    expect(contributors.safeParse({ ...daily, page: undefined }).success).toBe(false);
    expect(contributors.safeParse({ ...daily, totals: undefined }).success).toBe(false);
    expect(contributors.safeParse({ ...daily, period: { start: null } }).success).toBe(false);
    expect(contributors.safeParse({ ...daily, period: { start: null, end: null } }).success).toBe(
      true
    );
  });
});
