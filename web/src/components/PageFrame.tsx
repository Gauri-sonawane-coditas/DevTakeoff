import { Fragment, type ReactNode } from 'react';
import {
  Badge,
  Banner,
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
  Page,
  PageHeader,
  Stack,
  TopBar,
} from '@coditas-ai/sunset-ui';
import { useApp } from '../state/app';
import { ThemeSwitch } from './ThemeSwitch';

interface PageFrameProps {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  badge?: ReactNode;
  /** Small line above the title. */
  eyebrow?: ReactNode;
  /** KPI tiles shown inside the page header. */
  hero?: ReactNode;
  /** Breadcrumb trail after "Projects" (last item is the current page). */
  crumbs?: { label: string; href?: string }[];
  /** Status shown in the top bar (profile picker, live state). */
  status?: ReactNode;
  topActions?: ReactNode;
  children: ReactNode;
}

/** Error banner, TopBar, PageHeader and Page: the frame every screen shares. */
export function PageFrame({ title, description, actions, badge, eyebrow, hero, crumbs = [], status, topActions, children }: PageFrameProps) {
  const { info, infoError } = useApp();
  return (
    <>
      {/* No banner: the top bar badge names the mode and each blocked control explains itself (see HOSTED_REASON / TEAM_REASON). */}
      {infoError && <Banner tone="destructive">Can't reach the DevTakeoff server ({infoError}). Start the backend, then reload.</Banner>}
      <TopBar
        breadcrumb={
          <Breadcrumb>
            <BreadcrumbList>
              {crumbs.length === 0 ? (
                <BreadcrumbItem>
                  <BreadcrumbPage>Projects</BreadcrumbPage>
                </BreadcrumbItem>
              ) : (
                <>
                  <BreadcrumbItem>
                    <BreadcrumbLink href="/">Projects</BreadcrumbLink>
                  </BreadcrumbItem>
                  {crumbs.map((c, i) => (
                    <Fragment key={`${c.label}-${i}`}>
                      <BreadcrumbSeparator />
                      <BreadcrumbItem>{c.href && i < crumbs.length - 1 ? <BreadcrumbLink href={c.href}>{c.label}</BreadcrumbLink> : <BreadcrumbPage>{c.label}</BreadcrumbPage>}</BreadcrumbItem>
                    </Fragment>
                  ))}
                </>
              )}
            </BreadcrumbList>
          </Breadcrumb>
        }
        status={status ?? (info ? <Badge variant={info.mode === 'hosted' ? 'warning' : 'secondary'}>{info.mode === 'hosted' ? 'Hosted demo' : `v${info.version}`}</Badge> : undefined)}
        actions={
          <Stack direction="row" gap={2} align="center">
            {topActions}
            <ThemeSwitch />
          </Stack>
        }
      />
      {/* glow off: with it, the header gets overflow: hidden, so on long pages the inset's flex column squashes it and cuts off the title. */}
      <PageHeader glow={false} title={title} description={description} actions={actions} badge={badge} eyebrow={eyebrow}>
        {hero}
      </PageHeader>
      <Page>{children}</Page>
    </>
  );
}
