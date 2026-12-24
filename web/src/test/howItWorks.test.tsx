import { screen, waitFor, within } from '@testing-library/react';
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

afterEach(() => vi.unstubAllGlobals());

describe('How it works page', () => {
  it('explains what DevTakeoff does and where values are stored, with no setup guide', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    renderAt('/how-it-works');
    expect(await screen.findByRole('heading', { name: 'What DevTakeoff does' })).toBeInTheDocument();
    expect(screen.getByText(/Later layers win: Shell < Files < Local/)).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Where your values are stored' })).toBeInTheDocument();
    // The install / first run / update sections are gone.
    expect(screen.queryByText(hostedInfo.install.unixCommand)).not.toBeInTheDocument();
    expect(screen.queryByRole('tab', { name: 'Windows' })).not.toBeInTheDocument();
    for (const name of ['Install on your laptop', 'First run', 'Update and uninstall']) {
      expect(screen.queryByRole('heading', { name })).not.toBeInTheDocument();
    }
  });

  it('hosted demo has no banner; the sidebar links to How it works', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    renderAt('/');
    expect(await screen.findByRole('link', { name: 'How it works' })).toHaveAttribute('href', '/how-it-works');
    expect(screen.queryByRole('link', { name: 'Install on your laptop' })).not.toBeInTheDocument();
  });

  it('scrolls to the anchor in the URL', async () => {
    installFakes([[/\/api\/info$/, hostedInfo]]);
    const scrolled: string[] = [];
    const original = Element.prototype.scrollIntoView;
    Element.prototype.scrollIntoView = function (this: Element) {
      scrolled.push(this.id);
    };
    try {
      renderAt('/how-it-works#where-values-are-stored');
      const section = await waitFor(() => {
        const el = document.getElementById('where-values-are-stored');
        if (!el) throw new Error('no section');
        return el;
      });
      expect(within(section).getByRole('heading', { name: 'Where your values are stored' })).toBeInTheDocument();
      await waitFor(() => expect(scrolled).toContain('where-values-are-stored'));
      expect(document.getElementById('what-it-does')).not.toBeNull();
      expect(document.getElementById('install')).toBeNull();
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
