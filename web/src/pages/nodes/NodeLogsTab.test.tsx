import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { setLang } from '@/i18n';

import { NodeLogsTab } from './NodeLogsTab';

import type { NodeEngine } from '@/api/types';

function show(engine: NodeEngine = 'telemt', online = true) {
  const client = new QueryClient();
  return render(
    <QueryClientProvider client={client}>
      <NodeLogsTab node={{ id: 'n1', engine, online }} />
    </QueryClientProvider>,
  );
}

const entries = [
  { time: '2026-04-04T15:02:01Z', level: 'info', event: 'started' },
  { time: '2026-04-04T15:02:08.111222Z', level: 'error', event: 'timeout' },
];

describe('NodeLogsTab', () => {
  beforeEach(() => {
    setLang('en');
    vi.stubGlobal(
      'fetch',
      vi.fn().mockImplementation(async () => Response.json({ items: entries, total: entries.length })),
    );
  });

  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  });

  it('shows newest events first and filters the selected sample locally', async () => {
    const user = userEvent.setup();
    show();
    const list = await screen.findByRole('list');
    expect(fetch).toHaveBeenCalledWith(
      '/api/v1/nodes/n1/logs?format=summary&services=telemt&lines=200',
      expect.objectContaining({ method: 'GET', cache: 'no-store', credentials: 'same-origin' }),
    );
    const rows = within(list).getAllByRole('listitem');
    expect(rows[0]).toHaveTextContent('Request timed out');
    expect(rows[1]).toHaveTextContent('Service start');
    const select = screen.getByRole('combobox', { name: 'Level' });
    await user.selectOptions(select, 'error');
    expect(screen.getByText('Showing 1 of 2')).toBeVisible();
    expect(screen.queryByText('Service start')).toBeNull();
    await user.selectOptions(select, 'warning');
    expect(screen.getByText(/No events at this level/)).toBeVisible();
    expect(fetch).toHaveBeenCalledOnce();
  });

  it('uses the engine-specific services and requests the chosen number of recent entries', async () => {
    const user = userEvent.setup();
    setLang('ru');
    show('tproxy');
    expect(await screen.findByText('Запуск службы')).toBeVisible();
    expect(screen.queryByRole('option', { name: 'Telemt' })).toBeNull();
    const service = screen.getByRole('combobox', { name: 'Служба' });
    expect(service).toHaveValue('tproxy-server');
    await user.selectOptions(service, 'mtproxy');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Последние записи' }), '50');
    expect(fetch).toHaveBeenLastCalledWith('/api/v1/nodes/n1/logs?format=summary&services=mtproxy&lines=50', expect.anything());
    await user.selectOptions(service, 'tgwp-agent');
    expect(fetch).toHaveBeenLastCalledWith(
      '/api/v1/nodes/n1/logs?format=summary&services=tgwp-agent&lines=50',
      expect.anything(),
    );
  });

  it('cancels the previous request on service changes and cancels outstanding work on unmount', async () => {
    vi.mocked(fetch).mockImplementation(
      (_url, init) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => reject(new DOMException('Aborted', 'AbortError')));
        }),
    );
    const { unmount } = show();
    const first = vi.mocked(fetch).mock.calls[0][1]?.signal;
    expect(first?.aborted).toBe(false);
    fireEvent.change(screen.getByRole('combobox', { name: 'Service' }), { target: { value: 'caddy' } });
    expect(first?.aborted).toBe(true);
    const second = vi.mocked(fetch).mock.calls[1][1]?.signal;
    expect(second?.aborted).toBe(false);
    unmount();
    expect(second?.aborted).toBe(true);
  });

  it('keeps auto-refresh opt-in and stops it when leaving logs', async () => {
    vi.useFakeTimers();
    const { unmount } = show();
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(fetch).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('switch'));
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(fetch).toHaveBeenCalledTimes(2);
    unmount();
    await act(() => vi.advanceTimersByTimeAsync(10_000));
    expect(fetch).toHaveBeenCalledTimes(2);
  });

  it('never displays raw streams from older panels or server error messages', async () => {
    const user = userEvent.setup();
    vi.mocked(fetch)
      .mockResolvedValueOnce(
        new Response('event: log\ndata: {"line":"raw message"}\n\n', { headers: { 'Content-Type': 'text/event-stream' } }),
      )
      .mockResolvedValueOnce(Response.json({ error: { code: 'unavailable', message: 'raw error' } }, { status: 503 }));
    show();
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not load service events');
    expect(screen.queryByText(/raw message/)).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Refresh' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('This service log is unavailable');
    expect(screen.queryByText(/raw error/)).toBeNull();
  });

  it('does not request the journal while the agent is offline', () => {
    show('telemt', false);
    expect(screen.getByText(/The agent is offline/)).toBeVisible();
    expect(fetch).not.toHaveBeenCalled();
  });

  it('distinguishes an empty journal from entries without a timestamp or a classification', async () => {
    const user = userEvent.setup();
    vi.mocked(fetch)
      .mockResolvedValueOnce(Response.json({ items: [], total: 0 }))
      .mockResolvedValueOnce(Response.json({ items: [{ time: null, level: 'unknown', event: 'other' }], total: 1 }));
    show();
    expect(await screen.findByText('This service has no entries yet.')).toBeVisible();
    await user.selectOptions(screen.getByRole('combobox', { name: 'Service' }), 'caddy');
    const row = await screen.findByRole('listitem');
    expect(within(row).getByText('—')).toBeVisible();
    expect(within(row).getByText('Unknown')).toBeVisible();
    expect(within(row).getByText('Other event')).toBeVisible();
  });
});
