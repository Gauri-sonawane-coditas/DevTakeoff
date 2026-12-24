import { describe, expect, it } from 'vitest';
import { redactConfig, stripUrlPasswords } from './redact';

describe('redactConfig', () => {
  it('blanks secret values in dotenv files but keeps keys, comments and references', () => {
    const input = ['# PASSWORD=not-a-value', 'PORT=8080', 'export API_TOKEN=abc123', 'DB_PASSWORD="s3cret"', 'DB_PASSWORD_FILE=', 'JWT_SECRET=${SECRET_FROM_VAULT}', 'DATABASE_URL=postgres://shop:hunter2@db:5432/shop', ''].join('\n');
    const out = redactConfig('dotenv', input);
    expect(out.text).toBe(['# PASSWORD=not-a-value', 'PORT=8080', 'export API_TOKEN=', 'DB_PASSWORD=', 'DB_PASSWORD_FILE=', 'JWT_SECRET=${SECRET_FROM_VAULT}', 'DATABASE_URL=postgres://shop:@db:5432/shop', ''].join('\n'));
    expect(out.removed).toBe(2);
  });

  it('handles yaml including block scalars', () => {
    const input = 'db:\n  host: localhost\n  password: hunter2\n  url: redis://:pw@cache:6379\nprivate_key: |\n  -----BEGIN-----\n  abc\n\nport: 80\nitems:\n  - token: abc\nPG_PASSWORD: ${POSTGRES_PASSWORD:-shop}\n';
    const want = 'db:\n  host: localhost\n  password: ""\n  url: redis://:@cache:6379\nprivate_key: |\n\n\n\nport: 80\nitems:\n  - token: ""\nPG_PASSWORD: ${POSTGRES_PASSWORD:-shop}\n';
    expect(redactConfig('yaml', input).text).toBe(want);
  });

  it('handles json and toml', () => {
    const j = '{\n  "name": "shop",\n  "apiKey": "abc",\n  "nested": {\n    "password": "x",\n    "port": 8080\n  },\n  "dsn": "mysql://u:pw@h/db"\n}\n';
    expect(redactConfig('json', j).text).toBe('{\n  "name": "shop",\n  "apiKey": "",\n  "nested": {\n    "password": "",\n    "port": 8080\n  },\n  "dsn": "mysql://u:@h/db"\n}\n');
    expect(redactConfig('toml', '[db]\nhost = "h"\npassword = "pw"\n').text).toBe('[db]\nhost = "h"\npassword = ""\n');
  });

  it('keeps Windows line endings', () => {
    expect(redactConfig('dotenv', 'A_TOKEN=x\r\nB=1\r\n').text).toBe('A_TOKEN=\r\nB=1\r\n');
  });

  it('strips URL passwords', () => {
    expect(stripUrlPasswords('postgres://u:pw@h/db')).toBe('postgres://u:@h/db');
    expect(stripUrlPasswords('plain text')).toBe('plain text');
  });

  it('never leaves a secret behind', () => {
    const out = redactConfig('dotenv', "A_PASSWORD=one\nB_TOKEN='two'\nC=postgres://u:three@h/d\n").text;
    for (const leak of ['one', 'two', 'three']) expect(out).not.toContain(leak);
  });
});
