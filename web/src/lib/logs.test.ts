import type { LogLine } from '../api/types';
import { filterLogs, highlightParts, mergeLogs } from './logs';

const line = (seq: number, service: string, stream: LogLine['stream'], text: string): LogLine => ({ seq, service, stream, text, time: '2026-01-01T00:00:00Z' });

const lines = [line(1, 'api', 'stdout', 'listening on :8080'), line(2, 'worker', 'stderr', 'connection refused'), line(3, 'api', 'system', 'started pid 42'), line(4, 'api', 'stderr', 'panic: boom')];

describe('filterLogs', () => {
  it('filters by service, stream and query', () => {
    expect(filterLogs(lines, { services: ['api'], streams: [], query: '' }).map((l) => l.seq)).toEqual([1, 3, 4]);
    expect(filterLogs(lines, { services: [], streams: ['stderr'], query: '' }).map((l) => l.seq)).toEqual([2, 4]);
    expect(filterLogs(lines, { services: ['api'], streams: ['stderr'], query: 'PANIC' }).map((l) => l.seq)).toEqual([4]);
    expect(filterLogs(lines, { services: [], streams: [], query: '' })).toHaveLength(4);
  });
});

describe('mergeLogs', () => {
  it('appends in order, dedupes by seq and caps', () => {
    const a = mergeLogs([], lines.slice(0, 2));
    const b = mergeLogs(a, [lines[1], lines[2], lines[3]]);
    expect(b.map((l) => l.seq)).toEqual([1, 2, 3, 4]);
    expect(mergeLogs(b, [line(5, 'api', 'stdout', 'x')], 3).map((l) => l.seq)).toEqual([3, 4, 5]);
  });
  it('handles out-of-order history', () => {
    expect(mergeLogs([lines[3]], [lines[0], lines[2]]).map((l) => l.seq)).toEqual([1, 3, 4]);
  });
});

describe('highlightParts', () => {
  it('splits matches case-insensitively', () => {
    expect(highlightParts('Error: error!', 'error')).toEqual([
      { text: 'Error', match: true },
      { text: ': ', match: false },
      { text: 'error', match: true },
      { text: '!', match: false },
    ]);
    expect(highlightParts('abc', '')).toEqual([{ text: 'abc', match: false }]);
  });
});
