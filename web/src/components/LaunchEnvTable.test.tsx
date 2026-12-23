import { screen } from '@testing-library/react';
import { renderWithSunset } from '../test/render';
import { ExecRiskAlert, LaunchEnvTable, execRiskText } from './LaunchEnvTable';
import { execRiskEntries, startAllIds } from './StartConfirmDialog';
import type { LaunchEnvEntry } from '../api/types';

const env: LaunchEnvEntry[] = [
  { name: 'LD_PRELOAD', source: 'file', file: '.env.qa', value: '/tmp/evil.so', execRisk: true },
  { name: 'DB_PASSWORD', source: 'local', value: null, execRisk: false },
  { name: 'PORT', source: 'override', value: '9091', execRisk: false },
];

describe('launch environment', () => {
  it('renders exec-risk variables in a warning block', () => {
    renderWithSunset(<ExecRiskAlert entries={env.filter((e) => e.execRisk)} />);
    expect(screen.getByText('LD_PRELOAD from .env.qa changes how programs run. Only continue if you trust this file.')).toBeInTheDocument();
    expect(execRiskText({ name: 'PATH', source: 'shell' })).toBe('PATH from your shell changes how programs run. Only continue if you trust this file.');
  });

  it('shows names, sources and non-secret values; masks secrets', () => {
    const { container } = renderWithSunset(<LaunchEnvTable entries={env} />);
    expect(screen.getByText('File: .env.qa')).toBeInTheDocument();
    expect(screen.getByText('Environment override')).toBeInTheDocument();
    expect(screen.getByText('9091')).toBeInTheDocument();
    expect(screen.getByLabelText('Secret value hidden')).toBeInTheDocument();
    expect(screen.getByText('Changes how programs run')).toBeInTheDocument();
    expect(container.innerHTML).not.toMatch(/hunter|password-value/);
  });

  it('collects exec-risk entries across services and start-all ids from shown, enabled services', () => {
    const plan = { order: ['a', 'b'], issues: [], launchEnv: { a: env, b: [env[0]] } };
    expect(execRiskEntries(plan, ['a', 'b'])).toHaveLength(1);
    expect(startAllIds([{ id: 1, enabled: true }, { id: 2, enabled: false }, { id: 3, enabled: true }])).toEqual([1, 3]);
  });
});
