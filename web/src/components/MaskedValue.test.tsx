import { screen } from '@testing-library/react';
import { renderWithSunset } from '../test/render';
import { MaskedValue } from './MaskedValue';

describe('MaskedValue', () => {
  it('masks secrets and never renders a value it was not given', () => {
    renderWithSunset(<MaskedValue value={null} masked="••••••" secret />);
    expect(screen.getByLabelText('Secret value hidden')).toHaveTextContent('••••••');
  });

  it('ignores a plain value for a secret unless revealed', () => {
    const { container } = renderWithSunset(<MaskedValue value="hunter2" masked="••••••" secret />);
    expect(container).not.toHaveTextContent('hunter2');
  });

  it('shows a revealed secret', () => {
    renderWithSunset(<MaskedValue value={null} masked="••••••" secret revealed="s3cr3t" />);
    expect(screen.getByLabelText('Revealed secret value')).toHaveTextContent('s3cr3t');
  });

  it('shows plain, empty and unset values', () => {
    const { rerender, container } = renderWithSunset(<MaskedValue value="8080" masked={null} secret={false} />);
    expect(container).toHaveTextContent('8080');
    rerender(<MaskedValue value="" masked={null} secret={false} />);
    expect(container).toHaveTextContent('(empty)');
  });
});
