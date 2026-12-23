import { linkFile, linkedFilesPayload, moveItem, unlinkFile } from './linkedFiles';

describe('linked files ordering', () => {
  const files = ['.env', '.env.uat', '.env.uat.local'];

  it('moves a file up or down and builds the ordered PUT body', () => {
    expect(linkedFilesPayload(moveItem(files, 1, -1))).toEqual({ files: ['.env.uat', '.env', '.env.uat.local'] });
    expect(linkedFilesPayload(moveItem(files, 1, 1))).toEqual({ files: ['.env', '.env.uat.local', '.env.uat'] });
  });

  it('ignores moves past either end and does not mutate the input', () => {
    expect(moveItem(files, 0, -1)).toEqual(files);
    expect(moveItem(files, 2, 1)).toEqual(files);
    moveItem(files, 0, 1);
    expect(files).toEqual(['.env', '.env.uat', '.env.uat.local']);
  });

  it('links at the end (highest precedence) without duplicates, and unlinks', () => {
    expect(linkFile(files, '.env.qa')).toEqual([...files, '.env.qa']);
    expect(linkFile(files, '.env')).toEqual(files);
    expect(unlinkFile(files, '.env.uat')).toEqual(['.env', '.env.uat.local']);
  });
});
