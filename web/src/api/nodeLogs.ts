import { useQuery } from '@tanstack/react-query';
import { z } from 'zod';

import { api } from '@/lib/api';

import { nodeKeys } from './nodes';

import type { NodeEngine } from './types';

export const logServices = {
  telemt: ['telemt', 'caddy', 'tgwp-agent'],
  tproxy: ['tproxy-server', 'mtproxy', 'caddy', 'tgwp-agent'],
} as const satisfies Record<NodeEngine, readonly string[]>;
type Service = (typeof logServices)[NodeEngine][number];

export const logLevels = ['error', 'warning', 'info', 'unknown'] as const;
export const logSizes = [50, 200, 500] as const;
export type LogSize = (typeof logSizes)[number];

// Only summary responses belong in the UI cache. The older /logs route returns raw SSE text.
const logSummary = z.object({
  items: z.array(
    z.object({
      time: z.string().datetime({ offset: true }).nullable(),
      level: z.enum(logLevels),
      event: z.enum([
        'started',
        'stopped',
        'reloaded',
        'ready',
        'connected',
        'disconnected',
        'timeout',
        'refused',
        'reset',
        'tls',
        'unknown_sni',
        'connection_error',
        'mss_configured',
        'certificate',
        'dns',
        'upstream',
        'auth',
        'bind',
        'permission',
        'config',
        'resource',
        'other',
      ]),
    }),
  ),
  total: z.number(),
});

export function useNodeLogs(id: string, service: Service, lines: LogSize, auto: boolean) {
  return useQuery({
    queryKey: [...nodeKeys.one(id), 'logs', service, lines],
    queryFn: async ({ signal }) => {
      const path = `/api/v1/nodes/${id}/logs?format=summary&services=${service}&lines=${lines}`;
      return logSummary.parse(await api.get<unknown>(path, { signal, cache: 'no-store' }));
    },
    retry: false,
    gcTime: 0,
    refetchInterval: auto ? 10_000 : false,
  });
}
