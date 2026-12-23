import { fireEvent, screen } from '@testing-library/react';
import { renderWithSunset } from '../../test/render';
import { VariableMatrix } from './VariableMatrix';
import type { Profile, VariableMatrix as Matrix } from '../../api/types';

const profiles: Profile[] = [
  { id: 1, projectId: 1, name: 'Dev', envKey: 'dev', builtin: true, color: 'blue', description: '', createdAt: '', variableCount: 2 },
  { id: 2, projectId: 1, name: 'UAT', envKey: 'uat', builtin: true, color: 'amber', description: '', createdAt: '', variableCount: 1 },
  { id: 3, projectId: 1, name: 'QA', envKey: 'qa', builtin: true, color: 'violet', description: '', createdAt: '', variableCount: 0 },
];

const matrix: Matrix = {
  environments: profiles.map((p) => ({ profileId: p.id, envKey: p.envKey, name: p.name })),
  rows: [
    {
      name: 'DB_PASSWORD',
      secret: true,
      required: 'required',
      status: { dev: 'set', uat: 'empty', qa: 'missing' },
      // A misbehaving server must still never get a secret on screen.
      values: { dev: 'hunter2-leak', uat: '', qa: null },
      sources: { dev: 'file', uat: 'local', qa: 'none' },
    },
    { name: 'PORT', secret: false, required: 'unknown', status: { dev: 'set', uat: 'set', qa: 'missing' }, values: { dev: '8080', uat: '9090', qa: null } },
  ],
};

describe('VariableMatrix', () => {
  it('renders set / empty / missing in words for every environment', () => {
    renderWithSunset(<VariableMatrix matrix={matrix} profiles={profiles} onSetValue={() => {}} />);
    expect(screen.getByRole('button', { name: /DB_PASSWORD in Dev: Set/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /DB_PASSWORD in UAT: Empty/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /DB_PASSWORD in QA: Missing/ })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /PORT in QA: Missing/ })).toBeInTheDocument();
    expect(screen.getByText('Required')).toBeInTheDocument();
    expect(screen.getByText('Unconfirmed')).toBeInTheDocument();
  });

  it('shows where each value comes from', () => {
    renderWithSunset(<VariableMatrix matrix={matrix} profiles={profiles} onSetValue={() => {}} />);
    expect(screen.getByRole('button', { name: /DB_PASSWORD in Dev: Set from file/ })).toHaveTextContent('file');
    expect(screen.getByRole('button', { name: /DB_PASSWORD in UAT: Empty from local/ })).toHaveTextContent('local');
    expect(screen.getByRole('button', { name: /DB_PASSWORD in QA: Missing\./ })).not.toHaveTextContent('none');
  });

  it('never renders secret values, even if the payload carries one', () => {
    const { container } = renderWithSunset(<VariableMatrix matrix={matrix} profiles={profiles} onSetValue={() => {}} />);
    expect(container.innerHTML).not.toContain('hunter2-leak');
    expect(document.body.innerHTML).not.toContain('hunter2-leak');
    // Not even non-secret values are shown (no hover value any more).
    expect(document.body.innerHTML).not.toContain('9090');
    expect(document.body.innerHTML).not.toContain('8080');
  });

  it('opens set-value for the clicked environment', () => {
    const onSet = vi.fn();
    renderWithSunset(<VariableMatrix matrix={matrix} profiles={profiles} onSetValue={onSet} />);
    fireEvent.click(screen.getByRole('button', { name: /PORT in QA: Missing/ }));
    expect(onSet).toHaveBeenCalledWith('PORT', 3, false);
    fireEvent.click(screen.getByRole('button', { name: /DB_PASSWORD in UAT/ }));
    expect(onSet).toHaveBeenLastCalledWith('DB_PASSWORD', 2, true);
  });
});
