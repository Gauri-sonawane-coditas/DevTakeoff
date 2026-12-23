import { render } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { SunsetProvider, Toaster } from '@coditas-ai/sunset-ui';
import { AppProvider } from '../state/app';
import { AppRoutes, AuthGate } from '../App';

export const profile = (id: number, name: string, envKey: string, color: string) => ({ id, projectId: 1, name, envKey, color, builtin: true, description: '', createdAt: '2026-01-01T00:00:00Z', variableCount: 1, linkedFiles: envKey === 'uat' ? ['.env', '.env.uat'] : ['.env'] });
export const runtime = { status: 'stopped', pid: null, startedAt: null, exitCode: null, error: null, restarts: 0 };
export const svc = { id: 1, projectId: 1, name: 'orders', workDir: 'cmd/orders', command: 'go', args: ['run', '.'], port: 8081, healthUrl: null, dependsOn: [], autoDetected: true, entryPoint: 'cmd/orders/main.go', commandApproved: false, env: {}, runtime };

export const fixtures: [RegExp, unknown][] = [
  [/\/api\/info$/, { mode: 'hosted', version: '0.1.0', executionEnabled: false, allowedRoots: ['/demo'] }],
  [/\/api\/projects$/, [{ id: 1, name: 'sample-shop', path: '/demo/sample-shop', createdAt: '2026-01-01T00:00:00Z', analyzedAt: '2026-01-01T00:00:00Z', stale: false, stack: [{ name: 'Go', kind: 'language', version: '1.23', evidence: 'go.mod' }], activeProfileId: 1 }]],
  [
    /\/api\/projects\/1$/,
    {
      id: 1, name: 'sample-shop', path: '/demo/sample-shop', createdAt: '2026-01-01T00:00:00Z', analyzedAt: '2026-01-01T00:00:00Z', stale: true,
      stack: [{ name: 'Go', kind: 'language', version: '1.23', evidence: 'go.mod' }], activeProfileId: 1,
      configFiles: [{ path: '.env.example', format: 'dotenv', variableCount: 3, envKey: null }],
      summary: { services: 1, running: 0, variables: 3, missing: 1, errors: 1, warnings: 0 },
    },
  ],
  [/\/linked-files\/candidates$/, [{ file: '.env', envKey: null, linked: true, exists: true, variableCount: 4 }, { file: '.env.uat', envKey: 'uat', linked: true, exists: false, variableCount: 0 }, { file: '.env.qa', envKey: 'qa', linked: false, exists: true, variableCount: 12 }]],
  [
    /\/profiles\/\d+\/resolved$/,
    [
      // value set here simulates a misbehaving server: it must still never be rendered.
      { name: 'DB_PASSWORD', value: 'leaked-secret', masked: '••••••', secret: true, source: 'file', file: '.env.uat', line: 12, shadowed: [], hasLocalOverride: false },
      { name: 'PORT', value: '9090', masked: null, secret: false, source: 'local', shadowed: [{ source: 'file', file: '.env' }], hasLocalOverride: true },
      { name: 'HOME_DIR', value: '/home/dev', masked: null, secret: false, source: 'shell', shadowed: [], hasLocalOverride: false },
    ],
  ],
  [/\/profiles\/suggestions$/, [{ envKey: 'uat', file: '.env.uat', format: 'dotenv', variableCount: 12, profileId: 2 }]],
  [/\/profiles\/diff/, { left: 'Dev', right: 'UAT', entries: [{ name: 'PORT', status: 'different', secret: false }], config: [{ item: 'orders', field: 'port', left: '8081', right: '9081' }] }],
  [/\/profiles\/\d+\/effective-config$/, { profileId: 1, envKey: 'dev', services: [{ ...svc, overridden: ['port'], enabled: true }], dependencies: [] }],
  [/\/profiles\/\d+\/variables$/, [{ id: 1, profileId: 1, name: 'DB_PASSWORD', value: null, masked: '••••••', secret: true, updatedAt: '2026-01-01T00:00:00Z' }]],
  [/\/profiles$/, [profile(1, 'Dev', 'dev', 'blue'), profile(2, 'UAT', 'uat', 'amber'), profile(3, 'QA', 'qa', 'violet')]],
  [/\/variables\/matrix$/, { environments: [{ profileId: 1, envKey: 'dev', name: 'Dev' }], rows: [{ name: 'PORT', secret: false, required: 'unknown', status: { dev: 'set' }, values: { dev: '8081' } }] }],
  [/\/variables$/, [{ id: 1, name: 'DATABASE_URL', usages: [{ file: 'cmd/orders/main.go', line: 12, column: 9, method: 'os.Getenv', snippet: 'os.Getenv("DATABASE_URL")', service: 'orders' }], sources: ['cmd/orders/main.go'], methods: ['os.Getenv'], hasDefault: false, exampleValue: null, secret: false, required: 'unknown', status: 'missing' }]],
  [/\/validation/, { profileId: 1, errors: 1, warnings: 0, canLaunch: false, issues: [{ severity: 'error', code: 'MISSING_UNKNOWN', variable: 'DATABASE_URL', message: 'DATABASE_URL has no value', hint: 'Set it in Dev' }] }],
  [/\/services\/plan/, { order: ['orders'], issues: [] }],
  [/\/services$/, [svc]],
  [/\/dependencies$/, [{ id: 1, projectId: 1, name: 'orders-db', kind: 'postgres', host: 'localhost', port: 5432, startCommand: 'docker compose up -d db', commandApproved: false, status: 'unknown', checkedAt: null, error: null }]],
  [/\/logs/, [{ seq: 1, service: 'orders', stream: 'stdout', time: '2026-01-01T00:00:00Z', text: 'listening on :8081' }]],
  [/\/settings$/, { projectId: 1, shutdownTimeoutSec: 10, startOrder: 'dependency', healthTimeoutSec: 30, autoRestart: false, watchFiles: true }],
  [/\/api\/fs\/browse/, { path: '/demo', parent: '/', entries: [{ name: 'sample-shop', path: '/demo/sample-shop', isDir: true, isProject: true }] }],
];


/** A fixture value with an explicit HTTP status (default is 200 with the value as JSON body). */
export const respond = (status: number, body?: unknown) => ({ __http: true as const, status, body });
const isHttp = (v: unknown): v is ReturnType<typeof respond> => typeof v === 'object' && v !== null && (v as { __http?: boolean }).__http === true;

/** Install fetch + EventSource fakes. Earlier entries in `extra` win over the defaults. */
export function installFakes(extra: [RegExp, unknown][] = []) {
  const all = [...extra, ...fixtures];
  const fetchMock = vi.fn(async (url: string, _init?: RequestInit) => {
    const path = url.split('?')[0];
    const hit = all.find(([re]) => re.test(path) || re.test(url));
    if (hit && isHttp(hit[1])) {
      const { status, body } = hit[1];
      return new Response(status === 204 || body === undefined ? null : JSON.stringify(body), { status });
    }
    return new Response(JSON.stringify(hit ? hit[1] : {}), { status: hit ? 200 : 404 });
  });
  vi.stubGlobal('fetch', fetchMock);
  class FakeES {
    onopen: (() => void) | null = null;
    onerror: (() => void) | null = null;
    readyState = 0;
    addEventListener() {}
    close() {}
    static CLOSED = 2;
  }
  vi.stubGlobal('EventSource', FakeES);
  return fetchMock;
}

export function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <SunsetProvider>
        <AppProvider>
          <AuthGate>
            <AppRoutes />
          </AuthGate>
        </AppProvider>
        <Toaster />
      </SunsetProvider>
    </MemoryRouter>,
  );
}

