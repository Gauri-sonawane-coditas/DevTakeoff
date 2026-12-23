import type { ReactElement } from 'react';
import { render } from '@testing-library/react';
import { SunsetProvider } from '@coditas-ai/sunset-ui';

export function renderWithSunset(ui: ReactElement) {
  return render(<SunsetProvider>{ui}</SunsetProvider>);
}
