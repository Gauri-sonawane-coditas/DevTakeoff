import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';
import {
  Alert,
  AlertDescription,
  AlertTitle,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  CodeBlock,
  CopyableText,
  InlineCode,
  Link,
  List,
  ListItem,
  PageState,
  Section,
  Stack,
  Step,
  Stepper,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Text,
} from '@coditas-ai/sunset-ui';
import type { Download, InstallInfo } from '../api/types';
import { PageFrame } from '../components/PageFrame';
import { useApp } from '../state/app';

/** Section anchors; `#install` is linked from the blocked-action toast. */
export const SECTION_IDS = { what: 'what-it-does', install: 'install', firstRun: 'first-run', storage: 'where-values-are-stored', update: 'update-and-uninstall' } as const;

const REPO_PLACEHOLDER = '<repository URL>';
const START_COMMAND = 'DEVTAKEOFF_DATA_DIR=~/devtakeoff-demo ~/.local/bin/devtakeoff';
const NPMRC_LINE = '//npm.therixai.com/:_authToken=<token>';

const OS_LABEL: Record<Download['os'], string> = { linux: 'Linux', darwin: 'macOS', windows: 'Windows' };

function archLabel(d: Download): string {
  if (d.os === 'darwin') return d.arch === 'arm64' ? 'Apple silicon (arm64)' : 'Intel (amd64)';
  return d.arch === 'arm64' ? 'ARM 64-bit (arm64)' : 'x86 64-bit (amd64)';
}

