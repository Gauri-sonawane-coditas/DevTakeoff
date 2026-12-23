import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithSunset } from '../../test/render';
import { ExportEnvDialog } from './ExportEnvDialog';
import type { Profile } from '../../api/types';

const qa: Profile = { id: 3, projectId: 1, name: 'QA', envKey: 'qa', builtin: true, color: 'violet', description: '', createdAt: '', variableCount: 2 };

afterEach(() => vi.unstubAllGlobals());

it('resets "Write anyway" when the file name changes, and sends allowTracked only when ticked', async () => {
  const bodies: unknown[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_u: string, init?: RequestInit) => {
      const b = JSON.parse(String(init?.body));
      bodies.push(b);
      if (!b.allowTracked) return new Response(JSON.stringify({ error: { code: 'EXPORT_NOT_IGNORED', message: 'Git does not ignore .env.qa', hint: 'Add it to .gitignore' } }), { status: 409 });
      return new Response(JSON.stringify({ path: '/p/.env.qa' }), { status: 200 });
    }),
  );
  renderWithSunset(<ExportEnvDialog projectId={1} projectPath="/p" profile={qa} onClose={() => {}} />);
  fireEvent.click(screen.getByLabelText('I understand'));
  fireEvent.click(screen.getByRole('button', { name: 'Write file' }));
  const writeAnyway = await screen.findByLabelText('Write anyway');
  fireEvent.click(writeAnyway);
  // Changing the name drops the override: the checkbox disappears.
  fireEvent.change(screen.getByLabelText('File name'), { target: { value: '.env.qa2' } });
  await waitFor(() => expect(screen.queryByLabelText('Write anyway')).not.toBeInTheDocument());
  fireEvent.click(screen.getByRole('button', { name: 'Write file' }));
  await waitFor(() => expect(bodies).toHaveLength(2));
  expect(bodies[1]).toEqual({ fileName: '.env.qa2', confirm: true, overwrite: false });
});
