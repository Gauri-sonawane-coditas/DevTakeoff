import { useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { Alert, AlertDescription, AlertTitle, Button, Card, CardContent, CardDescription, CardHeader, CardTitle, Page, Stack, Text } from '@coditas-ai/sunset-ui';
import { RocketLaunchIcon } from '@phosphor-icons/react';
import { goTo } from '../lib/navigate';

/** Where the "Sign in with Google" button goes (starts the OAuth flow on the server). */
export const LOGIN_PATH = '/auth/login';

const AUTH_ERRORS: Record<string, { title: string; hint?: string }> = {
  denied: { title: 'Sign-in was cancelled.', hint: 'Try again when you are ready.' },
  domain: { title: 'Only @coditas.com accounts can sign in.', hint: 'Choose your Coditas Google account.' },
  expired: { title: 'Your sign-in took too long.', hint: 'Please start again.' },
  failed: { title: "We couldn't sign you in.", hint: 'Please try again. If it keeps happening, tell the DevTakeoff admins.' },
};

/** Friendly text for an `?auth_error=` code (unknown codes get the generic failure). */
export function authErrorMessage(code: string): { title: string; hint?: string } {
  return AUTH_ERRORS[code] ?? AUTH_ERRORS.failed;
}

/** Full-page sign-in shown in team mode when there is no session. */
export function LoginPage() {
  const [params, setParams] = useSearchParams();
  const [errorCode] = useState(() => params.get('auth_error'));

  // The code only matters once: remove it so a reload doesn't repeat the message.
  useEffect(() => {
    if (params.has('auth_error')) {
      const next = new URLSearchParams(params);
      next.delete('auth_error');
      setParams(next, { replace: true });
    }
  }, [params, setParams]);

  const error = errorCode ? authErrorMessage(errorCode) : null;

  return (
    <Page padded width="narrow">
      {/* No align="center" here: Card is a CSS container (inline-size), so in a
          shrink-to-fit flex column it collapses to 0 px wide and the page looks blank.
          Page width="narrow" already centers the column. */}
      <Stack gap={4}>
        <Card>
          <CardHeader>
            <CardTitle level={1} icon={<RocketLaunchIcon weight="duotone" />}>
              DevTakeoff
            </CardTitle>
            <CardDescription>Sign in with your Coditas Google account to see your own projects.</CardDescription>
          </CardHeader>
          <CardContent>
            <Stack gap={4}>
              {error && (
                <Alert variant="destructive">
                  <AlertTitle>{error.title}</AlertTitle>
                  {error.hint && <AlertDescription>{error.hint}</AlertDescription>}
                </Alert>
              )}
              <Button onClick={() => goTo(LOGIN_PATH)}>Sign in with Google</Button>
              <Text size="xs" tone="muted">
                Everyone gets a private workspace: nobody else can see your projects.
              </Text>
            </Stack>
          </CardContent>
        </Card>
      </Stack>
    </Page>
  );
}
