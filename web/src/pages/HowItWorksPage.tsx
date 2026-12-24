import { useEffect } from 'react';
import { useLocation } from 'react-router-dom';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  InlineCode,
  List,
  ListItem,
  Section,
  Step,
  Stepper,
} from '@coditas-ai/sunset-ui';
import { PageFrame } from '../components/PageFrame';
import { useApp } from '../state/app';

/** Section anchors. */
export const SECTION_IDS = { what: 'what-it-does', storage: 'where-values-are-stored' } as const;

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

export function HowItWorksPage() {
  const { info } = useApp();
  useScrollToHash(info !== null);
  return (
    <PageFrame title="How it works" description="What DevTakeoff does and how it handles your values." crumbs={[{ label: 'How it works' }]}>
      <Section id={SECTION_IDS.what}>
        <WhatItDoes />
      </Section>
      <Section id={SECTION_IDS.storage}>
        <Storage />
      </Section>
    </PageFrame>
  );
}
