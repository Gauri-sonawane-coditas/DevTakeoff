import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import {
  Badge,
  Button,
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  FilterChip,
  InputGroup,
  InputGroupInput,
  Stack,
  Text,
  Toggle,
} from '@coditas-ai/sunset-ui';
import { MagnifyingGlassIcon } from '@phosphor-icons/react';
import { api, sseUrls } from '../api/client';
import type { LogLine, LogStream, StatusEvent } from '../api/types';
import { useProject } from '../state/project';
import { useToast } from '../state/toast';
import { useEventSource } from '../hooks/useEventSource';
import { useDebounced } from '../hooks/useDebounced';
import { serviceColor } from '../lib/colors';
import { clockTime } from '../lib/format';
import { LOG_CAP, filterLogs, highlightParts, mergeLogs } from '../lib/logs';
import { ProjectFrame } from '../components/ProjectLayout';
import { ConfirmDialog } from '../components/ConfirmDialog';

const STREAMS: { s: LogStream; label: string; dot: 'secondary' | 'destructive' | 'info' }[] = [
  { s: 'stdout', label: 'stdout', dot: 'secondary' },
  { s: 'stderr', label: 'stderr', dot: 'destructive' },
  { s: 'system', label: 'system', dot: 'info' },
];

function isLogLine(d: unknown): d is LogLine {
  return typeof d === 'object' && d !== null && typeof (d as LogLine).seq === 'number' && typeof (d as LogLine).text === 'string';
}

export function LogView({ lines, query, timestamps }: { lines: LogLine[]; query: string; timestamps: boolean }) {
  return (
    <>
      {lines.map((l) => (
        <div key={l.seq} className={`log-line ${l.stream}`} data-stream={l.stream}>
          {timestamps && <span className="log-time">{clockTime(l.time)}</span>}
          <span className="log-svc" style={{ color: serviceColor(l.service) }}>
            {l.service}
          </span>
          {l.stream !== 'stdout' && <span className="log-stream">[{l.stream}]</span>}
          <span className="log-text">
            {highlightParts(l.text, query).map((p, i) => (p.match ? <mark key={i}>{p.text}</mark> : <span key={i}>{p.text}</span>))}
          </span>
        </div>
      ))}
    </>
  );
}