export function formatSize(bytes: number): string {
  if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** Scrolls to the element named by the URL hash, also after client-side navigation. */
function useScrollToHash(ready: boolean) {
  const { hash } = useLocation();
  useEffect(() => {
    if (!hash) return;
    let id = hash.slice(1);
    try {
      id = decodeURIComponent(id);
    } catch {
      return;
    }
    document.getElementById(id)?.scrollIntoView({ block: 'start' });
    // Again once the server info has loaded and the page has its final height.
  }, [hash, ready]);
}

function WhatItDoes() {
  return (
    <Card>
      <CardHeader>
        <CardTitle level={2}>What DevTakeoff does</CardTitle>
        <CardDescription>From a project folder to running services, on your own laptop.</CardDescription>
      </CardHeader>
      <CardContent>
        <Stepper orientation="vertical" numbered>
          <Step label="Add your project folder" caption="Pick the folder on your laptop. Importing only reads files." />
          <Step label="DevTakeoff scans it" caption="It finds the services, the environment variables your Go code reads and your config files." />
          <Step
            label="Dev, UAT and QA environments are created"
            caption={
              <>
                Values come from your project's <InlineCode>.env.dev</InlineCode>, <InlineCode>.env.uat</InlineCode> and <InlineCode>.env.qa</InlineCode> files (read live, never copied), from local values you enter in DevTakeoff (encrypted, for secrets)
                and from your shell. Later layers win: Shell &lt; Files &lt; Local.
              </>
            }
          />
          <Step label="Pick an environment and start" caption="Review the checks, confirm the commands, then start the services." />
          <Step label="Watch status and logs live" caption="See each service's status and logs as they happen." />
        </Stepper>
      </CardContent>
    </Card>
  );
}

function SourceSteps({ repoUrl }: { repoUrl: string | null }) {
  return (
    <Stack gap={4}>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          You need
        </Text>
        <List>
          <ListItem>Go 1.23 or later</ListItem>
          <ListItem>Node 20 or later</ListItem>
          <ListItem>
            A Sunset UI registry token from <Link href="https://npm.therixai.com">npm.therixai.com</Link>, in your <InlineCode>~/.npmrc</InlineCode>. Keep it there: never commit it.
          </ListItem>
        </List>
        <CodeBlock copy copyLabel="Copy .npmrc line">
          {NPMRC_LINE}
        </CodeBlock>
      </Stack>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          Then build and run
        </Text>
        <CodeBlock copy copyLabel="Copy build commands">{`git clone ${repoUrl ?? REPO_PLACEHOLDER} DevTakeoff
cd DevTakeoff
make build
./bin/devtakeoff`}</CodeBlock>
      </Stack>
    </Stack>
  );
}

function DownloadsTable({ downloads }: { downloads: Download[] }) {
  return (
    <Table density="compact">
      <TableHeader>
        <TableRow>
          <TableHead>System</TableHead>
          <TableHead>Processor</TableHead>
          <TableHead>File</TableHead>
          <TableHead align="numeric">Size</TableHead>
          <TableHead>SHA-256</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {downloads.map((d) => (
          <TableRow key={d.file}>
            <TableCell>{OS_LABEL[d.os] ?? d.os}</TableCell>
            <TableCell>{archLabel(d)}</TableCell>
            <TableCell>
              <Link href={d.url} download={d.file} target="_self" aria-label={`Download ${d.file}`}>
                {d.file}
              </Link>
            </TableCell>
            <TableCell align="numeric">{formatSize(d.size)}</TableCell>
            <TableCell maxWidth={200}>
              <CopyableText value={d.sha256} label={`Copy SHA-256 of ${d.file}`} />
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

function defaultInstallTab(install: InstallInfo): string {
  const windows = typeof navigator !== 'undefined' && /Windows/i.test(navigator.userAgent);
  if (windows && install.windowsCommand) return 'windows';
  return install.unixCommand ? 'unix' : install.windowsCommand ? 'windows' : 'source';
}

function UnixSteps({ command }: { command: string }) {
  return (
    <Stack gap={6}>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          1. Install DevTakeoff
        </Text>
        <Text as="p">
          Open a terminal and run this command. It installs to <InlineCode>~/.local/bin</InlineCode> and needs no sudo.
        </Text>
        <CodeBlock copy copyLabel="Copy install command for macOS and Linux">
          {command}
        </CodeBlock>
      </Stack>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          2. Start DevTakeoff
        </Text>
        <Text as="p">
          This keeps its data in <InlineCode>~/devtakeoff-demo</InlineCode>. Use the same command each time to see the same projects. Keep the terminal open while you use DevTakeoff.
        </Text>
        <CodeBlock copy copyLabel="Copy start command for macOS and Linux">
          {START_COMMAND}
        </CodeBlock>
      </Stack>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          3. Open the link
        </Text>
        <Text as="p">Copy the full link from the terminal into your browser. It signs you in.</Text>
      </Stack>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          4. Add your project
        </Text>
        <Text as="p">Choose your project folder, pick Dev, UAT or QA, review the commands, then start the services.</Text>
      </Stack>
      <Stack gap={2}>
        <Text as="p" weight="medium">
          5. Stop DevTakeoff
        </Text>
        <Text as="p">
          Press <InlineCode>Ctrl+C</InlineCode> in the terminal when you're done.
        </Text>
      </Stack>
    </Stack>
  );
}

function InstallTabs({ install }: { install: InstallInfo }) {
  return (
    <Tabs defaultValue={defaultInstallTab(install)}>
      <Stack gap={4}>
        <TabsList>
          {install.unixCommand && <TabsTrigger value="unix">macOS · Linux</TabsTrigger>}
          {install.windowsCommand && <TabsTrigger value="windows">Windows</TabsTrigger>}
          <TabsTrigger value="source">From source</TabsTrigger>
        </TabsList>
        {install.unixCommand && (
          <TabsContent value="unix">
            <UnixSteps command={install.unixCommand} />
          </TabsContent>
        )}
        {install.windowsCommand && (
          <TabsContent value="windows">
            <Stack gap={2}>
              <Text as="p">
                Run this in PowerShell. It installs to <InlineCode>%LOCALAPPDATA%\DevTakeoff</InlineCode> and needs no administrator rights.
              </Text>
              <CodeBlock copy copyLabel="Copy install command for Windows">
                {install.windowsCommand}
              </CodeBlock>
            </Stack>
          </TabsContent>
        )}
        <TabsContent value="source">
          <SourceSteps repoUrl={install.repoUrl} />
        </TabsContent>
      </Stack>
    </Tabs>
  );
}

function Install() {
  const { info, infoError } = useApp();
  const install = info?.install;
  return (
    <Stack gap={3}>
      <Card>
        <CardHeader>
          <CardTitle level={2}>Install on your laptop</CardTitle>
          <CardDescription>One file, no account. It runs only on your machine.</CardDescription>
        </CardHeader>
        <CardContent>
          {!info && !infoError ? (
            <PageState state="loading" title="Loading install options" />
          ) : install?.available ? (
            <InstallTabs install={install} />
          ) : (
            <Stack gap={6}>
              {info?.mode === 'local' ? (
                <Alert variant="info">
                  <AlertTitle>You're already running DevTakeoff</AlertTitle>
                  <AlertDescription>To set it up on another machine, build it from source.</AlertDescription>
                </Alert>
              ) : (
                <Alert variant="info">
                  <AlertTitle>No downloads on this server</AlertTitle>
                  <AlertDescription>Build DevTakeoff from source instead.</AlertDescription>
                </Alert>
              )}
              <SourceSteps repoUrl={install?.repoUrl ?? null} />
            </Stack>
          )}
        </CardContent>
      </Card>
      {install?.available && install.downloads.length > 0 && (
        <Card>
          <CardHeader>
            <CardTitle level={3}>Downloads</CardTitle>
            <CardDescription>
              Version {install.version}. The installer checks the download against <InlineCode>SHA256SUMS</InlineCode> and stops if the checksum doesn't match.
            </CardDescription>
          </CardHeader>
          <CardContent>
            <DownloadsTable downloads={install.downloads} />
          </CardContent>
        </Card>
      )}
    </Stack>
  );
}

const SETTINGS: { name: string; def: string; meaning: string }[] = [
  { name: 'PORT', def: '7777', meaning: 'Port for the dashboard and API' },
  { name: 'DEVTAKEOFF_DATA_DIR', def: '~/.devtakeoff', meaning: 'Database, encryption key and login token' },
  { name: 'DEVTAKEOFF_HOST', def: '127.0.0.1', meaning: 'Address to listen on. Keep 127.0.0.1: DevTakeoff runs commands.' },
];

function FirstRun() {
  return (
    <Card>
      <CardHeader>
        <CardTitle level={2}>First run</CardTitle>
        <CardDescription>DevTakeoff starts on http://127.0.0.1:7777, which only your laptop can reach.</CardDescription>
      </CardHeader>
      <CardContent>
        <Stack gap={6}>
          <List ordered>
            <ListItem>
              Run <InlineCode>devtakeoff</InlineCode> in a terminal.
            </ListItem>
            <ListItem>It prints a sign-in link. Open it: this browser keeps the token. Settings › Sign out removes it.</ListItem>
            <ListItem>Add your project folder.</ListItem>
          </List>
          <CodeBlock>{`$ devtakeoff

  DevTakeoff is running. Open:

    http://127.0.0.1:7777/#token=…`}</CodeBlock>
          <Stack gap={2}>
            <Text as="p">
              Your data lives in <InlineCode>~/.devtakeoff</InlineCode>. To change a setting, set it before you start, for example <InlineCode>PORT=8080 devtakeoff</InlineCode>.
            </Text>
            <Table density="compact">
              <TableHeader>
                <TableRow>
                  <TableHead>Setting</TableHead>
                  <TableHead>Default</TableHead>
                  <TableHead>What it does</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {SETTINGS.map((s) => (
                  <TableRow key={s.name}>
                    <TableCell>
                      <InlineCode>{s.name}</InlineCode>
                    </TableCell>
                    <TableCell>
                      <InlineCode>{s.def}</InlineCode>
                    </TableCell>
                    <TableCell>{s.meaning}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

function Storage() {
  return (
    <Card>
      <CardHeader>
        <CardTitle level={2}>Where your values are stored</CardTitle>
        <CardDescription>Everything stays on your laptop.</CardDescription>
      </CardHeader>
      <CardContent>
        <List>
          <ListItem>
            Values you enter in DevTakeoff are encrypted with AES-256-GCM and kept in a SQLite database in <InlineCode>~/.devtakeoff</InlineCode>. The key is a file only you can read (0600).
          </ListItem>
          <ListItem>Your project's .env files are read when needed, never copied into DevTakeoff.</ListItem>
          <ListItem>Secrets are masked everywhere until you choose to reveal one. Values are never logged, and secrets are blanked out of service logs.</ListItem>
          <ListItem>Nothing leaves your laptop: there's no account and no cloud service.</ListItem>
          <ListItem>The login link protects the local API from other users and from web pages.</ListItem>
          <ListItem>The public demo can't store secrets or run commands.</ListItem>
        </List>
      </CardContent>
    </Card>
  );
}

function UpdateAndUninstall({ install }: { install: InstallInfo | undefined }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle level={2}>Update and uninstall</CardTitle>
      </CardHeader>
      <CardContent>
        <Stack gap={6}>
          <Stack gap={2}>
            <Text as="p" weight="medium">
              Update
            </Text>
            <Text as="p">
              Run the install command again. It replaces the program and keeps your data. Built from source? Run <InlineCode>git pull</InlineCode> and <InlineCode>make build</InlineCode>.
            </Text>
            {install?.unixCommand && <CodeBlock copy copyLabel="Copy update command">{install.unixCommand}</CodeBlock>}
          </Stack>
          <Stack gap={2}>
            <Text as="p" weight="medium">
              Uninstall
            </Text>
            <Text as="p">
              Delete the program and the <InlineCode>~/.devtakeoff</InlineCode> folder. This deletes your local values and their key for good. Your project files aren't touched. If you started it with
              another data folder, such as <InlineCode>~/devtakeoff-demo</InlineCode>, delete that folder too.
            </Text>
            <Text as="p" size="sm" tone="muted">
              macOS and Linux
            </Text>
            <CodeBlock copy copyLabel="Copy uninstall commands for macOS and Linux">{`rm ~/.local/bin/devtakeoff
rm -rf ~/.devtakeoff`}</CodeBlock>
            <Text as="p" size="sm" tone="muted">
              Windows (PowerShell)
            </Text>
            <CodeBlock copy copyLabel="Copy uninstall commands for Windows">{`Remove-Item -Recurse "$env:LOCALAPPDATA\\DevTakeoff"
Remove-Item -Recurse "$HOME\\.devtakeoff"`}</CodeBlock>
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}

export function HowItWorksPage() {
  const { info } = useApp();
  useScrollToHash(info !== null);
  return (
    <PageFrame title="How it works" description="What DevTakeoff does, and how to run it on your own laptop." crumbs={[{ label: 'How it works' }]}>
      {info?.mode === 'team' && (
        <Alert variant="info">
          <AlertTitle>This page describes DevTakeoff on your laptop</AlertTitle>
          <AlertDescription>
            You're on the shared team server: it analyzes your own projects, but it can't start services and may not store secret values. Install DevTakeoff on your laptop to run them.
          </AlertDescription>
        </Alert>
      )}
      <Section id={SECTION_IDS.what}>
        <WhatItDoes />
      </Section>
      <Section id={SECTION_IDS.install}>
        <Install />
      </Section>
      <Section id={SECTION_IDS.firstRun}>
        <FirstRun />
      </Section>
      <Section id={SECTION_IDS.storage}>
        <Storage />
      </Section>
      <Section id={SECTION_IDS.update}>
        <UpdateAndUninstall install={info?.install} />
      </Section>
    </PageFrame>
  );
}
