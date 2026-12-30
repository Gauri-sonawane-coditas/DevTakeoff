import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { installFakes, renderAt, respond, svc } from './fixtures';

const make = (id: number, name: string, extra = {}) => ({ ...svc, id, name, port: 8080 + id, commandHash: `hash-${id}`, ...extra });
const orders = make(1, 'orders');
const gateway = make(2, 'gateway');
const notifier = make(3, 'notifier', { commandApproved: true });
const legacy = make(4, 'legacy');
type Svc = ReturnType<typeof make>;

/** `list` is read on every request, so a test can change what the server returns. */
function setup(list: Svc[], extra: [RegExp, unknown][] = []) {
  return installFakes([
    ...extra,
    [/\/api\/info$/, { mode: 'local', version: '0.1.0', executionEnabled: true, allowedRoots: [] }],
    [/\/services$/, list],
    [/\/effective-config$/, { profileId: 1, envKey: 'dev', services: list.map((s) => ({ ...s, overridden: [], enabled: s.name !== 'legacy' })), dependencies: [] }],
    [/\/validation/, { profileId: 1, errors: 0, warnings: 0, canLaunch: true, issues: [] }],
    [/\/services\/plan/, { order: list.map((s) => s.name), issues: [], launchEnv: {} }],
    ...list.map((s): [RegExp, unknown] => [new RegExp(`/services/${s.id}/approve$`), { ...s, commandApproved: true }]),
  ]);
}

async function openDialog() {
  renderAt('/p/1/services');
  await screen.findByText('orders');
  let start: HTMLElement | undefined;
  await waitFor(() => {
    start = screen.getAllByRole('button', { name: 'Start all' }).find((b) => b.getAttribute('aria-disabled') !== 'true');
    expect(start).toBeDefined();
  });
  fireEvent.click(start!);
  const dialog = await screen.findByRole('dialog');
  await within(dialog).findByText('No validation, port or dependency issues.');
  return dialog;
}

const approvals = (mock: ReturnType<typeof installFakes>) =>
  mock.mock.calls.filter(([u]) => String(u).endsWith('/approve')).map(([u, i]) => [String(u).match(/services\/(\d+)/)![1], JSON.parse(String(i!.body))]);

afterEach(() => vi.unstubAllGlobals());

describe('approve all in the start dialog', () => {
  it('approves each enabled, unapproved command with its own hash and starts nothing', async () => {
    const mock = setup([orders, gateway, notifier, legacy]);
    const dialog = await openDialog();
    expect(within(dialog).getByRole('button', { name: 'Start all' })).toBeDisabled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve all (2)' }));
    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Start all' })).toBeEnabled());
    expect(approvals(mock)).toEqual([
      ['1', { approved: true, profileId: 1, expectedHash: 'hash-1' }],
      ['2', { approved: true, profileId: 1, expectedHash: 'hash-2' }],
    ]);
    expect(within(dialog).queryByRole('button', { name: /^Approve/ })).not.toBeInTheDocument();
    expect(await screen.findByText('2 commands approved in Dev')).toBeInTheDocument();
    expect(mock.mock.calls.some(([u]) => String(u).endsWith('/start-all'))).toBe(false);
  });

  it('keeps the other approvals and names the service whose command changed', async () => {
    const list = [orders, gateway, notifier];
    const mock = setup(list, [[/\/services\/2\/approve$/, respond(409, { error: { code: 'APPROVAL_STALE', message: 'changed', hint: '' } })]]);
    const dialog = await openDialog();
    // What the server returns once the approvals have been handled.
    list[0] = { ...orders, commandApproved: true };
    list[1] = { ...gateway, commandHash: 'hash-2-new' };
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve all (2)' }));
    expect(await screen.findByText('Changed since shown: gateway')).toBeInTheDocument();
    expect(await screen.findByText('1 command approved in Dev')).toBeInTheDocument();
    expect(await within(dialog).findByText('Approve the command for gateway first.')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Start all' })).toBeDisabled();
    // Reviewing the refreshed command approves the new hash.
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve command' }));
    await waitFor(() => expect(approvals(mock).at(-1)).toEqual(['2', { approved: true, profileId: 1, expectedHash: 'hash-2-new' }]));
  });

  it('is not offered when only one command needs approval', async () => {
    setup([orders, notifier, legacy]);
    const dialog = await openDialog();
    expect(within(dialog).getByRole('button', { name: 'Approve command' })).toBeInTheDocument();
    expect(within(dialog).queryByRole('button', { name: /Approve all/ })).not.toBeInTheDocument();
  });
});
