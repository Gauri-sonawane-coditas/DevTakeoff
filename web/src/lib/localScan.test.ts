import { describe, expect, it } from 'vitest';
import { buildScan, candidatesFromFileList, configFormat, ScanError, wantedFile } from './localScan';

const file = (rel: string, content: string) => {
  const f = new File([content], rel.split('/').pop()!);
  Object.defineProperty(f, 'webkitRelativePath', { value: rel });
  return f;
};

describe('local scan', () => {
  it('recognises the files DevTakeoff reads', () => {
    for (const p of ['go.mod', 'cmd/api/main.go', '.env', '.env.uat', 'config/qa.env', 'docker-compose.yml', 'config.toml', 'app/.gitignore']) expect(wantedFile(p), p).toBe(true);
    for (const p of ['README.md', 'logo.png', 'package-lock.json', 'go.sum', 'tsconfig.json', 'web/app.min.json']) expect(wantedFile(p), p).toBe(false);
    expect(configFormat('.env.example')).toBe('dotenv');
  });

  it('keeps only wanted files outside skipped folders and returns the folder name', () => {
    const { folder, candidates } = candidatesFromFileList([
      file('shop/go.mod', 'module x'),
      file('shop/.env', 'A=1'),
      file('shop/node_modules/x/package.json', '{}'),
      file('shop/.git/config.yml', 'x: 1'),
      file('shop/.idea/workspace.xml', ''),
      file('shop/vendor/y/z.go', 'package z'),
      file('shop/docs/logo.png', 'x'),
      file('shop/cmd/api/main.go', 'package main'),
    ]);
    expect(folder).toBe('shop');
    expect(candidates.map((c) => c.path).sort()).toEqual(['.env', 'cmd/api/main.go', 'go.mod']);
  });

  it('removes secret values before upload and summarises the scan', async () => {
    const { folder, candidates } = candidatesFromFileList([file('shop/go.mod', 'module x'), file('shop/.env', 'PORT=1\nDB_PASSWORD=hunter2\n'), file('shop/.env.uat', 'API_TOKEN=t\n'), file('shop/main.go', 'package main')]);
    const scan = await buildScan(folder, candidates, { redactSecrets: true });
    expect(scan.envFiles).toEqual(['.env', '.env.uat']);
    expect(scan.sourceFiles).toBe(1);
    expect(scan.secretsRemoved).toBe(2);
    expect(JSON.stringify(scan.files)).not.toContain('hunter2');
    expect(scan.files.find((f) => f.path === '.env')!.content).toBe('PORT=1\nDB_PASSWORD=\n');
    const kept = await buildScan(folder, candidates, { redactSecrets: false });
    expect(kept.secretsRemoved).toBe(0);
    expect(kept.files.find((f) => f.path === '.env')!.content).toContain('hunter2');
  });

  it('skips files that are too big and fails with a hint when nothing is left', async () => {
    const big = new File([new Uint8Array((1 << 20) + 1)], '.env');
    Object.defineProperty(big, 'webkitRelativePath', { value: 'shop/.env' });
    const { folder, candidates } = candidatesFromFileList([big]);
    await expect(buildScan(folder, candidates, { redactSecrets: true })).rejects.toBeInstanceOf(ScanError);
  });
});
