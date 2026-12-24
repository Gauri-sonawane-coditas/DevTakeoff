import type { ReactNode } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { Card, CardContent, InlineCode, Page, PageState } from '@coditas-ai/sunset-ui';
import { EmptyState } from './components/Feedback';
import { AppProvider, useApp } from './state/app';
import { Shell } from './components/Shell';
import { ProjectLayout } from './components/ProjectLayout';
import { ProjectsPage } from './pages/ProjectsPage';
import { OverviewPage } from './pages/OverviewPage';
import { ServicesPage } from './pages/ServicesPage';
import { EnvironmentPage } from './pages/EnvironmentPage';
import { DependenciesPage } from './pages/DependenciesPage';
import { LogsPage } from './pages/LogsPage';
import { AnalysisPage } from './pages/AnalysisPage';
import { SettingsPage } from './pages/SettingsPage';
import { LoginPage } from './pages/LoginPage';
import { HowItWorksPage } from './pages/HowItWorksPage';
import { HOW_IT_WORKS_PATH } from './lib/links';

export function AppRoutes() {
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route index element={<ProjectsPage />} />
        <Route path={HOW_IT_WORKS_PATH.slice(1)} element={<HowItWorksPage />} />
        <Route path="p/:projectId" element={<ProjectLayout />}>
          <Route index element={<OverviewPage />} />
          <Route path="services" element={<ServicesPage />} />
          <Route path="environment" element={<EnvironmentPage />} />
          <Route path="dependencies" element={<DependenciesPage />} />
          <Route path="logs" element={<LogsPage />} />
          <Route path="analysis" element={<AnalysisPage />} />
          <Route path="settings" element={<SettingsPage />} />
        </Route>
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}

const AUTH_DEFAULT_HINT = 'Open DevTakeoff from the link printed in your terminal.';

/** Full-page notice when the API has no session: team mode shows the login page, local mode the terminal-link notice. */
export function AuthGate({ children }: { children: ReactNode }) {
  const { authHint, loginRequired, checkingSession } = useApp();
  // Team mode: sign in (Coditas account) instead of the terminal link.
  if (loginRequired) return <LoginPage />;
  if (checkingSession) {
    return (
      <Page padded width="narrow">
        <PageState state="loading" title="Checking your session" />
      </Page>
    );
  }
  if (!authHint) return <>{children}</>;
  return (
    <Page padded width="narrow">
      <Card>
        <CardContent>
          <EmptyState illustration="offline" title="Open DevTakeoff from the link printed in your terminal">
            When DevTakeoff starts, it prints a link like <InlineCode>http://127.0.0.1:7777/#token=…</InlineCode>. Open that link
            in this browser to sign in. {authHint && authHint !== AUTH_DEFAULT_HINT ? authHint : ''}
          </EmptyState>
        </CardContent>
      </Card>
    </Page>
  );
}

/** Everything inside the router and SunsetProvider (both set up in main.tsx). */
export function App() {
  return (
    <AppProvider>
      <AuthGate>
        <AppRoutes />
      </AuthGate>
    </AppProvider>
  );
}
