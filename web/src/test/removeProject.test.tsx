import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { installFakes, renderAt, respond } from './fixtures';

const project = (id: number, name: string) => ({ id, name, path: `/code/${name}`, createdAt: '2026-01-01T00:00:00Z', analyzedAt: '2026-01-01T00:00:00Z', stale: false, stack: [], activeProfileId: 1 });
const INFO: [RegExp, unknown] = [/\/api\/info$/, { mode: 'local', version: '0.1.0', executionEnabled: true, allowedRoots: [] }];
const PROJECTS: [RegExp, unknown] = [/\/api\/projects$/, [project(1, 'shop'), project(2, 'billing')]];

afterEach(() => vi.unstubAllGlobals());

const deletes = (mock: ReturnType<typeof installFakes>) => mock.mock.calls.filter(([, init]) => init?.method === 'DELETE').map(([url]) => url);

async function openRemove(name: string) {
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: `Remove ${name}` }));
  return { user, dialog: await screen.findByRole('alertdialog', { name: `Remove ${name} from DevTakeoff?` }) };
}

describe('removing a project from the projects list', () => {
  it('asks first, stays on the list, and Cancel deletes nothing', async () => {
    const mock = installFakes([INFO, PROJECTS]);
    renderAt('/');
    const { user, dialog } = await openRemove('billing');
    expect(within(dialog).getByText(/Files on disk stay exactly as they are/)).toBeInTheDocument();
    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
    // Still on the list: the card's own link was not followed.
    expect(screen.getByRole('button', { name: 'Remove shop' })).toBeInTheDocument();
    expect(deletes(mock)).toEqual([]);
  });

  it('removes the chosen project and reloads the list', async () => {
    const list = [project(1, 'shop'), project(2, 'billing')];
    const mock = installFakes([INFO, [/\/api\/projects\/2$/, respond(204)], [/\/api\/projects$/, list]]);
    renderAt('/');
    const { user, dialog } = await openRemove('billing');
    list.pop();
    await user.click(within(dialog).getByRole('button', { name: 'Remove' }));
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Remove billing' })).not.toBeInTheDocument());
    expect(screen.getByRole('button', { name: 'Remove shop' })).toBeInTheDocument();
    expect(deletes(mock)).toEqual([expect.stringMatching(/\/api\/projects\/2$/)]);
  });

  it('is blocked in the read-only demo', async () => {
    const mock = installFakes([PROJECTS]);
    renderAt('/');
    const button = await screen.findByRole('button', { name: 'Remove shop' });
    await waitFor(() => expect(button.getAttribute('aria-disabled') === 'true' || (button as HTMLButtonElement).disabled).toBe(true));
    await userEvent.click(button);
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
    expect(deletes(mock)).toEqual([]);
  });
});
