'use client';

import { useQuery } from '@tanstack/react-query';

import {
  publicOverviewQueryOptions,
  publicRepositoriesQueryOptions,
  publicScoresQueryOptions,
  type PublicRepositoryParams,
  type PublicScoreParams,
} from './public-queries';

export function usePublicOverview(login: string) {
  return useQuery(publicOverviewQueryOptions(login));
}

export function usePublicRepositories(login: string, params: PublicRepositoryParams) {
  return useQuery(publicRepositoriesQueryOptions(login, params));
}

export function usePublicScores(login: string, params: PublicScoreParams) {
  return useQuery(publicScoresQueryOptions(login, params));
}
