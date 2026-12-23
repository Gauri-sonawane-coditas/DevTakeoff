import { screen, waitFor } from '@testing-library/react';
import { installFakes, renderAt } from './fixtures';

beforeEach(() => {
  installFakes();
});
afterEach(() => vi.unstubAllGlobals());

describe('pages render against the API contract', () => {
  it('projects list', async () => {
    renderAt('/');
    expect(await screen.findAllByText('sample-shop')).not.toHaveLength(0);
    expect(screen.getByText(/Hosted demo — services can't be started here/)).toBeInTheDocument();
  });

  it('overview with stale flag and environment switcher', async () => {
    renderAt('/p/1');
    expect(await screen.findByText('Detected stack')).toBeInTheDocument();
    expect(await screen.findAllByText('Files changed')).not.toHaveLength(0);
    expect(await screen.findByRole('radio', { name: 'Switch to UAT' }).catch(() => screen.findByLabelText('Switch to UAT'))).toBeInTheDocument();
  });

  it('services shows effective state and hosted guard', async () => {
    renderAt('/p/1/services');
    expect(await screen.findByText('Not approved in Dev')).toBeInTheDocument();
    expect(await screen.findByText('Dev override')).toBeInTheDocument();
  });

  it('environment page: resolved values with sources, masked secrets, no reveal in hosted mode', async () => {
    renderAt('/p/1/environment');
    expect(await screen.findByText("This is a public demo. Don't enter real secrets.")).toBeInTheDocument();
    expect(await screen.findByText('DB_PASSWORD')).toBeInTheDocument();
    expect(screen.getByText('File: .env.uat:12')).toBeInTheDocument();
    expect(screen.getByText('Local')).toBeInTheDocument();
    expect(screen.getByText('Shell')).toBeInTheDocument();
    expect(screen.getAllByText('also set in .env (overridden)').length).toBeGreaterThan(0);
    expect(screen.getByRole('button', { name: 'Revert to file value' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Reveal/ })).not.toBeInTheDocument();
    expect(document.body.innerHTML).not.toContain('leaked-secret');
  });

  it('environment sub-tabs: config and suggestions', async () => {
    renderAt('/p/1/environment?tab=environments&env=1&sub=config');
    expect(await screen.findByText('Overridden: port')).toBeInTheDocument();
    renderAt('/p/1/environment?tab=environments&env=2&sub=files');
    expect(await screen.findByText('File missing')).toBeInTheDocument();
    expect(screen.getByText(/Later files win. Local values in DevTakeoff win over files./)).toBeInTheDocument();
    // Hosted demo: linked files are read-only, pasting non-secret values is still allowed.
    expect(screen.queryByRole('button', { name: 'Link' })).not.toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Paste .env content' })).toBeInTheDocument();
  });

  it('matrix, discovered and compare tabs', async () => {
    renderAt('/p/1/environment?tab=matrix');
    expect(await screen.findByRole('button', { name: /PORT in Dev: Set/ })).toBeInTheDocument();
    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByText('DATABASE_URL')).toBeInTheDocument();
    renderAt('/p/1/environment?tab=compare');
    expect(await screen.findByText('Config differences')).toBeInTheDocument();
  });

  it('dependencies, logs, analysis and settings', async () => {
    renderAt('/p/1/dependencies');
    expect(await screen.findByText('orders-db')).toBeInTheDocument();
    renderAt('/p/1/logs');
    expect(await screen.findByText('listening on :8081')).toBeInTheDocument();
    renderAt('/p/1/analysis');
    expect(await screen.findByText(/Fix 1 error before launching/)).toBeInTheDocument();
    // Variable flags can't change in the read-only demo.
    expect(screen.queryByRole('button', { name: 'Mark optional' })).not.toBeInTheDocument();
    renderAt('/p/1/settings');
    expect(await screen.findByText('Remove project')).toBeInTheDocument();
  });

  it('shows the terminal-link page on 401', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ error: { code: 'UNAUTHENTICATED', message: 'No session', hint: 'Open DevTakeoff from the link printed in your terminal.' } }), { status: 401 })));
    renderAt('/');
    await waitFor(() => expect(screen.getByText('Open DevTakeoff from the link printed in your terminal')).toBeInTheDocument());
  });
});
