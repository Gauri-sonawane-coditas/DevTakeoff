import { Fragment, useEffect, useState } from 'react';
import {
  Badge,
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
  Button,
  Item,
  ItemActions,
  ItemContent,
  ItemGroup,
  ItemMedia,
  ItemTitle,
  ScrollArea,
  Skeleton,
  Stack,
  Text,
} from '@coditas-ai/sunset-ui';
import { ArrowUpIcon, CaretRightIcon, FolderIcon, FolderSimpleStarIcon } from '@phosphor-icons/react';
import { api, errorMessage } from '../api/client';
import type { BrowseResult } from '../api/types';

/** Split an absolute path into clickable breadcrumb segments (POSIX and Windows). */
export function breadcrumbs(path: string): { label: string; path: string }[] {
  if (!path) return [];
  const win = /^[A-Za-z]:[\\/]/.test(path);
  const parts = path.split(/[\\/]+/).filter(Boolean);
  const out: { label: string; path: string }[] = [];
  if (!win) out.push({ label: '/', path: '/' });
  let acc = '';
  parts.forEach((part, i) => {
    if (win) acc = i === 0 ? `${part}\\` : `${acc}${acc.endsWith('\\') ? '' : '\\'}${part}`;
    else acc = `${acc}/${part}`;
    out.push({ label: part, path: acc });
  });
  return out;
}

export function DirectoryBrowser({ onSelect, selected }: { onSelect: (path: string) => void; selected: string }) {
  const [data, setData] = useState<BrowseResult | null>(null);
  const [err, setErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  const go = async (path?: string) => {
    setLoading(true);
    try {
      const r = await api.browse(path);
      setData(r);
      setErr(null);
      onSelect(r.path);
    } catch (e) {
      setErr(errorMessage(e).message);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    void go(selected || undefined);
    // Load once on open, starting from the typed path.
  }, []);

  const dirs = (data?.entries ?? []).filter((e) => e.isDir);
  const crumbs = data ? breadcrumbs(data.path) : [];

  return (
    <Stack gap={2}>
      {crumbs.length > 0 && (
        <Breadcrumb>
          <BreadcrumbList>
            {crumbs.map((c, i) => (
              <Fragment key={c.path}>
                {i > 0 && <BreadcrumbSeparator />}
                <BreadcrumbItem>
                  {i === crumbs.length - 1 ? (
                    <BreadcrumbPage>{c.label}</BreadcrumbPage>
                  ) : (
                    <Button variant="link" inline onClick={() => go(c.path)}>
                      {c.label}
                    </Button>
                  )}
                </BreadcrumbItem>
              </Fragment>
            ))}
          </BreadcrumbList>
        </Breadcrumb>
      )}
      {err && <Text tone="muted">{err}</Text>}
      <ScrollArea height={280}>
        {loading && !data ? (
          <Skeleton />
        ) : (
          <ItemGroup gap="none">
            {data?.parent && data.parent !== data.path && (
              <Item size="xs" onClick={() => go(data.parent)}>
                <ItemMedia variant="icon">
                  <ArrowUpIcon />
                </ItemMedia>
                <ItemContent>
                  <ItemTitle>Up one folder</ItemTitle>
                </ItemContent>
              </Item>
            )}
            {dirs.length === 0 && (
              <Text tone="muted" size="sm">
                No folders here.
              </Text>
            )}
            {dirs.map((e) => (
              <Item key={e.path} size="xs" selected={selected === e.path} onClick={() => onSelect(e.path)} onDoubleClick={() => go(e.path)}>
                <ItemMedia variant="icon">{e.isProject ? <FolderSimpleStarIcon weight="duotone" /> : <FolderIcon weight="duotone" />}</ItemMedia>
                <ItemContent>
                  <ItemTitle>
                    <Stack direction="row" gap={2} align="center">
                      {e.name}
                      {e.isProject && <Badge variant="info">Project</Badge>}
                    </Stack>
                  </ItemTitle>
                </ItemContent>
                <ItemActions>
                  <Button variant="ghost" size="small" square aria-label={`Open ${e.name}`} onClick={(ev) => { ev.stopPropagation(); void go(e.path); }}>
                    <CaretRightIcon />
                  </Button>
                </ItemActions>
              </Item>
            ))}
          </ItemGroup>
        )}
      </ScrollArea>
    </Stack>
  );
}
