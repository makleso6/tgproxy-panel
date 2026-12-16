import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';

import { setLang } from '@/i18n';
import { api } from '@/lib/api';
import { clearDraft } from '@/lib/drafts';
import { CreateNodeDialog } from './CreateNodeDialog';

beforeEach(() => {
  setLang('en');
  clearDraft('node-create');
  vi.spyOn(api, 'post').mockResolvedValue({ node: { id: 'node1' } });
});

afterEach(() => vi.restoreAllMocks());

async function openWizard() {
  const user = userEvent.setup();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <CreateNodeDialog open onOpenChange={vi.fn()} onCreated={vi.fn()} />
    </QueryClientProvider>,
  );
  await user.type(await screen.findByLabelText('Name'), 'Data center');
  await user.type(screen.getByLabelText('Hostname'), 'Node1.test');
  await user.type(screen.getByLabelText("Let's Encrypt e-mail"), 'admin@example.com');
  await user.click(screen.getByRole('button', { name: 'Continue' }));
  await user.click(await screen.findByRole('button', { name: /Advanced/ }));
  return user;
}

it('uses the latest hostname for shared 443 even after editing the domain and going back', async () => {
  const user = await openWizard();
  const domain = screen.getByLabelText('Fake-TLS domain');
  await user.clear(domain);
  await user.type(domain, 'other.test');
  await user.click(screen.getByRole('checkbox', { name: /Share port 443/ }));
  expect(screen.getByLabelText('Fake-TLS port')).toHaveValue(443);
  expect(screen.getByLabelText('Fake-TLS domain')).toHaveAttribute('readonly');
  expect(screen.getByLabelText('Fake-TLS domain')).toHaveValue('node1.test');
  await user.click(screen.getByRole('button', { name: 'Back' }));
  await user.clear(screen.getByLabelText('Hostname'));
  await user.type(screen.getByLabelText('Hostname'), 'Node2.test');
  await user.click(screen.getByRole('button', { name: 'Continue' }));
  expect(await screen.findByText(/node2.test:443/)).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'Create server' }));
  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith(
      '/api/v1/nodes',
      expect.objectContaining({ engine: 'telemt', hostname: 'node2.test', tls_domain: 'node2.test', classic_port: 443 }),
    ),
  );
});

it('recognizes manual 443, rejects other privileged ports and preserves the separate port default', async () => {
  const user = await openWizard();
  const port = screen.getByLabelText('Fake-TLS port');
  expect(port).toHaveValue(8443);
  await user.clear(port);
  await user.type(port, '80');
  await user.click(screen.getByRole('button', { name: 'Create server' }));
  expect(await screen.findByText(/Use 443 or a port/)).toBeVisible();
  expect(api.post).not.toHaveBeenCalled();
  await user.clear(port);
  await user.type(port, '443');
  const checkbox = screen.getByRole('checkbox', { name: /Share port 443/ });
  expect(checkbox).toBeChecked();
  await user.click(checkbox);
  expect(port).toHaveValue(8443);
  expect(screen.getByLabelText('Fake-TLS domain')).not.toHaveAttribute('readonly');
  await user.click(screen.getByRole('button', { name: 'Create server' }));
  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith(
      '/api/v1/nodes',
      expect.objectContaining({ engine: 'telemt', tls_domain: 'node1.test', classic_port: 8443 }),
    ),
  );
});

it('omits Fake-TLS fields when switching to tproxy after selecting 443', async () => {
  const user = await openWizard();
  await user.click(screen.getByRole('checkbox', { name: /Share port 443/ }));
  await user.click(screen.getByRole('radio', { name: /^tproxy/ }));
  expect(screen.queryByRole('checkbox', { name: /Share port 443/ })).toBeNull();
  await user.click(screen.getByRole('button', { name: 'Create server' }));
  await waitFor(() =>
    expect(api.post).toHaveBeenCalledWith('/api/v1/nodes', {
      name: 'Data center',
      hostname: 'node1.test',
      acme_email: 'admin@example.com',
      engine: 'tproxy',
    }),
  );
});
