import { Button, useSetSunsetTheme, useSunsetTheme } from '@coditas-ai/sunset-ui';
import { MoonIcon, SunIcon } from '@phosphor-icons/react';

/** Light/dark switch. SunsetProvider (main.tsx) remembers the choice in localStorage; dark is the default. */
export function ThemeSwitch() {
  const theme = useSunsetTheme();
  const setTheme = useSetSunsetTheme();
  const dark = theme === 'dark';
  return (
    <Button
      variant="ghost"
      square
      aria-label={dark ? 'Switch to light theme' : 'Switch to dark theme'}
      onClick={() => setTheme?.(dark ? 'light' : 'dark')}
    >
      {dark ? <SunIcon weight="duotone" /> : <MoonIcon weight="duotone" />}
    </Button>
  );
}
