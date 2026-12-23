import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { installFakes, renderAt, svc } from './fixtures';

const localInfo: [RegExp, unknown] = [/\/api\/info$/, { mode: 'local', version: '0.1.0', executionEnabled: true, allowedRoots: [] }];
const approvedSvc = { ...svc, commandApproved: false, commandHash: 'hash-1' };

afterEach(() => vi.unstubAllGlobals());

describe('start confirmation (local mode)', () => {
  it('shows the exec-risk block and masked secret launch values, and approves with expectedHash + profileId', async () => {
    const fetchMock = installFakes([
      localInfo,
      [/\/services$/, [approvedSvc]],
      [/\/profiles\/\d+\/effective-config$/, { profileId: 1, envKey: 'dev', services: [{ ...approvedSvc, overridden: [], enabled: true }], dependencies: [] }],
      [/\/services\/1\/approve$/, { ...approvedSvc, commandApproved: true }],
      [
        /\/services\/plan/,
        {
          order: ['orders'],
          issues: [{ severity: 'warning', code: 'EXEC_ENV_FROM_FILE', variable: 'LD_PRELOAD', message: 'LD_PRELOAD comes from .env', hint: 'Trust check' }],
          launchEnv: {
            orders: [
              { name: 'LD_PRELOAD', source: 'file', file: '.env', value: '/tmp/x.so', execRisk: true },
              { name: 'DB_PASSWORD', source: 'local', value: null, execRisk: false },
            ],
          },
        },
      ],
    ]);
    renderAt('/p/1/services');
    await screen.findByText('orders');
    let start: HTMLElement | undefined;
    await waitFor(() => {
      start = screen.getAllByRole('button', { name: 'Start all' }).find((b) => b.getAttribute('aria-disabled') !== 'true');
      expect(start).toBeDefined();
    });
    fireEvent.click(start!);
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText('LD_PRELOAD from .env changes how programs run. Only continue if you trust this file.')).toBeInTheDocument();
    expect(within(dialog).getByText('EXEC_ENV_FROM_FILE')).toBeInTheDocument();
    expect(within(dialog).getByLabelText('Secret value hidden')).toBeInTheDocument();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Approve command' }));
    await waitFor(() => expect(fetchMock.mock.calls.some(([u]) => String(u).endsWith('/services/1/approve'))).toBe(true));
    const call = fetchMock.mock.calls.find(([u]) => String(u).endsWith('/services/1/approve'))!;
    expect(JSON.parse(String(call[1]!.body))).toEqual({ approved: true, profileId: 1, expectedHash: 'hash-1' });
  });
});

describe('discovered variables secret switch', () => {
  const vars = [
    { id: 1, name: 'DB_PASSWORD', usages: [], sources: [], methods: ['os.Getenv'], hasDefault: false, exampleValue: null, secret: true, required: 'unknown', status: 'ok' },
    { id: 2, name: 'SIGNING_SALT', usages: [], sources: [], methods: ['os.Getenv'], hasDefault: false, exampleValue: null, secret: true, required: 'unknown', status: 'ok' },
  ];

  it('is hidden in hosted mode', async () => {
    installFakes([[/\/variables$/, vars]]);
    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByText('SIGNING_SALT')).toBeInTheDocument();
    expect(screen.queryByRole('switch')).not.toBeInTheDocument();
  });

  it('locks secret-looking names and confirms before un-marking', async () => {
    const fetchMock = installFakes([localInfo, [/\/variables$/, vars], [/\/variables\/SIGNING_SALT$/, { ...vars[1], secret: false }]]);
    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByLabelText('DB_PASSWORD is always secret')).toBeDisabled();
    fireEvent.click(screen.getByLabelText('Mark SIGNING_SALT as secret'));
    expect(await screen.findByText('Stop treating SIGNING_SALT as secret?')).toBeInTheDocument();
    expect(fetchMock.mock.calls.some(([u, i]) => String(u).includes('/variables/SIGNING_SALT') && i?.method === 'PATCH')).toBe(false);
    fireEvent.click(screen.getByRole('button', { name: 'Not secret' }));
    await waitFor(() => expect(fetchMock.mock.calls.some(([u, i]) => String(u).includes('/variables/SIGNING_SALT') && i?.method === 'PATCH')).toBe(true));
  });
});
