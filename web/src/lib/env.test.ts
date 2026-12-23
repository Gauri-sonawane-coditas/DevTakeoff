import { slugEnvKey, sortEnvironments, ENV_KEY_RE } from './env';
import { startBlockReason } from '../components/StartConfirmDialog';
import { commandLine, splitArgs } from './format';

describe('environments', () => {
  it('orders Dev, UAT, QA before custom ones', () => {
    const s = sortEnvironments([
      { envKey: 'staging', name: 'Staging' },
      { envKey: 'qa', name: 'QA' },
      { envKey: 'dev', name: 'Dev' },
      { envKey: 'local', name: 'Local' },
      { envKey: 'uat', name: 'UAT' },
    ]);
    expect(s.map((e) => e.envKey)).toEqual(['dev', 'uat', 'qa', 'local', 'staging']);
  });

  it('slugs env keys', () => {
    expect(slugEnvKey('Staging EU')).toBe('staging-eu');
    expect(ENV_KEY_RE.test(slugEnvKey('Pre Prod 2'))).toBe(true);
  });
});

describe('startBlockReason', () => {
  const ok = { profileId: 1, errors: 0, warnings: 0, issues: [], canLaunch: true };
  it('blocks in hosted mode, unapproved, validation errors and plan errors', () => {
    expect(startBlockReason({ execBlocked: 'hosted', loaded: true, targets: [{ name: 'a', commandApproved: true, enabled: true }], report: ok, planIssues: [] })).toBe('hosted');
    expect(startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: false, enabled: true }], report: ok, planIssues: [] })).toMatch(/Approve/);
    expect(startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: true, enabled: true }], report: { ...ok, errors: 2, canLaunch: false }, planIssues: [] })).toMatch(/Fix 2/);
    expect(
      startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: true, enabled: true }], report: ok, planIssues: [{ severity: 'error', code: 'PORT_CONFLICT', message: '', hint: '' }] }),
    ).toMatch(/port/);
    expect(startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: true, enabled: true }], report: ok, planIssues: [] })).toBeUndefined();
  });
  it('ignores disabled services for approval', () => {
    expect(startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: false, enabled: false }, { name: 'b', commandApproved: true, enabled: true }], report: ok, planIssues: [] })).toBeUndefined();
    expect(startBlockReason({ loaded: true, targets: [{ name: 'a', commandApproved: true, enabled: false }], report: ok, planIssues: [] })).toMatch(/disabled/);
  });
});

describe('format', () => {
  it('splits and joins args', () => {
    expect(splitArgs(`run ./cmd/api --flag="a b" ''`)).toEqual(['run', './cmd/api', '--flag=a b', '']);
    expect(commandLine('go', ['run', 'a b'])).toBe(`go run 'a b'`);
  });
});