export function LogsPage() {
  const { projectId, services, applyStatus, activeProfile } = useProject();
  const toast = useToast();
  const [params] = useSearchParams();
  const initial = params.get('service');
  const [lines, setLines] = useState<LogLine[]>([]);
  const [selected, setSelected] = useState<string[]>(initial ? [initial] : []);
  const [streams, setStreams] = useState<LogStream[]>([]);
  const [q, setQ] = useState('');
  const query = useDebounced(q, 250);
  const [follow, setFollow] = useState(true);
  const [wrap, setWrap] = useState(false);
  const [timestamps, setTimestamps] = useState(true);
  const [clearing, setClearing] = useState(false);
  const [searching, setSearching] = useState(false);
  const viewRef = useRef<HTMLDivElement>(null);
  const pausedBuffer = useRef<LogLine[]>([]);
  const followRef = useRef(follow);
  followRef.current = follow;

  // History on open, and again when the environment changes.
  useEffect(() => {
    const ctrl = new AbortController();
    api
      .logs(projectId, { limit: 500 }, ctrl.signal)
      .then((h) => setLines((cur) => mergeLogs(cur, h)))
      .catch((e: unknown) => {
        if (!(e instanceof DOMException)) toast.error(e);
      });
    return () => ctrl.abort();
  }, [projectId, activeProfile?.id, toast]);

  // Server-side search reaches older lines than the live buffer holds.
  useEffect(() => {
    if (!query.trim()) return;
    const ctrl = new AbortController();
    setSearching(true);
    api
      .logs(projectId, { q: query.trim(), service: selected.length ? selected : undefined, limit: 500 }, ctrl.signal)
      .then((h) => setLines((cur) => mergeLogs(cur, h)))
      .catch(() => undefined)
      .finally(() => setSearching(false));
    return () => ctrl.abort();
  }, [projectId, query, selected]);

  const onLog = useCallback((d: unknown) => {
    if (!isLogLine(d)) return;
    if (followRef.current) setLines((cur) => mergeLogs(cur, [d]));
    else {
      pausedBuffer.current.push(d);
      if (pausedBuffer.current.length > LOG_CAP) pausedBuffer.current.splice(0, pausedBuffer.current.length - LOG_CAP);
    }
  }, []);

  const { connected } = useEventSource(sseUrls.logs(projectId), {
    log: onLog,
    status: (d) => {
      if (typeof d === 'object' && d !== null && 'service' in d) applyStatus(d as StatusEvent);
    },
  });

  useEffect(() => {
    if (follow && pausedBuffer.current.length) {
      const buf = pausedBuffer.current;
      pausedBuffer.current = [];
      setLines((cur) => mergeLogs(cur, buf));
    }
  }, [follow]);

  const visible = useMemo(() => filterLogs(lines, { services: selected, streams, query }), [lines, selected, streams, query]);

  useLayoutEffect(() => {
    const el = viewRef.current;
    if (follow && el) el.scrollTop = el.scrollHeight;
  }, [visible, follow]);

  const onScroll = () => {
    const el = viewRef.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 24;
    if (!atBottom && follow) setFollow(false);
  };

  const names = useMemo(() => {
    const set = new Set<string>((services ?? []).map((s) => s.name));
    lines.forEach((l) => set.add(l.service));
    return Array.from(set).sort();
  }, [services, lines]);

  const toggle = <T,>(list: T[], v: T, on: boolean) => (on ? [...list.filter((x) => x !== v), v] : list.filter((x) => x !== v));

  return (
    <ProjectFrame section="Logs" description="Live output from every service. Injected secret values are masked before they reach this page.">
      <Card>
        <CardHeader>
          <CardTitle>
            <Stack direction="row" gap={2} align="center">
              Output
              <Badge variant={connected ? 'success' : 'secondary'} dot={connected}>
                {connected ? 'Streaming' : 'Reconnecting'}
              </Badge>
              {!follow && <Badge variant="warning">Paused{pausedBuffer.current.length ? `, ${pausedBuffer.current.length} new` : ''}</Badge>}
            </Stack>
          </CardTitle>
          <CardDescription>
            Showing {visible.length} of {lines.length} lines (last {LOG_CAP} kept here).
          </CardDescription>
          <CardAction>
            <Stack direction="row" gap={2}>
              <Button variant="secondary" onClick={() => setFollow((f) => !f)}>
                {follow ? 'Pause' : 'Resume'}
              </Button>
              <Button variant="secondary" onClick={() => setClearing(true)}>
                Clear
              </Button>
            </Stack>
          </CardAction>
        </CardHeader>
        <CardContent collapse={false}>
          <Stack gap={4}>
            <Stack direction="row" gap={4} align="center" justify="between" wrap>
              <Stack direction="row" gap={2} wrap>
                <FilterChip pressed={selected.length === 0} onPressedChange={() => setSelected([])}>
                  All services
                </FilterChip>
                {names.map((n) => (
                  <FilterChip key={n} pressed={selected.includes(n)} onPressedChange={(on) => setSelected((s) => toggle(s, n, on))} count={lines.filter((l) => l.service === n).length}>
                    <span className="log-svc-dot" style={{ background: serviceColor(n) }} aria-hidden />
                    {n}
                  </FilterChip>
                ))}
              </Stack>
              <InputGroup>
                <InputGroupInput icon={<MagnifyingGlassIcon weight="duotone" />} placeholder="Search logs" aria-label="Search logs" value={q} onChange={(e) => setQ(e.target.value)} validating={searching} />
              </InputGroup>
            </Stack>
            <Stack direction="row" gap={2} align="center" wrap>
              {STREAMS.map((s) => (
                <FilterChip key={s.s} pressed={streams.includes(s.s)} onPressedChange={(on) => setStreams((cur) => toggle(cur, s.s, on))} dot={s.dot}>
                  {s.label}
                </FilterChip>
              ))}
              <Toggle pressed={wrap} onPressedChange={setWrap} aria-label="Wrap long lines">
                Wrap
              </Toggle>
              <Toggle pressed={timestamps} onPressedChange={setTimestamps} aria-label="Show timestamps">
                Timestamps
              </Toggle>
            </Stack>
            <div ref={viewRef} className={`log-view${wrap ? ' wrap' : ''}`} onScroll={onScroll} role="log" aria-live="off" aria-label="Service logs" tabIndex={0}>
              {visible.length === 0 ? (
                <Text tone="muted">{lines.length ? 'No lines match the filters.' : 'No output yet. Start a service to see its logs here.'}</Text>
              ) : (
                <LogView lines={visible} query={query} timestamps={timestamps} />
              )}
            </div>
          </Stack>
        </CardContent>
      </Card>
      {clearing && (
        <ConfirmDialog
          title={selected.length === 1 ? `Clear logs for ${selected[0]}?` : 'Clear all logs?'}
          description="Empties DevTakeoff's log buffer. Running services keep running."
          confirmLabel="Clear"
          onClose={() => setClearing(false)}
          onConfirm={async () => {
            await api.clearLogs(projectId, selected.length === 1 ? selected[0] : undefined);
            setLines((cur) => (selected.length === 1 ? cur.filter((l) => l.service !== selected[0]) : []));
            pausedBuffer.current = [];
            toast.success('Logs cleared');
          }}
        />
      )}
    </ProjectFrame>
  );
}
