import { Logs, RefreshCw } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { logLevels, logServices, logSizes, useNodeLogs } from '@/api/nodeLogs';
import { PanelEmpty } from '@/components/common/EmptyState';
import { Panel, PanelBody, PanelHeader } from '@/components/common/Panel';
import { Button } from '@/components/ui/button';
import { Switch } from '@/components/ui/switch';
import { ApiError } from '@/lib/api';

import type { LogSize } from '@/api/nodeLogs';
import type { Node } from '@/api/types';

const levels = ['all', ...logLevels] as const;
const tones = { error: 'text-err', warning: 'text-warn', info: 'text-info', unknown: 'text-mute' };

export function NodeLogsTab({ node }: { node: Pick<Node, 'id' | 'engine' | 'online'> }) {
  const { t } = useTranslation();
  if (!node.online)
    return (
      <Panel>
        <PanelEmpty>{t('node_logs.offline')}</PanelEmpty>
      </Panel>
    );
  return <LogViewer node={node} />;
}

function LogViewer({ node }: { node: Pick<Node, 'id' | 'engine'> }) {
  const { t, i18n } = useTranslation();
  const services = logServices[node.engine];
  const [service, setService] = useState<(typeof services)[number]>(services[0]);
  const [level, setLevel] = useState<(typeof levels)[number]>('all');
  const [lines, setLines] = useState<LogSize>(200);
  const [auto, setAuto] = useState(false);
  const logs = useNodeLogs(node.id, service, lines, auto);
  const rows = logs.data?.items.filter((row) => level === 'all' || row.level === level).reverse() ?? [];
  const date = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'short', timeStyle: 'medium' });
  const status = logs.error instanceof ApiError ? logs.error.status : undefined;

  return (
    <Panel>
      <PanelHeader
        icon={Logs}
        title={t('node_logs.title')}
        actions={
          <>
            <label className="mr-2 flex items-center gap-2 text-label">
              <Switch checked={auto} onCheckedChange={setAuto} />
              {t('node_logs.auto')}
            </label>
            <Button type="button" variant="outline" size="sm" onClick={() => void logs.refetch()} disabled={logs.isFetching}>
              <RefreshCw className={logs.isFetching ? 'animate-spin' : undefined} />
              {t('common.refresh')}
            </Button>
          </>
        }
      />
      <PanelBody className="space-y-3">
        <p className="text-label text-mute">{t('node_logs.hint')}</p>
        <div className="grid gap-3 text-body sm:grid-cols-3">
          <label className="space-y-1">
            <span className="text-label text-mute">{t('node_logs.service')}</span>
            <select className="ops-select" value={service} onChange={(e) => setService(services[e.currentTarget.selectedIndex])}>
              {services.map((unit) => (
                <option key={unit} value={unit}>
                  {t(`node_logs.services.${unit}`)}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1">
            <span className="text-label text-mute">{t('node_logs.lines')}</span>
            <select className="ops-select" value={lines} onChange={(e) => setLines(logSizes[e.currentTarget.selectedIndex])}>
              {logSizes.map((n) => (
                <option key={n} value={n}>
                  {n}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1">
            <span className="text-label text-mute">{t('node_logs.level')}</span>
            <select className="ops-select" value={level} onChange={(e) => setLevel(levels[e.currentTarget.selectedIndex])}>
              {levels.map((l) => (
                <option key={l} value={l}>
                  {t(`node_logs.levels.${l}`)}
                </option>
              ))}
            </select>
          </label>
        </div>
      </PanelBody>
      {logs.isError ? (
        <p role="alert" className="px-(--panel-x) pb-5 text-body text-err">
          {t(status === 403 ? 'node_logs.denied' : status === 503 ? 'node_logs.unavailable' : 'node_logs.failed')}
        </p>
      ) : !logs.data ? (
        <PanelEmpty>{t('common.state.loading')}</PanelEmpty>
      ) : (
        <>
          <div
            role="status"
            className="flex flex-wrap justify-between gap-2 border-y border-hairline bg-elevated/50 px-(--panel-x) py-2 text-label text-mute"
          >
            <span>{t('node_logs.count', { visible: rows.length, total: logs.data.total })}</span>
            <span>{t('node_logs.updated', { when: date.format(logs.dataUpdatedAt) })}</span>
          </div>
          {rows.length === 0 ? (
            <PanelEmpty>{t(logs.data.total ? 'node_logs.no_matches' : 'node_logs.empty')}</PanelEmpty>
          ) : (
            <ol className="max-h-[60vh] divide-y divide-hairline overflow-y-auto" aria-label={t('node_logs.title')}>
              {rows.map((entry, index) => (
                <li
                  key={index}
                  className="grid grid-cols-2 items-center gap-1 px-(--panel-x) py-2 sm:grid-cols-[12rem_10rem_1fr]"
                >
                  <span className="mono text-mono text-mute">{entry.time ? date.format(new Date(entry.time)) : '—'}</span>
                  <span className={`text-right text-label sm:text-left ${tones[entry.level]}`}>
                    {t(`node_logs.levels.${entry.level}`)}
                  </span>
                  <span className="col-span-2 text-body sm:col-span-1">{t(`node_logs.events.${entry.event}`)}</span>
                </li>
              ))}
            </ol>
          )}
        </>
      )}
    </Panel>
  );
}
