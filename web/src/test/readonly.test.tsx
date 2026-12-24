import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { installFakes, renderAt } from './fixtures';
import { envCountsLabel } from '../lib/env';

const LOCAL_INFO: [RegExp, unknown] = [/\/api\/info$/, { mode: 'local', version: '0.1.0', executionEnabled: true, allowedRoots: [] }];
const READ_ONLY = 'Read-only demo — install DevTakeoff to change this';

afterEach(() => vi.unstubAllGlobals());

/** Sunset's `unavailable` buttons stay focusable but are aria-disabled. */
const isUnavailable = (el: HTMLElement) => el.getAttribute('aria-disabled') === 'true' || (el as HTMLButtonElement).disabled;
/** /api/info loads after first paint, so wait for the guard to apply. */
const expectUnavailable = (name: string) => waitFor(() => expect(isUnavailable(screen.getByRole('button', { name }))).toBe(true));

describe('hosted read-only demo', () => {
  beforeEach(() => {
    installFakes();
  });

  it('disables project import', async () => {
    renderAt('/');
    await screen.findAllByText('sample-shop');
    await expectUnavailable('Import project');
    await userEvent.click(screen.getByRole('button', { name: 'Import project' }));
    expect(screen.queryByRole('dialog', { name: 'Import project' })).not.toBeInTheDocument();
  });

  it('disables adding/editing services and environments, and variable flags', async () => {
    renderAt('/p/1/services');
    await screen.findByRole('button', { name: 'Add service' });
    await expectUnavailable('Add service');
    expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Review and approve' })).not.toBeInTheDocument();

    renderAt('/p/1/environment');
    await screen.findByRole('button', { name: 'Add environment' });
    await expectUnavailable('Add environment');

    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByRole('combobox', { name: 'Is DATABASE_URL required?' })).toBeDisabled();
  });

  it('disables dependency create, settings save and project removal', async () => {
    renderAt('/p/1/dependencies');
    await screen.findByRole('button', { name: 'Add dependency' });
    await expectUnavailable('Add dependency');

    renderAt('/p/1/settings');
    await screen.findByText('Remove project');
    await expectUnavailable('Save');
    await expectUnavailable('Remove from DevTakeoff');
    // No token in hosted mode, so no sign-out either.
    expect(screen.queryByRole('button', { name: 'Sign out' })).not.toBeInTheDocument();
  });

  it('explains the reason with a link to the install steps', async () => {
    renderAt('/p/1/services');
    await screen.findByRole('button', { name: 'Add service' });
    await expectUnavailable('Add service');
    await userEvent.click(screen.getByRole('button', { name: 'Add service' }));
    // Toasts animate in and may re-render: re-query until both are present.
    await waitFor(() => {
      expect(screen.getAllByText(READ_ONLY)).not.toHaveLength(0);
      expect(screen.getByRole('button', { name: 'How to install' })).toBeInTheDocument();
    });
  });
});

describe('local mode keeps the controls', () => {
  beforeEach(() => {
    installFakes([LOCAL_INFO]);
  });

  it('enables service changes', async () => {
    renderAt('/p/1/services');
    await screen.findByRole('button', { name: 'Add service' });
    await screen.findByText('Not approved in Dev');
    expect(screen.getByRole('button', { name: 'Edit' })).toBeInTheDocument();
    expect(isUnavailable(screen.getByRole('button', { name: 'Add service' }))).toBe(false);
  });

  it('enables variable flags, linked files and sign out', async () => {
    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByRole('combobox', { name: 'Is DATABASE_URL required?' })).toBeEnabled();
    renderAt('/p/1/environment?tab=environments&env=2&sub=files');
    expect(await screen.findByRole('button', { name: 'Link' })).toBeInTheDocument();
    renderAt('/p/1/settings');
    expect(await screen.findByRole('button', { name: 'Sign out' })).toBeInTheDocument();
  });

  it('offers analysis fixes that change flags', async () => {
    renderAt('/p/1/analysis');
    expect(await screen.findByRole('button', { name: 'Mark optional' })).toBeInTheDocument();
  });
});

describe('environment list counts', () => {
  it('formats local values and linked files, preferring server counts', () => {
    expect(envCountsLabel({ variableCount: 1, linkedFiles: ['.env', '.env.uat'] })).toBe('1 local value · 2 linked files');
    expect(envCountsLabel({ variableCount: 9, localCount: 3, linkedCount: 1, linkedFiles: [] })).toBe('3 local values · 1 linked file');
    expect(envCountsLabel({ variableCount: 0 })).toBe('0 local values · 0 linked files');
  });

  it('shows the counts in the environment list', async () => {
    installFakes();
    renderAt('/p/1/environment');
    expect(await screen.findByText('1 local value · 2 linked files')).toBeInTheDocument();
    // Dev and QA link only .env; the selected Dev's header repeats its counts.
    expect(screen.getAllByText(/^1 local value · 1 linked file/).length).toBeGreaterThanOrEqual(2);
  });
});
