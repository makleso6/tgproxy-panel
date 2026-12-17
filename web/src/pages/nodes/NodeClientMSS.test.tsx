import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { setLang } from '@/i18n';

import { NodeClientMSS } from './NodeClientMSS';

import type { ComponentProps } from 'react';

function show(overrides: Partial<ComponentProps<typeof NodeClientMSS>['node']> = {}, canEdit = true) {
  const client = new QueryClient();
  render(
    <QueryClientProvider client={client}>
      <NodeClientMSS
        node={{ id: 'n1', classic_port: 443, client_mss: '', client_mss_supported: true, ...overrides }}
        canEdit={canEdit}
      />
    </QueryClientProvider>,
  );
  return screen.getByRole('combobox');
}

describe('NodeClientMSS', () => {
  beforeEach(() => {
    setLang('en');
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(Response.json({})));
  });

  afterEach(() => vi.unstubAllGlobals());

  it('saves only the MSS after confirming the restart on shared port 443', async () => {
    const user = userEvent.setup();
    const select = show();
    expect(select).toHaveValue('');
    expect(select).toHaveAccessibleDescription(/Fake-TLS, WEB and the site/);
    const save = screen.getByRole('button', { name: 'Save' });
    expect(save).toBeDisabled();
    await user.selectOptions(select, 'tspu');
    expect(select).toHaveDisplayValue('tspu · 92 bytes');
    await user.click(save);
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/restarts Telemt/)).toBeVisible();
    expect(fetch).not.toHaveBeenCalled();
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(fetch).toHaveBeenCalledWith(
        '/api/v1/nodes/n1',
        expect.objectContaining({ method: 'PATCH', body: JSON.stringify({ client_mss: 'tspu' }) }),
      ),
    );
  });

  it('warns about the separate public HAProxy listener and offers explicit off', async () => {
    setLang('ru');
    const user = userEvent.setup();
    const select = show({ behind_haproxy: true, client_mss: 'tspu' });
    expect(select).toHaveDisplayValue('tspu · 92 байта');
    expect(select).toHaveAccessibleDescription(/локального соединения от HAProxy до Telemt.*все сайты/);
    await user.selectOptions(select, 'off');
    await user.click(screen.getByRole('button', { name: 'Сохранить' }));
    await user.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Сохранить' }));
    await waitFor(() =>
      expect(fetch).toHaveBeenCalledWith('/api/v1/nodes/n1', expect.objectContaining({ body: '{"client_mss":"off"}' })),
    );
  });

  it('can release a managed setting on an old agent without clearing the listener', async () => {
    const user = userEvent.setup();
    const select = show({ client_mss: 'tspu', client_mss_supported: false });
    expect(screen.getByRole('option', { name: 'System default' })).toBeDisabled();
    await user.selectOptions(select, '');
    await user.click(screen.getByRole('button', { name: 'Save' }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(/leaves the current MSS in place/)).toBeVisible();
    await user.click(within(dialog).getByRole('button', { name: 'Save' }));
    await waitFor(() =>
      expect(fetch).toHaveBeenCalledWith('/api/v1/nodes/n1', expect.objectContaining({ body: '{"client_mss":""}' })),
    );
  });

  it('disables management for an unsupported agent', () => {
    expect(show({ client_mss_supported: false })).toBeDisabled();
    expect(screen.getByText(/Update the agent/)).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
  });

  it('shows the saved preset read-only to viewers', () => {
    const select = show({ classic_port: 8443, client_mss: 'off' }, false);
    expect(select).toBeDisabled();
    expect(select).toHaveValue('off');
    expect(select).toHaveAccessibleDescription(/Fake-TLS port/);
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull();
  });
});
