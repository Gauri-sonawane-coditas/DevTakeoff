import { Outlet, useLocation, useNavigate, useParams } from 'react-router-dom';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Sidebar,
  SidebarBrand,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarInset,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarNav,
  SidebarProvider,
  SidebarUser,
} from '@coditas-ai/sunset-ui';
import {
  BookOpenTextIcon,
  CaretUpDownIcon,
  DatabaseIcon,
  FileMagnifyingGlassIcon,
  FolderIcon,
  GearSixIcon,
  RocketLaunchIcon,
  SquaresFourIcon,
  StackIcon,
  TerminalWindowIcon,
  TreeStructureIcon,
  BracketsCurlyIcon,
} from '@phosphor-icons/react';
import { api } from '../api/client';
import { useApp, useReadOnlyGuard } from '../state/app';
import { useToast } from '../state/toast';
import { goTo } from '../lib/navigate';
import { HOW_IT_WORKS_PATH } from '../lib/links';

export const SECTIONS = [
  { to: '', label: 'Overview', Icon: SquaresFourIcon },
  { to: 'services', label: 'Services', Icon: TreeStructureIcon },
  { to: 'environment', label: 'Environment', Icon: BracketsCurlyIcon },
  { to: 'dependencies', label: 'Dependencies', Icon: DatabaseIcon },
  { to: 'logs', label: 'Logs', Icon: TerminalWindowIcon },
  { to: 'analysis', label: 'Config analysis', Icon: FileMagnifyingGlassIcon },
  { to: 'settings', label: 'Settings', Icon: GearSixIcon },
] as const;

export function sectionLabel(pathname: string): string {
  const seg = pathname.split('/')[3] ?? '';
  return SECTIONS.find((s) => s.to === seg)?.label ?? 'Overview';
}

/** Team mode: who is signed in, with a menu to sign out. */
function AccountMenu() {
  const { me } = useApp();
  const toast = useToast();
  if (!me) return null;
  const signOutOfTeam = async () => {
    try {
      await api.logout();
    } catch (err) {
      toast.error(err, "Couldn't sign out");
      return;
    }
    goTo('/');
  };
  return (
    <SidebarUser name={me.name || me.email} subtitle={me.name ? me.email : undefined} src={me.picture || undefined} online={false}>
      <DropdownMenuItem onSelect={() => void signOutOfTeam()}>Sign out</DropdownMenuItem>
    </SidebarUser>
  );
}

function ProjectSwitcher() {
  const { projects, info } = useApp();
  const readOnly = useReadOnlyGuard();
  const { projectId } = useParams();
  const navigate = useNavigate();
  const current = projects?.find((p) => String(p.id) === projectId);
  return (
    <SidebarMenu>
      <SidebarMenuItem>
        <DropdownMenu>
          <DropdownMenuTrigger>
            <SidebarMenuButton size="lg" variant="outline" tooltip="Switch project" aria-label="Switch project">
              <FolderIcon weight="duotone" />
              <span>{current?.name ?? 'Choose a project'}</span>
              <CaretUpDownIcon />
            </SidebarMenuButton>
          </DropdownMenuTrigger>
          <DropdownMenuContent width="trigger">
            <DropdownMenuLabel>Projects</DropdownMenuLabel>
            {(projects ?? []).map((p) => (
              <DropdownMenuItem key={p.id} onSelect={() => navigate(`/p/${p.id}`)}>
                {p.name}
              </DropdownMenuItem>
            ))}
            {projects?.length ? <DropdownMenuSeparator /> : null}
            <DropdownMenuItem onSelect={() => navigate('/')}>All projects</DropdownMenuItem>
            {!readOnly && (
              <DropdownMenuItem onSelect={() => navigate('/?import=1')}>{info?.mode === 'team' ? 'Add project…' : 'Import project…'}</DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </SidebarMenuItem>
    </SidebarMenu>
  );
}

export function Shell() {
  const { info } = useApp();
  const { projectId } = useParams();
  const { pathname } = useLocation();
  const active = projectId ? sectionLabel(pathname) : 'Projects';

  return (
    <SidebarProvider enableKeyboardShortcut persist="devtakeoff-sidebar">
      <Sidebar collapsible="icon">
        <SidebarContent>
          <SidebarHeader>
            <SidebarBrand name="DevTakeoff" description={info?.mode === 'team' ? 'Team workspace' : 'Local dev environments'} href="/" logo={<RocketLaunchIcon weight="duotone" />} />
          </SidebarHeader>
          <SidebarNav label="DevTakeoff sections">
            <SidebarGroup>
              <SidebarGroupContent>
                <ProjectSwitcher />
              </SidebarGroupContent>
            </SidebarGroup>
            {projectId ? (
              <SidebarGroup>
                <SidebarGroupLabel>Project</SidebarGroupLabel>
                <SidebarGroupContent>
                  <SidebarMenu>
                    {SECTIONS.map(({ to, label, Icon }) => (
                      <SidebarMenuItem key={label}>
                        <SidebarMenuButton href={to ? `/p/${projectId}/${to}` : `/p/${projectId}`} isActive={active === label} tooltip={label}>
                          <Icon weight="duotone" />
                          <span>{label}</span>
                        </SidebarMenuButton>
                      </SidebarMenuItem>
                    ))}
                  </SidebarMenu>
                </SidebarGroupContent>
              </SidebarGroup>
            ) : (
              <SidebarGroup>
                <SidebarGroupContent>
                  <SidebarMenu>
                    <SidebarMenuItem>
                      <SidebarMenuButton href="/" isActive={pathname === '/'} tooltip="Projects">
                        <StackIcon weight="duotone" />
                        <span>Projects</span>
                      </SidebarMenuButton>
                    </SidebarMenuItem>
                  </SidebarMenu>
                </SidebarGroupContent>
              </SidebarGroup>
            )}
            <SidebarGroup>
              <SidebarGroupLabel>Help</SidebarGroupLabel>
              <SidebarGroupContent>
                <SidebarMenu>
                  <SidebarMenuItem>
                    <SidebarMenuButton href={HOW_IT_WORKS_PATH} isActive={pathname === HOW_IT_WORKS_PATH} tooltip="How it works">
                      <BookOpenTextIcon weight="duotone" />
                      <span>How it works</span>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                </SidebarMenu>
              </SidebarGroupContent>
            </SidebarGroup>
          </SidebarNav>
        </SidebarContent>
        {info?.mode === 'team' && (
          <SidebarFooter>
            <AccountMenu />
          </SidebarFooter>
        )}
      </Sidebar>
      <SidebarInset>
        <Outlet />
      </SidebarInset>
    </SidebarProvider>
  );
}
