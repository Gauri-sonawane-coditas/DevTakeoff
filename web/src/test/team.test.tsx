import { MemoryRouter, useLocation } from 'react-router-dom';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { SunsetProvider } from '@coditas-ai/sunset-ui';
import { installFakes, renderAt, respond } from './fixtures';
import { goTo } from '../lib/navigate';
import { LoginPage, authErrorMessage } from '../pages/LoginPage';
import { AppProvider, HOSTED_REASON, TEAM_REASON, useApp, useExecutionGuard, useReadOnlyGuard } from '../state/app';
import { setCookieSession } from '../api/client';

vi.mock('../lib/navigate', () => ({ goTo: vi.fn() }));

const teamInfo = (over: Record<string, unknown> = {}) => ({
  mode: 'team',
  version: '0.1.0',
  executionEnabled: false,
  allowedRoots: [],
  canClone: true,
  canUpload: true,
  cloneHosts: ['github.com', 'gitlab.com'],
  secretsDisabled: true,
  maxProjects: 10,
  ...over,
});
const INFO: [RegExp, unknown] = [/\/api\/info$/, teamInfo()];
const ME: [RegExp, unknown] = [/\/api\/me$/, { email: 'asha@coditas.com', name: 'Asha Rao', picture: '' }];
const NO_SESSION: [RegExp, unknown] = [/\/api\/me$/, respond(401, { error: { code: 'UNAUTHENTICATED', message: 'Sign in required', hint: 'Sign in with your Coditas account.' } })];
const LOCAL_INFO: [RegExp, unknown] = [/\/api\/info$/, { mode: 'local', version: '0.1.0', executionEnabled: true, allowedRoots: [] }];
const REPO = { url: 'https://github.com/coditas/sample-shop', ref: 'main', syncedAt: '2026-01-02T00:00:00Z' };
const PROJECT = { id: 1, name: 'sample-shop', path: '/srv/users/x/sample-shop', createdAt: '2026-01-01T00:00:00Z', analyzedAt: '2026-01-01T00:00:00Z', stale: false, stack: [], activeProfileId: 1, repo: REPO };
const DETAIL = { ...PROJECT, stale: false, configFiles: [], summary: { services: 1, running: 0, variables: 3, missing: 0, errors: 0, warnings: 0 } };

const calls = (fetchMock: ReturnType<typeof installFakes>, match: (url: string, init?: RequestInit) => boolean) =>
  fetchMock.mock.calls.filter(([u, i]) => match(String(u), i as RequestInit | undefined));

beforeEach(() => {
  vi.mocked(goTo).mockClear();
});
afterEach(() => {
  setCookieSession(false);
  vi.unstubAllGlobals();
});

