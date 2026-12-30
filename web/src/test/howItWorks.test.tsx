import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { installFakes, renderAt } from './fixtures';

const BASE = 'https://devtakeoff.example.net';
const SHA = 'a'.repeat(64);

const hostedInfo = {
  mode: 'hosted',
  version: 'abc123def456',
  executionEnabled: false,
  allowedRoots: ['/demo'],
  install: {
    available: true,
    baseUrl: BASE,
    unixCommand: `curl -fsSL ${BASE}/install.sh | sh`,
    windowsCommand: `irm ${BASE}/install.ps1 | iex`,
    downloads: [
      { os: 'linux', arch: 'amd64', file: 'devtakeoff_linux_amd64', size: 19_000_000, sha256: SHA, url: `${BASE}/download/devtakeoff_linux_amd64` },
      { os: 'darwin', arch: 'arm64', file: 'devtakeoff_darwin_arm64', size: 18_000_000, sha256: SHA, url: `${BASE}/download/devtakeoff_darwin_arm64` },
      { os: 'windows', arch: 'amd64', file: 'devtakeoff_windows_amd64.exe', size: 19_500_000, sha256: SHA, url: `${BASE}/download/devtakeoff_windows_amd64.exe` },
    ],
    repoUrl: 'https://git.example.com/DevTakeoff.git',
    version: 'abc123def456',
  },
};

const localInfo = {
  mode: 'local',
  version: '1.0.0',
  executionEnabled: true,
  allowedRoots: [],
  install: { available: false, baseUrl: null, unixCommand: null, windowsCommand: null, downloads: [], repoUrl: null, version: '1.0.0' },
};

afterEach(() => vi.unstubAllGlobals());

describe('How it works page', () => {
  it('shows the install commands and downloads from /api/info', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    renderAt('/how-it-works');
    // In the macOS · Linux tab and again under Update.
    expect(await screen.findAllByText(hostedInfo.install.unixCommand)).toHaveLength(2);
    expect(screen.getByRole('heading', { name: 'What DevTakeoff does' })).toBeInTheDocument();
    expect(screen.getByText(/Later layers win: Shell < Files < Local/)).toBeInTheDocument();

    // Numbered steps, with the start command in its own block.
    expect(screen.getByText('1. Install DevTakeoff')).toBeInTheDocument();
    expect(screen.getByText('DEVTAKEOFF_DATA_DIR=~/devtakeoff-demo ~/.local/bin/devtakeoff')).toBeInTheDocument();
    expect(screen.getByText('5. Stop DevTakeoff')).toBeInTheDocument();

    // Windows tab shows the PowerShell one-liner.
    await userEvent.setup().click(screen.getByRole('tab', { name: 'Windows' }));
    expect(await screen.findByText(hostedInfo.install.windowsCommand)).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: 'From source' })).toBeInTheDocument();

    // Downloads table: one row per binary with a download link and the checksum to copy.
    const link = screen.getByRole('link', { name: 'Download devtakeoff_linux_amd64' });
    expect(link).toHaveAttribute('href', `${BASE}/download/devtakeoff_linux_amd64`);
    expect(link).toHaveAttribute('download', 'devtakeoff_linux_amd64');
    expect(screen.getByRole('button', { name: 'Copy SHA-256 of devtakeoff_windows_amd64.exe' })).toBeInTheDocument();
    expect(screen.getByText('Apple silicon (arm64)')).toBeInTheDocument();
    expect(screen.getByText(/stops if the checksum doesn't match/)).toBeInTheDocument();
  });

  it('local mode: already running, shows the build-from-source steps', async () => {
    installFakes([[/\/api\/info$/, localInfo]]);
    renderAt('/how-it-works');
    expect(await screen.findByText("You're already running DevTakeoff")).toBeInTheDocument();
    expect(screen.getByText(/git clone <repository URL> DevTakeoff/)).toBeInTheDocument();
    expect(screen.getByText('cd DevTakeoff')).toBeInTheDocument();
    expect(screen.getByText('./bin/devtakeoff')).toBeInTheDocument();
    expect(screen.getByText('//npm.therixai.com/:_authToken=<token>')).toBeInTheDocument();
    expect(screen.getByText('Go 1.23 or later')).toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Windows' })).not.toBeInTheDocument();
    // No hosted banner in local mode.
    expect(screen.queryByRole('link', { name: 'Install on your laptop' })).not.toBeInTheDocument();
  });

  it('hosted demo has no banner; the sidebar links to the install guide page', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    renderAt('/');
    expect(await screen.findByRole('link', { name: 'How it works' })).toHaveAttribute('href', '/how-it-works');
    expect(screen.queryByText(/services can't be started here/)).not.toBeInTheDocument();
  });

  it('scrolls to the anchor in the URL', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    const scrolled: string[] = [];
    const original = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this.id);
    };
    try {
      renderAt('/how-it-works#install');
      const section = await waitFor(() => {
        const el = document.getElementById('install');
        if (!el) throw new Error('no #install');
        return el;
      });
      expect(within(section).getByRole('heading', { name: 'Install on your laptop' })).toBeInTheDocument();
      await waitFor(() => expect(scrolled).toContain('install'));
      for (const id of ['what-it-does', 'first-run', 'where-values-are-stored', 'update-and-uninstall']) {
        expect(document.getElementById(id)).not.toBeNull();
      }
    } finally {
      Element.prototype.scrollIntoView = original;
    }
  });

  it('empty projects list links to How it works', async () => {
    installFakes([[/\/api\/projects$/, []]]);
    renderAt('/');
    expect(await screen.findByText('Import your first project')).toBeInTheDocument();
    const links = screen.getAllByRole('link', { name: 'How it works' });
    expect(links.length).toBeGreaterThanOrEqual(2); // sidebar + empty state
    links.forEach((l) => expect(l).toHaveAttribute('href', '/how-it-works'));
  });
});
