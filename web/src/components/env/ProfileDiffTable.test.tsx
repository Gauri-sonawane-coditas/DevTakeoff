import { screen } from '@testing-library/react';
import { renderWithSunset } from '../../test/render';
import { ProfileDiffTable, diffCounts } from './ProfileDiffTable';
import type { ProfileDiff } from '../../api/types';

const diff: ProfileDiff = {
  left: 'Dev',
  right: 'QA',
  entries: [
    { name: 'PORT', status: 'same', secret: false },
    { name: 'DB_URL', status: 'different', secret: false },
    { name: 'API_KEY', status: 'only-left', secret: true },
    { name: 'QA_ONLY', status: 'only-right', secret: false },
  ],
};

describe('ProfileDiffTable', () => {
  it('shows only differences when asked', () => {
    renderWithSunset(<ProfileDiffTable diff={diff} onlyDifferences />);
    expect(screen.queryByText('PORT')).not.toBeInTheDocument();
    expect(screen.getByText('DB_URL')).toBeInTheDocument();
    expect(screen.getByText('Different')).toBeInTheDocument();
    expect(screen.getByText('Only in left')).toBeInTheDocument();
    expect(screen.getByText('Only in right')).toBeInTheDocument();
    expect(screen.getByText('Secret')).toBeInTheDocument();
  });

  it('shows every row otherwise, with environment names as headers', () => {
    renderWithSunset(<ProfileDiffTable diff={diff} onlyDifferences={false} />);
    expect(screen.getByText('PORT')).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'Dev' })).toBeInTheDocument();
    expect(screen.getByRole('columnheader', { name: 'QA' })).toBeInTheDocument();
  });

  it('counts statuses', () => {
    expect(diffCounts(diff)).toEqual({ same: 1, different: 1, 'only-left': 1, 'only-right': 1 });
  });

  it('says so when nothing differs', () => {
    renderWithSunset(<ProfileDiffTable diff={{ left: 'A', right: 'B', entries: [{ name: 'X', status: 'same', secret: false }] }} onlyDifferences />);
    expect(screen.getByText(/No differences/)).toBeInTheDocument();
  });
});