describe('team mode login', () => {
  it('shows the login page on 401 and fetches no projects until signed in', async () => {
    const fetchMock = installFakes([INFO, NO_SESSION]);
    renderAt('/');
    expect(await screen.findByText(/Sign in with your Coditas account to see your own projects/)).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Projects' })).not.toBeInTheDocument();
    expect(calls(fetchMock, (u) => u.endsWith('/api/projects'))).toHaveLength(0);
    await userEvent.click(screen.getByRole('button', { name: 'Sign in with Coditas' }));
    expect(goTo).toHaveBeenCalledWith('/auth/login');
  });

  it('sends the session cookie, not a bearer token', async () => {
    const fetchMock = installFakes([INFO, ME]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const me = calls(fetchMock, (u) => u.endsWith('/api/me'))[0];
    expect((me[1] as RequestInit).credentials).toBe('same-origin');
    expect((me[1]!.headers as Record<string, string>).Authorization).toBeUndefined();
  });

  it('opens a project link directly: no project request before the session is confirmed', async () => {
    const fetchMock = installFakes([INFO, ME]);
    renderAt('/p/1');
    await waitFor(() => expect(calls(fetchMock, (u) => /\/api\/projects\/1$/.test(u)).length).toBeGreaterThan(0));
    const urls = fetchMock.mock.calls.map(([u]) => String(u));
    const firstProject = urls.findIndex((u) => u.includes('/api/projects'));
    expect(firstProject).toBeGreaterThan(urls.findIndex((u) => u.endsWith('/api/me')));
    for (const [, init] of calls(fetchMock, (u) => u.includes('/api/projects'))) expect((init as RequestInit).credentials).toBe('same-origin');
    expect(screen.queryByText(/link printed in your terminal/)).not.toBeInTheDocument();
  });

  it('goes back to the login page when the session expires mid-use', async () => {
    installFakes([INFO, ME, [/\/api\/projects$/, respond(401, { error: { code: 'UNAUTHENTICATED', message: 'Sign in required' } })]]);
    renderAt('/');
    expect(await screen.findByRole('button', { name: 'Sign in with Coditas' })).toBeInTheDocument();
  });

  it('does not show the login page in hosted or local mode', async () => {
    installFakes();
    const view = renderAt('/');
    await screen.findAllByText('sample-shop');
    expect(screen.queryByRole('button', { name: 'Sign in with Coditas' })).not.toBeInTheDocument();
    view.unmount();
    vi.unstubAllGlobals();

    // Local mode with no token: the terminal-link screen, never the sign-in page.
    const unauth = respond(401, { error: { code: 'UNAUTHENTICATED', message: 'x' } });
    const fetchMock = installFakes([LOCAL_INFO, [/\/api\/projects$/, unauth], [/\/api\/info$/, unauth]]);
    renderAt('/');
    expect(await screen.findByText('Open DevTakeoff from the link printed in your terminal')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sign in with Coditas' })).not.toBeInTheDocument();
    expect(calls(fetchMock, (u) => u.endsWith('/api/me'))).toHaveLength(0);
  });

  it('shows a friendly message for ?auth_error and strips the param', async () => {
    let search = '';
    const Probe = () => {
      search = useLocation().search;
      return null;
    };
    render(
      <MemoryRouter initialEntries={['/?auth_error=domain']}>
        <SunsetProvider>
          <LoginPage />
          <Probe />
        </SunsetProvider>
      </MemoryRouter>,
    );
    expect(screen.getByText('Only @coditas.com accounts can sign in.')).toBeInTheDocument();
    await waitFor(() => expect(search).toBe(''));
    // The message outlives the stripped param.
    expect(screen.getByText('Only @coditas.com accounts can sign in.')).toBeInTheDocument();
  });

  it('maps every auth_error code, with a generic fallback', () => {
    for (const code of ['denied', 'domain', 'expired', 'failed']) expect(authErrorMessage(code).title).toBeTruthy();
    expect(authErrorMessage('something-new')).toEqual(authErrorMessage('failed'));
  });

  it('renders the auth_error on the login page of the app', async () => {
    installFakes([INFO, NO_SESSION]);
    renderAt('/?auth_error=denied');
    expect(await screen.findByText('Sign-in was cancelled.')).toBeInTheDocument();
  });
});

describe('team mode shell', () => {
  it('shows the signed-in person and signs out', async () => {
    const fetchMock = installFakes([INFO, ME, [/\/auth\/logout$/, respond(204)]]);
    renderAt('/');
    const card = await screen.findByRole('button', { name: /Account: Asha Rao/ });
    expect(within(card).getByText('asha@coditas.com')).toBeInTheDocument();
    await userEvent.click(card);
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Sign out' }));
    await waitFor(() => expect(goTo).toHaveBeenCalledWith('/'));
    const [, init] = calls(fetchMock, (u) => u.endsWith('/auth/logout'))[0];
    expect(init!.method).toBe('POST');
    expect((init!.headers as Record<string, string>)['X-DevTakeoff']).toBe('1');
  });

  it('has no hosted-demo banner or badge and no local token sign-out in settings', async () => {
    installFakes([INFO, ME, [/\/api\/projects$/, [PROJECT]], [/\/api\/projects\/1$/, DETAIL]]);
    renderAt('/p/1/settings');
    expect(await screen.findByText('Team (shared server)')).toBeInTheDocument();
    expect(screen.queryByText(/Hosted demo/)).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Install on your laptop' })).not.toBeInTheDocument();
    // The only "Sign out" is the account menu (closed), never the token card.
    expect(screen.queryByText('Session')).not.toBeInTheDocument();
    expect(screen.getByText(/also deletes the downloaded copy/)).toBeInTheDocument();
  });
});

describe('team mode guards', () => {
  function Guards() {
    const { secretsDisabled, me } = useApp();
    return (
      <div>
        <span>exec:{useExecutionGuard() ?? 'allowed'}</span>
        <span>readonly:{useReadOnlyGuard() ?? 'no'}</span>
        <span>secrets:{String(secretsDisabled)}</span>
        <span>me:{me?.email ?? 'none'}</span>
      </div>
    );
  }
  const show = () =>
    render(
      <SunsetProvider>
        <AppProvider>
          <Guards />
        </AppProvider>
      </SunsetProvider>,
    );

  it('is not read-only, explains why services cannot start, and follows info.secretsDisabled', async () => {
    installFakes([[/\/api\/info$/, teamInfo({ secretsDisabled: false })], ME]);
    show();
    expect(await screen.findByText(`exec:${TEAM_REASON}`)).toBeInTheDocument();
    expect(screen.getByText('readonly:no')).toBeInTheDocument();
    expect(screen.getByText('secrets:false')).toBeInTheDocument();
    expect(TEAM_REASON).toBe("Services can't be started on the shared server — run DevTakeoff on your laptop to launch them.");
  });

  it('keeps secrets disabled when the server says so', async () => {
    installFakes([INFO, ME]);
    show();
    expect(await screen.findByText('secrets:true')).toBeInTheDocument();
  });

  it('falls back to hosted-only secret blocking when the server omits secretsDisabled (older servers)', async () => {
    installFakes([[/\/api\/info$/, { mode: 'hosted', version: '1', executionEnabled: false, allowedRoots: [] }]]);
    const view = show();
    expect(await screen.findByText(`exec:${HOSTED_REASON}`)).toBeInTheDocument();
    expect(screen.getByText(/readonly:Read-only demo/)).toBeInTheDocument();
    expect(screen.getByText('secrets:true')).toBeInTheDocument();
    view.unmount();
    vi.unstubAllGlobals();
    installFakes([LOCAL_INFO]);
    show();
    expect(await screen.findByText('secrets:false')).toBeInTheDocument();
  });

  it('lets people edit their own projects (settings Save is not read-only)', async () => {
    installFakes([INFO, ME, [/\/api\/projects$/, [PROJECT]], [/\/api\/projects\/1$/, DETAIL]]);
    renderAt('/p/1/settings');
    await screen.findByText('Team (shared server)');
    const remove = await screen.findByRole('button', { name: 'Remove from DevTakeoff' });
    expect(remove).not.toHaveAttribute('aria-disabled', 'true');
  });

  it('shows the secret switch only when the server allows secrets', async () => {
    const vars = [{ id: 1, name: 'SIGNING_SALT', usages: [], sources: [], methods: ['os.Getenv'], hasDefault: false, exampleValue: null, secret: true, required: 'unknown', status: 'ok' }];
    installFakes([[/\/api\/info$/, teamInfo({ secretsDisabled: false })], ME, [/\/variables$/, vars]]);
    renderAt('/p/1/environment?tab=discovered');
    expect(await screen.findByText('SIGNING_SALT')).toBeInTheDocument();
    expect(screen.getAllByRole('switch').length).toBeGreaterThan(0);
    expect(screen.queryByText(/Secrets aren't stored on the shared server/)).not.toBeInTheDocument();
  });
});

describe('add project by cloning', () => {
  const user = () => userEvent.setup();

  /** "Add project" asks where to read from; these tests take the git route. */
  const openGitDialog = async () => {
    await user().click(screen.getByRole('button', { name: 'Add project' }));
    await user().click(await screen.findByRole('button', { name: 'Download from git' }));
    return screen.findByRole('dialog', { name: 'Add project from git' });
  };

  it('clones a repository and opens the project', async () => {
    const fetchMock = installFakes([INFO, ME, [/\/api\/projects\/clone$/, { ...PROJECT, name: 'cloned-repo' }]]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    expect(screen.getByText('1 of 10 projects')).toBeInTheDocument();
    const dialog = await openGitDialog();
    expect(within(dialog).getByText(/github\.com, gitlab\.com/)).toBeInTheDocument();
    expect(within(dialog).getByText('Only needed for private repositories. Used once to download the code — never stored.')).toBeInTheDocument();
    const token = within(dialog).getByLabelText('Access token (optional)');
    expect(token).toHaveAttribute('type', 'password');
    await user().type(within(dialog).getByLabelText('Repository URL'), 'https://github.com/coditas/sample-shop');
    await user().type(within(dialog).getByLabelText('Branch or tag (optional)'), 'main');
    await user().type(token, 'ghp_secret');
    await user().click(within(dialog).getByRole('button', { name: 'Add and analyze' }));
    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/clone'))).toHaveLength(1));
    const [, init] = calls(fetchMock, (u) => u.endsWith('/api/projects/clone'))[0];
    expect(init!.method).toBe('POST');
    expect(JSON.parse(String(init!.body))).toEqual({ url: 'https://github.com/coditas/sample-shop', ref: 'main', token: 'ghp_secret' });
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Add project from git' })).not.toBeInTheDocument());
    // Reloaded the list, then navigated to the new project.
    expect(calls(fetchMock, (u) => u.endsWith('/api/projects')).length).toBeGreaterThanOrEqual(2);
    expect(await screen.findByText('Detected stack')).toBeInTheDocument();
  });

  it.each([
    ['GIT_HOST_NOT_ALLOWED', 400, "That Git host isn't allowed on this server.", 'Allowed hosts: github.com, gitlab.com.'],
    ['PROJECT_LIMIT', 403, "You've reached your limit (10 projects).", 'Remove a project you no longer need, then try again.'],
    ['CLONE_BUSY', 429, 'Another download is already running.', 'Wait a minute, then try again.'],
    ['CLONE_FAILED', 422, "Couldn't download the repository.", 'Repository not found or the token cannot read it.'],
    ['GIT_UNAVAILABLE', 503, "The server can't download repositories right now.", undefined],
    ['ALREADY_EXISTS', 409, 'You already added this repository.', undefined],
  ])('explains %s', async (code, status, message, hint) => {
    installFakes([INFO, ME, [/\/api\/projects\/clone$/, respond(status as number, { error: { code, message: 'raw server text', hint: 'Repository not found or the token cannot read it.' } })]]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openGitDialog();
    await user().type(within(dialog).getByLabelText('Repository URL'), 'https://github.com/x/y');
    await user().click(within(dialog).getByRole('button', { name: 'Add and analyze' }));
    expect(await within(dialog).findByText(message as string)).toBeInTheDocument();
    if (hint) expect(within(dialog).getByText(hint)).toBeInTheDocument();
    // The form is usable again.
    expect(within(dialog).getByLabelText('Repository URL')).toBeEnabled();
  });

  it('disables the form and shows progress while the clone runs', async () => {
    let finish: (r: Response) => void = () => {};
    const fetchMock = installFakes([INFO, ME]);
    const base = fetchMock.getMockImplementation()!;
    fetchMock.mockImplementation(async (url: string, init?: RequestInit) =>
      url.endsWith('/api/projects/clone') ? new Promise<Response>((res) => (finish = res)) : base(url, init),
    );
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openGitDialog();
    await user().type(within(dialog).getByLabelText('Repository URL'), 'https://github.com/x/y');
    await user().click(within(dialog).getByRole('button', { name: 'Add and analyze' }));
    expect(await within(dialog).findByText('Downloading and analyzing…')).toBeInTheDocument();
    expect(within(dialog).getByLabelText('Repository URL')).toBeDisabled();
    expect(within(dialog).getByLabelText('Access token (optional)')).toBeDisabled();
    finish(new Response(JSON.stringify({ ...PROJECT, name: 'x' }), { status: 201 }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Add project from git' })).not.toBeInTheDocument());
  });

  it('blocks adding at the project limit', async () => {
    installFakes([[/\/api\/info$/, teamInfo({ maxProjects: 1 })], ME]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    await waitFor(() => expect(screen.getByRole('button', { name: 'Add project' })).toHaveAttribute('aria-disabled', 'true'));
  });

  it('keeps the folder import in local mode', async () => {
    installFakes([LOCAL_INFO]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    await user().click(screen.getByRole('button', { name: 'Import project' }));
    expect(await screen.findByRole('dialog', { name: 'Import project' })).toBeInTheDocument();
  });
});

describe('cloned projects', () => {
  it('shows the repository on the project card instead of a server path', async () => {
    installFakes([INFO, ME, [/\/api\/projects$/, [PROJECT]]]);
    renderAt('/');
    expect(await screen.findByText(/github\.com\/coditas\/sample-shop · main · synced/)).toBeInTheDocument();
    expect(screen.queryByText('/srv/users/x/sample-shop')).not.toBeInTheDocument();
  });

  it('syncs from git with an optional token, then reloads the project', async () => {
    const fetchMock = installFakes([INFO, ME, [/\/api\/projects$/, [PROJECT]], [/\/api\/projects\/1$/, DETAIL], [/\/api\/projects\/1\/sync$/, PROJECT]]);
    renderAt('/p/1/settings');
    expect(await screen.findByText('Source')).toBeInTheDocument();
    await userEvent.click(await screen.findByRole('button', { name: 'Sync from git' }));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText('Only needed for private repositories. Used once to download the code — never stored.')).toBeInTheDocument();
    await userEvent.type(within(dialog).getByLabelText('Access token (optional)'), 'glpat-abc');
    const before = calls(fetchMock, (u) => u.endsWith('/api/projects/1')).length;
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sync from git' }));
    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/1/sync'))).toHaveLength(1));
    const [, init] = calls(fetchMock, (u) => u.endsWith('/api/projects/1/sync'))[0];
    expect(init!.method).toBe('POST');
    expect(JSON.parse(String(init!.body))).toEqual({ token: 'glpat-abc' });
    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/1')).length).toBeGreaterThan(before));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
  });

  it('shows a friendly error when the sync fails', async () => {
    installFakes([INFO, ME, [/\/api\/projects$/, [PROJECT]], [/\/api\/projects\/1$/, DETAIL], [/\/api\/projects\/1\/sync$/, respond(429, { error: { code: 'CLONE_BUSY', message: 'busy' } })]]);
    renderAt('/p/1/settings');
    await userEvent.click(await screen.findByRole('button', { name: 'Sync from git' }));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Sync from git' }));
    expect(await within(dialog).findByText(/Another download is already running/)).toBeInTheDocument();
  });

  it('has no sync action for folder projects', async () => {
    installFakes([INFO, ME, [/\/api\/projects\/1$/, { ...DETAIL, repo: null }]]);
    renderAt('/p/1/settings');
    await screen.findByText('Team (shared server)');
    expect(screen.queryByRole('button', { name: 'Sync from git' })).not.toBeInTheDocument();
  });
});

describe('add project by scanning a folder on this computer', () => {
  const user = () => userEvent.setup();
  const file = (rel: string, content: string) => {
    const f = new File([content], rel.split('/').pop()!);
    Object.defineProperty(f, 'webkitRelativePath', { value: rel });
    return f;
  };
  const SHOP = () => [
    file('my-shop/go.mod', 'module example.com/shop\n'),
    file('my-shop/cmd/api/main.go', 'package main\n'),
    file('my-shop/.env', 'API_PORT=8081\nDB_PASSWORD=hunter2-very-secret\n'),
    file('my-shop/.env.uat', 'API_TOKEN=uat-token-secret\n'),
    file('my-shop/node_modules/x/package.json', '{}'),
    file('my-shop/docs/logo.png', 'png'),
  ];
  const UPLOADED = { ...PROJECT, id: 2, name: 'my-shop', repo: null, upload: { folder: 'my-shop', scannedAt: '2026-01-03T00:00:00Z' } };

  const openScanDialog = async () => {
    await user().click(await screen.findByRole('button', { name: 'Add project' }));
    expect(await screen.findByText(/Recommended\. Finds your \.env files even if you never pushed them to git/)).toBeInTheDocument();
    await user().click(screen.getByRole('button', { name: 'Scan a folder on my computer' }));
    return screen.findByRole('dialog', { name: 'Scan a folder on my computer' });
  };

  it('reads the folder, removes secrets in the browser and uploads only project files', async () => {
    const fetchMock = installFakes([INFO, ME, [/\/api\/projects\/upload$/, UPLOADED]]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openScanDialog();
    expect(within(dialog).getByRole('button', { name: 'Add and analyze' })).toBeDisabled();

    await user().upload(within(dialog).getByTestId('folder-input'), SHOP());
    expect(await within(dialog).findByText('Found 4 files to analyze (1 Go source).')).toBeInTheDocument();
    expect(within(dialog).getByText('.env, .env.uat')).toBeInTheDocument();
    expect(within(dialog).getByText(/2 secret values \(passwords, tokens, keys\) removed in your browser — they never leave your computer/)).toBeInTheDocument();
    await user().click(within(dialog).getByRole('button', { name: 'Add and analyze' }));

    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/upload'))).toHaveLength(1));
    const [, init] = calls(fetchMock, (u) => u.endsWith('/api/projects/upload'))[0];
    expect(init!.method).toBe('POST');
    const body = JSON.parse(String(init!.body)) as { folder: string; files: { path: string; content: string }[] };
    expect(body.folder).toBe('my-shop');
    expect(body.files.map((f) => f.path).sort()).toEqual(['.env', '.env.uat', 'cmd/api/main.go', 'go.mod']);
    expect(String(init!.body)).not.toContain('hunter2-very-secret');
    expect(String(init!.body)).not.toContain('uat-token-secret');
    expect(body.files.find((f) => f.path === '.env')!.content).toBe('API_PORT=8081\nDB_PASSWORD=\n');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Scan a folder on my computer' })).not.toBeInTheDocument());
  });

  it('sends values as they are when the admins allow secrets', async () => {
    const fetchMock = installFakes([[/\/api\/info$/, teamInfo({ secretsDisabled: false })], ME, [/\/api\/projects\/upload$/, UPLOADED]]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openScanDialog();
    await user().upload(within(dialog).getByTestId('folder-input'), SHOP());
    expect(await within(dialog).findByText(/Your admins allow secrets on this server, so values are sent as they are/)).toBeInTheDocument();
    await user().click(within(dialog).getByRole('button', { name: 'Add and analyze' }));
    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/upload'))).toHaveLength(1));
    expect(String(calls(fetchMock, (u) => u.endsWith('/api/projects/upload'))[0][1]!.body)).toContain('hunter2-very-secret');
  });

  it('says so when the folder has nothing to scan', async () => {
    const fetchMock = installFakes([INFO, ME]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openScanDialog();
    await user().upload(within(dialog).getByTestId('folder-input'), [file('docs/readme.md', '# hi')]);
    expect(await within(dialog).findByText('No project files were found in that folder.')).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Add and analyze' })).toBeDisabled();
    expect(calls(fetchMock, (u) => u.endsWith('/api/projects/upload'))).toHaveLength(0);
  });

  it.each([
    ['ALREADY_EXISTS', 409, 'You already added a folder with this name.', 'Open it from your projects and use "Scan folder again" to update it.'],
    ['PROJECT_LIMIT', 403, "You've reached your limit (10 projects).", 'Remove a project you no longer need, then try again.'],
    ['UPLOAD_BUSY', 429, 'Another scan is already running.', 'Wait a minute, then try again.'],
  ])('explains %s', async (code, status, message, hint) => {
    installFakes([INFO, ME, [/\/api\/projects\/upload$/, respond(status as number, { error: { code, message: 'raw server text' } })]]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    const dialog = await openScanDialog();
    await user().upload(within(dialog).getByTestId('folder-input'), SHOP());
    await user().click(await within(dialog).findByRole('button', { name: 'Add and analyze' }));
    expect(await within(dialog).findByText(message as string)).toBeInTheDocument();
    expect(within(dialog).getByText(hint as string)).toBeInTheDocument();
    expect(within(dialog).getByRole('button', { name: 'Add and analyze' })).toBeEnabled();
  });

  it('shows the scanned folder on the project card and scans it again from settings', async () => {
    const detail = { ...DETAIL, id: 2, name: 'my-shop', repo: null, upload: UPLOADED.upload };
    const fetchMock = installFakes([INFO, ME, [/\/api\/projects$/, [UPLOADED]], [/\/api\/projects\/2$/, detail], [/\/api\/projects\/2\/rescan$/, UPLOADED]]);
    const view = renderAt('/');
    expect(await screen.findByText(/my-shop · scanned from your computer/)).toBeInTheDocument();
    expect(screen.queryByText('/srv/users/x/sample-shop')).not.toBeInTheDocument();
    view.unmount();

    renderAt('/p/2/settings');
    expect(await screen.findByText(/This project is a copy of a folder on your computer/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Sync from git' })).not.toBeInTheDocument();
    await user().click(await screen.findByRole('button', { name: 'Scan folder again' }));
    const dialog = await screen.findByRole('dialog', { name: 'Scan folder again' });
    expect(within(dialog).queryByLabelText('Display name (optional)')).not.toBeInTheDocument();
    await user().upload(within(dialog).getByTestId('folder-input'), SHOP());
    await user().click(await within(dialog).findByRole('button', { name: 'Replace and analyze' }));
    await waitFor(() => expect(calls(fetchMock, (u) => u.endsWith('/api/projects/2/rescan'))).toHaveLength(1));
    const [, init] = calls(fetchMock, (u) => u.endsWith('/api/projects/2/rescan'))[0];
    expect(init!.method).toBe('POST');
    expect(String(init!.body)).not.toContain('hunter2-very-secret');
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Scan folder again' })).not.toBeInTheDocument());
  });

  it('goes straight to git on a server that cannot scan folders', async () => {
    installFakes([[/\/api\/info$/, teamInfo({ canUpload: false })], ME]);
    renderAt('/');
    await screen.findAllByText('sample-shop');
    await user().click(screen.getByRole('button', { name: 'Add project' }));
    expect(await screen.findByRole('dialog', { name: 'Add project from git' })).toBeInTheDocument();
  });
});
