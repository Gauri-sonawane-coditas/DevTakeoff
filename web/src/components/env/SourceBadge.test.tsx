import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithSunset } from '../../test/render';
import { SourceBadge, shadowedLines, sourceLabel } from './SourceBadge';
import { LOCAL_VALUE_COPY, SetValueDialog } from './SetValueDialog';
import { AppProvider } from '../../state/app';
import type { Profile } from '../../api/types';

describe('source badges', () => {
  it('names every source in words', () => {
    expect(sourceLabel({ source: 'shell', secret: false })).toBe('Shell');
    expect(sourceLabel({ source: 'file', file: '.env.uat', line: 12, secret: false })).toBe('File: .env.uat:12');
    expect(sourceLabel({ source: 'local', secret: false })).toBe('Local');
    expect(sourceLabel({ source: 'local', secret: true })).toBe('Local · secret');
    expect(sourceLabel({ source: 'none', secret: false })).toBe('Not set');
  });

  it('renders the badge text and shadowed layers', () => {
    renderWithSunset(<SourceBadge v={{ source: 'file', file: '.env.qa', line: 3, secret: true }} />);
    expect(screen.getByText('File: .env.qa:3')).toBeInTheDocument();
    expect(shadowedLines({ shadowed: [{ source: 'file', file: '.env' }, { source: 'shell' }] })).toEqual(['also set in .env (overridden)', 'also set in your shell (overridden)']);
  });
});

describe('set local value dialog', () => {
  const qa: Profile = { id: 3, projectId: 1, name: 'QA', envKey: 'qa', builtin: true, color: 'violet', description: '', createdAt: '', variableCount: 0 };

  beforeEach(() => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({ mode: 'local', version: '1', executionEnabled: true, allowedRoots: [] }), { status: 200 })));
  });
  afterEach(() => vi.unstubAllGlobals());

  it('says the project file is not changed, and never pre-fills a secret', async () => {
    renderWithSunset(
      <AppProvider>
        <SetValueDialog projectId={1} profile={qa} name="DB_PASSWORD" secretDefault currentSource="File: .env.qa:4" onClose={() => {}} onSaved={() => {}} />
      </AppProvider>,
    );
    expect(await screen.findByText(new RegExp(LOCAL_VALUE_COPY.replace(/[.]/g, '\\.')))).toBeInTheDocument();
    expect(LOCAL_VALUE_COPY).toBe('This saves a local value in DevTakeoff. Your project file is not changed.');
    expect(screen.getByText(/Current value comes from File: \.env\.qa:4/)).toBeInTheDocument();
    const input = screen.getByLabelText('Value') as HTMLInputElement;
    expect(input.value).toBe('');
    expect(input.type).toBe('password');
  });

  it('sends the typed value as a local value', async () => {
    const fn = vi.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/api/info')) return new Response(JSON.stringify({ mode: 'local', version: '1', executionEnabled: true, allowedRoots: [] }), { status: 200 });
      return new Response(JSON.stringify({ id: 1, profileId: 3, name: 'PORT', value: '9090', masked: null, secret: false, updatedAt: '', _m: init?.method }), { status: 200 });
    });
    vi.stubGlobal('fetch', fn);
    const onSaved = vi.fn();
    renderWithSunset(
      <AppProvider>
        <SetValueDialog projectId={1} profile={qa} name="PORT" currentValue="8080" onClose={() => {}} onSaved={onSaved} />
      </AppProvider>,
    );
    fireEvent.change(screen.getByLabelText('Value'), { target: { value: '9090' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save' }));
    await waitFor(() => expect(onSaved).toHaveBeenCalled());
    const put = fn.mock.calls.find(([u]) => String(u).includes('/profiles/3/variables/PORT'))!;
    expect(put[1]!.method).toBe('PUT');
    expect(JSON.parse(String(put[1]!.body))).toEqual({ value: '9090', secret: false });
  });
});
