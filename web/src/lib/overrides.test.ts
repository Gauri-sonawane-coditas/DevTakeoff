import { changesCommand, dependencyOverridePayload, emptyServiceOverrideForm, serviceOverridePayload, serviceOverrideToForm, validateServiceOverride } from './overrides';

describe('service override form → payload', () => {
  it('maps blank fields to null (inherit) and keeps enabled', () => {
    expect(serviceOverridePayload({ ...emptyServiceOverrideForm(), enabled: false }, 3, 7)).toEqual({
      profileId: 3,
      serviceId: 7,
      enabled: false,
      workDir: null,
      command: null,
      args: null,
      port: null,
      healthUrl: null,
      env: {},
    });
  });

  it('parses args, port and env rows', () => {
    const p = serviceOverridePayload(
      {
        enabled: true,
        workDir: ' ./cmd/orders ',
        command: 'go',
        args: `run . --name "qa orders"`,
        port: '9091',
        healthUrl: 'http://localhost:9091/health',
        env: [
          { key: ' LOG_LEVEL ', value: 'debug' },
          { key: '', value: 'ignored' },
        ],
      },
      3,
      7,
    );
    expect(p.workDir).toBe('./cmd/orders');
    expect(p.args).toEqual(['run', '.', '--name', 'qa orders']);
    expect(p.port).toBe(9091);
    expect(p.env).toEqual({ LOG_LEVEL: 'debug' });
  });

  it('round-trips an existing override', () => {
    const o = { profileId: 1, serviceId: 2, enabled: true, command: 'go', args: ['run', 'a b'], port: 8081, env: { A: '1' } };
    const form = serviceOverrideToForm(o);
    const back = serviceOverridePayload(form, 1, 2);
    expect(back.args).toEqual(['run', 'a b']);
    expect(back.port).toBe(8081);
    expect(back.env).toEqual({ A: '1' });
  });

  it('validates port range and secret-looking env keys', () => {
    expect(validateServiceOverride({ ...emptyServiceOverrideForm(), port: '70000' }).port).toBeTruthy();
    expect(validateServiceOverride({ ...emptyServiceOverrideForm(), env: [{ key: 'DB_PASSWORD', value: 'x' }] }).env).toMatch(/secrets/);
    expect(validateServiceOverride({ ...emptyServiceOverrideForm(), port: '8080' })).toEqual({});
  });

  it('flags command changes for re-approval', () => {
    const a = emptyServiceOverrideForm();
    expect(changesCommand({ ...a, port: '1' }, a)).toBe(false);
    expect(changesCommand({ ...a, command: 'make' }, a)).toBe(true);
  });
});

describe('dependency override payload', () => {
  it('maps fields', () => {
    expect(dependencyOverridePayload({ enabled: true, host: 'qa-db', port: '', startCommand: ' ' }, 2, 5)).toEqual({
      profileId: 2,
      dependencyId: 5,
      enabled: true,
      host: 'qa-db',
      port: null,
      startCommand: null,
    });
  });
});
